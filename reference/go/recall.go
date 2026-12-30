package trackmatch

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"
)

// CachedAlbum holds the Stage-2 album tracklist lookup result for reuse across
// tracks belonging to the same album.
type CachedAlbum struct {
	Album    Album
	AlbumID  string
	AlbumSim float64
	Tier     int
	Tracks   []Track
}

// AlbumCache optionally caches Stage-2 album lookups (keyed by normalized
// full edition + artist credits + year) so subsequent tracks from the same album incur
// zero extra provider requests.
type AlbumCache interface {
	GetAlbum(key string) (CachedAlbum, bool)
	PutAlbum(key string, val CachedAlbum)
}

// RecallOptions configures optional behavior for RecallWithOptions.
type RecallOptions struct {
	// Limit caps the number of returned candidates (<= 0 uses Config.Recall.MaxMatchCandidates).
	Limit int
	// AlbumCache optionally caches Stage-2 album tracklist lookups across calls.
	AlbumCache AlbumCache
	Context    context.Context
	MaxCalls   int
	// Verify can reject a high-confidence recording and resume retrieval.
	Verify func(Candidate) (bool, error)
	// Frequency returns the fraction of catalog entries containing a token.
	Frequency func(string) float64
	Observe   func(RecallStats)
	// Catalog permits unavailable records for identity-only operations.
	Catalog bool
	// ReturnAlternatives includes weak candidates for manual inspection when verification fails.
	ReturnAlternatives bool
	// Reserve leaves time at the end of a deadline for playback verification.
	Reserve time.Duration
}

// MatchAlbumScored selects the highest-confidence matching album candidate.
func (m *Matcher) MatchAlbumScored(target Album, candidates []Album) (*Album, int, float64) {
	if strings.TrimSpace(target.Name) == "" {
		return nil, 0, 0
	}
	var best *Album
	bestTier := 0
	bestArtistRatio := 0.0
	bestNameSim := 0.0
	bestYear := false
	for i := range candidates {
		c := candidates[i]
		if c.ID == "" {
			continue
		}
		nameOK, nameSim, nameRunes := m.MatchAlbumNameSimilarity(target.Name, c.Name)
		if !nameOK {
			continue
		}
		artistHit, artistRatio := m.MatchArtistSets(target.Artists, c.Artists)
		yearHit := target.Year > 0 && c.Year > 0 && target.Year == c.Year
		tier := 0
		switch {
		case artistHit && artistRatio >= .8:
			tier = 3
		case yearHit:
			tier = 2
		case nameRunes >= 4:
			tier = 1
		default:
			continue
		}
		better := best == nil ||
			tier > bestTier ||
			(tier == bestTier && artistRatio > bestArtistRatio) ||
			(tier == bestTier && artistRatio == bestArtistRatio && (nameSim > bestNameSim || nameSim == bestNameSim && yearHit && !bestYear))
		if better {
			bestYear = yearHit
			cp := c
			best, bestTier, bestArtistRatio, bestNameSim = &cp, tier, artistRatio, nameSim
		}
	}
	return best, bestTier, bestNameSim
}

// Recall searches a provider using the default retrieval budget and confidence rules.
func (m *Matcher) Recall(provider Provider, target Track, limit int) ([]Candidate, error) {
	return m.RecallWithOptions(provider, target, RecallOptions{Limit: limit})
}

// PageProvider supplies a provider-specific cursor for one optional next page.
type PageProvider interface {
	SearchTrackPage(query string, offset int) ([]Track, int, error)
}

var ErrUnsupported = errors.New("unsupported search")
var ErrRateLimited = errors.New("rate limited")

type RecallStats struct {
	Calls, Candidates, Verified int
	Failures, Unsupported       int
	RateLimited                 bool
	Cached, BudgetExhausted     bool
	Elapsed                     time.Duration
	Path                        string
}

type retrieval struct {
	m        *Matcher
	p        Provider
	opts     RecallOptions
	fp       Fingerprint
	ctx      context.Context
	stats    RecallStats
	pool     map[string]Candidate
	seen     map[string]bool
	rejected map[string]bool
	err      error
	next     int
	first    string
	hasRows  bool
}

