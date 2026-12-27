package trackmatch

import (
	"cmp"
	"slices"
	"strings"
	"time"
	"unicode"
)

// BuildFingerprint extracts the normalized identity fingerprint of t.
func (m *Matcher) BuildFingerprint(t Track) Fingerprint {
	clean := m.StripArtistPrefix(t.Title, t.Artists)
	full := m.SubstantiveTokens(clean)
	core := m.SubstantiveTokens(StripBracketed(clean))
	return Fingerprint{
		CleanTitle:  clean,
		TitleTokens: full,
		TitleCore:   core,
		TitleNums:   numericTokens(full),
		Qualifiers:  m.extractQualifiers(full),
		Artists:     t.Artists,
		AlbumName:   strings.TrimSpace(t.Album),
		Duration:    t.Duration(),
		TrackNo:     t.TrackNo,
	}
}

// LongestCommonTokenBlock computes the longest contiguous shared token span
// between two normalized token lists (plagiarism-style core-block overlap).
func (m *Matcher) LongestCommonTokenBlock(a, b []string) (blockTokens, blockRunes, minSideRunes int) {
	if len(a) == 0 || len(b) == 0 {
		return 0, 0, 0
	}
	weightA, weightB := 0, 0
	for _, tok := range a {
		weightA += len([]rune(tok))
	}
	for _, tok := range b {
		weightB += len([]rune(tok))
	}
	minSideRunes = min(weightA, weightB)

	prevTok := make([]int, len(b)+1)
	prevRunes := make([]int, len(b)+1)
	curTok := make([]int, len(b)+1)
	curRunes := make([]int, len(b)+1)

	for i := 0; i < len(a); i++ {
		for j := 0; j < len(b); j++ {
			if m.tokensEquivalent(a[i], b[j]) {
				tLen := prevTok[j] + 1
				rLen := prevRunes[j] + tokenOverlapWeight(a[i], b[j])
				curTok[j+1] = tLen
				curRunes[j+1] = rLen
				if rLen > blockRunes || (rLen == blockRunes && tLen > blockTokens) {
					blockRunes = rLen
					blockTokens = tLen
				}
			} else {
				curTok[j+1] = 0
				curRunes[j+1] = 0
			}
		}
		prevTok, curTok = curTok, prevTok
		prevRunes, curRunes = curRunes, prevRunes
		clear(curTok)
		clear(curRunes)
	}
	return blockTokens, blockRunes, minSideRunes
}

func (m *Matcher) allowedDurationDiff(targetDur time.Duration, artistHit, albumHit bool) time.Duration {
	dcfg := m.Tables.Config.DurationSeconds
	rel := time.Duration(float64(targetDur) * dcfg.StrictRelativeRatio)
	switch {
	case artistHit && albumHit:
		return max(sec(dcfg.StrictArtistAndAlbumMin), rel)
	case artistHit || albumHit:
		return max(sec(dcfg.StrictArtistOrAlbumMin), rel)
	default:
		return sec(dcfg.Tier1Max)
	}
}

