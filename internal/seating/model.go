// Package seating plans who sits at which table of an event.
package seating

// Plan is what the host has decided: the tables, the wishes, and who sits
// where. It holds the IDs of people and nothing else about them, so it needs no
// change when a guest renames somebody, and says nothing once they are gone.
type Plan struct {
	Tables []Table `json:"tables"`
	// Places has the table of each seated person, by the person's ID. Nobody can
	// have two. Whoever comes and is not in it has no place yet.
	Places map[string]Place `json:"places"`
	Rules  []Rule           `json:"rules"`
	Needs  map[string]Need  `json:"needs"`
	// Include lists the replies besides "attending" that get a place too:
	// "maybe" and "pending".
	Include []string `json:"include"`
}

// Table shapes.
const (
	ShapeRound  = "round"
	ShapeLong   = "long"
	ShapeSquare = "square"
)

// Table is one table in the room.
type Table struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Shape string `json:"shape"`
	Seats int    `json:"seats"`
	// X and Y are the middle of the table in the room, in percent of its size.
	X float64 `json:"x"`
	Y float64 `json:"y"`
	// Turned means that a long table stands upright on the drawing.
	Turned     bool `json:"turned"`
	Front      bool `json:"front"`
	Accessible bool `json:"accessible"`
	// Children is a table for children only.
	Children bool `json:"children"`
}

// Place is where somebody sits. The planner never moves a fixed one.
type Place struct {
	Table string `json:"table"`
	Fixed bool   `json:"fixed,omitempty"`
}

// Kinds of Rule.
const (
	RuleTogether = "together"
	RuleApart    = "apart"
)

// Rule is a wish about two or more people: all at one table, or each at another.
type Rule struct {
	ID     string   `json:"id"`
	Kind   string   `json:"kind"`
	People []string `json:"people"`
}

// Need is what one person needs from a table.
type Need struct {
	Front      bool `json:"front,omitempty"`
	Accessible bool `json:"accessible,omitempty"`
	// WithFamily keeps a child away from the children's table.
	WithFamily bool `json:"withFamily,omitempty"`
}

// Question is a question of the event. One that is not for each person has one
// answer for a whole party, from the guest who replied.
type Question struct {
	ID        string `json:"id"`
	Label     string `json:"label"`
	PerPerson bool   `json:"perPerson"`
}

// Guest is a person who may need a place.
type Guest struct {
	ID           string            `json:"id"`
	Name         string            `json:"name"`
	Party        string            `json:"party"` // ID of the RSVP
	PartyName    string            `json:"partyName"`
	Replied      bool              `json:"replied"` // the first of the party, who speaks for all
	Child        bool              `json:"child"`
	DietaryNotes string            `json:"dietaryNotes"`
	Status       string            `json:"status"`
	Answers      map[string]string `json:"answers,omitempty"` // by question ID, as text
}
