package templates

import (
	"strings"
	"time"
)

// FormatEventDate renders the stored UTC instant in the event's own timezone.
// Keep the zone abbreviation (MST in the layout) in guest-facing timestamps so
// the time is clear.
func FormatEventDate(instant time.Time, timezone, layout string) string {
	local := InZone(instant, timezone)
	parts := strings.Split(layout, "MST")
	for i, part := range parts {
		parts[i] = local.Format(part)
	}
	return strings.Join(parts, zoneName(local))
}

// InZone returns the instant as the clocks in the timezone of an event show it.
func InZone(instant time.Time, timezone string) time.Time {
	location, err := time.LoadLocation(timezone)
	if timezone == "" || err != nil {
		location = time.UTC
	}
	return instant.In(location)
}

// zoneName returns the zone abbreviation. Many zones have none and Go gives the
// bare offset, such as "-03" or "+0545", which reads better as "GMT-3" and
// "GMT+5:45".
func zoneName(t time.Time) string {
	zone, _ := t.Zone()
	if !strings.HasPrefix(zone, "+") && !strings.HasPrefix(zone, "-") {
		return zone
	}
	sign, digits := zone[:1], zone[1:]
	minutes := ""
	if len(digits) > 2 {
		digits, minutes = digits[:2], ":"+digits[2:]
	}
	return "GMT" + sign + strings.TrimPrefix(digits, "0") + minutes
}
