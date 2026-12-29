//go:build unix

package fs

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"syscall"
)

// mountOf is replaced in tests to simulate disks.
var mountOf = mountID

// errCannotMove means that even a trash on the same disk is out of reach, such
// as from another btrfs subvolume.
var errCannotMove = errors.New("its disk can't move it to a trash, so it was left alone")

// onOtherDisk tells if path is on another mount than the home trash. It's false
// if that's unknown, or if path is a folder with the home trash in it, which
// mustn't be moved to any trash.
func onOtherDisk(path, homeTrash string) bool {
	path, dir, err := realDir(path)
	if err != nil {
		return false
	}
	files, err := nearestExisting(filepath.Join(homeTrash, "files"))
	if err != nil {
		return false
	}
	infos, err := nearestExisting(filepath.Join(homeTrash, "info"))
	if err != nil || checkNotTrash(path, files, infos) != nil {
		return false
	}
	from, err := mountOf(dir)
	if err != nil {
		return false
	}
	to, err := mountOf(files)
	return err == nil && from != to
}

// nearestExisting returns path, or the closest folder above it that exists.
func nearestExisting(path string) (string, error) {
	for {
		_, err := os.Stat(path)
		if err == nil {
			return path, nil
		}
		parent := filepath.Dir(path)
		missing := errors.Is(err, os.ErrNotExist) || errors.Is(err, syscall.ENOTDIR)
		if !missing || parent == path {
			return "", err
		}
		path = parent
	}
}

// realDir returns path as absolute, and its folder without symlinks. The item
// itself isn't followed: a symlink is on the disk of its folder.
func realDir(path string) (abs, dir string, err error) {
	abs, err = filepath.Abs(path)
	if err != nil {
		return "", "", err
	}
	dir, err = filepath.EvalSymlinks(filepath.Dir(abs))
	return abs, dir, err
}

// trashOnDisk moves path to the trash on its own disk. The disk can be shared
// with others, or be used on another computer, so the info file has a path
// relative to the disk's top folder.
func trashOnDisk(path string, uid int) (Moved, error) {
	path, dir, err := realDir(path)
	if err != nil {
		return Moved{}, err
	}
	top, err := topDir(dir, mountOf)
	if err != nil {
		return Moved{}, fmt.Errorf("can't tell which disk it's on: %w", err)
	}
	return trashAtTop(path, dir, top, uid)
}

// trashAtTop moves path to the trash in top. dir is path's folder without
// symlinks, and is top or below it.
func trashAtTop(path, dir, top string, uid int) (Moved, error) {
	origin, err := filepath.Rel(top, filepath.Join(dir, filepath.Base(path)))
	if err != nil {
		return Moved{}, err
	}
	trash, err := diskTrash(top, uid)
	if err != nil {
		return Moved{}, err
	}
	moved, err := trashAs(path, trash, origin)
	if errors.Is(err, errOtherDisk) {
		err = errCannotMove
	}
	return moved, err
}

// topDir returns the highest folder above dir, or dir itself, that's on the
// same mount. dir must be absolute and without symlinks.
func topDir(dir string, mountID func(string) (string, error)) (string, error) {
	id, err := mountID(dir)
	if err != nil {
		return "", err
	}
	for {
		parent := filepath.Dir(dir)
		if parent == dir {
			return dir, nil
		}
		parentID, err := mountID(parent)
		if err != nil {
			return "", err
		}
		if parentID != id {
			return dir, nil
		}
		dir = parent
	}
}

// diskTrash returns the user's trash folder in top, and makes it if needed.
//
// An administrator can make a .Trash that everyone shares. It has to be a real
// folder with the sticky bit, or others could replace the folders in it. Its
// owner still can, so that has to be root or the user.
func diskTrash(top string, uid int) (string, error) {
	id := strconv.Itoa(uid)
	shared := filepath.Join(top, ".Trash")
	if info, err := os.Lstat(shared); err == nil && info.IsDir() && info.Mode()&os.ModeSticky != 0 &&
		(isOwner(info, 0) || isOwner(info, uid)) {
		if trash := filepath.Join(shared, id); makeTrash(trash, uid) == nil {
			return trash, nil
		}
	}

	trash := filepath.Join(top, ".Trash-"+id)
	if err := makeTrash(trash, uid); err != nil {
		return "", fmt.Errorf("can't use a trash on its disk, so it was left alone: %w", withoutPath(err))
	}
	return trash, nil
}

func makeTrash(trash string, uid int) error {
	for _, dir := range []string{trash, filepath.Join(trash, "files"), filepath.Join(trash, "info")} {
		if err := makeOwnDir(dir, uid); err != nil {
			return err
		}
	}
	return nil
}

// makeOwnDir makes a folder only the user can open. One that's already there
// has to be the user's own and not a symlink. Otherwise someone else could have
// put it there to get hold of what's deleted.
func makeOwnDir(dir string, uid int) error {
	err := os.Mkdir(dir, 0700)
	created := err == nil
	if err != nil && !errors.Is(err, os.ErrExist) {
		return err
	}
	info, err := os.Lstat(dir)
	if err == nil && !(info.IsDir() && isOwner(info, uid)) {
		err = fmt.Errorf("%s isn't your own folder", filepath.Base(dir))
	}
	if err != nil && created { // some disks give new folders another owner
		os.Remove(dir)
	}
	return err
}

// isOwner is replaced in tests, since only root can give folders away.
var isOwner = func(info os.FileInfo, uid int) bool {
	stat, ok := info.Sys().(*syscall.Stat_t)
	return ok && int(stat.Uid) == uid
}

// deviceID returns the device number of the filesystem that path is on.
func deviceID(path string) (string, error) {
	info, err := os.Stat(path)
	if err != nil {
		return "", err
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return "", errors.New("no device number")
	}
	return fmt.Sprint("device ", stat.Dev), nil
}
