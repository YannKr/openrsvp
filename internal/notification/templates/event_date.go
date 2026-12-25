package templates

import (
	"strings"
	"time"
)

// FormatEventDate renders the stored UTC instant in the event's own timezone.
// Keep the zone abbreviation in guest-facing timestamps so the time is clear.
func FormatEventDate(instant time.Time, timezone, layout string) string {
	location, err := time.LoadLocation(timezone)
	if timezone == "" || err != nil {
		location = time.UTC
	}
	local := instant.In(location)
	// Many zones have no letters and Go prints the bare offset, as in "-03".
	if zone, _ := local.Zone(); strings.HasPrefix(zone, "+") || strings.HasPrefix(zone, "-") {
		layout = strings.Replace(layout, "MST", "GMTMST", 1)
	}
	return local.Format(layout)
}