func (r *retrieval) permit() bool {
	if r.ctx.Err() != nil || errors.Is(r.err, ErrRateLimited) {
		return false
	}
	if deadline, ok := r.ctx.Deadline(); ok && time.Until(deadline) <= r.opts.Reserve {
		r.stats.BudgetExhausted = true
		return false
	}
	if r.stats.Calls >= r.opts.MaxCalls {
		r.stats.BudgetExhausted = true
		return false
	}
	r.stats.Calls++
	return true
}
func (r *retrieval) failed(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, ErrUnsupported) {
		r.stats.Unsupported++
		return true
	}
	r.stats.Failures++
	if !r.stats.RateLimited {
		r.err = err
	}
	if errors.Is(err, ErrRateLimited) {
		r.stats.RateLimited = true
	}
	return true
}
func (r *retrieval) merge(rows map[string]Candidate, query string) {
	for _, v := range rows {
		v.Query = query
		id := v.Track.ID
		if prev, ok := r.pool[id]; !ok || v.Score.BetterThan(prev.Score) {
			// Write eligibility may change when a later result fills in metadata.
			// A rejected stream for this ID does not need another network probe.
			if r.opts.Catalog && r.rejected[id] && !sameMetadata(prev.Track, v.Track) {
				delete(r.rejected, id)
			}
			r.pool[id] = v
		}
	}
	r.stats.Candidates = len(r.pool)
}

// Decide on the pooled order before truncating or probing playback.
func (r *retrieval) pick(final bool) []Candidate {
	if len(r.pool) == 0 || r.ctx.Err() != nil {
		return nil
	}
	ranked := sortAndCap(r.pool, 0)
	if r.opts.Verify == nil {
		if !final && (!ranked[0].Score.Confident || !ranked[0].Score.Playable && !r.opts.Catalog) {
			return nil
		}
		return ranked[:min(len(ranked), r.opts.Limit)]
	}
	for _, v := range ranked {
		if r.ctx.Err() != nil || r.stats.Verified >= r.opts.Limit || r.stats.RateLimited {
			break
		}
		if !v.Score.Confident || r.rejected[v.Track.ID] {
			continue
		}
		r.stats.Verified++
		ok, err := r.opts.Verify(v)
		if !r.failed(err) && ok {
			return []Candidate{v}
		}
		r.rejected[v.Track.ID] = true
	}
	if final && r.opts.ReturnAlternatives {
		var out []Candidate
		for _, v := range ranked {
			if !v.Score.Confident && !r.rejected[v.Track.ID] {
				out = append(out, v)
				if len(out) >= r.opts.Limit {
					break
				}
			}
		}
		if len(out) > 0 {
			return out
		}
	}
	return nil
}

func (r *retrieval) tracks(q string, offset int) []Candidate {
	q = strings.Join(strings.Fields(q), " ")
	if q == "" || r.seen[strings.ToLower(q)] && offset == 0 || !r.permit() {
		return nil
	}
	r.seen[strings.ToLower(q)] = true
	var rows []Track
	var err error
	var next int
	if page, ok := r.p.(PageProvider); ok {
		rows, next, err = page.SearchTrackPage(q, offset)
	} else {
		rows, err = r.p.SearchTracks(q)
	}
	if r.failed(err) || r.ctx.Err() != nil {
		return nil
	}
	r.hasRows = r.hasRows || len(rows) > 0
	hits := r.m.scoreRows(r.fp, rows, 0)
	if next > 0 && offset == 0 && r.first == "" && (len(hits) > 0 || len(rows) > 0 && r.stats.Calls == 1) {
		r.first = q
		r.next = next
	}
	r.merge(hits, q)
	return r.pick(false)
}

