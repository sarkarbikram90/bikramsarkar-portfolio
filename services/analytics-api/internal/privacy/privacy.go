package privacy

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// SaltRotator generates a daily salt kept strictly in memory.
// When a shared secret is provided, the daily salt is deterministically derived via
// HMAC-SHA256(secret, UTC_YYYY-MM-DD) so all replicas produce consistent daily session IDs
// while still rotating automatically at UTC midnight. Without a secret, it falls back
// to an ephemeral random per-pod daily salt.
// Raw client IP addresses are never persisted, logged, or published.
type SaltRotator struct {
	mu     sync.Mutex
	secret []byte
	day    string
	salt   []byte
	now    func() time.Time
}

// NewSaltRotator creates a SaltRotator backed by UTC calendar days.
// Passing an empty secret uses an ephemeral random in-memory salt per day.
func NewSaltRotator(secret string) *SaltRotator {
	var sec []byte
	if trimmed := strings.TrimSpace(secret); trimmed != "" {
		sec = []byte(trimmed)
	}
	return &SaltRotator{
		secret: sec,
		now:    func() time.Time { return time.Now().UTC() },
	}
}

// SessionID derives a 16-hex-char ephemeral pseudonymous identifier for the current UTC day.
func (s *SaltRotator) SessionID(clientIP, userAgent string) string {
	today := s.now().Format("2006-01-02")

	s.mu.Lock()
	if s.day != today || len(s.salt) == 0 {
		if len(s.secret) > 0 {
			mac := hmac.New(sha256.New, s.secret)
			mac.Write([]byte("portfolio-ops-daily-salt:"))
			mac.Write([]byte(today))
			s.salt = mac.Sum(nil)
		} else {
			buf := make([]byte, 32)
			_, _ = rand.Read(buf)
			s.salt = buf
		}
		s.day = today
	}
	salt := s.salt
	s.mu.Unlock()

	mac := hmac.New(sha256.New, salt)
	mac.Write([]byte(clientIP))
	mac.Write([]byte("|"))
	mac.Write([]byte(userAgent))
	sum := mac.Sum(nil)
	return hex.EncodeToString(sum[:8])
}

// ClientIP extracts the real client IP using right-to-left trusted proxy hop counting.
// Behind Google Cloud Global External ALB (GCLB), the load balancer appends
// "<client-ip>, <lb-ip>" to the right of X-Forwarded-For, so trustedProxyHops=2
// selects the GCLB-verified client IP and ignores attacker-spoofed leftmost entries.
// When trustedProxyHops <= 0 or X-Forwarded-For has fewer hops than trustedProxyHops,
// RemoteAddr is used.
func ClientIP(r *http.Request, trustedProxyHops int) string {
	if trustedProxyHops > 0 {
		if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
			parts := strings.Split(xff, ",")
			if len(parts) >= trustedProxyHops {
				candidate := strings.TrimSpace(parts[len(parts)-trustedProxyHops])
				if net.ParseIP(candidate) != nil {
					return candidate
				}
			}
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return strings.TrimSpace(r.RemoteAddr)
	}
	return host
}

// SanitizeCountryHint validates an optional coarse region header (e.g. ISO-3166 alpha-2).
// Untrusted or malformed values are dropped to an empty string.
func SanitizeCountryHint(raw string) string {
	v := strings.ToUpper(strings.TrimSpace(raw))
	if len(v) != 2 {
		return ""
	}
	for i := 0; i < 2; i++ {
		if v[i] < 'A' || v[i] > 'Z' {
			return ""
		}
	}
	return v
}

// ReferrerDomain extracts only the lowercase hostname from a referrer URL to prevent leaking tokens/paths.
func ReferrerDomain(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "direct"
	}
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" {
		return "unknown"
	}
	return strings.ToLower(u.Hostname())
}

// ClassifyDevice maps a User-Agent string to desktop, mobile, tablet, or bot.
func ClassifyDevice(ua string) string {
	lower := strings.ToLower(ua)
	if IsBot(ua) {
		return "bot"
	}
	switch {
	case strings.Contains(lower, "ipad"), strings.Contains(lower, "tablet"):
		return "tablet"
	case strings.Contains(lower, "mobile"), strings.Contains(lower, "android"), strings.Contains(lower, "iphone"):
		return "mobile"
	default:
		return "desktop"
	}
}

var botSubstrings = []string{
	"bot", "crawler", "spider", "slurp", "mediapartners",
	"googlehc", "uptime", "kube-probe", "curl/", "wget/",
	"python-requests", "go-http-client", "headlesschrome", "lighthouse",
}

// IsBot returns true for automated health checks, crawlers, and synthetic monitors.
func IsBot(ua string) bool {
	lower := strings.ToLower(strings.TrimSpace(ua))
	if lower == "" {
		return true
	}
	for _, token := range botSubstrings {
		if strings.Contains(lower, token) {
			return true
		}
	}
	return false
}
