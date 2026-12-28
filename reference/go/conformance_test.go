package trackmatch_test

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"

	trackmatch "github.com/AleHeinesen/music-track-match/reference/go"
	"github.com/AleHeinesen/music-track-match/reference/go/internal/replay"
)

func matchers(t *testing.T) []struct {
	name string
	m    *trackmatch.Matcher
} {
	t.Helper()
	tables, err := trackmatch.LoadTables(filepath.Join("..", "..", "data"))
	if err != nil {
		t.Fatalf("LoadTables: %v", err)
	}
	return []struct {
		name string
		m    *trackmatch.Matcher
	}{
		{name: "embedded-default", m: trackmatch.Default()},
		{name: "disk-data", m: trackmatch.NewMatcher(tables)},
	}
}

func loadFixture(t *testing.T, name string, dst any) {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "testdata", name))
	if err != nil {
		t.Fatalf("read fixture %s: %v", name, err)
	}
	if err := json.Unmarshal(b, dst); err != nil {
		t.Fatalf("parse fixture %s: %v", name, err)
	}
}

// TestEmbeddedTablesMatchCanonicalData guarantees reference/go/embedded/*.json
// stays byte-for-byte identical to the repository root's canonical data/*.json.
func TestEmbeddedTablesMatchCanonicalData(t *testing.T) {
	files := []string{
		"cjk_fold.json",
		"kana_romaji.json",
		"version_qualifiers.json",
		"config_defaults.json",
	}
	for _, f := range files {
		want, err := os.ReadFile(filepath.Join("..", "..", "data", f))
		if err != nil {
			t.Fatalf("read canonical data/%s: %v", f, err)
		}
		got, err := os.ReadFile(filepath.Join("embedded", f))
		if err != nil {
			t.Fatalf("read embedded/%s: %v", f, err)
		}
		if !bytes.Equal(want, got) {
			t.Fatalf("reference/go/embedded/%s drifted from data/%s; run: cp data/*.json reference/go/embedded/", f, f)
		}
	}
}

func TestConformanceTrackMatchCases(t *testing.T) {
	var suite struct {
		Cases []struct {
			Name          string             `json:"name"`
			Target        trackmatch.Track   `json:"target"`
			Candidates    []trackmatch.Track `json:"candidates"`
			ExpectID      *string            `json:"expectId"`
			ExpectMinTier int                `json:"expectMinTier"`
		} `json:"cases"`
	}
	loadFixture(t, "track_match_cases.json", &suite)
	if len(suite.Cases) == 0 {
		t.Fatal("empty track_match_cases.json")
	}
	for _, entry := range matchers(t) {
		t.Run(entry.name, func(t *testing.T) {
			for _, tc := range suite.Cases {
				t.Run(tc.Name, func(t *testing.T) {
					got, ok := entry.m.MatchTrack(tc.Target, tc.Candidates)
					if tc.ExpectID == nil {
						if ok {
							t.Fatalf("expected no match, got %+v", got)
						}
						return
					}
					if !ok {
						t.Fatalf("expected match %q, got none", *tc.ExpectID)
					}
					if got.Track.ID != *tc.ExpectID {
						t.Fatalf("matched %q (score=%+v), want %q", got.Track.ID, got.Score, *tc.ExpectID)
					}
					if tc.ExpectMinTier > 0 && got.Score.Tier < tc.ExpectMinTier {
						t.Fatalf("matched %q with tier %d, want >= %d", got.Track.ID, got.Score.Tier, tc.ExpectMinTier)
					}
				})
			}
		})
	}
}

