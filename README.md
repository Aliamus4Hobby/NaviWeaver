# NaviWeaver

> **LLM Disclaimer:** This project was written and refactored with significant assistance from a Large Language Model (LLM). It has been reviewed and tested on a live Navidrome instance, but please inspect the code and configuration before deploying it in any environment you care about.

A multi-profile, rule-based playlist weaving plugin for [Navidrome](https://www.navidrome.org/) built with the Navidrome Go PDK and WebAssembly (`wasip1`).

## Features

- **Multiple Playlist Profiles:** Define as many independent playlists as you want side-by-side (e.g., a daily rotating Smart Mix alongside a weekly Classical focus mix and a 90s Commute mix).
- **Per-Profile Lifetime & Unlocked Rotation:** Each profile controls how long it lives (`refresh_interval_days`) before regenerating, and whether to overwrite a single playlist (`replace`) or keep any number of numbered playlists in rotation (`rotate`, no artificial 5-playlist cap).
- **Customizable Mix Percentages:** Combine **Favorites (Starred)**, **Unplayed**, **Recently Added**, and **Rated** tracks by percentage.
  - **Warning:** If your percentages sum to **less than 100%**, the remaining slots up to 100% are automatically filled with random tracks (still respecting all rules). Totals over 100% are scaled down proportionally.
- **Variety & Anti-Fatigue:** Limit max tracks per artist/album, cap any single genre's share %, prevent back-to-back songs by the same artist, and keep a per-profile **cooldown** of the last *N* runs in `kvstore`.
- **Listening History & Era Filters:** Filter by play count range (`min_play_count` / `max_play_count`), `min_days_since_played`, `exclude_recent_days`, release year range (`min_year` / `max_year`), star rating (`min_rating`), and optional total playlist duration cap (`max_total_minutes`).
- **Blacklists & Whitelists:** Case-insensitive `*` wildcard filtering for artists, genres, titles, albums, and file paths/folders. Exact (non-wildcard) whitelisted genres automatically fetch directly via `getSongsByGenre`.
- **Backward Compatible:** If no `profiles` array is configured, legacy v0.2 single-profile config keys continue to work.

## Installation

1. Download `NaviWeaver.ndp` from the latest GitHub Release (or build it yourself below).
2. Ensure plugins are enabled in your Navidrome configuration:
   ```toml
   [Plugins]
   Enabled = true
   Folder = "/path/to/plugins"
   ```
3. Copy `NaviWeaver.ndp` into your Navidrome plugins folder.
4. Open the Navidrome Admin UI → **Plugins**, enable **NaviWeaver**, set your `username`, and configure your `profiles`.

## Building from Source

### Prerequisites
- [Go](https://go.dev/) (1.25+; `build.sh` automatically fetches Go 1.25 via `GOTOOLCHAIN` if your system Go is newer)
- [TinyGo](https://tinygo.org/getting-started/install/)
- [Binaryen](https://github.com/WebAssembly/binaryen) (`wasm-opt`)
- `zip`

### Build
```bash
./build.sh
```
This outputs `plugin.wasm` and packages `NaviWeaver.ndp`.

### Testing
```bash
go test -v ./...
```

## Permissions

- `subsonicapi` — Reads starred, random, recent, genre, and album songs and updates playlists via Navidrome's internal Subsonic API.
- `users` — Required by `subsonicapi` for user context.
- `scheduler` — Schedules recurring checks for due profiles and optional immediate runs.
- `kvstore` — Persists per-profile rotation slots, last refresh timestamps, and track cooldown history.

## License

[MIT](LICENSE)
