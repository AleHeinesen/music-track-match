package trackmatch

import "testing"

func TestAttributionAndIncompleteCredits(t *testing.T) {
	m := Default()
	accordion := Track{ID: "a", Title: "【手风琴】Octopath Traveler - Primrose, the Dancer", Artists: []string{"风流先森"}, Album: "【手风琴】八方旅人", DurationMs: 184398}
	credited := accordion
	credited.ID, credited.Title, credited.DurationMs = "b", accordion.Title+"（翻自 西木康智）", 184362
	short := Track{ID: "x", Title: "Lullaby of the Moon", Artists: []string{"Elsie Lovelock", "David Vitas"}, DurationMs: 235000}
	single := Track{ID: "y", Title: short.Title + " - Orchestral Diana Theme", Artists: []string{"David Vitas"}, Album: "Celestial Legends - Single", DurationMs: 235546}
	album := single
	album.ID, album.Album, album.DurationMs = "z", "Celestial Legends", 228884
	check := func(a, b Track, want bool) {
		t.Helper()
		for _, p := range [][2]Track{{a, b}, {b, a}} {
			v, ok := m.MatchTrack(p[0], []Track{p[1]})
			if (ok && v.Score.Confident) != want || v.Score.SafeForWrite() {
				t.Errorf("%q vs %q (%s %s): want playback=%v, no automatic write, got %+v", p[0].Title, p[1].Title, p[0].Album, p[1].Album, want, v.Score)
			}
		}
	}
	check(accordion, credited, true)
	wrongPosition, positioned := credited, accordion
	positioned.TrackNo, wrongPosition.TrackNo = 1, 2
	check(positioned, wrongPosition, false)
	otherCredit := credited
	otherCredit.Title = accordion.Title + "（翻自 另一作者）"
	check(credited, otherCredit, false)
	check(short, single, true)
	check(short, album, false)
	hydrated := short
	hydrated.Album = single.Album
	check(hydrated, single, true)
	for _, name := range []string{" (Cover)", " (Live)", "（翻唱 西木康智）", "（翻自 风流先森）", "（翻自 西木康智 Live）"} {
		b := credited
		b.Title = accordion.Title + name
		check(accordion, b, false)
	}
	for _, variant := range []func(*Track){
		func(v *Track) { v.Artists = []string{"A different performer"} },
		func(v *Track) { v.Album = "" },
		func(v *Track) { v.Album = "Another album" },
		func(v *Track) { v.DurationMs = 0 },
		func(v *Track) { v.DurationMs += 1500 },
	} {
		b := credited
		variant(&b)
		check(accordion, b, false)
	}
	for _, variant := range []func(*Track){
		func(v *Track) { v.Artists = []string{"Someone", "David Vitas"} },
		func(v *Track) { v.Title += " (Instrumental)" },
		func(v *Track) { v.Title += " (Remix)" },
		func(v *Track) { v.Title = short.Title + " and Stars" },
		func(v *Track) { v.DurationMs = 0 },
		func(v *Track) { v.DurationMs += 1000 },
	} {
		b := single
		variant(&b)
		check(short, b, false)
	}
	other := short
	other.Album = "Unrelated"
	check(other, single, false)
	rival := single
	rival.ID, rival.Title = "r", short.Title+" - Alternative Theme"
	if v, ok := m.MatchTrack(short, []Track{single, rival}); !ok || v.Score.Confident || !v.Score.Ambiguous {
		t.Errorf("subtitle tie: %+v", v)
	}
	if v, ok := m.MatchTrack(short, []Track{album, single}); !ok || !v.Score.Confident || v.Track.ID != single.ID {
		t.Errorf("timing: %+v", v)
	}
	exact := album
	exact.ID = "exact"
	if v, ok := m.MatchTrack(exact, []Track{single, album}); !ok || !v.Score.SafeForWrite() || v.Track.ID != album.ID {
		t.Errorf("counterpart: %+v", v)
	}
}

func TestRecallMissingLeadCredit(t *testing.T) {
	a := Track{Title: "Lullaby of the Moon", Artists: []string{"Elsie Lovelock", "David Vitas"}, DurationMs: 235000}
	b := Track{ID: "single", Title: a.Title + " - Orchestral Diana Theme", Artists: []string{"David Vitas"}, Album: "Celestial Legends - Single", DurationMs: 235546}
	p := &lookup{tracks: map[string][]Track{a.Title + " David Vitas": {b}}}
	rows, err := Default().RecallWithOptions(p, a, RecallOptions{MaxCalls: 3})
	if err != nil || len(rows) != 1 || rows[0].Track.ID != b.ID || !rows[0].Score.Confident {
		t.Fatalf("recall %v %v %v", p.traces, rows, err)
	}
}
