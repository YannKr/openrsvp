package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yannkr/openrsvp/tests/replay/play"
)

func TestSameNumberSameParty(t *testing.T) {
	assert.Equal(t, play.New(7), play.New(7))
	assert.NotEqual(t, play.New(7).Steps, play.New(8).Steps)
}

func kindsOf(differences []difference) (kinds []string) {
	for _, d := range differences {
		kinds = append(kinds, d.kind)
	}
	return kinds
}

func same(s string) string { return s }

func TestDiffNotes(t *testing.T) {
	old := []play.Note{
		{Step: 1, What: "GET /api/v1/events/{A.id}", Lines: []string{"status = 200", "json.title = 1", "json.gone = 1", "json bytes = a"}},
		{Step: 1, What: "email to a@mail.example: Hi", Lines: []string{"plain | Hi", "plain | see you"}},
		{Step: 2, What: "email to b@mail.example: Bye", Lines: []string{"plain | Bye"}},
		{Step: 3, What: "RULE one", Lines: []string{"broken = x"}},
	}
	now := []play.Note{
		{Step: 1, What: "GET /api/v1/events/{A.id}", Lines: []string{"status = 200", "json.title = 2", "json bytes = b"}},
		{Step: 1, What: "email to a@mail.example: Hi", Lines: []string{"plain | Hi", "plain | good bye"}},
		{Step: 4, What: "email to b@mail.example: Bye", Lines: []string{"plain | Bye"}},
		{Step: 3, What: "RULE two", Lines: []string{"broken = y"}},
	}

	all, broken := diffNotes(old, now, same, false)

	assert.Equal(t, []string{
		"GET /api/v1/events/{id}: json.title changed",
		"GET /api/v1/events/{id}: json.gone gone",
		"email to a guest: Hi: plain, 1 lines gone and 1 new: - see you + good bye",
		"email to a guest: Bye: sent at another time",
		"RULE one" + fixed,
		"RULE two",
	}, kindsOf(all))
	assert.Empty(t, broken)

	all, broken = diffNotes(old, old, same, false)
	assert.Empty(t, all)
	assert.Equal(t, []string{"RULE one: broken in both versions"}, kindsOf(broken))
}

func TestEntriesOfAListAreOneDifference(t *testing.T) {
	var gone []string
	for _, field := range []string{"id", "name", "email", "phone"} {
		gone = append(gone, "json.data[]."+field+" = 1")
	}
	assert.Equal(t, []string{"GET /x: json.data[] entries gone"}, kindsOf(diffLines(1, "GET /x", gone, nil, same)))
}

func TestLineDiff(t *testing.T) {
	gone, came := lineDiff([]string{"a", "b", "c", "d"}, []string{"a", "c", "x", "d"})
	assert.Equal(t, []string{"b"}, gone)
	assert.Equal(t, []string{"x"}, came)
}

func TestReadChanges(t *testing.T) {
	file := filepath.Join(t.TempDir(), "changes.txt")
	write := func(text string) { require.NoError(t, os.WriteFile(file, []byte(text), 0o644)) }

	write("# note\ncompare with v1.2.3\n\nBecause of\nthis\n    GET *: status changed\n    stop: b (x)\nAnd that\n    c\n")
	c, err := readChanges(file)
	require.NoError(t, err)
	assert.Equal(t, "v1.2.3", c.release)
	require.NotNil(t, c.find("GET /events: status changed"))
	assert.Equal(t, "Because of this", c.find("GET /events: status changed").why)
	assert.True(t, c.find("b (x)").stop)
	assert.Equal(t, "And that", c.find("c").why)
	assert.Nil(t, c.find("cc"))

	write("compare with v1\n    c\n")
	_, err = readChanges(file)
	assert.ErrorContains(t, err, "say why first")
}

func TestChangesFileCanBeRead(t *testing.T) {
	c, err := readChanges("changes.txt")
	require.NoError(t, err)
	assert.NotEmpty(t, c.release)
}
