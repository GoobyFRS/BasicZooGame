// Package main starts Zoo Boss, a pretend-work game for a small zoo owner.
//
// This file only connects the other packages together. The rules, the save file
// and the web pages each live in their own package under internal/, so that one
// can be changed or tested without touching the others. See README.md.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"math/rand/v2"
	"net/http"
	"os/signal"
	"syscall"
	"time"

	"github.com/GoobyFRS/BasicZooGame/internal/config"
	"github.com/GoobyFRS/BasicZooGame/internal/game"
	"github.com/GoobyFRS/BasicZooGame/internal/store"
	"github.com/GoobyFRS/BasicZooGame/internal/web"
)

func main() {
	// Each flag has a default, so a plain "go run ." works with no setup.
	addr := flag.String("addr", ":3003", "address to listen on")
	configDir := flag.String("config", "config", "folder with game.json and unlocks.json")
	savePath := flag.String("save", "data/save.json", "save file")
	daySeconds := flag.Float64("day-seconds", 0, "override the length of a day, for testing")
	flag.Parse()

	// The real work is in run because log.Fatal exits at once and skips every
	// deferred cleanup. By the time run returns, its cleanup is already done.
	if err := run(*addr, *configDir, *savePath, *daySeconds); err != nil {
		log.Fatal(err)
	}
}

// run starts the game and blocks until the server fails or is told to stop.
func run(addr, configDir, savePath string, daySeconds float64) error {
	cfg, err := config.Load(configDir)
	if err != nil {
		return err
	}
	// Zero is the flag's default and means "not given", so game.json decides.
	if daySeconds > 0 {
		cfg.DaySeconds = daySeconds
		// Load checked the files, but this value did not come from a file.
		if err := cfg.Validate(); err != nil {
			return fmt.Errorf("bad -day-seconds: %w", err)
		}
	}
	saves := store.New(savePath)
	zoo, err := openZoo(cfg, saves)
	if err != nil {
		return err
	}

	// Without this, Ctrl+C (SIGINT) or a service stop (SIGTERM) would kill the
	// program instantly and lose any progress since the last save.
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	return serve(ctx, addr, web.New(zoo, saves))
}

// serve runs the web server and the game clock until ctx ends or the server fails.
func serve(ctx context.Context, addr string, zooServer *web.Server) error {
	// The timeout stops a stalled connection from being held open forever.
	httpServer := &http.Server{Addr: addr, Handler: zooServer.Handler(), ReadHeaderTimeout: 5 * time.Second}

	// ListenAndServe blocks, so it gets its own goroutine. The channel has room
	// for one error so that goroutine can finish even if nobody is reading.
	failed := make(chan error, 1)
	go func() { failed <- httpServer.ListenAndServe() }()
	log.Printf("Zoo Boss is open on %s", addr)

	// The clock has its own context, separate from ctx, because it must keep
	// running until the web server has finished its last request.
	clockDone := make(chan struct{})
	clockCtx, stopClock := context.WithCancel(context.Background())
	go func() {
		zooServer.Run(clockCtx)
		close(clockDone)
	}()

	// Wait for whichever comes first: the server breaking, or a request to stop.
	var err error
	select {
	case err = <-failed:
	case <-ctx.Done():
		log.Print("closing the zoo")
		// Give open requests a moment to finish, but never hang on exit.
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		err = httpServer.Shutdown(shutdownCtx)
	}

	// The clock saves as it stops. Stopping it after the last request means that
	// final save has everything, and waiting means we do not exit halfway through.
	stopClock()
	<-clockDone
	return err
}

// openZoo resumes the saved game, or starts a new one if there is none.
// A save that makes no sense is set aside, never overwritten, because a person
// may still be able to repair it by hand.
func openZoo(cfg *config.Config, saves *store.Store) (*game.Game, error) {
	// Random seeds make each run different. Tests pass fixed seeds instead.
	rng := rand.New(rand.NewPCG(rand.Uint64(), rand.Uint64()))

	saved, err := saves.Load()
	// A disk problem might be temporary, so stop here instead of treating a
	// possibly good save as a broken one.
	var corrupt *store.CorruptError
	if err != nil && !errors.As(err, &corrupt) {
		return nil, err
	}
	if err == nil {
		// Valid JSON can still hold impossible values, so New checks it too.
		var zoo *game.Game
		if zoo, err = game.New(cfg, saved, rng); err == nil {
			return zoo, nil
		}
	}

	backup, moveErr := saves.SetAside()
	if moveErr != nil {
		// Starting anyway would overwrite the bad save, so give up instead.
		return nil, moveErr
	}
	log.Printf("%v; kept it as %s and started a new zoo", err, backup)
	return game.New(cfg, nil, rng)
}