// CompareFingerprints evaluates candidate c against target fingerprint tf using
// hard rejection gates followed by multi-field similarity scoring.
func (m *Matcher) CompareFingerprints(tf Fingerprint, c Track, verifiedAlbumSim float64) (Score, bool) {
	if c.ID == "" || len(tf.TitleTokens) == 0 {
		return Score{}, false
	}
	cf := m.BuildFingerprint(c)
	if len(cf.TitleTokens) == 0 {
		return Score{}, false
	}

	// Gate 1: strict version qualifier isolation.
	if !qualifiersCompatible(tf.Qualifiers, cf.Qualifiers) {
		return Score{}, false
	}
	// Gate 2: numeric sequence conflict rejection.
	if titleNumbersConflict(tf.TitleNums, cf.TitleNums) {
		return Score{}, false
	}

	artistHit := len(tf.Artists) == 0
	artistRatio := 0.0
	if !artistHit {
		artistHit, artistRatio = m.MatchArtistSets(tf.Artists, cf.Artists)
	}

	albumHit := verifiedAlbumSim > 0
	albumSim := verifiedAlbumSim
	if tf.AlbumName != "" && cf.AlbumName != "" {
		if ok, sim, _ := m.MatchAlbumNameSimilarity(tf.AlbumName, cf.AlbumName); ok {
			albumHit = true
			albumSim = max(albumSim, sim)
		}
	}

	var diff time.Duration
	bothDur := tf.Duration > 0 && cf.Duration > 0
	if bothDur {
		diff = tf.Duration - cf.Duration
		if diff < 0 {
			diff = -diff
		}
	}

	titleOK, titleSim, titleRunes := m.scoreStrictTitle(tf, cf)
	relaxedTitle := false
	if !titleOK {
		titleOK, titleSim, titleRunes = m.scoreRelaxedTitle(tf, cf, artistHit, albumHit, bothDur, diff)
		relaxedTitle = titleOK
	}
	if !titleOK {
		return Score{}, false
	}

	// Gate 3: duration alignment.
	if bothDur && !relaxedTitle && diff > m.allowedDurationDiff(tf.Duration, artistHit, albumHit) {
		return Score{}, false
	}

	tier := 0
	switch {
	case artistHit:
		tier = 3
	case albumHit:
		tier = 2
	case !relaxedTitle && bothDur && diff <= sec(m.Tables.Config.DurationSeconds.Tier1Max) && titleRunes >= m.Tables.Config.Title.StrictSubsetMinOverlapRunes:
		tier = 1
	default:
		return Score{}, false
	}

	if albumHit && tf.TrackNo > 0 && cf.TrackNo > 0 && tf.TrackNo == cf.TrackNo {
		albumSim = min(1.0, albumSim+0.05)
	}

	return Score{
		Tier:        tier,
		AlbumHit:    albumHit,
		Playable:    !c.Unavailable,
		ArtistRatio: artistRatio,
		AlbumSim:    albumSim,
		TitleSim:    titleSim,
		Diff:        diff,
	}, true
}

// MatchTitleSimilarity scores whether two track titles refer to the same
// recording under strict token-set / bracket-core similarity while enforcing
// strict version qualifier compatibility.
func (m *Matcher) MatchTitleSimilarity(targetTitle string, targetArtists []string, candTitle string, candArtists []string) (bool, float64, int) {
	tf := m.BuildFingerprint(Track{Title: targetTitle, Artists: targetArtists})
	cf := m.BuildFingerprint(Track{Title: candTitle, Artists: candArtists})
	if len(tf.TitleTokens) == 0 || len(cf.TitleTokens) == 0 {
		return false, 0, 0
	}
	if !qualifiersCompatible(tf.Qualifiers, cf.Qualifiers) {
		return false, 0, 0
	}
	return m.scoreStrictTitle(tf, cf)
}

func (m *Matcher) scoreStrictTitle(tf, cf Fingerprint) (bool, float64, int) {
	cfg := m.Tables.Config.Title
	dice, containment, overlap := m.tokenSetSimilarity(tf.TitleTokens, cf.TitleTokens)
	if dice >= cfg.StrictDiceMin {
		return true, dice, overlap
	}
	if len(tf.TitleCore) > 0 && len(cf.TitleCore) > 0 {
		coreDice, _, coreOverlap := m.tokenSetSimilarity(tf.TitleCore, cf.TitleCore)
		if coreDice >= cfg.BracketCoreDiceMin {
			return true, max(dice, coreDice*cfg.BracketCoreScoreScale), coreOverlap
		}
	}
	if containment >= 1.0 && dice >= cfg.StrictSubsetDiceMin && overlap >= cfg.StrictSubsetMinOverlapRunes {
		return true, dice, overlap
	}
	return false, 0, 0
}

