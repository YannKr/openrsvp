package reply

import (
	"crypto/rand"
	"fmt"
	"net/mail"
	"net/url"
	"regexp"
	"strings"
)

// tokenMark is where the token of a guest goes in REPLY_ADDRESS.
const tokenMark = "{token}"

// tokenLen is the length of a token: 26 letters of base32, or 130 random bits.
const tokenLen = 26

// Address is the address that guests answer to, as set in REPLY_ADDRESS. With
// {token} in it, each guest gets an address of their own. Without, the mailbox
// has only one address, and a reply is told apart by the mail it answers.
type Address struct {
	before, after string
	tagged        bool
	pattern       *regexp.Regexp // the whole address
	inText        *regexp.Regexp
	links         *regexp.Regexp // to the pages of a guest, set by NewService
}

// ParseAddress reads REPLY_ADDRESS, such as "party+{token}@example.com" or
// "{token}@reply.example.com".
func ParseAddress(s string) (*Address, error) {
	s = strings.ToLower(strings.TrimSpace(s))
	a := &Address{}
	a.before, a.after, a.tagged = strings.Cut(s, tokenMark)
	sample := a.For(strings.Repeat("a", tokenLen))
	parsed, err := mail.ParseAddress(sample)
	if err != nil || parsed.Address != sample || strings.Contains(a.after, tokenMark) {
		return nil, fmt.Errorf("%q is not an email address, with or without %s in it", s, tokenMark)
	}
	local, _, _ := strings.Cut(sample, "@")
	if a.tagged && !strings.Contains(a.after, "@") {
		return nil, fmt.Errorf("%s must be before the @", tokenMark)
	}
	if len(local) > 64 {
		return nil, fmt.Errorf("the part before the @ is too long: with a token of %d letters it must fit in 64", tokenLen)
	}
	if a.tagged {
		a.inText = regexp.MustCompile(`(?i)` + regexp.QuoteMeta(a.before) + `[a-z2-7]{26}` + regexp.QuoteMeta(a.after))
		a.pattern = regexp.MustCompile(`^` + regexp.QuoteMeta(a.before) + `([a-z2-7]{26})` + regexp.QuoteMeta(a.after) + `$`)
	}
	return a, nil
}

// For returns the address of the guest with this token.
func (a *Address) For(token string) string {
	if !a.tagged {
		return a.before
	}
	return a.before + token + a.after
}

// Token returns the token in an address, or "" if it is not one of ours. Mail
// servers may change the case of an address, so a token has only small letters.
func (a *Address) Token(address string) string {
	if !a.tagged {
		return ""
	}
	if m := a.pattern.FindStringSubmatch(strings.ToLower(address)); m != nil {
		return m[1]
	}
	return ""
}

// Own reports whether an address belongs to this mailbox.
func (a *Address) Own(address string) bool {
	address = strings.ToLower(address)
	if !a.tagged {
		return address == a.before
	}
	return a.Token(address) != "" || address == strings.TrimRight(a.before, "+-_.=")+a.after
}

// newToken returns a random token.
func newToken() string {
	return strings.ToLower(rand.Text())
}

// A mailbox with one address needs another way to tell who answers, for mail
// programs that do not say which mail they answer. The code stands in the email
// and comes back in the quoted text.
var codeInText = regexp.MustCompile(`\[code[ \x{a0}]([a-z2-7]{26})\]`)

func codeFor(token string) string { return "[code " + token + "]" }

// linksTo finds the links in our emails: whoever has one can open or change the
// RSVP. Some mail programs put a link into one of their own.
func linksTo(baseURL string) *regexp.Regexp {
	u, err := url.Parse(baseURL)
	if err != nil || u.Hostname() == "" {
		return nil
	}
	return regexp.MustCompile(`(?i)https?(?:://|%3A%2F%2F)(?:[^\s<>"]*?(?:://|%3A%2F%2F))?` + regexp.QuoteMeta(u.Hostname()) +
		`(?:(?::|%3A)\d+)?(?:(?:/|%2F)[\w.~-]+)*?(?:/|%2F)(?:r|i|unsubscribe)(?:/|%2F|\?|%3F)[^\s<>",;)\]]*`)
}

// hide takes the secrets of the guest out of a text that is kept and that a model
// may read. Quoted mail has the reply address in it, or the code, and links.
func (a *Address) hide(text, rsvpToken string) string {
	if a.links != nil {
		text = a.links.ReplaceAllString(text, "[link]")
	}
	if rsvpToken != "" {
		text = strings.ReplaceAll(text, rsvpToken, "…")
	}
	text = codeInText.ReplaceAllString(text, "")
	if a.tagged {
		text = a.inText.ReplaceAllString(text, a.before+"…"+a.after)
	}
	return text
}
