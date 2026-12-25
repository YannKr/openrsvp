package reply

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func readText(t *testing.T, text string, asked Ask) *Reading {
	t.Helper()
	r, err := Builtin{}.Read(context.Background(), Request{Text: text, GuestName: "Anna Berg", Asked: asked})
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
		assert.False(t, readText(t, text, AskNothing).Clear, "%q", text)
	}
}

func TestBuiltinUnderstandsAnAnswerToItsQuestion(t *testing.T) {
	for text, total := range map[string]int{"3": 3, "three": 3, "Just me": 1, "3 people": 3, "2 adults and 1 child": 3, "zwei": 2, "4!": 4, "nous serons 2": 2} {
		r := readText(t, text, AskCount)
		assert.True(t, r.Clear, "%q %v", text, r.Unclear)
		assert.Equal(t, total, r.Total, text)
	}
	assert.False(t, readText(t, "3", AskNothing).Clear)
	assert.False(t, readText(t, "300", AskCount).Clear)
	assert.False(t, readText(t, "3 or 4", AskCount).Clear)
	assert.True(t, readText(t, "Yes", AskComing).Clear)
}

func TestBuiltinNamesAreAGuess(t *testing.T) {
	r := readText(t, "I'm coming with Tom and José María!", AskNothing)
	assert.False(t, r.Clear)
	assert.Equal(t, "attending", r.Status)
	require.NotEmpty(t, r.People)
	assert.Equal(t, "Tom", r.People[0].Name)
	assert.Contains(t, r.Unclear, ReasonNames)
}

func TestHealthKeepsTheGuestsWords(t *testing.T) {
	r := readText(t, "Yes, we're all coming! Mia can't have nuts (she carries an EpiPen). See you there.", AskNothing)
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