func TestConformanceAlbumMatchCases(t *testing.T) {
	var suite struct {
		AlbumTrackCases []struct {
			Name        string             `json:"name"`
			AlbumSim    float64            `json:"albumSim"`
			Target      trackmatch.Track   `json:"target"`
			AlbumTracks []trackmatch.Track `json:"albumTracks"`
			ExpectID    *string            `json:"expectId"`
		} `json:"albumTrackCases"`
		AlbumNameCases []struct {
			Name        string `json:"name"`
			Target      string `json:"target"`
			Candidate   string `json:"candidate"`
			ExpectMatch bool   `json:"expectMatch"`
		} `json:"albumNameCases"`
	}
	loadFixture(t, "album_match_cases.json", &suite)

	for _, entry := range matchers(t) {
		t.Run(entry.name, func(t *testing.T) {
			for _, tc := range suite.AlbumTrackCases {
				t.Run("track/"+tc.Name, func(t *testing.T) {
					tf := entry.m.BuildFingerprint(tc.Target)
					got := entry.m.MatchFromAlbumTracks(tf, tc.AlbumTracks, tc.AlbumSim, 3)
					if tc.ExpectID == nil {
						if len(got) != 0 {
							t.Fatalf("expected no match, got %+v", got)
						}
						return
					}
					if len(got) == 0 || got[0].Track.ID != *tc.ExpectID {
						t.Fatalf("got %+v, want %q", got, *tc.ExpectID)
					}
				})
			}
			for _, tc := range suite.AlbumNameCases {
				t.Run("name/"+tc.Name, func(t *testing.T) {
					ok, _, _ := entry.m.MatchAlbumNameSimilarity(tc.Target, tc.Candidate)
					if ok != tc.ExpectMatch {
						t.Fatalf("MatchAlbumNameSimilarity(%q, %q) = %v, want %v", tc.Target, tc.Candidate, ok, tc.ExpectMatch)
					}
				})
			}
		})
	}
}

func TestConformanceFallbackPhraseCases(t *testing.T) {
	var suite struct {
		Cases []struct {
			Title       string   `json:"title"`
			MustInclude []string `json:"mustInclude"`
		} `json:"cases"`
	}
	loadFixture(t, "fallback_phrase_cases.json", &suite)

	for _, entry := range matchers(t) {
		t.Run(entry.name, func(t *testing.T) {
			for _, tc := range suite.Cases {
				t.Run(tc.Title, func(t *testing.T) {
					got := entry.m.ExtractFallbackPhrases(tc.Title)
					for _, want := range tc.MustInclude {
						if !slices.Contains(got, want) {
							t.Fatalf("ExtractFallbackPhrases(%q) = %v, missing %q", tc.Title, got, want)
						}
					}
				})
			}
		})
	}
}

type mockProvider struct {
	trackSearches map[string][]trackmatch.Track
	albumSearches map[string][]trackmatch.Album
	albums        map[string]trackmatch.AlbumPage
	calls         int
	albumCalls    int
}

func (p *mockProvider) SearchTracks(query string) ([]trackmatch.Track, error) {
	p.calls++
	return p.trackSearches[query], nil
}

func (p *mockProvider) SearchAlbums(query string) ([]trackmatch.Album, error) {
	p.calls++
	p.albumCalls++
	return p.albumSearches[query], nil
}

func (p *mockProvider) GetAlbum(albumID string) (*trackmatch.AlbumPage, error) {
	p.calls++
	p.albumCalls++
	if page, ok := p.albums[albumID]; ok {
		return &page, nil
	}
	return nil, nil
}

type memAlbumCache map[string]trackmatch.CachedAlbum

func (c memAlbumCache) GetAlbum(key string) (trackmatch.CachedAlbum, bool) {
	v, ok := c[key]
	return v, ok
}

func (c memAlbumCache) PutAlbum(key string, val trackmatch.CachedAlbum) {
	c[key] = val
}

func TestConformanceRecallFunnelCases(t *testing.T) {
	var suite struct {
		Cases []struct {
			Name                 string                          `json:"name"`
			Target               trackmatch.Track                `json:"target"`
			MockTrackSearches    map[string][]trackmatch.Track   `json:"mockTrackSearches"`
			MockAlbumSearches    map[string][]trackmatch.Album   `json:"mockAlbumSearches"`
			MockAlbums           map[string]trackmatch.AlbumPage `json:"mockAlbums"`
			ExpectID             *string                         `json:"expectId"`
			ExpectMaxSearchCalls int                             `json:"expectMaxSearchCalls"`
		} `json:"cases"`
	}
	loadFixture(t, "recall_funnel_cases.json", &suite)

	for _, entry := range matchers(t) {
		t.Run(entry.name, func(t *testing.T) {
			for _, tc := range suite.Cases {
				t.Run(tc.Name, func(t *testing.T) {
					prov := &mockProvider{
						trackSearches: tc.MockTrackSearches,
						albumSearches: tc.MockAlbumSearches,
						albums:        tc.MockAlbums,
					}
					got, err := entry.m.Recall(prov, tc.Target, 3)
					if err != nil {
						t.Fatalf("Recall error: %v", err)
					}
					if tc.ExpectID == nil {
						if len(got) != 0 {
							t.Fatalf("expected no match, got %+v", got)
						}
						return
					}
					if len(got) == 0 || got[0].Track.ID != *tc.ExpectID {
						t.Fatalf("Recall got %+v, want %q", got, *tc.ExpectID)
					}
					if tc.ExpectMaxSearchCalls > 0 && prov.calls > tc.ExpectMaxSearchCalls {
						t.Fatalf("Recall made %d provider calls, want <= %d", prov.calls, tc.ExpectMaxSearchCalls)
					}
				})
			}
		})
	}
}

