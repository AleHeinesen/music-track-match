package trackmatch

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
)

func sample(name string) Track {
	return Track{ID: "dest", Title: name, Artists: []string{"Nova"}, Album: "Lights", DurationMs: 180000}
}
func TestRecordingIdentity(t *testing.T) {
	m := Default()
	for _, pair := range [][2]string{
		{"Rain (Live)", "Snow (Live)"}, {"Rain (Acoustic)", "Snow (Acoustic)"}, {"X (伴奏版)", "Y (伴奏版)"}, {"Tea Funk (Alice Remix)", "Tea Funk (Bob Remix)"},
		{"Tea Funk (Live in Tokyo)", "Tea Funk (Live in Paris)"}, {"Tea Funk (Clean)", "Tea Funk (Explicit)"}, {"Tea Funk (降调版)", "Tea Funk (慢速版)"}, {"Tea Funk", "Tea Funk (Radio Edit)"}, {"Tea Funk", "Tea Funk (TV Size)"}, {"Tea Funk", "Tea Funk (Re-recorded)"},
		{"Symphony 1 Part 2", "Symphony 2 Part 1"}, {"Theme (Part I)", "Theme (Part II)"}, {"Tea Funk Vol1", "Tea Funk Vol2"}, {"Tea Funk", "Tea Funk 2"}, {"Love", "Love Will Tear Us Apart"}, {"You Love Me", "Me Love You"}, {"晴天 第三章", "晴天 第二章"}, {"Rain (Official Video)", "Snow (Official Video)"},
	} {
		a, b := sample(pair[0]), sample(pair[1])
		if r, ok := m.MatchTrack(a, []Track{b}); ok {
			t.Errorf("%q and %q accepted: %+v", a.Title, b.Title, r.Score)
		}
	}
	for _, pair := range [][2]string{
		{"Clean", "Clean"}, {"♥", "♥"}, {"Tea Funk", "TeaFunk"}, {"微风", "微风电影主题曲"}, {"XXX Tea Funk", "Tea Funk XXX"}, {"XXX Tea Funk", "Tea Funk YYY"}, {"Warm Sunset Tea Funk", "Tea Funk Summer Nights"}, {"Morning Tea Funk Evening", "Tea Funk"}, {"Tea Funk (01)", "Tea Funk (1)"}, {"Live and Let Die", "Live and Let Die"}, {"Tea Funk (现场版)", "Tea Funk (Live)"}, {"Blue Ocean With Red Sky", "Blue Ocean And Red Sky"},
	} {
		if _, ok := m.MatchTrack(sample(pair[0]), []Track{sample(pair[1])}); !ok {
			t.Errorf("%q missing", pair)
		}
	}
	if ok, _, _ := m.MatchTitleSimilarity("Wonderful Journey 1", nil, "Wonderful Journey 2", nil); ok {
		t.Error("number conflict bypass")
	}
	if ok, _, _ := m.MatchAlbumNameSimilarity("XXX Tea Funk", "Tea Funk YYY"); !ok {
		t.Error("missing album block")
	}
	if ok, _, _ := m.MatchAlbumNameSimilarity("Lights (Live)", "Lights (Studio)"); ok {
		t.Error("album editions collide")
	}
	if _, n, d := m.LongestCommonTokenBlock([]string{"さくら"}, []string{"sakura"}); n > d {
		t.Errorf("invalid block %d/%d", n, d)
	}
}
func TestEvidenceOrdering(t *testing.T) {
	m := Default()
	for _, x := range []struct {
		a, b  []string
		ratio float64
	}{
		{[]string{"Tanaka Kenji"}, []string{"Kenji Tanaka"}, 1},
		{[]string{"AC/DC"}, []string{"DC"}, 0}, {[]string{"AC/DC"}, []string{"ACDC"}, 1},
		{[]string{"Nova feat. Luna"}, []string{"Luna", "Nova"}, 1},
		{[]string{"し", "si"}, []string{"si", "shi"}, 1},
	} {
		if _, v := m.MatchArtistSets(x.a, x.b); v != x.ratio {
			t.Errorf("artists %v %v %f", x.a, x.b, v)
		}
	}
	a := sample("Tea Funk")
	want := func(label string, a, b, c Track) {
		b.ID = "a"
		c.ID = "z"
		for _, v := range [][]Track{{b, c}, {c, b}} {
			r, ok := m.MatchTrack(a, v)
			if !ok || r.Track.ID != "z" {
				t.Errorf("%s: %+v", label, r)
			}
		}
	}
	b, c := a, a
	b.DurationMs = 0
	c.DurationMs += 200
	want("missing duration", a, b, c)
	b, c = a, a
	b.Title = "Funk Tea"
	want("order", a, b, c)
	a.TrackNo = 4
	a.Year = 2022
	b, c = a, a
	b.TrackNo = 5
	b.Year = 2018
	want("edition", a, b, c)
	a.Artists = []string{"Nova", "Guest"}
	b, c = a, a
	b.Artists = []string{"Echo", "Guest"}
	c.Album = "Other"
	want("credits", a, b, c)
	if _, ok := m.MatchTrack(Track{Title: "爱"}, []Track{sample("爱")}); ok {
		t.Error("missing evidence")
	}
	a = sample("Tea Funk")
	b = a
	a.DurationMs = 200000
	b.DurationMs = 206100
	_, ab := m.MatchTrack(a, []Track{b})
	_, ba := m.MatchTrack(b, []Track{a})
	if ab != ba {
		t.Error("duration asymmetric")
	}
	if r := m.MatchFromAlbumTracks(m.BuildFingerprint(sample("Rain")), []Track{sample("Snow")}, 1, 2); len(r) > 0 {
		t.Errorf("unrelated same language: %v", r)
	}
}

