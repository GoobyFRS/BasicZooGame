// Package game holds the rules. It does no HTTP, disk or clock access: callers
// pass in elapsed time and a random source. That lets a test play a whole day in
// an instant and get the same result every time.
//
// It is not safe for concurrent use, so the caller must hold a lock.
package game

import (
	"errors"
	"fmt"
	"math"
	"math/rand/v2"
	"slices"

	"github.com/GoobyFRS/BasicZooGame/internal/config"
)

const (
	// StateVersion is written into every save. Raise it when the save format
	// changes, so an old save is noticed instead of being misread.
	StateVersion = 1

	// PhaseDay is when the zoo is open and time is passing.
	PhaseDay = "day"
	// PhaseReport is when the clock waits for the player to start the next day.
	PhaseReport = "report"

	// typingBurstSeconds is how many seconds of typing the word limiter can
	// bank. Words arrive in batches, and a slow network can deliver two batches
	// at once. Without some slack, honest typing would be thrown away.
	typingBurstSeconds = 2

	// maxStepSeconds is the longest single step. Real steps last a fraction of a
	// second, so anything longer is a bug in the caller.
	maxStepSeconds = 60
	// maxBreakChecks limits the breakdown loop in one step, so that loop is
	// certain to end no matter what the timer holds.
	maxBreakChecks = 100
	// maxTotal is where money, XP and words stop growing. It is out of reach in
	// real play, and small enough that adding to it can never overflow.
	maxTotal = 1_000_000_000_000
	// maxGuestRoll is well above the 1.1 that startDay can roll.
	maxGuestRoll = 2
)

// ErrNotAllowed is returned for any action the rules refuse. One error is enough
// because the player cannot read a reason; the screen just shows the true state.
var ErrNotAllowed = errors.New("not allowed right now")

// ErrBadStep means Step was given a length of time that cannot be right.
var ErrBadStep = errors.New("step length is out of range")

// State is everything that is saved to disk. Anything that must survive a
// restart belongs here; anything that should not belongs in Game.
type State struct {
	Version int      `json:"version"`
	Phase   string   `json:"phase"`
	Day     int      `json:"day"`
	Elapsed float64  `json:"elapsed_seconds"`
	Money   int      `json:"money"`
	XP      int      `json:"xp"`
	Words   int      `json:"words"`
	Owned   []string `json:"owned"`
	Weather string   `json:"weather"`
	// GuestRoll is today's luck. It is saved so that restarting the server
	// does not reroll the day.
	GuestRoll float64 `json:"guest_roll"`
	// GuestPart is the fraction of the next guest. Each step is so short that
	// less than one guest arrives, and rounding that down would lose them all.
	GuestPart  float64 `json:"guest_part"`
	BreakTimer float64 `json:"break_timer"`
	// LastAlert is the newest alert number. Every alert gets a new one, so a
	// late click meant for an old alert cannot fix the next one.
	LastAlert int    `json:"last_alert"`
	Alert     *Alert `json:"alert,omitempty"` // nil when nothing is broken
	Today     Today  `json:"today"`
}

// Alert is one broken thing that is waiting to be fixed.
type Alert struct {
	ID   int    `json:"id"`
	Item string `json:"item"`
	Text string `json:"text"`
}

// Today is what the end-of-day report shows. It is counted separately from the
// lifetime totals in State so that each morning can start from zero.
type Today struct {
	Guests     int `json:"guests"`
	Money      int `json:"money"`
	XP         int `json:"xp"`
	Words      int `json:"words"`
	Fixed      int `json:"fixed"`
	StartLevel int `json:"start_level"`
	Stars      int `json:"stars"`
}

// Game is a zoo being played: the saved State plus what is only needed while the
// server is running.
type Game struct {
	State State

	cfg       *config.Config
	rng       *rand.Rand
	idle      float64 // seconds since a client was last seen
	allowance float64 // words the limiter will accept now
}