func TestRecallAlbumCacheReusesTracklistAcrossSongs(t *testing.T) {
	m := trackmatch.Default()
	cache := memAlbumCache{}
	prov := &mockProvider{
		trackSearches: map[string][]trackmatch.Track{},
		albumSearches: map[string][]trackmatch.Album{
			"City Lights Vol.2 azure.quartet": {
				{ID: "al-cl2", Name: "City Lights Vol.2", Artists: []string{"Azure.Quartet"}},
			},
		},
		albums: map[string]trackmatch.AlbumPage{
			"al-cl2": {
				Album: trackmatch.Album{ID: "al-cl2", Name: "City Lights Vol.2", Artists: []string{"Azure.Quartet"}},
				Tracks: []trackmatch.Track{
					{ID: "tr-1", Title: "Midnight Breeze", Artists: []string{"Azure.Quartet"}, Album: "City Lights Vol.2", DurationMs: 215000},
					{ID: "tr-2", Title: "Harbor Walk", Artists: []string{"Azure.Quartet"}, Album: "City Lights Vol.2", DurationMs: 198000},
				},
			},
		},
	}

	// First song on album performs album search + GetAlbum (2 album calls).
	got1, err := m.RecallWithOptions(prov, trackmatch.Track{
		Title: "Midnight Breeze ~月光小夜曲~", Artists: []string{"azure.quartet"}, Album: "City Lights Vol.2", DurationMs: 215000,
	}, trackmatch.RecallOptions{AlbumCache: cache})
	if err != nil || len(got1) == 0 || got1[0].Track.ID != "tr-1" {
		t.Fatalf("first track got (%+v, %v), want tr-1", got1, err)
	}
	firstAlbumCalls := prov.albumCalls
	if firstAlbumCalls == 0 {
		t.Fatal("expected Stage-2 album calls on first track")
	}

	// Second song on the same album reuses cached tracklist with ZERO extra album calls.
	got2, err := m.RecallWithOptions(prov, trackmatch.Track{
		Title: "Harbor Walk 港湾漫步", Artists: []string{"azure.quartet"}, Album: "City Lights Vol.2", DurationMs: 198000,
	}, trackmatch.RecallOptions{AlbumCache: cache})
	if err != nil || len(got2) == 0 || got2[0].Track.ID != "tr-2" {
		t.Fatalf("second track got (%+v, %v), want tr-2", got2, err)
	}
	if prov.albumCalls != firstAlbumCalls {
		t.Fatalf("expected 0 extra album calls on cache hit, got %d -> %d", firstAlbumCalls, prov.albumCalls)
	}
}

func TestMatchSingleArtistName(t *testing.T) {
	m := trackmatch.Default()
	if !m.MatchSingleArtistName("ミライ", "Mirai") {
		t.Fatal("expected kana <-> romaji artist match")
	}
	if !m.MatchSingleArtistName("Tanaka Kenji", "Kenji Tanaka") {
		t.Fatal("expected reversed name order match")
	}
	if m.MatchSingleArtistName("林屿", "林屿 / 苏晴") {
		t.Fatal("expected single artist not to match multi-artist collaboration")
	}
}

func TestRecordingDecisionFixtures(t *testing.T) {
	var suite replay.Suite
	loadFixture(t, "recording_decisions.json", &suite)
	if len(suite.Cases) == 0 {
		t.Fatal("empty decisions")
	}
	for _, entry := range matchers(t) {
		for _, tc := range suite.Cases {
			t.Run(entry.name+"/"+tc.Name, func(t *testing.T) {
				got, err := replay.Run(entry.m, tc)
				if err != nil {
					t.Fatal(err)
				}
				if got.Auto != tc.ExpectAuto || got.Write != tc.ExpectWrite {
					t.Errorf("got %+v, expected playback=%q write=%q", got, tc.ExpectAuto, tc.ExpectWrite)
				}
			})
		}
	}
}
