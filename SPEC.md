# Cross-platform recording matching

English | [简体中文](SPEC.zh-CN.md)

Find the same recording among the results of another catalog. Different releases may contain the same recording. A bounded search cannot guarantee the global optimum. Ranking, automatic playback and playlist writes are separate decisions.

## 1. Inputs and outputs

A track has a `title`, ordered `artists[]`, `album` and `durationMs`. Optional fields are `id`, `albumId`, `albumArtist`, `trackNo`, `disc`, `year`, `isrc`, `aliases[]`, `contentRating` and `unavailable`. Durations are milliseconds. Track and disc positions are one-based. Missing or nonpositive numbers are unknown. Require a candidate ID. Scope IDs to their provider for deduplication and readback. Albums have `id, name, artists, year, count`.

`RankCandidates` and `MatchTrack` may return review-only results. `Score` includes title and album similarities, both coverage ratios, credit coverage, lead support, timing and its availability, aggregate value, margin to a competing recording, path and ambiguity. `Tier` identifies supporting fields. `Value` is an uncalibrated ranking score. Automatic use requires `Confident` plus playback verification. Use `SafeForWrite()` for playlist changes and metadata-based duplicate checks.

## 2. Normalization and conflicts

1. Apply Unicode NFKC, lowercase, Latin NFD accent removal and [CJK folding](data/cjk_fold.json). Split at punctuation and between East Asian scripts and Latin letters or digits. Compare kana to Hepburn and Kunrei variants using the [kana table](data/kana_romaji.json). Retain symbol-only titles for exact comparison. Limit titles to 2048 bytes and 128 tokens.
2. Remove a dash-separated artist prefix only if the credits support it. Preserve the full cleaned title for retrieval. Parse [version labels](data/version_qualifiers.json) from annotations, dash suffixes and trailing tags. Treat an underscore suffix as edition details only when it ends in a recognized version tag. Keep ordinary words in titles like `Live and Let Die` and `Piano Man`. Separate live, instrumental, cover, mix, language, pitch, tempo and edit tags from title text. Preserve remixers, locations and dates as edition details. Exclude recognized tags and descriptors from title overlap.
3. Reject differing strict tag sets, different ordered numerical identifiers, conflicting known edition details or content ratings and contradictory valid ISRCs. Normalize ISRCs by removing hyphens and uppercasing. Require two letters, three alphanumerics and seven digits. A one-sided remaster, venue or rating normally requires review. Compare volume, movement, disc and track numbers by role and order, accepting contextual zero padding, common Roman numerals and Chinese ordinals. Title and album helpers apply structural checks too.
4. Keep structured credits and word boundaries. Extract `feat.` and `ft.` guests, drop unknown-artist placeholders and use split variants for slashes or ampersands only against multiple credits. Preserve band names such as `AC/DC`. Deduplicate up to 32 credits. Maximum-weight bipartite assignment maximizes matched count, preferring exact names, name inversion and kana transliteration in that order. Coverage equals twice the number of pairs divided by total credits. Both leading artists must be represented for lead support.

## 3. Title and album comparison

Use the [threshold tables](data/config_defaults.json). Match each position once, first exactly and then by kana equivalence. Weight each token by up to ten characters and multiply common descriptors and function words by 0.18. Each side's coverage is its matched weight divided by its total. Dice is the sum of both matched weights divided by the sum of both totals. Count adjacent pairs in order across multiple blocks. Use the shorter character length for equivalent tokens in the longest shared block.

- Identical ordered bodies score 1. Compact spelling scores 0.98. Moving an intact phrase can score 0.96. An unordered exact bag with multiple tokens and no ordered adjacent pair fails. Compare one-sided bracket cores, subsets, reliable aliases and blocks on separate paths.
- For `title-alias`, one complete title followed or preceded by a single declared translation must cover the other title in order. Compare normalized tokens across East Asian and other scripts. Inspect at most eight aliases. Ignore soundtrack usage notes such as film theme credits. An alias cannot add guests, ratings, numbers or version details. A conflicting translation prevents automatic acceptance based on partial overlap. The score is 0.96. Require complete artist coverage and known durations within two seconds. Playlist writes also require independent album support.
- Relaxed comparison requires artist or independent album support and known durations within two seconds, or three with album support. Each side needs 24% coverage. A single word needs six characters and 50% on both sides. Multiple matches need at least one adjacent pair. Apply configured block thresholds, allowing a 40% block with two or more tokens and both artist and album support. Two adjacent pairs and Dice of 0.6 can combine shorter spans. Score `min(0.89, 0.48 + 0.32 × Dice + 0.09 × adjacentPairFraction)`, with the subset floor when either side is completely covered.
- Apply structure, order and block checks to album names too. Discount generic compilations and albums repeating the title.

