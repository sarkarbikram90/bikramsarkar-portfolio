package handler

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"sync/atomic"
	"time"
	"unicode"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/trace"

	"github.com/sarkarbikram90/bikramsarkar-portfolio/services/analytics-api/internal/privacy"
	"github.com/sarkarbikram90/bikramsarkar-portfolio/services/analytics-api/internal/publisher"
	"github.com/sarkarbikram90/bikramsarkar-portfolio/services/analytics-api/internal/ratelimit"
)

var allowedEventTypes = map[string]bool{
	"page_view":       true,
	"resume_download": true,
	"outbound_click":  true,
}

type ingestRequest struct {
	EventType string `json:"event_type"`
	PagePath  string `json:"page_path"`
	Referrer  string `json:"referrer,omitempty"`
}

// Options configures Handler runtime behavior and trust boundaries.
type Options struct {
	MaxBodyBytes     int64
	PublishTimeout   time.Duration
	TrustedProxyHops int
	AllowedOrigins   []string
}

// Handler serves the visitor analytics ingestion API and Kubernetes health probes.
type Handler struct {
	pub              publisher.Publisher
	limiter          *ratelimit.Limiter
	rotator          *privacy.SaltRotator
	logger           *slog.Logger
	maxBodyBytes     int64
	publishTimeout   time.Duration
	trustedProxyHops int
	allowedOrigins   map[string]struct{}
	draining         atomic.Bool

	eventsReceived  metric.Int64Counter
	eventsPublished metric.Int64Counter
	eventsRejected  metric.Int64Counter
	publishDuration metric.Float64Histogram
}

// New constructs a Handler wired with OTel metrics, privacy hashing, and rate limiting.
func New(
	pub publisher.Publisher,
	limiter *ratelimit.Limiter,
	rotator *privacy.SaltRotator,
	logger *slog.Logger,
	opts Options,
) *Handler {
	if opts.MaxBodyBytes <= 0 {
		opts.MaxBodyBytes = 2048
	}
	if opts.PublishTimeout <= 0 {
		opts.PublishTimeout = 3 * time.Second
	}

	origins := make(map[string]struct{}, len(opts.AllowedOrigins))
	for _, o := range opts.AllowedOrigins {
		if norm := strings.ToLower(strings.TrimRight(strings.TrimSpace(o), "/")); norm != "" {
			origins[norm] = struct{}{}
		}
	}

	meter := otel.Meter("analytics-api/handler")
	received, _ := meter.Int64Counter("analytics.events.received", metric.WithDescription("Total incoming analytics events"))
	published, _ := meter.Int64Counter("analytics.events.published", metric.WithDescription("Events published to Pub/Sub"))
	rejected, _ := meter.Int64Counter("analytics.events.rejected", metric.WithDescription("Events rejected due to validation, bot filter, origin, or rate limit"))
	duration, _ := meter.Float64Histogram("analytics.publish.duration_ms", metric.WithUnit("ms"), metric.WithDescription("Pub/Sub publish latency"))

	return &Handler{
		pub:              pub,
		limiter:          limiter,
		rotator:          rotator,
		logger:           logger,
		maxBodyBytes:     opts.MaxBodyBytes,
		publishTimeout:   opts.PublishTimeout,
		trustedProxyHops: opts.TrustedProxyHops,
		allowedOrigins:   origins,
		eventsReceived:   received,
		eventsPublished:  published,
		eventsRejected:   rejected,
		publishDuration:  duration,
	}
}

// SetDraining transitions /readyz to 503 Service Unavailable so GKE NEG and kubelet
// stop routing new requests while in-flight connections drain gracefully.
func (h *Handler) SetDraining() {
	h.draining.Store(true)
}

// Routes registers all HTTP endpoints wrapped with panic recovery and defensive response headers.
func (h *Handler) Routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", h.handleHealth)
	mux.HandleFunc("/readyz", h.handleReady)
	mux.HandleFunc("/api/v1/events", h.handleIngestEvent)
	return h.withMiddleware(mux)
}

func (h *Handler) withMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "no-store")

		defer func() {
			if rec := recover(); rec != nil {
				h.logWithTrace(r.Context(), slog.LevelError, "recovered from handler panic", "panic", rec)
				http.Error(w, "internal error", http.StatusInternalServerError)
			}
		}()

		next.ServeHTTP(w, r)
	})
}

func (h *Handler) handleHealth(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte("ok\n"))
}

func (h *Handler) handleReady(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	if h.draining.Load() {
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte("draining\n"))
		return
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte("ok\n"))
}

