// Package web serves the page and the API, and runs the game clock.
//
// The game runs here on the server, not in the browser, so every computer in the
// house shows the same zoo.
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

// static holds the page's files. The go:embed line below is an instruction to the
// compiler, not a normal comment: it packs them into the program, so the server
// does not depend on finding them on disk.
//
//go:embed static
var static embed.FS

const (
	// tick is how often the game moves forward. It is shorter than the
	// browser's one-second refresh, so every refresh has something new.
	tick = 250 * time.Millisecond
	// saveEvery limits how much play a power cut can lose.
	saveEvery = 10 * time.Second
	// maxBodyBytes is far more than any real request needs. The limit stops a
	// huge one from filling up memory.
	maxBodyBytes = 1024
)

// Server connects browsers to one shared game.
type Server struct {
	// mu guards game and store. The clock and every request run at the same
	// time, and two of them changing the game at once would corrupt it.
	mu    sync.Mutex
	game  *game.Game
	store *store.Store
}

// New returns a Server that plays zoo and writes its progress to saves.
func New(zoo *game.Game, saves *store.Store) *Server { return &Server{game: zoo, store: saves} }

// Run advances the game until ctx ends, then saves one last time.
func (server *Server) Run(ctx context.Context) {
	ticker := time.NewTicker(tick)
	defer ticker.Stop()
	lastTick, lastSave := time.Now(), time.Now()
	for {
		select {
		case <-ctx.Done():
			server.Save()
			return
		case now := <-ticker.C:
			// Measure the real time that passed, because ticks can come late.
			// Capped, so a computer waking from sleep does not skip ahead.
			elapsed := min(now.Sub(lastTick), time.Second)
			lastTick = now

			server.mu.Lock()
			phaseBefore := server.game.State.Phase
			// Only logged: a refused step changes nothing, and the next one is
			// a moment away.
			if err := server.game.Step(elapsed.Seconds()); err != nil {
				log.Printf("could not move the clock: %v", err)
			}
			// The end of a day is a big moment, so save it without waiting.
			if server.game.State.Phase != phaseBefore || now.Sub(lastSave) >= saveEvery {
				server.saveLocked()
				lastSave = now
			}
			server.mu.Unlock()
		}
	}
}

// Save writes the game to disk now.
func (server *Server) Save() {
	server.mu.Lock()
	defer server.mu.Unlock()
	server.saveLocked()
}

// saveLocked does the saving for callers that already hold the lock. It has to be
// separate from Save because locking twice would freeze the server forever.
func (server *Server) saveLocked() {
	// If a bug ever breaks the state, the last good save is worth more than the
	// newest one, so leave the file alone.
	if err := server.game.State.Check(); err != nil {
		log.Printf("not saving, to protect the last good save: %v", err)
		return
	}
	// Only logged, because she can keep playing and the next save may work.
	if err := server.store.Save(server.game.State); err != nil {
		log.Printf("could not save: %v", err)
	}
}

// Handler returns the routes for the page and the API.
func (server *Server) Handler() http.Handler {
	// The embedded files sit under "static/". Stepping into that folder lets the
	// browser ask for /app.js instead of /static/app.js.
	files, err := fs.Sub(static, "static")
	if err != nil {
		// Can only happen if the code above is wrong, so stop right away.
		panic(err)
	}
	mux := http.NewServeMux()
	mux.Handle("GET /", http.FileServerFS(files))
	mux.HandleFunc("GET /api/state", server.handleState)
	mux.HandleFunc("POST /api/type", server.handleType)
	mux.HandleFunc("POST /api/buy", server.handleBuy)
	mux.HandleFunc("POST /api/fix", server.handleFix)
	mux.HandleFunc("POST /api/next-day", server.handleNextDay)

	// Without this, a browser could keep using old files after an update.
	noCache := http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		writer.Header().Set("Cache-Control", "no-store")
		mux.ServeHTTP(writer, request)
	})
	// There is no login, so this stops other websites open in the same browser
	// from sending actions to the zoo.
	return http.NewCrossOriginProtection().Handler(noCache)
}

func (server *Server) handleState(writer http.ResponseWriter, request *http.Request) {
	// Nothing to do: reply itself records the heartbeat and sends the state.
	server.reply(writer, func() error { return nil })
}

func (server *Server) handleType(writer http.ResponseWriter, request *http.Request) {
	var input struct {
		Words int `json:"words"`
	}
	if !readJSON(writer, request, &input) {
		return
	}
	server.reply(writer, func() error {
		// The accepted count is not needed: the reply has the new total.
		_ = server.game.Type(input.Words)
		return nil
	})
}

func (server *Server) handleBuy(writer http.ResponseWriter, request *http.Request) {
	var input struct {
		ID string `json:"id"`
	}
	if !readJSON(writer, request, &input) {
		return
	}
	server.reply(writer, func() error { return server.saveIfOK(server.game.Buy(input.ID)) })
}

func (server *Server) handleFix(writer http.ResponseWriter, request *http.Request) {
	var input struct {
		AlertID int `json:"alert_id"`
	}
	if !readJSON(writer, request, &input) {
		return
	}
	server.reply(writer, func() error { return server.game.Fix(input.AlertID) })
}

func (server *Server) handleNextDay(writer http.ResponseWriter, request *http.Request) {
	server.reply(writer, func() error { return server.saveIfOK(server.game.NextDay()) })
}

// saveIfOK saves right after an important action, so a purchase is not lost to a
// crash. It passes the error along so it can wrap the action in one line.
// The caller must hold the lock.
func (server *Server) saveIfOK(err error) error {
	if err == nil {
		server.saveLocked()
	}
	return err
}

// reply runs an action and always answers with the current state, so the
// client can correct itself. A refused action gets status 409 (Conflict).
func (server *Server) reply(writer http.ResponseWriter, action func() error) {
	server.mu.Lock()
	server.game.Heartbeat()
	err := action()
	view := server.game.View()
	// Unlocked before sending, so one slow browser cannot hold up the game.
	server.mu.Unlock()

	writer.Header().Set("Content-Type", "application/json")
	if err != nil {
		writer.WriteHeader(http.StatusConflict)
	}
	// Ignored on purpose: this fails when the browser has gone away, and then
	// there is nobody left to tell. A visible page asks again every second anyway.
	_ = json.NewEncoder(writer).Encode(view)
}

// readJSON fills target from the request. When it returns false it has already
// sent the error, so the caller must not write anything more.
func readJSON(writer http.ResponseWriter, request *http.Request, target any) bool {
	body := http.MaxBytesReader(writer, request.Body, maxBodyBytes)
	if err := json.NewDecoder(body).Decode(target); err != nil {
		http.Error(writer, "bad request", http.StatusBadRequest)
		return false
	}
	return true
}
