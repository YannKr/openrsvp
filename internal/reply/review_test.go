package reply

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// These replies come from an independent review that broke the first version of
// the reader. A suggestion may be empty, but it must not be wrong.

func TestAWishIsNoAnswer(t *testing.T) {
	for _, text := range []string{
		"Vielen Dank für die Einladung! Wir wären so gerne gekommen.", "Merci pour l'invitation, j'aurais tellement aimé venir !",
		"Gracias por la invitación, me hubiera encantado ir.", "Grazie mille per l'invito, mi sarebbe piaciuto molto venire.",
		"Bedankt voor de uitnodiging! Ik was heel graag gekomen.", "Tack för inbjudan! Jag hade så gärna kommit.",
		"Davet için teşekkürler, gelmeyi çok isterdim.", "Adorava ter ido, obrigada!", "Chętnie bym przyszła, dziękuję.",
		"We would have loved to come, thanks!", "We would love to come! Thank you for inviting us.", "Me encantaría.", "Thanks! I would like to come.",
		"I'd like to. Have to work though.",
	} {
		r := readText(t, text)
		assert.Empty(t, r.Status, text)
		assert.False(t, r.Clear, text)
	}
	assert.Equal(t, "declined", readText(t, "I'd love to come but I can't.").Status)
}

func TestHeadCountsAreNeverGuessed(t *testing.T) {
	two := []string{
		"Yes, just me and my husband.", "Ja, nur ich und meine Frau!", "Oui, juste moi et mon mari.", "Sí, solo yo y mi novia.",
		"Sim, só eu e o meu marido", "Sì, solo io e mia moglie", "Tak, tylko ja i mąż", "Ja, bara jag och min man", "Ja, alleen ik en mijn man",
		"Evet, sadece ben ve eşim", "Yes, me and a friend, just the two of us",
	}
	for _, text := range two {
		r := readText(t, text)
		assert.Equal(t, "attending", r.Status, text)
		assert.Equal(t, 2, r.Total, text)
	}
	for _, text := range []string{
		"Count us in!", "Yes!", "Oui", "Gern! Wir freuen uns schon riesig.", "We'll be there!", "Yes, the two of us and a friend",
		"There will be 4 of us plus 2 kids", "4 people and 2 children", "Yes. My wife too", "On vient, mais sans les enfants",
		"Yes! We can't wait to see you all!", "We're coming with a friend", "Yes, with the kids", "Ci siamo tutti",
		"I'll be there with my sister and her dog", "Yes, I'll be there. Is Tom invited too?", "I'm coming. Mia is allergic to nuts, she is with me.",
		"Yes, 2 or 3 of us", "Yes, there will be 4 of us. No, 5.",
	} {
		assert.Zero(t, readText(t, text).Total, text)
	}
	assert.Equal(t, 1, readText(t, "I'll be there!").Total)
	assert.Equal(t, 1, readText(t, "Yes, just me").Total)
	assert.Equal(t, 4, readText(t, "Yes, there will be 4 of us, 2 adults and 2 kids").Total)
}

func TestDoubtLeavesTheAnswerEmpty(t *testing.T) {
	for _, text := range []string{
		"Oh wonderful. I wouldn't miss it for the world. Not.", "Yes! Wait, no, that's the weekend we move.", "No, of course I'm coming!",
		"I said yes but now I can't, sorry", "Nein, das lasse ich mir nicht entgehen!", "No, no puedo faltar, ahí estaré", "Yes, not",
		"Only if it doesn't rain", "Yes to the cake, no to the party", "Well, I will be there in spirit.", "We're in! Well, I am, Mark isn't.",
		"Not sure yet, maybe Tom comes instead of me", "O marido vai, eu não", "Mein Mann kommt, ich leider nicht.", "Tom says he can come but I can't",
		"I can come on Sunday but not on Saturday.", "Yes, I got the invitation, thanks. I'll check with my partner.",
		"We will be there unless the baby comes early", "I can come if there are no nuts", "Yes. But Tom is ill, so we can't", "Si puedo, voy.",
		"Ich komme, wenn ich einen Babysitter finde.", "Hayır demem mümkün mü, geliyorum", "Good. I'm out.",
	} {
		r := readText(t, text)
		if text == "Good. I'm out." {
			assert.NotEqual(t, "attending", r.Status, text)
			continue
		}
		assert.Empty(t, r.Status, text)
		assert.False(t, r.Clear, text)
	}
}

// "No" is not always a refusal.
func TestANoThatMeansYesIsNoRefusal(t *testing.T) {
	for _, text := range []string{
		"No way I'd miss that!", "No, of course I'm coming!", "No worries, we'll be there", "Klar komme ich, war doch nie die Frage",
		"Nein, das lasse ich mir nicht entgehen!", "Ich komme nicht allein, sondern zu dritt", "Doch, wir kommen!", "Non mais bien sûr que je viens !",
		"No me lo pierdo, somos dos", "No, no puedo faltar, ahí estaré", "Ma certo, come no!", "Nee joh, natuurlijk kom ik",
		"Nie ma mowy, żebym to przegapił!", "Nej men vad kul, klart vi kommer", "Hayır demem mümkün mü, geliyorum", "My wife can't come but I will",
		"I can't. Wait to see you!", "Me and the kids, yes. My husband is away.", "No problem",
	} {
		assert.NotEqual(t, "declined", readText(t, text).Status, text)
	}
}
