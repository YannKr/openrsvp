// Package signup has the sign-up lists of events: what guests bring and where
// they help.
package signup

import (
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/yannkr/openrsvp/internal/errcode"
)

// What one event can have. The numbers only stop a runaway client.
const (
	maxLists   = 20
	maxItems   = 100
	maxNeeded  = 1000
	maxNameLen = 200
	maxNoteLen = 500
)

// List is a sign-up list as a host sees it.
type List struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	// Version counts the changes by hosts, so that two of them cannot overwrite
	// each other. Sign-ups do not change it.
	Version int     `json:"version"`
	Items   []*Item `json:"items"`
}

// Item is one thing to bring or one task.
type Item struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Note string `json:"note"`
	// StartsAt and EndsAt are "HH:MM" on the day of the event, or empty. An end
	// before the start is after midnight.
	StartsAt string `json:"startsAt"`
	EndsAt   string `json:"endsAt"`
	Time     string `json:"time"` // both for people to read, as in "9:00 – 10:00 AM"
	Needed   int    `json:"needed"`
	Taken    int    `json:"taken"`
	SignUps  []*By  `json:"signUps"`
}

// By is the sign-up of one guest for one item.
type By struct {
	AttendeeID string `json:"attendeeId"`
	Name       string `json:"name"`
	Quantity   int    `json:"quantity"`
	Note       string `json:"note"`
	// SameTimeAs names the other items of this guest at an overlapping time.
	SameTimeAs []string `json:"sameTimeAs,omitempty"`
}

// GuestList is a sign-up list as one guest sees it.
type GuestList struct {
	ID    string       `json:"id"`
	Title string       `json:"title"`
	Items []*GuestItem `json:"items"`
}

// GuestItem has no more about the others than how many places are left, and
// their names if the host shows the guest list.
type GuestItem struct {
	ID     string  `json:"id"`
	Name   string  `json:"name"`
	Note   string  `json:"note"`
	Time   string  `json:"time"`
	Needed int     `json:"needed"`
	Left   int     `json:"left"`
	Mine   *Mine   `json:"mine,omitempty"`
	Others []Other `json:"others,omitempty"`
}

// Mine is what the guest who looks signed up for.
type Mine struct {
	Quantity   int      `json:"quantity"`
	Note       string   `json:"note"`
	SameTimeAs []string `json:"sameTimeAs,omitempty"`
}

// Other is what another guest signed up for. Notes are for the host only.
type Other struct {
	Name     string `json:"name"`
	Quantity int    `json:"quantity"`
}

// SaveRequest is a whole list as the host edited it, in the order of its items.
type SaveRequest struct {
	Title   string     `json:"title"`
	Version int        `json:"version"` // the one that was read; not needed for a new list
	Items   []SaveItem `json:"items"`
}

// SaveItem is an item in a SaveRequest. A new one has no ID.
type SaveItem struct {
	ID       string `json:"id,omitempty"`
	Name     string `json:"name"`
	Note     string `json:"note"`
	StartsAt string `json:"startsAt"`
	EndsAt   string `json:"endsAt"`
	Needed   int    `json:"needed"`
}

func (r *SaveRequest) check() error {
	r.Title = strings.TrimSpace(r.Title)
	if r.Title == "" {
		return errcode.Validationf("Give the list a name.")
	}
	if utf8.RuneCountInString(r.Title) > maxNameLen {
		return errcode.Validationf("The name of the list can have at most %d characters.", maxNameLen)
	}
	if len(r.Items) == 0 {
		return errcode.Validationf("Add at least one thing to the list.")
	}
	if len(r.Items) > maxItems {
		return errcode.Validationf("A list can have at most %d things.", maxItems)
	}
	for i := range r.Items {
		if err := r.Items[i].check(); err != nil {
			return err
		}
	}
	return nil
}

func (i *SaveItem) check() error {
	i.Name, i.Note = strings.TrimSpace(i.Name), strings.TrimSpace(i.Note)
	if i.Name == "" {
		return errcode.Validationf("Give everything on the list a name.")
	}
	if utf8.RuneCountInString(i.Name) > maxNameLen {
		return errcode.Validationf("A name can have at most %d characters.", maxNameLen)
	}
	if err := checkNote(i.Note); err != nil {
		return err
	}
	if i.Needed < 1 || i.Needed > maxNeeded {
		return errcode.Validationf("How many of “%s” are needed? Choose a number from 1 to %d.", i.Name, maxNeeded)
	}
	for _, t := range []string{i.StartsAt, i.EndsAt} {
		if _, ok := minutes(t); t != "" && !ok {
			return errcode.Validationf("The time of “%s” is not valid. Write it as HH:MM, such as 09:30.", i.Name)
		}
	}
	if i.EndsAt != "" && i.StartsAt == "" {
		return errcode.Validationf("“%s” has an end but no start.", i.Name)
	}
	if i.EndsAt != "" && i.EndsAt == i.StartsAt {
		return errcode.Validationf("“%s” ends at the same time as it starts.", i.Name)
	}
	return nil
}

func checkNote(note string) error {
	if utf8.RuneCountInString(note) > maxNoteLen {
		return errcode.Validationf("A note can have at most %d characters.", maxNoteLen)
	}
	return nil
}

const day = 24 * 60

// minutes returns the minutes since midnight of a time such as "09:30".
func minutes(t string) (int, bool) {
	parsed, err := time.Parse("15:04", t)
	if err != nil || len(t) != len("15:04") {
		return 0, false
	}
	return parsed.Hour()*60 + parsed.Minute(), true
}

// timeLabel writes the time of an item for people, or "" without one.
func timeLabel(startsAt, endsAt string) string {
	start, err := time.Parse("15:04", startsAt)
	if err != nil {
		return ""
	}
	end, err := time.Parse("15:04", endsAt)
	if err != nil {
		return start.Format("3:04 PM")
	}
	layout := "3:04 PM"
	if start.Format("PM") == end.Format("PM") && end.After(start) {
		layout = "3:04"
	}
	return start.Format(layout) + " – " + end.Format("3:04 PM")
}

// overlaps reports whether nobody can do both, because their times overlap. One
// that ends when the other starts is no problem, and neither is one without a
// time. A time without an end counts as one minute.
func overlaps(a, b *Item) bool {
	aStart, aEnd, ok := a.span()
	if !ok {
		return false
	}
	bStart, bEnd, ok := b.span()
	if !ok {
		return false
	}
	// 00:30 is also within 22:00 to 01:00.
	return slices.ContainsFunc([]int{-day, 0, day}, func(shift int) bool {
		return aStart < bEnd+shift && bStart+shift < aEnd
	})
}

func (i *Item) span() (start, end int, ok bool) {
	start, ok = minutes(i.StartsAt)
	if !ok {
		return 0, 0, false
	}
	if end, ok = minutes(i.EndsAt); !ok {
		return start, start + 1, true
	}
	if end < start {
		end += day
	}
	return start, end, true
}

// shifted returns the times of an item some minutes later, or false if the start
// or the end would then be on another day than now.
func (i *Item) shifted(by int) (startsAt, endsAt string, ok bool) {
	start, end, ok := i.span()
	if !ok || start+by < 0 || start+by >= day {
		return "", "", false
	}
	if i.EndsAt == "" {
		return clock(start + by), "", true
	}
	// An end at midnight belongs to the day before.
	if (end > day) != (end+by > day) {
		return "", "", false
	}
	return clock(start + by), clock(end + by), true
}

// clock is the opposite of minutes.
func clock(minutes int) string {
	return fmt.Sprintf("%02d:%02d", minutes%day/60, minutes%60)
}