func (m *Matcher) scoreRelaxedTitle(tf, cf Fingerprint, artistHit, albumHit, bothDur bool, diff time.Duration) (bool, float64, int) {
	if (!artistHit && !albumHit) || !bothDur {
		return false, 0, 0
	}
	dcfg := m.Tables.Config.DurationSeconds
	maxDiff := sec(dcfg.RelaxedWithAlbumMax)
	if !albumHit {
		maxDiff = sec(dcfg.RelaxedArtistOnlyMax)
	}
	if diff > maxDiff {
		return false, 0, 0
	}

	tcfg := m.Tables.Config.Title
	dice, containment, overlap := m.tokenSetSimilarity(tf.TitleTokens, cf.TitleTokens)
	if containment >= 1.0 && overlap >= tcfg.RelaxedSubsetMinOverlapRunes {
		return true, max(dice, tcfg.RelaxedSubsetMinScore), overlap
	}

	_, blockRunes, minSideRunes := m.LongestCommonTokenBlock(tf.TitleTokens, cf.TitleTokens)
	if blockRunes == 0 || minSideRunes == 0 {
		return false, 0, 0
	}
	blockRatio := float64(blockRunes) / float64(minSideRunes)
	switch {
	case artistHit && albumHit:
		if blockRunes >= tcfg.RelaxedBilateralArtistAlbumMinRunes && blockRatio >= tcfg.RelaxedBilateralArtistAlbumMinRatio {
			return true, max(dice, min(0.84, 0.55+0.30*blockRatio)), blockRunes
		}
	case albumHit:
		if blockRunes >= tcfg.RelaxedBilateralAlbumOnlyMinRunes && blockRatio >= tcfg.RelaxedBilateralAlbumOnlyMinRatio {
			return true, max(dice, min(0.82, 0.50+0.30*blockRatio)), blockRunes
		}
	case artistHit:
		if blockRunes >= tcfg.RelaxedBilateralArtistOnlyMinRunes && blockRatio >= tcfg.RelaxedBilateralArtistOnlyMinRatio {
			return true, max(dice, min(0.80, 0.50+0.28*blockRatio)), blockRunes
		}
	}
	return false, 0, 0
}

// MatchTrack returns the highest-confidence matching candidate for target, or
// (Candidate{}, false) when no candidate passes all hard gates.
func (m *Matcher) MatchTrack(target Track, candidates []Track) (Candidate, bool) {
	ranked := m.RankCandidates(target, candidates, 1)
	if len(ranked) == 0 {
		return Candidate{}, false
	}
	return ranked[0], true
}

// RankCandidates scores, filters, and sorts candidates against target.
func (m *Matcher) RankCandidates(target Track, candidates []Track, limit int) []Candidate {
	if strings.TrimSpace(target.Title) == "" {
		return nil
	}
	return m.rankCandidatesWithFP(m.BuildFingerprint(target), candidates, 0, limit)
}

func (m *Matcher) rankCandidatesWithFP(tf Fingerprint, candidates []Track, verifiedAlbumSim float64, limit int) []Candidate {
	if len(tf.TitleTokens) == 0 {
		return nil
	}
	byID := map[string]Candidate{}
	for _, c := range candidates {
		if sc, ok := m.CompareFingerprints(tf, c, verifiedAlbumSim); ok {
			if prev, exists := byID[c.ID]; !exists || sc.BetterThan(prev.Score) {
				byID[c.ID] = Candidate{Track: c, Score: sc}
			}
		}
	}
	return sortAndCap(byID, limit)
}

func sortAndCap(byID map[string]Candidate, limit int) []Candidate {
	out := make([]Candidate, 0, len(byID))
	for _, rc := range byID {
		out = append(out, rc)
	}
	slices.SortFunc(out, func(a, b Candidate) int {
		if a.Score.BetterThan(b.Score) {
			return -1
		}
		if b.Score.BetterThan(a.Score) {
			return 1
		}
		return cmp.Compare(a.Track.ID, b.Track.ID)
	})
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out
}

