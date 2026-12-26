package security

import (
	"bytes"
	"encoding/json"
	"html"
	"io"
	"net/http"
	"regexp"
	"strings"

	"github.com/microcosm-cc/bluemonday"
)

var (
	// strictPolicy strips all HTML tags.
	strictPolicy *bluemonday.Policy
	// messagePolicy allows limited HTML suitable for message bodies.
	messagePolicy *bluemonday.Policy

	emailRegexp = regexp.MustCompile(`^[a-zA-Z0-9._%+\-]+@[a-zA-Z0-9.\-]+\.[a-zA-Z]{2,}$`)
	phoneRegexp = regexp.MustCompile(`^\+[1-9]\d{1,14}$`)
)

func init() {
	strictPolicy = bluemonday.StrictPolicy()

	messagePolicy = bluemonday.NewPolicy()
	messagePolicy.AllowElements("b", "i", "em", "strong", "a", "br", "p", "ul", "ol", "li")
	messagePolicy.AllowAttrs("href").OnElements("a")
	messagePolicy.RequireNoFollowOnLinks(true)
}

// sanitizeStrictMaxPasses limits the loop in SanitizeStrict. Ordinary text
// reaches a fixed point on the first pass. Only deeply nested encoding needs
// more than two.
const sanitizeStrictMaxPasses = 5

// SanitizeStrict strips all HTML tags from the input string and returns plain
// text. Values stored through this function are rendered by escaping sinks, so
// the result keeps characters like the apostrophe in their decoded form.
//
// The sanitizer and the unescape step run together until the output stops
// changing. A single pass is not sufficient: bluemonday encodes the tags it
// finds, and an unescape after it turns "&lt;script&gt;" back into a live tag.
// That is the defect this loop closes.
//
// The exit condition is the security property. The loop stops only when a
// further sanitize and unescape leave the value unchanged, which can happen
// only when the value holds nothing the HTML tokenizer reads as a tag, even
// after every entity is decoded. A stripped tag cannot come back, because the
// sanitizer deletes those bytes and an unescape cannot recreate them.
//
// Text that does not converge inside the pass limit gets the escaped form,
// which is inert. The failure mode is therefore closed.
func SanitizeStrict(input string) string {
	// PostgreSQL cannot store NUL in a text, and nobody types one.
	s := strings.ReplaceAll(input, "\x00", "")
	for i := 0; i < sanitizeStrictMaxPasses; i++ {
		out := html.UnescapeString(strictPolicy.Sanitize(s))
		if out == s {
			return out
		}
		s = out
	}
	return strictPolicy.Sanitize(s)
}

// SanitizeMessage allows limited HTML for message bodies. Permitted elements
// are: b, i, em, strong, a (with href), br, p, ul, ol, li.
func SanitizeMessage(input string) string {
	return messagePolicy.Sanitize(input)
}

// ValidateEmail validates that the given string is a well-formed email address.
func ValidateEmail(email string) bool {
	if len(email) > 254 {
		return false
	}
	return emailRegexp.MatchString(email)
}

// ValidatePhone validates that the given string is in E.164 phone format
// (e.g. +14155552671).
func ValidatePhone(phone string) bool {
	return phoneRegexp.MatchString(phone)
}

// NormalizePhone strips the separators people routinely type or paste inside a
// phone number, so a guest can enter "+32 479 12 34 56" and still pass
// ValidatePhone while the stored value stays bare E.164. It deliberately does
// not infer a country code: a national number stays invalid.
func NormalizePhone(phone string) string {
	return strings.Map(func(r rune) rune {
		switch r {
		case ' ', '\t', '-', '.', '(', ')', '/',
			' ',                     // no-break space
			' ',                     // narrow no-break space
			' ',                     // thin space
			'‐', '‑', '‒', '–', '—', // hyphens and dashes
			'−': // minus sign
			return -1
		}
		return r
	}, strings.TrimSpace(phone))
}

// SanitizeMiddleware returns middleware that intercepts JSON request bodies
// and sanitizes all string values using the strict policy before passing the
// request to the next handler.
func SanitizeMiddleware() func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			contentType := r.Header.Get("Content-Type")
			if !strings.HasPrefix(contentType, "application/json") || r.Body == nil {
				next.ServeHTTP(w, r)
				return
			}

			body, err := io.ReadAll(r.Body)
			if err != nil {
				next.ServeHTTP(w, r)
				return
			}

			// Only process non-empty bodies that look like JSON.
			if len(body) == 0 {
				r.Body = io.NopCloser(bytes.NewReader(body))
				next.ServeHTTP(w, r)
				return
			}

			// Handlers read the first value and ignore what comes after it, so
			// that is what has to be clean.
			var data interface{}
			if err := json.NewDecoder(bytes.NewReader(body)).Decode(&data); err != nil {
				// If the body isn't valid JSON, pass it through unchanged.
				r.Body = io.NopCloser(bytes.NewReader(body))
				next.ServeHTTP(w, r)
				return
			}

			sanitized := sanitizeValue(data)
			newBody, err := json.Marshal(sanitized)
			if err != nil {
				// Fall back to the original body on marshal failure.
				r.Body = io.NopCloser(bytes.NewReader(body))
				next.ServeHTTP(w, r)
				return
			}

			r.Body = io.NopCloser(bytes.NewReader(newBody))
			r.ContentLength = int64(len(newBody))
			next.ServeHTTP(w, r)
		})
	}
}

// sanitizeValue recursively walks through a decoded JSON structure and
// sanitizes all string values using the strict policy.
func sanitizeValue(v interface{}) interface{} {
	switch val := v.(type) {
	case string:
		return SanitizeStrict(val)
	case map[string]interface{}:
		out := make(map[string]interface{}, len(val))
		for k, v2 := range val {
			out[strings.ReplaceAll(k, "\x00", "")] = sanitizeValue(v2)
		}
		return out
	case []interface{}:
		for i, v2 := range val {
			val[i] = sanitizeValue(v2)
		}
		return val
	default:
		return v
	}
}