// New starts a fresh game when saved is nil, otherwise resumes it.
// The game is paused until the first Heartbeat, so nothing happens in the zoo
// before someone is there to see it.
func New(cfg *config.Config, saved *State, rng *rand.Rand) (*Game, error) {
	if cfg == nil || rng == nil {
		return nil, errors.New("a game needs a config and a random source")
	}
	game := &Game{cfg: cfg, rng: rng, idle: cfg.PauseAfterSeconds}
	game.allowance = cfg.Typing.MaxWordsPerSecond * typingBurstSeconds
	if saved == nil {
		game.State = State{Version: StateVersion}
		game.startDay()
	} else {
		if err := saved.Check(); err != nil {
			return nil, err
		}
		game.State = *saved
	}

	// The config may have changed since the save was written. Items that were
	// removed stay in Owned, so putting them back in the config restores them.
	for _, item := range cfg.Items {
		if item.Starter && !game.owns(item.ID) {
			game.State.Owned = append(game.State.Owned, item.ID)
		}
	}
	// An alert about a removed item would have no picture to show.
	if game.State.Alert != nil && game.item(game.State.Alert.Item) == nil {
		game.State.Alert = nil
	}
	// The rest of the code relies on today's weather being in the config.
	if game.weather() == nil {
		game.State.Weather = game.pickWeather()
	}
	return game, nil
}

// Check reports a state that could not have come from a real game. It guards both
// directions: loading, in case the file was edited by hand, and saving, so that a
// bug in the rules can never replace a good save with a bad one.
func (state *State) Check() error {
	switch {
	case state.Version != StateVersion:
		return fmt.Errorf("save has version %d, want %d", state.Version, StateVersion)
	case state.Phase != PhaseDay && state.Phase != PhaseReport:
		return fmt.Errorf("save has unknown phase %q", state.Phase)
	case state.Day < 1 || !isTotal(state.Money) || !isTotal(state.XP) || !isTotal(state.Words):
		return errors.New("save has a day, money, xp or words value out of range")
	case !isBetween(state.Elapsed, config.MaxSeconds) || !isBetween(state.BreakTimer, config.MaxSeconds):
		return errors.New("save has a timer out of range")
	case !isBetween(state.GuestPart, 1) || !isBetween(state.GuestRoll, maxGuestRoll):
		return errors.New("save has a guest number out of range")
	}
	return nil
}

func isTotal(value int) bool { return value >= 0 && value <= maxTotal }

// isBetween is also false for "not a number", because every comparison with that
// special value is false.
func isBetween(value, highest float64) bool { return value >= 0 && value <= highest }

// Heartbeat records that a visible client is watching, which keeps the game from
// pausing.
func (game *Game) Heartbeat() { game.idle = 0 }

// Step moves the game forward by the given number of seconds. A length that makes
// no sense is refused before anything changes, so the zoo stays as it was.
func (game *Game) Step(seconds float64) error {
	if !isBetween(seconds, maxStepSeconds) {
		return ErrBadStep
	}

	// The typing allowance refills like a bucket: steadily, up to a limit. This
	// happens before the pause check because it follows real time, not zoo time.
	wordsPerSecond := game.cfg.Typing.MaxWordsPerSecond
	game.allowance = min(game.allowance+wordsPerSecond*seconds, wordsPerSecond*typingBurstSeconds)

	// Nobody is watching, so pause. She should never miss part of her day.
	if game.idle >= game.cfg.PauseAfterSeconds {
		return nil
	}
	game.idle += seconds

	// A pointer, so the changes below reach the real state and not a copy.
	state := &game.State
	if state.Phase != PhaseDay {
		return nil
	}

	// Trim the last step so the day never earns more than a full day's income.
	seconds = max(0, min(seconds, game.cfg.DaySeconds-state.Elapsed))
	state.Elapsed += seconds
	game.admitGuests(seconds)
	game.checkBreakdowns(seconds)

	if state.Elapsed >= game.cfg.DaySeconds {
		state.Phase = PhaseReport
		state.Today.Stars = game.stars()
	}
	return nil
}

// admitGuests lets in whole guests and carries the leftover fraction to the next
// step.
func (game *Game) admitGuests(seconds float64) {
	state := &game.State
	state.GuestPart += game.GuestsPerDay() * seconds / game.cfg.DaySeconds
	// The tiny extra makes up for decimals that computers cannot store exactly:
	// without it, 0.9999999999 of a guest would count as none.
	guests := int(state.GuestPart + 1e-9)
	state.GuestPart = max(0, state.GuestPart-float64(guests))
	state.Today.Guests = min(state.Today.Guests+guests, maxTotal)
	moneyPerGuest := game.cfg.TicketPrice + game.effect(config.EffectMoneyPerGuest)
	game.earn(guests*moneyPerGuest, guests*game.cfg.XPPerGuest)
}

