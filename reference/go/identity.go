package trackmatch

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

var (
	numberRole = regexp.MustCompile(`\b(vol(?:ume)?|part|pt|symphony|no|disc|cd|chapter|episode|track|op|ost|movement)[. _-]*(\d+|[ivx]+)\b`)
	cjkNumber  = regexp.MustCompile(`第([一二三四五六七八九十百零〇两\d]+)([章节卷集部篇期季幕])`)
	numberWord = regexp.MustCompile(`^[0-9]+$`)
	bracket    = regexp.MustCompile(`[\[(【]([^)\]】]*)[)\]】]`)
	suffix     = regexp.MustCompile(`\s+[-–—]\s+`)
	descriptor = regexp.MustCompile(`(?:电影|电视剧|动画|影视|剧集|游戏)?(?:主题曲|片尾曲|片头曲|插曲|推广曲)$`)
	guestTitle = regexp.MustCompile(`(?:^|\s)(?:feat(?:uring)?|ft)\.?\s+(.+)$`)
	remaster   = regexp.MustCompile(`\bremaster(?:ed)?\b`)
	isrcFormat = regexp.MustCompile(`^[A-Z]{2}[A-Z0-9]{3}[0-9]{7}$`)
)

func normalizeCode(s string) string {
	s = strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(s), "-", ""))
	if len(s) == 12 && isrcFormat.MatchString(s) {
		return s
	}
	return ""
}
func normNumber(s string) string {
	if numberWord.MatchString(s) {
		if n := strings.TrimLeft(s, "0"); n != "" {
			return n
		}
		return "0"
	}
	if left, right, ok := strings.Cut(s, "十"); ok {
		tens, units := 1, 0
		if left != "" {
			tens, _ = strconv.Atoi(normNumber(left))
		}
		if right != "" {
			units, _ = strconv.Atoi(normNumber(right))
		}
		if tens > 0 && tens <= 9 && units < 10 {
			return strconv.Itoa(tens*10 + units)
		}
	}
	switch s {
	case "一", "i":
		return "1"
	case "二", "两", "ii":
		return "2"
	case "三", "iii":
		return "3"
	case "四", "iv":
		return "4"
	case "五", "v":
		return "5"
	case "六", "vi":
		return "6"
	case "七", "vii":
		return "7"
	case "八", "viii":
		return "8"
	case "九", "ix":
		return "9"
	case "十", "x":
		return "10"
	}
	return s
}

func structuredText(s string) string {
	if !strings.ContainsAny(s, "0123456789第ivx") || !strings.Contains(s, "第") && !numberRole.MatchString(s) {
		return s
	}
	s = numberRole.ReplaceAllStringFunc(s, func(str string) string {
		x := numberRole.FindStringSubmatch(str)
		role := x[1]
		switch role {
		case "volume":
			role = "vol"
		case "pt":
			role = "part"
		case "cd":
			role = "disc"
		}
		return role + " " + normNumber(x[2])
	})
	if !strings.Contains(s, "第") {
		return s
	}
	return cjkNumber.ReplaceAllStringFunc(s, func(str string) string {
		x := cjkNumber.FindStringSubmatch(str)
		return " " + x[2] + " " + normNumber(x[1]) + " "
	})
}

func numericTokens(tokens []string) []string {
	var ids []string
	for i, t := range tokens {
		if len(t) == 0 || t[0] < '0' || t[0] > '9' || !numberWord.MatchString(t) {
			continue
		}
		role := ""
		if i > 0 {
			switch tokens[i-1] {
			case "part", "vol", "disc", "chapter", "episode", "track", "op", "no", "symphony", "movement", "章", "节", "卷", "集", "部", "篇", "期", "季", "幕":
				role = tokens[i-1]
			}
		}
		ids = append(ids, role+"#"+normNumber(t))
	}
	return ids
}
func titleNumbersConflict(a, b []string) bool { return !slices.Equal(a, b) }

