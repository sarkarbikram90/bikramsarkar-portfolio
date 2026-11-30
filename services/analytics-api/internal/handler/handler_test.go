package handler

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sarkarbikram90/bikramsarkar-portfolio/services/analytics-api/internal/privacy"
	"github.com/sarkarbikram90/bikramsarkar-portfolio/services/analytics-api/internal/publisher"
	"github.com/sarkarbikram90/bikramsarkar-portfolio/services/analytics-api/internal/ratelimit"
)

type spyPublisher struct {
	mu     sync.Mutex
	events []publisher.VisitorEvent
}

func (s *spyPublisher) Publish(_ context.Context, e publisher.VisitorEvent) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.events = append(s.events, e)
	return nil
}

func (s *spyPublisher) Close() error { return nil }

func newTestHandler(burst int, origins ...string) (*Handler, *spyPublisher) {
	spy := &spyPublisher{}
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	h := New(
		spy,
		ratelimit.New(60, burst),
		privacy.NewSaltRotator("test-secret"),
		logger,
		Options{
			MaxBodyBytes:     2048,
			PublishTimeout:   time.Second,
			TrustedProxyHops: 2,
			AllowedOrigins:   origins,
		},
	)
	return h, spy
}

func TestHealthzAndReadyzDrain(t *testing.T) {
	h, _ := newTestHandler(5)
	routes := h.Routes()

	for _, path := range []string{"/healthz", "/readyz"} {
		rec := httptest.NewRecorder()
		routes.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != "ok" {
			t.Fatalf("unexpected %s response: %d %q", path, rec.Code, rec.Body.String())
		}
		if got := rec.Header().Get("X-Content-Type-Options"); got != "nosniff" {
			t.Errorf("expected X-Content-Type-Options: nosniff on %s, got %q", path, got)
		}
		if got := rec.Header().Get("Cache-Control"); got != "no-store" {
			t.Errorf("expected Cache-Control: no-store on %s, got %q", path, got)
		}
	}

	h.SetDraining()

	// Liveness stays 200 during graceful drain; readiness switches to 503 for NEG deregistration.
	recHealth := httptest.NewRecorder()
	routes.ServeHTTP(recHealth, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if recHealth.Code != http.StatusOK {
		t.Fatalf("expected /healthz to stay 200 while draining, got %d", recHealth.Code)
	}

	recReady := httptest.NewRecorder()
	routes.ServeHTTP(recReady, httptest.NewRequest(http.MethodGet, "/readyz", nil))
	if recReady.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected /readyz to return 503 while draining, got %d", recReady.Code)
	}
}

func TestIngestValidEvent(t *testing.T) {
	h, spy := newTestHandler(5, "https://bikramsarkar.space")
	body := `{"event_type":"page_view","page_path":"/","referrer":"https://linkedin.com/in/bikramsarkar?trk=1"}`
	req := httptest.NewRequest(http.MethodPost, "/api/v1/events", strings.NewReader(body))
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64)")
	req.Header.Set("Origin", "https://bikramsarkar.space")
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	req.Header.Set("X-Forwarded-For", "1.2.3.4, 198.51.100.7, 34.111.222.33")
	req.Header.Set("X-Client-Region", "us")

	rec := httptest.NewRecorder()
	h.Routes().ServeHTTP(rec, req)

	if rec.Code != http.StatusAccepted {
		t.Fatalf("expected 202 Accepted, got %d (%s)", rec.Code, rec.Body.String())
	}
	if len(spy.events) != 1 {
		t.Fatalf("expected 1 published event, got %d", len(spy.events))
	}
	ev := spy.events[0]
	if ev.ReferrerDomain != "linkedin.com" {
		t.Errorf("expected sanitized referrer linkedin.com, got %q", ev.ReferrerDomain)
	}
	if ev.DeviceCategory != "desktop" {
		t.Errorf("expected desktop device, got %q", ev.DeviceCategory)
	}
	if ev.CountryHint != "US" {
		t.Errorf("expected normalized country hint US, got %q", ev.CountryHint)
	}
	if len(ev.SessionID) != 16 {
		t.Errorf("expected 16-char hashed session_id, got %q", ev.SessionID)
	}
}

func TestOriginAndSecFetchEnforcement(t *testing.T) {
	h, spy := newTestHandler(5, "https://bikramsarkar.space")
	routes := h.Routes()

	// Cross-site Sec-Fetch-Site blocked
	reqCross := httptest.NewRequest(http.MethodPost, "/api/v1/events", strings.NewReader(`{"event_type":"page_view","page_path":"/"}`))
	reqCross.Header.Set("User-Agent", "Mozilla/5.0")
	reqCross.Header.Set("Sec-Fetch-Site", "cross-site")
	recCross := httptest.NewRecorder()
	routes.ServeHTTP(recCross, reqCross)
	if recCross.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for cross-site request, got %d", recCross.Code)
	}

	// Disallowed Origin blocked
	reqEvil := httptest.NewRequest(http.MethodPost, "/api/v1/events", strings.NewReader(`{"event_type":"page_view","page_path":"/"}`))
	reqEvil.Header.Set("User-Agent", "Mozilla/5.0")
	reqEvil.Header.Set("Origin", "https://evil.example")
	recEvil := httptest.NewRecorder()
	routes.ServeHTTP(recEvil, reqEvil)
	if recEvil.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for disallowed origin, got %d", recEvil.Code)
	}

	if len(spy.events) != 0 {
		t.Fatalf("expected 0 published events for blocked origins, got %d", len(spy.events))
	}
}

