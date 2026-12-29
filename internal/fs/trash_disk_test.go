//go:build unix

package fs

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
)

// The disks here are ordinary folders. TestRealDisksTrash uses a real one.

// testDisk returns a folder to use as the top of a disk, and the name of the
// user's trash in it.
func testDisk(t *testing.T) (top, own string) {
	t.Helper()
	top, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return top, ".Trash-" + strconv.Itoa(os.Getuid())
}

// sharedTrash makes a .Trash like an administrator would.
func sharedTrash(t *testing.T, top string) string {
	t.Helper()
	shared := filepath.Join(top, ".Trash")
	if err := os.Mkdir(shared, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(shared, 0777|os.ModeSticky); err != nil {
		t.Fatal(err)
	}
	return shared
}

func toDiskTrash(path, top string) (Moved, error) {
	return trashAtTop(path, filepath.Dir(path), top, os.Getuid())
}

func TestDiskTrashAndUndo(t *testing.T) {
	for _, shared := range []bool{false, true} {
		top, own := testDisk(t)
		trash := filepath.Join(top, own)
		if shared {
			trash = filepath.Join(sharedTrash(t, top), strconv.Itoa(os.Getuid()))
		}
		name := "100% blå\nbær.txt"
		tree(t, top, "sub dir/other")
		path := filepath.Join(top, "sub dir", name)

		// The second one has the same name, and can't replace the first.
		var moves []Moved
		for _, content := range []string{"first", "second"} {
			write(t, path, content)
			m, err := toDiskTrash(path, top)
			if err != nil {
				t.Fatal(err)
			}
			if m.From != path || filepath.Dir(m.To) != filepath.Join(trash, "files") || read(t, m.To) != content {
				t.Errorf("shared %v: %+v", shared, m)
			}
			if !strings.Contains(read(t, m.trashInfo), "\nPath=sub%20dir/100%25%20bl%C3%A5%0Ab%C3%A6r.txt\n") {
				t.Errorf("info: %q", read(t, m.trashInfo))
			}
			moves = append(moves, m)
		}
		if moves[0].To == moves[1].To || read(t, moves[0].To) != "first" {
			t.Error("the first one was replaced")
		}
		if shared && exists(filepath.Join(top, own)) {
			t.Error("made a trash without using it")
		}
		for _, dir := range []string{trash, filepath.Join(trash, "files"), filepath.Join(trash, "info")} {
			if info, err := os.Stat(dir); err != nil || info.Mode().Perm() != 0700 {
				t.Errorf("%s: %v, %v", dir, info, err)
			}
		}

		for i, content := range []string{"first", "second"} {
			if r := restore(t, moves[i]); r[0].Err != nil || read(t, path) != content {
				t.Errorf("undo: %v", r[0].Err)
			}
			os.Remove(path)
		}
		if left := names(t, filepath.Join(trash, "info")); len(left) != 0 {
			t.Errorf("info left behind: %q", left)
		}
	}
}

func TestDiskTrashRefusesUnsafeSharedTrash(t *testing.T) {
	id := strconv.Itoa(os.Getuid())
	for name, prepare := range map[string]func(top, elsewhere string) error{
		"not sticky": func(top, _ string) error { return os.Mkdir(filepath.Join(top, ".Trash"), 0777) },
		"symlink": func(top, elsewhere string) error {
			if err := os.Chmod(elsewhere, 0777|os.ModeSticky); err != nil {
				return err
			}
			return os.Symlink(elsewhere, filepath.Join(top, ".Trash"))
		},
		"file": func(top, _ string) error { return os.WriteFile(filepath.Join(top, ".Trash"), nil, 0600) },
		"symlink inside": func(top, elsewhere string) error {
			return os.Symlink(elsewhere, filepath.Join(sharedTrash(t, top), id))
		},
	} {
		top, own := testDisk(t)
		elsewhere := t.TempDir()
		if err := prepare(top, elsewhere); err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(top, "a")
		write(t, path, "x")
		m, err := toDiskTrash(path, top)
		if err != nil || m.To != filepath.Join(top, own, "files", "a") {
			t.Errorf("%s: %+v, %v", name, m, err)
		}
		if got := names(t, elsewhere); len(got) != 0 {
			t.Errorf("%s: put %q elsewhere", name, got)
		}
	}
}

func TestDiskTrashRefusesWhatIsNotOurs(t *testing.T) {
	for _, link := range []string{"", "files", "info"} { // relative to the trash
		top, own := testDisk(t)
		elsewhere := t.TempDir()
		at := filepath.Join(top, own, link)
		if err := os.MkdirAll(filepath.Dir(at), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(elsewhere, at); err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(top, "a")
		write(t, path, "x")
		if _, err := toDiskTrash(path, top); err == nil || !strings.Contains(err.Error(), "your own") {
			t.Errorf("symlink at %q: err = %v", link, err)
		}
		if got := names(t, elsewhere); !exists(path) || len(got) != 0 {
			t.Errorf("symlink at %q: the file is gone, or %q was put elsewhere", link, got)
		}
	}

	// Only root could make a folder for someone else, so be someone else.
	top, _ := testDisk(t)
	path := filepath.Join(top, "a")
	write(t, path, "x")
	other := os.Getuid() + 1
	foreign := filepath.Join(top, ".Trash-"+strconv.Itoa(other))
	if err := os.Mkdir(foreign, 0777); err != nil {
		t.Fatal(err)
	}
	if _, err := trashAtTop(path, top, top, other); err == nil || !strings.Contains(err.Error(), "your own") {
		t.Errorf("foreign folder: err = %v", err)
	}
	if !exists(path) || len(names(t, foreign)) != 0 {
		t.Error("a foreign folder was used")
	}
	// A new folder that turns out to be someone else's isn't left behind.
	os.Remove(foreign)
	if _, err := trashAtTop(path, top, top, other); err == nil || !exists(path) || exists(foreign) {
		t.Errorf("new folder with another owner: err = %v", err)
	}
}

func TestDiskTrashFailsCleanly(t *testing.T) {
	top, own := testDisk(t)
	path := filepath.Join(top, "a")
	write(t, path, "x")
	t.Cleanup(func() { rename = os.Rename })
	for _, c := range []struct {
		err  error
		want string
	}{
		{syscall.EXDEV, "its disk can't move it"}, // such as between btrfs subvolumes
		{syscall.EBUSY, "busy"},                   // a mount point
	} {
		rename = func(from, to string) error { return &os.LinkError{Op: "rename", Old: from, New: to, Err: c.err} }
		if _, err := toDiskTrash(path, top); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("err = %v, want %q", err, c.want)
		}
		for _, dir := range []string{"files", "info"} {
			if left := names(t, filepath.Join(top, own, dir)); !exists(path) || len(left) != 0 {
				t.Errorf("%v: the file is gone, or %s has %q", c.err, dir, left)
			}
		}
	}
	rename = os.Rename

	if os.Getuid() == 0 {
		return // root can write anywhere
	}
	os.RemoveAll(filepath.Join(top, own))
	os.Chmod(top, 0500)
	defer os.Chmod(top, 0700)
	if _, err := toDiskTrash(path, top); !errors.Is(err, os.ErrPermission) || strings.Contains(err.Error(), top) {
		t.Errorf("read-only: err = %v", err)
	}
	if got := names(t, top); !slices.Equal(got, []string{"a"}) {
		t.Errorf("read-only: got %q", got)
	}
}

func TestTrashCannotBeTrashed(t *testing.T) {
	top, own := testDisk(t)
	write(t, filepath.Join(top, "a"), "x")
	m, err := toDiskTrash(filepath.Join(top, "a"), top)
	if err != nil {
		t.Fatal(err)
	}
	trash := filepath.Join(top, own)
	for _, path := range []string{trash, filepath.Join(trash, "files"), filepath.Join(trash, "info"), top} {
		for _, try := range []func() (Moved, error){
			func() (Moved, error) { return trashXDG(path, trash) },
			func() (Moved, error) { return trashAs(path, trash, "x") },
		} {
			if _, err := try(); err == nil || !strings.Contains(err.Error(), "into itself") {
				t.Errorf("%s: err = %v", path, err)
			}
		}
	}
	if read(t, m.To) != "x" || !exists(m.trashInfo) || len(names(t, filepath.Join(trash, "info"))) != 1 {
		t.Error("the trash changed")
	}
}

func TestTopDir(t *testing.T) {
	mounts := map[string]string{"/": "1", "/mnt": "1", "/mnt/usb": "2", "/mnt/usb/a": "2", "/mnt/usb/a/bind": "3"}
	id := func(path string) (string, error) {
		if id, ok := mounts[path]; ok {
			return id, nil
		}
		return "", os.ErrPermission
	}
	for dir, want := range map[string]string{
		"/": "/", "/mnt": "/", "/mnt/usb": "/mnt/usb", "/mnt/usb/a": "/mnt/usb", "/mnt/usb/a/bind": "/mnt/usb/a/bind",
	} {
		if got, err := topDir(dir, id); err != nil || got != want {
			t.Errorf("%s: got %q, %v, want %q", dir, got, err, want)
		}
	}
	if _, err := topDir("/unknown", id); err == nil {
		t.Error("no error for a folder that can't be checked")
	}
}

func TestTrashLinuxTriesHomeFirst(t *testing.T) {
	home, _, infos := xdgTrash(t)
	path := filepath.Join(t.TempDir(), "a")
	write(t, path, "x")
	m, err := trashLinux(path, home, os.Getuid())
	if err != nil || m.To != filepath.Join(home, "files", "a") || infoPath(t, m.trashInfo) != path {
		t.Errorf("%+v, %v", m, err)
	}

	// Only another disk is a reason to use another trash.
	write(t, path, "x")
	calls := 0
	t.Cleanup(func() { rename = os.Rename })
	rename = func(from, to string) error { calls++; return syscall.EACCES }
	if _, err := trashLinux(path, home, os.Getuid()); !errors.Is(err, os.ErrPermission) || calls != 1 {
		t.Errorf("%d attempts, err = %v", calls, err)
	}
	if !exists(path) || len(names(t, infos)) != 1 {
		t.Error("the file is gone, or an info file was left")
	}
}

func TestTrashLinuxFallsBackToTheDisk(t *testing.T) {
	home, files, infos := xdgTrash(t)
	top, own := testDisk(t)
	tree(t, top, "real/a")
	outside := t.TempDir()
	for link, target := range map[string]string{"folder": "real", "real/link": outside} {
		if err := os.Symlink(target, filepath.Join(top, link)); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() { rename, mountOf = os.Rename, mountID })
	rename = func(from, to string) error {
		if strings.HasPrefix(to, home) {
			return &os.LinkError{Op: "rename", Old: from, New: to, Err: syscall.EXDEV}
		}
		return os.Rename(from, to)
	}
	mountOf = func(path string) (string, error) {
		if path == top || strings.HasPrefix(path, top+"/") {
			return "disk", nil
		}
		return "home", nil
	}

	// The folder is a symlink. So is the second item, and it isn't followed.
	for _, name := range []string{"a", "link"} {
		path := filepath.Join(top, "folder", name)
		m, err := trashLinux(path, home, os.Getuid())
		if err != nil {
			t.Fatal(err)
		}
		if m.From != path || m.To != filepath.Join(top, own, "files", name) || infoPath(t, m.trashInfo) != "real/"+name {
			t.Errorf("%+v, info says %q", m, infoPath(t, m.trashInfo))
		}
		if f, i := names(t, files), names(t, infos); len(f) != 0 || len(i) != 0 {
			t.Errorf("left in the home trash: %q, %q", f, i)
		}
		if r := restore(t, m); r[0].Err != nil || exists(m.trashInfo) {
			t.Errorf("undo: %v", r[0].Err)
		}
	}
	if got := names(t, filepath.Join(top, "real")); !slices.Equal(got, []string{"a", "link"}) || !exists(outside) {
		t.Errorf("got %q after undo", got)
	}
}

func TestDiskTrashUndoAfterEmptying(t *testing.T) {
	top, own := testDisk(t)
	trash := filepath.Join(top, own)
	path := filepath.Join(top, "a")
	write(t, path, "old")
	old, err := toDiskTrash(path, top)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(trash); err != nil {
		t.Fatal(err)
	}
	if r := restore(t, old); r[0].Err == nil || exists(path) || exists(trash) {
		t.Errorf("undo of an emptied item: %v", r[0].Err)
	}

	// Another item with the same name now has the same place in the trash.
	write(t, path, "new")
	m, err := toDiskTrash(path, top)
	if err != nil || m.To != old.To {
		t.Fatalf("%+v, %v", m, err)
	}
	if r := restore(t, old); r[0].Err == nil || exists(path) || read(t, m.To) != "new" || !exists(m.trashInfo) {
		t.Errorf("undo restored a newer item: %v", r[0].Err)
	}
}

// The whole way from the home trash to the disk's own, as on Linux.
func TestTrashLinuxOnTheDiskItself(t *testing.T) {
	home, _, infos := xdgTrash(t)
	top, own := testDisk(t)
	t.Cleanup(func() { rename, mountOf = os.Rename, mountID })
	rename = func(from, to string) error {
		if strings.HasPrefix(to, home) {
			return &os.LinkError{Op: "rename", Old: from, New: to, Err: syscall.EXDEV}
		}
		return os.Rename(from, to)
	}
	mountOf = func(path string) (string, error) {
		if path == top || strings.HasPrefix(path, top+"/") {
			return "disk", nil
		}
		return "home", nil
	}

	write(t, filepath.Join(top, "a"), "x")
	t.Chdir(top)
	m, err := trashLinux("a", home, os.Getuid())
	if err != nil || m.From != filepath.Join(top, "a") || infoPath(t, m.trashInfo) != "a" {
		t.Fatalf("relative path: %+v, %v", m, err)
	}

	trash := filepath.Join(top, own)
	for _, path := range []string{own, filepath.Join(trash, "files"), filepath.Join(trash, "info")} {
		if _, err := trashLinux(path, home, os.Getuid()); err == nil || !strings.Contains(err.Error(), "into itself") {
			t.Errorf("%s: err = %v", path, err)
		}
	}
	if read(t, m.To) != "x" || len(names(t, filepath.Join(trash, "info"))) != 1 || len(names(t, infos)) != 0 {
		t.Error("the trash changed, or an info file was left")
	}
}

func TestSharedTrashOwner(t *testing.T) {
	me := os.Getuid()
	real := isOwner
	t.Cleanup(func() { isOwner = real })
	for _, c := range []struct {
		owner int
		used  bool
	}{{0, true}, {me, true}, {me + 1, false}} {
		top, own := testDisk(t)
		shared := sharedTrash(t, top)
		isOwner = func(info os.FileInfo, uid int) bool {
			if info.Name() == ".Trash" {
				return uid == c.owner
			}
			return real(info, uid)
		}
		path := filepath.Join(top, "a")
		write(t, path, "x")
		want := filepath.Join(top, own)
		if c.used {
			want = filepath.Join(shared, strconv.Itoa(me))
		}
		m, err := toDiskTrash(path, top)
		if err != nil || m.To != filepath.Join(want, "files", "a") {
			t.Errorf("owner %d: %+v, %v", c.owner, m, err)
		}
		if got := names(t, shared); !c.used && len(got) != 0 {
			t.Errorf("owner %d: made %q in the shared trash", c.owner, got)
		}
	}
}

// diskAt makes everything in top a mount of its own, except what's in home.
func diskAt(t *testing.T, top, home string) {
	t.Helper()
	t.Cleanup(func() { mountOf = mountID })
	mountOf = func(path string) (string, error) {
		in := func(dir string) bool { return path == dir || strings.HasPrefix(path, dir+"/") }
		if in(top) && !in(home) {
			return "disk", nil
		}
		return "home", nil
	}
}

func TestTrashLinuxWithoutHomeTrash(t *testing.T) {
	for name, breakHome := range map[string]func(data string) error{
		"a file":    func(data string) error { return os.WriteFile(filepath.Join(data, "Trash"), nil, 0600) },
		"no folder": func(data string) error { return os.Chmod(data, 0500) },
		"no info files": func(data string) error {
			if err := os.MkdirAll(filepath.Join(data, "Trash", "files"), 0700); err != nil {
				return err
			}
			return os.Mkdir(filepath.Join(data, "Trash", "info"), 0500)
		},
	} {
		if os.Getuid() == 0 && name != "a file" {
			continue // root can write anywhere
		}
		data := t.TempDir()
		if err := breakHome(data); err != nil {
			t.Fatal(err)
		}
		home := filepath.Join(data, "Trash")
		top, own := testDisk(t)
		path := filepath.Join(top, "a")
		write(t, path, "x")
		_, original := trashXDG(path, home)
		if original == nil {
			t.Fatalf("%s: the home trash works", name)
		}

		// The same mount, and mounts that can't be told apart.
		for _, id := range []func(string) (string, error){
			func(string) (string, error) { return "same", nil },
			func(string) (string, error) { return "", os.ErrInvalid },
		} {
			mountOf = id
			_, err := trashLinux(path, home, os.Getuid())
			if err == nil || err.Error() != original.Error() || !slices.Equal(names(t, top), []string{"a"}) {
				t.Errorf("%s: err = %v, want %v", name, err, original)
			}
		}

		diskAt(t, top, home)
		m, err := trashLinux(path, home, os.Getuid())
		if err != nil || m.To != filepath.Join(top, own, "files", "a") || infoPath(t, m.trashInfo) != "a" {
			t.Errorf("%s: %+v, %v", name, m, err)
			continue
		}
		if r := restore(t, m); r[0].Err != nil || read(t, path) != "x" {
			t.Errorf("%s: undo: %v", name, r[0].Err)
		}

		// If the disk has no usable trash either, that's what has to be fixed.
		os.RemoveAll(filepath.Join(top, own))
		write(t, filepath.Join(top, own), "")
		if _, err := trashLinux(path, home, os.Getuid()); err == nil || !strings.Contains(err.Error(), "a trash on its disk") || !exists(path) {
			t.Errorf("%s: no trash at all: err = %v", name, err)
		}
	}
}

// A folder can have the home trash in it even if that's on another disk.
func TestTrashLinuxKeepsFolderWithHomeTrash(t *testing.T) {
	for _, broken := range []bool{false, true} {
		top, _ := testDisk(t)
		path := filepath.Join(top, "folder")
		home := filepath.Join(path, "home", "Trash")
		tree(t, top, "folder/home/x")
		if broken {
			write(t, home, "")
		}
		diskAt(t, top, filepath.Dir(home))
		_, err := trashLinux(path, home, os.Getuid())
		if err == nil || !broken && !strings.Contains(err.Error(), "into itself") {
			t.Errorf("broken %v: err = %v", broken, err)
		}
		if got := names(t, top); !slices.Equal(got, []string{"folder"}) {
			t.Errorf("broken %v: got %q", broken, got)
		}
	}
}

func TestDiskTrashInfoErrorIsShort(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root can write anywhere")
	}
	top, own := testDisk(t)
	path := filepath.Join(top, "a")
	write(t, path, "x")
	infos := filepath.Join(top, own, "info")
	if err := os.MkdirAll(infos, 0700); err != nil {
		t.Fatal(err)
	}
	os.Chmod(infos, 0500)
	defer os.Chmod(infos, 0700)
	_, err := toDiskTrash(path, top)
	if !errors.Is(err, os.ErrPermission) || strings.Contains(err.Error(), top) || !exists(path) {
		t.Errorf("err = %v", err)
	}
}
