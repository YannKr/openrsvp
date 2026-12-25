package templates

import (
	"testing"
	"time"
)

func TestFormatEventDateInEventTimezone(t *testing.T) {
	tests := []struct {
		name, instant, timezone, want string
	}{
		{"Phoenix evening", "2026-12-15T01:00:00Z", "America/Phoenix", "December 14, 2026 at 6:00 PM MST"},
		{"Pacific daylight time", "2026-07-02T01:00:00Z", "America/Los_Angeles", "July 1, 2026 at 6:00 PM PDT"},
		{"zone without an abbreviation", "2027-02-13T22:00:00Z", "America/Sao_Paulo", "February 13, 2027 at 7:00 PM GMT-3"},
		{"zone with minutes", "2027-02-13T22:00:00Z", "Asia/Kathmandu", "February 14, 2027 at 3:45 AM GMT+5:45"},
		{"unknown zone is explicitly UTC", "2026-12-15T01:00:00Z", "Invalid/Zone", "December 15, 2026 at 1:00 AM UTC"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			instant, err := time.Parse(time.RFC3339, tt.instant)
			if err != nil {
				t.Fatal(err)
			}
			got := FormatEventDate(instant, tt.timezone, "January 2, 2006 at 3:04 PM MST")
			if got != tt.want {
				t.Fatalf("got %q, want %q", got, tt.want)
			}
		})
	}
}
