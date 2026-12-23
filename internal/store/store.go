// Package store keeps the game in one JSON file.
//
// A plain file is enough for one small zoo, and unlike a database it can be
// backed up, read or repaired with ordinary tools.
package store

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/GoobyFRS/BasicZooGame/internal/game"
)

// Store reads and writes one save file. It is not safe for concurrent use; the
// web server guards it with the same lock as the game.
type Store struct {
	path string
	// lastSaved is what we last wrote, so an unchanged game can skip the disk.
	lastSaved []byte
}

// New returns a Store for the file at path. The file does not have to exist yet.
func New(path string) *Store { return &Store{path: path} }

// Load returns nil with no error when there is no save yet, because that is
// normal the first time the game runs. A *CorruptError means the file was read
// but makes no sense; any other error is a disk problem.
func (store *Store) Load() (*game.State, error) {
	contents, err := os.ReadFile(store.path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err // already includes the path
	}
	var state game.State
	if err := json.Unmarshal(contents, &state); err != nil {
		return nil, &CorruptError{err}
	}
	return &state, nil
}

// CorruptError means the save file is not valid. It has its own type so the
// caller can tell it apart from a disk problem, which needs a different response.
type CorruptError struct{ Err error }

// Error makes CorruptError usable as a normal Go error.
func (corrupt *CorruptError) Error() string { return "unreadable save: " + corrupt.Err.Error() }

// Unwrap lets errors.Is and errors.As look at the original cause.
func (corrupt *CorruptError) Unwrap() error { return corrupt.Err }

// SetAside renames a bad save so that it is never overwritten. The time in the
// name keeps a second bad save from replacing the first.
func (store *Store) SetAside() (string, error) {
	// Go describes time formats using this exact example date, not letters
	// such as YYYY. It means year, month, day, then hour, minute, second.
	backup := fmt.Sprintf("%s.bad-%s", store.path, time.Now().Format("20060102-150405.000"))
	return backup, os.Rename(store.path, backup)
}

// Save writes a temp file and renames it. Writing straight over the old save
// could leave half a file if the power went out; a rename is all or nothing.
// It does nothing when the state has not changed.
func (store *Store) Save(state game.State) error {
	// Indented, so a person can read and edit the file.
	contents, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return err
	}
	// The game saves every few seconds, even while paused. Skipping identical
	// saves avoids wearing out the disk for nothing.
	if bytes.Equal(contents, store.lastSaved) {
		return nil
	}

	// The temp file goes in the same folder because a rename is only all or
	// nothing within one disk, and the system temp folder may be on another.
	dir := filepath.Dir(store.path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tempFile, err := os.CreateTemp(dir, ".save-*.tmp")
	if err != nil {
		return err
	}
	// Cleans up if a step below fails. After a successful rename there is
	// nothing left to remove, so the error is expected and safe to ignore.
	defer func() { _ = os.Remove(tempFile.Name()) }()

	_, err = tempFile.Write(contents)
	if err == nil {
		// The system may hold writes in memory for a while. Sync forces them
		// onto the disk, so the rename never points at an unfinished file.
		err = tempFile.Sync()
	}
	// Always close, even after a failure, but report the earliest error because
	// that one is the real cause.
	if closeErr := tempFile.Close(); err == nil {
		err = closeErr
	}
	if err == nil {
		err = os.Rename(tempFile.Name(), store.path)
	}
	if err != nil {
		return err
	}

	// Only remembered after success, so a failed save is tried again next time.
	store.lastSaved = contents
	return nil
}
