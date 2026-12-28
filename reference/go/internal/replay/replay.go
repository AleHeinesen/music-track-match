// Package replay runs labeled, offline metadata-only catalog experiments.
package replay

import (
	"errors"
	"fmt"
	"slices"
	"time"

	tm "github.com/AleHeinesen/music-track-match/reference/go"
)

type Suite struct {
	Cases []Case `json:"cases"`
}
type Case struct {
	Name        string              `json:"name"`
	Groups      []string            `json:"groups,omitempty"`
	Target      tm.Track            `json:"target"`
	Candidates  []tm.Track          `json:"candidates"`
	Correct     []string            `json:"correctIds"`
	Queries     map[string][]string `json:"queries"`
	ExpectAuto  string              `json:"expectAuto"`
	ExpectWrite string              `json:"expectWrite"`
}
type catalog struct {
	tc           Case
	byID         map[string]tm.Track
	seen         []string
	calls, first int
}

func (p *catalog) SearchTracks(q string) ([]tm.Track, error) {
	p.calls++
	rows := p.tc.Candidates
	if p.tc.Queries != nil {
		rows = nil
		for _, id := range p.tc.Queries[q] {
			rows = append(rows, p.byID[id])
		}
	}
	for _, row := range rows {
		if !slices.Contains(p.seen, row.ID) {
			p.seen = append(p.seen, row.ID)
		}
		if p.first == 0 && slices.Contains(p.tc.Correct, row.ID) {
			p.first = p.calls
		}
	}
	return rows, nil
}
func (p *catalog) SearchAlbums(string) ([]tm.Album, error) { return nil, tm.ErrUnsupported }
func (p *catalog) GetAlbum(string) (*tm.AlbumPage, error)  { return nil, tm.ErrUnsupported }

type Outcome struct {
	Auto, Write                                   string
	Rank, Retrieved, FirstCall, Calls, WriteCalls int
	Tied, HasTop                                  bool
	Elapsed                                       time.Duration
}

func Run(m *tm.Matcher, tc Case) (Outcome, error) {
	var out Outcome
	byID := map[string]tm.Track{}
	if tc.Name == "" || tc.Target.Title == "" || tc.Correct == nil {
		return out, errors.New("expected name, target.title and explicit correctIds")
	}
	for _, t := range tc.Candidates {
		if t.ID == "" || byID[t.ID].ID != "" {
			return out, errors.New("expected unique non-empty candidate IDs")
		}
		byID[t.ID] = t
	}
	for _, ids := range tc.Queries {
		for _, id := range ids {
			if byID[id].ID == "" {
				return out, fmt.Errorf("unknown query candidate %q", id)
			}
		}
	}
	fixed := m.RankCandidates(tc.Target, tc.Candidates, 0)
	out.HasTop = len(fixed) > 0
	out.Tied = len(fixed) > 1 && fixed[0].Score.Value == fixed[1].Score.Value
	for i, v := range fixed {
		if slices.Contains(tc.Correct, v.Track.ID) {
			out.Rank = i + 1
			break
		}
	}
	for _, write := range []bool{false, true} {
		p := &catalog{tc: tc, byID: byID}
		start := time.Now()
		rows, err := m.RecallWithOptions(p, tc.Target, tm.RecallOptions{Catalog: write, Verify: func(c tm.Candidate) (bool, error) {
			if write {
				return c.Score.SafeForWrite(), nil
			}
			return c.Score.Playable, nil
		}})
		elapsed := time.Since(start)
		if err != nil {
			return out, err
		}
		var id string
		if len(rows) > 0 {
			id = rows[0].Track.ID
		}
		if write {
			out.Write = id
			out.WriteCalls = p.calls
			continue
		}
		out.Auto = id
		out.Calls = p.calls
		out.FirstCall = p.first
		out.Elapsed = elapsed
		for i, id := range p.seen {
			if slices.Contains(tc.Correct, id) {
				out.Retrieved = i + 1
				break
			}
		}
	}
	return out, nil
}