## 4. Ranking and decisions

Use the shorter duration to calculate the symmetric tolerance. Both artist and album support allow the greater of eight seconds and 3%, one allows the greater of four seconds and 3%, capped at 20 seconds. A weak title-and-time match requires a strict title and a known gap of at most two seconds. Unknown timing adds no evidence.

Start with `50 × title similarity + 30 × artist coverage`. Equal cleaned title and lead support add three each. An independent album adds seven times its similarity. Matching track position adds three, a position conflict subtracts seven, matching album artist adds two. Add one for matching years, subtract one for conflicting years. Known timing adds `max(0, 10 − gapSeconds)`. Matching valid ISRCs add 40 subject to version, duration and conflicting metadata checks.

Confidence normally requires strong text, lead support, artist coverage of at least 0.8, compatible album positions and timing within 1% of the shorter duration clamped to two to five seconds. An independent album and equal known position can compensate for missing timing. An exact recording code can supply independent evidence. The localized-credit exception requires a single credit on each side in different scripts, an exact title of at least six characters, an exact independent album and a gap within one second. Inferred translations always require review. Writes additionally require matching recording codes or complete credits, title score at least 0.9 and known timing within two seconds.

Sort by confidence, score, known timing, availability, tier, smaller duration gap and ID. Group repeated releases of the leading recording. If two distinct confident recordings are separated by less than two points, mark the result ambiguous and abstain. Recompute decisions from original scores after each merge, before truncation.

Two narrow playback rules require known durations within one second and no conflicting years, disc or track numbers. Neither authorizes a write without a matching recording code.

- `attribution` permits a one-sided trailing `（翻自 Original Artist）` credit when the named original artist differs from the performer. The normalized remaining title, sole performer and independent album must agree. Ordinary cover labels and other version differences still block the match.
- `partial-credits` permits a two-artist listing whose full title precedes a dash-separated subtitle in a single-artist listing. The sole artist must occur literally in the pair. The short title needs at least three tokens and two substantial words totaling at least ten characters. Require a non-generic album on the longer listing, agreement with any supplied short-side album and no version tags. Close competing recordings still require review.

## 5. Albums and caches

Filter album searches by name, artist and year. Recheck the detail ID, name, volume and track membership. Only strong artist-backed albums transfer album evidence. Infer a translation only from a verified complete tracklist with different title scripts, complete credit coverage, album similarity at least 0.9, known durations, one compatible track within five seconds, a gap at most two seconds and no position conflicts.

Map the full edition, credits and year to a target album ID. Reuse details separately by that ID. Scope caches by algorithm revision, provider, subprovider, account, language and input metadata as applicable. Separate identity from short-lived availability. Only cache complete, successful empty lookups briefly. Failure, cancellation, rate limiting, partial pages and exhausted budgets cannot establish absence.

## 6. Retrieval and evaluation

Start with confirmed identities and cached albums, then query the cleaned title plus lead artist. If the full search is empty, try the complete East Asian portion of a bilingual name with the lead artist before album lookup. Keep both script runs as fallback queries and always score against the original metadata. If two artists are credited, the album is absent and the title has at least three tokens, try the full title with the second artist before shortening it. Options include fuller credits, interior and edge windows of two to four words, two- or three-character Chinese fragments, album lookup, aliases, title only, original text and one optional extra page. A per-provider `Frequency` callback discounts common query terms. Pool by target ID, retaining the winning metadata and query. Stop early only for a confident match passing the scenario's verification. Failed quality checks allow retrieval to continue. Default to eight retrieval calls, with probes separately limited by the result limit. `Context` controls cancellation and `Reserve` leaves time for verification. Adapters handle in-flight cancellation, request sharing and backoff.

Run `go run ./cmd/evaluate -repeat 50` in `reference/go` using the [decision fixtures](testdata/recording_decisions.json). Raw recall uses the first occurrence of each returned ID. Evaluate fixed-pool rank and both automatic decisions separately. Timings exclude network I/O. For operational validation stratify anonymized data by provider direction, language, edition, artist credits and missing fields. Split tuning and validation by recording or album. Include absent recordings and allow multiple correct release IDs.

Optional `groups` labels break down results by catalog direction, script, missing metadata or edition. Cases can appear in multiple groups and count once overall. `fixedWrongAmongReturned` includes review-only candidates and absent recordings. Automatic playback and playlist errors are calculated separately. Empty denominators yield null.
