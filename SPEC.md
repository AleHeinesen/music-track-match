# Cross-Platform Music Track Matching Specification (v1.0)

English | [简体中文](SPEC.zh-CN.md)

This document defines a **language-agnostic algorithm** for matching a target track from Platform A against candidates from Platform B without relying on shared universal identifiers (such as ISRC).

All lookup tables and numeric thresholds referenced below are published as machine-readable JSON under [`data/`](data/), and every conforming implementation MUST pass all cases in [`testdata/`](testdata/).

---

## 1. Data Model

### 1.1 Input Track
```text
Track {
  id:          string   // platform-local unique identifier
  title:       string   // raw track title
  artists:     string[] // ordered credited artist names (may contain slash/comma-joined strings)
  album:       string   // album name (empty if unknown or single without album)
  durationMs:  int      // track length in milliseconds (0 if unknown)
  trackNo:     int      // optional 1-based track index within album (0 if unknown)
  year:        int      // optional release year (0 if unknown)
  unavailable: bool     // true if unplayable / no copyright on this platform
}
```

### 1.2 Normalized Track Fingerprint (`TrackFingerprint`)
Computed once for the target track and once per evaluated candidate:
```text
TrackFingerprint {
  cleanTitle:  string      // title with leading "<Artist> - " prefix stripped
  titleTokens: string[]    // substantive normalized tokens (Section 2)
  titleCore:   string[]    // substantive tokens after stripping (...)/[...]/（...）/【...】
  titleNums:   string[]    // sorted unique all-digit tokens extracted from titleTokens
  qualifiers:  Set<string> // strict version tags (Section 2.4)
  artists:     string[]    // raw artist strings
  albumName:   string      // trimmed album name
  durationMs:  int
  trackNo:     int
}
```

---

## 2. Text Normalization & Tokenization

### 2.1 Character Folding (`normalizeInput`)
1. Apply **Unicode NFKC** (normalizes halfwidth katakana, fullwidth ASCII, ligatures, Roman numerals, while preserving Japanese dakuten/handakuten).
2. For non-ASCII Latin letters (`r > 0x7F` and Unicode script `Latin`), apply **NFD** and drop combining marks (`Mn`), e.g. `Édith -> edith`, `Björk -> bjork`.
3. Fold fullwidth ASCII (`U+FF01..U+FF5E -> r - 0xFEE0`), lowercase via Unicode `ToLower`, and apply [`data/cjk_fold.json`](data/cjk_fold.json) (Traditional Chinese & Japanese Shinjitai -> Simplified Chinese).

### 2.2 Artist-Prefix Stripping (`stripArtistPrefix`)
Some platforms prepend `"<Artist> - "` to track titles (e.g. `"林屿 - 微风"`).
If the trimmed title contains `" - "`, `" — "`, or `" – "` and the normalized left side overlaps with any credited artist (while the right side is non-empty), replace the title with the trimmed right side.

### 2.3 Script-Boundary Substantive Tokenization (`substantiveTokens`)
1. Run `normalizeInput`.
2. Classify each rune into `Digit`, `CJK` (Han / Hiragana / Katakana / Hangul / `ー`), `Latin` (other letters), or `None` (punctuation/whitespace).
3. Emit contiguous tokens, splitting on `None` AND on script transitions between `CJK` and `Latin`/`Digit` (while keeping `Latin` + `Digit` together, e.g. `mp3`, `vol2`). Example: `"glow劇場版ver"` -> `["glow", "剧场版", "ver"]`.
4. Left-to-right token normalization using [`data/version_qualifiers.json`](data/version_qualifiers.json):
   - Collapse `multiWordPhrases` (e.g. `["off", "vocal"] -> "inst"`, `["less", "vocal"] -> "inst"`, `["backing", "track"] -> "inst"`, `["sped", "up"] -> "spedup"`).
   - Drop `harmlessNoiseTags` (`remaster`, `remastered`, `explicit`, `clean`).
   - Map `canonicalTags` (e.g. `"伴奏" -> "inst"`, `"カラオケ" -> "inst"`, `"歌ってみた" -> "cover"`).
   - Peel trailing `cjkVersionSuffixes` when `len(tok) > len(suffix)` (e.g. `"微风伴奏版"` -> `["微风", "inst"]`).

### 2.4 Strict Version Qualifiers (`extractQualifiers`)
Collect all tokens belonging to `strictQualifiers` in [`data/version_qualifiers.json`](data/version_qualifiers.json):
`inst`, `live`, `remix`, `dj`, `acoustic`, `demo`, `cover`, `lang_zh`, `lang_yue`, `lang_en`, `lang_ja`, `lang_ko`, `piano`, `guitar`, `spedup`, `slowed`, `pitched`, `female`, `male`.

