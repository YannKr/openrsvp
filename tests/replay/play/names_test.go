package play

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestInOrder(t *testing.T) {
	for given, want := range map[string]string{
		// Only entries of the same second change places.
		`[{"id":"2","createdAt":"x"},{"id":"1","createdAt":"x"}]`: `[{"id":"1","createdAt":"x"},{"id":"2","createdAt":"x"}]`,
		`[{"id":"2","createdAt":"y"},{"id":"1","createdAt":"x"}]`: `[{"id":"2","createdAt":"y"},{"id":"1","createdAt":"x"}]`,
		`{"d":{"answers":[{"id":"1","questionId":"r","createdAt":"x"},{"id":"2","questionId":"q","createdAt":"x"}]}}` + "\n"://
		`{"d":{"answers":[{"id":"2","questionId":"q","createdAt":"x"},{"id":"1","questionId":"r","createdAt":"x"}]}}` + "\n",
		// Everything else stays as it is.
		`{"b":"<\u003c","a":[2,1]}` + "\n": `{"b":"<\u003c","a":[2,1]}` + "\n",
		`[]`:                               `[]`,
		`{`:                                `{`,
		"Name,Email\n":                     "Name,Email\n",
	} {
		assert.Equal(t, want, inOrder(given))
	}
}

func TestNames(t *testing.T) {
	var n names
	n.give("0198c1a2-0000-7000-8000-000000000001", "A.id")
	n.give("aB3dE5gH", "A.share")
	assert.Equal(t, "/i/‹A.share›?e=‹A.id›&x=‹id› Birthday 20270101",
		n.in("/i/aB3dE5gH?e=0198c1a2-0000-7000-8000-000000000001&x=0123456789abcdef0123456789abcdef Birthday 20270101"))
}
