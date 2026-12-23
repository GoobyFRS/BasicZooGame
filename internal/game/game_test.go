package game

import (
	"math"
	"math/rand/v2"
	"testing"

	"github.com/GoobyFRS/BasicZooGame/internal/config"
)

// newGame has breakdowns off and a fixed guest roll, so results are exact.
func newGame(test *testing.T) *Game {
	test.Helper() // makes a failure point at the test, not at this function
	cfg, err := config.Load("../../config")
	if err != nil {
		test.Fatal(err)
	}
	cfg.Breakdowns.Chance = 0
	// Fixed seeds give the same "random" numbers on every run.
	game, err := New(cfg, nil, rand.New(rand.NewPCG(1, 2)))
	if err != nil {
		test.Fatal(err)
	}
	game.State.Weather, game.State.GuestRoll = "cloudy", 1
	// A new game is paused until someone is watching.
	game.Heartbeat()
	return game
}

// run plays for a while in quarter-second steps, like the real server does, with
// a client watching the whole time.
func run(test *testing.T, game *Game, seconds int) {
	test.Helper()
	for range seconds * 4 {
		game.Heartbeat()
		step(test, game, 0.25)
	}
}

// step fails the test if the step is refused, so no test can miss an error.
func step(test *testing.T, game *Game, seconds float64) {
	test.Helper()
	if err := game.Step(seconds); err != nil {
		test.Fatal(err)
	}
}

// equal uses Errorf, not Fatalf, so one run can show every wrong value.
func equal[Value comparable](test *testing.T, what string, got, want Value) {
	test.Helper()
	if got != want {
		test.Errorf("%s: got %v, want %v", what, got, want)
	}
}

// Test_Level_boundaries checks the XP just below and exactly at a level, because
// that is where off-by-one mistakes hide.
func Test_Level_boundaries(test *testing.T) {
	game := newGame(test)
	for _, testCase := range []struct{ xp, level int }{
		{0, 0}, {49, 0}, {50, 1}, {109, 1}, {110, 2}, {54499, 99}, {54500, 100}, {999999, 100},
	} {
		game.State.XP = testCase.xp
		if got := game.Level(); got != testCase.level {
			test.Errorf("%d XP: got level %d, want %d", testCase.xp, got, testCase.level)
		}
	}
}

func Test_Step_fullDay(test *testing.T) {
	game := newGame(test)
	game.cfg.GuestsPerLevel = 0 // keep the rate constant through the day
	run(test, game, 299)
	equal(test, "phase before closing", game.State.Phase, PhaseDay)
	run(test, game, 5)
	equal(test, "phase after closing", game.State.Phase, PhaseReport)
	equal(test, "guests", game.State.Today.Guests, 40)
	equal(test, "money", game.State.Money, 200)

	// The zoo must stand still while she looks at the report.
	run(test, game, 60)
	equal(test, "money during the report", game.State.Money, 200)

	equal(test, "next day", game.NextDay(), nil)
	equal(test, "second click", game.NextDay(), ErrNotAllowed)
	equal(test, "day", game.State.Day, 2)
	equal(test, "guests reset", game.State.Today.Guests, 0)
}

func Test_GuestsPerDay_weather(test *testing.T) {
	game := newGame(test)
	for id, want := range map[string]float64{"sunny": 48, "cloudy": 40, "rainy": 28, "snowy": 20} {
		game.State.Weather = id
		// Decimal math is not exact, so allow a tiny difference.
		if got := game.GuestsPerDay(); got < want-1e-6 || got > want+1e-6 {
			test.Errorf("%s: got %v guests, want %v", id, got, want)
		}
	}
}

func Test_Type_payout(test *testing.T) {
	game := newGame(test)
	game.Type(60)
	// Refill the typing allowance, so the limiter does not affect this test.
	step(test, game, 1)
	money, xp := game.State.Money, game.State.XP
	game.Type(39)
	equal(test, "money at 99 words", game.State.Money, money)
	game.Type(1)
	equal(test, "money at 100 words", game.State.Money, money+25)
	equal(test, "xp at 100 words", game.State.XP, xp+10)
	equal(test, "negative words", game.Type(-5), 0)
}

func Test_Type_isCapped(test *testing.T) {
	game := newGame(test)
	equal(test, "burst", game.Type(1000), 80)
	equal(test, "right after", game.Type(1000), 0)
	step(test, game, 1)
	equal(test, "one second later", game.Type(1000), 40)
}

// Test_Step_pausesWithoutClients does not use run, because run sends heartbeats
// and the point here is that nobody is watching.
func Test_Step_pausesWithoutClients(test *testing.T) {
	game := newGame(test)
	for range 400 {
		step(test, game, 0.25)
	}
	equal(test, "elapsed", game.State.Elapsed, 15.0)
	game.Heartbeat()
	step(test, game, 0.25)
	equal(test, "elapsed after return", game.State.Elapsed, 15.25)
}

