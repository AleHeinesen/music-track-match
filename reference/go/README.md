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

### 2. Full 3-stage recall funnel against any streaming platform

Implement the 3-method `trackmatch.Provider` interface (`SearchTracks`, `SearchAlbums`, `GetAlbum`), optionally attach a `trackmatch.AlbumCache`, and call:

```go
matches, err := m.RecallWithOptions(myProvider, target, trackmatch.RecallOptions{
	Limit:      3,
	AlbumCache: myAlbumCache,
})
```

### 3. Custom lookup tables (optional)

```go
tables, err := trackmatch.LoadTables("/path/to/custom/data")
m := trackmatch.NewMatcher(tables)
```

## Syncing Tables After Editing `data/*.json`

```bash
cp data/*.json reference/go/embedded/
cd reference/go && go test -count=1 -v -race ./...
```
