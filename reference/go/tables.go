package trackmatch

import (
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"sync"
	"time"
)

//go:embed embedded/*.json
var embeddedData embed.FS

// Tables holds all language-agnostic lookup tables and thresholds loaded from
// the repository's canonical JSON files (data/*.json).
type Tables struct {
	CJKFold          map[rune]rune
	KanaRomaji       map[string][2]string
	HarmlessNoise    map[string]bool
	CanonicalTags    map[string]string
	MultiWordPhrases []MultiWordPhrase
	StrictQualifiers map[string]bool
	CJKSuffixes      []string
	Config           Config
}

// MultiWordPhrase maps a consecutive multi-token sequence (e.g. ["off", "vocal"])
// to a canonical tag (e.g. "inst").
type MultiWordPhrase struct {
	Tokens    []string `json:"tokens"`
	Canonical string   `json:"canonical"`
}

// Config mirrors data/config_defaults.json.
type Config struct {
	Title struct {
		StrictDiceMin                       float64 `json:"strictDiceMin"`
		BracketCoreDiceMin                  float64 `json:"bracketCoreDiceMin"`
		BracketCoreScoreScale               float64 `json:"bracketCoreScoreScale"`
		StrictSubsetDiceMin                 float64 `json:"strictSubsetDiceMin"`
		StrictSubsetMinOverlapRunes         int     `json:"strictSubsetMinOverlapRunes"`
		RelaxedSubsetMinOverlapRunes        int     `json:"relaxedSubsetMinOverlapRunes"`
		RelaxedSubsetMinScore               float64 `json:"relaxedSubsetMinScore"`
		RelaxedBilateralArtistAlbumMinRunes int     `json:"relaxedBilateralArtistAlbumMinRunes"`
		RelaxedBilateralArtistAlbumMinRatio float64 `json:"relaxedBilateralArtistAlbumMinRatio"`
		RelaxedBilateralAlbumOnlyMinRunes   int     `json:"relaxedBilateralAlbumOnlyMinRunes"`
		RelaxedBilateralAlbumOnlyMinRatio   float64 `json:"relaxedBilateralAlbumOnlyMinRatio"`
		RelaxedBilateralArtistOnlyMinRunes  int     `json:"relaxedBilateralArtistOnlyMinRunes"`
		RelaxedBilateralArtistOnlyMinRatio  float64 `json:"relaxedBilateralArtistOnlyMinRatio"`
	} `json:"title"`
	Album struct {
		StrictDiceMin               float64 `json:"strictDiceMin"`
		BracketCoreDiceMin          float64 `json:"bracketCoreDiceMin"`
		StrictSubsetDiceMin         float64 `json:"strictSubsetDiceMin"`
		StrictSubsetMinOverlapRunes int     `json:"strictSubsetMinOverlapRunes"`
	} `json:"album"`
	Artist struct {
		TokenSetDiceMin float64 `json:"tokenSetDiceMin"`
	} `json:"artist"`
	DurationSeconds struct {
		StrictRelativeRatio                 float64 `json:"strictRelativeRatio"`
		StrictArtistAndAlbumMin             float64 `json:"strictArtistAndAlbumMin"`
		StrictArtistOrAlbumMin              float64 `json:"strictArtistOrAlbumMin"`
		Tier1Max                            float64 `json:"tier1Max"`
		RelaxedWithAlbumMax                 float64 `json:"relaxedWithAlbumMax"`
		RelaxedArtistOnlyMax                float64 `json:"relaxedArtistOnlyMax"`
		AlbumPureTranslationAmbiguityWindow float64 `json:"albumPureTranslationAmbiguityWindow"`
		AlbumPureTranslationMax             float64 `json:"albumPureTranslationMax"`
	} `json:"durationSeconds"`
	Recall struct {
		MaxProviderCalls       int `json:"maxProviderCalls"`
		MaxMatchCandidates     int `json:"maxMatchCandidates"`
		MaxFallbackPhrases     int `json:"maxFallbackPhrases"`
		MinFallbackPhraseRunes int `json:"minFallbackPhraseRunes"`
	} `json:"recall"`
}

func sec(s float64) time.Duration {
	return time.Duration(s * float64(time.Second))
}

