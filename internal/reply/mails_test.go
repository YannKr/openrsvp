package reply

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yannkr/openrsvp/internal/event"
	"github.com/yannkr/openrsvp/internal/notification/templates"
	"github.com/yannkr/openrsvp/internal/rsvp"
)

// Our own emails come back as quoted text. A word in them that counts as an
// allergy would send every answer to the host.
func TestOurOwnEmailsMentionNoIllness(t *testing.T) {
	address, err := ParseAddress("party@example.com")
	require.NoError(t, err)
	s := &Service{address: address, opts: Options{BaseURL: "https://rsvp.example.com"}}
	email := "anna@example.com"
	ev := &event.Event{Title: "Dig"}
	guest := &rsvp.Attendee{Name: "Anna", Email: &email, RSVPStatus: "attending", PlusOnes: 1}
	texts := []string{s.note(newToken())}
	for language := range asks[AskCount] {
		r := &Reply{Reading: &Reading{Language: language}}
		for _, question := range []Ask{AskComing, AskCount} {
			mail, err := s.questionMail(ev, guest, r, question)
			require.NoError(t, err)
			texts = append(texts, mail.Message.Plain, asks[question][language])
		}
	}
	for _, byHost := range []bool{true, false} {
		mail, err := s.confirmation(ev, guest, &Reply{}, []string{"Song"}, byHost)
		require.NoError(t, err)
		texts = append(texts, mail.Message.Plain)
	}
	for _, status := range []string{"attending", "maybe", "declined", "waitlisted"} {
		_, plain, err := templates.RenderRSVPConfirmation("Dig", "January 2", "TBD", status, "https://rsvp.example.com")
		require.NoError(t, err)
		texts = append(texts, plain)
	}
	_, plain, err := templates.RenderEventReminder("Dig", "January 2", "TBD", "You've been invited! Click the link below to RSVP.", "https://rsvp.example.com")
	require.NoError(t, err)
	texts = append(texts, plain)
	_, plain, err = templates.RenderWaitlistPromotion("Dig", "January 2", "TBD", "https://rsvp.example.com")
	require.NoError(t, err)
	for _, text := range append(texts, plain) {
		word, found := healthWord(text)
		assert.False(t, found, "%q in %s", word, text)
	}
}

func TestAddress(t *testing.T) {
	for _, bad := range []string{"", "party", "party@{token}.example.com", "{token}", "a@b@c", "Party <party+{token}@example.com>", "a-very-long-name-in-front-of-the-token-{token}@example.com", "p+{token}{token}@example.com"} {
		_, err := ParseAddress(bad)
		assert.Error(t, err, bad)
	}
	for _, good := range []string{"Party+{token}@Example.com", "{token}@reply.example.com"} {
		a, err := ParseAddress(good)
		require.NoError(t, err)
		token := newToken()
		assert.Len(t, token, tokenLen)
		assert.Equal(t, token, a.Token(a.For(token)))
		assert.Empty(t, a.Token(a.For("short")))
		assert.Empty(t, a.Token("x"+a.For(token)))
		assert.Empty(t, a.Token(a.For(token)+".evil.example"))
	}
	a, err := ParseAddress("party@example.com")
	require.NoError(t, err)
	assert.Equal(t, "party@example.com", a.For(newToken()))
	assert.True(t, a.Own("PARTY@example.com"))
	assert.Regexp(t, codeInText, "x "+codeFor(newToken())+" y")
}
