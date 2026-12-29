package fs

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"golang.org/x/text/cases"
	"golang.org/x/text/unicode/norm"
)

// renameExclusive is replaced in tests to make renames fail, or to change
// something in between them.
var renameExclusive = renameNew

var errNameInUse = errors.New("its new name is still in use")

// ── checking ────────────────────────────────────────────────────────────

// RenameError is why the item called Name can't be renamed.
type RenameError struct {
	Name string
	Err  error
}

func (e *RenameError) Error() string { return e.Name + ": " + e.Err.Error() }
func (e *RenameError) Unwrap() error { return e.Err }

// CheckRenames reports the first reason why the items called from in dir can't
// all be called to instead, as a RenameError. They can take over each other's
// names.
func CheckRenames(dir string, from, to []string) error {
	if i, err := checkRenames(dir, from, to); err != nil {
		return &RenameError{from[i], err}
	}
	return nil
}

// checkRenames returns which item the error is about.
func checkRenames(dir string, from, to []string) (int, error) {
	i, err := findProblem(dir, from, to)
	// The path would only hide the reason, such as that a name is too long.
	var pathErr *os.PathError
	if errors.As(err, &pathErr) {
		err = pathErr.Err
	}
	return i, err
}

func findProblem(dir string, from, to []string) (int, error) {
	if len(from) == 0 {
		return 0, nil
	}
	f, err := readNames(dir)
	if err != nil {
		return 0, err
	}
	leaving := make(map[string]bool, len(from))
	for _, name := range from {
		leaving[name] = true
	}
	similar := map[string][]string{} // new names so far, by how they're folded
	for i, name := range to {
		if err := ValidateName(name); err != nil {
			return i, err
		}
		src := filepath.Join(dir, from[i])
		if _, err := os.Lstat(src); err != nil {
			return i, err
		}
		folded := foldName(name)
		for _, other := range similar[folded] {
			if other == name {
				return i, fmt.Errorf("%q is used twice", name)
			}
			if same, err := f.same(name, other); err != nil {
				return i, err
			} else if same {
				return i, fmt.Errorf("%q and %q are the same name on this disk", other, name)
			}
		}
		similar[folded] = append(similar[folded], name)

		holder, taken, err := f.holder(name)
		if err == nil && taken && holder == "" {
			taken, err = nameTaken(src, filepath.Join(dir, name))
		}
		if err != nil {
			return i, err
		}
		if taken && !leaving[holder] {
			return i, fmt.Errorf("%q already exists", name)
		}
	}
	return 0, nil
}

// folderNames is what a folder has in it, for finding out which names are the same
// to the disk.
type folderNames struct {
	dir    string
	names  map[string]bool
	folded map[string][]string // names by how they're folded
}

func readNames(dir string) (*folderNames, error) {
	d, err := os.Open(dir)
	if err != nil {
		return nil, err
	}
	defer d.Close()
	names, err := d.Readdirnames(-1)
	if err != nil {
		return nil, err
	}
	f := &folderNames{dir: dir, names: make(map[string]bool, len(names)), folded: map[string][]string{}}
	for _, name := range names {
		f.names[name] = true
		folded := foldName(name)
		f.folded[folded] = append(f.folded[folded], name)
	}
	return f, nil
}

// holder returns the entry that has name, which it may spell in another way.
// It's empty if the name is taken, but it isn't clear by which entry.
func (f *folderNames) holder(name string) (holder string, taken bool, err error) {
	if f.names[name] {
		return name, true, nil
	}
	info, err := os.Lstat(filepath.Join(f.dir, name))
	if errors.Is(err, os.ErrNotExist) {
		return "", false, nil
	} else if err != nil {
		return "", false, err
	}
	for _, other := range f.folded[foldName(name)] {
		if o, err := os.Lstat(filepath.Join(f.dir, other)); err == nil && os.SameFile(info, o) {
			return other, true, nil
		}
	}
	return "", true, nil
}

// listed returns name as the folder spells it. Some disks change how letters
// like å are written.
func (f *folderNames) listed(name string) string {
	if holder, _, _ := f.holder(name); holder != "" {
		return holder
	}
	return name
}

// foldName is paths.Fold for finding names that a disk could consider the same.
// Some disks also do that with ß and ss, σ and ς, or ﬁ and fi.
func foldName(name string) string {
	// Lower case first, since cases.Fold misses a few alphabets.
	return norm.NFC.String(cases.Fold().String(strings.ToLower(norm.NFD.String(name))))
}

