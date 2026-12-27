# music-track-match

English | [简体中文](README.zh-CN.md)

A **language-agnostic specification, portable data tables, and cross-language conformance test suite** for cross-platform music track matching across streaming services (especially mixed Chinese / Japanese / English catalogs where universal ISRC codes are unavailable).

## Why This Exists

Most streaming APIs do not expose a shared universal track ID (such as ISRC), and the same recording frequently carries wildly inconsistent titles across platforms:

- Arbitrary or absent subtitle delimiters (`Midnight Breeze ~月光小夜曲~`, `Midnight Breeze 午后微风`, `午后微风 Midnight Breeze`, `Midnight Breeze warm sunset`, `warm sunset Midnight Breeze`)
- Bilateral differing affixes (`Midnight Breeze ~月光小夜曲~` vs `夜色爵士 Midnight Breeze`)
- Completely translated titles on the same album (`星海序曲` vs `Starlight Overture`)
- Traditional Chinese / Japanese Shinjitai vs Simplified Chinese (`夢の櫻樂` vs `梦の樱乐`)
- Japanese Kana vs Romaji (`ミライ` vs `Mirai`, `キラキラ` vs `kirakira`)
- Same-single version traps with **identical artist, album, title, and duration** (`Song` vs `Song (Instrumental)` / `Off Vocal` / `カラオケ` / `伴奏` / `Cover` / `翻唱`)

`music-track-match` solves this without fragile per-symbol regex hacks by separating the problem into:

1. **Normalized Track Identity Fingerprint (`TrackFingerprint`)** — extracts title tokens, bracket-stripped core, numeric identifiers, strict version qualifiers, unordered multi-artist sets, album metadata, and duration once per track.
2. **Unified Hard-Gated Plagiarism-Style Comparator (`CompareFingerprints`)** — enforces strict version isolation (`Original` never matches `Inst`/`Cover`/`Live`/`Remix`/etc.), numeric sequence conflict rejection (`OST 01` != `OST 08`), and adaptive duration tolerances, then ranks candidates by combined `Title + Multi-Artist + Album + Duration` confidence (preventing covers with identical titles from hijacking originals).
3. **Three-Stage Probability-Ordered Early-Stopping Recall Funnel**:
   - **Stage 1 (Fast Path, ~90% hits in 1 call)**: clean title + artist search.
   - **Stage 2 (Album Tracklist Lookup, cached per album)**: locates the matching album, loads its tracklist, and matches via fingerprint — including a unique-duration pure-translation fallback with strict qualifier/ambiguity guards.
   - **Stage 3 (Format-Agnostic Fallback Phrases)**: extracts contiguous script blocks (Latin vs CJK) and multi-word edge phrases (first 2 / last 2 words) without hardcoding delimiters.

## Repository Layout

```text
music-track-match/
├── SPEC.md                          # Complete language-agnostic algorithm specification (English)
├── SPEC.zh-CN.md                    # Complete language-agnostic algorithm specification (简体中文)
├── data/                            # Machine-readable lookup tables & thresholds (JSON)
│   ├── cjk_fold.json                # Traditional / Shinjitai -> Simplified CJK folding map (289 entries)
│   ├── kana_romaji.json             # Hiragana/digraph -> [Hepburn, Kunrei-shiki] table (122 entries)
│   ├── version_qualifiers.json      # Canonical version tags, multi-word phrases, CJK suffixes, strict set
│   └── config_defaults.json         # Default thresholds & duration tolerances
├── testdata/                        # Cross-language golden conformance test suite (JSON)
│   ├── track_match_cases.json       # Core matching, bilateral affixes, Inst/Cover isolation, guards
│   ├── album_match_cases.json       # Verified album lookup, pure-translation fallback, volume guards
│   ├── fallback_phrase_cases.json   # Script-block & multi-word edge-phrase extraction cases
│   └── recall_funnel_cases.json     # End-to-end 3-stage early-stopping recall scenarios
└── reference/
    └── go/                          # Standalone Go reference implementation verified against testdata/
```

## Implementing in Any Language

1. Read [SPEC.md](SPEC.md) (or [SPEC.zh-CN.md](SPEC.zh-CN.md)).
2. Load the 4 JSON files in [`data/`](data/) directly in your language (TypeScript, Python, Rust, Swift, Kotlin, Dart, Go, etc.).
3. Implement `BuildFingerprint`, `CompareFingerprints`, `MatchFromAlbumTracks`, `ExtractFallbackPhrases`, and the 3-stage `RecallEngine`.
4. Run your implementation against every file in [`testdata/`](testdata/) — passing 100% of cases certifies conformance.

## Using the Go Reference Package

[`reference/go`](reference/go/README.md) is a standalone, zero-config Go module with the canonical JSON tables embedded (verified byte-for-byte against `data/*.json` in CI):

```bash
go get github.com/AleHeinesen/music-track-match/reference/go@main
```

```go
import trackmatch "github.com/AleHeinesen/music-track-match/reference/go"

m := trackmatch.Default()
best, ok := m.MatchTrack(target, candidates)
```

To run the conformance test suite locally:

```bash
cd reference/go
go test -count=1 -v -race ./...
```

## Contributing New Edge Cases

Found a real-world matching edge case? You do not need to touch code — open an Issue or PR adding a synthetic/anonymized case to [`testdata/track_match_cases.json`](testdata/track_match_cases.json).

## License

[MIT](LICENSE)
