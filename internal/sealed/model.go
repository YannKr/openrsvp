// Package sealed stores events whose private parts were locked in the browser.
// This server cannot open them: it keeps texts, hands them out, and checks who
// may replace them. docs/SEALED.md describes the design.
//
// Nothing here may use the packages for ordinary events. That is what keeps
// mail, webhooks, previews and exports away from sealed events.
package sealed

import (
	"encoding/base64"
	"regexp"
	"strings"
	"time"

	"github.com/yannkr/openrsvp/internal/errcode"
)

const (
	maxTitleLen = 200
	// maxBoxLen fits an answer with 21 people whose fields are all full.
	maxBoxLen = 200_000
	// maxReplies stops somebody who knows an address from filling the disk.
	// The server cannot tell real answers from others.
	maxReplies = 1000
	// block is the length that browsers fill up a message to, so that its size
	// says little.
	block = 2048
)

// Public is what the host leaves readable.
type Public struct {
	Title         string     `json:"title"`
	EventDate     time.Time  `json:"eventDate"`
	Timezone      string     `json:"timezone"`
	RSVPDeadline  *time.Time `json:"rsvpDeadline,omitempty"`
	RetentionDays int        `json:"retentionDays"`
	Cancelled     bool       `json:"cancelled"`
	// Details is the locked rest. Rev counts its changes.
	Details string `json:"details"`
	Rev     int    `json:"rev"`
}

// Locks opens the vault for the host: one with the passphrase, one with the
// recovery code.
type Locks struct {
	PassphraseLock string `json:"passphraseLock"`
	RecoveryLock   string `json:"recoveryLock"`
}

// Event is a sealed event as its host gets it.
type Event struct {
	ID          string `json:"id"`
	OrganizerID string `json:"-"`
	ShareToken  string `json:"shareToken"`
	Public
	Keys  string `json:"keys"`
	Vault string `json:"vault"`
	Locks
}

// Closed reports whether the event takes no more answers.
func (e *Event) Closed() bool {
	return e.Cancelled || e.RSVPDeadline != nil && time.Now().After(*e.RSVPDeadline)
}

// DeletedAt is when the event and its answers are removed.
func (e *Event) DeletedAt() time.Time {
	return e.EventDate.AddDate(0, 0, e.RetentionDays)
}

// CreateRequest is the request body for a new sealed event.
type CreateRequest struct {
	Public
	Keys  string `json:"keys"`
	Vault string `json:"vault"`
	Locks
}

// Reply is a locked answer as the host gets it.
type Reply struct {
	Slot  string `json:"slot"`
	Seq   int    `json:"seq"`
	Reply string `json:"reply"`
}

// ReplyRequest is a new or changed answer. Copy is the same answer locked for
// the guest. EditToken shows that a change comes from the same guest.
type ReplyRequest struct {
	Seq       int    `json:"seq"`
	Reply     string `json:"reply"`
	Copy      string `json:"copy"`
	EditToken string `json:"editToken"`
}

const b64 = `[A-Za-z0-9_-]`

var (
	keysFormat           = regexp.MustCompile(`^1(\.` + b64 + `{87}){2}$`)
	boxFormat            = regexp.MustCompile(`^1\.` + b64 + `{16}\.` + b64 + `+$`)
	replyFormat          = regexp.MustCompile(`^1(\.` + b64 + `{87}){2}\.` + b64 + `+$`)
	passphraseLockFormat = regexp.MustCompile(`^1\.[0-9]{6,8}\.` + b64 + `{22}\.` + b64 + `{16}\.` + b64 + `{64}$`)
	recoveryLockFormat   = regexp.MustCompile(`^1\.` + b64 + `{16}\.` + b64 + `{64}$`)
	slotFormat           = regexp.MustCompile(`^` + b64 + `{22}$`)
	editTokenFormat      = regexp.MustCompile(`^` + b64 + `{43}$`)
)

// errNotSealed is the answer to anything that does not look locked. Refusing it
// keeps a mistake in the browser's code from storing readable text.
var errNotSealed = errcode.Validationf("This is not a sealed record.")

// checkBox checks the outside of a locked record: its format, and that its
// message was filled up to whole blocks.
func checkBox(format *regexp.Regexp, box string) error {
	if len(box) > maxBoxLen {
		return errcode.Validationf("This is too long.")
	}
	if !format.MatchString(box) {
		return errNotSealed
	}
	const tag = 16
	ciphertext, err := base64.RawURLEncoding.DecodeString(box[strings.LastIndexByte(box, '.')+1:])
	if n := len(ciphertext) - tag; err != nil || n <= 0 || n%block != 0 {
		return errNotSealed
	}
	return nil
}

func (p *Public) check() error {
	if p.Title == "" {
		return errcode.Validationf("title is required")
	}
	if len(p.Title) > maxTitleLen {
		return errcode.Validationf("title must be %d characters or less", maxTitleLen)
	}
	if p.EventDate.IsZero() {
		return errcode.Validationf("eventDate is required")
	}
	if _, err := time.LoadLocation(p.Timezone); err != nil || p.Timezone == "" {
		return errcode.Validationf("timezone is not known")
	}
	if p.RSVPDeadline != nil && p.RSVPDeadline.After(p.EventDate) {
		return errcode.Validationf("RSVP deadline must be on or before the event date")
	}
	if p.RetentionDays < 1 || p.RetentionDays > 365 {
		return errcode.Validationf("retentionDays must be between 1 and 365")
	}
	return checkBox(boxFormat, p.Details)
}

func (l *Locks) check() error {
	if !passphraseLockFormat.MatchString(l.PassphraseLock) || !recoveryLockFormat.MatchString(l.RecoveryLock) {
		return errNotSealed
	}
	return nil
}

func (r *CreateRequest) check() error {
	if err := r.Public.check(); err != nil {
		return err
	}
	if !keysFormat.MatchString(r.Keys) || r.Rev != 1 || r.Cancelled {
		return errNotSealed
	}
	if err := checkBox(boxFormat, r.Vault); err != nil {
		return err
	}
	return r.Locks.check()
}

func (r *ReplyRequest) check(slot string) error {
	if !slotFormat.MatchString(slot) || !editTokenFormat.MatchString(r.EditToken) || r.Seq < 1 {
		return errNotSealed
	}
	if err := checkBox(replyFormat, r.Reply); err != nil {
		return err
	}
	return checkBox(boxFormat, r.Copy)
}
