package main

import (
	"fmt"
	"math"
	"math/rand"
	"path"
	"slices"
	"strings"
)

// PluginConfig maps user-configurable settings from Navidrome's plugin UI.
type PluginConfig struct {
	Username     string `json:"username"`
	PlaylistName string `json:"playlist_name"`
	ScheduleCron string `json:"schedule_cron"`
	RunNow       bool   `json:"run_now"`

	TotalTracks      int  `json:"total_tracks"`
	FavoritesPercent int  `json:"favorites_percent"`
	UnplayedPercent  int  `json:"unplayed_percent"`
	RecentPercent    int  `json:"recent_percent"`
	AllowFallback    bool `json:"allow_fallback"`

	MinDuration      int    `json:"min_duration"`
	MaxDuration      int    `json:"max_duration"`
	ExcludePlayed    bool   `json:"exclude_played"`
	BlacklistArtists string `json:"blacklist_artists"`
	BlacklistGenres  string `json:"blacklist_genres"`
	BlacklistTitles  string `json:"blacklist_titles"`

	WhitelistArtists   string `json:"whitelist_artists"`
	WhitelistGenres    string `json:"whitelist_genres"`
	WhitelistMatchMode string `json:"whitelist_match_mode"`

	RotationMode  string `json:"rotation_mode"`
	RotationCount int    `json:"rotation_count"`
}

// Track represents normalized Subsonic song metadata.
type Track struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	Artist    string `json:"artist"`
	Genre     string `json:"genre"`
	Duration  int    `json:"duration"` // Seconds
	PlayCount int    `json:"playCount"`
	Starred   bool   `json:"starred"`
}

// CandidatePools holds raw song pools fetched from Navidrome's Subsonic API.
type CandidatePools struct {
	Favorites []Track
	Recent    []Track
	Random    []Track
}

// WeaveResult contains the final tracks and human-readable warnings/notes.
type WeaveResult struct {
	Tracks   []Track
	Warnings []string
}

// DefaultConfig returns sensible defaults matching manifest.json.
func DefaultConfig() PluginConfig {
	return PluginConfig{
		PlaylistName:       "NaviWeaver Mix",
		ScheduleCron:       "0 4 * * *",
		TotalTracks:        100,
		FavoritesPercent:   30,
		UnplayedPercent:    50,
		RecentPercent:      0,
		AllowFallback:      true,
		MinDuration:        40,
		MaxDuration:        0,
		ExcludePlayed:      false,
		WhitelistMatchMode: "any",
		RotationMode:       "replace",
		RotationCount:      5,
	}
}

// Normalize clamps invalid or empty config fields to safe defaults.
func (c *PluginConfig) Normalize() {
	if strings.TrimSpace(c.PlaylistName) == "" {
		c.PlaylistName = "NaviWeaver Mix"
	}
	if strings.TrimSpace(c.ScheduleCron) == "" {
		c.ScheduleCron = "0 4 * * *"
	}
	if c.TotalTracks <= 0 {
		c.TotalTracks = 100
	}
	if c.FavoritesPercent < 0 {
		c.FavoritesPercent = 0
	}
	if c.UnplayedPercent < 0 {
		c.UnplayedPercent = 0
	}
	if c.RecentPercent < 0 {
		c.RecentPercent = 0
	}
	if c.MinDuration < 0 {
		c.MinDuration = 0
	}
	if c.MaxDuration < 0 {
		c.MaxDuration = 0
	}
	if c.WhitelistMatchMode != "all" {
		c.WhitelistMatchMode = "any"
	}
	if c.RotationMode != "rotate" {
		c.RotationMode = "replace"
	}
	if c.RotationCount < 2 {
		c.RotationCount = 5
	}
}

// ParsePatterns splits a comma-separated pattern list into lowercase trimmed entries.
func ParsePatterns(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.ToLower(strings.TrimSpace(p))
		if p == "" {
			continue
		}
		// Collapse consecutive '*' so user inputs like "**artist*" match cleanly.
		for strings.Contains(p, "**") {
			p = strings.ReplaceAll(p, "**", "*")
		}
		out = append(out, p)
	}
	return out
}

// MatchesAnyPattern checks whether value matches any pattern (case-insensitive, '*' wildcard).
func MatchesAnyPattern(value string, patterns []string) bool {
	if len(patterns) == 0 {
		return false
	}
	v := strings.ToLower(strings.TrimSpace(value))
	for _, pat := range patterns {
		if matchWildcard(pat, v) {
			return true
		}
	}
	return false
}

// matchWildcard performs simple case-insensitive '*' wildcard matching.
// Unlike path.Match, '*' here matches '/' as well (important for genres/artists like "AC/DC").
func matchWildcard(pattern, text string) bool {
	// Fast paths for common cases
	if pattern == "*" {
		return true
	}
	if !strings.Contains(pattern, "*") {
		return pattern == text
	}
	// Delegate to path.Match after escaping '/' since we want '*' to cross slashes.
	safePat := strings.ReplaceAll(pattern, "/", "\x00")
	safeText := strings.ReplaceAll(text, "/", "\x00")
	matched, err := path.Match(safePat, safeText)
	if err != nil {
		return strings.Contains(text, strings.ReplaceAll(pattern, "*", ""))
	}
	return matched
}

