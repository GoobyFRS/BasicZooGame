# BasicZooGame

# Zoo Boss: build plan

A browser game where a child pretends to work as a zoo owner. She types nonsense "reports", clicks buttons, handles alerts and grows the zoo. It runs on a home server and is played over the LAN.

## Running it

Milestones 1 to 3 are built, using emoji for pictures. Milestone 4 has only its systemd service so far.

```
go run .                     # then open http://localhost:3003
go run . -day-seconds 20     # short days, for testing
go test ./...
```

Other flags: `-addr`, `-config`, `-save`. To start over, stop the server and move `data/save.json` away.

## Running it as a service

`deploy/zoo-boss.service` starts the game with a Linux server and restarts it after a crash.

Build for the server, from this folder. Use `GOARCH=arm64` for a Raspberry Pi or other ARM machine:

```
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -o zoo-boss .
```

Copy `zoo-boss`, `config/` and `deploy/` to one folder on the server. Then, in that folder:

```
sudo mkdir -p /opt/zoo-boss
sudo install -m 755 zoo-boss /opt/zoo-boss/
sudo cp -r config /opt/zoo-boss/
sudo install -m 644 deploy/zoo-boss.service /etc/systemd/system/
sudo systemctl daemon-reload
sudo systemctl enable --now zoo-boss
```

- **Update:** repeat the steps, then run `sudo systemctl restart zoo-boss`. Copying `config/` replaces any edits made on the server.
- **Logs:** `journalctl -u zoo-boss`
- **Save file:** `/var/lib/zoo-boss/save.json`. It is separate from `data/save.json` on a development computer.
- **Access:** the service only answers private network and Tailscale addresses.

## Decisions

| Topic | Decision | Why |
|---|---|---|
| Server | Go, standard library only | One binary to deploy, nothing to keep updated |
| Client | Plain HTML, CSS and JS, no framework or build step | Works in old browsers and is easy to change |
| Game logic | Runs on the server | Progress is shared between the iMac and the Chromebook |
| Updates | Client polls once a second | Simpler and sturdier than WebSockets on old devices |
| Save | One JSON file, written atomically | Easy to back up, edit or reset |
| Config | JSON files on disk, checked at startup | Change a price, restart, done |
| Access | LAN or Tailscale only, no login | Never expose it to the internet |

### Old browser rules

- Write conservative JS (ES2017). No optional chaining (`?.`), `??`, or top-level await.
- No CDNs, web fonts or other outside requests. Everything ships in the binary.
- Use emoji from 2016 or earlier, or local SVGs. Newer emoji show as empty boxes on old systems.
- Animate only with CSS `transform` and `opacity`.
- Large text, and buttons at least 48px tall. Must fit a 1366x768 screen without scrolling.

## Designed for a child who cannot read yet

She recognizes a few words, such as "Zoo". She must be able to play every part of the game alone, without reading.

- Every button is a big picture with a consistent color. Text is a small extra for a grown-up to read aloud, never the only clue.
- Green and gently bouncing means "you can click this". Faded with a padlock means "not yet". Do not rely on gray alone, because the whole theme is gray.
- Show amounts as pictures and filling bars first: coins for money, stars for XP. Numbers sit beside them.
- Show one main thing to do at a time. An alert or report has exactly one button.
- Use the same picture for the same thing everywhere.
- No working menus, settings, typed input or error messages on her screen. If the server is unreachable, show a sleeping animal and retry automatically.
- Put "ZOO" in large letters at the top, since she knows that word.
- Accessible labels are still required on every button.

**Test:** hide all text except "ZOO". Buying, fixing, typing and starting the next day must still make sense.

## Game rules

### Clock

- One game day is 5 real minutes, shown as 9:00 AM to 5:00 PM.
- The clock stops during the end-of-day report until she clicks the sun button to start the next day.
- The game pauses when no visible client has polled for 15 seconds. The client stops polling while its tab is hidden.
- Nothing is earned while paused.

### Word doc

- Each key press adds one random lorem ipsum word. Capitalize sentences and add punctuation and paragraphs automatically.
- About 1 word in 20 is one she knows, from `known_words` in the config, shown large and colorful. Start with "Zoo" and add words as she learns them. An empty list turns this off.
- Every 100 words pays money and XP, with a visible celebration and a progress bar toward the next payout.
- Ignore held-down keys (`event.repeat`) and lone modifier keys.
- Call `preventDefault` on ordinary keys, Space, Tab, Backspace, `/` and `'`, so the page does not scroll or lose focus.
- Send word counts to the server once a second. The server owns the counter and caps it at 40 words per second.
- Keep only the latest 2,000 words on the page so old machines stay fast.
- Some browser shortcuts (such as Ctrl+W) cannot be blocked. Provide a full-screen button and rely on frequent saves.

### Levels

- Levels run from 0 to 100. XP is never spent; it only raises the level.
- XP needed to go from level L to L+1: `50 + 10 * L`.
- Level 100 takes 54,500 XP in total, estimated at 10 to 12 hours of play. Tune after watching her play.

### Guests and income