// same reports whether a and b, which are equal by foldName, are one name to
// the disk. Disks don't agree on which letters are the same, so the only way to
// know is to make a file. It's in a folder of its own, away from the user's.
func (f *folderNames) same(a, b string) (same bool, err error) {
	dir, err := os.MkdirTemp(f.dir, "navcd-checking-")
	if err != nil {
		return false, err
	}
	defer os.RemoveAll(dir)
	if err := os.WriteFile(filepath.Join(dir, a), nil, 0600); err != nil {
		return false, err
	}
	_, err = os.Lstat(filepath.Join(dir, b))
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
}

// ── renaming ────────────────────────────────────────────────────────────

// Renames gives several items in one folder new names in the background. They
// can take over each other's names, and nothing is ever overwritten.
//
// If an item had to be left under a temporary name, its result has that as Dst
// together with an error. Its Moved can still put it back.
type Renames struct {
	mu        sync.Mutex
	cancelled bool
	status    TransferStatus
}

// StartRenames renames the items called from in dir to to. It checks them like
// CheckRenames first, and does nothing if there's a problem.
func StartRenames(dir string, from, to []string) *Renames {
	r := &Renames{}
	go func() {
		defer r.finish()
		if i, err := checkRenames(dir, from, to); err != nil {
			r.add(TransferResult{Src: filepath.Join(dir, from[i]), Err: err})
			return
		}
		items := make([]Moved, len(from))
		for i := range from {
			items[i] = RecordMove(filepath.Join(dir, to[i]), filepath.Join(dir, from[i]))
		}
		r.run(items)
		r.useListedNames()
	}()
	return r
}

// StartRestoreNames is StartRestore for items that were renamed together, and
// so may have to go back to each other's names.
func StartRestoreNames(moves []Moved) *Renames {
	r := &Renames{}
	go func() {
		defer r.finish()
		r.run(moves)
		r.useListedNames()
	}()
	return r
}

// Cancel stops before the next item. Items that swap names count as one.
func (r *Renames) Cancel() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.cancelled = true
}

func (r *Renames) Status() TransferStatus {
	r.mu.Lock()
	defer r.mu.Unlock()
	s := r.status
	s.Results = append([]TransferResult(nil), s.Results...)
	return s
}

func (r *Renames) finish() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.status.Done = true
}

func (r *Renames) add(result TransferResult) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.status.Results = append(r.status.Results, result)
}

// useListedNames makes the results say what the items are called in the folder,
// so that they can be found in a list of it.
func (r *Renames) useListedNames() {
	results := r.Status().Results // a copy, as Status mustn't wait for the disk
	var f *folderNames
	for i := range results {
		result := &results[i]
		if result.Dst == "" {
			continue
		}
		if f == nil {
			var err error
			if f, err = readNames(filepath.Dir(result.Dst)); err != nil {
				return // the names as they were typed also work
			}
		}
		result.Dst = filepath.Join(f.dir, f.listed(filepath.Base(result.Dst)))
		if result.Moved.OK() {
			result.Moved.To = result.Dst
		}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.status.Results = results
}

// stopped reports whether to stop now.
func (r *Renames) stopped() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.status.Cancelled = r.cancelled
	return r.cancelled
}

// run renames what's at To to From for each item, as when undoing. An item
// whose new name belongs to another one waits until that has been renamed.
func (r *Renames) run(all []Moved) {
	var items []Moved
	for _, m := range all {
		if err := m.check(); err != nil {
			r.fail(m, err)
		} else {
			items = append(items, m)
		}
	}
	if len(items) == 0 {
		return
	}
	f, err := readNames(filepath.Dir(items[0].To))
	if err != nil {
		for _, m := range items {
			r.fail(m, err)
		}
		return
	}
	next := waitsFor(f, items)

	handled := make([]bool, len(items))
	for i := range items {
		if handled[i] {
			continue
		}
		var chain []Moved
		j := i
		for j >= 0 && !handled[j] {
			handled[j] = true
			chain = append(chain, items[j])
			j = next[j]
		}
		if j == i {
			if r.stopped() {
				return
			}
			r.cycle(chain)
			continue
		}
		for k := len(chain) - 1; k >= 0; k-- {
			if r.stopped() {
				return
			}
			if err := r.rename(chain[k]); err != nil {
				r.fail(chain[k], err)
			} else {
				r.succeed(chain[k])
			}
		}
	}
}