// filterRules holds pre-parsed blacklist and whitelist matchers.
type filterRules struct {
	minDuration      int
	maxDuration      int
	blacklistArtists []string
	blacklistGenres  []string
	blacklistTitles  []string
	whitelistArtists []string
	whitelistGenres  []string
	whitelistMode    string
}

func compileFilterRules(cfg PluginConfig) filterRules {
	return filterRules{
		minDuration:      cfg.MinDuration,
		maxDuration:      cfg.MaxDuration,
		blacklistArtists: ParsePatterns(cfg.BlacklistArtists),
		blacklistGenres:  ParsePatterns(cfg.BlacklistGenres),
		blacklistTitles:  ParsePatterns(cfg.BlacklistTitles),
		whitelistArtists: ParsePatterns(cfg.WhitelistArtists),
		whitelistGenres:  ParsePatterns(cfg.WhitelistGenres),
		whitelistMode:    cfg.WhitelistMatchMode,
	}
}

func (r filterRules) Allows(t Track) bool {
	// Duration blacklist
	if r.minDuration > 0 && t.Duration < r.minDuration {
		return false
	}
	if r.maxDuration > 0 && t.Duration > r.maxDuration {
		return false
	}

	// Text blacklists
	if MatchesAnyPattern(t.Artist, r.blacklistArtists) {
		return false
	}
	if MatchesAnyPattern(t.Genre, r.blacklistGenres) {
		return false
	}
	if MatchesAnyPattern(t.Title, r.blacklistTitles) {
		return false
	}

	// Optional whitelists
	hasArtistWL := len(r.whitelistArtists) > 0
	hasGenreWL := len(r.whitelistGenres) > 0
	if hasArtistWL || hasGenreWL {
		artistOK := hasArtistWL && MatchesAnyPattern(t.Artist, r.whitelistArtists)
		genreOK := hasGenreWL && MatchesAnyPattern(t.Genre, r.whitelistGenres)

		if r.whitelistMode == "all" {
			if hasArtistWL && !artistOK {
				return false
			}
			if hasGenreWL && !genreOK {
				return false
			}
		} else {
			if !artistOK && !genreOK {
				return false
			}
		}
	}

	return true
}

func computeTargets(cfg PluginConfig) (favTarget, unplayedTarget, recentTarget, randomTarget int, warnings []string) {
	favPct := float64(cfg.FavoritesPercent)
	unplayedPct := float64(cfg.UnplayedPercent)
	recentPct := float64(cfg.RecentPercent)
	sum := favPct + unplayedPct + recentPct

	var randomPct float64
	if sum > 100 {
		warnings = append(warnings, fmt.Sprintf(
			"Configured mix percentages sum to %.0f%% (>100%%); scaling proportionally down to 100%%.", sum,
		))
		scale := 100.0 / sum
		favPct *= scale
		unplayedPct *= scale
		recentPct *= scale
		randomPct = 0
	} else if sum < 100 {
		randomPct = 100.0 - sum
		warnings = append(warnings, fmt.Sprintf(
			"Configured mix percentages sum to %.0f%% (<100%%); filling the remaining %.0f%% with random tracks.",
			sum, randomPct,
		))
	}

	total := float64(cfg.TotalTracks)
	favTarget = int(math.Round(total * favPct / 100.0))
	unplayedTarget = int(math.Round(total * unplayedPct / 100.0))
	recentTarget = int(math.Round(total * recentPct / 100.0))
	randomTarget = cfg.TotalTracks - (favTarget + unplayedTarget + recentTarget)
	if randomTarget < 0 {
		// Rounding overshoot: trim from largest positive target
		for randomTarget < 0 {
			switch {
			case unplayedTarget >= favTarget && unplayedTarget >= recentTarget && unplayedTarget > 0:
				unplayedTarget--
			case favTarget >= recentTarget && favTarget > 0:
				favTarget--
			case recentTarget > 0:
				recentTarget--
			}
			randomTarget++
		}
	}
	return favTarget, unplayedTarget, recentTarget, randomTarget, warnings
}