// Parse delimited credits and edition details separately. A shared venue,
// remix artist or descriptor must never contribute to title overlap.
func (m *Matcher) parseTitle(raw string) Fingerprint {
	f := Fingerprint{CleanTitle: strings.TrimSpace(raw)}
	if len(raw) > 2048 {
		return f
	}
	s := structuredText(m.NormalizeInput(raw))
	var details []string
	tag := func(w string) {
		if f.Qualifiers == nil {
			f.Qualifiers = map[string]bool{}
		}
		f.Qualifiers[w] = true
	}
	annotation := func(text string) bool {
		if g := guestTitle.FindStringSubmatchIndex(text); g != nil {
			f.Guests = append(f.Guests, strings.TrimSpace(text[g[2]:g[3]]))
			text = strings.TrimSpace(text[:g[0]])
			if text == "" {
				return true
			}
		}
		var rest []string
		tagged := false
		if remaster.MatchString(text) {
			tagged = true
			rest = append(rest, "remaster")
			text = remaster.ReplaceAllString(text, " ")
		}
		for _, w := range m.SubstantiveTokens(text) {
			if m.Tables.StrictQualifiers[w] {
				tag(w)
				tagged = true
				continue
			}
			switch w {
			case "clean", "explicit":
				f.Rating = w
				tagged = true
			case "in", "at", "from", "ver", "mix", "版", "the", "on":
			default:
				rest = append(rest, w)
			}
		}
		if tagged && len(rest) > 0 {
			details = append(details, strings.Join(rest, " "))
		}
		return tagged || descriptor.MatchString(text)
	}
	if strings.ContainsAny(s, "([【") && strings.TrimSpace(StripBracketed(s)) != "" {
		s = bracket.ReplaceAllStringFunc(s, func(fragment string) string {
			if annotation(strings.Trim(fragment, "([【)]】 ")) {
				return " "
			}
			return fragment
		})
	}
	// Some catalogs delimit named editions with an underscore. Only
	// interpret a suffix ending in a recognized version tag as metadata.
	if i := strings.LastIndexByte(s, '_'); i > 0 && strings.TrimSpace(s[:i]) != "" {
		tail := strings.TrimSpace(s[i+1:])
		if tokens := m.SubstantiveTokens(tail); len(tokens) > 0 && m.Tables.StrictQualifiers[tokens[len(tokens)-1]] && annotation(tail) {
			s = s[:i]
		}
	}
	if strings.ContainsAny(s, "-–—") {
		parts := suffix.Split(s, -1)
		s = parts[0]
		for _, part := range parts[1:] {
			if !annotation(part) {
				s += " - " + part
			}
		}
	}
	if strings.Contains(s, "feat") || strings.Contains(s, "ft") {
		if loc := guestTitle.FindStringSubmatchIndex(s); loc != nil && loc[0] > 0 {
			f.Guests = append(f.Guests, strings.TrimSpace(s[loc[2]:loc[3]]))
			s = s[:loc[0]]
		}
	}
	if strings.HasSuffix(s, "曲") {
		if stem := strings.TrimSpace(descriptor.ReplaceAllString(s, "")); stem != "" {
			s = stem
		}
	}
	if strings.Contains(s, "official") || strings.Contains(s, "video") || strings.Contains(s, "版") {
		for _, noise := range []string{"official music video", "official audio", "official video", "lyric video", "official lyrics", "music video", "正式版", "官方版"} {
			if strings.Contains(s, noise) && len(strings.TrimSpace(s)) > len(noise) {
				s = strings.ReplaceAll(s, noise, " ")
			}
		}
	}
	if strings.Contains(s, "remaster") && remaster.MatchString(s) && strings.TrimSpace(remaster.ReplaceAllString(s, "")) != "" {
		details = append(details, "remaster")
	}
	full := m.normalizedTokens(s)
	if len(full) > 128 {
		return f
	}
	if len(full) == 0 {
		if symbol := m.NormalizeInput(strings.TrimSpace(raw)); symbol != "" {
			f.TitleTokens = []string{symbol}
			f.TitleCore = f.TitleTokens
		}
		return f
	}
	// Ordinary words in the title, e.g. "Live and Let Die", are not tags.
	for len(full) > 1 {
		w := full[len(full)-1]
		if w == "ver" && m.Tables.StrictQualifiers[full[len(full)-2]] {
			full = full[:len(full)-1]
			continue
		}
		if m.Tables.StrictQualifiers[w] {
			tag(w)
		} else if w == "explicit" || w == "clean" {
			f.Rating = w
		} else {
			break
		}
		full = full[:len(full)-1]
	}
	for i, w := range full {
		if len(w) > 0 && w[0] == '0' && numberWord.MatchString(w) && len(full) > 1 {
			full[i] = normNumber(w)
		}
	}
	slices.Sort(details)
	f.Edition = strings.Join(slices.Compact(details), "|")
	f.TitleTokens = full
	f.TitleNums = numericTokens(full)
	f.TitleCore = full
	if core := StripBracketed(s); core != s {
		f.TitleCore = m.SubstantiveTokens(core)
	}
	return f
}

