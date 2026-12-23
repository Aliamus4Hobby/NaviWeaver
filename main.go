//go:build tinygo || wasip1

package main

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"github.com/extism/go-pdk"
	"github.com/navidrome/navidrome/plugins/pdk/go/host"
	"github.com/navidrome/navidrome/plugins/pdk/go/lifecycle"
	"github.com/navidrome/navidrome/plugins/pdk/go/scheduler"
)

const (
	scheduleIDRecurring = "naviweaver_recurring"
	scheduleIDImmediate = "naviweaver_immediate"
	kvKeyRotationSlot   = "rotation_slot"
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

// OnInit registers the recurring schedule and optionally queues an immediate run.
func (p *naviWeaver) OnInit() error {
	cfg := loadConfig()
	if strings.TrimSpace(cfg.Username) == "" {
		pdk.Log(pdk.LogWarn, "[NaviWeaver] 'username' is not configured yet. Set it in plugin settings to enable weaving.")
		return nil
	}

	if _, err := host.SchedulerScheduleRecurring(cfg.ScheduleCron, "weave", scheduleIDRecurring); err != nil {
		return fmt.Errorf("failed to schedule recurring weave job (%s): %w", cfg.ScheduleCron, err)
	}
	pdk.Log(pdk.LogInfo, fmt.Sprintf("[NaviWeaver] Scheduled recurring weave job with cron %q.", cfg.ScheduleCron))

	if cfg.RunNow {
		if _, err := host.SchedulerScheduleOneTime(2, "weave_now", scheduleIDImmediate); err != nil {
			pdk.Log(pdk.LogWarn, fmt.Sprintf("[NaviWeaver] Failed to schedule immediate run: %v", err))
		} else {
			pdk.Log(pdk.LogInfo, "[NaviWeaver] Queued immediate playlist generation run.")
		}
	}

	return nil
}

// OnCallback runs whenever a scheduled NaviWeaver job fires.
func (p *naviWeaver) OnCallback(req scheduler.SchedulerCallbackRequest) error {
	pdk.Log(pdk.LogInfo, fmt.Sprintf("[NaviWeaver] Scheduler callback triggered (id=%s).", req.ScheduleID))

	cfg := loadConfig()
	if strings.TrimSpace(cfg.Username) == "" {
		return fmt.Errorf("username is required in NaviWeaver plugin settings")
	}

	client := &subsonicHostClient{username: cfg.Username}

	// Pull a healthy candidate pool so filtering/blacklists/whitelists have room to work.
	fetchSize := cfg.TotalTracks * 5
	if fetchSize < 500 {
		fetchSize = 500
	}
	pools, err := client.fetchCandidates(fetchSize, cfg.RecentPercent > 0)
	if err != nil {
		return fmt.Errorf("failed to fetch candidates: %w", err)
	}
	pdk.Log(pdk.LogInfo, fmt.Sprintf(
		"[NaviWeaver] Fetched %d favorites, %d recent, and %d random candidates.",
		len(pools.Favorites), len(pools.Recent), len(pools.Random),
	))

	result := WeavePipeline(pools, cfg)
	for _, w := range result.Warnings {
		pdk.Log(pdk.LogWarn, "[NaviWeaver] "+w)
	}
	if len(result.Tracks) == 0 {
		return fmt.Errorf("no tracks matched the configured rules; playlist was not updated")
	}

	// Resolve target playlist name (single replace vs rotation).
	lastSlot := readRotationSlot()
	targetName, nextSlot := ResolvePlaylistName(cfg.PlaylistName, cfg.RotationMode, cfg.RotationCount, lastSlot)

	if err := client.syncPlaylist(targetName, result.Tracks); err != nil {
		return fmt.Errorf("failed to sync playlist %q: %w", targetName, err)
	}

	if cfg.RotationMode == "rotate" {
		if err := writeRotationSlot(nextSlot); err != nil {
			pdk.Log(pdk.LogWarn, fmt.Sprintf("[NaviWeaver] Failed to persist rotation slot: %v", err))
		}
	}

	pdk.Log(pdk.LogInfo, fmt.Sprintf(
		"[NaviWeaver] Updated playlist %q with %d tracks.",
		targetName, len(result.Tracks),
	))
	return nil
}

// loadConfig reads plugin configuration values provided by Navidrome via Extism PDK.
func loadConfig() PluginConfig {
	cfg := DefaultConfig()

	cfg.Username = getCfgString("username", cfg.Username)
	cfg.PlaylistName = getCfgString("playlist_name", cfg.PlaylistName)
	cfg.ScheduleCron = getCfgString("schedule_cron", cfg.ScheduleCron)
	cfg.RunNow = getCfgBool("run_now", cfg.RunNow)

	cfg.TotalTracks = getCfgInt("total_tracks", cfg.TotalTracks)
	cfg.FavoritesPercent = getCfgInt("favorites_percent", cfg.FavoritesPercent)
	cfg.UnplayedPercent = getCfgInt("unplayed_percent", cfg.UnplayedPercent)
	cfg.RecentPercent = getCfgInt("recent_percent", cfg.RecentPercent)
	cfg.AllowFallback = getCfgBool("allow_fallback", cfg.AllowFallback)

	cfg.MinDuration = getCfgInt("min_duration", cfg.MinDuration)
	cfg.MaxDuration = getCfgInt("max_duration", cfg.MaxDuration)
	cfg.ExcludePlayed = getCfgBool("exclude_played", cfg.ExcludePlayed)
	cfg.BlacklistArtists = getCfgString("blacklist_artists", cfg.BlacklistArtists)
	cfg.BlacklistGenres = getCfgString("blacklist_genres", cfg.BlacklistGenres)
	cfg.BlacklistTitles = getCfgString("blacklist_titles", cfg.BlacklistTitles)

	cfg.WhitelistArtists = getCfgString("whitelist_artists", cfg.WhitelistArtists)
	cfg.WhitelistGenres = getCfgString("whitelist_genres", cfg.WhitelistGenres)
	cfg.WhitelistMatchMode = getCfgString("whitelist_match_mode", cfg.WhitelistMatchMode)

	cfg.RotationMode = getCfgString("rotation_mode", cfg.RotationMode)
	cfg.RotationCount = getCfgInt("rotation_count", cfg.RotationCount)

	cfg.Normalize()
	return cfg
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

func readRotationSlot() int {
	raw, exists, err := host.KVStoreGet(kvKeyRotationSlot)
	if err != nil || !exists {
		return 0
	}
	n, err := strconv.Atoi(strings.TrimSpace(string(raw)))
	if err != nil || n < 0 {
		return 0
	}
	return n
}

func writeRotationSlot(slot int) error {
	return host.KVStoreSet(kvKeyRotationSlot, []byte(strconv.Itoa(slot)))
}

// subsonicHostClient calls Navidrome's internal Subsonic API host service.
type subsonicHostClient struct {
	username string
}

type subsonicSong struct {
	ID        string  `json:"id"`
	Title     string  `json:"title"`
	Artist    string  `json:"artist"`
	Genre     string  `json:"genre"`
	Duration  int     `json:"duration"`
	PlayCount int     `json:"playCount"`
	Starred   *string `json:"starred"`
}

func (s subsonicSong) toTrack(forceStarred bool) Track {
	return Track{
		ID:        s.ID,
		Title:     s.Title,
		Artist:    s.Artist,
		Genre:     s.Genre,
		Duration:  s.Duration,
		PlayCount: s.PlayCount,
		Starred:   forceStarred || s.Starred != nil,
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

func (c *subsonicHostClient) fetchCandidates(randomSize int, fetchRecent bool) (CandidatePools, error) {
	var pools CandidatePools

	// 1. Starred / Favorites (getStarred2 returns ID3-tagged songs including genre).
	favEnv, err := c.call("getStarred2", nil)
	if err != nil {
		return pools, err
	}
	for _, s := range favEnv.SubsonicResponse.Starred2.Song {
		pools.Favorites = append(pools.Favorites, s.toTrack(true))
	}

	// 2. Random discovery songs.
	randParams := url.Values{}
	randParams.Set("size", strconv.Itoa(min(randomSize, 500)))
	randEnv, err := c.call("getRandomSongs", randParams)
	if err != nil {
		return pools, err
	}
	for _, s := range randEnv.SubsonicResponse.RandomSongs.Song {
		pools.Random = append(pools.Random, s.toTrack(false))
	}

	// 3. Recently added songs (only fetched if recent_percent > 0).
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