// WeavePipeline filters candidate pools, enforces blacklist/whitelist rules,
// balances requested mix percentages (filling any shortfall under 100% with randoms),
// deduplicates tracks, and applies smart fallbacks.
func WeavePipeline(pools CandidatePools, cfg PluginConfig) WeaveResult {
	cfg.Normalize()
	rules := compileFilterRules(cfg)
	favTarget, unplayedTarget, recentTarget, randomTarget, warnings := computeTargets(cfg)

	filterTracks := func(list []Track, pred func(Track) bool) []Track {
		var out []Track
		for _, t := range list {
			if !rules.Allows(t) {
				continue
			}
			if pred != nil && !pred(t) {
				continue
			}
			out = append(out, t)
		}
		return out
	}

	used := make(map[string]bool)
	var selected []Track

	pick := func(candidates []Track, want int) int {
		if want <= 0 || len(candidates) == 0 {
			return 0
		}
		avail := make([]Track, 0, len(candidates))
		for _, t := range candidates {
			if t.ID == "" || used[t.ID] {
				continue
			}
			avail = append(avail, t)
		}
		if len(avail) == 0 {
			return 0
		}
		rand.Shuffle(len(avail), func(i, j int) {
			avail[i], avail[j] = avail[j], avail[i]
		})
		take := min(want, len(avail))
		for _, t := range avail[:take] {
			used[t.ID] = true
			selected = append(selected, t)
		}
		return take
	}

	pickLeastPlayed := func(candidates []Track, want int) int {
		if want <= 0 || len(candidates) == 0 {
			return 0
		}
		avail := make([]Track, 0, len(candidates))
		for _, t := range candidates {
			if t.ID == "" || used[t.ID] {
				continue
			}
			avail = append(avail, t)
		}
		if len(avail) == 0 {
			return 0
		}
		// Shuffle first to break ties randomly, then sort stably by PlayCount.
		rand.Shuffle(len(avail), func(i, j int) {
			avail[i], avail[j] = avail[j], avail[i]
		})
		slices.SortStableFunc(avail, func(a, b Track) int {
			return a.PlayCount - b.PlayCount
		})
		take := min(want, len(avail))
		for _, t := range avail[:take] {
			used[t.ID] = true
			selected = append(selected, t)
		}
		return take
	}

	// Build unified pool for unplayed/random discovery.
	allRandom := make([]Track, 0, len(pools.Random)+len(pools.Recent)+len(pools.Favorites))
	allRandom = append(allRandom, pools.Random...)
	allRandom = append(allRandom, pools.Recent...)
	allRandom = append(allRandom, pools.Favorites...)

	// 1. Favorites pool
	if favTarget > 0 {
		validFavs := filterTracks(pools.Favorites, nil)
		got := pick(validFavs, favTarget)
		if got < favTarget && cfg.AllowFallback {
			warnings = append(warnings, fmt.Sprintf(
				"Favorites pool had %d/%d eligible tracks; remaining slots will fall back to other pools.",
				got, favTarget,
			))
		}
	}

	// 2. Unplayed pool
	if unplayedTarget > 0 {
		unplayed := filterTracks(allRandom, func(t Track) bool { return t.PlayCount == 0 })
		got := pick(unplayed, unplayedTarget)
		if got < unplayedTarget && cfg.AllowFallback {
			deficit := unplayedTarget - got
			warnings = append(warnings, fmt.Sprintf(
				"Unplayed pool had %d/%d eligible tracks; falling back to least-played songs for %d slot(s).",
				got, unplayedTarget, deficit,
			))
			pickLeastPlayed(filterTracks(allRandom, nil), deficit)
		}
	}

	// 3. Recently added pool
	if recentTarget > 0 {
		recent := filterTracks(pools.Recent, nil)
		got := pick(recent, recentTarget)
		if got < recentTarget && cfg.AllowFallback {
			warnings = append(warnings, fmt.Sprintf(
				"Recent pool had %d/%d eligible tracks; remaining slots will fall back to random fill.",
				got, recentTarget,
			))
		}
	}

	// 4. Random fill for any percentage under 100% (and optional fallback deficit)
	fillWant := randomTarget
	if cfg.AllowFallback && len(selected)+fillWant < cfg.TotalTracks {
		fillWant = cfg.TotalTracks - len(selected)
	}
	if fillWant > 0 {
		var randomPred func(Track) bool
		if cfg.ExcludePlayed {
			randomPred = func(t Track) bool { return t.PlayCount == 0 }
		}
		got := pick(filterTracks(allRandom, randomPred), fillWant)
		if got < fillWant && cfg.AllowFallback && cfg.ExcludePlayed {
			// Last-resort fallback: allow played tracks that still pass blacklist/whitelist
			pickLeastPlayed(filterTracks(allRandom, nil), fillWant-got)
		}
	}

	// Final shuffle so pools are woven together instead of grouped in blocks.
	rand.Shuffle(len(selected), func(i, j int) {
		selected[i], selected[j] = selected[j], selected[i]
	})

	if len(selected) > cfg.TotalTracks {
		selected = selected[:cfg.TotalTracks]
	}

	return WeaveResult{
		Tracks:   selected,
		Warnings: warnings,
	}
}

// ResolvePlaylistName returns the target playlist name and the next rotation slot to persist.
// When mode is "replace", it always returns baseName and slot 0.
// When mode is "rotate", it cycles through "<baseName> #1" .. "<baseName> #<count>".
func ResolvePlaylistName(baseName, mode string, count, lastSlot int) (targetName string, nextSlot int) {
	base := strings.TrimSpace(baseName)
	if base == "" {
		base = "NaviWeaver Mix"
	}
	if mode != "rotate" || count < 2 {
		return base, 0
	}
	nextSlot = (lastSlot % count) + 1
	return fmt.Sprintf("%s #%d", base, nextSlot), nextSlot
}