func compatible(a, b Fingerprint) bool {
	return qualifiersCompatible(a.Qualifiers, b.Qualifiers) && !titleNumbersConflict(a.TitleNums, b.TitleNums) &&
		(a.Edition == "" || b.Edition == "" || a.Edition == b.Edition) &&
		(a.Rating == "" || b.Rating == "" || a.Rating == b.Rating)
}

func tokenWeight(t string) float64 {
	w := float64(min(utf8.RuneCountInString(t), 10))
	switch t {
	case "the", "of", "in", "an", "a", "and", "with", "feat", "ver", "official", "audio", "video", "ost", "soundtrack", "theme", "song", "主题曲", "合辑", "single", "album", "deluxe", "edition", "collection", "intro", "outro", "greatest", "hits":
		return w * .18
	}
	return w
}

type overlap struct {
	left, right, dice     float64
	pairs, matched, runes int
}

// Count each position once. Adjacent pairs can support several disjoint
// blocks; moving a whole phrase preserves its internal order.
func (m *Matcher) overlap(a, b []string) overlap {
	var o overlap
	if len(a) == 0 || len(b) == 0 || len(a) > 128 || len(b) > 128 {
		return o
	}
	var taken [128]bool
	var positions [128]int
	var la, lb, ma, mb float64
	for _, x := range a {
		la += tokenWeight(x)
	}
	for _, x := range b {
		lb += tokenWeight(x)
	}
	for pass := 0; pass < 2; pass++ {
		for i, x := range a {
			if positions[i] > 0 {
				continue
			}
			for j, y := range b {
				if taken[j] || pass == 0 && x != y || pass == 1 && !m.kanaMatchesRomaji(x, y) {
					continue
				}
				taken[j] = true
				positions[i] = j + 1
				ma += tokenWeight(x)
				mb += tokenWeight(y)
				o.matched++
				o.runes += tokenOverlapWeight(x, y)
				break
			}
		}
		if o.matched == min(len(a), len(b)) {
			break
		}
	}
	for i := 1; i < len(a); i++ {
		if positions[i-1] > 0 && positions[i] == positions[i-1]+1 {
			o.pairs++
		}
	}
	if la > 0 && lb > 0 {
		o.left = ma / la
		o.right = mb / lb
		o.dice = (ma + mb) / (la + lb)
	}
	return o
}

func (m *Matcher) strictBody(a, b Fingerprint) (bool, float64, int) {
	cfg := m.Tables.Config.Title
	return m.strictText(a, b, cfg.StrictDiceMin, cfg.BracketCoreDiceMin, cfg.StrictSubsetDiceMin, cfg.StrictSubsetMinOverlapRunes)
}
func (m *Matcher) strictText(a, b Fingerprint, diceMin, coreMin, subsetMin float64, minRunes int) (bool, float64, int) {
	x, y := a.TitleTokens, b.TitleTokens
	if len(x) == 0 || len(y) == 0 || !compatible(a, b) {
		return false, 0, 0
	}
	sx, sy := strings.Join(x, ""), strings.Join(y, "")
	if sx == sy && sx != "" {
		if slices.Equal(x, y) {
			return true, 1, utf8.RuneCountInString(sx)
		}
		return true, .98, utf8.RuneCountInString(sx)
	}
	o := m.overlap(x, y)
	if o.dice == 1 && len(x) > 1 && o.pairs == 0 {
		return false, 0, 0
	}
	if o.dice >= diceMin {
		if o.dice == 1 && o.pairs == len(x)-1 {
			return true, 1, o.runes
		}
		return true, min(.96, o.dice), o.runes
	}
	if len(a.TitleCore) != len(x) || len(b.TitleCore) != len(y) {
		q := m.overlap(a.TitleCore, b.TitleCore)
		if q.dice >= coreMin &&
			(len(a.TitleCore) == len(x) || len(b.TitleCore) == len(y)) &&
			(q.matched == 1 || q.pairs > 0) {
			return true, q.dice * m.Tables.Config.Title.BracketCoreScoreScale, q.runes
		}
	}
	if max(o.left, o.right) == 1 && o.dice >= subsetMin && o.runes >= minRunes {
		return true, o.dice, o.runes
	}
	return false, 0, 0
}