var (
	defaultOnce    sync.Once
	defaultMatcher *Matcher
	defaultErr     error
)

// Default returns a ready-to-use, thread-safe Matcher initialized from the
// canonical JSON tables embedded inside this package. External Go projects can
// import this package and call trackmatch.Default() directly without shipping
// any external data files.
func Default() *Matcher {
	defaultOnce.Do(func() {
		sub, err := fs.Sub(embeddedData, "embedded")
		if err != nil {
			defaultErr = err
			return
		}
		tables, err := LoadTablesFromFS(sub)
		if err != nil {
			defaultErr = err
			return
		}
		defaultMatcher = NewMatcher(tables)
	})
	if defaultErr != nil {
		panic(fmt.Sprintf("trackmatch: failed to load embedded tables: %v", defaultErr))
	}
	return defaultMatcher
}

// LoadTables loads the 4 canonical JSON files from a directory on disk.
func LoadTables(dataDir string) (*Tables, error) {
	return LoadTablesFromFS(os.DirFS(dataDir))
}

// LoadTablesFromFS loads the 4 canonical JSON files from any fs.FS (such as an
// embed.FS or os.DirFS).
func LoadTablesFromFS(fsys fs.FS) (*Tables, error) {
	t := &Tables{
		CJKFold:          map[rune]rune{},
		KanaRomaji:       map[string][2]string{},
		HarmlessNoise:    map[string]bool{},
		CanonicalTags:    map[string]string{},
		StrictQualifiers: map[string]bool{},
	}

	var rawCJK map[string]string
	if err := readJSONFromFS(fsys, "cjk_fold.json", &rawCJK); err != nil {
		return nil, err
	}
	for k, v := range rawCJK {
		kr, vr := []rune(k), []rune(v)
		if len(kr) == 1 && len(vr) == 1 {
			t.CJKFold[kr[0]] = vr[0]
		}
	}

	if err := readJSONFromFS(fsys, "kana_romaji.json", &t.KanaRomaji); err != nil {
		return nil, err
	}

	var vq struct {
		HarmlessNoiseTags  []string          `json:"harmlessNoiseTags"`
		CanonicalTags      map[string]string `json:"canonicalTags"`
		MultiWordPhrases   []MultiWordPhrase `json:"multiWordPhrases"`
		StrictQualifiers   []string          `json:"strictQualifiers"`
		CJKVersionSuffixes []string          `json:"cjkVersionSuffixes"`
	}
	if err := readJSONFromFS(fsys, "version_qualifiers.json", &vq); err != nil {
		return nil, err
	}
	for _, s := range vq.HarmlessNoiseTags {
		t.HarmlessNoise[s] = true
	}
	t.CanonicalTags = vq.CanonicalTags
	t.MultiWordPhrases = vq.MultiWordPhrases
	for _, s := range vq.StrictQualifiers {
		t.StrictQualifiers[s] = true
	}
	t.CJKSuffixes = vq.CJKVersionSuffixes

	if err := readJSONFromFS(fsys, "config_defaults.json", &t.Config); err != nil {
		return nil, err
	}
	return t, nil
}

func readJSONFromFS(fsys fs.FS, name string, dst any) error {
	b, err := fs.ReadFile(fsys, name)
	if err != nil {
		return fmt.Errorf("read %s: %w", name, err)
	}
	if err := json.Unmarshal(b, dst); err != nil {
		return fmt.Errorf("parse %s: %w", name, err)
	}
	return nil
}

// Matcher executes all specification algorithms using a loaded Tables instance.
// A Matcher is safe for concurrent use by multiple goroutines once constructed.
type Matcher struct {
	Tables  *Tables
	phrases map[string][]MultiWordPhrase
}

// NewMatcher constructs a Matcher backed by custom tables.
func NewMatcher(tables *Tables) *Matcher {
	m := &Matcher{Tables: tables, phrases: map[string][]MultiWordPhrase{}}
	for _, p := range tables.MultiWordPhrases {
		if len(p.Tokens) > 0 {
			w := p.Tokens[0]
			m.phrases[w] = append(m.phrases[w], p)
		}
	}
	return m
}
