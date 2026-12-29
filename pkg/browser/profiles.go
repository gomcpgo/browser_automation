package browser

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// staleProfileAge protects the folder of a browser that is still starting and
// is not in the process list yet.
const staleProfileAge = 10 * time.Minute

// removeStaleProfiles deletes the Chrome profile folders under root that no
// running process uses. A server that is killed outright cannot remove its
// folder, so they pile up. Other programs keep their profiles under the same
// root, which is why only folders missing from every command line are removed.
func removeStaleProfiles(root string) {
	out, err := exec.Command("ps", "-axww", "-o", "command=").Output()
	if err != nil {
		// Without the process list there is no telling what is in use.
		return
	}
	for _, dir := range staleProfiles(root, string(out)) {
		os.RemoveAll(dir)
	}
}

// staleProfiles lists the folders under root that are old enough and are not
// named in commands, the command lines of all running processes.
func staleProfiles(root, commands string) []string {
	entries, _ := os.ReadDir(root)
	var stale []string
	for _, entry := range entries {
		info, err := entry.Info()
		if err != nil || !entry.IsDir() || time.Since(info.ModTime()) < staleProfileAge {
			continue
		}
		dir := filepath.Join(root, entry.Name())
		if !strings.Contains(commands, dir) {
			stale = append(stale, dir)
		}
	}
	return stale
}
