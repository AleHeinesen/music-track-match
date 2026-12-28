// Package trackmatch is the standalone Go reference implementation of the
// music-track-match specification (SPEC.md). It loads its lookup tables and
// default thresholds directly from the repository's shared data/*.json files
// and is verified against the language-agnostic testdata/*.json suite.
package trackmatch

import "time"

// Track is the platform-agnostic input metadata for a single song.
type Track struct {
	ID            string   `json:"id"`
	Title         string   `json:"title"`
	Artists       []string `json:"artists"`
	Album         string   `json:"album"`
	DurationMs    int      `json:"durationMs"`
	TrackNo       int      `json:"trackNo"`
	Year          int      `json:"year"`
	Disc          int      `json:"disc,omitempty"`
	AlbumArtist   string   `json:"albumArtist,omitempty"`
	AlbumID       string   `json:"albumId,omitempty"`
	ISRC          string   `json:"isrc,omitempty"`
	ContentRating string   `json:"contentRating,omitempty"`
	Aliases       []string `json:"aliases,omitempty"`
	Unavailable   bool     `json:"unavailable"`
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
	CleanTitle                string
	TitleTokens               []string
	TitleCore                 []string
	TitleNums                 []string
	Qualifiers                map[string]bool
	Artists                   []string
	Guests                    []string
	AlbumName                 string
	Duration                  time.Duration
	TrackNo                   int
	Year, Disc                int
	AlbumArtist, ISRC, Rating string
	Edition                   string
	Aliases                   []string
	credits                   []credit
}

// Score captures the multi-field match confidence of a candidate against a
// target Fingerprint.
type Score struct {
	Tier                              int // 3: artist or recording-code hit, 2: album hit, 1: strict title + tight duration
	AlbumHit                          bool
	Playable                          bool
	ArtistRatio                       float64
	AlbumSim                          float64
	TitleSim                          float64
	Diff                              time.Duration
	DurationKnown                     bool
	Confident                         bool
	Ambiguous                         bool
	Value                             float64
	Margin                            float64
	Path                              string
	CoverageTarget, CoverageCandidate float64
	PrimaryHit                        bool
	ArtistKnown                       bool
	RecordingCode                     bool
}

// BetterThan reports whether a strictly outranks b under the specification's
// identity-first ordering. Availability breaks equal evidence only.
func (a Score) BetterThan(b Score) bool {
	if a.Confident != b.Confident {
		return a.Confident
	}
	if a.Value != b.Value {
		return a.Value > b.Value
	}
	if a.DurationKnown != b.DurationKnown {
		return a.DurationKnown
	}
	if a.Playable != b.Playable {
		return a.Playable
	}
	if a.Tier != b.Tier {
		return a.Tier > b.Tier
	}
	return a.Diff < b.Diff
}

// Candidate pairs a matched Track with its evaluated Score.
type Candidate struct {
	Query string
	Track Track
	Score Score
}

// Provider abstracts a target music platform for bounded retrieval.
type Provider interface {
	SearchTracks(query string) ([]Track, error)
	SearchAlbums(query string) ([]Album, error)
	GetAlbum(albumID string) (*AlbumPage, error)
}
