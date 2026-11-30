package state

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// load reads a JSON file. A missing file gives the zero value. what is used
// in error messages.
func load[T any](path, what string) (T, error) {
	var v, zero T
	if path == "" {
		return zero, fmt.Errorf("can't find a folder to save %s in", what)
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return zero, nil
	} else if err != nil {
		return zero, fmt.Errorf("can't read saved %s: %w", what, err)
	}
	if err := json.Unmarshal(data, &v); err != nil {
		return zero, fmt.Errorf("saved %s are damaged, fix or delete %s: %w", what, path, err)
	}
	return v, nil
}

// update applies change to what's on disk. If the file can't be read it is
// left alone rather than replaced.
func update[T any](path, what string, change func(*T)) (T, error) {
	v, err := load[T](path, what)
	if err != nil {
		return v, err
	}
	change(&v)
	if err := write(path, v); err != nil {
		return v, fmt.Errorf("can't save %s: %w", what, err)
	}
	return v, nil
}

// write replaces a JSON file. The new version is written to a temporary file
// first, so a crash can't leave a half-written one behind.
func write(path string, v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, "*.tmp") // only readable by the user
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name()) // does nothing once renamed
	_, err = tmp.Write(append(data, '\n'))
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
