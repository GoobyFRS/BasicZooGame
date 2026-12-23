// Package web serves the page and the API, and runs the game clock.
package web

import (
	"context"
	"embed"
	"encoding/json"
	"io/fs"
	"log"
	"net/http"
	"sync"
	"time"

	"github.com/GoobyFRS/BasicZooGame/internal/game"
	"github.com/GoobyFRS/BasicZooGame/internal/store"
)

//go:embed static
var static embed.FS

const (
	tick      = 250 * time.Millisecond
	saveEvery = 10 * time.Second
)

type Server struct {
	mu    sync.Mutex // guards game and store
	game  *game.Game
	store *store.Store
}

func New(g *game.Game, s *store.Store) *Server { return &Server{game: g, store: s} }

// Run advances the game until ctx ends, then saves one last time.
func (s *Server) Run(ctx context.Context) {
	t := time.NewTicker(tick)
	defer t.Stop()
	last, saved := time.Now(), time.Now()
	for {
		select {
		case <-ctx.Done():
			s.Save()
			return
		case now := <-t.C:
			// Capped, so a computer waking from sleep does not skip ahead.
			dt := min(now.Sub(last), time.Second)
			last = now
			s.mu.Lock()
			before := s.game.State.Phase
			s.game.Step(dt.Seconds())
			if s.game.State.Phase != before || now.Sub(saved) >= saveEvery {
				s.save()
				saved = now
			}
			s.mu.Unlock()
		}
	}
}

func (s *Server) Save() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.save()
}

func (s *Server) save() {
	if err := s.store.Save(s.game.State); err != nil {
		log.Printf("could not save: %v", err)
	}
}

func (s *Server) Handler() http.Handler {
	files, err := fs.Sub(static, "static")
	if err != nil {
		panic(err)
	}
	mux := http.NewServeMux()
	mux.Handle("GET /", http.FileServerFS(files))
	mux.HandleFunc("GET /api/state", func(w http.ResponseWriter, r *http.Request) {
		s.reply(w, func() error { return nil })
	})
	mux.HandleFunc("POST /api/type", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Words int `json:"words"`
		}
		if read(w, r, &in) {
			s.reply(w, func() error { s.game.Type(in.Words); return nil })
		}
	})
	mux.HandleFunc("POST /api/buy", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			ID string `json:"id"`
		}
		if read(w, r, &in) {
			s.reply(w, func() error { return s.saveIf(s.game.Buy(in.ID)) })
		}
	})
	mux.HandleFunc("POST /api/fix", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			AlertID int `json:"alert_id"`
		}
		if read(w, r, &in) {
			s.reply(w, func() error { return s.game.Fix(in.AlertID) })
		}
	})
	mux.HandleFunc("POST /api/next-day", func(w http.ResponseWriter, r *http.Request) {
		s.reply(w, func() error { return s.saveIf(s.game.NextDay()) })
	})

	noCache := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		mux.ServeHTTP(w, r)
	})
	return http.NewCrossOriginProtection().Handler(noCache)
}

func (s *Server) saveIf(err error) error {
	if err == nil {
		s.save()
	}
	return err
}

// reply runs an action and always answers with the current state, so the
// client can correct itself. A refused action gets status 409.
func (s *Server) reply(w http.ResponseWriter, action func() error) {
	s.mu.Lock()
	s.game.Heartbeat()
	err := action()
	view := s.game.View()
	s.mu.Unlock()

	w.Header().Set("Content-Type", "application/json")
	if err != nil {
		w.WriteHeader(http.StatusConflict)
	}
	json.NewEncoder(w).Encode(view)
}

func read(w http.ResponseWriter, r *http.Request, into any) bool {
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(into); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return false
	}
	return true
}