```
guests per day = (20 + 4 * level + appeal of all working zones) * weather * random(0.9 to 1.1)
money = guests * (ticket price + per-guest bonuses from shops)
XP    = guests * 1
```

Guests arrive spread through the day, so money and XP tick up steadily. Roll the random factor once per day.

### Weather

Chosen at the start of each day.

| Weather | Chance | Guest multiplier |
|---|---|---|
| Sunny | 40% | 1.2 |
| Cloudy | 30% | 1.0 |
| Rainy | 20% | 0.7 |
| Snowy | 10% | 0.5 |

### Breakdowns and alerts

- Every 60 seconds of play there is a 25% chance that one owned item breaks. Only one alert at a time.
- A big alert shows the broken item's picture shaking, with one large wrench button. Small text such as "Oh no! The penguin gate is stuck!" is there for a grown-up to read aloud.
- Clicking the wrench shows the animal happy again.
- The broken item earns nothing until she clicks. Fixing is free and gives 5 XP.
- The clock keeps running during an alert.
- Alerts and reports close by mouse or touch only. Otherwise keyboard spam would dismiss them unseen.

### End-of-day report

Lead with a star rating from 3 to 5, then a row of pictures that count up one at a time: weather, guests, coins, XP stars, words typed, things fixed and levels gained. Each has its number beside it and a small label for a grown-up. There is one button: a big rising sun that starts the next day.

### Kindness rules

- Money never goes below zero, and there is no way to lose.
- No timers that punish her for being slow.

## Starting unlocks

| Item | Type | Level | Price | Effect |
|---|---|---|---|---|
| Monkeys | zone | start | free | appeal +10 |
| Penguins | zone | start | free | appeal +10 |
| Elephants | zone | 2 | $300 | appeal +10 |
| Gift shop | shop | 4 | $600 | +$1 per guest |
| Tigers | zone | 7 | $1,000 | appeal +15 |
| Snack cart | shop | 10 | $1,500 | +$2 per guest |
| Pandas | zone | 15 | $2,500 | appeal +25 |
| Dolphins | zone | 25 | $5,000 | appeal +40 |

## Config

`config/game.json`:

```json
{
  "day_seconds": 300,
  "pause_after_seconds": 15,
  "ticket_price": 5,
  "base_guests": 20,
  "guests_per_level": 4,
  "xp_per_guest": 1,
  "typing": { "words_per_payout": 100, "money": 25, "xp": 10, "max_words_per_second": 40,
    "known_words": ["Zoo"], "known_word_chance": 0.05 },
  "levels": { "max": 100, "base_xp": 50, "xp_step": 10 },
  "breakdowns": { "check_seconds": 60, "chance": 0.25, "fix_xp": 5 },
  "weather": [
    { "id": "sunny", "name": "Sunny", "weight": 40, "guests": 1.2 },
    { "id": "cloudy", "name": "Cloudy", "weight": 30, "guests": 1.0 },
    { "id": "rainy", "name": "Rainy", "weight": 20, "guests": 0.7 },
    { "id": "snowy", "name": "Snowy", "weight": 10, "guests": 0.5 }
  ]
}
```

`config/unlocks.json` holds a list of entries like these:

```json
[
  {
    "id": "elephants", "name": "Elephants", "icon": "🐘", "type": "zone",
    "level": 2, "price": 300, "starter": false,
    "effects": { "appeal": 10 },
    "breakdowns": ["The elephant bath is leaking!", "An elephant sat on the fence!"]
  },
  {
    "id": "gift_shop", "name": "Gift Shop", "icon": "🎁", "type": "shop",
    "level": 4, "price": 600, "starter": false,
    "effects": { "money_per_guest": 1 },
    "breakdowns": ["The cash register is stuck!"]
  }
]
```

Adding an item that uses existing effects must need **no code changes**. Only a new kind of effect needs code.

At startup, reject bad config with a clear message: duplicate IDs, negative prices, unknown effects, levels outside 0 to 100, or no starter zones.

## Layout

```
main.go                 startup, flags, routes, graceful shutdown
internal/config/        load and validate config
internal/game/          pure rules: state, step, buy, type, fix (no HTTP or disk)
internal/store/         load and save the JSON file
internal/web/           handlers and embedded static files
internal/web/static/    index.html, style.css, app.js
config/                 game.json, unlocks.json
deploy/                 systemd service for the home server
data/save.json          created at runtime, in .gitignore
```

- Protect game state with one mutex.
- Pass the elapsed time and random source into `internal/game`, so tests are fast and repeatable.
- Save every 10 seconds, after purchases, at day end and at shutdown. Write a temp file, then rename it. Include a `version` field.
- If the save is unreadable, keep it as a backup and start fresh. Never overwrite it.

### API

| Route | Purpose |
|---|---|
| `GET /api/state` | Everything the screen needs; also the heartbeat |
| `POST /api/type` | `{"words": 12}` |
| `POST /api/buy` | `{"id": "elephants"}` |
| `POST /api/fix` | `{"alert_id": 7}` |
| `POST /api/next-day` | Close the report and start the next day |

The server checks every action. Repeated clicks must not buy twice or skip a day.

## Code safety: NASA's Power of 10