// checkBreakdowns rolls for a breakdown each time the timer runs out.
func (game *Game) checkBreakdowns(seconds float64) {
	state := &game.State
	checkSeconds := game.cfg.Breakdowns.CheckSeconds
	state.BreakTimer += seconds
	// A loop and not an if, because one step can cover several checks when the
	// config makes them very frequent.
	for range maxBreakChecks {
		if state.BreakTimer < checkSeconds {
			return
		}
		state.BreakTimer -= checkSeconds
		// Only one alert at a time, so she always has just one thing to do.
		if state.Alert == nil && game.rng.Float64() < game.cfg.Breakdowns.Chance {
			game.breakSomething()
		}
	}
	// Still behind after that many checks, so drop the rest and keep only the
	// remainder. Otherwise the timer could grow without end.
	state.BreakTimer = math.Mod(state.BreakTimer, checkSeconds)
}

// GuestsPerDay is today's guest total at the current level and working zones.
// It is worked out fresh each time, so a purchase or a repair counts right away.
func (game *Game) GuestsPerDay() float64 {
	base := game.cfg.BaseGuests + game.cfg.GuestsPerLevel*game.Level() + game.effect(config.EffectAppeal)
	return float64(base) * game.weather().Guests * game.State.GuestRoll
}

// Type counts words from the word doc and returns how many were accepted. The
// limit is enforced here because the server cannot trust what a browser sends.
func (game *Game) Type(words int) int {
	state := &game.State
	if state.Phase != PhaseDay || words <= 0 {
		return 0
	}
	words = min(words, int(game.allowance))
	game.allowance -= float64(words)

	// Compare completed payouts before and after instead of looking for an
	// exact multiple. Words arrive in batches that can jump past the mark.
	typing := game.cfg.Typing
	payoutsBefore := state.Words / typing.WordsPerPayout
	state.Words = min(state.Words+words, maxTotal)
	state.Today.Words = min(state.Today.Words+words, maxTotal)
	newPayouts := state.Words/typing.WordsPerPayout - payoutsBefore
	game.earn(newPayouts*typing.Money, newPayouts*typing.XP)
	return words
}

// Buy adds an item to the zoo and pays for it. The browser already disables what
// she cannot buy, but its picture may be a second old, so every rule is checked
// again. Refusing owned items also makes a double click harmless.
func (game *Game) Buy(id string) error {
	state := &game.State
	item := game.item(id)
	if state.Phase != PhaseDay || item == nil || game.owns(id) || game.Level() < item.Level || state.Money < item.Price {
		return ErrNotAllowed
	}
	state.Money -= item.Price
	state.Owned = append(state.Owned, id)
	return nil
}

// Fix repairs the broken item. The alert number must match, so a second click
// cannot collect the reward twice.
func (game *Game) Fix(alertID int) error {
	state := &game.State
	if state.Phase != PhaseDay || state.Alert == nil || state.Alert.ID != alertID {
		return ErrNotAllowed
	}
	state.Alert = nil
	state.Today.Fixed++
	game.earn(0, game.cfg.Breakdowns.FixXP)
	return nil
}

// NextDay closes the report. It is refused during the day, so a double click on
// the sun button cannot skip a day.
func (game *Game) NextDay() error {
	if game.State.Phase != PhaseReport {
		return ErrNotAllowed
	}
	game.startDay()
	return nil
}

// startDay resets what belongs to one day. Money, XP and a broken item carry over.
func (game *Game) startDay() {
	state := &game.State
	state.Phase = PhaseDay
	state.Day++
	state.Elapsed = 0
	state.Weather = game.pickWeather()
	// Between 0.9 and 1.1, so two days with the same weather still differ a bit.
	state.GuestRoll = 0.9 + 0.2*game.rng.Float64()
	// Remember the level now, so the report can tell how many were gained.
	state.Today = Today{StartLevel: game.Level()}
}

