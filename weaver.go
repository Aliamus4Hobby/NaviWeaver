package main

import (
	"fmt"
	"math"
	"math/rand"
	"path"
	"slices"
	"strings"
	"time"
)

// PluginConfig holds top-level NaviWeaver settings and the list of playlist profiles.
type PluginConfig struct {
	Username     string            `json:"username"`
	ScheduleCron string            `json:"schedule_cron"`
	RunNow       bool              `json:"run_now"`
	Profiles     []PlaylistProfile `json:"profiles"`
}

// PlaylistProfile defines one independent playlist rule set, lifetime, and rotation policy.
type PlaylistProfile struct {
	Name                string  `json:"name"`
	Enabled             bool    `json:"enabled"`
	RefreshIntervalDays float64 `json:"refresh_interval_days"`
	RotationMode        string  `json:"rotation_mode"`
	RotationCount       int     `json:"rotation_count"`

	TotalTracks      int  `json:"total_tracks"`
	MaxTotalMinutes  int  `json:"max_total_minutes"`
	FavoritesPercent int  `json:"favorites_percent"`
	UnplayedPercent  int  `json:"unplayed_percent"`
	RecentPercent    int  `json:"recent_percent"`
	RatedPercent     int  `json:"rated_percent"`
	AllowFallback    bool `json:"allow_fallback"`

	// Variety & anti-fatigue
	MaxTracksPerArtist  int  `json:"max_tracks_per_artist"`
	MaxTracksPerAlbum   int  `json:"max_tracks_per_album"`
	NoConsecutiveArtist bool `json:"no_consecutive_artist"`
	CooldownRuns        int  `json:"cooldown_runs"`
	MaxGenrePercent     int  `json:"max_genre_percent"`

	// Listening history & discovery
	MinPlayCount       int `json:"min_play_count"`
	MaxPlayCount       int `json:"max_play_count"`
	MinDaysSincePlayed int `json:"min_days_since_played"`
	ExcludeRecentDays  int `json:"exclude_recent_days"`

	// Era & metadata
	MinYear   int `json:"min_year"`
	MaxYear   int `json:"max_year"`
	MinRating int `json:"min_rating"`

	// Blacklists
	MinDuration      int    `json:"min_duration"`
	MaxDuration      int    `json:"max_duration"`
	ExcludePlayed    bool   `json:"exclude_played"`
	BlacklistArtists string `json:"blacklist_artists"`
	BlacklistGenres  string `json:"blacklist_genres"`
	BlacklistTitles  string `json:"blacklist_titles"`
	BlacklistAlbums  string `json:"blacklist_albums"`
	BlacklistPaths   string `json:"blacklist_paths"`

	// Whitelists
	WhitelistArtists   string `json:"whitelist_artists"`
	WhitelistGenres    string `json:"whitelist_genres"`
	WhitelistAlbums    string `json:"whitelist_albums"`
	WhitelistPaths     string `json:"whitelist_paths"`
	WhitelistMatchMode string `json:"whitelist_match_mode"`
}

// ProfileState stores per-profile persistence data in Navidrome's kvstore.
type ProfileState struct {
	LastSlot        int        `json:"last_slot"`
	LastRunUnix     int64      `json:"last_run_unix"`
	CooldownHistory [][]string `json:"cooldown_history,omitempty"`
}

// Track represents normalized Subsonic song metadata.
type Track struct {
	ID         string    `json:"id"`
	Title      string    `json:"title"`
	Artist     string    `json:"artist"`
	Album      string    `json:"album"`
	Genre      string    `json:"genre"`
	Path       string    `json:"path"`
	Year       int       `json:"year"`
	Duration   int       `json:"duration"` // Seconds
	PlayCount  int       `json:"playCount"`
	UserRating int       `json:"userRating"` // 0–5
	Starred    bool      `json:"starred"`
	Played     time.Time `json:"played"`
}

// CandidatePools holds raw song pools fetched from Navidrome's Subsonic API.
type CandidatePools struct {
	Favorites []Track
	Recent    []Track
	ByGenre   []Track
	Random    []Track
}

// WeaveResult contains the final tracks and human-readable warnings/notes.
type WeaveResult struct {
	Tracks   []Track
	Warnings []string
}

