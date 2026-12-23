// Package config loads and validates the JSON files that describe the game.
//
// Prices, levels and chances live in JSON instead of code so the game can be
// tuned by editing a file and restarting, with no programming needed.
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// Effects an item can have. Adding a new kind needs matching code in
// internal/game, so Validate rejects any name that is not listed here.
const (
	EffectAppeal        = "appeal"
	EffectMoneyPerGuest = "money_per_guest"
)

// Upper limits for the settings. They are far above anything sensible. With every
// input limited, no sum in internal/game can grow too big for a Go int, which
// would silently wrap around to a negative number.
const (
	// MaxSeconds is one real day, the longest any timer setting may be.
	MaxSeconds = 24 * 60 * 60

	maxAmount         = 1_000_000
	maxEffect         = 10_000
	maxWordsPerSecond = 1_000
	maxGuestFactor    = 100
	maxListLength     = 100
)

// Config holds every setting of the game. The `json:"..."` tags connect each Go
// field to its name in the file, because the two are named in different styles.
type Config struct {
	DaySeconds        float64    `json:"day_seconds"`
	PauseAfterSeconds float64    `json:"pause_after_seconds"`
	TicketPrice       int        `json:"ticket_price"`
	BaseGuests        int        `json:"base_guests"`
	GuestsPerLevel    int        `json:"guests_per_level"`
	XPPerGuest        int        `json:"xp_per_guest"`
	Typing            Typing     `json:"typing"`
	Levels            Levels     `json:"levels"`
	Breakdowns        Breakdowns `json:"breakdowns"`
	Weather           []Weather  `json:"weather"`

	// Items comes from unlocks.json. The "-" tag keeps it out of game.json, so
	// there is only one place to look for the list.
	Items []Item `json:"-"`
}

// Typing controls the rewards for writing in the word doc.
type Typing struct {
	WordsPerPayout int `json:"words_per_payout"`
	Money          int `json:"money"`
	XP             int `json:"xp"`
	// MaxWordsPerSecond stops a jammed key or a faulty client from earning
	// endless money.
	MaxWordsPerSecond float64 `json:"max_words_per_second"`
	// KnownWords are words the player can already read. They are mixed in
	// among the nonsense so that she gets to spot them.
	KnownWords      []string `json:"known_words"`
	KnownWordChance float64  `json:"known_word_chance"`
}

// Levels controls how much XP each level takes. Every level costs XPStep more
// than the one before, so early levels come quickly and later ones last.
type Levels struct {
	Max    int `json:"max"`
	BaseXP int `json:"base_xp"`
	XPStep int `json:"xp_step"`
}

// Breakdowns controls how often something in the zoo needs fixing.
type Breakdowns struct {
	CheckSeconds float64 `json:"check_seconds"`
	Chance       float64 `json:"chance"`
	FixXP        int     `json:"fix_xp"`
}

// Weather is one kind of day. Weight is how likely it is compared with the
// others, so the weights do not have to add up to 100.
type Weather struct {
	ID     string  `json:"id"`
	Name   string  `json:"name"`
	Weight int     `json:"weight"`
	Guests float64 `json:"guests"` // multiplies the number of guests
}

// Item is an animal zone or a shop that the player can own.
type Item struct {
	// ID is what the save file stores, so changing it makes an owned item
	// look like it was removed. Name and Icon are safe to change.
	ID      string `json:"id"`
	Name    string `json:"name"`
	Icon    string `json:"icon"`
	Type    string `json:"type"`
	Level   int    `json:"level"`
	Price   int    `json:"price"`
	Starter bool   `json:"starter"`
	// Effects is a map, not separate fields, so a new item can be added in
	// JSON without changing any code.
	Effects    map[string]int `json:"effects"`
	Breakdowns []string       `json:"breakdowns"`
}

// Load reads game.json and unlocks.json from dir and validates them.
func Load(dir string) (*Config, error) {
	config := &Config{}
	if err := readJSON(filepath.Join(dir, "game.json"), config); err != nil {
		return nil, err
	}
	if err := readJSON(filepath.Join(dir, "unlocks.json"), &config.Items); err != nil {
		return nil, err
	}
	// Checking at startup means a typo shows up right away, with a clear
	// message, instead of as odd behavior in the middle of a game.
	if err := config.Validate(); err != nil {
		return nil, fmt.Errorf("bad config in %s:\n%w", dir, err)
	}
	return config, nil
}

// readJSON fills target from the file at path. It is stricter than Go's normal
// JSON reading because these files are edited by hand.
func readJSON(path string, target any) error {
	file, err := os.Open(path)
	if err != nil {
		return err // already includes the path
	}
	// A failed close cannot lose anything here, because we only read the file.
	defer func() { _ = file.Close() }()

	decoder := json.NewDecoder(file)
	// Go normally skips names it does not know. Then a misspelled setting would
	// silently do nothing, which is hard to track down.
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	// Decode stops after the first complete value. Anything after it is probably
	// an editing mistake, such as one closing bracket too many.
	if _, err := decoder.Token(); err != io.EOF {
		return fmt.Errorf("%s: unexpected extra content after the JSON", path)
	}
	return nil
}

// problemList collects everything that is wrong, so all of it can be reported.
type problemList struct{ found []error }

