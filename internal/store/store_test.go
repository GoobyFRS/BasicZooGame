package store

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/GoobyFRS/BasicZooGame/internal/game"
)

func TestSaveAndLoad(t *testing.T) {
	path := filepath.Join(t.TempDir(), "data", "save.json")
	if st, err := New(path).Load(); st != nil || err != nil {
		t.Fatalf("missing save: got %v, %v", st, err)
	}
	if err := New(path).Save(game.State{Version: 1, Money: 42}); err != nil {
		t.Fatal(err)
	}
	st, err := New(path).Load()
	if err != nil || st.Money != 42 {
		t.Fatalf("got %+v, %v", st, err)
	}
}

func TestBadSaveIsKept(t *testing.T) {
	path := filepath.Join(t.TempDir(), "save.json")
	if err := os.WriteFile(path, []byte("{oops"), 0o644); err != nil {
		t.Fatal(err)
	}
	s := New(path)
	var corrupt *CorruptError
	if _, err := s.Load(); !errors.As(err, &corrupt) {
		t.Fatalf("got %v, want a CorruptError", err)
	}
	backup, err := s.SetAside()
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(backup); string(b) != "{oops" {
		t.Fatalf("backup holds %q", b)
	}
}
