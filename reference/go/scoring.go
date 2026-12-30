package trackmatch

import (
	"math"
	"slices"
	"strings"
	"time"
)

// BuildFingerprint normalizes the identity fields once per target.
func (m *Matcher) BuildFingerprint(t Track) Fingerprint {
	return m.fingerprint(t, nil)
}

func (m *Matcher) fingerprint(t Track, known *Fingerprint) Fingerprint {
	f := m.parseTitle(m.StripArtistPrefix(t.Title, t.Artists))
	f.Artists = t.Artists
	if len(f.Guests) > 0 {
		f.Artists = append(slices.Clone(t.Artists), f.Guests...)
	}
	if known != nil && slices.Equal(known.Artists, f.Artists) {
		f.credits = known.credits
	} else {
		f.credits = m.credits(f.Artists, false)
	}
	f.AlbumName = strings.TrimSpace(t.Album)
	f.AlbumArtist = t.AlbumArtist
	f.Duration = t.Duration()
	f.Year = t.Year
	f.TrackNo = t.TrackNo
	f.Disc = t.Disc
	f.ISRC = normalizeCode(t.ISRC)
	if f.Rating == "" {
		f.Rating = strings.ToLower(t.ContentRating)
	}
	f.Aliases = t.Aliases
	return f
}

func (m *Matcher) aliasMatch(a, b Fingerprint) bool {
	for _, name := range a.Aliases[:min(len(a.Aliases), 8)] {
		v := m.parseAlias(name)
		if len(v.TitleTokens) > 0 && slices.Equal(v.TitleTokens, b.TitleTokens) && compatible(v, b) {
			return true
		}
	}
	return false
}

func genericAlbum(name string) bool {
	switch name {
	case "", "unknown", "unknownalbum", "未知专辑", "未知專輯", "未知唱片", "greatesthits", "bestof", "single", "合集", "合辑", "合輯", "精选集", "精選集":
		return true
	}
	return false
}

