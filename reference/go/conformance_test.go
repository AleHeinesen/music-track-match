package trackmatch_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"

	trackmatch "github.com/AleHeinesen/music-track-match/reference/go"
)

func loadMatcher(t *testing.T) *trackmatch.Matcher {
	t.Helper()
	tables, err := trackmatch.LoadTables(filepath.Join("..", "..", "data"))
	if err != nil {
		t.Fatalf("LoadTables: %v", err)
	}
	return trackmatch.NewMatcher(tables)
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

func TestConformanceTrackMatchCases(t *testing.T) {
	m := loadMatcher(t)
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
	for _, tc := range suite.Cases {
		t.Run(tc.Name, func(t *testing.T) {
			got := m.RankCandidates(tc.Target, tc.Candidates, 1)
			if tc.ExpectID == nil {
				if len(got) != 0 {
					t.Fatalf("expected no match, got %+v", got[0])
				}
				return
			}
			if len(got) == 0 {
				t.Fatalf("expected match %q, got none", *tc.ExpectID)
			}
			if got[0].Track.ID != *tc.ExpectID {
				t.Fatalf("matched %q (score=%+v), want %q", got[0].Track.ID, got[0].Score, *tc.ExpectID)
			}
			if tc.ExpectMinTier > 0 && got[0].Score.Tier < tc.ExpectMinTier {
				t.Fatalf("matched %q with tier %d, want >= %d", got[0].Track.ID, got[0].Score.Tier, tc.ExpectMinTier)
			}
		})
	}
}

func TestConformanceAlbumMatchCases(t *testing.T) {
	m := loadMatcher(t)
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

	for _, tc := range suite.AlbumTrackCases {
		t.Run("track/"+tc.Name, func(t *testing.T) {
			tf := m.BuildFingerprint(tc.Target)
			got := m.MatchFromAlbumTracks(tf, tc.AlbumTracks, tc.AlbumSim, 3)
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
			ok, _, _ := m.MatchAlbumNameSimilarity(tc.Target, tc.Candidate)
			if ok != tc.ExpectMatch {
				t.Fatalf("MatchAlbumNameSimilarity(%q, %q) = %v, want %v", tc.Target, tc.Candidate, ok, tc.ExpectMatch)
			}
		})
	}
}

func TestConformanceFallbackPhraseCases(t *testing.T) {
	m := loadMatcher(t)
	var suite struct {
		Cases []struct {
			Title       string   `json:"title"`
			MustInclude []string `json:"mustInclude"`
		} `json:"cases"`
	}
	loadFixture(t, "fallback_phrase_cases.json", &suite)

	for _, tc := range suite.Cases {
		t.Run(tc.Title, func(t *testing.T) {
			got := m.ExtractFallbackPhrases(tc.Title)
			for _, want := range tc.MustInclude {
				if !slices.Contains(got, want) {
					t.Fatalf("ExtractFallbackPhrases(%q) = %v, missing %q", tc.Title, got, want)
				}
			}
		})
	}
}

type mockProvider struct {
	trackSearches map[string][]trackmatch.Track
	albumSearches map[string][]trackmatch.Album
	albums        map[string]trackmatch.AlbumPage
	calls         int
}

func (p *mockProvider) SearchTracks(query string) ([]trackmatch.Track, error) {
	p.calls++
	return p.trackSearches[query], nil
}

func (p *mockProvider) SearchAlbums(query string) ([]trackmatch.Album, error) {
	p.calls++
	return p.albumSearches[query], nil
}

func (p *mockProvider) GetAlbum(albumID string) (*trackmatch.AlbumPage, error) {
	p.calls++
	if page, ok := p.albums[albumID]; ok {
		return &page, nil
	}
	return nil, nil
}

func TestConformanceRecallFunnelCases(t *testing.T) {
	m := loadMatcher(t)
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

	for _, tc := range suite.Cases {
		t.Run(tc.Name, func(t *testing.T) {
			prov := &mockProvider{
				trackSearches: tc.MockTrackSearches,
				albumSearches: tc.MockAlbumSearches,
				albums:        tc.MockAlbums,
			}
			got, err := m.Recall(prov, tc.Target, 3)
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
}
