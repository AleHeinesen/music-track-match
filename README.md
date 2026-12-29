# music-track-match

English | [简体中文](README.zh-CN.md)

Find the same recording in another music catalog using track metadata. Rank a list of candidates you already have, or search a provider under a time and request budget. The matcher works offline on JSON metadata and needs no audio files or account credentials. You supply the catalog adapter for live searches.

[Go package](reference/go/README.md) · [Matching rules](SPEC.md) · [JSON tables](data/) · [Test cases](testdata/) · [MIT](LICENSE)

## What counts as a match?

A studio recording can appear on several releases. A live performance, cover or remix can have the same title, credits and duration as the studio version. The matcher checks recording identity before a caller chooses an audio quality.

| Target | Candidate | Decision with matching artist, album and duration |
| --- | --- | --- |
| `XXX Tea Funk` | `Tea Funk XXX` | Accept the moved phrase. An exact title in the original order ranks higher. |
| `Warm Sunset Tea Funk` | `Tea Funk Summer Nights` | Keep for review. The shared phrase explains too little of each title. |
| `微风电影主题曲` | `微风` | Recognize the theme-song description and compare the remaining title. |
| `Rain (Live)` | `Snow (Live)` | Reject. The shared version label contributes no title overlap. |
| `Rain (Alice Remix)` | `Rain (Bob Remix)` | Reject the conflicting remix credits. |

The matcher compares each field separately. It measures ordered word blocks and how much of **each** title they cover, aligns artists one to one, and checks album edition, timing, disc and track number. Kana and romaji, Chinese character variants, featured credits, trusted aliases and valid ISRCs can provide additional evidence. Missing duration stays unknown. A generic album title adds no independent support.

When the catalogs disagree about attribution or only one lists a subtitle, the matcher can use a tightly timed performance with corroborating credits for playback. These exceptions alone never authorize a playlist change. See the [decision rules](SPEC.md).

## Try it in Go

Install the [reference module](reference/go/go.mod) in a Go project. Its lookup tables are embedded.

```sh
go get github.com/AleHeinesen/music-track-match/reference/go@main
```

```go
package main

import (
	"fmt"

	trackmatch "github.com/AleHeinesen/music-track-match/reference/go"
)

func main() {
	target := trackmatch.Track{
		Title: "XXX Tea Funk", Artists: []string{"Nova"},
		Album: "Lights", DurationMs: 180000,
	}
	live, moved := target, target
	live.ID, live.Title = "live", "XXX Tea Funk (Live)"
	moved.ID, moved.Title = "studio", "Tea Funk XXX"

	best, ok := trackmatch.Default().MatchTrack(target, []trackmatch.Track{live, moved})
	if !ok {
		return
	}
	fmt.Printf("%s title=%.2f confident=%t write=%t\n",
		best.Track.ID, best.Score.TitleSim, best.Score.Confident, best.Score.SafeForWrite())
}
```

Expected output

```text
studio title=0.96 confident=true write=true
```

## Choose the right decision

| Task | API | How to use the result |
| --- | --- | --- |
| Show possible matches | `RankCandidates` or `MatchTrack` | A result may need review. Inspect `Path`, `CoverageTarget`, `CoverageCandidate`, `Margin` and `Ambiguous` on its score. |
| Switch playback automatically | `Score.Confident` plus a provider quality check | Confirm that the selected recording has a playable tier. Keep the original if verification fails and no suitable alternative is found. |
| Add to a playlist or detect duplicates | `Score.SafeForWrite()` | Use the selected destination ID for the write and readback. IDs are local to a catalog. |

`Score.Value` is a ranking score. `TitleSim` measures title similarity. Neither is an estimated probability. The matcher compares competing recordings before truncating the result list, so even a top-one request can flag ambiguity.

## Search a catalog

Implement `Provider` and call [`RecallWithOptions`](reference/go/README.md). The defaults allow **8 retrieval calls** and **3 candidate checks** when a verifier is supplied. One provider call can involve multiple HTTP requests.

1. Reuse a verified album tracklist when available. Otherwise start with the full cleaned title and lead artist.
2. Merge candidates by destination ID and rank again after each query. A strong result that passes verification can finish the search immediately.
3. If evidence is weak, try fuller credits, aliases, album lookup, title-only queries or shorter phrases. A query for `Morning Tea Funk Evening` can try `Tea Funk` from the middle. A `Frequency` callback can lower the priority of common terms in that catalog.
4. If a quality check fails, continue with other releases of the leading recording or more retrieval. `PageProvider` supports one additional page. Bind provider I/O to the same context so cancellation reaches in-flight requests.

The search can only rank results the provider returns within budget. See the [specification](SPEC.md) for field definitions, scoring, cache keys and verification rules.

## Reproduce the offline evaluation

Run from a repository checkout.

```sh
cd reference/go
go vet ./...
go test -count=1 -race ./...
go run ./cmd/evaluate -repeat 50
go test -run '^$' -bench '^BenchmarkMixedCatalogPage$' -benchmem -count=5 .
```

The [26 synthetic cases](testdata/recording_decisions.json) include 16 with a corresponding recording and 10 without one. In the fixed candidate pools, the correct recording ranks first in 15 of 16 applicable cases. Across all 26 cases, the playback simulation accepts 13 and the playlist simulation accepts 11, with no incorrect automatic acceptance in this set. Three of the 18 nonempty ranked lists have an incorrect leader, including two cases with no corresponding recording. All three require review.

These are regression checks. The repeat count increases timing samples only. The benchmark measures local ranking of 50 mixed candidates, excluding network latency. Use labeled data from each provider pair to measure production accuracy and speed.

## Porting and contributing

Use [the specification](SPEC.md), [normalization and threshold tables](data/) and [language-independent fixtures](testdata/) to implement a port. For a new edge case, add a synthetic or anonymized example with expected IDs. Use an empty `correctIds` array for an absent recording and multiple IDs for equivalent releases. Optional `groups` labels give separate reports for cases such as missing metadata or multiple artists.
