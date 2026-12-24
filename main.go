//go:build tinygo || wasip1

package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/extism/go-pdk"
	"github.com/navidrome/navidrome/plugins/pdk/go/host"
	"github.com/navidrome/navidrome/plugins/pdk/go/lifecycle"
	"github.com/navidrome/navidrome/plugins/pdk/go/scheduler"
)

const (
	scheduleIDRecurring = "naviweaver_recurring"
	scheduleIDImmediate = "naviweaver_immediate"
	kvPrefixState       = "profile_state:"
)

type naviWeaver struct{}

func init() {
	plugin := &naviWeaver{}
	lifecycle.Register(plugin)
	scheduler.Register(plugin)
}

func main() {
	// Navidrome invokes exported lifecycle/scheduler callbacks, not main().
}

// OnInit registers the recurring check schedule and optionally queues an immediate run.
func (p *naviWeaver) OnInit() error {
	cfg := loadConfig()
	if strings.TrimSpace(cfg.Username) == "" {
		pdk.Log(pdk.LogWarn, "[NaviWeaver] 'username' is not configured yet. Set it in plugin settings to enable weaving.")
		return nil
	}

	if _, err := host.SchedulerScheduleRecurring(cfg.ScheduleCron, "weave", scheduleIDRecurring); err != nil {
		return fmt.Errorf("failed to schedule recurring weave job (%s): %w", cfg.ScheduleCron, err)
	}
	pdk.Log(pdk.LogInfo, fmt.Sprintf(
		"[NaviWeaver] Scheduled recurring check with cron %q (%d profile(s) configured).",
		cfg.ScheduleCron, len(cfg.Profiles),
	))

	if cfg.RunNow {
		if _, err := host.SchedulerScheduleOneTime(2, "weave_now", scheduleIDImmediate); err != nil {
			pdk.Log(pdk.LogWarn, fmt.Sprintf("[NaviWeaver] Failed to schedule immediate run: %v", err))
		} else {
			pdk.Log(pdk.LogInfo, "[NaviWeaver] Queued immediate check for due profiles.")
		}
	}

	return nil
}

// OnCallback runs whenever a scheduled NaviWeaver check fires.
func (p *naviWeaver) OnCallback(req scheduler.SchedulerCallbackRequest) error {
	pdk.Log(pdk.LogInfo, fmt.Sprintf("[NaviWeaver] Scheduler callback triggered (id=%s).", req.ScheduleID))

	cfg := loadConfig()
	if strings.TrimSpace(cfg.Username) == "" {
		return fmt.Errorf("username is required in NaviWeaver plugin settings")
	}

	client := &subsonicHostClient{username: cfg.Username}
	now := time.Now()
	forceRun := req.ScheduleID == scheduleIDImmediate

	ran := 0
	for _, profile := range cfg.Profiles {
		profile.Normalize()
		if !profile.Enabled {
			pdk.Log(pdk.LogInfo, fmt.Sprintf("[NaviWeaver] Profile %q is disabled; skipping.", profile.Name))
			continue
		}

		state := readProfileState(profile.Name)
		if !forceRun && !IsProfileDue(profile, state, now) {
			pdk.Log(pdk.LogInfo, fmt.Sprintf(
				"[NaviWeaver] Profile %q is not due yet (lifetime %.2f day(s)); skipping.",
				profile.Name, profile.RefreshIntervalDays,
			))
			continue
		}

		if err := runProfile(client, profile, state, now); err != nil {
			pdk.Log(pdk.LogError, fmt.Sprintf("[NaviWeaver] Profile %q failed: %v", profile.Name, err))
			continue
		}
		ran++
	}

	pdk.Log(pdk.LogInfo, fmt.Sprintf("[NaviWeaver] Finished check. Updated %d profile(s).", ran))
	return nil
}