func (r *retrieval) album(target Album, key string, warm bool) []Candidate {
	var cached CachedAlbum
	cache := r.opts.AlbumCache
	if warm {
		if cache == nil {
			return nil
		}
		v, ok := cache.GetAlbum(key)
		if !ok || v.AlbumID == "" || v.AlbumID != v.Album.ID || len(v.Tracks) == 0 {
			return nil
		}
		_, tier, sim := r.m.MatchAlbumScored(target, []Album{v.Album})
		if tier < 2 {
			return nil
		}
		cached = v
		cached.Tier = tier
		cached.AlbumSim = sim
		r.stats.Cached = true
	} else {
		if r.stats.Cached {
			return nil
		}
		queries := []string{target.Name}
		if len(target.Artists) > 0 {
			queries = append([]string{target.Name + " " + target.Artists[0]}, queries...)
		}
		var albums []Album
		var best *Album
		var tier int
		var sim float64
		for _, q := range queries {
			if !r.permit() {
				return nil
			}
			found, err := r.p.SearchAlbums(q)
			if errors.Is(err, ErrUnsupported) {
				r.failed(err)
				r.stats.Calls--
				return nil
			}
			if r.failed(err) {
				continue
			}
			albums = append(albums, found...)
			best, tier, sim = r.m.MatchAlbumScored(target, albums)
			if tier == 3 && sim >= .95 {
				break
			}
		}
		if best == nil || tier < 2 || !r.permit() {
			return nil
		}
		page, err := r.p.GetAlbum(best.ID)
		if r.failed(err) || page == nil || len(page.Tracks) == 0 || r.ctx.Err() != nil {
			return nil
		}
		detail := page.Album
		if detail.ID != "" && detail.ID != best.ID {
			return nil
		}
		detail.ID = best.ID
		if detail.Name == "" {
			detail.Name = best.Name
		}
		if len(detail.Artists) == 0 {
			detail.Artists = best.Artists
		}
		if detail.Year == 0 {
			detail.Year = best.Year
		}
		detail.Count = max(detail.Count, best.Count)
		_, tier, sim = r.m.MatchAlbumScored(target, []Album{detail})
		if tier < 2 {
			return nil
		}
		cached = CachedAlbum{Album: detail, AlbumID: detail.ID, AlbumSim: sim, Tier: tier, Tracks: page.Tracks}
		if cache != nil && tier == 3 && len(page.Tracks) >= detail.Count {
			cache.PutAlbum(key, cached)
		}
	}
	// Never transfer album evidence across conflicting IDs or editions.
	var rows []Track
	for _, t := range cached.Tracks {
		if t.AlbumID != "" && t.AlbumID != cached.AlbumID {
			continue
		}
		if t.Album != "" && t.Album != cached.Album.Name {
			if ok, _, _ := r.m.MatchAlbumNameSimilarity(cached.Album.Name, t.Album); !ok {
				continue
			}
		}
		rows = append(rows, t)
	}
	sim := cached.AlbumSim
	if cached.Tier < 3 {
		sim = 0
	}
	hits := r.m.scoreRows(r.fp, rows, sim)
	if len(hits) == 0 && cached.Tier == 3 && cached.Album.Count > 0 && len(rows) == cached.Album.Count {
		hits = map[string]Candidate{}
		for _, v := range r.m.translatedTrack(r.fp, rows, sim) {
			hits[v.Track.ID] = v
		}
	}
	r.merge(hits, "album")
	return r.pick(false)
}

