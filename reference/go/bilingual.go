package trackmatch

import (
	"slices"
	"strings"
	"unicode"
)

// bilingualParts returns two complete script runs for retrieval only. Preserve
// punctuation inside each name, including movement labels and apostrophes.
func bilingualParts(title string) (cjk, other string) {
	var first tokenScript
	cut := -1
	for i, r := range title {
		k := runeScript(r)
		if k != scriptCJK && k != scriptLatin {
			continue
		}
		if first == scriptNone {
			first = k
		}
		if k != first {
			if cut < 0 {
				cut = i
			}
		} else if cut >= 0 {
			return "", ""
		}
	}
	if cut < 0 {
		return "", ""
	}
	trim := func(r rune) bool { return unicode.IsSpace(r) || unicode.IsPunct(r) }
	cjk, other = strings.TrimFunc(title[:cut], trim), strings.TrimFunc(title[cut:], trim)
	if first != scriptCJK {
		cjk, other = other, cjk
	}
	return cjk, other
}

// When one title starts or ends with the entire other title, check the
// remaining tokens against one declared translation. A conflicting translation
// must not fall back to a high overlap score on the primary name alone.
func (m *Matcher) joinedAlias(a, b Fingerprint) (match, conflict bool) {
	if len(a.TitleTokens) > len(b.TitleTokens) {
		a, b = b, a
	}
	main, full := a.TitleTokens, b.TitleTokens
	if len(a.Aliases) == 0 || len(main) == len(full) {
		return false, false
	}
	var extra []string
	switch {
	case slices.Equal(main, full[:len(main)]):
		extra = full[len(main):]
	case slices.Equal(main, full[len(full)-len(main):]):
		extra = full[:len(full)-len(main)]
	default:
		return false, false
	}
	left, right := strings.Join(main, " "), strings.Join(extra, " ")
	if !strings.ContainsFunc(left, unicode.IsLetter) || !strings.ContainsFunc(right, unicode.IsLetter) || !translated(left, right) {
		return false, false
	}
	for _, name := range a.Aliases[:min(len(a.Aliases), 8)] {
		v := m.parseTitle(name)
		alias := strings.Join(v.TitleTokens, " ")
		if !strings.ContainsFunc(alias, unicode.IsLetter) || !translated(left, alias) {
			continue
		}
		conflict = true
		if slices.Equal(v.TitleTokens, extra) && len(v.Guests) == 0 && len(v.Qualifiers) == 0 &&
			v.Edition == "" && v.Rating == "" && len(v.TitleNums) == 0 {
			return true, false
		}
	}
	return false, conflict
}
