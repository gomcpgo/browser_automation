package browser

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestStaleProfiles(t *testing.T) {
	root := t.TempDir()
	old := time.Now().Add(-2 * staleProfileAge)
	for _, name := range []string{"leaked", "in-use", "starting"} {
		dir := filepath.Join(root, name)
		if err := os.Mkdir(dir, 0755); err != nil {
			t.Fatal(err)
		}
		if name != "starting" {
			if err := os.Chtimes(dir, old, old); err != nil {
				t.Fatal(err)
			}
		}
	}
	commands := "/usr/bin/chrome --headless --user-data-dir=" + filepath.Join(root, "in-use") + " --no-first-run\n"

	got := staleProfiles(root, commands)
	if len(got) != 1 || got[0] != filepath.Join(root, "leaked") {
		t.Fatalf("expected only the leaked folder, got %v", got)
	}
	if got := staleProfiles(filepath.Join(root, "missing"), commands); len(got) != 0 {
		t.Fatalf("a missing root must give nothing, got %v", got)
	}
}
