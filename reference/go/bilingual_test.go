package trackmatch

import (
	"slices"
	"testing"
)

func TestBilingualTitle(t *testing.T) {
	m := Default()
	for _, tc := range []struct{ main, alias, joined string }{
		{"星空", "Night Sky", "星空 Night Sky"},
		{"星空", "Night Sky", "Night Sky（星空）"},
		{"風之聲", "Echoes", "风之声ＥＣＨＯＥＳ"},
		{"青い空", "Blue Sky", "青い空 - Blue Sky"},
		{"Silent Rain", "소나기", "Silent Rain【소나기】"},
		{"灯塔 · 序", "Beacon Prelude", "灯塔 · 序 Beacon Prelude"},
		{"终章", "Finale", "终章 (Finale)"},
	} {
		a, b := sample(tc.main), sample(tc.joined)
		a.Aliases = []string{"Unrelated", tc.alias}
		a.DurationMs -= 975
		for _, pair := range [][2]Track{{a, b}, {b, a}} {
			s, ok := m.CompareFingerprints(m.BuildFingerprint(pair[0]), pair[1], 0)
			if !ok || s.Path != "title-alias" || !s.Confident || !s.SafeForWrite() {
				t.Errorf("%q -> %q: %+v", pair[0].Title, pair[1].Title, s)
			}
		}
	}
}

func TestBilingualTitleRequiresEvidence(t *testing.T) {
	m := Default()
	for label, change := range map[string]func(*Track, *Track){
		"absent":        func(a, b *Track) { a.Aliases = nil },
		"wrong":         func(a, b *Track) { a.Aliases = []string{"Starry Night"} },
		"two aliases":   func(a, b *Track) { a.Aliases = []string{"Night", "Sky"} },
		"partial":       func(a, b *Track) { b.Title += " Prelude" },
		"extra edition": func(a, b *Track) { b.Title += " (Live)" },
		"alias version": func(a, b *Track) { a.Aliases = []string{"Night Sky (Live)"} },
		"partial credits": func(a, b *Track) {
			a.Title = "Dream Under Water"
			a.Aliases = []string{"水下之梦"}
			a.Artists = []string{"Nova", "Echo"}
			b.Title = "Dream Under Water - 水下之梦"
		},
		"guest":            func(a, b *Track) { a.Aliases = []string{"Night Sky (feat. Echo)"} },
		"part":             func(a, b *Track) { b.Title += " Part II" },
		"isrc":             func(a, b *Track) { a.ISRC, b.ISRC = "USABC2400011", "USABC2400012" },
		"credit":           func(a, b *Track) { b.Artists = []string{"Echo"} },
		"timing":           func(a, b *Track) { b.DurationMs += 8000 },
		"unknown duration": func(a, b *Track) { b.DurationMs = 0 },
		"position":         func(a, b *Track) { a.TrackNo, b.TrackNo = 1, 2 },
		"disc":             func(a, b *Track) { a.Disc, b.Disc = 1, 2 },
		"rating":           func(a, b *Track) { a.ContentRating, b.ContentRating = "clean", "explicit" },
		"same script":      func(a, b *Track) { a.Title = "Moon"; b.Title = "Moon Night Sky" },
		"alias limit":      func(a, b *Track) { a.Aliases = append(make([]string, 8), "Night Sky") },
	} {
		a, b := sample("星空"), sample("星空 Night Sky")
		a.Aliases = []string{"Night Sky"}
		change(&a, &b)
		for _, pair := range [][2]Track{{a, b}, {b, a}} {
			if s, ok := m.CompareFingerprints(m.BuildFingerprint(pair[0]), pair[1], 0); ok && (s.Confident || s.SafeForWrite()) {
				t.Errorf("%s: %q -> %q: %+v", label, pair[0].Title, pair[1].Title, s)
			}
		}
	}
}

func TestBilingualSearchBudget(t *testing.T) {
	m := Default()
	for _, title := range []string{"星空 Night Sky", "Night Sky（星空）", "星空Night Sky"} {
		a, b := sample(title), sample("星空")
		b.Aliases = []string{"Night Sky"}
		p := &lookup{tracks: map[string][]Track{"星空 Nova": {b}}}
		r, err := m.RecallWithOptions(p, a, RecallOptions{MaxCalls: 2})
		if err != nil || len(r) != 1 || !r[0].Score.Confident || !slices.Equal(p.traces, []string{title + " Nova", "星空 Nova"}) {
			t.Errorf("%q: traces=%v result=%+v err=%v", title, p.traces, r, err)
		}
		p.traces = nil
		if r, _ := m.RecallWithOptions(p, a, RecallOptions{MaxCalls: 1}); len(r) > 0 || len(p.traces) != 1 {
			t.Errorf("budget: %v", p.traces)
		}
	}
}