type lookup struct {
	traces []string
	tracks map[string][]Track
	albums map[string][]Album
	pages  map[string]*AlbumPage
	fail   bool
}

func (p *lookup) SearchTracks(q string) ([]Track, error) {
	p.traces = append(p.traces, q)
	return p.tracks[q], nil
}
func (p *lookup) SearchAlbums(q string) ([]Album, error) {
	p.traces = append(p.traces, "A"+q)
	return p.albums[q], nil
}
func (p *lookup) GetAlbum(id string) (*AlbumPage, error) {
	p.traces = append(p.traces, "P"+id)
	if p.fail {
		return nil, errors.New("timeout")
	}
	return p.pages[id], nil
}

type auditMemory map[string]CachedAlbum

func (c auditMemory) GetAlbum(k string) (CachedAlbum, bool) { v, ok := c[k]; return v, ok }
func (c auditMemory) PutAlbum(k string, v CachedAlbum)      { c[k] = v }

func TestRecallAvoidsFalseStops(t *testing.T) {
	m := Default()
	a := sample("Tea Funk")
	a.Artists = []string{"Nova", "Guest"}
	b := a
	b.ID = "wrong"
	b.Artists = []string{"Echo", "Guest"}
	p := &lookup{tracks: map[string][]Track{"Tea Funk Nova": {b}, "Tea Funk Nova Guest": {a}}}
	if r, _ := m.Recall(p, a, 3); len(r) == 0 || r[0].Track.ID != "dest" || len(p.traces) != 2 {
		t.Errorf("early stop %v %v", p.traces, r)
	}
	for _, s := range []string{"Morning Tea Funk Evening", "Warm Sunset Tea Funk Late Night", "XXX Tea Funk"} {
		a = sample(s)
		a.Album = ""
		p = &lookup{tracks: map[string][]Track{"Tea Funk Nova": {sample("Tea Funk")}}}
		if r, _ := m.Recall(p, a, 3); len(r) == 0 || len(p.traces) > 5 {
			t.Errorf("missing core %v %v", p.traces, r)
		}
	}
}
func TestAlbumCacheIdentityAndErrors(t *testing.T) {
	m := Default()
	p := &lookup{albums: map[string][]Album{}, pages: map[string]*AlbumPage{}}
	opts := RecallOptions{AlbumCache: auditMemory{}}
	for _, v := range []string{"1", "2"} {
		a := sample("Tea Funk")
		a.ID = v
		a.Album = "Lights (Vol." + v + ")"
		al := Album{ID: v, Name: a.Album, Artists: a.Artists}
		p.albums[a.Album+" Nova"] = []Album{al}
		p.pages[v] = &AlbumPage{Album: al, Tracks: []Track{a}}
		p.fail = true
		if _, err := m.RecallWithOptions(p, a, opts); err == nil {
			t.Error("page error swallowed")
		}
		p.fail = false
		if r, _ := m.RecallWithOptions(p, a, opts); len(r) == 0 || r[0].Track.ID != v {
			t.Errorf("volume %s: %v %v", v, p.traces, r)
		}
		p.traces = nil
		if r, _ := m.RecallWithOptions(p, a, opts); len(r) == 0 || len(p.traces) != 0 {
			t.Errorf("warm: %v", p.traces)
		}
	}
}
func BenchmarkCatalogPage(b *testing.B) {
	a := sample("XXX Tea Funk")
	a.Artists = []string{"Nova", "Guest"}
	var tracks []Track
	for i := range 50 {
		v := a
		v.ID = fmt.Sprint(i)
		v.Title = "Tea Funk YYY"
		v.DurationMs += 1000
		tracks = append(tracks, v)
	}
	b.ReportAllocs()
	for b.Loop() {
		Default().RankCandidates(a, tracks, 3)
	}
}
func TestNoVersionOnlyEvidence(t *testing.T) {
	words := strings.Fields("X Y Rain Snow Sky Wind City Stars Stone Balloon Mountains Afterlight")
	for _, tag := range []string{"Live", "Remix", "Acoustic", "国语版", "伴奏版"} {
		for i, x := range words {
			for _, y := range words[i+1:] {
				suffix := " (" + tag + ")"
				if _, ok := Default().MatchTrack(sample(x+suffix), []Track{sample(y + suffix)}); ok {
					t.Errorf("matched %s and %s via %s", x, y, tag)
					break
				}
			}
		}
	}
}