// check keeps each rule on one line, which makes the rules easy to scan.
func (problems *problemList) check(ok bool, format string, args ...any) {
	if !ok {
		problems.found = append(problems.found, fmt.Errorf(format, args...))
	}
}

// amount checks a whole number that may be zero but not negative, because a
// negative reward would take things away from her.
func (problems *problemList) amount(name string, value int) {
	problems.check(value >= 0 && value <= maxAmount, "%s must be 0 to %d", name, maxAmount)
}

// seconds checks a length of time. Zero is refused because the game divides by it
// or counts up to it.
func (problems *problemList) seconds(name string, value float64) {
	problems.check(value > 0 && value <= MaxSeconds, "%s must be above 0 and at most %d", name, MaxSeconds)
}

// Validate reports every problem it finds, not just the first, so all of them
// can be fixed in one go instead of one per restart.
func (config *Config) Validate() error {
	problems := &problemList{}
	config.checkSettings(problems)
	config.checkWeather(problems)
	config.checkItems(problems)
	// Join returns nil when the list is empty, so no problems means no error.
	return errors.Join(problems.found...)
}

func (config *Config) checkSettings(problems *problemList) {
	problems.seconds("day_seconds", config.DaySeconds)
	problems.seconds("pause_after_seconds", config.PauseAfterSeconds)
	problems.amount("ticket_price", config.TicketPrice)
	problems.amount("base_guests", config.BaseGuests)
	problems.amount("guests_per_level", config.GuestsPerLevel)
	problems.amount("xp_per_guest", config.XPPerGuest)

	typing := config.Typing
	problems.check(typing.WordsPerPayout > 0, "typing.words_per_payout must be above 0")
	problems.amount("typing.words_per_payout", typing.WordsPerPayout)
	problems.amount("typing.money", typing.Money)
	problems.amount("typing.xp", typing.XP)
	problems.check(typing.MaxWordsPerSecond > 0 && typing.MaxWordsPerSecond <= maxWordsPerSecond,
		"typing.max_words_per_second must be above 0 and at most %d", maxWordsPerSecond)
	problems.check(typing.KnownWordChance >= 0 && typing.KnownWordChance <= 1, "typing.known_word_chance must be 0 to 1")

	levels := config.Levels
	problems.check(levels.Max >= 1 && levels.Max <= 100, "levels.max must be 1 to 100")
	problems.check(levels.BaseXP > 0, "levels.base_xp must be above 0")
	problems.amount("levels.base_xp", levels.BaseXP)
	problems.amount("levels.xp_step", levels.XPStep)

	breakdowns := config.Breakdowns
	problems.seconds("breakdowns.check_seconds", breakdowns.CheckSeconds)
	problems.check(breakdowns.Chance >= 0 && breakdowns.Chance <= 1, "breakdowns.chance must be 0 to 1")
	problems.amount("breakdowns.fix_xp", breakdowns.FixXP)
}

func (config *Config) checkWeather(problems *problemList) {
	problems.check(len(config.Weather) <= maxListLength, "at most %d weather entries are allowed", maxListLength)
	totalWeight := 0
	// Remembers which IDs we have already met, to catch duplicates.
	seen := map[string]bool{}
	for _, weather := range config.Weather {
		problems.check(weather.ID != "", "a weather entry has no id")
		problems.check(!seen[weather.ID], "duplicate weather id %q", weather.ID)
		problems.amount(fmt.Sprintf("weather %q: weight", weather.ID), weather.Weight)
		problems.check(weather.Guests >= 0 && weather.Guests <= maxGuestFactor,
			"weather %q: guests must be 0 to %d", weather.ID, maxGuestFactor)
		seen[weather.ID] = true
		totalWeight += weather.Weight
	}
	// With no weight at all, the game would have no weather to pick from.
	problems.check(totalWeight > 0, "at least one weather entry needs a weight above 0")
}

func (config *Config) checkItems(problems *problemList) {
	problems.check(len(config.Items) <= maxListLength, "at most %d items are allowed", maxListLength)
	hasStarterZone := false
	seen := map[string]bool{}
	for _, item := range config.Items {
		problems.check(item.ID != "" && item.Name != "" && item.Icon != "", "item %q: id, name and icon are all required", item.ID)
		problems.check(!seen[item.ID], "duplicate item id %q", item.ID)
		problems.check(item.Type == "zone" || item.Type == "shop", "item %q: type must be zone or shop, not %q", item.ID, item.Type)
		problems.amount(fmt.Sprintf("item %q: price", item.ID), item.Price)
		problems.check(item.Level >= 0 && item.Level <= 100, "item %q: level must be 0 to 100", item.ID)
		for name, amount := range item.Effects {
			problems.check(name == EffectAppeal || name == EffectMoneyPerGuest, "item %q: unknown effect %q", item.ID, name)
			problems.check(amount >= 0 && amount <= maxEffect, "item %q: effect %q must be 0 to %d", item.ID, name, maxEffect)
		}
		seen[item.ID] = true
		hasStarterZone = hasStarterZone || (item.Starter && item.Type == "zone")
	}
	// A new player with no animals would be looking at an empty zoo.
	problems.check(hasStarterZone, "at least one zone must have \"starter\": true")
}