// Test_Buy_rules breaks one rule at a time, so we know each is checked on its own.
func Test_Buy_rules(test *testing.T) {
	game := newGame(test)
	game.State.XP, game.State.Money = 110, 299
	equal(test, "too little money", game.Buy("elephants"), ErrNotAllowed)
	game.State.XP, game.State.Money = 109, 1000
	equal(test, "level too low", game.Buy("elephants"), ErrNotAllowed)
	game.State.XP = 110
	equal(test, "unknown item", game.Buy("dragons"), ErrNotAllowed)
	equal(test, "allowed", game.Buy("elephants"), nil)
	equal(test, "twice", game.Buy("elephants"), ErrNotAllowed)
	equal(test, "money", game.State.Money, 700)
}

func Test_Fix_brokenItem(test *testing.T) {
	game := newGame(test)
	game.cfg.Breakdowns.Chance = 1 // certain, so the test does not rely on luck
	guestsBefore := game.GuestsPerDay()
	run(test, game, 61)
	alert := game.State.Alert
	if alert == nil {
		test.Fatal("nothing broke")
	}
	// Two starter zones give 10 each, so 10 means the broken one is left out.
	if got := game.effect(config.EffectAppeal); got != 10 {
		test.Errorf("broken zone still counts: appeal %d", got)
	}
	run(test, game, 60)
	equal(test, "still the same alert", game.State.Alert.ID, alert.ID)

	xp := game.State.XP
	equal(test, "wrong alert", game.Fix(alert.ID+1), ErrNotAllowed)
	equal(test, "fix", game.Fix(alert.ID), nil)
	equal(test, "fix twice", game.Fix(alert.ID), ErrNotAllowed)
	equal(test, "xp", game.State.XP, xp+5)
	if game.GuestsPerDay() < guestsBefore {
		test.Error("guests did not recover after the fix")
	}
}

// Test_New_resumesSave covers a save that is older than the config, because items
// will be added and removed while she keeps the same zoo.
func Test_New_resumesSave(test *testing.T) {
	game := newGame(test)
	game.State.Owned = append(game.State.Owned, "retired_item")
	game.State.Alert = &Alert{ID: 3, Item: "retired_item"}
	saved := game.State
	resumed, err := New(game.cfg, &saved, game.rng)
	if err != nil {
		test.Fatal(err)
	}
	equal(test, "alert for a removed item", resumed.State.Alert, nil)
	equal(test, "removed item is remembered", resumed.owns("retired_item"), true)

	saved.Version = 99
	if _, err := New(game.cfg, &saved, game.rng); err == nil {
		test.Error("accepted a save from an unknown version")
	}
}

// Test_Step_badLength makes sure a refused step leaves the zoo untouched.
func Test_Step_badLength(test *testing.T) {
	game := newGame(test)
	for _, seconds := range []float64{-1, maxStepSeconds + 1, math.NaN(), math.Inf(1)} {
		equal(test, "error", game.Step(seconds), ErrBadStep)
	}
	equal(test, "elapsed", game.State.Elapsed, 0.0)
}

// Test_Step_hugeBreakTimer covers a timer so big that subtracting from it changes
// nothing. An unlimited loop would then never end and would freeze the server.
func Test_Step_hugeBreakTimer(test *testing.T) {
	game := newGame(test)
	game.State.BreakTimer = 1e300
	step(test, game, 0.25)
	if game.State.BreakTimer >= game.cfg.Breakdowns.CheckSeconds {
		test.Errorf("timer is still %v", game.State.BreakTimer)
	}
}

func Test_Check_rejectsBadState(test *testing.T) {
	for name, damage := range map[string]func(*State){
		"negative money":   func(state *State) { state.Money = -1 },
		"huge xp":          func(state *State) { state.XP = maxTotal + 1 },
		"huge break timer": func(state *State) { state.BreakTimer = 1e300 },
		"negative luck":    func(state *State) { state.GuestRoll = -1 },
		"unknown phase":    func(state *State) { state.Phase = "lunch" },
	} {
		test.Run(name, func(test *testing.T) {
			state := newGame(test).State
			equal(test, "before the damage", state.Check(), nil)
			damage(&state)
			if state.Check() == nil {
				test.Error("bad state was accepted")
			}
		})
	}
}

func Test_earn_stopsAtLimit(test *testing.T) {
	game := newGame(test)
	game.State.Money = maxTotal
	game.earn(5, 0)
	equal(test, "money", game.State.Money, maxTotal)
	equal(test, "state is still valid", game.State.Check(), nil)
}
