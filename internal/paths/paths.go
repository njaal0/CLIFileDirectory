// Package paths prepares paths for showing to the user.
package paths

import (
	"os"
	"path/filepath"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// Tildify writes the home folder as ~, as shells do. A folder that only starts
// with the same letters, like /Users/me-work for /Users/me, isn't shortened.
func Tildify(p string) string {
	return tildify(p, home())
}

// Printable replaces control characters with "·". File names can contain
// them, but a line break would break the layout, and an escape sequence
// would be a command to the terminal instead of text.
func Printable(s string) string {
	if strings.IndexFunc(s, unicode.IsControl) < 0 {
		return s
	}
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return '·'
		}
		return r
	}, s)
}

// Compose writes letters like å as one character. Files made on a Mac can have
// it as an a followed by a ring, which looks the same but isn't equal. It's for
// showing and comparing only: the disk may need the name as it was.
func Compose(s string) string { return norm.NFC.String(s) }

// Fold prepares text for comparing without regard to case or how letters like
// å are written.
func Fold(s string) string { return strings.ToLower(Compose(s)) }

// Display prepares a path for a message: shortened and printable.
func Display(p string) string { return Printable(Tildify(p)) }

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