// DefaultProfile returns sensible defaults matching manifest.json.
func DefaultProfile() PlaylistProfile {
	return PlaylistProfile{
		Name:                "NaviWeaver Mix",
		Enabled:             true,
		RefreshIntervalDays: 1,
		RotationMode:        "replace",
		RotationCount:       5,
		TotalTracks:         100,
		MaxTotalMinutes:     0,
		FavoritesPercent:    30,
		UnplayedPercent:     50,
		RecentPercent:       0,
		RatedPercent:        0,
		AllowFallback:       true,
		MaxTracksPerArtist:  0,
		MaxTracksPerAlbum:   0,
		NoConsecutiveArtist: true,
		CooldownRuns:        0,
		MaxGenrePercent:     0,
		MinDuration:         40,
		MaxDuration:         0,
		ExcludePlayed:       false,
		WhitelistMatchMode:  "any",
	}
}

// DefaultConfig returns sensible global defaults.
func DefaultConfig() PluginConfig {
	return PluginConfig{
		ScheduleCron: "0 * * * *",
		RunNow:       false,
		Profiles:     []PlaylistProfile{DefaultProfile()},
	}
}

// Normalize clamps invalid or empty profile fields to safe values.
func (p *PlaylistProfile) Normalize() {
	if strings.TrimSpace(p.Name) == "" {
		p.Name = "NaviWeaver Mix"
	}
	if p.RefreshIntervalDays < 0 {
		p.RefreshIntervalDays = 0
	}
	if p.RotationMode != "rotate" {
		p.RotationMode = "replace"
	}
	if p.RotationCount < 2 {
		p.RotationCount = 5
	}
	if p.TotalTracks <= 0 {
		p.TotalTracks = 100
	}
	if p.MaxTotalMinutes < 0 {
		p.MaxTotalMinutes = 0
	}
	if p.FavoritesPercent < 0 {
		p.FavoritesPercent = 0
	}
	if p.UnplayedPercent < 0 {
		p.UnplayedPercent = 0
	}
	if p.RecentPercent < 0 {
		p.RecentPercent = 0
	}
	if p.RatedPercent < 0 {
		p.RatedPercent = 0
	}
	if p.MaxTracksPerArtist < 0 {
		p.MaxTracksPerArtist = 0
	}
	if p.MaxTracksPerAlbum < 0 {
		p.MaxTracksPerAlbum = 0
	}
	if p.CooldownRuns < 0 {
		p.CooldownRuns = 0
	}
	if p.MaxGenrePercent < 0 {
		p.MaxGenrePercent = 0
	}
	if p.MaxGenrePercent > 100 {
		p.MaxGenrePercent = 100
	}
	if p.MinPlayCount < 0 {
		p.MinPlayCount = 0
	}
	if p.MaxPlayCount < 0 {
		p.MaxPlayCount = 0
	}
	if p.MinDaysSincePlayed < 0 {
		p.MinDaysSincePlayed = 0
	}
	if p.ExcludeRecentDays < 0 {
		p.ExcludeRecentDays = 0
	}
	if p.MinYear < 0 {
		p.MinYear = 0
	}
	if p.MaxYear < 0 {
		p.MaxYear = 0
	}
	if p.MinRating < 0 {
		p.MinRating = 0
	}
	if p.MinRating > 5 {
		p.MinRating = 5
	}
	if p.MinDuration < 0 {
		p.MinDuration = 0
	}
	if p.MaxDuration < 0 {
		p.MaxDuration = 0
	}
	if p.WhitelistMatchMode != "all" {
		p.WhitelistMatchMode = "any"
	}
}

// IsProfileDue returns true if the profile should regenerate at time now.
func IsProfileDue(p PlaylistProfile, state ProfileState, now time.Time) bool {
	if !p.Enabled {
		return false
	}
	if p.RefreshIntervalDays <= 0 || state.LastRunUnix <= 0 {
		return true
	}
	interval := time.Duration(p.RefreshIntervalDays * float64(24*time.Hour))
	lastRun := time.Unix(state.LastRunUnix, 0)
	return now.Sub(lastRun) >= interval
}

