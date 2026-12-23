// Package game holds the rules. It does no HTTP, disk or clock access: callers
// pass in elapsed time and a random source. It is not safe for concurrent use.
package game

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"slices"

	"github.com/GoobyFRS/BasicZooGame/internal/config"
)

const (
	StateVersion = 1

	PhaseDay    = "day"
	PhaseReport = "report"

	// Seconds of typing the word limiter can bank, to absorb network jitter.
	typingBurstSeconds = 2
)

var ErrNotAllowed = errors.New("not allowed right now")

// State is everything that is saved to disk.
type State struct {
	Version    int      `json:"version"`
	Phase      string   `json:"phase"`
	Day        int      `json:"day"`
	Elapsed    float64  `json:"elapsed_seconds"`
	Money      int      `json:"money"`
	XP         int      `json:"xp"`
	Words      int      `json:"words"`
	Owned      []string `json:"owned"`
	Weather    string   `json:"weather"`
	GuestRoll  float64  `json:"guest_roll"`
	GuestPart  float64  `json:"guest_part"` // fraction of the next guest
	BreakTimer float64  `json:"break_timer"`
	LastAlert  int      `json:"last_alert"`
	Alert      *Alert   `json:"alert,omitempty"`
	Today      Today    `json:"today"`
}

type Alert struct {
	ID   int    `json:"id"`
	Item string `json:"item"`
	Text string `json:"text"`
}

// Today is what the end-of-day report shows.
type Today struct {
	Guests     int `json:"guests"`
	Money      int `json:"money"`
	XP         int `json:"xp"`
	Words      int `json:"words"`
	Fixed      int `json:"fixed"`
	StartLevel int `json:"start_level"`
	Stars      int `json:"stars"`
}

type Game struct {
	State State

	cfg       *config.Config
	rng       *rand.Rand
	idle      float64 // seconds since a client was last seen
	allowance float64 // words the limiter will accept now
}

// New starts a fresh game when saved is nil, otherwise resumes it.
// The game is paused until the first Heartbeat.
func New(cfg *config.Config, saved *State, rng *rand.Rand) (*Game, error) {
	g := &Game{cfg: cfg, rng: rng, idle: cfg.PauseAfterSeconds}
	g.allowance = cfg.Typing.MaxWordsPerSecond * typingBurstSeconds
	if saved == nil {
		g.State = State{Version: StateVersion}
		g.startDay()
	} else {
		if err := saved.check(); err != nil {
			return nil, err
		}
		g.State = *saved
	}

	// The config may have changed since the save was written. Items that were
	// removed stay in Owned, so putting them back in the config restores them.
	for _, it := range cfg.Items {
		if it.Starter && !g.owns(it.ID) {
			g.State.Owned = append(g.State.Owned, it.ID)
		}
	}
	if g.State.Alert != nil && g.item(g.State.Alert.Item) == nil {
		g.State.Alert = nil
	}
	if g.weather() == nil {
		g.State.Weather = g.pickWeather()
	}
	return g, nil
}

func (s *State) check() error {
	switch {
	case s.Version != StateVersion:
		return fmt.Errorf("save has version %d, want %d", s.Version, StateVersion)
	case s.Phase != PhaseDay && s.Phase != PhaseReport:
		return fmt.Errorf("save has unknown phase %q", s.Phase)
	case s.Day < 1 || s.Money < 0 || s.XP < 0 || s.Words < 0 || s.Elapsed < 0 || s.GuestPart < 0 || s.BreakTimer < 0:
		return errors.New("save has a number out of range")
	}
	return nil
}

// Heartbeat records that a visible client is watching.
func (g *Game) Heartbeat() { g.idle = 0 }

// Step moves the game forward by dt seconds.
func (g *Game) Step(dt float64) {
	rate := g.cfg.Typing.MaxWordsPerSecond
	g.allowance = min(g.allowance+rate*dt, rate*typingBurstSeconds)

	if g.idle >= g.cfg.PauseAfterSeconds {
		return
	}
	g.idle += dt
	s := &g.State
	if s.Phase != PhaseDay {
		return
	}

	dt = max(0, min(dt, g.cfg.DaySeconds-s.Elapsed))
	s.Elapsed += dt

	s.GuestPart += g.GuestsPerDay() * dt / g.cfg.DaySeconds
	guests := int(s.GuestPart + 1e-9)
	s.GuestPart = max(0, s.GuestPart-float64(guests))
	s.Today.Guests += guests
	g.earn(guests*(g.cfg.TicketPrice+g.effect(config.EffectMoneyPerGuest)), guests*g.cfg.XPPerGuest)

	s.BreakTimer += dt
	for s.BreakTimer >= g.cfg.Breakdowns.CheckSeconds {
		s.BreakTimer -= g.cfg.Breakdowns.CheckSeconds
		if s.Alert == nil && g.rng.Float64() < g.cfg.Breakdowns.Chance {
			g.breakSomething()
		}
	}

	if s.Elapsed >= g.cfg.DaySeconds {
		s.Phase = PhaseReport
		s.Today.Stars = g.stars()
	}
}

