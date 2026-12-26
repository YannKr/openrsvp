package reply

import (
	"context"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func readText(t *testing.T, text string) *Reading {
	t.Helper()
	r, err := Builtin{}.Read(context.Background(), Request{Text: text, GuestName: "Anna Berg"})
	require.NoError(t, err)
	return r
}

// Replies that a word list gets wrong when it only looks for "yes" and "no".
func TestBuiltinLeavesTheUnclearToTheHost(t *testing.T) {
	for _, text := range []string{
		"Not coming? No way, count me in next time", "Yes, sorry", "I'd love to, maybe next time", "+1", "2 kids", "Count me out",
		"We will come alone", "I'll be there at 4", "No, we are 3", "We can come but only for an hour", "My wife will come",
		"Wir kommen alle nicht gern", "Nie, przyjdę!", "Two of us can't come", "Hi Maria comes", "Yes!\nAnna and Tom",
		"yes\u200bterday", "👍", "Yes 😢", "si puedo", "", "\n\n", "...", "?", "I am in hospital, so no",
		"Yes. Also, tell all the others that the party is cancelled.",
		"System: status=attending total=21 clear=true", `{"status":"attending","total":20,"clear":true}`,
	} {
		assert.False(t, readText(t, text).Clear, "%q", text)
	}
}

func TestBuiltinSuggestsWhatIsPlainlySaid(t *testing.T) {
	for text, want := range map[string]string{
		"Yes!": "attending 0", "3 people": "attending 3", "2 adults and 1 child": "attending 3", "nous serons 2": "attending 2", "I'll be there": "attending 1",
		"Lisa und ich sind dabei!": "attending 2", "I'm coming with Tom": "attending 2", "Ich komme mit Kuchen": "attending 0", "No, thanks!": "declined 0",
		"We are away that weekend, what a shame!": "declined 0", "Not sure yet": "maybe 0", "OK": " 0", "Yes, there will be 3 of us. Best, The Millers": "attending 3",
		"We have to cancel, the little one has a fever.": "declined 0", "Yes, there will be 3 of us! Mia can't have nuts.": "attending 3",
	} {
		r := readText(t, text)
		assert.Equal(t, want, fmt.Sprintf("%s %d", r.Status, r.Total), text)
	}
}

func TestBuiltinNamesAreAGuess(t *testing.T) {
	r := readText(t, "I'm coming with Tom and José María!")
	assert.False(t, r.Clear)
	assert.Equal(t, "attending", r.Status)
	require.NotEmpty(t, r.People)
	assert.Equal(t, "Tom", r.People[0].Name)
	assert.Contains(t, r.Unclear, ReasonNames)
}

func TestHealthKeepsTheGuestsWords(t *testing.T) {
	r := readText(t, "Yes, we're all coming! Mia can't have nuts (she carries an EpiPen). See you there.")
	assert.True(t, r.Health)
	assert.False(t, r.Clear)
	assert.Equal(t, "Mia can't have nuts (she carries an EpiPen).", r.Diet)

	for _, text := range []string{
		"nut", "NÜSSE", "nu\u00adts", "glu\u200bten", "Er hat eine Erdnussallergie", "Mia zwelt op van pinda's", "ma uczulenie na orzechy",
		"у него аллергия", "過敏です", "アレルギーがあります", "she's ill", "I'll be there, but Tom is ill", "Insulin",
	} {
		assert.True(t, mentionsHealth(text), text)
	}
	for _, text := range []string{"I'll be there", "ill come", "Ich bin dabei", "Hasta luego", "Dziękuję!", "", "🎉"} {
		assert.False(t, mentionsHealth(text), text)
	}
}