Two tracks are **qualifier-compatible** if and only if their qualifier sets are **exact set-equals**.
- Original (`{}`) NEVER matches Instrumental (`{"inst"}`) or Cover (`{"cover"}`), even with identical artist, album, title, and duration.
- Two different spellings of the same qualifier (e.g. `"Off Vocal"` and `"伴奏"`) both yield `{"inst"}` and ARE compatible.

### 2.5 Kana <-> Romaji Equivalence
Using [`data/kana_romaji.json`](data/kana_romaji.json), convert Katakana (`U+30A1..U+30F6`) to Hiragana (`- 0x60`), handle sokuon `っ` (doubles following consonant) and chōonpu `ー` (repeats trailing vowel), and generate both **Hepburn** and **Kunrei-shiki** variants.
Two tokens `a, b` are equivalent (`tokensEquivalent`) if `a == b` or either is pure kana whose Hepburn/Kunrei romanization equals the other.

---

## 3. Similarity Primitives

### 3.1 Token-Set Similarity (`tokenSetSimilarity`)
Character-weighted (rune count) unordered matching between token lists `A` and `B`:
1. Greedily match exact tokens first (`weight = len(runes(tok))`).
2. Greedily match remaining `kana <-> romaji` equivalent tokens (`weight = floor((len(a) + len(b)) / 2)`).
3. Compute:
   - `dice = min(1.0, 2 * overlapRunes / (weightA + weightB))`
   - `containment = min(1.0, overlapRunes / min(weightA, weightB))`

### 3.2 Plagiarism-Style Longest Common Contiguous Token Block (`longestCommonTokenBlock`)
Dynamic programming over `(len(A), len(B))` finding the longest contiguous run of `tokensEquivalent` pairs. Returns `(blockTokens, blockRunes, minSideRunes)`.

This solves **bilateral differing affixes** where neither side is a subset of the other (e.g. `"Midnight Breeze ~月光小夜曲~"` vs `"夜色爵士 Midnight Breeze"` both share the contiguous core block `["midnight", "breeze"]` of 14 runes).

### 3.3 Multi-Artist Set Matching (`matchArtistSets`)
1. Split each artist string on delimiters `/ 、 , ， & ; ； + ×`.
2. Normalize each artist block (`normMatchText`: `normalizeInput(stripBracketed(s))` keeping letters/digits/`ー`).
3. Match unordered blocks across target and candidate: two blocks match if equal, kana↔romaji equivalent, or `tokenSetSimilarity(substantiveTokens(a), substantiveTokens(b)).dice >= 0.90` (handles reversed name order `"Tanaka Kenji"` <-> `"Kenji Tanaka"`).
4. Return `(matched > 0, 2 * matched / (len(blocksA) + len(blocksB)))`.

### 3.4 Album Similarity (`matchAlbumNameSimilarity`)
1. Extract `substantiveTokens` and `numericTokens` for both album names.
2. **Hard gate**: if both have numeric tokens and they differ (`Vol.1` vs `Vol.2`), return `false`.
3. Match if `dice >= 0.82`, OR bracket-stripped `coreDice >= 0.90`, OR (`containment >= 1.0 && dice >= 0.72 && overlap >= 4`).

---

## 4. Unified Fingerprint Comparator (`CompareFingerprints`)

Every candidate from every recall stage MUST pass `CompareFingerprints(targetFP, candidate, verifiedAlbumSim)`.

### 4.1 Hard Rejection Gates
1. **Qualifier Gate**: `qualifiersCompatible(tf.qualifiers, cf.qualifiers)` MUST be `true`.
2. **Numeric Sequence Gate**: if both `tf.titleNums` and `cf.titleNums` are non-empty and not equal (e.g. `OST 01` vs `OST 08`), REJECT.
3. **Duration Gate** (when both sides report `durationMs > 0`):
   - `diff = abs(tf.durationMs - cf.durationMs)`
   - Strict title match tolerance:
     - `artistHit && albumHit`: `max(8s, 3% * targetDur)`
     - `artistHit || albumHit`: `max(4s, 3% * targetDur)`
     - neither (Tier 1): `2s`
   - Relaxed title match tolerance (see 4.2):
     - `albumHit`: `3s` (strictly required: both durations MUST be present)
     - `artistHit` only: `2s` (strictly required: both durations MUST be present)

### 4.2 Two-Path Title Scoring
- **Path A (Strict)**:
  1. `dice >= 0.85`, OR
  2. bracket-stripped `coreDice >= 0.90` (scored as `max(dice, coreDice * 0.95)`), OR
  3. `containment >= 1.0 && dice >= 0.72 && overlap >= 4`.