// GuestsPerDay is today's guest total at the current level and working zones.
func (g *Game) GuestsPerDay() float64 {
	base := g.cfg.BaseGuests + g.cfg.GuestsPerLevel*g.Level() + g.effect(config.EffectAppeal)
	return float64(base) * g.weather().Guests * g.State.GuestRoll
}

// Type counts words from the word doc and returns how many were accepted.
func (g *Game) Type(words int) int {
	s := &g.State
	if s.Phase != PhaseDay || words <= 0 {
		return 0
	}
	words = min(words, int(g.allowance))
	g.allowance -= float64(words)

	t := g.cfg.Typing
	before := s.Words / t.WordsPerPayout
	s.Words += words
	s.Today.Words += words
	payouts := s.Words/t.WordsPerPayout - before
	g.earn(payouts*t.Money, payouts*t.XP)
	return words
}

func (g *Game) Buy(id string) error {
	s := &g.State
	it := g.item(id)
	if s.Phase != PhaseDay || it == nil || g.owns(id) || g.Level() < it.Level || s.Money < it.Price {
		return ErrNotAllowed
	}
	s.Money -= it.Price
	s.Owned = append(s.Owned, id)
	return nil
}

func (g *Game) Fix(alertID int) error {
	s := &g.State
	if s.Phase != PhaseDay || s.Alert == nil || s.Alert.ID != alertID {
		return ErrNotAllowed
	}
	s.Alert = nil
	s.Today.Fixed++
	g.earn(0, g.cfg.Breakdowns.FixXP)
	return nil
}

func (g *Game) NextDay() error {
	if g.State.Phase != PhaseReport {
		return ErrNotAllowed
	}
	g.startDay()
	return nil
}

func (g *Game) startDay() {
	s := &g.State
	s.Phase = PhaseDay
	s.Day++
	s.Elapsed = 0
	s.Weather = g.pickWeather()
	s.GuestRoll = 0.9 + 0.2*g.rng.Float64()
	s.Today = Today{StartLevel: g.Level()}
}

func (g *Game) earn(money, xp int) {
	g.State.Money += money
	g.State.XP += xp
	g.State.Today.Money += money
	g.State.Today.XP += xp
}

// stars is always 3 to 5: one extra for a typing payout's worth of words,
// one extra for ending the day with nothing broken.
func (g *Game) stars() int {
	n := 3
	if g.State.Today.Words >= g.cfg.Typing.WordsPerPayout {
		n++
	}
	if g.State.Alert == nil {
		n++
	}
	return n
}

// xpFor is the total XP needed to reach a level.
func (g *Game) xpFor(level int) int {
	l := g.cfg.Levels
	return level*l.BaseXP + l.XPStep*level*(level-1)/2
}

func (g *Game) Level() int {
	level := 0
	for level < g.cfg.Levels.Max && g.State.XP >= g.xpFor(level+1) {
		level++
	}
	return level
}

func (g *Game) breakSomething() {
	var owned []config.Item
	for _, it := range g.cfg.Items {
		if g.owns(it.ID) {
			owned = append(owned, it)
		}
	}
	if len(owned) == 0 {
		return
	}
	it := owned[g.rng.IntN(len(owned))]
	text := it.Name + " needs help!"
	if len(it.Breakdowns) > 0 {
		text = it.Breakdowns[g.rng.IntN(len(it.Breakdowns))]
	}
	g.State.LastAlert++
	g.State.Alert = &Alert{ID: g.State.LastAlert, Item: it.ID, Text: "Oh no! " + text}
}

// effect sums one effect over everything owned and working.
func (g *Game) effect(name string) int {
	sum := 0
	for _, it := range g.cfg.Items {
		if g.owns(it.ID) && !g.broken(it.ID) {
			sum += it.Effects[name]
		}
	}
	return sum
}

func (g *Game) pickWeather() string {
	total := 0
	for _, w := range g.cfg.Weather {
		total += w.Weight
	}
	n := g.rng.IntN(total)
	for _, w := range g.cfg.Weather {
		if n < w.Weight {
			return w.ID
		}
		n -= w.Weight
	}
	panic("unreachable: weather weights are validated")
}

func (g *Game) weather() *config.Weather {
	for i := range g.cfg.Weather {
		if g.cfg.Weather[i].ID == g.State.Weather {
			return &g.cfg.Weather[i]
		}
	}
	return nil
}

func (g *Game) item(id string) *config.Item {
	for i := range g.cfg.Items {
		if g.cfg.Items[i].ID == id {
			return &g.cfg.Items[i]
		}
	}
	return nil
}

func (g *Game) owns(id string) bool { return slices.Contains(g.State.Owned, id) }

func (g *Game) broken(id string) bool {
	return g.State.Alert != nil && g.State.Alert.Item == id
}
