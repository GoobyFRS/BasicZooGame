package game

import (
	"math/rand/v2"
	"testing"

	"github.com/GoobyFRS/BasicZooGame/internal/config"
)

// newGame has breakdowns off and a fixed guest roll, so results are exact.
func newGame(t *testing.T) *Game {
	t.Helper()
	cfg, err := config.Load("../../config")
	if err != nil {
		t.Fatal(err)
	}
	cfg.Breakdowns.Chance = 0
	g, err := New(cfg, nil, rand.New(rand.NewPCG(1, 2)))
	if err != nil {
		t.Fatal(err)
	}
	g.State.Weather, g.State.GuestRoll = "cloudy", 1
	g.Heartbeat()
	return g
}

func run(g *Game, seconds int) {
	for i := 0; i < seconds*4; i++ {
		g.Heartbeat()
		g.Step(0.25)
	}
}

func equal[T comparable](t *testing.T, what string, got, want T) {
	t.Helper()
	if got != want {
		t.Errorf("%s: got %v, want %v", what, got, want)
	}
}

func TestLevelBoundaries(t *testing.T) {
	g := newGame(t)
	for _, tt := range []struct{ xp, level int }{
		{0, 0}, {49, 0}, {50, 1}, {109, 1}, {110, 2}, {54499, 99}, {54500, 100}, {999999, 100},
	} {
		g.State.XP = tt.xp
		if got := g.Level(); got != tt.level {
			t.Errorf("%d XP: got level %d, want %d", tt.xp, got, tt.level)
		}
	}
}

func TestFullDay(t *testing.T) {
	g := newGame(t)
	g.cfg.GuestsPerLevel = 0 // keep the rate constant through the day
	run(g, 299)
	equal(t, "phase before closing", g.State.Phase, PhaseDay)
	run(g, 5)
	equal(t, "phase after closing", g.State.Phase, PhaseReport)
	equal(t, "guests", g.State.Today.Guests, 40)
	equal(t, "money", g.State.Money, 200)

	run(g, 60)
	equal(t, "money during the report", g.State.Money, 200)

	equal(t, "next day", g.NextDay(), nil)
	equal(t, "second click", g.NextDay(), ErrNotAllowed)
	equal(t, "day", g.State.Day, 2)
	equal(t, "guests reset", g.State.Today.Guests, 0)
}

func TestWeatherChangesGuests(t *testing.T) {
	g := newGame(t)
	for id, want := range map[string]float64{"sunny": 48, "cloudy": 40, "rainy": 28, "snowy": 20} {
		g.State.Weather = id
		if got := g.GuestsPerDay(); got < want-1e-6 || got > want+1e-6 {
			t.Errorf("%s: got %v guests, want %v", id, got, want)
		}
	}
}

func TestTypingPayout(t *testing.T) {
	g := newGame(t)
	g.Type(60)
	run(g, 0)
	g.Step(1)
	money, xp := g.State.Money, g.State.XP
	g.Type(39)
	equal(t, "money at 99 words", g.State.Money, money)
	g.Type(1)
	equal(t, "money at 100 words", g.State.Money, money+25)
	equal(t, "xp at 100 words", g.State.XP, xp+10)
	equal(t, "negative words", g.Type(-5), 0)
}

func TestTypingIsCapped(t *testing.T) {
	g := newGame(t)
	equal(t, "burst", g.Type(1000), 80)
	equal(t, "right after", g.Type(1000), 0)
	g.Step(1)
	equal(t, "one second later", g.Type(1000), 40)
}

func TestPausesWithoutClients(t *testing.T) {
	g := newGame(t)
	for i := 0; i < 400; i++ {
		g.Step(0.25)
	}
	equal(t, "elapsed", g.State.Elapsed, 15.0)
	g.Heartbeat()
	g.Step(0.25)
	equal(t, "elapsed after return", g.State.Elapsed, 15.25)
}

func TestBuy(t *testing.T) {
	g := newGame(t)
	g.State.XP, g.State.Money = 110, 299
	equal(t, "too little money", g.Buy("elephants"), ErrNotAllowed)
	g.State.XP, g.State.Money = 109, 1000
	equal(t, "level too low", g.Buy("elephants"), ErrNotAllowed)
	g.State.XP = 110
	equal(t, "unknown item", g.Buy("dragons"), ErrNotAllowed)
	equal(t, "allowed", g.Buy("elephants"), nil)
	equal(t, "twice", g.Buy("elephants"), ErrNotAllowed)
	equal(t, "money", g.State.Money, 700)
}

func TestBreakAndFix(t *testing.T) {
	g := newGame(t)
	g.cfg.Breakdowns.Chance = 1
	before := g.GuestsPerDay()
	run(g, 61)
	a := g.State.Alert
	if a == nil {
		t.Fatal("nothing broke")
	}
	if got := g.effect(config.EffectAppeal); got != 10 {
		t.Errorf("broken zone still counts: appeal %d", got)
	}
	run(g, 60)
	equal(t, "still the same alert", g.State.Alert.ID, a.ID)

	xp := g.State.XP
	equal(t, "wrong alert", g.Fix(a.ID+1), ErrNotAllowed)
	equal(t, "fix", g.Fix(a.ID), nil)
	equal(t, "fix twice", g.Fix(a.ID), ErrNotAllowed)
	equal(t, "xp", g.State.XP, xp+5)
	if g.GuestsPerDay() < before {
		t.Error("guests did not recover after the fix")
	}
}

func TestResume(t *testing.T) {
	g := newGame(t)
	g.State.Owned = append(g.State.Owned, "retired_item")
	g.State.Alert = &Alert{ID: 3, Item: "retired_item"}
	saved := g.State
	again, err := New(g.cfg, &saved, g.rng)
	if err != nil {
		t.Fatal(err)
	}
	equal(t, "alert for a removed item", again.State.Alert, nil)
	equal(t, "removed item is remembered", again.owns("retired_item"), true)

	saved.Version = 99
	if _, err := New(g.cfg, &saved, g.rng); err == nil {
		t.Error("accepted a save from an unknown version")
	}
}
