package trackmatch

import (
	"regexp"
	"slices"
	"strings"
)

type credit struct {
	name  string
	words []string
}

var guestMarker = regexp.MustCompile(`(?i)\s+(?:feat(?:uring)?|ft)\.?\s+`)

// Preserve named groups. A structured artist array takes precedence over
// splitting an ampersand or a slash in a band name.
func (m *Matcher) credits(names []string, split bool) []credit {
	var out []credit
	for _, raw := range names {
		name := raw
		if strings.ContainsAny(raw, "fF") {
			name = guestMarker.ReplaceAllString(raw, "、")
		}
		for _, part := range strings.FieldsFunc(name, func(r rune) bool {
			return strings.ContainsRune("、,，;；×", r) || split && strings.ContainsRune("/&＆+", r)
		}) {
			n := m.NormMatchText(part)
			if unknownCredit(n) || slices.ContainsFunc(out, func(c credit) bool { return c.name == n }) {
				continue
			}
			var words []string
			if strings.ContainsAny(part, " -_.,") {
				words = m.SubstantiveTokens(StripBracketed(part))
			}
			out = append(out, credit{n, words})
			if len(out) == 32 {
				return out
			}
		}
	}
	return out
}

func (m *Matcher) creditWeight(a, b credit) int {
	if a.name == b.name {
		return 100
	}
	if len(a.words) > 1 && len(a.words) == len(b.words) {
		if dice, _, _ := m.tokenSetSimilarity(a.words, b.words); dice >= m.Tables.Config.Artist.TokenSetDiceMin {
			return 95
		}
	}
	if m.kanaMatchesRomaji(a.name, b.name) {
		return 90
	}
	return 0
}

// Minimum-cost assignment with zero-weight dummy credits. Prefer full
// coverage, then exact spellings, then name inversions and transliterations.
func assignment(w [][]int) (matched int, primary bool) {
	n := len(w)
	u, v, p, way := make([]int, n+1), make([]int, n+1), make([]int, n+1), make([]int, n+1)
	for i := 1; i <= n; i++ {
		p[0] = i
		j := 0
		used := make([]bool, n+1)
		dist := make([]int, n+1)
		for k := 1; k <= n; k++ {
			dist[k] = 1 << 30
		}
		for {
			used[j] = true
			a := p[j]
			delta, next := 1<<30, 0
			for k := 1; k <= n; k++ {
				if used[k] {
					continue
				}
				cost := -w[a-1][k-1] - u[a] - v[k]
				if cost < dist[k] {
					dist[k] = cost
					way[k] = j
				}
				if dist[k] < delta {
					delta, next = dist[k], k
				}
			}
			for k := 0; k <= n; k++ {
				if used[k] {
					u[p[k]] += delta
					v[k] -= delta
				} else {
					dist[k] -= delta
				}
			}
			j = next
			if p[j] == 0 {
				break
			}
		}
		for j > 0 {
			prev := way[j]
			p[j] = p[prev]
			j = prev
		}
	}
	firstA, firstB := false, false
	for k := 1; k <= n; k++ {
		if w[p[k]-1][k-1] > 0 {
			matched++
			firstA = firstA || p[k] == 1
			firstB = firstB || k == 1
		}
	}
	return matched, firstA && firstB
}

func (m *Matcher) compareCredits(a, b []credit) (bool, float64) {
	if len(a) == 0 || len(b) == 0 {
		return false, 0
	}
	if len(a) == 1 && len(b) == 1 {
		if m.creditWeight(a[0], b[0]) > 0 {
			return true, 1
		}
		return false, 0
	}
	if len(a) == 1 || len(b) == 1 {
		if len(a) > 1 {
			a, b = b, a
		}
		for i, other := range b {
			if m.creditWeight(a[0], other) > 0 {
				return i == 0, 2 / float64(len(a)+len(b))
			}
		}
		return false, 0
	}
	n := max(len(a), len(b))
	w := make([][]int, n)
	for i := range n {
		w[i] = make([]int, n)
		if i < len(a) {
			for j := range b {
				if score := m.creditWeight(a[i], b[j]); score > 0 {
					w[i][j] = 1000 + score
				}
			}
		}
	}
	hits, lead := assignment(w)
	return lead, float64(2*hits) / float64(len(a)+len(b))
}

func (m *Matcher) artistEvidence(a, b []string, ca, cb []credit) (bool, float64) {
	if len(a) == 1 && len(cb) > 1 && strings.ContainsAny(a[0], "/&＆+") {
		ca = m.credits(a, true)
	}
	if len(b) == 1 && len(ca) > 1 && strings.ContainsAny(b[0], "/&＆+") {
		cb = m.credits(b, true)
	}
	return m.compareCredits(ca, cb)
}

// MatchArtistSets returns whether any artist matched and the fraction of
// credits covered by the best one-to-one assignment on both sides.
func (m *Matcher) MatchArtistSets(a, b []string) (bool, float64) {
	_, ratio := m.artistEvidence(a, b, m.credits(a, false), m.credits(b, false))
	return ratio > 0, ratio
}

func unknownCredit(n string) bool {
	switch n {
	case "", "unknown", "unknownartist", "variousartists", "various", "未知歌手", "未知艺人", "群星", "佚名", "匿名", "不详", "不明", "va":
		return true
	}
	return false
}