func runProfile(client *subsonicHostClient, profile PlaylistProfile, state ProfileState, now time.Time) error {
	fetchSize := profile.TotalTracks * 5
	if fetchSize < 500 {
		fetchSize = 500
	}
	genres := ExactGenres(profile.WhitelistGenres)

	pools, err := client.fetchCandidates(fetchSize, profile.RecentPercent > 0, genres)
	if err != nil {
		return fmt.Errorf("failed to fetch candidates: %w", err)
	}
	pdk.Log(pdk.LogInfo, fmt.Sprintf(
		"[NaviWeaver] [%s] Fetched %d favorites, %d recent, %d by-genre, %d random candidates.",
		profile.Name, len(pools.Favorites), len(pools.Recent), len(pools.ByGenre), len(pools.Random),
	))

	var cooldown map[string]bool
	if profile.CooldownRuns > 0 {
		cooldown = CooldownSet(state.CooldownHistory)
	}

	result := WeaveProfile(pools, profile, cooldown, now)
	for _, w := range result.Warnings {
		pdk.Log(pdk.LogWarn, fmt.Sprintf("[NaviWeaver] [%s] %s", profile.Name, w))
	}
	if len(result.Tracks) == 0 {
		return fmt.Errorf("no tracks matched the configured rules; playlist was not updated")
	}

	targetName, nextSlot := ResolvePlaylistName(profile.Name, profile.RotationMode, profile.RotationCount, state.LastSlot)
	if err := client.syncPlaylist(targetName, result.Tracks); err != nil {
		return fmt.Errorf("failed to sync playlist %q: %w", targetName, err)
	}

	// Update per-profile state in KVStore.
	state.LastSlot = nextSlot
	state.LastRunUnix = now.Unix()
	if profile.CooldownRuns > 0 {
		ids := make([]string, len(result.Tracks))
		for i, t := range result.Tracks {
			ids[i] = t.ID
		}
		state.CooldownHistory = RecordCooldown(state.CooldownHistory, ids, profile.CooldownRuns)
	} else {
		state.CooldownHistory = nil
	}
	if err := writeProfileState(profile.Name, state); err != nil {
		pdk.Log(pdk.LogWarn, fmt.Sprintf("[NaviWeaver] [%s] Failed to persist state: %v", profile.Name, err))
	}

	pdk.Log(pdk.LogInfo, fmt.Sprintf(
		"[NaviWeaver] [%s] Updated playlist %q with %d tracks.",
		profile.Name, targetName, len(result.Tracks),
	))
	return nil
}

