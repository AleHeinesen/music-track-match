# Go Reference Package (`trackmatch`)

Self-contained, zero-config Go reference implementation of the [music-track-match](../../SPEC.md) specification.

All canonical lookup tables (`data/*.json`) are embedded into the package via `//go:embed`, and CI verifies byte-for-byte parity with the repository root's `data/` directory.

## Install

```bash
go get github.com/AleHeinesen/music-track-match/reference/go@main
```

## Quick Start

### 1. Match a target track against candidate tracks

```go
package main

import (
	"fmt"

	trackmatch "github.com/AleHeinesen/music-track-match/reference/go"
)

func main() {
	m := trackmatch.Default()

	target := trackmatch.Track{
		Title:      "Midnight Breeze ~月光小夜曲~",
		Artists:    []string{"azure.quartet"},
		Album:      "City Lights Vol.2",
		DurationMs: 215000,
	}
	candidates := []trackmatch.Track{
		{ID: "tr-inst", Title: "Midnight Breeze (Instrumental)", Artists: []string{"Azure.Quartet"}, Album: "City Lights Vol.2", DurationMs: 215000},
		{ID: "tr-orig", Title: "Midnight Breeze", Artists: []string{"Azure.Quartet"}, Album: "City Lights Vol.2", DurationMs: 215000},
	}

	if best, ok := m.MatchTrack(target, candidates); ok {
		fmt.Printf("matched %s (tier=%d, albumHit=%v, titleSim=%.2f)\n",
			best.Track.ID, best.Score.Tier, best.Score.AlbumHit, best.Score.TitleSim)
	}
}
```

### 2. Search a catalog with a time and request budget

Implement the 3-method `trackmatch.Provider` interface (`SearchTracks`, `SearchAlbums`, `GetAlbum`), optionally attach a `trackmatch.AlbumCache`, and call:

```go
matches, err := m.RecallWithOptions(myProvider, target, trackmatch.RecallOptions{
	Context:    ctx,
	MaxCalls:   8,
	Reserve:    250 * time.Millisecond,
	Verify:     func(c trackmatch.Candidate) (bool, error) { return checkQuality(ctx, c.Track.ID) },
	Limit:      3,
	AlbumCache: myAlbumCache,
})
```

Bind provider I/O to the same context. Implement `PageProvider.SearchTrackPage` to return a next offset. A zero cursor ends pagination. `Frequency` accepts a document-frequency fraction. `Observe` receives counts, elapsed time, cache and budget state. `ReturnAlternatives` is for manual review. Use `Catalog: true` with a verifier returning `c.Score.SafeForWrite()` for identity-only playlist operations.

### 3. Replay labeled catalog responses

From this directory run `go run ./cmd/evaluate -file ../../testdata/recording_decisions.json -repeat 50`. Each case contains a target, unique candidate IDs and an explicit `correctIds` array. An empty array means the target catalog has no corresponding recording. Multiple IDs can identify the same recording. Optional `queries` map exact queries to ordered candidate IDs. Without a map every query receives the fixed pool. `expectAuto` and `expectWrite` are regression assertions, with null for abstention.

The evaluator reports raw retrieval, fixed-pool ranks, first successful query counts, coverage, errors among accepted decisions, rejection and false acceptance for absent recordings. Timing repetitions affect local latency samples only. Search counts exclude playback probes and network fan-out. The fixture provider has no album endpoint. Run the separate album and retrieval conformance cases for those paths.

Add optional `groups` labels per case to compare platform directions, languages, missing fields or editions using the same metrics. Groups can overlap. Each case counts once in the overall totals. `fixedWrongAmongReturned` includes incorrect review-only leaders and candidates retrieved for absent recordings. The playback and write results count only accepted decisions. A ratio with no denominator is null.

### 4. Custom lookup tables (optional)

```go
tables, err := trackmatch.LoadTables("/path/to/custom/data")
m := trackmatch.NewMatcher(tables)
```

## Syncing Tables After Editing `data/*.json`

```bash
cp data/*.json reference/go/embedded/
cd reference/go && go test -count=1 -v -race ./...
```