// RecallWithOptions ranks cached, artist, album, phrase and page results in
// one pool. The call budget bounds remote work even for adversarial titles.
func (m *Matcher) RecallWithOptions(p Provider, t Track, opts RecallOptions) (result []Candidate, err error) {
	if p == nil || strings.TrimSpace(t.Title) == "" {
		return nil, nil
	}
	if opts.Context == nil {
		opts.Context = context.Background()
	}
	if opts.MaxCalls <= 0 {
		opts.MaxCalls = max(1, m.Tables.Config.Recall.MaxProviderCalls)
	}
	if opts.Limit <= 0 {
		opts.Limit = max(1, m.Tables.Config.Recall.MaxMatchCandidates)
	}
	r := retrieval{p: p, m: m, fp: m.BuildFingerprint(t), ctx: opts.Context, opts: opts, pool: map[string]Candidate{}, seen: map[string]bool{}, rejected: map[string]bool{}}
	if len(r.fp.TitleTokens) == 0 {
		return nil, nil
	}
	if opts.Observe != nil {
		start := time.Now()
		defer func() {
			r.stats.Elapsed = time.Since(start)
			if len(result) > 0 {
				r.stats.Path = result[0].Score.Path
			}
			opts.Observe(r.stats)
		}()
	}
	if err := r.ctx.Err(); err != nil {
		return nil, err
	}
	title := r.fp.CleanTitle
	var artists []string
	for _, a := range t.Artists {
		if s := strings.TrimSpace(a); !unknownCredit(m.NormMatchText(s)) {
			artists = append(artists, s)
		}
	}
	lead := ""
	if len(artists) > 0 {
		lead = artists[0]
	}
	album := Album{Name: r.fp.AlbumName, Artists: artists, Year: t.Year}
	if t.AlbumArtist != "" {
		album.Artists = []string{t.AlbumArtist}
	}
	keys := slices.Clone(album.Artists)
	for i, v := range keys {
		keys[i] = m.NormalizeInput(v)
	}
	slices.Sort(keys)
	key := m.NormalizeInput(album.Name) + "\x00" + strings.Join(keys, "\x00") + "\x00" + strconv.Itoa(t.Year)
	if album.Name != "" {
		if out := r.album(album, key, true); out != nil {
			return out, nil
		}
	}
	first := title + " " + lead
	if lead == "" {
		first = title + " " + album.Name
	}
	if out := r.tracks(first, 0); out != nil {
		return out, nil
	}
	if len(artists) > 1 {
		if out := r.tracks(title+" "+strings.Join(artists[:min(len(artists), 3)], " "), 0); out != nil {
			return out, nil
		}
	}
	// An incomplete listing may name the second artist as the sole credit
	// in the destination catalog. Try that before shortening the title.
	if len(artists) == 2 && album.Name == "" && len(r.fp.TitleTokens) >= 3 {
		if out := r.tracks(title+" "+artists[1], 0); out != nil {
			return out, nil
		}
	}
	// A failed quality probe on a relevant first page is a reason to page.
	if r.next > 0 && (len(r.rejected) > 0 || len(r.pool) > 0 && r.opts.Verify == nil) {
		if out := r.tracks(r.first, r.next); out != nil {
			return out, nil
		}
		r.next = 0
	}
	// Whole script runs are more selective than short windows. Query
	// the CJK name before spending the remaining budget on album pages.
	cjk, other := bilingualParts(title)
	if (!r.hasRows || album.Name == "") && len([]rune(cjk)) >= 2 {
		if out := r.tracks(cjk+" "+lead, 0); out != nil {
			return out, nil
		}
	}
	phrases := m.rankPhrases(title, opts.Frequency)
	if len(phrases) > 0 && len(strings.Fields(title)) >= 3 && !translated(title, "") && len(r.pool) == 0 {
		if out := r.tracks(phrases[0]+" "+lead, 0); out != nil {
			return out, nil
		}
	}
	if album.Name != "" {
		if out := r.album(album, key, false); out != nil {
			return out, nil
		}
	}
	queries := []string{}
	if len(r.rejected) > 0 || len(phrases) == 0 {
		queries = append(queries, title)
	}
	for _, a := range t.Aliases[:min(2, len(t.Aliases))] {
		if len(m.parseAlias(a).TitleTokens) > 0 {
			queries = append(queries, a+" "+lead)
		}
	}
	if len([]rune(cjk)) >= 2 {
		queries = append(queries, cjk+" "+lead)
	}
	if other != "" && len([]rune(other)) >= m.Tables.Config.Recall.MinFallbackPhraseRunes {
		queries = append(queries, other+" "+lead)
	}
	for _, q := range phrases {
		queries = append(queries, q+" "+lead)
	}
	queries = append(queries, title)
	if album.Name != "" {
		queries = append(queries, title+" "+album.Name)
	}
	queries = append(queries, t.Title)
	for i, q := range queries {
		if i == 0 && r.next > 0 && len(r.pool) > 0 {
			if out := r.tracks(r.first, r.next); out != nil {
				return out, nil
			}
		}
		if out := r.tracks(q, 0); out != nil {
			return out, nil
		}
	}
	if err := r.ctx.Err(); err != nil {
		return nil, err
	}
	if r.next > 0 && len(r.pool) == 0 {
		if out := r.tracks(r.first, r.next); out != nil {
			return out, nil
		}
	}
	if err := r.ctx.Err(); err != nil {
		return nil, err
	}
	if out := r.pick(true); out != nil {
		return out, nil
	}
	return nil, r.err
}