// loadConfig reads plugin configuration values provided by Navidrome via Extism PDK.
// Reads the primary profile from the top-level grouped form fields, plus any
// additional curated profiles from extra_profiles_json.
func loadConfig() PluginConfig {
	cfg := DefaultConfig()
	cfg.Username = getCfgString("username", "")
	cfg.ScheduleCron = getCfgString("schedule_cron", cfg.ScheduleCron)
	cfg.RunNow = getCfgBool("run_now", cfg.RunNow)

	primary := DefaultProfile()
	primary.Name = getCfgString("playlist_name", primary.Name)
	primary.Enabled = true
	primary.RefreshIntervalDays = getCfgFloat("refresh_interval_days", primary.RefreshIntervalDays)
	primary.RotationMode = getCfgString("rotation_mode", primary.RotationMode)
	primary.RotationCount = getCfgInt("rotation_count", primary.RotationCount)

	primary.TotalTracks = getCfgInt("total_tracks", primary.TotalTracks)
	primary.MaxTotalMinutes = getCfgInt("max_total_minutes", primary.MaxTotalMinutes)
	primary.FavoritesPercent = getCfgInt("favorites_percent", primary.FavoritesPercent)
	primary.UnplayedPercent = getCfgInt("unplayed_percent", primary.UnplayedPercent)
	primary.RecentPercent = getCfgInt("recent_percent", primary.RecentPercent)
	primary.RatedPercent = getCfgInt("rated_percent", primary.RatedPercent)
	primary.AllowFallback = getCfgBool("allow_fallback", primary.AllowFallback)

	primary.MaxTracksPerArtist = getCfgInt("max_tracks_per_artist", primary.MaxTracksPerArtist)
	primary.MaxTracksPerAlbum = getCfgInt("max_tracks_per_album", primary.MaxTracksPerAlbum)
	primary.MaxGenrePercent = getCfgInt("max_genre_percent", primary.MaxGenrePercent)
	primary.NoConsecutiveArtist = getCfgBool("no_consecutive_artist", primary.NoConsecutiveArtist)
	primary.CooldownRuns = getCfgInt("cooldown_runs", primary.CooldownRuns)

	primary.MinPlayCount = getCfgInt("min_play_count", primary.MinPlayCount)
	primary.MaxPlayCount = getCfgInt("max_play_count", primary.MaxPlayCount)
	primary.MinDaysSincePlayed = getCfgInt("min_days_since_played", primary.MinDaysSincePlayed)
	primary.ExcludeRecentDays = getCfgInt("exclude_recent_days", primary.ExcludeRecentDays)

	primary.MinYear = getCfgInt("min_year", primary.MinYear)
	primary.MaxYear = getCfgInt("max_year", primary.MaxYear)
	primary.MinRating = getCfgInt("min_rating", primary.MinRating)

	primary.MinDuration = getCfgInt("min_duration", primary.MinDuration)
	primary.MaxDuration = getCfgInt("max_duration", primary.MaxDuration)
	primary.ExcludePlayed = getCfgBool("exclude_played", primary.ExcludePlayed)
	primary.BlacklistArtists = getCfgString("blacklist_artists", primary.BlacklistArtists)
	primary.BlacklistGenres = getCfgString("blacklist_genres", primary.BlacklistGenres)
	primary.BlacklistTitles = getCfgString("blacklist_titles", primary.BlacklistTitles)
	primary.BlacklistAlbums = getCfgString("blacklist_albums", primary.BlacklistAlbums)
	primary.BlacklistPaths = getCfgString("blacklist_paths", primary.BlacklistPaths)

	primary.WhitelistArtists = getCfgString("whitelist_artists", primary.WhitelistArtists)
	primary.WhitelistGenres = getCfgString("whitelist_genres", primary.WhitelistGenres)
	primary.WhitelistAlbums = getCfgString("whitelist_albums", primary.WhitelistAlbums)
	primary.WhitelistPaths = getCfgString("whitelist_paths", primary.WhitelistPaths)
	primary.WhitelistMatchMode = getCfgString("whitelist_match_mode", primary.WhitelistMatchMode)
	primary.Normalize()

	profiles := []PlaylistProfile{primary}

	if rawExtra, ok := pdk.GetConfig("extra_profiles_json"); ok && strings.TrimSpace(rawExtra) != "" {
		var rawItems []json.RawMessage
		if err := json.Unmarshal([]byte(rawExtra), &rawItems); err != nil {
			pdk.Log(pdk.LogWarn, fmt.Sprintf("[NaviWeaver] Could not parse 'extra_profiles_json': %v", err))
		} else {
			for i, rawItem := range rawItems {
				extra := DefaultProfile()
				if err := json.Unmarshal(rawItem, &extra); err != nil {
					pdk.Log(pdk.LogWarn, fmt.Sprintf("[NaviWeaver] Skipping invalid extra profile #%d: %v", i+1, err))
					continue
				}
				extra.Normalize()
				profiles = append(profiles, extra)
			}
		}
	}

	cfg.Profiles = profiles
	return cfg
}

func getCfgFloat(key string, fallback float64) float64 {
	val, ok := pdk.GetConfig(key)
	if !ok || strings.TrimSpace(val) == "" {
		return fallback
	}
	f, err := strconv.ParseFloat(strings.TrimSpace(val), 64)
	if err != nil {
		return fallback
	}
	return f
}

func getCfgString(key, fallback string) string {
	val, ok := pdk.GetConfig(key)
	if !ok || strings.TrimSpace(val) == "" {
		return fallback
	}
	return val
}

