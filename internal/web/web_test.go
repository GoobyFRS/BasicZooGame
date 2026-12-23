package web

import (
	"encoding/json"
	"math/rand/v2"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/GoobyFRS/BasicZooGame/internal/config"
	"github.com/GoobyFRS/BasicZooGame/internal/game"
	"github.com/GoobyFRS/BasicZooGame/internal/store"
)

func TestAPI(t *testing.T) {
	cfg, err := config.Load("../../config")
	if err != nil {
		t.Fatal(err)
	}
	g, err := game.New(cfg, nil, rand.New(rand.NewPCG(1, 2)))
	if err != nil {
		t.Fatal(err)
	}
	g.State.Money, g.State.XP = 1000, 110
	st := store.New(filepath.Join(t.TempDir(), "save.json"))
	h := New(g, st).Handler()

	for _, tt := range []struct {
		method, path, body string
		status             int
	}{
		{"GET", "/", "", 200},
		{"GET", "/app.js", "", 200},
		{"GET", "/api/state", "", 200},
		{"POST", "/api/type", `{"words": 12}`, 200},
		{"POST", "/api/type", `nope`, 400},
		{"POST", "/api/buy", `{"id": "elephants"}`, 200},
		{"POST", "/api/buy", `{"id": "elephants"}`, 409},
		{"POST", "/api/fix", `{"alert_id": 7}`, 409},
		{"POST", "/api/next-day", "", 409},
	} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(tt.method, tt.path, strings.NewReader(tt.body)))
		if w.Code != tt.status {
			t.Errorf("%s %s %s: got %d, want %d", tt.method, tt.path, tt.body, w.Code, tt.status)
		}
		if strings.HasPrefix(tt.path, "/api/") && w.Code != 400 {
			var v game.View
			if err := json.Unmarshal(w.Body.Bytes(), &v); err != nil || len(v.Items) == 0 {
				t.Errorf("%s: no state in the reply: %v", tt.path, err)
			}
		}
	}

	saved, err := st.Load()
	if err != nil || saved == nil || saved.Money != 700 {
		t.Errorf("purchase was not saved: %+v, %v", saved, err)
	}
}
