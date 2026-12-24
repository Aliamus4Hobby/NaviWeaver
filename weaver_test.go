package main

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

func makeTracks(prefix string, count int, artist, genre string, duration, playCount int, starred bool) []Track {
	out := make([]Track, 0, count)
	for i := 1; i <= count; i++ {
		out = append(out, Track{
			ID:        fmt.Sprintf("%s-%d", prefix, i),
			Title:     fmt.Sprintf("%s Song %d", prefix, i),
			Artist:    artist,
			Album:     fmt.Sprintf("%s Album %d", prefix, i),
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

	p := DefaultProfile()
	p.TotalTracks = 10
	p.FavoritesPercent = 0
	p.UnplayedPercent = 0
	p.MinDuration = 40
	p.BlacklistArtists = "*badartist*"
	p.BlacklistTitles = "*skit*"
	p.BlacklistAlbums = "*live*"
	p.BlacklistPaths = "*/kids/*"

	pools := CandidatePools{
		Random: []Track{
			{ID: "short", Title: "Too Short", Artist: "Good", Genre: "Rock", Duration: 35},
			{ID: "bad-art", Title: "Normal", Artist: "The BadArtist Band", Genre: "Rock", Duration: 200},
			{ID: "skit", Title: "Funny Skit #1", Artist: "Good", Genre: "Rock", Duration: 120},
			{ID: "live", Title: "Encore", Artist: "Good", Album: "Madison Live 2020", Genre: "Rock", Duration: 200},
			{ID: "kids", Title: "Lullaby", Artist: "Good", Path: "/music/Kids/lullaby.flac", Genre: "Rock", Duration: 200},
			{ID: "ok-1", Title: "Keep Me", Artist: "Good", Album: "Studio", Path: "/music/Rock/a.flac", Genre: "Rock", Duration: 180},
			{ID: "ok-2", Title: "Keep Me 2", Artist: "Good", Album: "Studio 2", Path: "/music/Rock/b.flac", Genre: "Rock", Duration: 210},
		},
	}

	res := WeaveProfile(pools, p, nil, time.Now())
	if len(res.Tracks) != 2 {
		t.Fatalf("expected 2 allowed tracks, got %d (%+v)", len(res.Tracks), res.Tracks)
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

	p := DefaultProfile()
	p.TotalTracks = 10
	p.FavoritesPercent = 0
	p.UnplayedPercent = 0
	p.WhitelistArtists = "Bach"
	p.WhitelistGenres = "Classical"
	p.WhitelistMatchMode = "any"

	resAny := WeaveProfile(pools, p, nil, time.Now())
	if len(resAny.Tracks) != 3 {
		t.Fatalf("expected 3 tracks in 'any' whitelist mode, got %d", len(resAny.Tracks))
	}

	p.WhitelistMatchMode = "all"
	resAll := WeaveProfile(pools, p, nil, time.Now())
	if len(resAll.Tracks) != 1 || resAll.Tracks[0].ID != "bach-classical" {
		t.Fatalf("expected only 'bach-classical' in 'all' whitelist mode, got %+v", resAll.Tracks)
	}
}

func TestPercentagesUnder100FillsWithRandomAndWarns(t *testing.T) {
	p := DefaultProfile()
	p.TotalTracks = 20
	p.FavoritesPercent = 25
	p.UnplayedPercent = 0
	p.AllowFallback = false

	pools := CandidatePools{
		Favorites: makeTracks("fav", 10, "FavArtist", "Pop", 180, 2, true),
		Random:    makeTracks("rnd", 30, "RndArtist", "Indie", 180, 1, false),
	}

	res := WeaveProfile(pools, p, nil, time.Now())
	if len(res.Tracks) != 20 {
		t.Fatalf("expected 20 tracks, got %d", len(res.Tracks))
	}

	foundWarning := false
	for _, w := range res.Warnings {
		if strings.Contains(w, "<100%") && strings.Contains(w, "random") {
			foundWarning = true
		}
	}
	if !foundWarning {
		t.Fatalf("expected warning about <100%% sum, got: %v", res.Warnings)
	}

	seen := make(map[string]bool)
	favCount := 0
	for _, tr := range res.Tracks {
		if seen[tr.ID] {
			t.Fatalf("duplicate track ID %q", tr.ID)
		}
		seen[tr.ID] = true
		if tr.Starred {
			favCount++
		}
	}
	if favCount < 5 {
		t.Fatalf("expected at least 5 favorites, got %d", favCount)
	}
}

func TestPercentagesOver100ScalesAndWarns(t *testing.T) {
	p := DefaultProfile()
	p.TotalTracks = 20
	p.FavoritesPercent = 80
	p.UnplayedPercent = 80

	favTarget, unplayedTarget, recentTarget, ratedTarget, randomTarget, warnings := computeTargets(p)
	if favTarget+unplayedTarget+recentTarget+ratedTarget+randomTarget != 20 {
		t.Fatalf("targets do not sum to 20")
	}
	if favTarget != 10 || unplayedTarget != 10 {
		t.Fatalf("expected 10/10 split, got fav=%d unplayed=%d", favTarget, unplayedTarget)
	}
	if len(warnings) == 0 || !strings.Contains(warnings[0], ">100%") {
		t.Fatalf("expected >100%% warning, got %v", warnings)
	}
}

func TestVarietyCapsDurationCapAndArtistSpacing(t *testing.T) {
	p := DefaultProfile()
	p.TotalTracks = 20
	p.FavoritesPercent = 0
	p.UnplayedPercent = 0
	p.MaxTracksPerArtist = 2
	p.MaxTracksPerAlbum = 1
	p.MaxGenrePercent = 50 // cap at ceil(20 * 0.5) = 10
	p.NoConsecutiveArtist = true

	var tracks []Track
	for i := 1; i <= 5; i++ {
		tracks = append(tracks, Track{ID: fmt.Sprintf("a-%d", i), Artist: "Alpha", Album: "SameAlbum", Genre: "Rock", Duration: 180})
		tracks = append(tracks, Track{ID: fmt.Sprintf("b-%d", i), Artist: "Beta", Album: fmt.Sprintf("B-%d", i), Genre: "Rock", Duration: 180})
		tracks = append(tracks, Track{ID: fmt.Sprintf("c-%d", i), Artist: "Gamma", Album: fmt.Sprintf("C-%d", i), Genre: "Jazz", Duration: 180})
	}

	res := WeaveProfile(CandidatePools{Random: tracks}, p, nil, time.Now())
	artistCount := make(map[string]int)
	albumCount := make(map[string]int)
	for i, tr := range res.Tracks {
		artistCount[tr.Artist]++
		albumCount[tr.Album]++
		if i > 0 && res.Tracks[i-1].Artist == tr.Artist {
			t.Fatalf("found consecutive tracks by same artist %q at %d", tr.Artist, i)
		}
	}
	if artistCount["Alpha"] > 1 {
		t.Fatalf("expected Alpha capped at 1 due to MaxTracksPerAlbum=1, got %d", artistCount["Alpha"])
	}
	if artistCount["Beta"] > 2 || artistCount["Gamma"] > 2 {
		t.Fatalf("expected Beta/Gamma capped at 2, got %+v", artistCount)
	}

	// Max total duration cap (6 minutes = 360s => at most 2 tracks of 180s)
	pCap := DefaultProfile()
	pCap.TotalTracks = 10
	pCap.FavoritesPercent = 0
	pCap.UnplayedPercent = 0
	pCap.MaxTotalMinutes = 6
	resCap := WeaveProfile(CandidatePools{Random: tracks}, pCap, nil, time.Now())
	if len(resCap.Tracks) != 2 {
		t.Fatalf("expected 2 tracks under 6-minute cap, got %d", len(resCap.Tracks))
	}
}

func TestHistoryEraAndRatingFilters(t *testing.T) {
	now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	tracks := []Track{
		{ID: "match", Artist: "A", Year: 1995, PlayCount: 2, UserRating: 4, Duration: 200, Played: now.Add(-60 * 24 * time.Hour)},
		{ID: "too-old", Artist: "B", Year: 1980, PlayCount: 2, UserRating: 4, Duration: 200, Played: now.Add(-60 * 24 * time.Hour)},
		{ID: "too-recent", Artist: "C", Year: 1996, PlayCount: 2, UserRating: 4, Duration: 200, Played: now.Add(-3 * 24 * time.Hour)},
		{ID: "too-many-plays", Artist: "D", Year: 1996, PlayCount: 10, UserRating: 4, Duration: 200, Played: now.Add(-60 * 24 * time.Hour)},
		{ID: "low-rating", Artist: "E", Year: 1996, PlayCount: 2, UserRating: 2, Duration: 200, Played: now.Add(-60 * 24 * time.Hour)},
	}

	p := DefaultProfile()
	p.TotalTracks = 10
	p.FavoritesPercent = 0
	p.UnplayedPercent = 0
	p.MinYear = 1990
	p.MaxYear = 1999
	p.MinPlayCount = 1
	p.MaxPlayCount = 5
	p.MinDaysSincePlayed = 30
	p.MinRating = 4

	res := WeaveProfile(CandidatePools{Random: tracks}, p, nil, now)
	if len(res.Tracks) != 1 || res.Tracks[0].ID != "match" {
		t.Fatalf("expected only 'match', got %+v", res.Tracks)
	}
}

func TestCooldownAndProfileDue(t *testing.T) {
	hist := RecordCooldown(nil, []string{"t1", "t2"}, 2)
	hist = RecordCooldown(hist, []string{"t3"}, 2)
	hist = RecordCooldown(hist, []string{"t4"}, 2)
	cd := CooldownSet(hist)
	if cd["t1"] || cd["t2"] {
		t.Fatal("expected t1,t2 to expire after 2 cooldown runs")
	}
	if !cd["t3"] || !cd["t4"] {
		t.Fatal("expected t3,t4 to remain on cooldown")
	}

	now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	p := DefaultProfile()
	p.Enabled = true
	p.RefreshIntervalDays = 7
	if !IsProfileDue(p, ProfileState{}, now) {
		t.Fatal("expected never-run profile to be due")
	}
	if IsProfileDue(p, ProfileState{LastRunUnix: now.Add(-2 * 24 * time.Hour).Unix()}, now) {
		t.Fatal("expected profile run 2 days ago with 7-day lifetime NOT to be due")
	}
	if !IsProfileDue(p, ProfileState{LastRunUnix: now.Add(-8 * 24 * time.Hour).Unix()}, now) {
		t.Fatal("expected profile run 8 days ago with 7-day lifetime to be due")
	}
}

func TestExactGenresAndRotation(t *testing.T) {
	genres := ExactGenres("Classical, *Baroque*, Jazz , ")
	if len(genres) != 2 || genres[0] != "Classical" || genres[1] != "Jazz" {
		t.Fatalf("unexpected ExactGenres result: %v", genres)
	}

	lastSlot := 0
	for i := 1; i <= 12; i++ {
		got, next := ResolvePlaylistName("Smart Mix", "rotate", 10, lastSlot)
		expectedNum := ((i - 1) % 10) + 1
		want := fmt.Sprintf("Smart Mix #%d", expectedNum)
		if got != want {
			t.Fatalf("step %d: expected %q, got %q", i, want, got)
		}
		lastSlot = next
	}
}