func (m *Matcher) blockScore(a, b []string, artist, album bool) (float64, bool) {
	o := m.overlap(a, b)
	if o.matched == 0 || o.matched > 1 && o.pairs == 0 {
		return 0, false
	}
	if o.matched == 1 && o.runes < max(6, m.Tables.Config.Title.RelaxedSubsetMinOverlapRunes) {
		return 0, false
	}
	if min(o.left, o.right) < .24 {
		return 0, false
	}
	if o.matched == 1 && min(o.left, o.right) < .50 {
		return 0, false
	}
	n, weight, total := m.LongestCommonTokenBlock(a, b)
	if total == 0 {
		return 0, false
	}
	cfg := m.Tables.Config.Title
	minRunes, ratio := cfg.RelaxedBilateralArtistOnlyMinRunes, cfg.RelaxedBilateralArtistOnlyMinRatio
	if album {
		minRunes, ratio = cfg.RelaxedBilateralAlbumOnlyMinRunes, cfg.RelaxedBilateralAlbumOnlyMinRatio
	}
	if artist && album {
		minRunes, ratio = cfg.RelaxedBilateralArtistAlbumMinRunes, cfg.RelaxedBilateralArtistAlbumMinRatio
	}
	if n >= 2 && artist && album {
		ratio = min(ratio, .4)
	}
	if (weight < minRunes || float64(weight)/float64(total) < ratio) && !(o.pairs >= 2 && o.dice >= .6) {
		return 0, false
	}
	score := min(.89, .48+.32*o.dice+.09*float64(o.pairs)/float64(max(1, o.matched-1)))
	if max(o.left, o.right) == 1 {
		score = max(score, cfg.RelaxedSubsetMinScore)
	}
	return score, true
}

// MatchAlbumNameSimilarity applies recording-compatible volume checks and
// uses the same multi-block comparison for differently annotated names.
func (m *Matcher) MatchAlbumNameSimilarity(a, b string) (bool, float64, int) {
	if strings.TrimSpace(a) == "" || strings.TrimSpace(b) == "" {
		return false, 0, 0
	}
	x, y := m.parseTitle(a), m.parseTitle(b)
	if !compatible(x, y) {
		return false, 0, 0
	}
	cfg := m.Tables.Config.Album
	if ok, v, n := m.strictText(x, y, cfg.StrictDiceMin, cfg.BracketCoreDiceMin, cfg.StrictSubsetDiceMin, cfg.StrictSubsetMinOverlapRunes); ok {
		return true, v, n
	}
	o := m.overlap(x.TitleTokens, y.TitleTokens)
	if o.dice >= m.Tables.Config.Album.StrictDiceMin && o.pairs > 0 {
		return true, o.dice, o.runes
	}
	if v, ok := m.blockScore(x.TitleTokens, y.TitleTokens, true, true); ok {
		return true, v, o.runes
	}
	return false, 0, 0
}

func translated(a, b string) bool {
	nonLatin := func(s string) bool {
		return strings.ContainsFunc(s, func(r rune) bool {
			return unicode.In(r, unicode.Han, unicode.Hangul, unicode.Hiragana, unicode.Katakana)
		})
	}
	return nonLatin(a) != nonLatin(b)
}
