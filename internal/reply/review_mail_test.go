package reply

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const testHead = "From: a@b.de\r\nTo: x@y.z\r\nMIME-Version: 1.0\r\n"

// Whatever is left out of a mail must be noticed.
func TestNothingIsCutSilently(t *testing.T) {
	const nuts = "I am severely allergic to peanuts"
	picture := strings.Repeat("QUJD", 80000)
	parts := testHead + "Content-Type: multipart/mixed; boundary=q\r\n\r\n--q\r\nContent-Type: text/plain\r\n\r\nYes, I'll be there!\r\n"
	many := parts + strings.Repeat("--q\r\nContent-Type: image/png\r\nContent-Id: <x>\r\nContent-Disposition: inline\r\n\r\nxx\r\n", 70)
	for name, raw := range map[string]string{
		"a big picture in the text":  testHead + "Content-Type: text/html\r\n\r\n<p>Yes, I'll be there!</p><img src=\"data:image/png;base64," + picture + "\"><p>" + nuts + "</p>",
		"many parts":                 many + "--q\r\nContent-Type: text/plain\r\n\r\n" + nuts + "\r\n--q--\r\n",
		"deep HTML":                  testHead + "Content-Type: text/html\r\n\r\n<p>Yes, I'll be there!</p>" + strings.Repeat("<div>", 600) + nuts,
		"a lot of space":             testHead + "\r\nYes, I'll be there!\r\n" + strings.Repeat(" \r\n", 100000) + nuts,
		"broken quoted-printable":    testHead + "Content-Transfer-Encoding: quoted-printable\r\n\r\nYes, I'll be there!\r\nPS =) " + nuts + "\r\n",
		"broken base64":              testHead + "Content-Transfer-Encoding: base64\r\n\r\nWWVzI",
		"parts in parts":             testHead + strings.Repeat("Content-Type: multipart/mixed; boundary=q\r\n\r\n--q\r\n", 12) + "Content-Type: text/plain\r\n\r\n" + nuts + "\r\n--q--",
		"the end of a part is gone":  parts + "--q\r\nContent-Type: text/plain\r\n\r\nand",
		"an unknown transfer coding": testHead + "Content-Transfer-Encoding: x-uuencode\r\n\r\nYes",
	} {
		m, err := parseMail([]byte(raw))
		require.NoError(t, err, name)
		assert.True(t, m.Cut || mentionsHealth(m.Text), "%s: %.80q", name, m.Text)
	}
	m, err := parseMail([]byte(testHead + "\r\nYes, I'll be there!"))
	require.NoError(t, err)
	assert.False(t, m.Cut)

	// A picture in the text can be a photo of a doctor's note.
	m, err = parseMail([]byte(parts + "--q\r\nContent-Type: image/jpeg; name=allergy.jpg\r\nContent-Id: <x>\r\nContent-Disposition: inline\r\n\r\nxx\r\n--q--\r\n"))
	require.NoError(t, err)
	assert.Equal(t, 1, m.Attachments)
	m, err = parseMail([]byte(testHead + "Content-Type: text/html\r\n\r\n<p>Yes, I'll be there <img alt=\"with no nuts\"></p>"))
	require.NoError(t, err)
	assert.Contains(t, m.Text, "with no nuts")
}

func TestHugeMailsTakeLittleTime(t *testing.T) {
	address, err := ParseAddress("party@example.com")
	require.NoError(t, err)
	s := &Service{address: address}
	folded := "From: x@y.z\r\nTo: party@example.com\r\nX: a\r\n" + strings.Repeat(" a\n", 170000/lessForRace)
	for name, work := range map[string]func(){
		"header": func() { s.forGuest([]byte(folded)) },
		"folded": func() { _, _ = parseMail([]byte(folded + "\r\nhi")) },
		"received": func() {
			_, _ = parseMail([]byte("From: x@y.z\r\n" + strings.Repeat("Received: from a@b.c\r\n", 20000/lessForRace) + "\r\nhi"))
		},
		"short lines":  func() { _, _ = parseMail([]byte(testHead + "\r\n" + strings.Repeat("a.\n", 300000/lessForRace))) },
		"attributions": func() { _, _ = parseMail([]byte(testHead + "\r\n" + strings.Repeat("wrote:\n\n", 130000/lessForRace))) },
		"nested HTML": func() {
			_, _ = parseMail([]byte(testHead + "Content-Type: text/html\r\n\r\n" + strings.Repeat("<b><a>", 42000/lessForRace)))
		},
		"nested tables": func() {
			_, _ = parseMail([]byte(testHead + "Content-Type: text/html\r\n\r\n" + strings.Repeat("<table><b>", 25000/lessForRace)))
		},
		"sentences": func() { readText(t, strings.Repeat("a. ", maxBody/3/lessForRace)) },
	} {
		start := time.Now()
		work()
		// Each takes less than a second. Work that grows with the square of the
		// mail takes minutes.
		assert.Less(t, time.Since(start), 15*time.Second, name)
		t.Log(name, fmt.Sprint(time.Since(start).Round(time.Millisecond)))
	}
}