// CompareFingerprints evaluates identity independently of stream availability.
func (m *Matcher) CompareFingerprints(a Fingerprint, c Track, verifiedAlbumSim float64) (Score, bool) {
	if c.ID == "" || len(a.TitleTokens) == 0 {
		return Score{}, false
	}
	b := m.fingerprint(c, &a)
	if len(b.TitleTokens) == 0 {
		return Score{}, false
	}
	attributed := !compatible(a, b)
	if attributed {
		if !m.samePerformance(a, b) {
			return Score{}, false
		}
		a.Qualifiers, b.Qualifiers = nil, nil
		a.Edition, b.Edition = "", ""
	}
	s := Score{Playable: !c.Unavailable, Path: "title", ArtistKnown: len(a.credits) > 0 && len(b.credits) > 0}
	if a.ISRC != "" && b.ISRC != "" {
		if a.ISRC != b.ISRC {
			return Score{}, false
		}
		s.RecordingCode = true
	}
	if len(a.credits) > 0 && slices.Equal(a.Artists, b.Artists) {
		s.PrimaryHit = true
		s.ArtistRatio = 1
	} else {
		s.PrimaryHit, s.ArtistRatio = m.artistEvidence(a.Artists, b.Artists, a.credits, b.credits)
	}
	artist := s.ArtistRatio > 0
	s.AlbumSim = verifiedAlbumSim
	if a.AlbumName != "" && b.AlbumName != "" {
		if a.AlbumName == b.AlbumName {
			s.AlbumSim = 1
		} else if ok, v, _ := m.MatchAlbumNameSimilarity(a.AlbumName, b.AlbumName); ok {
			s.AlbumSim = max(s.AlbumSim, v)
		} else {
			s.AlbumSim = 0
		}
	}
	independent := s.AlbumSim > 0
	if independent {
		name := m.NormMatchText(a.AlbumName)
		if genericAlbum(name) || name == m.NormMatchText(a.CleanTitle) || name == m.NormMatchText(b.CleanTitle) {
			independent = false
		}
	}
	s.AlbumHit = independent
	s.DurationKnown = a.Duration > 0 && b.Duration > 0
	if s.DurationKnown {
		s.Diff = (a.Duration - b.Duration).Abs()
		if s.Diff > min(20*time.Second, m.allowedDurationDiff(min(a.Duration, b.Duration), artist || s.RecordingCode, independent)) {
			return Score{}, false
		}
	}
	strict, sim, n := m.strictBody(a, b)
	s.TitleSim = sim
	o := m.overlap(a.TitleTokens, b.TitleTokens)
	s.CoverageTarget = o.left
	s.CoverageCandidate = o.right
	joined, aliasConflict := m.joinedAlias(a, b)
	if joined && !s.RecordingCode {
		s.TitleSim = .96
		s.Path = "title-alias"
	} else if !strict {
		dcfg := m.Tables.Config.DurationSeconds
		maxDiff := sec(dcfg.RelaxedArtistOnlyMax)
		if independent {
			maxDiff = sec(dcfg.RelaxedWithAlbumMax)
		}
		switch {
		case s.RecordingCode:
			s.TitleSim = .85
			s.Path = "isrc"
		case m.aliasMatch(a, b) || m.aliasMatch(b, a):
			s.TitleSim = .96
			s.Path = "alias"
		case (artist || independent) && s.DurationKnown && s.Diff <= maxDiff:
			val, ok := m.blockScore(a.TitleTokens, b.TitleTokens, artist, independent)
			if !ok {
				return Score{}, false
			}
			s.Path = "blocks"
			s.TitleSim = val
		default:
			return Score{}, false
		}
	}
	switch {
	case artist || s.RecordingCode:
		s.Tier = 3
	case independent && (s.DurationKnown || !s.ArtistKnown):
		s.Tier = 2
	case strict && s.DurationKnown && s.Diff <= sec(m.Tables.Config.DurationSeconds.Tier1Max) && n >= m.Tables.Config.Title.StrictSubsetMinOverlapRunes:
		s.Tier = 1
	default:
		return Score{}, false
	}
	// Confidence is a decision rule, not a calibrated probability.
	titleStrong := s.TitleSim >= .90 || o.pairs > 0 &&
		(max(o.left, o.right) == 1 && min(o.left, o.right) >= .25 || independent && min(o.left, o.right) >= .60)
	// Moving a whole prefix preserves the cyclic order of every token.
	// Scrambling separate words or discarding a long subtitle needs review.
	if s.Path == "title" && s.TitleSim < 1 {
		if o.dice == 1 && !rotation(a.TitleTokens, b.TitleTokens) {
			titleStrong = false
		}
		if s.TitleSim != .98 && min(o.left, o.right) < .45 {
			titleStrong = false
		}
	}
	aligned := artist && s.PrimaryHit && s.ArtistRatio >= .8
	position := a.TrackNo > 0 && b.TrackNo > 0 && a.TrackNo == b.TrackNo
	conflict := independent && (a.Disc > 0 && b.Disc > 0 && a.Disc != b.Disc || a.TrackNo > 0 && b.TrackNo > 0 && !position)
	timing := s.DurationKnown && s.Diff <= max(2*time.Second, min(5*time.Second, min(a.Duration, b.Duration)/100))
	s.Confident = s.RecordingCode || titleStrong && aligned && !conflict && (timing || !s.DurationKnown && independent && position)
	if attributed {
		s.Path = "attribution"
	} else if joined && !s.RecordingCode {
		s.Confident = s.Confident && s.ArtistRatio == 1 && s.DurationKnown && s.Diff <= 2*time.Second
	} else if !s.Confident && titleStrong && artist && !conflict && s.DurationKnown && s.Diff <= time.Second && m.complementaryCredits(a, b) {
		s.Path = "partial-credits"
		s.Confident = true
	}
	// A localized credit (e.g. a vocalist vs. a circle) may be offered when
	// both the recording title and an independent album are exact.
	if !artist && independent && s.AlbumSim == 1 && s.TitleSim == 1 && n >= 6 && len(a.credits) == 1 && len(b.credits) == 1 && s.DurationKnown && s.Diff <= time.Second &&
		translated(strings.Join(a.Artists, ""), strings.Join(b.Artists, "")) && s.ArtistKnown && !conflict {
		s.Path = "localized"
		s.Confident = true
	}
	if s.RecordingCode && s.ArtistKnown && s.ArtistRatio == 0 && s.TitleSim < .90 {
		s.Confident = false
	}
	if (aliasConflict || a.Edition != b.Edition || a.Rating != b.Rating) && !s.RecordingCode {
		s.Confident = false
	}
	s.Value = 50*s.TitleSim + 30*s.ArtistRatio
	if strings.EqualFold(a.CleanTitle, b.CleanTitle) {
		s.Value += 3
	}
	if s.PrimaryHit {
		s.Value += 3
	}
	if independent {
		s.Value += 7 * s.AlbumSim
		if position {
			s.Value += 3
		}
		if conflict {
			s.Value -= 7
		}
		if a.AlbumArtist != "" && b.AlbumArtist != "" && m.MatchSingleArtistName(a.AlbumArtist, b.AlbumArtist) {
			s.Value += 2
		}
	}
	if a.Year > 0 && b.Year > 0 {
		if a.Year == b.Year {
			s.Value += 1
		} else {
			s.Value -= 1
		}
	}
	if s.DurationKnown {
		s.Value += 10 - math.Min(10, s.Diff.Seconds())
	}
	if s.RecordingCode {
		s.Value += 40
		s.Path = "isrc"
	}
	return s, true
}

// MatchTitleSimilarity includes the same structural and edition checks as
// full ranking; it does not infer identity from album or timing.
func (m *Matcher) MatchTitleSimilarity(a string, aa []string, b string, bb []string) (bool, float64, int) {
	return m.strictBody(m.BuildFingerprint(Track{Title: a, Artists: aa}), m.BuildFingerprint(Track{Title: b, Artists: bb}))
}

// SafeForWrite requires independent support before changing a playlist.
func (s Score) SafeForWrite() bool {
	if !s.Confident || s.Ambiguous {
		return false
	}
	if s.RecordingCode {
		return true
	}
	if s.Path == "title-alias" && !s.AlbumHit {
		return false
	}
	if s.Path == "attribution" || s.Path == "partial-credits" {
		return false
	}
	return s.ArtistRatio == 1 && s.TitleSim >= .90 && s.DurationKnown && s.Diff <= 2*time.Second
}

func sameRecording(a, b Candidate, code string) bool {
	if code != "" {
		if other := normalizeCode(b.Track.ISRC); other != "" {
			return code == other
		}
	}
	if a.Track.ContentRating != b.Track.ContentRating || a.Track.Disc > 0 && b.Track.Disc > 0 && a.Track.Disc != b.Track.Disc && a.Track.Album == b.Track.Album {
		return false
	}
	return a.Score.ArtistRatio == 1 && b.Score.ArtistRatio == 1 &&
		strings.EqualFold(a.Track.Title, b.Track.Title) && a.Score.DurationKnown && b.Score.DurationKnown &&
		(a.Track.Duration()-b.Track.Duration()).Abs() <= 2*time.Second
}

func rotation(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if slices.Equal(a[i:], b[:len(b)-i]) && slices.Equal(a[:i], b[len(b)-i:]) {
			return true
		}
	}
	return false
}