func TestEditionAndIdentitySafety(t *testing.T) {
	m := Default()
	a := sample("Tea Funk (Live)")
	b := sample("Tea Funk (Live in Paris)")
	if r, ok := m.MatchTrack(a, []Track{b}); !ok || r.Score.Confident {
		t.Errorf("unknown edition %+v", r)
	}
	a = sample("Tea Funk")
	b = a
	b.ISRC = "US-ABC-22-00001"
	a.ISRC = "USABC2200002"
	if _, ok := m.MatchTrack(a, []Track{b}); ok {
		t.Error("conflicting recording codes")
	}
	a.ISRC = "USABC2200001"
	b.Title = "茶派对"
	if r, ok := m.MatchTrack(a, []Track{b}); !ok || !r.Score.SafeForWrite() {
		t.Errorf("recording codes %+v", r)
	}
	a = sample("XXX Tea Funk")
	b = sample("Tea Funk XXX")
	c := sample("XXX Funk Tea")
	c.ID = "c"
	if r, ok := m.MatchTrack(a, []Track{b, c}); !ok || !r.Score.SafeForWrite() {
		t.Errorf("reordered %+v", r)
	}
	a = sample("Tea Funk")
	b = sample("Tea Funk (Demo)")
	c = sample("Tea Funk (Live)")
	if _, ok := m.MatchTrack(a, []Track{b, c}); ok {
		t.Error("wrong version")
	}
}

