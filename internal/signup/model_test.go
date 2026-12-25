package signup

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestTimesOverlap(t *testing.T) {
	for _, tc := range []struct {
		aStart, aEnd, bStart, bEnd string
		want                       bool
	}{
		{"09:00", "10:00", "09:30", "10:30", true},
		{"09:00", "12:00", "10:00", "11:00", true},
		{"09:00", "10:00", "09:00", "10:00", true},
		{"09:00", "10:00", "10:00", "11:00", false}, // one after the other
		{"09:00", "10:00", "14:00", "15:00", false},
		{"09:00", "10:00", "", "", false},
		{"", "", "", "", false},
		{"09:00", "10:00", "09:30", "", true}, // only a start
		{"09:00", "10:00", "10:00", "", false},
		{"09:00", "", "09:00", "", true},
		{"22:00", "01:00", "00:30", "02:00", true}, // over midnight
		{"22:00", "01:00", "21:00", "22:30", true},
		{"22:00", "01:00", "01:00", "02:00", false},
		{"22:00", "01:00", "10:00", "11:00", false},
	} {
		a, b := &Item{StartsAt: tc.aStart, EndsAt: tc.aEnd}, &Item{StartsAt: tc.bStart, EndsAt: tc.bEnd}
		assert.Equal(t, tc.want, overlaps(a, b), "%+v", tc)
		assert.Equal(t, tc.want, overlaps(b, a), "%+v the other way round", tc)
	}
}

func TestTimeLabel(t *testing.T) {
	assert.Equal(t, "9:00 – 10:00 AM", timeLabel("09:00", "10:00"))
	assert.Equal(t, "11:30 AM – 1:00 PM", timeLabel("11:30", "13:00"))
	assert.Equal(t, "10:00 PM – 1:00 AM", timeLabel("22:00", "01:00"))
	assert.Equal(t, "10:00 PM – 9:00 PM", timeLabel("22:00", "21:00"))
	assert.Equal(t, "5:15 PM", timeLabel("17:15", ""))
	assert.Empty(t, timeLabel("", ""))
}
