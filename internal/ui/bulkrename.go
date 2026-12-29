package ui

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/njaal0/CLIFileDirectory/internal/fs"
	"github.com/njaal0/CLIFileDirectory/internal/paths"
)

// These are replaced in tests to simulate a slow disk.
var (
	writeNames  = writeNamesFile
	writeText   = writeTextFile
	checkNames  = fs.CheckRenames
	startRename = fs.StartRenames
)

// bulkRename is about giving several items in dir new names. It's fixed from
// when it was asked for, wherever the user goes in the meantime.
type bulkRename struct {
	dir      string
	from, to []string // names, of only those that change once that's known
	edited   badNames // to open them again
}

type namesEditedMsg struct {
	dir   string
	names []string // as they were written to file
	file  string
	err   error
}

// ── editing ─────────────────────────────────────────────────────────────

// startBulkRename opens the names of the selected items, or of everything in
// the list, in the user's editor.
func (m *Model) startBulkRename() tea.Cmd {
	entries := m.Entries
	if len(m.marks) > 0 {
		entries = nil // a filter can hide some of them
		for _, e := range m.all {
			if m.marks[e.Name] {
				entries = append(entries, e)
			}
		}
		entries = m.sorted(entries)
	}
	if len(entries) == 0 {
		m.setInfo("nothing to rename")
		return nil
	}
	names := make([]string, len(entries))
	for i, e := range entries {
		if !editable(e.Name) {
			m.setError(fmt.Errorf("“%s” can't be edited as text · select only other items", strings.ToValidUTF8(e.Name, "�")))
			return nil
		}
		names[i] = e.Name
	}

	write := writeNames
	return m.openNames(m.CurrentPath, names, func() (string, error) { return write(names) })
}

// openNames opens the file that write makes in the user's editor. names are
// what the items in dir are called now.
func (m *Model) openNames(dir string, names []string, write func() (string, error)) tea.Cmd {
	again := m.badNames // empty the first time
	t := &task{doing: "opening " + describe(names), left: "stopped opening the names", drops: true}
	return m.runTask(t, func() taskResult {
		file, err := m.namesFiles.create(write)
		return func(waiting bool) tea.Cmd {
			if err != nil {
				if waiting {
					m.setError(fmt.Errorf("can't write the names to a file: %s", shortError(err)))
					if again.text != "" { // don't lose what the user has written
						m.badNames, m.mode = again, modeFixNames
					}
				}
				return nil
			}
			if !waiting {
				go m.namesFiles.remove(file)
				return nil
			}
			cmd := editorFor(editorCommand(), file)
			cmd.Dir = dir
			cmd.Stdout = os.Stderr // stdout is captured by the shell function
			return tea.ExecProcess(cmd, func(err error) tea.Msg {
				return namesEditedMsg{dir, names, file, err}
			})
		}
	})
}

// editable reports whether name survives being a line in a text file.
func editable(name string) bool {
	return utf8.ValidString(name) && strings.IndexFunc(name, func(r rune) bool {
		// Some editors take the first two as line breaks, and remove the last.
		return unicode.IsControl(r) || r == '\u2028' || r == '\u2029' || r == '\ufeff'
	}) < 0
}

// writeNamesFile writes names to a new file that only the user can read.
func writeNamesFile(names []string) (string, error) {
	return writeTextFile(strings.Join(names, "\n") + "\n")
}

// writeTextFile puts the file in a folder of its own, since some editors leave
// a backup next to it.
func writeTextFile(text string) (string, error) {
	dir, err := os.MkdirTemp("", "navcd-names-")
	if err != nil {
		return "", err
	}
	file := filepath.Join(dir, "names.txt")
	if err := os.WriteFile(file, []byte(text), 0600); err != nil {
		os.RemoveAll(dir)
		return "", err
	}
	return file, nil
}

