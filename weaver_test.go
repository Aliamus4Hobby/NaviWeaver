package main

import (
	"fmt"
	"strings"
	"testing"
)

func makeTracks(prefix string, count int, artist, genre string, duration, playCount int, starred bool) []Track {
	out := make([]Track, 0, count)
	for i := 1; i <= count; i++ {
		out = append(out, Track{
			ID:        fmt.Sprintf("%s-%d", prefix, i),
			Title:     fmt.Sprintf("%s Song %d", prefix, i),
			Artist:    artist,
			Genre:     genre,
			Duration:  duration,
			PlayCount: playCount,
			Starred:   starred,
		})
	}
	return out
}

func TestWildcardPatternsAndBlacklist(t *testing.T) {
	patterns := ParsePatterns("**artist*, *Intro*, AC/DC")
	if !MatchesAnyPattern("Some Artist Name", patterns) {
		t.Fatal("expected **artist* to match 'Some Artist Name'")
	}
	if !MatchesAnyPattern("Album Intro", patterns) {
		t.Fatal("expected *Intro* to match 'Album Intro'")
	}
	if !MatchesAnyPattern("AC/DC", patterns) {
		t.Fatal("expected AC/DC to match 'AC/DC'")
	}
	if MatchesAnyPattern("Mozart", patterns) {
		t.Fatal("did not expect Mozart to match blacklist")
	}

	cfg := DefaultConfig()
	cfg.TotalTracks = 10
	cfg.FavoritesPercent = 0
	cfg.UnplayedPercent = 0
	cfg.RecentPercent = 0
	cfg.MinDuration = 40
	cfg.BlacklistArtists = "*badartist*"
	cfg.BlacklistTitles = "*skit*"

	pools := CandidatePools{
		Random: []Track{
			{ID: "short", Title: "Too Short", Artist: "Good", Genre: "Rock", Duration: 35},
			{ID: "bad-art", Title: "Normal", Artist: "The BadArtist Band", Genre: "Rock", Duration: 200},
			{ID: "skit", Title: "Funny Skit #1", Artist: "Good", Genre: "Rock", Duration: 120},
			{ID: "ok-1", Title: "Keep Me", Artist: "Good", Genre: "Rock", Duration: 180},
			{ID: "ok-2", Title: "Keep Me 2", Artist: "Good", Genre: "Rock", Duration: 210},
		},
	}

	res := WeavePipeline(pools, cfg)
	if len(res.Tracks) != 2 {
		t.Fatalf("expected 2 allowed tracks, got %d (%+v)", len(res.Tracks), res.Tracks)
	}
	for _, tr := range res.Tracks {
		if tr.ID != "ok-1" && tr.ID != "ok-2" {
			t.Fatalf("unexpected track passed blacklist: %+v", tr)
		}
	}
}

func TestWhitelistAnyAndAll(t *testing.T) {
	pools := CandidatePools{
		Random: []Track{
			{ID: "bach-classical", Title: "Fugue", Artist: "Bach", Genre: "Classical", Duration: 240},
			{ID: "bach-jazz", Title: "Jazz Arr", Artist: "Bach", Genre: "Jazz", Duration: 240},
			{ID: "mozart-classical", Title: "Sonata", Artist: "Mozart", Genre: "Classical", Duration: 240},
			{ID: "rock", Title: "Loud", Artist: "AC/DC", Genre: "Rock", Duration: 240},
		},
	}

	cfg := DefaultConfig()
	cfg.TotalTracks = 10
	cfg.FavoritesPercent = 0
	cfg.UnplayedPercent = 0
	cfg.RecentPercent = 0
	cfg.WhitelistArtists = "Bach"
	cfg.WhitelistGenres = "Classical"
	cfg.WhitelistMatchMode = "any"

	resAny := WeavePipeline(pools, cfg)
	if len(resAny.Tracks) != 3 {
		t.Fatalf("expected 3 tracks in 'any' whitelist mode, got %d", len(resAny.Tracks))
	}

	cfg.WhitelistMatchMode = "all"
	resAll := WeavePipeline(pools, cfg)
	if len(resAll.Tracks) != 1 || resAll.Tracks[0].ID != "bach-classical" {
		t.Fatalf("expected only 'bach-classical' in 'all' whitelist mode, got %+v", resAll.Tracks)
	}
}

