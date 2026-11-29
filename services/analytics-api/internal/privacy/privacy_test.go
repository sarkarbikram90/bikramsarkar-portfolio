package privacy

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestSaltRotatorSessionIDRotatesDaily(t *testing.T) {
	now := time.Date(2026, 11, 25, 12, 0, 0, 0, time.UTC)
	rotator := NewSaltRotator("")
	rotator.now = func() time.Time { return now }

	id1 := rotator.SessionID("203.0.113.10", "Mozilla/5.0")
	id2 := rotator.SessionID("203.0.113.10", "Mozilla/5.0")
	if id1 != id2 {
		t.Fatalf("expected deterministic session ID within same day, got %s vs %s", id1, id2)
	}
	if len(id1) != 16 {
		t.Fatalf("expected 16-char hex session ID, got %d (%s)", len(id1), id1)
	}

	now = now.Add(24 * time.Hour)
	idNextDay := rotator.SessionID("203.0.113.10", "Mozilla/5.0")
	if idNextDay == id1 {
		t.Fatalf("expected session ID to rotate on next UTC day")
	}
}

func TestSaltRotatorSharedSecretConsistentAcrossReplicas(t *testing.T) {
	day1 := time.Date(2026, 11, 25, 12, 0, 0, 0, time.UTC)
	day2 := day1.Add(24 * time.Hour)

	replicaA := NewSaltRotator("shared-test-secret")
	replicaB := NewSaltRotator("shared-test-secret")
	replicaA.now = func() time.Time { return day1 }
	replicaB.now = func() time.Time { return day1 }

	idA := replicaA.SessionID("203.0.113.10", "Mozilla/5.0")
	idB := replicaB.SessionID("203.0.113.10", "Mozilla/5.0")
	if idA != idB {
		t.Fatalf("expected identical session IDs across replicas on same UTC day: %s vs %s", idA, idB)
	}

	replicaA.now = func() time.Time { return day2 }
	idDay2 := replicaA.SessionID("203.0.113.10", "Mozilla/5.0")
	if idDay2 == idA {
		t.Fatalf("expected deterministic shared-secret session ID to rotate on next UTC day")
	}
}

func TestClientIPTrustedProxyHopsPreventsSpoofing(t *testing.T) {
	// GCLB appends "<client-ip>, <lb-ip>" to the right of attacker-supplied X-Forwarded-For.
	req := httptest.NewRequest(http.MethodPost, "/api/v1/events", nil)
	req.RemoteAddr = "10.128.0.5:54321"
	req.Header.Set("X-Forwarded-For", "1.1.1.1, 2.2.2.2, 203.0.113.42, 34.111.222.33")

	if got := ClientIP(req, 2); got != "203.0.113.42" {
		t.Fatalf("expected GCLB-verified client IP 203.0.113.42, got %q", got)
	}

	// With trustedProxyHops=0, ignore X-Forwarded-For completely.
	if got := ClientIP(req, 0); got != "10.128.0.5" {
		t.Fatalf("expected RemoteAddr 10.128.0.5 when hops=0, got %q", got)
	}

	// Single spoofed XFF header when expecting 2 GCLB hops falls back to RemoteAddr.
	reqSpoof := httptest.NewRequest(http.MethodPost, "/api/v1/events", nil)
	reqSpoof.RemoteAddr = "10.128.0.9:44321"
	reqSpoof.Header.Set("X-Forwarded-For", "9.9.9.9")
	if got := ClientIP(reqSpoof, 2); got != "10.128.0.9" {
		t.Fatalf("expected fallback to RemoteAddr on short XFF, got %q", got)
	}

	// Non-IP junk in XFF falls back to RemoteAddr.
	reqJunk := httptest.NewRequest(http.MethodPost, "/api/v1/events", nil)
	reqJunk.RemoteAddr = "10.128.0.9:44321"
	reqJunk.Header.Set("X-Forwarded-For", "not-an-ip, 34.111.222.33")
	if got := ClientIP(reqJunk, 2); got != "10.128.0.9" {
		t.Fatalf("expected fallback to RemoteAddr on invalid IP, got %q", got)
	}
}

func TestSanitizeCountryHint(t *testing.T) {
	cases := map[string]string{
		"us":              "US",
		" IN ":            "IN",
		"":                "",
		"USA":             "",
		"U1":              "",
		"US; DROP TABLE;": "",
	}
	for input, want := range cases {
		if got := SanitizeCountryHint(input); got != want {
			t.Errorf("SanitizeCountryHint(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestReferrerDomainStripsPathAndQuery(t *testing.T) {
	cases := map[string]string{
		"":                                            "direct",
		"https://www.LinkedIn.com/in/bikram?token=1":  "www.linkedin.com",
		"https://github.com/sarkarbikram90/portfolio": "github.com",
		"not a url :::":                               "unknown",
	}
	for input, want := range cases {
		if got := ReferrerDomain(input); got != want {
			t.Errorf("ReferrerDomain(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestBotAndDeviceClassification(t *testing.T) {
	if !IsBot("GoogleHC/1.0") {
		t.Error("expected GoogleHC to be classified as bot")
	}
	if !IsBot("kube-probe/1.34") {
		t.Error("expected kube-probe to be classified as bot")
	}
	if !IsBot("") {
		t.Error("expected empty UA to be classified as bot")
	}
	if got := ClassifyDevice("Mozilla/5.0 (iPhone; CPU iPhone OS 18_0 like Mac OS X) Mobile"); got != "mobile" {
		t.Errorf("expected mobile, got %s", got)
	}
	if got := ClassifyDevice("Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7)"); got != "desktop" {
		t.Errorf("expected desktop, got %s", got)
	}
}
