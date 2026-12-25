package preview

import (
	"bytes"
	"html"
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

// noIndex keeps invitations out of search engines. Messaging apps ignore it.
const noIndex = `<meta name="robots" content="noindex" />`

var (
	titleTag = regexp.MustCompile(`(?is)<title[^>]*>.*?</title>\s*`)
	metaTag  = regexp.MustCompile(`(?is)<meta\s+(?:name|property)="(?:description|robots|og:[^"]*|twitter:[^"]*)"(?:"[^"]*"|[^">])*>\s*`)
	headEnd  = regexp.MustCompile(`(?i)</head\s*>`)
)

// shell is the app's page with a place for the tags of one invitation.
type shell struct {
	before, after []byte
	generic       []byte // The tags the page came with.
	fixed         []byte // The page unchanged, when it has no <head>.
}

func newShell(page []byte) shell {
	end := headEnd.FindIndex(page)
	if end == nil {
		return shell{fixed: page}
	}
	head, rest := page[:end[0]], page[end[0]:]
	at := len(head)
	if m := titleTag.FindIndex(head); m != nil {
		at = m[0]
	}
	var s shell
	keep := func(part []byte) []byte {
		for _, re := range []*regexp.Regexp{titleTag, metaTag} {
			for _, tag := range re.FindAll(part, -1) {
				s.generic = append(append(s.generic, bytes.TrimSpace(tag)...), '\n')
			}
			part = re.ReplaceAllLiteral(part, nil)
		}
		return part
	}
	s.before = keep(bytes.Clone(head[:at]))
	s.after = append(keep(bytes.Clone(head[at:])), rest...)
	return s
}

func (s shell) with(tags []byte) []byte {
	if s.fixed != nil || s.before == nil {
		return s.fixed
	}
	return bytes.Join([][]byte{s.before, tags, s.after}, nil)
}

// plain is the generic page, which says nothing about any event.
func (s shell) plain() []byte {
	return s.with(append(bytes.Clone(s.generic), noIndex+"\n"...))
}

// meta is what a link preview shows.
type meta struct {
	pageTitle   string
	title       string
	description string
	url         string
	image       string
	imageType   string
	imageAlt    string
}

func (m meta) tags() []byte {
	var b bytes.Buffer
	b.WriteString("<title>" + html.EscapeString(m.pageTitle) + "</title>\n")
	tag := func(kind, name, content string) {
		b.WriteString("\t\t<meta " + kind + `="` + name + `" content="` + html.EscapeString(content) + "\" />\n")
	}
	tag("name", "description", m.description)
	b.WriteString("\t\t" + noIndex + "\n")
	tag("property", "og:type", "website")
	tag("property", "og:site_name", "OpenRSVP")
	tag("property", "og:title", m.title)
	tag("property", "og:description", m.description)
	tag("property", "og:url", m.url)
	tag("property", "og:image", m.image)
	tag("property", "og:image:type", m.imageType)
	tag("property", "og:image:width", strconv.Itoa(Width))
	tag("property", "og:image:height", strconv.Itoa(Height))
	tag("property", "og:image:alt", m.imageAlt)
	tag("name", "twitter:card", "summary_large_image")
	b.WriteString("\t\t")
	return b.Bytes()
}

// oneLine makes organizer text safe for a single-line tag and limits its
// length in characters.
func oneLine(s string, limit int) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) && !unicode.IsSpace(r) {
			return -1
		}
		return r
	}, strings.ToValidUTF8(s, ""))
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > limit {
		s = strings.TrimSpace(string(r[:limit-1])) + "…"
	}
	return s
}