func TestContextAndAmbiguity(t *testing.T) {
	m := Default()
	for _, title := range []string{"Live and Let Die", "Piano Man", "Keep Clean Today", "Live", "DJ Got Us Falling"} {
		f := m.BuildFingerprint(sample(title))
		if len(f.Qualifiers) != 0 || f.Rating != "" || len(f.TitleTokens) != len(strings.Fields(title)) {
			t.Errorf("lost words: %+v", f)
		}
	}
	for _, pair := range [][2]string{{"Rain (Live in Tokyo)", "Snow (Live in Tokyo)"}, {"Rain (Alice Remix)", "Snow (Alice Remix)"}, {"Nova (Live)", "Nova (Live in Tokyo)"}, {"Sea (feat. A)", "Sea (feat. B)"}, {"Love (Remastered)", "Love"}, {"One (Live)", "One (Live) (Explicit)"}} {
		r, ok := m.MatchTrack(sample(pair[0]), []Track{sample(pair[1])})
		if ok && r.Score.Confident {
			t.Errorf("unsafe versions %q: %+v", pair, r)
		}
	}
	a := sample("Tea Funk")
	x, y := a, a
	x.ID = "x"
	y.ID = "y"
	x.ISRC = "USABC2200001"
	y.ISRC = "USABC2200002"
	r := m.RankCandidates(a, []Track{x, y}, 1)
	if len(r) != 1 || !r[0].Score.Ambiguous || r[0].Score.SafeForWrite() {
		t.Errorf("competing recordings: %+v", r)
	}
	x, y = a, a
	x.Artists = []string{"Unknown Artist"}
	y.Artists = []string{"Unknown Artist"}
	if c, ok := m.MatchTrack(x, []Track{y}); ok && c.Score.Confident {
		t.Errorf("missing artists: %+v", c)
	}
	b := sample("译名")
	b.Aliases = []string{a.Title}
	if c, ok := m.MatchTrack(a, []Track{b}); !ok || !c.Score.Confident || c.Score.Path != "alias" {
		t.Errorf("alias: %+v", c)
	}
	b.Aliases = nil
	if c := m.MatchFromAlbumTracks(m.BuildFingerprint(a), []Track{b}, 1, 1); len(c) != 1 || c[0].Score.Confident || c[0].Score.SafeForWrite() {
		t.Errorf("pure translation: %+v", c)
	}
	a = sample("Tea Funk")
	b = sample("Tea Funk (feat. Luna)")
	a.Artists = []string{"Nova", "Luna"}
	if c, ok := m.MatchTrack(a, []Track{b}); !ok || !c.Score.SafeForWrite() {
		t.Errorf("guest: %+v", c)
	}
}

type pagedLookup struct {
	lookup
	next    int
	second  []Track
	failure error
}

func (p *pagedLookup) SearchTrackPage(q string, offset int) ([]Track, int, error) {
	p.traces = append(p.traces, fmt.Sprintf("%s/%d", q, offset))
	if offset > 0 {
		return p.second, 0, nil
	}
	return p.tracks[q], p.next, p.failure
}

