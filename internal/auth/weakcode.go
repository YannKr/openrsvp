package auth

import (
	"fmt"
	"strings"
)

const (
	// minSetupCodeLen is the shortest SETUP_CODE that is accepted. It does not
	// expire while nobody uses it, so it must be too long to guess.
	minSetupCodeLen = 12
	// minDistinct is the smallest number of different characters.
	minDistinct = 6
	// minUnusual is how much must be left after taking the words out.
	minUnusual = 8
)

// commonWords are in many passwords, or come to mind for this one. Longer words
// come first.
var commonWords = normalizeAll(
	"administrator", "invitation", "homeassistant", "changeme", "password",
	"passwort", "openrsvp", "birthday", "umbrella", "default", "example",
	"letmein", "welcome", "wedding", "dragon", "monkey", "football", "master",
	"invite", "qwertyuiop", "asdfghjkl", "zxcvbnm", "qwertz", "qwerty", "azerty",
	"secret", "docker", "umbrel", "casaos", "server", "runtipi", "truenas",
	"unraid", "coolify", "party", "admin", "event", "guest", "setup", "sample",
	"rsvp", "code", "test", "home", "pass", "user", "root", "login", "owner",
	"open", "hello", "love", "1q2w3e4r5t", "1q2w3e4r", "q1w2e3r4",
)

// weakSetupCode says what makes a code easy to guess, or "".
func weakSetupCode(code string) string {
	code = normalizeCode(code)
	if len(code) < minSetupCodeLen {
		return fmt.Sprintf("it needs at least %d letters or digits", minSetupCodeLen)
	}
	distinct := map[rune]bool{}
	for _, r := range code {
		distinct[r] = true
	}
	if len(distinct) < minDistinct {
		return "it repeats a few characters"
	}
	for period := 1; period <= len(code)/2; period++ {
		if code[period:] == code[:len(code)-period] {
			return "it repeats itself"
		}
	}
	steps := 0
	for i := 1; i < len(code); i++ {
		if d := int(code[i]) - int(code[i-1]); d >= -1 && d <= 1 {
			steps++
		}
	}
	if steps*2 >= len(code)-1 {
		return "it follows a sequence such as 123456"
	}
	rest := code
	for _, word := range commonWords {
		rest = strings.ReplaceAll(rest, word, "")
	}
	if len(rest) < minUnusual {
		return "it is made of common words"
	}
	return ""
}

func normalizeAll(words ...string) []string {
	for i, word := range words {
		words[i] = normalizeCode(word)
	}
	return words
}
