package store

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/GoobyFRS/BasicZooGame/internal/game"
)

func Test_Save_canBeLoadedAgain(test *testing.T) {
	// The "data" folder does not exist yet, which proves that Save creates it.
	path := filepath.Join(test.TempDir(), "data", "save.json")
	if state, err := New(path).Load(); state != nil || err != nil {
		test.Fatalf("missing save: got %v, %v", state, err)
	}
	if err := New(path).Save(game.State{Version: 1, Money: 42}); err != nil {
		test.Fatal(err)
	}
	// A new Store acts like a restarted server: it knows only what is on disk.
	state, err := New(path).Load()
	if err != nil || state.Money != 42 {
		test.Fatalf("got %+v, %v", state, err)
	}
}

// Test_SetAside_keepsBadSave guards the promise that progress is never thrown
// away, even when the game cannot read it.
func Test_SetAside_keepsBadSave(test *testing.T) {
	path := filepath.Join(test.TempDir(), "save.json")
	if err := os.WriteFile(path, []byte("{oops"), 0o644); err != nil {
		test.Fatal(err)
	}
	store := New(path)
	var corrupt *CorruptError
	if _, err := store.Load(); !errors.As(err, &corrupt) {
		test.Fatalf("got %v, want a CorruptError", err)
	}
	backup, err := store.SetAside()
	if err != nil {
		test.Fatal(err)
	}
	contents, err := os.ReadFile(backup)
	if err != nil {
		test.Fatal(err)
	}
	if string(contents) != "{oops" {
		test.Fatalf("backup holds %q", contents)
	}
}