// CooldownSet flattens stored run histories into a lookup set of track IDs to avoid.
func CooldownSet(history [][]string) map[string]bool {
	out := make(map[string]bool)
	for _, run := range history {
		for _, id := range run {
			if id != "" {
				out[id] = true
			}
		}
	}
	return out
}

// RecordCooldown appends the latest run's track IDs and trims to at most maxRuns entries.
func RecordCooldown(history [][]string, trackIDs []string, maxRuns int) [][]string {
	if maxRuns <= 0 {
		return nil
	}
	copied := make([]string, len(trackIDs))
	copy(copied, trackIDs)
	next := append(history, copied)
	if len(next) > maxRuns {
		next = next[len(next)-maxRuns:]
	}
	return next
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
		for strings.Contains(p, "**") {
			p = strings.ReplaceAll(p, "**", "*")
		}
		out = append(out, p)
	}
	return out
}

// ExactGenres returns non-wildcard trimmed genre names from whitelist_genres for getSongsByGenre fetches.
func ExactGenres(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	var out []string
	for _, part := range strings.Split(raw, ",") {
		g := strings.TrimSpace(part)
		if g == "" || strings.Contains(g, "*") {
			continue
		}
		out = append(out, g)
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

func matchWildcard(pattern, text string) bool {
	if pattern == "*" {
		return true
	}
	if !strings.Contains(pattern, "*") {
		return pattern == text
	}
	safePat := strings.ReplaceAll(pattern, "/", "\x00")
	safeText := strings.ReplaceAll(text, "/", "\x00")
	matched, err := path.Match(safePat, safeText)
	if err != nil {
		return strings.Contains(text, strings.ReplaceAll(pattern, "*", ""))
	}
	return matched
}

type filterRules struct {
	minDuration      int
	maxDuration      int
	minPlayCount     int
	maxPlayCount     int
	minDaysSince     int
	excludeRecentDay int
	minYear          int
	maxYear          int
	minRating        int

	blacklistArtists []string
	blacklistGenres  []string
	blacklistTitles  []string
	blacklistAlbums  []string
	blacklistPaths   []string

	whitelistArtists []string
	whitelistGenres  []string
	whitelistAlbums  []string
	whitelistPaths   []string
	whitelistMode    string
}

func compileFilterRules(p PlaylistProfile) filterRules {
	return filterRules{
		minDuration:      p.MinDuration,
		maxDuration:      p.MaxDuration,
		minPlayCount:     p.MinPlayCount,
		maxPlayCount:     p.MaxPlayCount,
		minDaysSince:     p.MinDaysSincePlayed,
		excludeRecentDay: p.ExcludeRecentDays,
		minYear:          p.MinYear,
		maxYear:          p.MaxYear,
		minRating:        p.MinRating,

		blacklistArtists: ParsePatterns(p.BlacklistArtists),
		blacklistGenres:  ParsePatterns(p.BlacklistGenres),
		blacklistTitles:  ParsePatterns(p.BlacklistTitles),
		blacklistAlbums:  ParsePatterns(p.BlacklistAlbums),
		blacklistPaths:   ParsePatterns(p.BlacklistPaths),

		whitelistArtists: ParsePatterns(p.WhitelistArtists),
		whitelistGenres:  ParsePatterns(p.WhitelistGenres),
		whitelistAlbums:  ParsePatterns(p.WhitelistAlbums),
		whitelistPaths:   ParsePatterns(p.WhitelistPaths),
		whitelistMode:    p.WhitelistMatchMode,
	}
}

func (r filterRules) Allows(t Track, now time.Time) bool {
	// Duration blacklist
	if r.minDuration > 0 && t.Duration < r.minDuration {
		return false
	}
	if r.maxDuration > 0 && t.Duration > r.maxDuration {
		return false
	}

	// Play count range
	if r.minPlayCount > 0 && t.PlayCount < r.minPlayCount {
		return false
	}
	if r.maxPlayCount > 0 && t.PlayCount > r.maxPlayCount {
		return false
	}

	// Played timestamp filters
	if r.minDaysSince > 0 && !t.Played.IsZero() {
		cutoff := now.Add(-time.Duration(r.minDaysSince) * 24 * time.Hour)
		if t.Played.After(cutoff) {
			return false
		}
	}
	if r.excludeRecentDay > 0 && !t.Played.IsZero() {
		cutoff := now.Add(-time.Duration(r.excludeRecentDay) * 24 * time.Hour)
		if !t.Played.Before(cutoff) {
			return false
		}
	}

	// Era filter
	if r.minYear > 0 && (t.Year == 0 || t.Year < r.minYear) {
		return false
	}
	if r.maxYear > 0 && (t.Year == 0 || t.Year > r.maxYear) {
		return false
	}

	// Rating filter
	if r.minRating > 0 && t.UserRating < r.minRating {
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
	if MatchesAnyPattern(t.Album, r.blacklistAlbums) {
		return false
	}
	if MatchesAnyPattern(t.Path, r.blacklistPaths) {
		return false
	}

	// Optional whitelists
	hasArtistWL := len(r.whitelistArtists) > 0
	hasGenreWL := len(r.whitelistGenres) > 0
	hasAlbumWL := len(r.whitelistAlbums) > 0
	hasPathWL := len(r.whitelistPaths) > 0
	if hasArtistWL || hasGenreWL || hasAlbumWL || hasPathWL {
		artistOK := hasArtistWL && MatchesAnyPattern(t.Artist, r.whitelistArtists)
		genreOK := hasGenreWL && MatchesAnyPattern(t.Genre, r.whitelistGenres)
		albumOK := hasAlbumWL && MatchesAnyPattern(t.Album, r.whitelistAlbums)
		pathOK := hasPathWL && MatchesAnyPattern(t.Path, r.whitelistPaths)

		if r.whitelistMode == "all" {
			if hasArtistWL && !artistOK {
				return false
			}
			if hasGenreWL && !genreOK {
				return false
			}
			if hasAlbumWL && !albumOK {
				return false
			}
			if hasPathWL && !pathOK {
				return false
			}
		} else {
			if !artistOK && !genreOK && !albumOK && !pathOK {
				return false
			}
		}
	}

	return true
}

func computeTargets(p PlaylistProfile) (favTarget, unplayedTarget, recentTarget, ratedTarget, randomTarget int, warnings []string) {
	favPct := float64(p.FavoritesPercent)
	unplayedPct := float64(p.UnplayedPercent)
	recentPct := float64(p.RecentPercent)
	ratedPct := float64(p.RatedPercent)
	sum := favPct + unplayedPct + recentPct + ratedPct

	if sum > 100 {
		warnings = append(warnings, fmt.Sprintf(
			"Mix percentages sum to %.0f%% (>100%%); scaling proportionally down to 100%%.", sum,
		))
		scale := 100.0 / sum
		favPct *= scale
		unplayedPct *= scale
		recentPct *= scale
		ratedPct *= scale
	} else if sum < 100 {
		warnings = append(warnings, fmt.Sprintf(
			"Mix percentages sum to %.0f%% (<100%%); filling the remaining %.0f%% with random tracks.",
			sum, 100.0-sum,
		))
	}

	total := float64(p.TotalTracks)
	favTarget = int(math.Round(total * favPct / 100.0))
	unplayedTarget = int(math.Round(total * unplayedPct / 100.0))
	recentTarget = int(math.Round(total * recentPct / 100.0))
	ratedTarget = int(math.Round(total * ratedPct / 100.0))
	randomTarget = p.TotalTracks - (favTarget + unplayedTarget + recentTarget + ratedTarget)

	for randomTarget < 0 {
		switch {
		case unplayedTarget >= favTarget && unplayedTarget >= recentTarget && unplayedTarget >= ratedTarget && unplayedTarget > 0:
			unplayedTarget--
		case favTarget >= recentTarget && favTarget >= ratedTarget && favTarget > 0:
			favTarget--
		case recentTarget >= ratedTarget && recentTarget > 0:
			recentTarget--
		case ratedTarget > 0:
			ratedTarget--
		}
		randomTarget++
	}
	return favTarget, unplayedTarget, recentTarget, ratedTarget, randomTarget, warnings
}

// WeaveProfile filters candidate pools, enforces all profile rules (percentages,
// blacklists, whitelists, variety caps, cooldowns, duration cap), deduplicates,
// and optionally spaces out consecutive tracks by the same artist.
func WeaveProfile(pools CandidatePools, p PlaylistProfile, cooldown map[string]bool, now time.Time) WeaveResult {
	p.Normalize()
	if now.IsZero() {
		now = time.Now()
	}
	rules := compileFilterRules(p)
	favTarget, unplayedTarget, recentTarget, ratedTarget, randomTarget, warnings := computeTargets(p)

	maxTotalSec := p.MaxTotalMinutes * 60
	maxPerGenre := 0
	if p.MaxGenrePercent > 0 {
		maxPerGenre = int(math.Ceil(float64(p.TotalTracks) * float64(p.MaxGenrePercent) / 100.0))
		if maxPerGenre < 1 {
			maxPerGenre = 1
		}
	}

	filterTracks := func(list []Track, pred func(Track) bool, respectCooldown bool) []Track {
		var out []Track
		for _, t := range list {
			if t.ID == "" {
				continue
			}
			if respectCooldown && cooldown[t.ID] {
				continue
			}
			if !rules.Allows(t, now) {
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
	artistCounts := make(map[string]int)
	albumCounts := make(map[string]int)
	genreCounts := make(map[string]int)
	totalSec := 0
	var selected []Track

	canAdd := func(t Track, enforceVariety bool) bool {
		if t.ID == "" || used[t.ID] {
			return false
		}
		if maxTotalSec > 0 && len(selected) > 0 && totalSec+t.Duration > maxTotalSec {
			return false
		}
		if enforceVariety {
			artKey := strings.ToLower(strings.TrimSpace(t.Artist))
			if p.MaxTracksPerArtist > 0 && artKey != "" && artistCounts[artKey] >= p.MaxTracksPerArtist {
				return false
			}
			albKey := strings.ToLower(strings.TrimSpace(t.Album))
			if p.MaxTracksPerAlbum > 0 && albKey != "" && albumCounts[albKey] >= p.MaxTracksPerAlbum {
				return false
			}
			genKey := strings.ToLower(strings.TrimSpace(t.Genre))
			if maxPerGenre > 0 && genKey != "" && genreCounts[genKey] >= maxPerGenre {
				return false
			}
		}
		return true
	}

	addTrack := func(t Track) {
		used[t.ID] = true
		artKey := strings.ToLower(strings.TrimSpace(t.Artist))
		if artKey != "" {
			artistCounts[artKey]++
		}
		albKey := strings.ToLower(strings.TrimSpace(t.Album))
		if albKey != "" {
			albumCounts[albKey]++
		}
		genKey := strings.ToLower(strings.TrimSpace(t.Genre))
		if genKey != "" {
			genreCounts[genKey]++
		}
		totalSec += t.Duration
		selected = append(selected, t)
	}

	pick := func(candidates []Track, want int, sortLeastPlayed bool, enforceVariety bool) int {
		if want <= 0 || len(candidates) == 0 {
			return 0
		}
		avail := make([]Track, len(candidates))
		copy(avail, candidates)
		rand.Shuffle(len(avail), func(i, j int) {
			avail[i], avail[j] = avail[j], avail[i]
		})
		if sortLeastPlayed {
			slices.SortStableFunc(avail, func(a, b Track) int {
				return a.PlayCount - b.PlayCount
			})
		}
		got := 0
		for _, t := range avail {
			if got >= want || len(selected) >= p.TotalTracks {
				break
			}
			if canAdd(t, enforceVariety) {
				addTrack(t)
				got++
			}
		}
		return got
	}

	// Build unified pool across all sources.
	allTracks := make([]Track, 0, len(pools.ByGenre)+len(pools.Random)+len(pools.Recent)+len(pools.Favorites))
	allTracks = append(allTracks, pools.ByGenre...)
	allTracks = append(allTracks, pools.Random...)
	allTracks = append(allTracks, pools.Recent...)
	allTracks = append(allTracks, pools.Favorites...)

	minRated := p.MinRating
	if minRated == 0 {
		minRated = 1
	}

	// 1. Favorites
	if favTarget > 0 {
		got := pick(filterTracks(pools.Favorites, nil, true), favTarget, false, true)
		if got < favTarget && p.AllowFallback {
			warnings = append(warnings, fmt.Sprintf(
				"Favorites pool had %d/%d eligible tracks; remaining slots will fall back to other pools.",
				got, favTarget,
			))
		}
	}

	// 2. Unplayed
	if unplayedTarget > 0 {
		got := pick(filterTracks(allTracks, func(t Track) bool { return t.PlayCount == 0 }, true), unplayedTarget, false, true)
		if got < unplayedTarget && p.AllowFallback {
			deficit := unplayedTarget - got
			warnings = append(warnings, fmt.Sprintf(
				"Unplayed pool had %d/%d eligible tracks; falling back to least-played songs for %d slot(s).",
				got, unplayedTarget, deficit,
			))
			pick(filterTracks(allTracks, nil, true), deficit, true, true)
		}
	}

	// 3. Recently added
	if recentTarget > 0 {
		got := pick(filterTracks(pools.Recent, nil, true), recentTarget, false, true)
		if got < recentTarget && p.AllowFallback {
			warnings = append(warnings, fmt.Sprintf(
				"Recent pool had %d/%d eligible tracks; remaining slots will fall back to random fill.",
				got, recentTarget,
			))
		}
	}

	// 4. Rated tracks
	if ratedTarget > 0 {
		ratedPred := func(t Track) bool { return t.UserRating >= minRated }
		got := pick(filterTracks(allTracks, ratedPred, true), ratedTarget, false, true)
		if got < ratedTarget && p.AllowFallback {
			warnings = append(warnings, fmt.Sprintf(
				"Rated pool had %d/%d eligible tracks; remaining slots will fall back to random fill.",
				got, ratedTarget,
			))
		}
	}

	// 5. Random fill for any percentage under 100% (plus optional fallback deficit)
	fillWant := randomTarget
	if p.AllowFallback && len(selected)+fillWant < p.TotalTracks {
		fillWant = p.TotalTracks - len(selected)
	}
	if fillWant > 0 {
		var randomPred func(Track) bool
		if p.ExcludePlayed {
			randomPred = func(t Track) bool { return t.PlayCount == 0 }
		}
		got := pick(filterTracks(allTracks, randomPred, true), fillWant, false, true)
		if got < fillWant && p.AllowFallback {
			// Fallback pass 1: allow played tracks if exclude_played was set
			if p.ExcludePlayed {
				got += pick(filterTracks(allTracks, nil, true), fillWant-got, true, true)
			}
			// Fallback pass 2: allow tracks on cooldown (still respecting blacklists/whitelists)
			if got < fillWant && len(cooldown) > 0 {
				warnings = append(warnings, "Relaxing cooldown history to reach target playlist size.")
				got += pick(filterTracks(allTracks, nil, false), fillWant-got, true, true)
			}
		}
	}

	// Final shuffle and optional artist spacing
	rand.Shuffle(len(selected), func(i, j int) {
		selected[i], selected[j] = selected[j], selected[i]
	})
	if p.NoConsecutiveArtist && len(selected) > 2 {
		selected = SpaceOutArtists(selected)
	}

	if len(selected) > p.TotalTracks {
		selected = selected[:p.TotalTracks]
	}

	return WeaveResult{
		Tracks:   selected,
		Warnings: warnings,
	}
}

// SpaceOutArtists reorders tracks to avoid placing two songs by the same artist back-to-back.
func SpaceOutArtists(tracks []Track) []Track {
	if len(tracks) <= 1 {
		return tracks
	}
	remaining := make([]Track, len(tracks))
	copy(remaining, tracks)
	out := make([]Track, 0, len(tracks))

	lastArtist := ""
	for len(remaining) > 0 {
		pickIdx := -1
		for i, t := range remaining {
			art := strings.ToLower(strings.TrimSpace(t.Artist))
			if art == "" || art != lastArtist {
				pickIdx = i
				break
			}
		}
		if pickIdx == -1 {
			pickIdx = 0
		}
		chosen := remaining[pickIdx]
		out = append(out, chosen)
		lastArtist = strings.ToLower(strings.TrimSpace(chosen.Artist))
		remaining = append(remaining[:pickIdx], remaining[pickIdx+1:]...)
	}
	return out
}

// ResolvePlaylistName returns the target playlist name and the next rotation slot to persist.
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
