package game

// View is what the browser needs to draw the screen. It is separate from State so
// the save format and the screen can change without breaking each other, and so
// the browser never has to repeat the rules to work something out.
type View struct {
	Phase        string     `json:"phase"`
	Day          int        `json:"day"`
	DayPart      float64    `json:"day_part"` // 0 at opening, 1 at closing
	Money        int        `json:"money"`
	XP           int        `json:"xp"`
	Level        int        `json:"level"`
	LevelPart    float64    `json:"level_part"` // progress to the next level, 0 to 1
	Weather      string     `json:"weather"`
	WeatherName  string     `json:"weather_name"`
	Words        int        `json:"words"`
	WordsPerPay  int        `json:"words_per_payout"`
	KnownWords   []string   `json:"known_words"`
	KnownChance  float64    `json:"known_word_chance"`
	Items        []ItemView `json:"items"`
	Alert        *Alert     `json:"alert"`
	Today        Today      `json:"today"`
	LevelsGained int        `json:"levels_gained"`
}

// ItemView is one zone or shop as the player sees it. Progress is sent as 0 to 1
// because it is drawn as a filling bar, for a child who cannot read numbers yet.
type ItemView struct {
	ID      string  `json:"id"`
	Name    string  `json:"name"`
	Icon    string  `json:"icon"`
	Level   int     `json:"level"`
	Price   int     `json:"price"`
	Owned   bool    `json:"owned"`
	Broken  bool    `json:"broken"`
	Locked  bool    `json:"locked"`   // level too low
	XPPart  float64 `json:"xp_part"`  // progress to its level, 0 to 1
	PayPart float64 `json:"pay_part"` // progress to its price, 0 to 1
}

// View takes a snapshot of the game for the browser.
func (game *Game) View() View {
	state := game.State
	level := game.Level()
	view := View{
		Phase: state.Phase, Day: state.Day, DayPart: min(1, state.Elapsed/game.cfg.DaySeconds),
		// LevelPart starts full because at the top level there is no next one.
		Money: state.Money, XP: state.XP, Level: level, LevelPart: 1,
		Weather: state.Weather, WeatherName: game.weather().Name,
		Words: state.Words, WordsPerPay: game.cfg.Typing.WordsPerPayout,
		KnownWords: game.cfg.Typing.KnownWords, KnownChance: game.cfg.Typing.KnownWordChance,
		Today: state.Today, LevelsGained: level - state.Today.StartLevel,
	}
	if level < game.cfg.Levels.Max {
		// Measure from the start of this level, so the bar empties at each level up.
		levelStart := game.xpFor(level)
		view.LevelPart = part(state.XP-levelStart, game.xpFor(level+1)-levelStart)
	}
	if state.Alert != nil {
		// Copied, because the view is sent after the lock is released. By then
		// the game may already be changing the original.
		alertCopy := *state.Alert
		view.Alert = &alertCopy
	}
	for _, item := range game.cfg.Items {
		view.Items = append(view.Items, ItemView{
			ID: item.ID, Name: item.Name, Icon: item.Icon, Level: item.Level, Price: item.Price,
			Owned: game.owns(item.ID), Broken: game.broken(item.ID), Locked: level < item.Level,
			XPPart: part(state.XP, game.xpFor(item.Level)), PayPart: part(state.Money, item.Price),
		})
	}
	return view
}

// part is how much of need we have, from 0 to 1. The early return keeps bars from
// overflowing, and also avoids dividing by zero when something is free.
func part(have, need int) float64 {
	if have >= need {
		return 1
	}
	return float64(have) / float64(need)
}