func TestBilingualPlaybackAndWriteEvidence(t *testing.T) {
	m := Default()
	a, b := sample("星空 Night Sky"), sample("星空")
	b.Aliases = []string{"Night Sky"}
	a.Album, b.Album = "", ""
	p := &lookup{tracks: map[string][]Track{"星空 Nova": {b}}}
	r, err := m.RecallWithOptions(p, a, RecallOptions{MaxCalls: 2})
	if err != nil || len(r) != 1 || !r[0].Score.Confident || r[0].Score.SafeForWrite() {
		t.Fatalf("search without album: %+v %v", r, err)
	}
	b.ID = "a"
	c := b
	c.ID = "b"
	b.ISRC, c.ISRC = "USABC2400011", "USABC2400012"
	if r, ok := m.MatchTrack(a, []Track{b, c}); !ok || !r.Score.Ambiguous || r.Score.Confident || r.Score.SafeForWrite() {
		t.Errorf("competing recordings: %+v", r)
	}
}

// A long primary title can meet the usual overlap threshold all by itself.
// A conflicting translation or movement still requires manual review.
func TestBilingualConflictCannotFallBackToOverlap(t *testing.T) {
	m := Default()
	for _, tc := range []struct{ main, alias, joined string }{
		{"Dream Under Water", "水下之梦", "Dream Under Water 夜光灯"},
		{"Dream Under Water", "水下之梦", "Dream Under Water 水下之梦 II"},
		{"水下之梦 · 一", "Dream Under Water I", "水下之梦 · 一 Dream Under Water II"},
		{"Dream Under Water", "水下之梦", "别的歌 (Dream Under Water)"},
	} {
		a, b := sample(tc.main), sample(tc.joined)
		a.Aliases = []string{tc.alias}
		for _, pair := range [][2]Track{{a, b}, {b, a}} {
			if s, ok := m.CompareFingerprints(m.BuildFingerprint(pair[0]), pair[1], 0); ok && s.Confident {
				t.Errorf("%q -> %q: %+v", pair[0].Title, pair[1].Title, s)
			}
		}
	}
}

func TestBilingualSearchUsesBothNamesAndKeepsFullEvidence(t *testing.T) {
	m := Default()
	a, b := sample("星空 Night Sky"), sample("Night Sky")
	a.Album, b.Album = "", ""
	b.Aliases = []string{"星空"}
	p := &lookup{tracks: map[string][]Track{"Night Sky Nova": {b}}}
	r, err := m.RecallWithOptions(p, a, RecallOptions{MaxCalls: 3})
	if err != nil || len(r) != 1 || !r[0].Score.Confident || r[0].Score.Path != "title-alias" || len(p.traces) != 3 {
		t.Errorf("other name: %v, %+v, %v", p.traces, r, err)
	}
	p = &lookup{tracks: map[string][]Track{"星空 Nova": {sample("星空")}}}
	if r, _ := m.RecallWithOptions(p, a, RecallOptions{MaxCalls: 3}); len(r) > 0 && r[0].Score.Confident {
		t.Errorf("short search substituted the original input: %+v", r)
	}
}

func TestDescriptiveAliasesAreNotConflictingTranslations(t *testing.T) {
	m := Default()
	for _, note := range []string{"TV动画《夏日》配乐", "电视剧《南方》片尾曲", "电影《夜空》主题曲"} {
		a, b := sample("Next To You (在你身边)"), sample("Next To You")
		b.Aliases = []string{note}
		p := &lookup{}
		if _, err := m.Recall(p, b, 1); err != nil || slices.Contains(p.traces, note+" Nova") {
			t.Errorf("searched a usage note: %v %v", p.traces, err)
		}
		for _, pair := range [][2]Track{{a, b}, {b, a}} {
			s, ok := m.CompareFingerprints(m.BuildFingerprint(pair[0]), pair[1], 0)
			if !ok || !s.Confident || s.Path == "title-alias" {
				t.Errorf("annotation %q changed primary comparison: %+v", note, s)
			}
		}
	}
}

func TestArtistNameAcrossCJKForms(t *testing.T) {
	m := Default()
	for _, form := range []string{"譲", "讓", "让"} {
		if !m.MatchSingleArtistName("久石让", "久石"+form) {
			t.Errorf("unrecognized credit form %q", form)
		}
	}
	if m.MatchSingleArtistName("久石让", "久石誠") {
		t.Error("distinct credit accepted")
	}
}