// MatchFromAlbumTracks matches target fingerprint tf against the tracklist of a
// verified matching album, including the pure-translation unique-duration
// fallback with strict qualifier and ambiguity guards.
func (m *Matcher) MatchFromAlbumTracks(tf Fingerprint, albumTracks []Track, albumSim float64, limit int) []Candidate {
	if len(albumTracks) == 0 {
		return nil
	}
	if albumSim <= 0 {
		albumSim = 0.90
	}
	if hits := m.rankCandidatesWithFP(tf, albumTracks, albumSim, limit); len(hits) > 0 {
		return hits
	}

	if tf.Duration <= 0 {
		return nil
	}
	dcfg := m.Tables.Config.DurationSeconds
	ambigWin := sec(dcfg.AlbumPureTranslationAmbiguityWindow)
	maxDiff := sec(dcfg.AlbumPureTranslationMax)

	var closeHits []Track
	var bestTrack *Track
	bestDiff := ambigWin + time.Second
	for i := range albumTracks {
		c := albumTracks[i]
		if c.ID == "" || c.Duration() <= 0 {
			continue
		}
		cf := m.BuildFingerprint(c)
		if !qualifiersCompatible(tf.Qualifiers, cf.Qualifiers) {
			continue
		}
		if titleNumbersConflict(tf.TitleNums, cf.TitleNums) {
			continue
		}
		diff := tf.Duration - c.Duration()
		if diff < 0 {
			diff = -diff
		}
		if diff <= ambigWin {
			closeHits = append(closeHits, c)
			if diff < bestDiff {
				bestDiff = diff
				cp := c
				bestTrack = &cp
			}
		}
	}
	if len(closeHits) != 1 || bestTrack == nil || bestDiff > maxDiff {
		return nil
	}
	if tf.TrackNo > 0 && bestTrack.TrackNo > 0 && tf.TrackNo != bestTrack.TrackNo {
		return nil
	}
	artistHit := len(tf.Artists) == 0
	artistRatio := 0.0
	if !artistHit {
		artistHit, artistRatio = m.MatchArtistSets(tf.Artists, bestTrack.Artists)
	}
	tier := 2
	if artistHit {
		tier = 3
	}
	return []Candidate{{
		Track: *bestTrack,
		Score: Score{
			Tier:        tier,
			AlbumHit:    true,
			Playable:    !bestTrack.Unavailable,
			ArtistRatio: artistRatio,
			AlbumSim:    albumSim,
			TitleSim:    0.40,
			Diff:        bestDiff,
		},
	}}
}

// ExtractFallbackPhrases derives format-agnostic core search phrases (bracket
// core, contiguous script runs, and multi-word edge phrases) without hardcoding
// any subtitle delimiter.
func (m *Matcher) ExtractFallbackPhrases(cleanTitle string) []string {
	cleanTitle = strings.Join(strings.Fields(strings.TrimSpace(cleanTitle)), " ")
	if cleanTitle == "" {
		return nil
	}
	minRunes := m.Tables.Config.Recall.MinFallbackPhraseRunes
	maxPhrases := m.Tables.Config.Recall.MaxFallbackPhrases

	var out []string
	seen := map[string]bool{strings.ToLower(cleanTitle): true}
	add := func(p string) {
		p = strings.Join(strings.Fields(strings.TrimSpace(p)), " ")
		if p == "" {
			return
		}
		substantiveRunes := 0
		for _, r := range p {
			if unicode.IsLetter(r) || unicode.IsDigit(r) {
				substantiveRunes++
			}
		}
		if substantiveRunes < minRunes {
			return
		}
		key := strings.ToLower(p)
		if seen[key] {
			return
		}
		seen[key] = true
		out = append(out, p)
	}

	if core := StripBracketed(cleanTitle); core != cleanTitle {
		add(core)
	}

	type scriptKind int
	const (
		skNone scriptKind = iota
		skLatin
		skCJK
	)
	classify := func(r rune) scriptKind {
		switch {
		case unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul) || r == 'ー':
			return skCJK
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			return skLatin
		default:
			return skNone
		}
	}
	var cur strings.Builder
	curKind := skNone
	flush := func() {
		if cur.Len() > 0 {
			add(cur.String())
			cur.Reset()
		}
		curKind = skNone
	}
	for _, r := range cleanTitle {
		if unicode.IsSpace(r) {
			if curKind == skLatin {
				cur.WriteRune(' ')
			} else if curKind == skCJK {
				flush()
			}
			continue
		}
		if (r == '\'' || r == '’' || r == '.') && curKind == skLatin {
			cur.WriteRune(r)
			continue
		}
		k := classify(r)
		if k == skNone {
			flush()
			continue
		}
		if curKind != skNone && k != curKind {
			flush()
		}
		cur.WriteRune(r)
		curKind = k
	}
	flush()

	rawWords := strings.Fields(cleanTitle)
	words := make([]string, 0, len(rawWords))
	for _, w := range rawWords {
		w = strings.TrimFunc(w, func(r rune) bool {
			return !unicode.IsLetter(r) && !unicode.IsDigit(r)
		})
		if w != "" {
			words = append(words, w)
		}
	}
	if len(words) >= 3 {
		add(words[0] + " " + words[1])
		add(words[len(words)-2] + " " + words[len(words)-1])
	}

	if maxPhrases > 0 && len(out) > maxPhrases {
		out = out[:maxPhrases]
	}
	return out
}