func TestBotFilteredSilently(t *testing.T) {
	h, spy := newTestHandler(5)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/events", strings.NewReader(`{"event_type":"page_view","page_path":"/"}`))
	req.Header.Set("User-Agent", "GoogleHC/1.0")
	rec := httptest.NewRecorder()
	h.Routes().ServeHTTP(rec, req)

	if rec.Code != http.StatusNoContent {
		t.Fatalf("expected 204 No Content for bot, got %d", rec.Code)
	}
	if len(spy.events) != 0 {
		t.Fatalf("expected 0 published events for bot, got %d", len(spy.events))
	}
}

func TestValidationTrailingJSONAndRateLimits(t *testing.T) {
	h, _ := newTestHandler(1)
	routes := h.Routes()

	// Method not allowed
	rec := httptest.NewRecorder()
	routes.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/events", nil))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Errorf("expected 405, got %d", rec.Code)
	}

	// Oversized payload > 2048 bytes
	oversized := bytes.Repeat([]byte("a"), 3000)
	reqBig := httptest.NewRequest(http.MethodPost, "/api/v1/events", bytes.NewReader(oversized))
	reqBig.Header.Set("User-Agent", "Mozilla/5.0")
	reqBig.RemoteAddr = "198.51.100.11:1234"
	recBig := httptest.NewRecorder()
	routes.ServeHTTP(recBig, reqBig)
	if recBig.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("expected 413, got %d", recBig.Code)
	}

	// Trailing JSON payload rejected
	reqTrail := httptest.NewRequest(http.MethodPost, "/api/v1/events", strings.NewReader(`{"event_type":"page_view","page_path":"/"}{"extra":1}`))
	reqTrail.Header.Set("User-Agent", "Mozilla/5.0")
	reqTrail.RemoteAddr = "198.51.100.13:1234"
	recTrail := httptest.NewRecorder()
	routes.ServeHTTP(recTrail, reqTrail)
	if recTrail.Code != http.StatusBadRequest {
		t.Errorf("expected 400 on trailing JSON, got %d", recTrail.Code)
	}

	// Invalid event_type
	reqBad := httptest.NewRequest(http.MethodPost, "/api/v1/events", strings.NewReader(`{"event_type":"sql_inject","page_path":"/"}`))
	reqBad.Header.Set("User-Agent", "Mozilla/5.0")
	reqBad.RemoteAddr = "198.51.100.12:1234"
	recBad := httptest.NewRecorder()
	routes.ServeHTTP(recBad, reqBad)
	if recBad.Code != http.StatusBadRequest {
		t.Errorf("expected 400, got %d", recBad.Code)
	}

	// Rate limit enforced on 2nd request from same real IP even with spoofed leftmost XFF
	reqRL1 := httptest.NewRequest(http.MethodPost, "/api/v1/events", strings.NewReader(`{"event_type":"page_view","page_path":"/"}`))
	reqRL1.Header.Set("User-Agent", "Mozilla/5.0")
	reqRL1.Header.Set("X-Forwarded-For", "5.5.5.5, 203.0.113.99, 34.111.222.33")
	recRL1 := httptest.NewRecorder()
	routes.ServeHTTP(recRL1, reqRL1)
	if recRL1.Code != http.StatusAccepted {
		t.Errorf("expected 202 on 1st request, got %d", recRL1.Code)
	}

	reqRL2 := httptest.NewRequest(http.MethodPost, "/api/v1/events", strings.NewReader(`{"event_type":"page_view","page_path":"/"}`))
	reqRL2.Header.Set("User-Agent", "Mozilla/5.0")
	reqRL2.Header.Set("X-Forwarded-For", "6.6.6.6, 203.0.113.99, 34.111.222.33")
	recRL2 := httptest.NewRecorder()
	routes.ServeHTTP(recRL2, reqRL2)
	if recRL2.Code != http.StatusTooManyRequests {
		t.Errorf("expected 429 on 2nd request with spoofed leftmost XFF, got %d", recRL2.Code)
	}
}

func TestPanicRecoveryMiddleware(t *testing.T) {
	h, _ := newTestHandler(5)
	panicking := h.withMiddleware(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		panic("simulated nil dereference")
	}))

	rec := httptest.NewRecorder()
	panicking.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500 from panic recovery middleware, got %d", rec.Code)
	}
}
