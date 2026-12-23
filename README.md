# NaviWeaver

> **LLM Disclaimer:** This project was written and refactored with significant assistance from a Large Language Model (LLM). It has been reviewed and tested on a live Navidrome instance, but please inspect the code and configuration before deploying it in any environment you care about.

A dynamic, rule-based playlist weaving plugin for [Navidrome](https://www.navidrome.org/) built with the Navidrome Go PDK and WebAssembly (`wasip1`).

## Features

- **Customizable Mix Percentages:** Combine **Favorites (Starred)**, **Unplayed**, and **Recently Added** tracks by percentage.
  - **Warning:** If your percentages sum to **less than 100%**, the remaining slots up to 100% are automatically filled with random tracks (still respecting your blacklist/whitelist rules). If they sum to **more than 100%**, they are scaled down proportionally.
- **Blacklists (Exclusions):** Filter out songs by minimum/maximum duration, previously played status (for random fill), artists, genres, or titles using case-insensitive `*` wildcards (e.g. `*Intro*`, `**artist*`, `AC/DC`).
- **Whitelists (Optional Inclusions):** Restrict playlists to specific artists and/or genres (e.g. only `Classical`, or only `Bach`), with `any` or `all` match modes.
- **Smart Fallbacks:** Optionally relax pool constraints (e.g. picking least-played songs) when a pool doesn't have enough matching tracks to hit your target count.
- **Playlist Rotation:** Either always overwrite the same playlist (`replace`), or keep `N` numbered playlists in rotation (`NaviWeaver Mix #1` .. `#N`), persisted across restarts via Navidrome's `kvstore`.
- **Native Navidrome Integration:** Uses Navidrome's built-in `subsonicapi`, `users`, `scheduler`, and `kvstore` host services — no external HTTP URL or Subsonic password required.

## Installation

1. Download `NaviWeaver.ndp` from the latest GitHub Release (or build it yourself using the instructions below).
2. Ensure plugins are enabled in your Navidrome configuration (`navidrome.toml` or env vars):
   ```toml
   [Plugins]
   Enabled = true
   Folder = "/path/to/plugins"
   ```
3. Copy `NaviWeaver.ndp` into your Navidrome plugins folder.
4. Open the Navidrome Admin UI → **Plugins**, rescan/enable **NaviWeaver**, and configure your settings.

## Configuration

All options are configured directly in the Navidrome Admin UI:

| Section | Setting | Default | Description |
| :--- | :--- | :--- | :--- |
| **Target & Schedule** | `username` | *(required)* | Navidrome username whose library, favorites, and playlists are managed. |
| | `playlist_name` | `NaviWeaver Mix` | Base target playlist name. |
| | `schedule_cron` | `0 4 * * *` | 5-field cron expression for automatic runs. |
| | `run_now` | `false` | When enabled, queues a one-time immediate run on plugin startup/reload. |
| **Mix Percentages** | `total_tracks` | `100` | Target number of tracks in the playlist. |
| | `favorites_percent` | `30` | % of starred/favorite songs. |
| | `unplayed_percent` | `50` | % of unplayed songs (`playCount == 0`). |
| | `recent_percent` | `0` | % of songs from recently added albums. |
| | `allow_fallback` | `true` | Relaxes constraints if a pool is smaller than its target. |
| **Blacklist** | `min_duration` | `40` | Exclude songs shorter than this (seconds). `0` disables. |
| | `max_duration` | `0` | Exclude songs longer than this (seconds). `0` disables. |
| | `exclude_played` | `false` | Exclude previously played songs from random fill. |
| | `blacklist_artists` | `""` | Comma-separated artist patterns (`*` wildcard, case-insensitive). |
| | `blacklist_genres` | `""` | Comma-separated genre patterns (`*` wildcard, case-insensitive). |
| | `blacklist_titles` | `""` | Comma-separated title patterns (`*` wildcard, case-insensitive). |
| **Whitelist** | `whitelist_artists` | `""` | Optional comma-separated artist patterns to include exclusively. |
| | `whitelist_genres` | `""` | Optional comma-separated genre patterns to include exclusively. |
| | `whitelist_match_mode` | `any` | `any` (match artist OR genre) or `all` (match both when both are set). |
| **Rotation** | `rotation_mode` | `replace` | `replace` overwrites one playlist; `rotate` cycles through numbered playlists. |
| | `rotation_count` | `5` | Number of playlists to keep when `rotation_mode` is `rotate` (2–50). |

## Building from Source

### Prerequisites
- [Go](https://go.dev/) (1.25+; `build.sh` will automatically fetch the Go 1.25 toolchain via `GOTOOLCHAIN` if your system Go is newer)
- [TinyGo](https://tinygo.org/getting-started/install/)
- [Binaryen](https://github.com/WebAssembly/binaryen) (`wasm-opt`)
- `zip`

### Build
```bash
./build.sh
```
This outputs `plugin.wasm` and packages `NaviWeaver.ndp`.

### Testing
The core weaving, filtering, wildcard, and rotation logic in `weaver.go` has no Wasm dependencies and can be tested with standard Go:
```bash
go test -v ./...
```

## Permissions

`manifest.json` requests the following Navidrome plugin permissions:
- `subsonicapi` — Reads starred, random, and recently added songs and updates playlists via the internal Subsonic API.
- `users` — Required by `subsonicapi` for user context.
- `scheduler` — Schedules recurring cron runs and optional immediate runs.
- `kvstore` — Persists the current rotation slot across restarts.

## License

[MIT](LICENSE)