// readNames returns the lines of an edited file, which should be n.
func readNames(text string, n int) ([]string, error) {
	if !utf8.ValidString(text) {
		return nil, errors.New("the names were saved in another encoding than UTF-8")
	}
	text = strings.TrimPrefix(text, "\ufeff") // some editors add it
	text = strings.TrimSuffix(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	var lines []string
	if text != "" {
		lines = strings.Split(text, "\n")
	}
	for len(lines) > n && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	if len(lines) != n {
		were := "names were"
		if n == 1 {
			were = "name was"
		}
		return nil, fmt.Errorf("%d %s opened but %d came back", n, were, len(lines))
	}
	return lines, nil
}

// namesEdited checks the new names, and asks before using them.
func (m *Model) namesEdited(msg namesEditedMsg) tea.Cmd {
	check := checkNames
	t := &task{doing: "checking the new names", left: "stopped checking the names, so nothing was renamed", drops: true}
	return m.runTask(t, func() taskResult {
		text, err := os.ReadFile(msg.file)
		m.namesFiles.remove(msg.file)
		if msg.err != nil {
			err = editorError(msg.err)
		}
		if err != nil {
			return func(waiting bool) tea.Cmd {
				if waiting {
					m.setError(fmt.Errorf("%s, so nothing was renamed", shortError(err)))
				}
				return nil
			}
		}
		lines, err := readNames(string(text), len(msg.names))
		b := &bulkRename{dir: msg.dir}
		for i, line := range lines {
			// An editor can write å in another way without the user knowing.
			if old := msg.names[i]; paths.Compose(line) != paths.Compose(old) {
				b.from, b.to = append(b.from, old), append(b.to, line)
			}
		}
		if err == nil {
			err = check(b.dir, b.from, b.to)
		}
		b.edited = badNames{dir: msg.dir, names: msg.names, text: string(text), problem: "nothing was renamed yet"}
		return func(waiting bool) tea.Cmd {
			switch {
			case !waiting:
			case err == nil && len(b.from) == 0:
				m.setInfo("no names were changed, so nothing was renamed")
			case m.mode != modeNormal || m.job != nil: // from keys typed before the editor opened
				m.setInfo("nothing was renamed")
			case err != nil:
				m.clearMessage()
				m.badNames = b.edited
				var renameErr *fs.RenameError
				if errors.As(err, &renameErr) {
					m.badNames.name = renameErr.Name
				}
				m.badNames.problem = shortError(err)
				m.mode = modeFixNames
			default:
				m.bulk = b
				m.mode = modeConfirmRename
			}
			return nil
		}
	})
}

// badNames is an edited file that can be opened again, since the names in it
// can't be used or the user wants to change them.
type badNames struct {
	dir     string
	names   []string // what the items are called now
	text    string   // the file, just as the user left it
	name    string   // of the item that problem starts with, if any
	problem string
}

// shorten makes the problem fit in width. The item's name is shortened first, as
// the reason comes after it.
func (b badNames) shorten(width int) string {
	problem := b.problem
	if over := ansi.StringWidth(problem) - width; over > 0 && b.name != "" {
		name := ansi.Truncate(b.name, max(8, ansi.StringWidth(b.name)-over), "…")
		problem = name + strings.TrimPrefix(problem, b.name)
	}
	return ansi.Truncate(problem, width, "…")
}

// updateFixNames opens the names again, or drops them.
func (m *Model) updateFixNames(msg tea.KeyMsg) tea.Cmd {
	m.mode = modeNormal
	bad := m.badNames
	if msg.String() != "e" && msg.String() != "E" {
		m.badNames = badNames{}
		m.setInfo("nothing was renamed")
		return nil
	}
	write := writeText
	cmd := m.openNames(bad.dir, bad.names, func() (string, error) { return write(bad.text) })
	if m.mode == modeNormal {
		m.badNames = badNames{}
	}
	return cmd
}

// tempFiles are files that mustn't be left behind when the app closes. Each is
// in a folder made for it, which is removed with everything in it.
type tempFiles struct {
	mu    sync.Mutex // held while writing, so that removeAll waits for that
	paths []string
}

func (t *tempFiles) create(write func() (string, error)) (string, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	path, err := write()
	if err == nil {
		t.paths = append(t.paths, path)
	}
	return path, err
}

func (t *tempFiles) remove(path string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if i := slices.Index(t.paths, path); i >= 0 { // only what we made
		os.RemoveAll(filepath.Dir(path))
		t.paths = slices.Delete(t.paths, i, i+1)
	}
}

// removeAll gives up after a while, in case the disk has stopped responding.
func (t *tempFiles) removeAll() {
	done := make(chan struct{})
	go func() {
		defer close(done)
		t.mu.Lock()
		defer t.mu.Unlock()
		for _, path := range t.paths {
			os.RemoveAll(filepath.Dir(path))
		}
		t.paths = nil
	}()
	select {
	case <-done:
	case <-time.After(loadPatience):
	}
}

// ── renaming ────────────────────────────────────────────────────────────

// prompt shows the first change, so that names that ended up on the wrong line
// can be noticed. They are shortened to fit in width.
func (b *bulkRename) prompt(width int) string {
	format := "Rename “%s” to “%s”?"
	if len(b.from) > 1 {
		format = "Rename " + plural(len(b.from), "item") + " (“%s” to “%s”, …)?"
	}
	from, to := shortenBoth(b.from[0], b.to[0], max(8, width-ansi.StringWidth(fmt.Sprintf(format, "", ""))))
	return fmt.Sprintf(format, from, to)
}

// shortenBoth makes two different names fit in width together. If they would
// look the same without their ends, it leaves out the beginnings.
func shortenBoth(a, b string, width int) (string, string) {
	aw, bw := ansi.StringWidth(a), ansi.StringWidth(b)
	if aw+bw <= width {
		return a, b
	}
	half := width / 2
	aMax, bMax := max(half, width-bw), max(half, width-aw)
	shortA, shortB := ansi.Truncate(a, aMax, "…"), ansi.Truncate(b, bMax, "…")
	if shortA != shortB {
		return shortA, shortB
	}
	return ansi.TruncateLeft(a, aw-aMax+1, "…"), ansi.TruncateLeft(b, bw-bMax+1, "…")
}

func (m *Model) updateConfirmRename(msg tea.KeyMsg) tea.Cmd {
	m.mode = modeNormal
	b := m.bulk
	m.bulk = nil
	switch msg.String() {
	case "y", "Y":
	case "e", "E":
		m.badNames = b.edited
		return m.updateFixNames(msg)
	default:
		m.setInfo("nothing was renamed")
		return nil
	}
	m.clearMessage()
	job := &transferJob{rename: true, start: m.location()}
	for _, name := range b.from {
		job.srcs = append(job.srcs, filepath.Join(b.dir, name))
	}
	m.trackRenames(job)
	job.transfer = startRename(b.dir, b.from, b.to)
	m.job = job
	return transferTick()
}

func (m *Model) finishBulkRename(job *transferJob) {
	var done, stuck []string
	var moves []fs.Moved
	var failed, left []failure // left has those with a temporary name
	renamed := map[string]string{}
	for _, r := range job.status.Results {
		moves = append(moves, r.Moved)
		if r.Dst != "" {
			renamed[r.Src] = r.Dst
		}
		switch f := (failure{filepath.Base(r.Src), r.Err}); {
		case r.Err == nil:
			done = append(done, filepath.Base(r.Dst))
		case r.Dst != "":
			left = append(left, f)
			stuck = append(stuck, filepath.Base(r.Dst))
		default:
			failed = append(failed, f)
		}
	}
	failed = append(left, failed...) // the user has to know about these

	cursor, followed := m.followRenames(job, renamed)
	if here := afterRenames(m.CurrentPath, renamed); here != m.CurrentPath {
		m.follow(here)
	}
	if followed && m.mode == modeNormal {
		m.reveal(cursor)
	} else {
		m.reload(cursor)
	}

	msg := "nothing renamed"
	switch len(done) {
	case 0:
	case 1:
		msg = "renamed one item to " + done[0]
	default:
		msg = "renamed " + describe(done)
	}
	if len(stuck) > 1 {
		msg += " · temporary names: " + strings.Join(stuck, ", ")
	}
	if job.status.Cancelled {
		msg = "stopped · " + msg
	}
	if m.remember(undoRename, moves...) {
		msg += " · u undoes"
	}
	m.report(msg, failed)
}

// renames reports whether the job gives items in a folder new names.
func (j *transferJob) renames() bool {
	return j.rename || j.undo != nil && j.undo.kind == undoRename
}

// trackRenames is called before a job that renames, for followRenames. A
// refresh that has already started is dropped, since it could have the new
// names for some items and the old for others.
func (m *Model) trackRenames(job *transferJob) {
	m.loadID++
	job.loadID = m.loadID
}

// afterRenames returns where path is after it, or a folder it's in, was renamed.
func afterRenames(path string, renamed map[string]string) string {
	for dir := path; ; dir = filepath.Dir(dir) {
		if to, ok := renamed[dir]; ok {
			return to + path[len(dir):]
		}
		if dir == filepath.Dir(dir) {
			return path
		}
	}
}

// allAfterRenames returns a new slice, since a job can be using the old one.
func allAfterRenames(paths []string, renamed map[string]string) []string {
	out := make([]string, len(paths))
	for i, path := range paths {
		out[i] = afterRenames(path, renamed)
	}
	return out
}

// followRenames makes the clipboard and the selection apply to the same items
// after a job has renamed them. It returns the name of the current item, and
// whether that's a new one. Names are looked up once each, since they can have
// been swapped.
func (m *Model) followRenames(job *transferJob, renamed map[string]string) (cursor string, followed bool) {
	cursor = m.location().selected
	if len(renamed) == 0 {
		return cursor, false
	}
	m.clipboard.paths = allAfterRenames(m.clipboard.paths, renamed)

	marks := map[string]bool{}
	for name := range m.marks {
		if to, ok := renamed[filepath.Join(m.CurrentPath, name)]; !ok {
			marks[name] = true
		} else if job.loadID == m.loadID {
			marks[filepath.Base(to)] = true
		}
		// If the list was read during the job, the name could be of either
		// item, so it's safest to unselect it.
	}
	m.marks = marks
	if to, ok := renamed[filepath.Join(m.CurrentPath, cursor)]; ok && cursor != "" && job.loadID == m.loadID {
		return filepath.Base(to), true
	}
	return cursor, false
}