func getCfgInt(key string, fallback int) int {
	val, ok := pdk.GetConfig(key)
	if !ok || strings.TrimSpace(val) == "" {
		return fallback
	}
	n, err := strconv.Atoi(strings.TrimSpace(val))
	if err != nil {
		return fallback
	}
	return n
}

func getCfgBool(key string, fallback bool) bool {
	val, ok := pdk.GetConfig(key)
	if !ok || strings.TrimSpace(val) == "" {
		return fallback
	}
	b, err := strconv.ParseBool(strings.TrimSpace(val))
	if err != nil {
		return fallback
	}
	return b
}

func stateKeyForProfile(name string) string {
	sum := sha256.Sum256([]byte(strings.ToLower(strings.TrimSpace(name))))
	return kvPrefixState + hex.EncodeToString(sum[:8])
}

func readProfileState(name string) ProfileState {
	raw, exists, err := host.KVStoreGet(stateKeyForProfile(name))
	if err != nil || !exists || len(raw) == 0 {
		return ProfileState{}
	}
	var state ProfileState
	if err := json.Unmarshal(raw, &state); err != nil {
		return ProfileState{}
	}
	return state
}

func writeProfileState(name string, state ProfileState) error {
	data, err := json.Marshal(state)
	if err != nil {
		return err
	}
	return host.KVStoreSet(stateKeyForProfile(name), data)
}

// subsonicHostClient calls Navidrome's internal Subsonic API host service.
type subsonicHostClient struct {
	username string
}

type subsonicSong struct {
	ID         string  `json:"id"`
	Title      string  `json:"title"`
	Artist     string  `json:"artist"`
	Album      string  `json:"album"`
	Genre      string  `json:"genre"`
	Path       string  `json:"path"`
	Year       int     `json:"year"`
	Duration   int     `json:"duration"`
	PlayCount  int     `json:"playCount"`
	UserRating int     `json:"userRating"`
	Starred    *string `json:"starred"`
	Played     string  `json:"played"`
}

func (s subsonicSong) toTrack(forceStarred bool) Track {
	var playedAt time.Time
	if s.Played != "" {
		if t, err := time.Parse(time.RFC3339, s.Played); err == nil {
			playedAt = t
		}
	}
	return Track{
		ID:         s.ID,
		Title:      s.Title,
		Artist:     s.Artist,
		Album:      s.Album,
		Genre:      s.Genre,
		Path:       s.Path,
		Year:       s.Year,
		Duration:   s.Duration,
		PlayCount:  s.PlayCount,
		UserRating: s.UserRating,
		Starred:    forceStarred || s.Starred != nil,
		Played:     playedAt,
	}
}

type subsonicEnvelope struct {
	SubsonicResponse struct {
		Status string `json:"status"`
		Error  *struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
		} `json:"error,omitempty"`
		Starred2 struct {
			Song []subsonicSong `json:"song"`
		} `json:"starred2"`
		RandomSongs struct {
			Song []subsonicSong `json:"song"`
		} `json:"randomSongs"`
		SongsByGenre struct {
			Song []subsonicSong `json:"song"`
		} `json:"songsByGenre"`
		AlbumList2 struct {
			Album []struct {
				ID string `json:"id"`
			} `json:"album"`
		} `json:"albumList2"`
		Album struct {
			Song []subsonicSong `json:"song"`
		} `json:"album"`
		Playlists struct {
			Playlist []struct {
				ID   string `json:"id"`
				Name string `json:"name"`
			} `json:"playlist"`
		} `json:"playlists"`
	} `json:"subsonic-response"`
}

