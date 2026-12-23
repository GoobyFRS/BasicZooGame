// Package config loads and validates the JSON files that describe the game.
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// Effects an item can have. Adding a new kind needs matching code in internal/game.
const (
	EffectAppeal        = "appeal"
	EffectMoneyPerGuest = "money_per_guest"
)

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

	Items []Item `json:"-"` // from unlocks.json
}

type Typing struct {
	WordsPerPayout    int      `json:"words_per_payout"`
	Money             int      `json:"money"`
	XP                int      `json:"xp"`
	MaxWordsPerSecond float64  `json:"max_words_per_second"`
	KnownWords        []string `json:"known_words"`
	KnownWordChance   float64  `json:"known_word_chance"`
}

type Levels struct {
	Max    int `json:"max"`
	BaseXP int `json:"base_xp"`
	XPStep int `json:"xp_step"`
}

type Breakdowns struct {
	CheckSeconds float64 `json:"check_seconds"`
	Chance       float64 `json:"chance"`
	FixXP        int     `json:"fix_xp"`
}

type Weather struct {
	ID     string  `json:"id"`
	Name   string  `json:"name"`
	Weight int     `json:"weight"`
	Guests float64 `json:"guests"`
}

type Item struct {
	ID         string         `json:"id"`
	Name       string         `json:"name"`
	Icon       string         `json:"icon"`
	Type       string         `json:"type"`
	Level      int            `json:"level"`
	Price      int            `json:"price"`
	Starter    bool           `json:"starter"`
	Effects    map[string]int `json:"effects"`
	Breakdowns []string       `json:"breakdowns"`
}

// Load reads game.json and unlocks.json from dir and validates them.
func Load(dir string) (*Config, error) {
	c := &Config{}
	if err := readJSON(filepath.Join(dir, "game.json"), c); err != nil {
		return nil, err
	}
	if err := readJSON(filepath.Join(dir, "unlocks.json"), &c.Items); err != nil {
		return nil, err
	}
	if err := c.Validate(); err != nil {
		return nil, fmt.Errorf("bad config in %s:\n%w", dir, err)
	}
	return c, nil
}

func readJSON(path string, into any) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	d := json.NewDecoder(f)
	d.DisallowUnknownFields() // catches misspelled settings
	if err := d.Decode(into); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	if _, err := d.Token(); err != io.EOF {
		return fmt.Errorf("%s: unexpected extra content after the JSON", path)
	}
	return nil
}

// Validate reports every problem it finds, not just the first.
func (c *Config) Validate() error {
	var errs []error
	check := func(ok bool, format string, args ...any) {
		if !ok {
			errs = append(errs, fmt.Errorf(format, args...))
		}
	}

	check(c.DaySeconds > 0, "day_seconds must be above 0")
	check(c.PauseAfterSeconds > 0, "pause_after_seconds must be above 0")
	check(c.TicketPrice >= 0, "ticket_price must not be negative")
	check(c.BaseGuests >= 0, "base_guests must not be negative")
	check(c.GuestsPerLevel >= 0, "guests_per_level must not be negative")
	check(c.XPPerGuest >= 0, "xp_per_guest must not be negative")
	check(c.Typing.WordsPerPayout > 0, "typing.words_per_payout must be above 0")
	check(c.Typing.Money >= 0 && c.Typing.XP >= 0, "typing.money and typing.xp must not be negative")
	check(c.Typing.MaxWordsPerSecond > 0, "typing.max_words_per_second must be above 0")
	check(c.Typing.KnownWordChance >= 0 && c.Typing.KnownWordChance <= 1, "typing.known_word_chance must be 0 to 1")
	check(c.Levels.Max >= 1 && c.Levels.Max <= 100, "levels.max must be 1 to 100")
	check(c.Levels.BaseXP > 0 && c.Levels.XPStep >= 0, "levels.base_xp must be above 0 and levels.xp_step must not be negative")
	check(c.Breakdowns.CheckSeconds > 0, "breakdowns.check_seconds must be above 0")
	check(c.Breakdowns.Chance >= 0 && c.Breakdowns.Chance <= 1, "breakdowns.chance must be 0 to 1")
	check(c.Breakdowns.FixXP >= 0, "breakdowns.fix_xp must not be negative")

	total := 0
	weather := map[string]bool{}
	for _, w := range c.Weather {
		check(w.ID != "", "a weather entry has no id")
		check(!weather[w.ID], "duplicate weather id %q", w.ID)
		check(w.Weight >= 0, "weather %q: weight must not be negative", w.ID)
		check(w.Guests >= 0, "weather %q: guests must not be negative", w.ID)
		weather[w.ID] = true
		total += w.Weight
	}
	check(total > 0, "at least one weather entry needs a weight above 0")

	starterZone := false
	items := map[string]bool{}
	for _, it := range c.Items {
		check(it.ID != "" && it.Name != "" && it.Icon != "", "item %q: id, name and icon are all required", it.ID)
		check(!items[it.ID], "duplicate item id %q", it.ID)
		check(it.Type == "zone" || it.Type == "shop", "item %q: type must be zone or shop, not %q", it.ID, it.Type)
		check(it.Price >= 0, "item %q: price must not be negative", it.ID)
		check(it.Level >= 0 && it.Level <= 100, "item %q: level must be 0 to 100", it.ID)
		for name, v := range it.Effects {
			check(name == EffectAppeal || name == EffectMoneyPerGuest, "item %q: unknown effect %q", it.ID, name)
			check(v >= 0, "item %q: effect %q must not be negative", it.ID, name)
		}
		items[it.ID] = true
		starterZone = starterZone || (it.Starter && it.Type == "zone")
	}
	check(starterZone, "at least one zone must have \"starter\": true")
	return errors.Join(errs...)
}