// earn is the only place that adds money or XP, so the lifetime totals and
// today's report always change together.
func (game *Game) earn(money, xp int) {
	game.State.Money = min(game.State.Money+money, maxTotal)
	game.State.XP = min(game.State.XP+xp, maxTotal)
	game.State.Today.Money = min(game.State.Today.Money+money, maxTotal)
	game.State.Today.XP = min(game.State.Today.XP+xp, maxTotal)
}

// stars is always 3 to 5, because no day should feel like a failure: one extra
// for a typing payout's worth of words, one extra for ending the day with nothing
// broken.
func (game *Game) stars() int {
	count := 3
	if game.State.Today.Words >= game.cfg.Typing.WordsPerPayout {
		count++
	}
	if game.State.Alert == nil {
		count++
	}
	return count
}

// xpFor is the total XP needed to reach a level. Each level costs a fixed step
// more than the last, and such a sum has a shortcut formula, so no loop is needed.
func (game *Game) xpFor(level int) int {
	levels := game.cfg.Levels
	return level*levels.BaseXP + levels.XPStep*level*(level-1)/2
}

// Level is worked out from XP instead of being saved, so the two always match,
// even after the level settings are changed.
func (game *Game) Level() int {
	level := 0
	for level < game.cfg.Levels.Max && game.State.XP >= game.xpFor(level+1) {
		level++
	}
	return level
}

// breakSomething picks one owned item at random and raises an alert for it.
func (game *Game) breakSomething() {
	// Start from the config and not from State.Owned, because Owned can include
	// items that have since been removed from the config.
	var ownedItems []config.Item
	for _, item := range game.cfg.Items {
		if game.owns(item.ID) {
			ownedItems = append(ownedItems, item)
		}
	}
	// IntN panics when given zero.
	if len(ownedItems) == 0 {
		return
	}
	item := ownedItems[game.rng.IntN(len(ownedItems))]
	// The messages are optional in unlocks.json, so have one ready.
	text := item.Name + " needs help!"
	if len(item.Breakdowns) > 0 {
		text = item.Breakdowns[game.rng.IntN(len(item.Breakdowns))]
	}
	game.State.LastAlert++
	game.State.Alert = &Alert{ID: game.State.LastAlert, Item: item.ID, Text: "Oh no! " + text}
}

// effect sums one effect over everything owned and working. Broken items are
// left out, which is what makes fixing them worthwhile.
func (game *Game) effect(name string) int {
	sum := 0
	for _, item := range game.cfg.Items {
		if game.owns(item.ID) && !game.broken(item.ID) {
			// An item without this effect gives zero, so no check is needed.
			sum += item.Effects[name]
		}
	}
	return sum
}

// pickWeather chooses at random, favoring higher weights. Picture the weights as
// strips laid end to end: we choose a random spot, then walk along the strips
// until we reach the one that contains it.
func (game *Game) pickWeather() string {
	total := 0
	for _, weather := range game.cfg.Weather {
		total += weather.Weight
	}
	spot := game.rng.IntN(total)
	for _, weather := range game.cfg.Weather {
		if spot < weather.Weight {
			return weather.ID
		}
		spot -= weather.Weight
	}
	// Go needs an ending here, but the config check makes sure we never reach it.
	panic("unreachable: weather weights are validated")
}

// weather is the config entry for today's weather, or nil if it was removed.
func (game *Game) weather() *config.Weather {
	// Loop by index, so the pointer is to the real entry and not a copy of it.
	for index := range game.cfg.Weather {
		if game.cfg.Weather[index].ID == game.State.Weather {
			return &game.cfg.Weather[index]
		}
	}
	return nil
}

// item finds a config item by ID, or returns nil. The list is short, so searching
// it is fast enough and there is no second lookup table to keep up to date.
func (game *Game) item(id string) *config.Item {
	for index := range game.cfg.Items {
		if game.cfg.Items[index].ID == id {
			return &game.cfg.Items[index]
		}
	}
	return nil
}

func (game *Game) owns(id string) bool { return slices.Contains(game.State.Owned, id) }

func (game *Game) broken(id string) bool {
	return game.State.Alert != nil && game.State.Alert.Item == id
}
