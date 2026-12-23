package game

// View is what the browser needs to draw the screen.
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

func (g *Game) View() View {
	s := g.State
	level := g.Level()
	v := View{
		Phase: s.Phase, Day: s.Day, DayPart: min(1, s.Elapsed/g.cfg.DaySeconds),
		Money: s.Money, XP: s.XP, Level: level, LevelPart: 1,
		Weather: s.Weather, WeatherName: g.weather().Name,
		Words: s.Words, WordsPerPay: g.cfg.Typing.WordsPerPayout,
		KnownWords: g.cfg.Typing.KnownWords, KnownChance: g.cfg.Typing.KnownWordChance,
		Today: s.Today, LevelsGained: level - s.Today.StartLevel,
	}
	if level < g.cfg.Levels.Max {
		from := g.xpFor(level)
		v.LevelPart = part(s.XP-from, g.xpFor(level+1)-from)
	}
	if s.Alert != nil {
		a := *s.Alert // copied, so the view stays safe to use after unlocking
		v.Alert = &a
	}
	for _, it := range g.cfg.Items {
		v.Items = append(v.Items, ItemView{
			ID: it.ID, Name: it.Name, Icon: it.Icon, Level: it.Level, Price: it.Price,
			Owned: g.owns(it.ID), Broken: g.broken(it.ID), Locked: level < it.Level,
			XPPart: part(s.XP, g.xpFor(it.Level)), PayPart: part(s.Money, it.Price),
		})
	}
	return v
}

func part(have, need int) float64 {
	if have >= need {
		return 1
	}
	return float64(have) / float64(need)
}
