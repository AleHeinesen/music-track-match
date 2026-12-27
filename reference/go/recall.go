package trackmatch

import (
	"strings"
)

// CachedAlbum holds the Stage-2 album tracklist lookup result for reuse across
// tracks belonging to the same album.
type CachedAlbum struct {
	AlbumID  string
	AlbumSim float64
	Tier     int
	Tracks   []Track
}

// AlbumCache optionally caches Stage-2 album lookups (keyed by normalized
// album name + primary artist) so subsequent tracks from the same album incur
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
}

func hasStrongPlayableMatch(byID map[string]Candidate) bool {
	for _, rc := range byID {
		if rc.Score.Tier >= 2 && rc.Score.Playable {
			return true
		}
	}
	return false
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
	for i := range candidates {
		c := candidates[i]
		if c.ID == "" {
			continue
		}
		nameOK, nameSim, nameRunes := m.MatchAlbumNameSimilarity(target.Name, c.Name)
		if !nameOK {
			continue
		}
		artistHit := len(target.Artists) == 0
		artistRatio := 0.0
		if !artistHit {
			artistHit, artistRatio = m.MatchArtistSets(target.Artists, c.Artists)
		}
		yearHit := target.Year > 0 && c.Year > 0 && target.Year == c.Year
		tier := 0
		switch {
		case artistHit:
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
			(tier == bestTier && artistRatio == bestArtistRatio && nameSim > bestNameSim)
		if better {
			cp := c
			best, bestTier, bestArtistRatio, bestNameSim = &cp, tier, artistRatio, nameSim
		}
	}
	return best, bestTier, bestNameSim
}

// Recall executes the 3-stage probability-ordered early-stopping recall funnel
// defined in SPEC.md Section 6 against provider.
func (m *Matcher) Recall(provider Provider, target Track, limit int) ([]Candidate, error) {
	return m.RecallWithOptions(provider, target, RecallOptions{Limit: limit})
}

// RecallWithOptions executes the 3-stage recall funnel with optional album
// tracklist caching and result limit.
func (m *Matcher) RecallWithOptions(provider Provider, target Track, opts RecallOptions) ([]Candidate, error) {
	rawTitle := strings.TrimSpace(target.Title)
	if rawTitle == "" || provider == nil {
		return nil, nil
	}
	limit := opts.Limit
	if limit <= 0 {
		limit = m.Tables.Config.Recall.MaxMatchCandidates
	}
	tf := m.BuildFingerprint(target)
	title := tf.CleanTitle
	var artistNames []string
	for _, a := range target.Artists {
		if n := strings.TrimSpace(a); n != "" {
			artistNames = append(artistNames, n)
		}
	}
	album := tf.AlbumName

	seenQuery := map[string]bool{}
	uniqueQueries := func(raw []string) []string {
		var out []string
		for _, q := range raw {
			q = strings.TrimSpace(q)
			if q != "" && !seenQuery[q] {
				seenQuery[q] = true
				out = append(out, q)
			}
		}
		return out
	}

	var lastErr error
	succeeded := false
	byID := map[string]Candidate{}
	merge := func(cands []Candidate) {
		for _, rc := range cands {
			prev, exists := byID[rc.Track.ID]
			if !exists || rc.Score.BetterThan(prev.Score) {
				byID[rc.Track.ID] = rc
			}
		}
	}
	runTrackQueries := func(queries []string) bool {
		for _, q := range queries {
			tracks, err := provider.SearchTracks(q)
			if err != nil {
				lastErr = err
				continue
			}
			succeeded = true
			merge(m.rankCandidatesWithFP(tf, tracks, 0, limit))
			if hasStrongPlayableMatch(byID) {
				return true
			}
		}
		return false
	}

	// Stage 1: Highest-probability fast path (full clean title + artist).
	var stage1 []string
	if len(artistNames) > 0 {
		stage1 = append(stage1, title+" "+artistNames[0])
		if len(artistNames) > 1 {
			stage1 = append(stage1, title+" "+strings.Join(artistNames[:min(3, len(artistNames))], " "))
		}
	} else if album != "" {
		stage1 = append(stage1, title+" "+album)
	} else {
		stage1 = append(stage1, title)
	}
	if runTrackQueries(uniqueQueries(stage1)) {
		return sortAndCap(byID, limit), nil
	}

	// Stage 2: Album tracklist lookup (with optional cache across tracks on the same album).
	if album != "" {
		artistKey := ""
		if len(artistNames) > 0 {
			artistKey = m.NormMatchText(artistNames[0])
		}
		cacheKey := m.NormMatchText(album) + "|" + artistKey
		var cached CachedAlbum
		hit := false
		if opts.AlbumCache != nil {
			cached, hit = opts.AlbumCache.GetAlbum(cacheKey)
		}
		if !hit {
			var albumQueries []string
			if len(artistNames) > 0 {
				albumQueries = append(albumQueries, album+" "+artistNames[0])
			}
			albumQueries = append(albumQueries, album)
			targetAlbum := Album{Name: album, Artists: target.Artists, Year: target.Year}
			var bestAlbum *Album
			bestTier := 0
			bestSim := 0.0
			for _, aq := range albumQueries {
				albums, err := provider.SearchAlbums(aq)
				if err != nil {
					lastErr = err
					continue
				}
				succeeded = true
				if cand, tier, sim := m.MatchAlbumScored(targetAlbum, albums); cand != nil && tier > bestTier {
					bestAlbum, bestTier, bestSim = cand, tier, sim
					if bestTier >= 3 {
						break
					}
				}
			}
			if bestAlbum != nil {
				if page, err := provider.GetAlbum(bestAlbum.ID); err == nil && page != nil && len(page.Tracks) > 0 {
					sim := bestSim
					if ok, s, _ := m.MatchAlbumNameSimilarity(album, page.Album.Name); ok {
						sim = s
					}
					cached = CachedAlbum{
						AlbumID:  bestAlbum.ID,
						AlbumSim: sim,
						Tier:     bestTier,
						Tracks:   page.Tracks,
					}
				}
			}
			if opts.AlbumCache != nil {
				opts.AlbumCache.PutAlbum(cacheKey, cached)
			}
		}
		if len(cached.Tracks) > 0 {
			succeeded = true
			if cached.Tier >= 2 {
				merge(m.MatchFromAlbumTracks(tf, cached.Tracks, cached.AlbumSim, limit))
			} else {
				merge(m.rankCandidatesWithFP(tf, cached.Tracks, cached.AlbumSim, limit))
			}
			if hasStrongPlayableMatch(byID) {
				return sortAndCap(byID, limit), nil
			}
		}
	}

	// Stage 3: Format-agnostic fallback phrases.
	var stage3 []string
	if album != "" {
		stage3 = append(stage3, title+" "+album)
	}
	if len(artistNames) > 0 {
		for _, phrase := range m.ExtractFallbackPhrases(title) {
			stage3 = append(stage3, phrase+" "+artistNames[0])
		}
	}
	stage3 = append(stage3, title)
	if rawTitle != title {
		stage3 = append(stage3, rawTitle)
	}
	if runTrackQueries(uniqueQueries(stage3)) {
		return sortAndCap(byID, limit), nil
	}

	if len(byID) > 0 {
		return sortAndCap(byID, limit), nil
	}
	if !succeeded && lastErr != nil {
		return nil, lastErr
	}
	return nil, nil
}
