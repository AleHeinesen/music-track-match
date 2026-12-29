package trackmatch

import (
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

var attributionSuffix = regexp.MustCompile(`\s*[(【\[]翻自\s+([^()【】\[\]]+)[)】\]]$`)

// A catalog can append an original-author credit to a performance. Do not
// remove generic cover tags or change the title-only comparison rules.
func (m *Matcher) samePerformance(a, b Fingerprint) bool {
	if !a.Qualifiers["cover"] {
		a, b = b, a
	}
	if !a.Qualifiers["cover"] || len(a.Qualifiers) != 1 || len(b.Qualifiers) != 0 || b.Edition != "" ||
		len(a.credits) != 1 || len(b.credits) != 1 || a.credits[0].name != b.credits[0].name ||
		!slices.Equal(a.TitleTokens, b.TitleTokens) || a.Rating != b.Rating ||
		a.Duration <= 0 || b.Duration <= 0 || (a.Duration-b.Duration).Abs() > time.Second ||
		a.AlbumName == "" || !strings.EqualFold(a.AlbumName, b.AlbumName) ||
		a.Year > 0 && b.Year > 0 && a.Year != b.Year ||
		a.Disc > 0 && b.Disc > 0 && a.Disc != b.Disc ||
		a.TrackNo > 0 && b.TrackNo > 0 && a.TrackNo != b.TrackNo {
		return false
	}
	title := m.NormalizeInput(a.CleanTitle)
	loc := attributionSuffix.FindStringSubmatchIndex(title)
	if loc == nil || loc[0] == 0 || title[:loc[0]] != m.NormalizeInput(b.CleanTitle) {
		return false
	}
	author := m.NormMatchText(title[loc[2]:loc[3]])
	album := m.NormMatchText(b.AlbumName)
	return author != "" && author != b.credits[0].name && !genericAlbum(album) && album != m.NormMatchText(b.CleanTitle)
}

// A compact listing can omit a subtitle while the longer listing names
// just one of two performers. Require the full, distinctive main title,
// a literal shared credit and tight timing. Never infer a playlist identity.
func (m *Matcher) complementaryCredits(a, b Fingerprint) bool {
	if len(a.credits) == 1 {
		a, b = b, a
	}
	if len(a.Artists) != 2 || len(b.Artists) != 1 || len(a.credits) != 2 || len(b.credits) != 1 || len(a.Guests)+len(b.Guests) != 0 ||
		b.credits[0].name != a.credits[0].name && b.credits[0].name != a.credits[1].name ||
		len(a.Qualifiers)+len(b.Qualifiers) != 0 || a.Edition != "" || b.Edition != "" ||
		len(a.TitleTokens) < 3 || len(b.TitleTokens) <= len(a.TitleTokens) ||
		!slices.Equal(a.TitleTokens, b.TitleTokens[:len(a.TitleTokens)]) ||
		genericAlbum(m.NormMatchText(b.AlbumName)) || a.AlbumName != "" && !strings.EqualFold(a.AlbumName, b.AlbumName) ||
		a.Disc > 0 && b.Disc > 0 && a.Disc != b.Disc ||
		a.TrackNo > 0 && b.TrackNo > 0 && a.TrackNo != b.TrackNo ||
		a.Year > 0 && b.Year > 0 && a.Year != b.Year {
		return false
	}
	parts := suffix.Split(m.NormalizeInput(b.CleanTitle), 2)
	if len(parts) != 2 || parts[0] != m.NormalizeInput(a.CleanTitle) {
		return false
	}
	words, chars := 0, 0
	for _, w := range a.TitleTokens {
		if tokenWeight(w) >= 3 {
			words++
			chars += utf8.RuneCountInString(w)
		}
	}
	return words >= 2 && chars >= 10
}
