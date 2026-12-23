// Package store keeps the game in one JSON file.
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

type Store struct {
	path string
	last []byte
}

func New(path string) *Store { return &Store{path: path} }

// Load returns nil with no error when there is no save yet. A *CorruptError
// means the file was read but makes no sense; any other error is a disk problem.
func (s *Store) Load() (*game.State, error) {
	b, err := os.ReadFile(s.path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var st game.State
	if err := json.Unmarshal(b, &st); err != nil {
		return nil, &CorruptError{err}
	}
	return &st, nil
}

type CorruptError struct{ Err error }

func (e *CorruptError) Error() string { return "unreadable save: " + e.Err.Error() }
func (e *CorruptError) Unwrap() error { return e.Err }

// SetAside renames a bad save so that it is never overwritten.
func (s *Store) SetAside() (string, error) {
	backup := fmt.Sprintf("%s.bad-%s", s.path, time.Now().Format("20060102-150405.000"))
	return backup, os.Rename(s.path, backup)
}

// Save writes a temp file and renames it, so a crash never leaves half a save.
// It does nothing when the state has not changed.
func (s *Store) Save(st game.State) error {
	b, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	if bytes.Equal(b, s.last) {
		return nil
	}
	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".save-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name()) // fails harmlessly once renamed
	_, err = f.Write(b)
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(f.Name(), s.path)
	}
	if err != nil {
		return err
	}
	s.last = b
	return nil
}