The code follows Gerard Holzmann's "Power of 10" rules from NASA's Jet Propulsion Laboratory. They were written for C on spacecraft, so some are adapted to Go and JavaScript. `go test ./...` enforces the ones marked **tested** in the Go code.

| # | Rule | Here |
|---|---|---|
| 1 | Simple control flow, no `goto` or recursion | Followed. `goto` and functions calling themselves are **tested**. |
| 2 | Every loop has a fixed limit | Followed. Lists from the config are capped at 100 entries. The game clock in `Server.Run` runs until shutdown, which the rule allows. Endless `for` loops are **tested**. |
| 3 | No new memory after startup | Not possible: Go and JavaScript manage memory themselves. Instead, growth is limited: request size, words on the page, and list lengths. |
| 4 | Functions fit on one page, 60 lines | Followed, **tested**. The one function wrapped around `app.js` is a private scope, not logic. |
| 5 | About two assertions per function | Partly. Checks sit where bad data can enter: config, saves, requests, time steps and server answers. They recover instead of crashing, and a broken state is never saved. Tiny functions have none. |
| 6 | Smallest possible scope for data | Followed. |
| 7 | Check inputs and every returned error | Followed. An error ignored on purpose is written as `_ =` with a comment saying why. |
| 8 | Minimal preprocessor | Go has none. The only compiler instruction is `go:embed`. |
| 9 | Limited pointers, no function pointers | Partly. Pointers are one level deep, but web handlers, timers and clicks need function values. |
| 10 | All warnings on, checked constantly | Run the commands below before every commit. They must print no warnings. |

```
gofmt -l .
go vet ./...
go run honnef.co/go/tools/cmd/staticcheck@latest ./...
go test -race ./...
```

## Look: mid-90s office computer

The game looks like a Windows 95-era desktop in an old office. She is the boss, and this is her work computer.

### Style

- Teal desktop, light gray windows, navy title bars with white text.
- Chunky 3D bevels made with CSS borders: light on the top and left, dark on the bottom and right. Buttons visibly sink when pressed.
- Square corners, no gradients, soft shadows or transparency.
- Pixel-art icons drawn for this game as local SVG or PNG, shown with `image-rendering: pixelated`. Emoji are only placeholders during milestone 1.
- Font stack: `Tahoma, Geneva, Verdana, sans-serif`. No font downloads.
- Do not use Microsoft logos, icons, sounds or product names. Imitate the era, not the brand.
- Suggested base colors: desktop `#008080`, window `#C0C0C0`, title bar `#000080`, highlight `#FFFFFF`, shadow `#808080`.

### Desktop layout

- **Zoo window (left):** her animals and shops as picture tiles.
- **Word doc window (center, largest):** white page with a ruler and a decorative toolbar. Always ready for typing, with a blinking block cursor.
- **Shop window (right):** at most three picture cards. A chunky, segmented coin bar on each fills as she saves up, then the card turns green and bounces. Items above her level are faded, with a padlock and a star bar.
- **Taskbar (bottom):** a big ZOO button on the left, then coins, level star and segmented XP bar. The right corner shows the weather picture and a sun moving along a small arc as the clock.

### Office touches

- **Starting work:** a pretend startup screen with the ZOO logo and one big power button. Clicking it also enters full screen, which browsers only allow after a click.
- **Payout:** every 100 words, a sheet of paper slides out of a pixel printer and coins drop out.
- **Alert:** a classic pop-up dialog with a warning triangle, the shaking picture and the wrench button.
- **Daily report:** a printout on green-and-white striped paper with punched edges. Its pictures appear row by row, with the sun button below.
- **Level up:** a gold star sticker lands on the desktop.

### Keep it child-proof

- Windows are fixed in place. They cannot be dragged, closed, minimized or covered, except by a game dialog.
- The title bar buttons, toolbar and ZOO button are toys: they press in and do something small and silly, such as making an animal peek out. They never change the game.
- Never show fake crashes, blue screens or virus warnings. They could scare her or teach her to click on real ones.
- Keep targets at least 48px, even where the real 90s look was smaller.
- Avoid flashing. Retro animation may move in steps, but nothing blinks more than twice a second.

## Milestones

1. **Playable core:** config, clock, income, levels, saving, word doc and the basic desktop with its three windows and taskbar. *Done when progress survives a restart.*
2. **Zoo life:** weather, breakdowns, alerts and the daily report. *Done when a full day plays from start to finish.*
3. **Shop:** unlocks and purchases. *Done when a new zone can be added by editing JSON only.*
4. **Polish and deploy:** pixel icons, startup screen, printer, toy buttons, full screen, systemd service and Caddy route. *Done when it runs smoothly on both the iMac and the Chromebook, and passes the hidden-text test.*

Test the rules in `internal/game`: level boundaries, the 100-word payout, weather effects, pausing, buying with too little money, and fixing an alert twice. Add a `--day-seconds` flag so a day can be played in 20 seconds while testing.

## Later ideas

Sound (spoken alerts would help her most, then keyboard clacks and printer noise), naming animals, hiring staff, decorations, feeding time, printing her reports, fake email from zoo visitors, stickers for achievements.

Do not build these until asked.