// waitsFor returns, for each item in f, which other item has its new name now,
// or -1 if none of them has.
func waitsFor(f *folderNames, items []Moved) []int {
	byName := make(map[string]int, len(items))
	for i, m := range items {
		byName[f.listed(filepath.Base(m.To))] = i
	}
	next := make([]int, len(items))
	for i, m := range items {
		next[i] = -1
		// If this fails, so will the renaming.
		if holder, taken, err := f.holder(filepath.Base(m.From)); err == nil && taken {
			if j, ok := byName[holder]; ok && j != i {
				next[i] = j
			}
		}
	}
	return next
}

// cycle renames items that each need the name of the next one, and the last
// the name of the first. That takes a temporary name. If it can't be
// completed, they get their old names back.
func (r *Renames) cycle(items []Moved) {
	first := items[0]
	temporary, err := r.setAside(first)
	if err != nil {
		r.fail(first, err)
		for _, m := range items[1:] {
			r.fail(m, errNameInUse)
		}
		return
	}
	i := len(items) - 1
	for ; i > 0; i-- {
		if err = r.rename(items[i]); err != nil {
			break
		}
	}
	if i == 0 {
		err = renameFree(temporary, first.From)
	}
	if err == nil {
		for _, m := range items {
			r.succeed(m)
		}
		return
	}

	kept := make([]bool, len(items)) // the new name, as the old one is taken
	for j := i + 1; j < len(items); j++ {
		kept[j] = renameFree(items[j].From, items[j].To) != nil
	}
	stuck := renameFree(temporary, first.To) != nil
	if stuck {
		r.add(TransferResult{
			Src: first.To, Dst: temporary, Moved: RecordMove(first.To, temporary),
			Err: fmt.Errorf("is now called %s: %w", filepath.Base(temporary), err),
		})
	}
	if i > 0 || !stuck {
		r.fail(items[i], err)
	}
	for j, m := range items {
		switch {
		case kept[j]:
			r.succeed(m)
		case j != i && !(j == 0 && stuck):
			r.fail(m, errNameInUse)
		}
	}
}

// setAside gives an item a temporary name. It isn't hidden, so that it can be
// found if we're interrupted.
func (r *Renames) setAside(m Moved) (string, error) {
	r.current(m)
	if err := m.check(); err != nil {
		return "", err
	}
	for {
		temporary := filepath.Join(filepath.Dir(m.To), fmt.Sprintf("navcd-renaming-%d", rand.Uint32()))
		err := renameExclusive(m.To, temporary)
		if !errors.Is(err, os.ErrExist) {
			return temporary, err
		}
	}
}

func (r *Renames) rename(m Moved) error {
	r.current(m)
	if err := m.check(); err != nil { // it can have changed since the start
		return err
	}
	return renameFree(m.To, m.From)
}

func (r *Renames) current(m Moved) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.status.Current = filepath.Base(m.To)
}

func (r *Renames) succeed(m Moved) {
	r.add(TransferResult{Src: m.To, Dst: m.From, Moved: RecordMove(m.To, m.From)})
}

func (r *Renames) fail(m Moved, err error) {
	r.add(TransferResult{Src: m.To, Err: err})
}

// check is checkRestore for what's at m.To now.
func (m Moved) check() error {
	info, err := os.Lstat(m.To)
	if err != nil {
		return err
	}
	return m.checkRestore(info)
}

// renameFree renames from to to, unless that belongs to something else.
func renameFree(from, to string) error {
	err := renameExclusive(from, to)
	if !errors.Is(err, os.ErrExist) {
		return err
	}
	// Some disks also say so if it's another spelling of the same name.
	taken, err := nameTaken(from, to)
	if err != nil {
		return err
	}
	if taken {
		return fmt.Errorf("%q already exists", filepath.Base(to))
	}
	if free, err := isFree(to); err != nil || free {
		return errors.Join(err, errNameInUse) // it was taken until just now
	}
	return rename(from, to)
}

// checkThenRename is for disks that can't do both in one step.
func checkThenRename(from, to string) error {
	free, err := isFree(to)
	if err != nil {
		return err
	}
	if !free {
		return &os.LinkError{Op: "rename", Old: from, New: to, Err: os.ErrExist}
	}
	return os.Rename(from, to)
}