func TestBoundedRetrieval(t *testing.T) {
	m := Default()
	a := sample("XXX Tea Funk")
	a.Album = ""
	p := &pagedLookup{}
	_, err := m.RecallWithOptions(p, a, RecallOptions{MaxCalls: 2})
	if err != nil || len(p.traces) != 2 {
		t.Fatalf("budget: %v %v", p.traces, err)
	}
	p = &pagedLookup{failure: ErrRateLimited}
	_, err = m.Recall(p, a, 3)
	if !errors.Is(err, ErrRateLimited) || len(p.traces) != 1 {
		t.Errorf("rate limit: %v %v", p.traces, err)
	}
	p = &pagedLookup{next: 30}
	b := a
	b.ID = "second"
	p.tracks = map[string][]Track{"XXX Tea Funk Nova": {a}}
	p.second = []Track{b}
	r, err := m.RecallWithOptions(p, a, RecallOptions{Verify: func(c Candidate) (bool, error) { return c.Track.ID == "second", nil }})
	if err != nil || len(r) != 1 || r[0].Track.ID != "second" || len(p.traces) != 2 {
		t.Errorf("resume: %v %v %v", r, p.traces, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	p.traces = nil
	if _, err := m.RecallWithOptions(p, a, RecallOptions{Context: ctx}); !errors.Is(err, context.Canceled) || len(p.traces) != 0 {
		t.Error("started canceled request")
	}
	p = &pagedLookup{}
	_, _ = m.RecallWithOptions(p, a, RecallOptions{MaxCalls: 2, Frequency: func(s string) float64 {
		if s == "xxx" {
			return .9
		}
		return 0
	}})
	if len(p.traces) != 2 || p.traces[1] != "Tea Funk Nova/0" {
		t.Errorf("frequency: %v", p.traces)
	}
}
func TestAlbumDetailMustMatchSearch(t *testing.T) {
	a := sample("Rain")
	a.Album = "Lights (Vol.1)"
	b := a
	b.Album = "Lights (Vol.2)"
	p := &lookup{albums: map[string][]Album{a.Album + " Nova": {{ID: "al", Name: a.Album, Artists: a.Artists}}}, pages: map[string]*AlbumPage{"al": {Album: Album{ID: "al", Name: b.Album, Artists: b.Artists}, Tracks: []Track{b}}}}
	if r, _ := Default().Recall(p, a, 3); len(r) != 0 {
		t.Errorf("contradictory detail: %+v", r)
	}
}

func BenchmarkMixedCatalogPage(b *testing.B) {
	a := sample("XXX Tea Funk")
	var rows []Track
	for i := range 50 {
		c := sample(fmt.Sprintf("Tea Funk %c", 'a'+i%26))
		c.ID = fmt.Sprint(i)
		c.DurationMs += i * 100
		if i%2 == 0 {
			c.Artists = []string{"Guest", "Echo"}
		}
		if i%5 == 0 {
			c.Title += " (Live)"
		}
		rows = append(rows, c)
	}
	b.ReportAllocs()
	for b.Loop() {
		Default().RankCandidates(a, rows, 3)
	}
}

func TestOrderAndMissingEvidenceAreNotEnough(t *testing.T) {
	m := Default()
	for _, pair := range [][2]string{{"Love Me Like You Do", "Do You Love Me Like"}, {"Love", "Love (Long Unrelated Part)"}, {"Rain - Alice Remix", "Rain - Bob Remix"}, {"Rain (Live in Sydney)", "Snow (Live in Sydney)"}} {
		if r, ok := m.MatchTrack(sample(pair[0]), []Track{sample(pair[1])}); ok && r.Score.SafeForWrite() {
			t.Errorf("unsafe order/edition: %v", pair)
		}
	}
	a := sample("Rain")
	b := a
	a.ISRC = "USABC2222222"
	b.ISRC = a.ISRC
	b.Artists = []string{"Echo"}
	b.Title = "Snow"
	if r, ok := m.MatchTrack(a, []Track{b}); ok && r.Score.Confident {
		t.Error("recording code overrode incompatible metadata")
	}
	if ok, _, _ := m.MatchAlbumNameSimilarity("Lights Vol.II", "Lights Vol.2"); !ok {
		t.Error("roman numeral")
	}
	if ok, _, _ := m.MatchTitleSimilarity("雨 第十二章", nil, "雨 第12章", nil); !ok {
		t.Error("Chinese numeral")
	}
}
func TestPooledAmbiguityCanBeResolved(t *testing.T) {
	a := sample("Tea Funk")
	a.Album = ""
	x, y := a, a
	x.ID = "x"
	y.ID = "y"
	x.ISRC = "USABC2200001"
	y.ISRC = "USABC2200002"
	x.DurationMs -= 1000
	y.DurationMs += 1000
	p := &lookup{tracks: map[string][]Track{"Tea Funk Nova": {x, y}, "Tea Funk": {x}}}
	if r, _ := Default().Recall(p, a, 3); len(r) == 0 || !r[0].Score.Ambiguous || r[0].Score.Confident {
		t.Errorf("per-page winner bypassed ambiguity: %+v", r)
	}
}

func TestMissingAlbumAndGroupPrefix(t *testing.T) {
	m := Default()
	for _, name := range []string{"未知专辑", "Unknown Album", "合辑"} {
		a := sample("Tea Funk")
		a.Album, a.TrackNo, a.DurationMs = name, 1, 0
		if r, ok := m.MatchTrack(a, []Track{a}); ok && (r.Score.Confident || r.Score.AlbumHit) {
			t.Errorf("generic album %q supplied evidence: %+v", name, r.Score)
		}
	}
	for _, tt := range []struct {
		title, want string
		artists     []string
	}{
		{"DC - Rain", "DC - Rain", []string{"AC/DC"}},
		{"AC/DC - Rain", "Rain", []string{"AC/DC"}},
		{"AC/DC & Nova - Rain", "Rain", []string{"AC/DC", "Nova"}},
		{"Nova/Luna - Rain", "Rain", []string{"Nova", "Luna"}},
	} {
		if got := m.StripArtistPrefix(tt.title, tt.artists); got != tt.want {
			t.Errorf("prefix %q: %q", tt.title, got)
		}
	}
}

func TestUncodedReleaseCannotJoinConflictingRecordings(t *testing.T) {
	a := sample("Tea Funk")
	a.ID = "a"
	x, y := a, a
	x.ID, x.ISRC = "x", "USABC2200001"
	y.ID, y.ISRC = "y", "USABC2200002"
	r := Default().RankCandidates(a, []Track{x, y, a}, 1)
	if len(r) != 1 || !r[0].Score.Ambiguous || r[0].Score.Confident {
		t.Fatalf("missing ISRC hid two competing recordings: %+v", r)
	}
}

func TestVerificationSkipsDifferentRecording(t *testing.T) {
	a := sample("Tea Funk")
	x, y, z := a, a, a
	x.ID, x.ISRC = "blocked", "USABC2200001"
	y.ID, y.ISRC, y.DurationMs = "other", "USABC2200002", 182000
	z.ID, z.ISRC, z.Album = "playable", x.ISRC, "Another Album"
	p := &lookup{tracks: map[string][]Track{"Tea Funk Nova": {x, y, z}}}
	var seen []string
	r, err := Default().RecallWithOptions(p, a, RecallOptions{Verify: func(c Candidate) (bool, error) {
		seen = append(seen, c.Track.ID)
		return c.Track.ID != "blocked", nil
	}})
	if err != nil || len(r) != 1 || r[0].Track.ID != "playable" || strings.Join(seen, ",") != "blocked,playable" || len(p.traces) != 1 {
		t.Fatalf("missed playable release: %v %v %v", r, seen, p.traces)
	}
}

func TestCatalogCanRecheckEnrichedMetadata(t *testing.T) {
	a := sample("Tea Funk")
	a.TrackNo = 1
	b := a
	b.DurationMs = 0
	p := &lookup{tracks: map[string][]Track{"Tea Funk Nova": {b}, "Tea Funk": {a}}}
	r, err := Default().RecallWithOptions(p, a, RecallOptions{Catalog: true, Verify: func(c Candidate) (bool, error) { return c.Score.SafeForWrite(), nil }})
	if err != nil || len(r) != 1 || r[0].Track.DurationMs != a.DurationMs {
		t.Fatalf("enriched catalog row never rechecked: %v %v", r, p.traces)
	}
}

func TestEditionSeparators(t *testing.T) {
	m := Default()
	for _, pair := range [][2]string{
		{"Dawn (Festival Extended)", "Dawn_Festival Extended"},
		{"Dawn (Festival Extended Inst.)", "Dawn_Festival Extended (Instrumental)"},
		{"Dawn (Alice Remix)", "Dawn_Alice Remix"},
	} {
		for _, p := range [][2]string{pair, {pair[1], pair[0]}} {
			if c, ok := m.MatchTrack(sample(p[0]), []Track{sample(p[1])}); !ok || !c.Score.SafeForWrite() {
				t.Errorf("same edition: %q: %+v", p, c.Score)
			}
		}
	}
	for _, pair := range [][2]string{
		{"Dawn (Alice Remix)", "Dawn_Bob Remix"},
		{"Dawn_Festival Extended", "Dawn"},
		{"Dawn_Alice Remix", "Dawn_Remix"},
		{"Dawn_Festival Extended", "Dawn_Festival Extended (Inst.)"},
		{"Dawn_Festival Extended", "Sunrise_Festival Extended"},
	} {
		if c, ok := m.MatchTrack(sample(pair[0]), []Track{sample(pair[1])}); ok && c.Score.Confident {
			t.Errorf("edition conflict: %q: %+v", pair, c.Score)
		}
	}
	if fp := m.BuildFingerprint(sample("Blue_Live and Let Die")); len(fp.Qualifiers) != 0 || len(fp.TitleTokens) != 5 {
		t.Errorf("ordinary words: %+v", fp)
	}
}