- **Path B (Relaxed Subset / Plagiarism Core Block)** — ONLY evaluated if Path A failed AND `(artistHit || albumHit)` AND both durations are present within the tight tolerance above:
  1. **Unconstrained subset containment**: `containment >= 1.0 && overlap >= 4` -> match (`score = max(dice, 0.78)`). Covers arbitrary prefix/suffix length, word order, and same-script additions (`"Midnight Breeze warm sunset"` <-> `"Midnight Breeze"`).
  2. **Bilateral contiguous core block**: let `blockRatio = blockRunes / minSideRunes`:
     - `artistHit && albumHit`: `blockRunes >= 4 && blockRatio >= 0.45`
     - `albumHit` only (e.g. Kanji vs Romaji artist): `blockRunes >= 5 && blockRatio >= 0.45`
     - `artistHit` only (singles / different album): `blockRunes >= 6 && blockRatio >= 0.50`

### 4.3 Confidence Tier & Deterministic Ranking Order
Assign tier:
- **Tier 3**: `artistHit == true`
- **Tier 2**: `albumHit == true` (covers Kanji-vs-Romaji artist differences)
- **Tier 1**: strict title only (`!relaxedTitle && bothDur && diff <= 2s && titleRunes >= 4`)
- Otherwise: REJECT.

If `albumHit && tf.trackNo > 0 && cf.trackNo > 0 && tf.trackNo == cf.trackNo`, add `+0.05` bonus (capped at `1.0`) to `albumSim`.

Rank candidates in strict lexicographic order (higher wins):
1. `tier` (3 > 2 > 1)
2. `playable` (`!unavailable` > `unavailable`)
3. `albumHit` (`true` > `false`, so **Artist + Album + Title** always beats Artist + Title alone, and always beats a Cover with 100% title match)
4. `artistRatio` (descending)
5. `albumSim` (descending)
6. `titleSim` (descending)
7. `diff` (ascending — smallest duration error wins)

---

## 5. Same-Album Matching & Pure-Translation Fallback (`MatchFromAlbumTracks`)

Given a verified matching album's tracklist:
1. **Pass 1**: Evaluate every track with `CompareFingerprints(tf, track, verifiedAlbumSim)`. If any track matches, return ranked matches.
2. **Pass 2 (Pure-Translation Unique-Duration Fallback)**: Only if Pass 1 found nothing AND `tf.durationMs > 0` AND the album match itself was verified by artist or release year (`albumTier >= 2`):
   - Filter tracks passing BOTH the **Qualifier Gate** (`qualifiersCompatible`) AND **Numeric Gate** (`!titleNumbersConflict`).
   - Count how many surviving tracks fall within `+/- 5s` of `tf.durationMs`.
   - Accept ONLY when:
     - **Exactly 1** track falls within `+/- 5s` (zero ambiguity), AND
     - Its `diff <= 2s`, AND
     - If both target and candidate have `trackNo > 0`, `tf.trackNo == cand.trackNo`.

---

## 6. Three-Stage Probability-Ordered Early-Stopping Recall Funnel

Because platforms do not accept structured fingerprint queries, recall proceeds in descending probability order and stops immediately once a **playable Tier-2 or Tier-3 match** is found:

1. **Stage 1 — Fast Path (~90% hits in 1 call)**:
   - Query `cleanTitle + " " + artists[0]` (and `cleanTitle + " " + artists[0..2]` if multi-artist).
   - Evaluate via `CompareFingerprints`; early-stop if a playable Tier-2/3 hit is found.
2. **Stage 2 — Cached Album Tracklist Lookup**:
   - Only if `albumName != ""` and provider supports album lookup.
   - Search albums with `albumName + " " + artists[0]` (cached per `(albumName, primaryArtist)` so all other tracks on that album require 0 extra requests).
   - Fetch album tracklist and run `MatchFromAlbumTracks` (if `albumTier >= 2`) or Pass-1-only `CompareFingerprints` (if `albumTier == 1`).
   - Early-stop if a playable Tier-2/3 hit is found.
3. **Stage 3 — Format-Agnostic Fallback Phrases**:
   - Extract up to 4 unique phrases (`>= 3` alphanumeric/CJK runes, excluding `cleanTitle`) via `ExtractFallbackPhrases`:
     1. Bracket-stripped core (`stripBracketed`).
     2. Contiguous script runs (Latin vs CJK), splitting mixed-script titles cleanly without hardcoding delimiters (`"Midnight Breeze ~月光小夜曲~"`, `"Midnight Breeze 午后微风"`, `"午后微风 Midnight Breeze"` -> `"Midnight Breeze"` + CJK phrase).
     3. First-2-word and last-2-word edge phrases for titles with `>= 3` whitespace-separated words (`"Midnight Breeze warm sunset"` / `"warm sunset Midnight Breeze"` -> `"Midnight Breeze"` + `"warm sunset"`).
   - Query `cleanTitle + " " + albumName`, each `phrase + " " + artists[0]`, bare `cleanTitle`, and `rawTitle`.
   - Every candidate MUST still pass `CompareFingerprints`.
