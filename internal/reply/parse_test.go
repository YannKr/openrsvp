package reply

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSplitQuote(t *testing.T) {
	for name, c := range map[string]struct{ text, own string }{
		"gmail":                 {"Yes!\n\nOn Fri, Jan 5, 2035 at 9:12 AM Party <a@b.c>\nwrote:\n\n> You've been invited\n> x", "Yes!"},
		"other language":        {"Kyllä\n\npe 5. tammik. 2035 klo 9.12 Party (a@b.c) kirjoitti:\n> x", "Kyllä"},
		"answers in between":    {"> Are you coming?\nYes\n> Any allergies?\nNuts!", "Yes\nNuts!"},
		"answer at the bottom":  {"On Friday 5 Jan, a@b.c wrote:\n> hello\n\nYes, 2", "Yes, 2"},
		"outlook":               {"Yes\n\n________________________________\nVon: Party <a@b.c>\nGesendet: Freitag, 5. Januar 2035\nAn: Anna\nBetreff: Fest\n\nhello", "Yes"},
		"outlook in bold":       {"Yes\n\n*From:* Party\n*Sent:* Friday\n*To:* Anna\n\nhello", "Yes"},
		"original message":      {"Yes\n-----Original Message-----\nFrom: x\nhello", "Yes"},
		"attribution, no marks": {"Oui\n\nLe ven. 5 janv. 2035 à 09:12, Party <a@b.c> a écrit :\n\nhello", "Oui"},
		"our mail, no marks":    {"Yes\n\nEvent Reminder\n\nEvent: Dig\nDate: today\nLocation: here", "Yes"},
		"signature":             {"Yes\n-- \nAnna Berg\nDirector", "Yes"},
		"telephone":             {"Ja\n\nVon meinem iPhone gesendet", "Ja"},
		"nothing quoted":        {"To: be honest\nFrom: now on I'm vegan\nOn Friday I wrote: a poem", "To: be honest\nFrom: now on I'm vegan\nOn Friday I wrote: a poem"},
		"a rule of dashes":      {"Yes\n---\nMia can't have nuts", "Yes\n---\nMia can't have nuts"},
		"only quoted":           {"> Yes", ""},
	} {
		own, quoted := splitQuote(strings.ReplaceAll(c.text, "\n", "\r\n"))
		assert.Equal(t, c.own, own, name)
		// Nothing is lost.
		for _, word := range strings.Fields(c.text) {
			assert.Contains(t, own+"\n"+quoted, word, name)
		}
	}
}

func TestParseMail(t *testing.T) {
	parse := func(raw string) *Mail {
		t.Helper()
		m, err := parseMail([]byte(strings.ReplaceAll(raw, "\n", "\r\n")))
		require.NoError(t, err)
		return m
	}
	m := parse("From: =?utf-8?q?Zo=C3=AB?= <Zoe@Example.COM>\nTo: Party <party+x@example.com>\nDelivered-To: other@example.com\nSubject: =?utf-8?q?Re:_AW:_Gr=C3=BC=C3=9Fe?=\nMessage-ID: <a@b>\nIn-Reply-To: <c@d>\nReferences: <e@f>\n <c@d>\n\nJa")
	assert.Equal(t, "zoe@example.com", m.From)
	assert.Equal(t, "Grüße", m.PlainSubject())
	assert.Equal(t, "a@b", m.MessageID)
	assert.Equal(t, []string{"c@d", "c@d", "e@f"}, m.Refs)
	assert.Contains(t, m.Recipients, "party+x@example.com")
	assert.Contains(t, m.Recipients, "other@example.com")

	assert.Equal(t, "Já, café", parse("Subject: x\nContent-Type: text/plain; charset=iso-8859-1\nContent-Transfer-Encoding: quoted-printable\n\nJ=E1, caf=E9").Text)
	assert.Equal(t, "Já", parse("Subject: x\n\nJ\xe1").Text, "no charset and not UTF-8")
	assert.Equal(t, "はい", parse("Subject: x\nContent-Type: text/plain; charset=iso-2022-jp\n\n\x1b$B$O$$\x1b(B").Text)
	assert.Equal(t, "Yes, both of us are coming", parse("Subject: x\nContent-Type: text/plain; format=flowed\n\nYes, both of \nus are coming").Text)

	// Apple Mail puts text before and after a photo.
	m = parse("Subject: x\nContent-Type: multipart/mixed; boundary=b\n\n--b\nContent-Type: text/plain\n\nYes\n--b\nContent-Type: image/png\nContent-Disposition: inline; filename=a.png\n\nx\n--b\nContent-Type: text/plain\n\nNo nuts\n--b--")
	assert.Equal(t, "Yes\nNo nuts", m.Text)
	assert.Equal(t, 1, m.Attachments)
	m = parse("Subject: x\nContent-Type: multipart/related; boundary=b\n\n--b\nContent-Type: text/html\n\n<p>Yes</p><script>no nuts</script><blockquote>old</blockquote>\n--b\nContent-Type: image/png\nContent-ID: <logo>\n\nx\n--b--")
	assert.Equal(t, "Yes", m.Text)
	assert.Equal(t, "> old", m.Quoted)
	assert.Equal(t, 1, m.Attachments, "a picture in a signature looks like any other")
	// Two versions that differ: the one with the allergy counts.
	m = parse("Subject: x\nContent-Type: multipart/alternative; boundary=b\n\n--b\nContent-Type: text/plain\n\nYes\n--b\nContent-Type: text/html\n\nYes, but no peanuts<br>\n--b--")
	assert.Equal(t, "Yes, but no peanuts", m.Text)
	// A text file is not what the guest wrote to us, and is not opened.
	m = parse("Subject: x\nContent-Type: text/plain\nContent-Disposition: attachment\n\nYes")
	assert.Empty(t, m.Text)
	assert.Equal(t, 1, m.Attachments)

	for _, subject := range []string{"Automatic reply: Dig", "Out of office", "Abwesenheitsnotiz: Dig", "Réponse automatique : Dig", "Re: Risposta automatica: x", "Automatyczna odpowiedź: x"} {
		assert.True(t, parse("Subject: "+subject+"\n\nx").MaybeRobot, subject)
	}
	assert.False(t, parse("Subject: Re: Dig\n\nx").MaybeRobot)
	assert.True(t, parse("Subject: Fwd: Dig\n\nx").Forwarded)
	assert.True(t, parse("Subject: x\nContent-Type: multipart/report; report-type=delivery-status; boundary=b\n\nx").Robot)
	assert.False(t, parse("Subject: x\nAuto-Submitted: no\n\nx").Robot)
	// Only the server that received the mail counts, and it writes at the top.
	assert.False(t, parse("Authentication-Results: mx; dmarc=pass\nAuthentication-Results: x; dmarc=fail\nSubject: x\n\nx").Spoofed)
}

func FuzzMail(f *testing.F) {
	for i, c := range []madeUp{{text: "Yes", language: "en"}, {text: "Ja, 3", language: "de"}, {text: "?", language: "fr"}, {text: "x\n> y", language: "pl"}, {text: "-- ", language: "tr"}} {
		c.line = i
		f.Add(asMail(c))
	}
	f.Fuzz(func(t *testing.T, raw []byte) {
		m, err := parseMail(raw)
		if err != nil {
			return
		}
		if _, err := (Builtin{}).Read(context.Background(), Request{Text: m.Text, GuestName: m.From}); err != nil {
			t.Fatal(err)
		}
		if strings.ContainsRune(m.Text, 0) {
			t.Fatal("a zero byte, which PostgreSQL refuses")
		}
	})
}
