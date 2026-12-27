// Package trackmatch is the standalone Go reference implementation of the
// music-track-match specification (SPEC.md). It loads its lookup tables and
// default thresholds directly from the repository's shared data/*.json files
// and is verified against the language-agnostic testdata/*.json suite.
package trackmatch

import "time"

// Track is the platform-agnostic input metadata for a single song.
type Track struct {
	ID          string   `json:"id"`
	Title       string   `json:"title"`
	Artists     []string `json:"artists"`
	Album       string   `json:"album"`
	DurationMs  int      `json:"durationMs"`
	TrackNo     int      `json:"trackNo"`
	Year        int      `json:"year"`
	Unavailable bool     `json:"unavailable"`
}

// Duration returns the track duration as a time.Duration.
func (t Track) Duration() time.Duration {
	if t.DurationMs <= 0 {
		return 0
	}
	return time.Duration(t.DurationMs) * time.Millisecond
}

// Album is the platform-agnostic metadata for an album search candidate.
type Album struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	Artists []string `json:"artists"`
	Year    int      `json:"year"`
	Count   int      `json:"count"`
}

// AlbumPage holds an album's metadata alongside its full tracklist.
type AlbumPage struct {
	Album  Album   `json:"album"`
	Tracks []Track `json:"tracks"`
}

// Fingerprint is a normalized, platform-agnostic identity snapshot of a Track.
type Fingerprint struct {
	CleanTitle  string
	TitleTokens []string
	TitleCore   []string
	TitleNums   []string
	Qualifiers  map[string]bool
	Artists     []string
	AlbumName   string
	Duration    time.Duration
	TrackNo     int
}

// Score captures the multi-field match confidence of a candidate against a
// target Fingerprint.
type Score struct {
	Tier        int // 3: artist hit, 2: album hit, 1: strict title + tight duration
	AlbumHit    bool
	Playable    bool
	ArtistRatio float64
	AlbumSim    float64
	TitleSim    float64
	Diff        time.Duration
}

// BetterThan reports whether a strictly outranks b under the specification's
// deterministic lexicographic ordering.
func (a Score) BetterThan(b Score) bool {
	if a.Tier != b.Tier {
		return a.Tier > b.Tier
	}
	if a.Playable != b.Playable {
		return a.Playable
	}
	if a.AlbumHit != b.AlbumHit {
		return a.AlbumHit
	}
	if a.ArtistRatio != b.ArtistRatio {
		return a.ArtistRatio > b.ArtistRatio
	}
	if a.AlbumSim != b.AlbumSim {
		return a.AlbumSim > b.AlbumSim
	}
	if a.TitleSim != b.TitleSim {
		return a.TitleSim > b.TitleSim
	}
	return a.Diff < b.Diff
}

// Candidate pairs a matched Track with its evaluated Score.
type Candidate struct {
	Track Track
	Score Score
}

// Provider abstracts a target music platform for the 3-stage recall funnel.
type Provider interface {
	SearchTracks(query string) ([]Track, error)
	SearchAlbums(query string) ([]Album, error)
	GetAlbum(albumID string) (*AlbumPage, error)
}