func TestPercentagesUnder100FillsWithRandomAndWarns(t *testing.T) {
	cfg := DefaultConfig()
	cfg.TotalTracks = 20
	cfg.FavoritesPercent = 25 // 5
	cfg.UnplayedPercent = 0
	cfg.RecentPercent = 0
	cfg.AllowFallback = false

	pools := CandidatePools{
		Favorites: makeTracks("fav", 10, "FavArtist", "Pop", 180, 2, true),
		Random:    makeTracks("rnd", 30, "RndArtist", "Indie", 180, 1, false),
	}

	res := WeavePipeline(pools, cfg)
	if len(res.Tracks) != 20 {
		t.Fatalf("expected 20 tracks (5 fav + 15 random fill), got %d", len(res.Tracks))
	}

	foundWarning := false
	for _, w := range res.Warnings {
		if strings.Contains(w, "<100%") && strings.Contains(w, "random") {
			foundWarning = true
		}
	}
	if !foundWarning {
		t.Fatalf("expected warning about percentages summing under 100%%, got: %v", res.Warnings)
	}

	favCount := 0
	seen := make(map[string]bool)
	for _, tr := range res.Tracks {
		if seen[tr.ID] {
			t.Fatalf("duplicate track ID %q in final playlist", tr.ID)
		}
		seen[tr.ID] = true
		if tr.Starred {
			favCount++
		}
	}
	if favCount < 5 {
		t.Fatalf("expected at least 5 favorites (25%% target), got %d", favCount)
	}
}

func TestPercentagesOver100ScalesAndWarns(t *testing.T) {
	cfg := DefaultConfig()
	cfg.TotalTracks = 20
	cfg.FavoritesPercent = 80
	cfg.UnplayedPercent = 80
	cfg.RecentPercent = 0

	favTarget, unplayedTarget, recentTarget, randomTarget, warnings := computeTargets(cfg)
	sum := favTarget + unplayedTarget + recentTarget + randomTarget
	if sum != 20 {
		t.Fatalf("expected scaled targets to sum to 20, got %d", sum)
	}
	if favTarget != 10 || unplayedTarget != 10 {
		t.Fatalf("expected 10/10 split, got fav=%d unplayed=%d", favTarget, unplayedTarget)
	}
	if len(warnings) == 0 || !strings.Contains(warnings[0], ">100%") {
		t.Fatalf("expected warning for >100%% sum, got %v", warnings)
	}
}

func TestNoDuplicatesAcrossPools(t *testing.T) {
	shared := Track{ID: "dup-1", Title: "Shared", Artist: "Artist", Genre: "Rock", Duration: 200, PlayCount: 0, Starred: true}
	pools := CandidatePools{
		Favorites: []Track{shared},
		Recent:    []Track{shared},
		Random:    []Track{shared},
	}

	cfg := DefaultConfig()
	cfg.TotalTracks = 10
	cfg.FavoritesPercent = 30
	cfg.UnplayedPercent = 30
	cfg.RecentPercent = 30

	res := WeavePipeline(pools, cfg)
	if len(res.Tracks) != 1 {
		t.Fatalf("expected exactly 1 deduplicated track, got %d", len(res.Tracks))
	}
}

func TestResolvePlaylistNameRotation(t *testing.T) {
	name, slot := ResolvePlaylistName("NaviWeaver Mix", "replace", 5, 3)
	if name != "NaviWeaver Mix" || slot != 0 {
		t.Fatalf("replace mode failed: name=%q slot=%d", name, slot)
	}

	expected := []string{
		"NaviWeaver Mix #1",
		"NaviWeaver Mix #2",
		"NaviWeaver Mix #3",
		"NaviWeaver Mix #4",
		"NaviWeaver Mix #5",
		"NaviWeaver Mix #1",
	}
	lastSlot := 0
	for i, want := range expected {
		got, next := ResolvePlaylistName("NaviWeaver Mix", "rotate", 5, lastSlot)
		if got != want {
			t.Fatalf("step %d: expected %q, got %q", i, want, got)
		}
		lastSlot = next
	}
}
