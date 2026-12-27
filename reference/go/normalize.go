package trackmatch

import (
	"slices"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

func (m *Matcher) foldRune(r rune) rune {
	if r >= 0xFF01 && r <= 0xFF5E {
		r -= 0xFEE0
	}
	r = unicode.ToLower(r)
	if folded, ok := m.Tables.CJKFold[r]; ok {
		return folded
	}
	return r
}

// NormalizeInput applies Unicode NFKC, strips combining diacritics on Latin
// letters, folds fullwidth ASCII/case, and maps Trad/Shinjitai CJK to Simplified.
func (m *Matcher) NormalizeInput(s string) string {
	s = norm.NFKC.String(s)
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if r > 0x7F && unicode.Is(unicode.Latin, r) {
			for _, dr := range norm.NFD.String(string(r)) {
				if !unicode.Is(unicode.Mn, dr) {
					b.WriteRune(m.foldRune(dr))
				}
			}
			continue
		}
		b.WriteRune(m.foldRune(r))
	}
	return b.String()
}

// StripBracketed removes text enclosed in (...), [...], （...）, or 【...】.
func StripBracketed(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	depth := 0
	for _, r := range s {
		switch r {
		case '(', '[', '（', '【':
			depth++
			continue
		case ')', ']', '）', '】':
			if depth > 0 {
				depth--
			}
			continue
		}
		if depth == 0 {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// NormMatchText normalizes text into compact lowercase alphanumeric/CJK form
// after stripping bracketed suffixes.
func (m *Matcher) NormMatchText(s string) string {
	s = m.NormalizeInput(StripBracketed(s))
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if r == 0x3000 {
			continue
		}
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == 'ー' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func splitArtistText(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool {
		switch r {
		case '/', '、', ',', '，', '&', ';', '；', '+', '×':
			return true
		}
		return false
	})
}

func (m *Matcher) artistBlocks(artists []string) []string {
	var out []string
	for _, a := range artists {
		for _, part := range splitArtistText(a) {
			if n := m.NormMatchText(part); n != "" && !slices.Contains(out, n) {
				out = append(out, n)
			}
		}
	}
	return out
}

// StripArtistPrefix removes a leading "<Artist> - " prefix when the left side
// matches any credited artist.
func (m *Matcher) StripArtistPrefix(title string, artists []string) string {
	trimmed := strings.TrimSpace(title)
	if trimmed == "" || len(artists) == 0 {
		return trimmed
	}
	want := m.artistBlocks(artists)
	if len(want) == 0 {
		return trimmed
	}
	for _, sep := range []string{" - ", " — ", " – "} {
		left, right, ok := strings.Cut(trimmed, sep)
		if !ok {
			continue
		}
		right = strings.TrimSpace(right)
		if m.NormMatchText(right) == "" {
			continue
		}
		for _, lb := range m.artistBlocks([]string{left}) {
			if slices.Contains(want, lb) {
				return right
			}
		}
	}
	return trimmed
}

func isKanaRune(r rune) bool {
	return (r >= 0x3041 && r <= 0x3096) || (r >= 0x30A1 && r <= 0x30FA) || r == 0x30FC
}

func isPureKana(s string) bool {
	hasKana := false
	for _, r := range s {
		if !isKanaRune(r) {
			return false
		}
		hasKana = true
	}
	return hasKana
}

func (m *Matcher) romanizeKana(s string, kunrei bool) string {
	idx := 0
	if kunrei {
		idx = 1
	}
	runes := make([]rune, 0, len(s))
	for _, r := range s {
		if r >= 0x30A1 && r <= 0x30F6 {
			r -= 0x60
		}
		runes = append(runes, r)
	}
	var b strings.Builder
	doubleNext := false
	for i := 0; i < len(runes); i++ {
		ch := runes[i]
		if ch == 'っ' {
			doubleNext = true
			continue
		}
		piece := ""
		if i+1 < len(runes) {
			if pair, ok := m.Tables.KanaRomaji[string(runes[i:i+2])]; ok {
				piece = pair[idx]
				i++
			}
		}
		if piece == "" {
			if ch == 'ー' {
				cur := b.String()
				if len(cur) > 0 {
					last := cur[len(cur)-1]
					if last == 'a' || last == 'i' || last == 'u' || last == 'e' || last == 'o' {
						piece = string(last)
					}
				}
			} else if single, ok := m.Tables.KanaRomaji[string(ch)]; ok {
				piece = single[idx]
			}
		}
		if doubleNext {
			doubleNext = false
			if len(piece) > 0 {
				c := piece[0]
				if c >= 'a' && c <= 'z' && c != 'a' && c != 'i' && c != 'u' && c != 'e' && c != 'o' {
					b.WriteByte(c)
				}
			}
		}
		b.WriteString(piece)
	}
	return b.String()
}

func (m *Matcher) kanaRomajiVariants(s string) []string {
	s = norm.NFKC.String(s)
	var out []string
	add := func(v string) {
		if v != "" && !slices.Contains(out, v) {
			out = append(out, v)
		}
	}
	if isPureKana(s) {
		add(m.romanizeKana(s, false))
		add(m.romanizeKana(s, true))
		return out
	}
	var run []rune
	flush := func() {
		if len(run) >= 2 {
			sub := string(run)
			add(m.romanizeKana(sub, false))
			add(m.romanizeKana(sub, true))
		}
		run = run[:0]
	}
	for _, r := range s {
		if isKanaRune(r) {
			run = append(run, r)
		} else {
			flush()
		}
	}
	flush()
	return out
}

func (m *Matcher) kanaMatchesRomaji(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	if isPureKana(a) && slices.Contains(m.kanaRomajiVariants(a), b) {
		return true
	}
	if isPureKana(b) && slices.Contains(m.kanaRomajiVariants(b), a) {
		return true
	}
	return false
}

func (m *Matcher) tokensEquivalent(a, b string) bool {
	return a == b || m.kanaMatchesRomaji(a, b)
}

func tokenOverlapWeight(a, b string) int {
	if a == b {
		return len([]rune(a))
	}
	return (len([]rune(a)) + len([]rune(b))) / 2
}

type tokenScript int

const (
	scriptNone tokenScript = iota
	scriptLatin
	scriptDigit
	scriptCJK
)

func runeScript(r rune) tokenScript {
	switch {
	case unicode.IsDigit(r):
		return scriptDigit
	case unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul) || r == 'ー':
		return scriptCJK
	case unicode.IsLetter(r):
		return scriptLatin
	default:
		return scriptNone
	}
}

// SubstantiveTokens tokenizes s at punctuation and CJK/Latin script boundaries,
// collapses multi-word version phrases, drops harmless noise tags, canonicalizes
// version tags, and peels CJK version suffixes.
func (m *Matcher) SubstantiveTokens(s string) []string {
	s = m.NormalizeInput(s)
	var raw []string
	var cur strings.Builder
	curScript := scriptNone
	flush := func() {
		if cur.Len() > 0 {
			raw = append(raw, cur.String())
			cur.Reset()
		}
		curScript = scriptNone
	}
	for _, r := range s {
		sc := runeScript(r)
		if sc == scriptNone {
			flush()
			continue
		}
		if curScript != scriptNone && sc != curScript &&
			!((curScript == scriptLatin && sc == scriptDigit) || (curScript == scriptDigit && sc == scriptLatin)) {
			flush()
		}
		cur.WriteRune(r)
		curScript = sc
	}
	flush()

	var out []string
	for i := 0; i < len(raw); i++ {
		// Match multi-word canonical phrases first.
		matchedPhrase := false
		for _, p := range m.Tables.MultiWordPhrases {
			n := len(p.Tokens)
			if n > 0 && i+n <= len(raw) && slices.Equal(raw[i:i+n], p.Tokens) {
				out = append(out, p.Canonical)
				i += n - 1
				matchedPhrase = true
				break
			}
		}
		if matchedPhrase {
			continue
		}
		tok := raw[i]
		if m.Tables.HarmlessNoise[tok] {
			continue
		}
		if canon, ok := m.Tables.CanonicalTags[tok]; ok {
			out = append(out, canon)
			continue
		}
		peeled := false
		for _, suf := range m.Tables.CJKSuffixes {
			if strings.HasSuffix(tok, suf) && len(tok) > len(suf) {
				stem := strings.TrimSuffix(tok, suf)
				out = append(out, stem, m.Tables.CanonicalTags[suf])
				peeled = true
				break
			}
		}
		if !peeled {
			out = append(out, tok)
		}
	}
	return out
}

func (m *Matcher) extractQualifiers(tokens []string) map[string]bool {
	var out map[string]bool
	for _, tok := range tokens {
		if m.Tables.StrictQualifiers[tok] {
			if out == nil {
				out = map[string]bool{}
			}
			out[tok] = true
		}
	}
	return out
}

func qualifiersCompatible(a, b map[string]bool) bool {
	if len(a) != len(b) {
		return false
	}
	for k := range a {
		if !b[k] {
			return false
		}
	}
	return true
}

func numericTokens(tokens []string) []string {
	var out []string
	for _, tok := range tokens {
		allDigits := len(tok) > 0
		for _, r := range tok {
			if !unicode.IsDigit(r) {
				allDigits = false
				break
			}
		}
		if allDigits && !slices.Contains(out, tok) {
			out = append(out, tok)
		}
	}
	slices.Sort(out)
	return out
}

func titleNumbersConflict(a, b []string) bool {
	return len(a) > 0 && len(b) > 0 && !slices.Equal(a, b)
}

func (m *Matcher) tokenSetSimilarity(a, b []string) (dice, containment float64, overlapRunes int) {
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
	usedB := make([]bool, len(b))
	matchedA := make([]bool, len(a))
	for i, ta := range a {
		for j, tb := range b {
			if !usedB[j] && ta == tb {
				matchedA[i] = true
				usedB[j] = true
				overlapRunes += len([]rune(ta))
				break
			}
		}
	}
	for i, ta := range a {
		if matchedA[i] {
			continue
		}
		for j, tb := range b {
			if !usedB[j] && m.kanaMatchesRomaji(ta, tb) {
				matchedA[i] = true
				usedB[j] = true
				overlapRunes += (len([]rune(ta)) + len([]rune(tb))) / 2
				break
			}
		}
	}
	if overlapRunes == 0 {
		return 0, 0, 0
	}
	dice = min(1.0, float64(2*overlapRunes)/float64(weightA+weightB))
	containment = min(1.0, float64(overlapRunes)/float64(min(weightA, weightB)))
	return dice, containment, overlapRunes
}

func (m *Matcher) artistBlockEqual(a, b string) bool {
	if a == b || m.kanaMatchesRomaji(a, b) {
		return true
	}
	for _, v := range m.kanaRomajiVariants(a) {
		if v == b {
			return true
		}
	}
	for _, v := range m.kanaRomajiVariants(b) {
		if v == a {
			return true
		}
	}
	return false
}

// MatchArtistSets compares two multi-artist credit lists as unordered sets.
func (m *Matcher) MatchArtistSets(a, b []string) (bool, float64) {
	blocksA := m.artistBlocks(a)
	blocksB := m.artistBlocks(b)
	if len(blocksA) == 0 || len(blocksB) == 0 {
		return false, 0
	}
	matched := 0
	usedB := make([]bool, len(blocksB))
	for _, ba := range blocksA {
		toksA := m.SubstantiveTokens(ba)
		for j, bb := range blocksB {
			if usedB[j] {
				continue
			}
			if m.artistBlockEqual(ba, bb) {
				usedB[j] = true
				matched++
				break
			}
			if dice, _, _ := m.tokenSetSimilarity(toksA, m.SubstantiveTokens(bb)); dice >= m.Tables.Config.Artist.TokenSetDiceMin {
				usedB[j] = true
				matched++
				break
			}
		}
	}
	if matched == 0 {
		return false, 0
	}
	return true, float64(2*matched) / float64(len(blocksA)+len(blocksB))
}

// MatchSingleArtistName matches a standalone artist name (for artist bio or
// discography lookup), supporting NFKC, Trad/Simp folding, kana <-> romaji,
// and reversed name-word order while rejecting multi-artist collaborations.
func (m *Matcher) MatchSingleArtistName(targetName, candName string) bool {
	if len(splitArtistText(candName)) > 1 && len(splitArtistText(targetName)) == 1 {
		return false
	}
	want := m.NormMatchText(targetName)
	got := m.NormMatchText(candName)
	if want == "" || got == "" {
		return false
	}
	if m.artistBlockEqual(want, got) {
		return true
	}
	dice, _, _ := m.tokenSetSimilarity(
		m.SubstantiveTokens(StripBracketed(targetName)),
		m.SubstantiveTokens(StripBracketed(candName)),
	)
	return dice >= m.Tables.Config.Artist.TokenSetDiceMin
}

// MatchAlbumNameSimilarity compares two album names while rejecting numeric
// edition/volume conflicts (e.g. Vol.1 vs Vol.2).
func (m *Matcher) MatchAlbumNameSimilarity(targetName, candName string) (bool, float64, int) {
	tFull := m.SubstantiveTokens(targetName)
	cFull := m.SubstantiveTokens(candName)
	if len(tFull) == 0 || len(cFull) == 0 {
		return false, 0, 0
	}
	if titleNumbersConflict(numericTokens(tFull), numericTokens(cFull)) {
		return false, 0, 0
	}
	cfg := m.Tables.Config.Album
	dice, containment, overlap := m.tokenSetSimilarity(tFull, cFull)
	if dice >= cfg.StrictDiceMin {
		return true, dice, overlap
	}
	tCore := m.SubstantiveTokens(StripBracketed(targetName))
	cCore := m.SubstantiveTokens(StripBracketed(candName))
	if len(tCore) > 0 && len(cCore) > 0 {
		coreDice, _, coreOverlap := m.tokenSetSimilarity(tCore, cCore)
		if coreDice >= cfg.BracketCoreDiceMin {
			return true, max(dice, coreDice*m.Tables.Config.Title.BracketCoreScoreScale), coreOverlap
		}
	}
	if containment >= 1.0 && dice >= cfg.StrictSubsetDiceMin && overlap >= cfg.StrictSubsetMinOverlapRunes {
		return true, dice, overlap
	}
	return false, 0, 0
}
