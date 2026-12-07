// Package paths shortens and expands paths that start with the home folder.
package paths

import (
	"os"
	"path/filepath"
	"strings"
)

// Tildify writes the home folder as ~, as shells do. A folder that only starts
// with the same letters, like /Users/me-work for /Users/me, isn't shortened.
func Tildify(p string) string {
	return tildify(p, home())
}

// ExpandHome turns a leading ~ into the home folder.
func ExpandHome(p string) string {
	if home := home(); home != "" && (p == "~" || strings.HasPrefix(p, "~/")) {
		return filepath.Join(home, p[1:])
	}
	return p
}

func home() string {
	home, _ := os.UserHomeDir()
	return home
}

func tildify(p, home string) string {
	if home == "" {
		return p
	}
	if p == home {
		return "~"
	}
	if strings.HasPrefix(p, home+string(filepath.Separator)) {
		return "~" + p[len(home):]
	}
	return p
}
