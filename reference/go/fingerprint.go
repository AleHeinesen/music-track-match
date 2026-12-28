package trackmatch

import (
	"cmp"
	"slices"
	"strings"
	"time"
	"unicode"
)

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
	return sortAndCap(m.scoreRows(m.BuildFingerprint(target), candidates, 0), limit)
}

func sameMetadata(a, b Track) bool {
	return a.Title == b.Title && a.Album == b.Album && a.DurationMs == b.DurationMs && a.ISRC == b.ISRC &&
		a.TrackNo == b.TrackNo && a.Year == b.Year && a.Disc == b.Disc && a.AlbumArtist == b.AlbumArtist &&
		a.ContentRating == b.ContentRating && slices.Equal(a.Artists, b.Artists) && slices.Equal(a.Aliases, b.Aliases)
}

func (m *Matcher) scoreRows(tf Fingerprint, candidates []Track, verifiedAlbumSim float64) map[string]Candidate {
	if len(tf.TitleTokens) == 0 {
		return nil
	}
	byID := map[string]Candidate{}
	// Adjacent copies from compilations often differ only in ID or rights.
	var cached *Track
	var sc Score
	var ok bool
	for i := range candidates {
		c := candidates[i]
		if c.ID == "" {
			continue
		}
		if cached == nil || !sameMetadata(*cached, c) {
			sc, ok = m.CompareFingerprints(tf, c, verifiedAlbumSim)
			cached = &candidates[i]
		}
		sc.Playable = !c.Unavailable
		if ok {
			if prev, exists := byID[c.ID]; !exists || sc.BetterThan(prev.Score) {
				byID[c.ID] = Candidate{Track: c, Score: sc}
			}
		}
	}
	return byID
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
	if len(out) > 1 {
		code := normalizeCode(out[0].Track.ISRC)
		foundRunnerUp := false
		for i := 1; i < len(out); i++ {
			if sameRecording(out[0], out[i], code) {
				// An uncoded winner must not join releases carrying conflicting codes.
				if code == "" && out[i].Score.Confident {
					code = normalizeCode(out[i].Track.ISRC)
				}
				continue
			}
			if !foundRunnerUp {
				foundRunnerUp = true
				gap := out[0].Score.Value - out[i].Score.Value
				out[0].Score.Margin = gap
				if gap < 2 && out[i].Score.Confident && out[0].Score.Confident {
					for j := range out {
						out[j].Score.Ambiguous = true
						out[j].Score.Confident = false
					}
					break
				}
			}
			// A failed playback probe may only promote another release of the winner.
			out[i].Score.Confident = false
		}
	}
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
		return nil
	}
	if hits := m.scoreRows(tf, albumTracks, albumSim); len(hits) > 0 {
		return sortAndCap(hits, limit)
	}
	return m.translatedTrack(tf, albumTracks, albumSim)
}

func (m *Matcher) translatedTrack(tf Fingerprint, albumTracks []Track, albumSim float64) []Candidate {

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
			return nil
		}
		cf := m.BuildFingerprint(c)
		if !compatible(tf, cf) {
			continue
		}
		if tf.ISRC != "" && cf.ISRC != "" && tf.ISRC != cf.ISRC {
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
	if !translated(tf.CleanTitle, bestTrack.Title) || tf.Disc > 0 && bestTrack.Disc > 0 && tf.Disc != bestTrack.Disc {
		return nil
	}
	_, ratio := m.MatchArtistSets(tf.Artists, bestTrack.Artists)
	if ratio != 1 || albumSim < .90 {
		return nil
	}
	return []Candidate{{Track: *bestTrack, Score: Score{Tier: 2, AlbumHit: true, ArtistRatio: ratio, AlbumSim: albumSim, DurationKnown: true, Diff: bestDiff, TitleSim: .40, Playable: !bestTrack.Unavailable, Path: "translation", Value: 40}}}
}

// phraseWindows derives format-agnostic core search phrases (bracket
// core, contiguous script runs, and multi-word edge phrases) without hardcoding
// any subtitle delimiter.
func (m *Matcher) phraseWindows(cleanTitle string) []string {
	cleanTitle = strings.Join(strings.Fields(strings.TrimSpace(cleanTitle)), " ")
	if cleanTitle == "" {
		return nil
	}
	minRunes := m.Tables.Config.Recall.MinFallbackPhraseRunes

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
		if substantiveRunes < minRunes && !(substantiveRunes == 2 && translated(p, "a")) {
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
	if len(words) >= 3 && len(words) <= 64 {
		// Keep the edges, but always test an interior phrase. A full-title
		// search already covered the entire window.
		add(strings.Join(words[:2], " "))
		add(strings.Join(words[len(words)-2:], " "))
		if len(words) >= 4 {
			mid := (len(words) - 2) / 2
			add(strings.Join(words[mid:mid+2], " "))
		}
		for width := 2; width <= 4 && width < len(words); width++ {
			for i := 0; i+width <= len(words); i++ {
				add(strings.Join(words[i:i+width], " "))
			}
		}
	}
	if translated(cleanTitle, "") {
		add(descriptor.ReplaceAllString(cleanTitle, ""))
		for _, w := range words {
			r := []rune(w)
			if len(r) > 3 && len(r) <= 64 && translated(w, "") {
				for _, width := range []int{3, 2} {
					for i := 0; i+width <= len(r); i++ {
						add(string(r[i : i+width]))
					}
				}
			}
		}
	}
	return out
}

// ExtractFallbackPhrases orders compact windows before spending requests.
func (m *Matcher) ExtractFallbackPhrases(title string) []string {
	return m.rankPhrases(title, nil)
}

func (m *Matcher) rankPhrases(title string, frequency func(string) float64) []string {
	out := m.phraseWindows(title)
	maxPhrases := m.Tables.Config.Recall.MaxFallbackPhrases
	weights := map[string]float64{}
	for i, q := range out {
		parts := m.SubstantiveTokens(q)
		if len(parts) == 0 {
			continue
		}
		score := 0.0
		for _, w := range parts {
			wt := tokenWeight(w) / float64(max(1, len([]rune(w))))
			if m.Tables.StrictQualifiers[w] {
				wt = 0
			}
			if frequency != nil {
				wt *= max(0, 1-min(1, frequency(w)))
			}
			score += wt
		}
		score /= float64(len(parts))
		if len(parts) == 2 {
			score += .15
		}
		if i < 3 {
			score += .2
		}
		if q == strings.TrimSpace(StripBracketed(title)) || q == descriptor.ReplaceAllString(title, "") {
			score += 1
		}
		if i == 2 && len(strings.Fields(title)) >= 4 {
			score += .05
		}
		weights[q] = score
	}
	slices.SortStableFunc(out, func(a, b string) int { return cmp.Compare(weights[b], weights[a]) })
	if maxPhrases > 0 && len(out) > maxPhrases {
		out = out[:maxPhrases]
	}
	return out
}
