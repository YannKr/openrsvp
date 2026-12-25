package rsvp

import (
	"fmt"
	"time"
)

// Attendee represents a person who has RSVPed to an event.
type Attendee struct {
	ID            string   `json:"id"`
	EventID       string   `json:"eventId"`
	Name          string   `json:"name"`
	Email         *string  `json:"email,omitempty"`
	Phone         *string  `json:"phone,omitempty"`
	RSVPStatus    string   `json:"rsvpStatus"`
	RSVPToken     string   `json:"rsvpToken"`
	ContactMethod string   `json:"contactMethod"`
	DietaryNotes  string   `json:"dietaryNotes"`
	PlusOnes      int      `json:"plusOnes"`
	Children      int      `json:"children"`         // children in the party of 1 + PlusOnes people
	People        []Person `json:"people,omitempty"` // see settleParty; empty when only the numbers are known
	// Answers has the answers of the guest by question ID, in the lists for the
	// host. Those of the others in the party are in People.
	Answers      map[string]string `json:"answers,omitempty"`
	ImportSource *string           `json:"importSource,omitempty"`
	CreatedAt    time.Time         `json:"createdAt"`
	UpdatedAt    time.Time         `json:"updatedAt"`
}

// PartyLabel describes the party as text, for example "2 adults, 1 child".
// It leaves out a group with no people.
func (a *Attendee) PartyLabel() string {
	childLabel := fmt.Sprintf("%d children", a.Children)
	if a.Children == 1 {
		childLabel = "1 child"
	}
	adults := 1 + a.PlusOnes - a.Children
	adultLabel := fmt.Sprintf("%d adults", adults)
	if adults == 1 {
		adultLabel = "1 adult"
	}
	switch {
	case a.Children == 0:
		return adultLabel
	case adults == 0:
		return childLabel
	default:
		return adultLabel + ", " + childLabel
	}
}

// RSVPRequest is the request body for submitting a new RSVP.
type RSVPRequest struct {
	Name          string            `json:"name"`
	Email         *string           `json:"email,omitempty"`
	Phone         *string           `json:"phone,omitempty"`
	RSVPStatus    string            `json:"rsvpStatus"`
	ContactMethod string            `json:"contactMethod"`
	DietaryNotes  string            `json:"dietaryNotes"`
	PlusOnes      int               `json:"plusOnes"`
	Children      int               `json:"children"`
	People        []Person          `json:"people,omitempty"`  // instead of PlusOnes and Children
	Answers       map[string]string `json:"answers,omitempty"` // questionID -> answer
}

// RSVPStats holds aggregate counts of RSVP responses for an event. For each
// headcount, adults + children is equal to the headcount.
type RSVPStats struct {
	Attending          int `json:"attending"`
	AttendingHeadcount int `json:"attendingHeadcount"`
	AttendingAdults    int `json:"attendingAdults"`
	AttendingChildren  int `json:"attendingChildren"`
	Maybe              int `json:"maybe"`
	MaybeHeadcount     int `json:"maybeHeadcount"`
	MaybeAdults        int `json:"maybeAdults"`
	MaybeChildren      int `json:"maybeChildren"`
	Declined           int `json:"declined"`
	Waitlisted         int `json:"waitlisted"`
	Pending            int `json:"pending"`
	Total              int `json:"total"`
	TotalHeadcount     int `json:"totalHeadcount"`
	TotalAdults        int `json:"totalAdults"`
	TotalChildren      int `json:"totalChildren"`
}

// UpdateRSVPRequest is the request body for updating an existing RSVP.
type UpdateRSVPRequest struct {
	Name         *string           `json:"name,omitempty"`
	RSVPStatus   *string           `json:"rsvpStatus,omitempty"`
	DietaryNotes *string           `json:"dietaryNotes,omitempty"`
	PlusOnes     *int              `json:"plusOnes,omitempty"`
	Children     *int              `json:"children,omitempty"`
	People       []Person          `json:"people,omitempty"`  // instead of PlusOnes and Children
	Answers      map[string]string `json:"answers,omitempty"` // questionID -> answer
}

// OrganizerUpdateAttendeeRequest is the request body for an organizer editing
// any attendee's RSVP, including contact fields that attendees cannot change.
type OrganizerUpdateAttendeeRequest struct {
	Name         *string  `json:"name,omitempty"`
	Email        *string  `json:"email,omitempty"`
	Phone        *string  `json:"phone,omitempty"`
	RSVPStatus   *string  `json:"rsvpStatus,omitempty"`
	DietaryNotes *string  `json:"dietaryNotes,omitempty"`
	PlusOnes     *int     `json:"plusOnes,omitempty"`
	Children     *int     `json:"children,omitempty"`
	People       []Person `json:"people,omitempty"` // instead of PlusOnes and Children
}

// LookupRSVPRequest is the request body for looking up an RSVP by email.
type LookupRSVPRequest struct {
	Email string `json:"email"`
}