func (h *Handler) handleIngestEvent(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	h.eventsReceived.Add(ctx, 1)

	if !h.isAllowedOrigin(r) {
		h.eventsRejected.Add(ctx, 1, metric.WithAttributes(attribute.String("reason", "forbidden_origin")))
		http.Error(w, "forbidden origin", http.StatusForbidden)
		return
	}

	ua := r.UserAgent()
	if privacy.IsBot(ua) {
		h.eventsRejected.Add(ctx, 1, metric.WithAttributes(attribute.String("reason", "bot")))
		w.WriteHeader(http.StatusNoContent)
		return
	}

	clientIP := privacy.ClientIP(r, h.trustedProxyHops)
	if !h.limiter.Allow(clientIP) {
		h.eventsRejected.Add(ctx, 1, metric.WithAttributes(attribute.String("reason", "rate_limited")))
		http.Error(w, "rate limit exceeded", http.StatusTooManyRequests)
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, h.maxBodyBytes)
	rawBody, err := io.ReadAll(r.Body)
	if err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			h.eventsRejected.Add(ctx, 1, metric.WithAttributes(attribute.String("reason", "payload_too_large")))
			http.Error(w, "payload too large", http.StatusRequestEntityTooLarge)
			return
		}
		h.eventsRejected.Add(ctx, 1, metric.WithAttributes(attribute.String("reason", "read_error")))
		http.Error(w, "failed to read request body", http.StatusBadRequest)
		return
	}

	dec := json.NewDecoder(bytes.NewReader(rawBody))
	dec.DisallowUnknownFields()

	var req ingestRequest
	if err := dec.Decode(&req); err != nil {
		h.eventsRejected.Add(ctx, 1, metric.WithAttributes(attribute.String("reason", "invalid_json")))
		http.Error(w, "invalid json payload", http.StatusBadRequest)
		return
	}
	if err := dec.Decode(&struct{}{}); err != io.EOF {
		h.eventsRejected.Add(ctx, 1, metric.WithAttributes(attribute.String("reason", "invalid_json")))
		http.Error(w, "unexpected trailing json payload", http.StatusBadRequest)
		return
	}

	if err := validateRequest(req); err != nil {
		h.eventsRejected.Add(ctx, 1, metric.WithAttributes(attribute.String("reason", "validation_failed")))
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	referrer := req.Referrer
	if referrer == "" {
		referrer = r.Referer()
	}

	event := publisher.VisitorEvent{
		EventID:        newEventID(),
		EventType:      req.EventType,
		Timestamp:      publisher.FormatTimestamp(time.Now()),
		PagePath:       req.PagePath,
		ReferrerDomain: privacy.ReferrerDomain(referrer),
		SessionID:      h.rotator.SessionID(clientIP, ua),
		DeviceCategory: privacy.ClassifyDevice(ua),
		// Optional ISO-3166 alpha-2 region hint injected by Google Cloud Load Balancer custom header
		CountryHint: privacy.SanitizeCountryHint(r.Header.Get("X-Client-Region")),
	}

	pubCtx, cancel := context.WithTimeout(ctx, h.publishTimeout)
	defer cancel()

	start := time.Now()
	if err := h.pub.Publish(pubCtx, event); err != nil {
		h.eventsRejected.Add(ctx, 1, metric.WithAttributes(attribute.String("reason", "publish_error")))
		h.logWithTrace(ctx, slog.LevelError, "failed to publish visitor event", "error", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	elapsedMs := float64(time.Since(start).Microseconds()) / 1000.0
	h.publishDuration.Record(ctx, elapsedMs)
	h.eventsPublished.Add(ctx, 1, metric.WithAttributes(attribute.String("event_type", event.EventType)))

	w.WriteHeader(http.StatusAccepted)
}

func (h *Handler) isAllowedOrigin(r *http.Request) bool {
	if strings.EqualFold(strings.TrimSpace(r.Header.Get("Sec-Fetch-Site")), "cross-site") {
		return false
	}
	if len(h.allowedOrigins) == 0 {
		return true
	}
	origin := strings.ToLower(strings.TrimRight(strings.TrimSpace(r.Header.Get("Origin")), "/"))
	if origin == "" {
		return true
	}
	_, ok := h.allowedOrigins[origin]
	return ok
}

func validateRequest(req ingestRequest) error {
	if !allowedEventTypes[req.EventType] {
		return errors.New("unsupported event_type")
	}
	if !strings.HasPrefix(req.PagePath, "/") || len(req.PagePath) > 256 || hasControlChars(req.PagePath) {
		return errors.New("page_path must start with '/', contain no control chars, and be <= 256 chars")
	}
	if len(req.Referrer) > 512 || hasControlChars(req.Referrer) {
		return errors.New("referrer must contain no control chars and be <= 512 chars")
	}
	return nil
}

func hasControlChars(s string) bool {
	for _, r := range s {
		if unicode.IsControl(r) {
			return true
		}
	}
	return false
}

func newEventID() string {
	buf := make([]byte, 16)
	_, _ = rand.Read(buf)
	return hex.EncodeToString(buf)
}

func (h *Handler) logWithTrace(ctx context.Context, level slog.Level, msg string, attrs ...any) {
	sc := trace.SpanContextFromContext(ctx)
	if sc.IsValid() {
		attrs = append(attrs, "trace_id", sc.TraceID().String(), "span_id", sc.SpanID().String())
	}
	h.logger.Log(ctx, level, msg, attrs...)
}
