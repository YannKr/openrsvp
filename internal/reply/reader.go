package reply

import "context"

// A Reader turns the words of a guest into a suggestion for the RSVP form. It
// only suggests: nothing is entered before the host has accepted it. It gets the
// reply of one guest and what the form of that guest asks, and never anything
// about another guest.
type Reader interface {
	Read(ctx context.Context, req Request) (*Reading, error)
}

// Request is what a reader gets to see.
type Request struct {
	Text      string
	GuestName string
	// The names of the others in the party, as far as they are known.
	Others    []string
	Questions []Question
}

// Question is a question of the host, as the RSVP form shows it.
type Question struct {
	ID        string
	Label     string
	Type      string // text, select or checkbox
	Options   []string
	PerPerson bool
}

// Reading is what a reader made of a reply.
type Reading struct {
	Status   string `json:"status,omitempty"`   // attending, maybe, declined, or empty when not clear
	Total    int    `json:"total,omitempty"`    // people in all, the guest included; 0 when not plainly said
	Children *int   `json:"children,omitempty"` // how many of them are children, nil when not said
	// People are the others that the guest named or described.
	People []Named `json:"people,omitempty"`
	// Diet is what the guest wrote about food or health, word for word.
	Diet    string            `json:"diet,omitempty"`
	Answers map[string]string `json:"answers,omitempty"` // for the guest, by question ID

	// Clear means that the suggestion is whole and says all that the reply says.
	Clear bool `json:"clear,omitempty"`
	// Unclear are the reasons why it is not.
	Unclear  []Reason `json:"unclear,omitempty"`
	Health   bool     `json:"health,omitempty"`
	Language string   `json:"language,omitempty"` // of the reply, when the built-in reader knows it
	Model    string   `json:"model,omitempty"`    // the language model that read the reply

	counted int // the people whom a model showed in the words of the reply
}

// Named is one of the people in a party, as far as the reply describes them.
type Named struct {
	Name    string            `json:"name"`
	Child   bool              `json:"child,omitempty"`
	Diet    string            `json:"diet,omitempty"`
	Answers map[string]string `json:"answers,omitempty"`
}

// Reason is why the host has to look at a reply.
type Reason string

const (
	// From the words of the guest.
	ReasonHealth   Reason = "health"   // mentions an allergy, an illness or a medicine
	ReasonStatus   Reason = "status"   // not clear whether the guest comes
	ReasonCount    Reason = "count"    // not clear how many come
	ReasonNames    Reason = "names"    // names somebody new
	ReasonMore     Reason = "more"     // says more than the suggestion
	ReasonQuestion Reason = "question" // asks something

	// From the mail.
	ReasonMessage   Reason = "message"   // answers something else than an invitation or a reminder
	ReasonSender    Reason = "sender"    // came from another address
	ReasonSpoofed   Reason = "spoofed"   // the mail server says that the sender is false
	ReasonList      Reason = "list"      // came through a mailing list
	ReasonRobot     Reason = "robot"     // looks like an automatic reply
	ReasonForwarded Reason = "forwarded" // was forwarded
	ReasonFiles     Reason = "files"     // has pictures or files, which are not opened
	ReasonCut       Reason = "cut"       // a part is missing here
	ReasonShared    Reason = "shared"    // was sent to several guests
	ReasonUnread    Reason = "unread"    // cannot be read, or has no text
	ReasonMany      Reason = "many"      // stands for further mails that are not stored

	// From the event and the guest, as they are when the host looks.
	ReasonStale    Reason = "stale"    // the RSVP changed after the mail was sent
	ReasonEvent    Reason = "event"    // the event is over, cancelled or closed
	ReasonEarlier  Reason = "earlier"  // the guest wrote more than one mail
	ReasonWaitlist Reason = "waitlist" // says yes, but waits for a free place
	ReasonLess     Reason = "less"     // would remove somebody whom the guest described
	ReasonNoMail   Reason = "no-mail"  // the guest wants no email
)
