package publisher

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"
	"time"
)

func TestFormatTimestampUTC(t *testing.T) {
	loc := time.FixedZone("IST", 5*3600+30*60)
	ts := time.Date(2026, 11, 29, 15, 30, 0, 123456000, loc)
	got := FormatTimestamp(ts)
	want := "2026-11-29T10:00:00.123456Z"
	if got != want {
		t.Fatalf("FormatTimestamp = %q, want %q", got, want)
	}
}

func TestNoopPublisherLogsSanitizedFields(t *testing.T) {
	var buf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&buf, nil))
	pub := NewNoopPublisher(logger)

	ev := VisitorEvent{
		EventID:        "evt123",
		EventType:      "outbound_click",
		Timestamp:      "2026-11-29T10:00:00Z",
		PagePath:       "/outbound/project-portfolioops",
		ReferrerDomain: "github.com",
		SessionID:      "abcdef0123456789",
		DeviceCategory: "desktop",
	}

	if err := pub.Publish(context.Background(), ev); err != nil {
		t.Fatalf("NoopPublisher.Publish returned error: %v", err)
	}
	if err := pub.Close(); err != nil {
		t.Fatalf("NoopPublisher.Close returned error: %v", err)
	}

	logged := buf.String()
	if !strings.Contains(logged, `"event_type":"outbound_click"`) || !strings.Contains(logged, `"page_path":"/outbound/project-portfolioops"`) {
		t.Fatalf("expected sanitized fields in noop log output, got: %s", logged)
	}
}