func (c *subsonicHostClient) call(endpoint string, params url.Values) (*subsonicEnvelope, error) {
	if params == nil {
		params = url.Values{}
	}
	params.Set("u", c.username)
	params.Set("f", "json")

	uri := endpoint + "?" + params.Encode()
	raw, err := host.SubsonicAPICall(uri)
	if err != nil {
		return nil, fmt.Errorf("subsonic call %s failed: %w", endpoint, err)
	}

	var env subsonicEnvelope
	if err := json.Unmarshal([]byte(raw), &env); err != nil {
		return nil, fmt.Errorf("failed to decode %s response: %w", endpoint, err)
	}
	if env.SubsonicResponse.Status != "ok" {
		if env.SubsonicResponse.Error != nil {
			return nil, fmt.Errorf("subsonic %s error %d: %s",
				endpoint, env.SubsonicResponse.Error.Code, env.SubsonicResponse.Error.Message)
		}
		return nil, fmt.Errorf("subsonic %s returned status %q", endpoint, env.SubsonicResponse.Status)
	}
	return &env, nil
}

func (c *subsonicHostClient) fetchCandidates(randomSize int, fetchRecent bool, exactGenres []string) (CandidatePools, error) {
	var pools CandidatePools

	// 1. Starred / Favorites
	favEnv, err := c.call("getStarred2", nil)
	if err != nil {
		return pools, err
	}
	for _, s := range favEnv.SubsonicResponse.Starred2.Song {
		pools.Favorites = append(pools.Favorites, s.toTrack(true))
	}

	// 2. Direct genre fetch for exact whitelisted genres (guarantees hits even in huge libraries)
	for _, genre := range exactGenres {
		gParams := url.Values{}
		gParams.Set("genre", genre)
		gParams.Set("count", strconv.Itoa(min(randomSize, 500)))
		gEnv, err := c.call("getSongsByGenre", gParams)
		if err != nil {
			pdk.Log(pdk.LogWarn, fmt.Sprintf("[NaviWeaver] getSongsByGenre(%q) failed: %v", genre, err))
			continue
		}
		for _, s := range gEnv.SubsonicResponse.SongsByGenre.Song {
			pools.ByGenre = append(pools.ByGenre, s.toTrack(false))
		}
	}

	// 3. Random discovery songs
	randParams := url.Values{}
	randParams.Set("size", strconv.Itoa(min(randomSize, 500)))
	randEnv, err := c.call("getRandomSongs", randParams)
	if err != nil {
		return pools, err
	}
	for _, s := range randEnv.SubsonicResponse.RandomSongs.Song {
		pools.Random = append(pools.Random, s.toTrack(false))
	}

	// 4. Recently added songs (only fetched if recent_percent > 0)
	if fetchRecent {
		recParams := url.Values{}
		recParams.Set("type", "newest")
		recParams.Set("size", "25")
		recEnv, err := c.call("getAlbumList2", recParams)
		if err != nil {
			pdk.Log(pdk.LogWarn, fmt.Sprintf("[NaviWeaver] Failed to fetch recent albums: %v", err))
		} else {
			for _, album := range recEnv.SubsonicResponse.AlbumList2.Album {
				albParams := url.Values{}
				albParams.Set("id", album.ID)
				albEnv, err := c.call("getAlbum", albParams)
				if err != nil {
					continue
				}
				for _, s := range albEnv.SubsonicResponse.Album.Song {
					pools.Recent = append(pools.Recent, s.toTrack(false))
				}
			}
		}
	}

	return pools, nil
}

func (c *subsonicHostClient) findPlaylistIDByName(name string) (string, error) {
	env, err := c.call("getPlaylists", nil)
	if err != nil {
		return "", err
	}
	for _, pl := range env.SubsonicResponse.Playlists.Playlist {
		if pl.Name == name {
			return pl.ID, nil
		}
	}
	return "", nil
}

func (c *subsonicHostClient) syncPlaylist(name string, tracks []Track) error {
	existingID, err := c.findPlaylistIDByName(name)
	if err != nil {
		return err
	}

	params := url.Values{}
	if existingID != "" {
		params.Set("playlistId", existingID)
	} else {
		params.Set("name", name)
	}
	for _, t := range tracks {
		params.Add("songId", t.ID)
	}

	_, err = c.call("createPlaylist", params)
	return err
}
