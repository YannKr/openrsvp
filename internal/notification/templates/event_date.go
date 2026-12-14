package templates

import "time"

// FormatEventDate renders the stored UTC instant in the event's own timezone.
// Keep the zone abbreviation in guest-facing timestamps so the time is clear.
func FormatEventDate(instant time.Time, timezone, layout string) string {
	location, err := time.LoadLocation(timezone)
	if timezone == "" || err != nil {
		location = time.UTC
	}
	return instant.In(location).Format(layout)
}
