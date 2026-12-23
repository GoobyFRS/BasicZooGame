// Zoo Boss: a pretend-work game for a small zoo owner. See README.md.
package main

import (
	"context"
	"errors"
	"flag"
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
	addr := flag.String("addr", ":8080", "address to listen on")
	configDir := flag.String("config", "config", "folder with game.json and unlocks.json")
	savePath := flag.String("save", "data/save.json", "save file")
	daySeconds := flag.Float64("day-seconds", 0, "override the length of a day, for testing")
	flag.Parse()

	if err := run(*addr, *configDir, *savePath, *daySeconds); err != nil {
		log.Fatal(err)
	}
}

func run(addr, configDir, savePath string, daySeconds float64) error {
	cfg, err := config.Load(configDir)
	if err != nil {
		return err
	}
	if daySeconds > 0 {
		cfg.DaySeconds = daySeconds
	}
	st := store.New(savePath)
	g, err := open(cfg, st)
	if err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	s := web.New(g, st)
	srv := &http.Server{Addr: addr, Handler: s.Handler(), ReadHeaderTimeout: 5 * time.Second}
	failed := make(chan error, 1)
	go func() { failed <- srv.ListenAndServe() }()
	log.Printf("Zoo Boss is open on %s", addr)

	clockDone := make(chan struct{})
	clock, stopClock := context.WithCancel(context.Background())
	go func() { s.Run(clock); close(clockDone) }()

	select {
	case err = <-failed:
	case <-ctx.Done():
		log.Print("closing the zoo")
		timeout, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		err = srv.Shutdown(timeout)
	}
	stopClock() // after the last request, so the final save has everything
	<-clockDone
	return err
}

// open resumes the saved game. A save that makes no sense is set aside, never overwritten.
func open(cfg *config.Config, st *store.Store) (*game.Game, error) {
	rng := rand.New(rand.NewPCG(rand.Uint64(), rand.Uint64()))
	saved, err := st.Load()
	var corrupt *store.CorruptError
	if err != nil && !errors.As(err, &corrupt) {
		return nil, err
	}
	if err == nil {
		var g *game.Game
		if g, err = game.New(cfg, saved, rng); err == nil {
			return g, nil
		}
	}
	backup, moveErr := st.SetAside()
	if moveErr != nil {
		return nil, moveErr
	}
	log.Printf("%v; kept it as %s and started a new zoo", err, backup)
	return game.New(cfg, nil, rng)
}
