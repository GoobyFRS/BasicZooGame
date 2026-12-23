package web

import (
	"encoding/json"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/GoobyFRS/BasicZooGame/internal/config"
	"github.com/GoobyFRS/BasicZooGame/internal/game"
	"github.com/GoobyFRS/BasicZooGame/internal/store"
)

// Test_Save_protectsLastGoodSave plays the part of a bug that ruins the state.
func Test_Save_protectsLastGoodSave(test *testing.T) {
	cfg, err := config.Load("../../config")
	if err != nil {
		test.Fatal(err)
	}
	zoo, err := game.New(cfg, nil, rand.New(rand.NewPCG(1, 2)))
	if err != nil {
		test.Fatal(err)
	}
	saves := store.New(filepath.Join(test.TempDir(), "save.json"))
	server := New(zoo, saves)
	zoo.State.Money = 42
	server.Save()
	zoo.State.Money = -1
	server.Save()

	saved, err := saves.Load()
	if err != nil || saved == nil || saved.Money != 42 {
		test.Errorf("good save was lost: %+v, %v", saved, err)
	}
}

func Test_Handler_routes(test *testing.T) {
	cfg, err := config.Load("../../config")
	if err != nil {
		test.Fatal(err)
	}
	zoo, err := game.New(cfg, nil, rand.New(rand.NewPCG(1, 2)))
	if err != nil {
		test.Fatal(err)
	}
	// Enough XP and money for the elephants to be for sale.
	zoo.State.Money, zoo.State.XP = 1000, 110
	saves := store.New(filepath.Join(test.TempDir(), "save.json"))
	handler := New(zoo, saves).Handler()

	// The order matters: the second purchase is refused because the first worked.
	for _, testCase := range []struct {
		method, path, body string
		status             int
	}{
		{"GET", "/", "", http.StatusOK},
		{"GET", "/app.js", "", http.StatusOK},
		{"GET", "/api/state", "", http.StatusOK},
		{"POST", "/api/type", `{"words": 12}`, http.StatusOK},
		{"POST", "/api/type", `nope`, http.StatusBadRequest},
		{"POST", "/api/buy", `{"id": "elephants"}`, http.StatusOK},
		{"POST", "/api/buy", `{"id": "elephants"}`, http.StatusConflict},
		{"POST", "/api/fix", `{"alert_id": 7}`, http.StatusConflict},
		{"POST", "/api/next-day", "", http.StatusConflict},
	} {
		// The recorder stands in for a browser, so no real network is needed.
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, httptest.NewRequest(testCase.method, testCase.path, strings.NewReader(testCase.body)))
		if recorder.Code != testCase.status {
			test.Errorf("%s %s %s: got %d, want %d", testCase.method, testCase.path, testCase.body, recorder.Code, testCase.status)
		}
		// Even a refused action must send the state, or the screen could not
		// correct itself.
		if strings.HasPrefix(testCase.path, "/api/") && recorder.Code != http.StatusBadRequest {
			var view game.View
			if err := json.Unmarshal(recorder.Body.Bytes(), &view); err != nil || len(view.Items) == 0 {
				test.Errorf("%s: no state in the reply: %v", testCase.path, err)
			}
		}
	}

	saved, err := saves.Load()
	if err != nil || saved == nil || saved.Money != 700 {
		test.Errorf("purchase was not saved: %+v, %v", saved, err)
	}
}
