package trackmatch

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// Tables holds all language-agnostic lookup tables and thresholds loaded from
// the repository's data/ directory.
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
		MaxMatchCandidates     int `json:"maxMatchCandidates"`
		MaxFallbackPhrases     int `json:"maxFallbackPhrases"`
		MinFallbackPhraseRunes int `json:"minFallbackPhraseRunes"`
	} `json:"recall"`
}

func sec(s float64) time.Duration {
	return time.Duration(s * float64(time.Second))
}

// LoadTables loads the 4 canonical JSON files from dataDir.
func LoadTables(dataDir string) (*Tables, error) {
	t := &Tables{
		CJKFold:          map[rune]rune{},
		KanaRomaji:       map[string][2]string{},
		HarmlessNoise:    map[string]bool{},
		CanonicalTags:    map[string]string{},
		StrictQualifiers: map[string]bool{},
	}

	// 1. cjk_fold.json
	var rawCJK map[string]string
	if err := readJSON(filepath.Join(dataDir, "cjk_fold.json"), &rawCJK); err != nil {
		return nil, err
	}
	for k, v := range rawCJK {
		kr, vr := []rune(k), []rune(v)
		if len(kr) == 1 && len(vr) == 1 {
			t.CJKFold[kr[0]] = vr[0]
		}
	}

	// 2. kana_romaji.json
	if err := readJSON(filepath.Join(dataDir, "kana_romaji.json"), &t.KanaRomaji); err != nil {
		return nil, err
	}

	// 3. version_qualifiers.json
	var vq struct {
		HarmlessNoiseTags  []string          `json:"harmlessNoiseTags"`
		CanonicalTags      map[string]string `json:"canonicalTags"`
		MultiWordPhrases   []MultiWordPhrase `json:"multiWordPhrases"`
		StrictQualifiers   []string          `json:"strictQualifiers"`
		CJKVersionSuffixes []string          `json:"cjkVersionSuffixes"`
	}
	if err := readJSON(filepath.Join(dataDir, "version_qualifiers.json"), &vq); err != nil {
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

	// 4. config_defaults.json
	if err := readJSON(filepath.Join(dataDir, "config_defaults.json"), &t.Config); err != nil {
		return nil, err
	}
	return t, nil
}

func readJSON(path string, dst any) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("read %s: %w", path, err)
	}
	if err := json.Unmarshal(b, dst); err != nil {
		return fmt.Errorf("parse %s: %w", path, err)
	}
	return nil
}

// Matcher executes all specification algorithms using a loaded Tables instance.
type Matcher struct {
	Tables *Tables
}

// NewMatcher constructs a Matcher backed by tables.
func NewMatcher(tables *Tables) *Matcher {
	return &Matcher{Tables: tables}
}
