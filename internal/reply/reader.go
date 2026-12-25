package reply

import "context"

// A Reader turns the words of a guest into a suggestion for the RSVP form. It
// only suggests. It gets the reply of one guest and what the form of that guest
// asks, and never anything about another guest. What becomes of the suggestion
// is decided in decide.go, by rules that no reader can change.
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
	// Asked is the question that this may be an answer to.
	Asked Ask
}

// Question is a question of the host, as the RSVP form shows it.
type Question struct {
	ID        string
	Label     string
	Type      string // text, select or checkbox
	Options   []string
	PerPerson bool
}

// Ask is a question back to the guest. There is a fixed list, so that no reader
// can put words into an email to a guest.
type Ask string

const (
	AskNothing Ask = ""
	AskComing  Ask = "coming"
	AskCount   Ask = "count"
)

// Reading is what a reader made of a reply.
type Reading struct {
	Status   string `json:"status,omitempty"`   // attending, maybe, declined, or empty when not clear
	Total    int    `json:"total,omitempty"`    // people in all, the guest included; 0 when not said
	Children *int   `json:"children,omitempty"` // how many of them are children, nil when not said
	// We means that the guest speaks of "we" and gives no number.
	We bool `json:"we,omitempty"`
	// People are the others that the guest named or described.
	People []Named `json:"people,omitempty"`
	// Diet is what the guest wrote about food or health, word for word.
	Diet    string            `json:"diet,omitempty"`
	Answers map[string]string `json:"answers,omitempty"` // for the guest, by question ID

	// Clear means that the suggestion says everything that the reply says.
	Clear bool `json:"clear,omitempty"`
	// Unclear are the reasons why it is not.
	Unclear  []Reason `json:"unclear,omitempty"`
	Health   bool     `json:"health,omitempty"`
	Language string   `json:"language,omitempty"` // of the reply, when the built-in reader knows it
	Model    string   `json:"model,omitempty"`    // the language model that read the reply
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
	ReasonHealth     Reason = "health"     // mentions an allergy, an illness or a medicine
	ReasonStatus     Reason = "status"     // not clear whether the guest comes
	ReasonCount      Reason = "count"      // not clear how many come
	ReasonConflict   Reason = "conflict"   // says two things
	ReasonNames      Reason = "names"      // names somebody new
	ReasonMore       Reason = "more"       // says more than the form can hold
	ReasonQuestion   Reason = "question"   // asks something
	ReasonSender     Reason = "sender"     // came from another address
	ReasonSpoofed    Reason = "spoofed"    // the mail server says that the sender is false
	ReasonList       Reason = "list"       // came through a mailing list
	ReasonRobot      Reason = "robot"      // looks like an automatic reply
	ReasonForwarded  Reason = "forwarded"  // was forwarded
	ReasonFiles      Reason = "files"      // has attachments, which are not opened
	ReasonCut        Reason = "cut"        // too long to read whole
	ReasonEmpty      Reason = "empty"      // has no text
	ReasonUnread     Reason = "unread"     // cannot be read
	ReasonEvent      Reason = "event"      // the event is over, cancelled or not published
	ReasonMode       Reason = "mode"       // the host accepts each answer
	ReasonEarlier    Reason = "earlier"    // an earlier reply still waits for the host
	ReasonLess       Reason = "less"       // would remove somebody whom the guest described
	ReasonNoMail     Reason = "no-mail"    // no confirmation can go to the guest
	ReasonMany       Reason = "many"       // many replies in one day
	ReasonRefused    Reason = "refused"    // the RSVP form would not accept it
	ReasonUnanswered Reason = "unanswered" // a required question has no answer
)
