package database

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yannkr/openrsvp/internal/config"
)

// App stores and Docker create the data folder as root, and OpenRSVP does not
// run as root. The error must say what to do.
func TestUnwritableDataFolder(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root can write everywhere")
	}
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o555); err != nil {
		t.Fatal(err)
	}
	_, err := newSQLite(&config.Config{DBDSN: filepath.Join(dir, "openrsvp.db")})
	if err == nil || !strings.Contains(err.Error(), "chown") || !strings.Contains(err.Error(), dir) {
		t.Fatalf("got %v", err)
	}
}
