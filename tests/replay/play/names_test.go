package play

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestInOrder(t *testing.T) {
	const one, two = "0198c1a2-0000-7000-8000-000000000001", "0198c1a2-0000-7000-8000-000000000002"
	entry := func(id, name, second string) string {
		return `{"id":"` + id + `","name":"` + name + `","createdAt":"` + second + `"}`
	}
	var n names
	for given, want := range map[string]string{
		// Only entries of the same second change places, whatever their random ids.
		"[" + entry(one, "b", "x") + "," + entry(two, "a", "x") + "]": "[" + entry(two, "a", "x") + "," + entry(one, "b", "x") + "]",
		"[" + entry(one, "b", "y") + "," + entry(two, "a", "x") + "]": "[" + entry(one, "b", "y") + "," + entry(two, "a", "x") + "]",
		// Everything else stays as it is.
		`{"b":"<\u003c","a":[2,1]}` + "\n": `{"b":"<\u003c","a":[2,1]}` + "\n",
		`[]`:                               `[]`,
		`{`:                                `{`,
		"Name,Email\n":                     "Name,Email\n",
	} {
		assert.Equal(t, want, n.inOrder(given))
	}
}

func TestNames(t *testing.T) {
	var n names
	n.give("0198c1a2-0000-7000-8000-000000000001", "A.id")
	n.give("aB3dE5gH", "A.share")
	assert.Equal(t, "/i/‹A.share›?e=‹A.id›&x=‹id› Birthday 20270101",
		n.in("/i/aB3dE5gH?e=0198c1a2-0000-7000-8000-000000000001&x=0123456789abcdef0123456789abcdef Birthday 20270101"))
}
