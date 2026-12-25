package designs

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The pictures and the list are made from the web app's files. A design that
// changed there needs `npm run designs`.
func TestMadeFromTheCurrentDrawings(t *testing.T) {
	const version = 1 // VERSION in web/scripts/designs.mjs
	paths, err := filepath.Glob("../../web/src/lib/designs/*.json")
	require.NoError(t, err)
	assert.Len(t, All(), len(paths), "run npm run designs in web/")
	for _, path := range paths {
		id := strings.TrimSuffix(filepath.Base(path), ".json")
		data, err := os.ReadFile(path)
		require.NoError(t, err)
		var described struct {
			Name      string
			Colorways []struct {
				Colorway
				D []string
			}
			Wide struct{ Box [4]float64 }
		}
		require.NoError(t, json.Unmarshal(data, &described), id)
		drawing, err := os.ReadFile("../../web/static/designs/" + id + ".wide.svg")
		require.NoError(t, err)

		var colors [][]string
		for _, c := range described.Colorways {
			colors = append(colors, c.D)
		}
		key, err := json.Marshal([]any{version, colors})
		require.NoError(t, err)
		sum := sha256.Sum256(bytes.Join([][]byte{key, drawing}, nil))

		d := Find(id)
		if !assert.NotNil(t, d, "%s: run npm run designs in web/", id) {
			continue
		}
		assert.Equal(t, hex.EncodeToString(sum[:8]), d.Source, "%s: run npm run designs in web/", id)
		assert.Equal(t, described.Name, d.Name, id)
		assert.Equal(t, described.Wide.Box, d.Box, id)
		require.Len(t, d.Colorways, len(described.Colorways), id)
		for i, c := range described.Colorways {
			assert.Equal(t, c.Colorway, d.Colorways[i], id)
		}
	}
}
