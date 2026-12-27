# 跨平台歌曲搜索匹配算法规范（v1.0）

[English](SPEC.md) | 简体中文

本文档定义一套**编程语言无关的跨平台歌曲匹配算法规范**，用于在无通用录音码（ISRC）的多音乐平台之间，高精度定位同一录音版本。

规范引用的全部静态词表与数值阈值均位于 [`data/`](data/) 目录下，所有符合本规范的实现都必须 100% 通过 [`testdata/`](testdata/) 中的跨语言黄金测试用例集。

---

## 1. 数据模型

### 1.1 输入歌曲（`Track`）
```text
Track {
  id:          string   // 平台内唯一 ID
  title:       string   // 原始歌名
  artists:     string[] // 艺人名列表（允许单条内包含斜杠/逗号分隔的多艺人）
  album:       string   // 专辑名（无专辑时为空字符串）
  durationMs:  int      // 时长（毫秒，未知时为 0）
  trackNo:     int      // 专辑内 1-based 曲目序号（可选，未知为 0）
  year:        int      // 发行年份（可选，未知为 0）
  unavailable: bool     // 在该平台是否无版权/不可播放
}
```

### 1.2 标准化歌曲身份指纹（`TrackFingerprint`）
对目标歌曲只计算一次，所有召回路径的候选都转成同一结构进行比对：
```text
TrackFingerprint {
  cleanTitle:  string      // 剥离前导 "<艺人> - " 后的干净标题
  titleTokens: string[]    // 归一化后的实质词集（第 2 节）
  titleCore:   string[]    // 剥离 ()/[]/（）/【】 后的核心词集
  titleNums:   string[]    // 排序去重后的独立数字编号（如 "01"、"2"）
  qualifiers:  Set<string> // 严格版本限定词集合（第 2.4 节）
  artists:     string[]    // 原始艺人列表
  albumName:   string      // 去除首尾空白的专辑名
  durationMs:  int
  trackNo:     int
}
```

---

## 2. 文本归一化与分词

### 2.1 字符折叠（`normalizeInput`）
1. 执行 **Unicode NFKC** 归一化（统一半角片假名、全角 ASCII、连字、罗马数字，同时保留日文浊音/半浊音）。
2. 对非 ASCII 拉丁字母执行 **NFD** 并剥离组合重音符（`Mn`），例如 `Édith -> edith`、`Björk -> bjork`。
3. 全角 ASCII 转半角，统一转小写，并查表 [`data/cjk_fold.json`](data/cjk_fold.json) 将繁体中文与日文新字体折叠为简体中文（如 `夢 -> 梦`、`櫻/桜 -> 樱`、`樂/楽 -> 乐`、`東 -> 东`）。

### 2.2 剥离前导艺人前缀（`stripArtistPrefix`）
部分平台会把艺人拼在歌名前面（如 `林屿 - 微风`）。当标题包含 `" - "` / `" — "` / `" – "` 且左侧归一化后与任一已署名艺人重合（且右侧非空）时，取右侧作为 `cleanTitle`。

### 2.3 按文字脚本切分的实质分词（`substantiveTokens`）
1. 先执行 `normalizeInput`。
2. 将每个字符分为 `Digit`（数字）、`CJK`（汉字/假名/韩文/`ー`）、`Latin`（其他字母）、`None`（标点/空白）。
3. 遇 `None` 或 `CJK` ↔ `Latin/Digit` 边界即切词（保留 `Latin+Digit` 粘连如 `vol2`），例如 `"glow劇場版ver"` -> `["glow", "剧场版", "ver"]`。
4. 按 [`data/version_qualifiers.json`](data/version_qualifiers.json) 从左到右规整：
   - 合并双词版本短语（如 `off vocal` / `less vocal` / `without vocal` / `no vocal` / `minus one` / `backing track` -> `"inst"`，`sped up` -> `"spedup"`）；
   - 丢弃无害发行噪声词（`remaster`、`remastered`、`explicit`、`clean`）；
   - 映射标准标签（如 `伴奏` / `カラオケ` / `オフボーカル` / `消音版` -> `"inst"`，`翻唱` / `歌ってみた` / `tribute` -> `"cover"`）；
   - 剥离中文粘连版本后缀（如 `"微风伴奏版"` -> `["微风", "inst"]`）。

### 2.4 严格版本限定词（`extractQualifiers`）
提取落在 `strictQualifiers` 内的全部标签：
`inst`、`live`、`remix`、`dj`、`acoustic`、`demo`、`cover`、`lang_zh`、`lang_yue`、`lang_en`、`lang_ja`、`lang_ko`、`piano`、`guitar`、`spedup`、`slowed`、`pitched`、`female`、`male`。

两首歌**版本兼容**当且仅当两者的限定词集合**完全相等**：
- 原唱（`{}`）**绝不会**匹配伴奏（`{"inst"}`）或翻唱（`{"cover"}`），即使艺人、专辑、歌名、时长完全相同；
- 同为伴奏的不同写法（如 `Off Vocal` 与 `伴奏`）归一化后都是 `{"inst"}`，可以正常互配。

### 2.5 日文假名 ↔ 罗马音等价
使用 [`data/kana_romaji.json`](data/kana_romaji.json) 将片假名转为平假名，处理促音 `っ` 与长音 `ー`，同时生成 **赫本式（Hepburn）** 与 **训令式（Kunrei-shiki）** 两种罗马音。若两词相等或互为假名↔罗马音等价，则判定为等价词。

---

## 3. 相似度原语

### 3.1 字符加权无序词集相似度（`tokenSetSimilarity`）
按字符数（rune 数）加权计算无序匹配（先精确匹配，再匹配假名↔罗马音等价词）：
- `dice = min(1.0, 2 * overlapRunes / (weightA + weightB))`
- `containment = min(1.0, overlapRunes / min(weightA, weightB))`

### 3.2 论文查重式最长公共连续词块（`longestCommonTokenBlock`）
通过动态规划计算两词列间**最长的连续等价词块**，返回 `(blockTokens, blockRunes, minSideRunes)`。

该原语专治**双边各自带不同前后缀**（谁都不是谁的子集）的情况，例如 `"Midnight Breeze ~月光小夜曲~"` 与 `"夜色爵士 Midnight Breeze"` 共享连续核心块 `["midnight", "breeze"]`（14 字符）。

### 3.3 多艺人无序集合匹配（`matchArtistSets`）
按 `/ 、 , ， & ; ； + ×` 拆分多艺人后逐块归一，支持假名↔罗马音及单块内词序倒置（如 `"Tanaka Kenji"` ↔ `"Kenji Tanaka"`，词集 Dice ≥ 0.90），返回 `(anyOverlap, symmetricRatio)`。

### 3.4 专辑名相似度（`matchAlbumNameSimilarity`）
先检查数字编号是否冲突（`Vol.1` ≠ `Vol.2` 直接拒绝），再按 `dice >= 0.82` 或括号核心 `coreDice >= 0.90` 或子集 `containment == 1.0 && dice >= 0.72 && overlap >= 4` 判定。

---

## 4. 统一身份指纹比对器（`CompareFingerprints`）

任何召回阶段产出的候选都必须经过 `CompareFingerprints(targetFP, candidate, verifiedAlbumSim)`：

### 4.1 三道硬拒绝闸门（不可绕过）
1. **版本限定词闸门**：`qualifiersCompatible(tf.qualifiers, cf.qualifiers)` 必须为 `true`。
2. **标题序号互斥闸门**：两边都含独立数字编号且不一致（如 `OST 01` vs `OST 08`），直接拒绝。
3. **时长硬校验闸门**（两边均有 `durationMs > 0` 时）：
   - 严格标题匹配容差：艺人+专辑双中 `max(8s, 3%)`；单边命中 `max(4s, 3%)`；无艺人/专辑（Tier 1）`2s`。
   - 宽松子集/查重核心块容差（必须双边有时长）：有专辑命中 `<= 3s`；仅艺人命中 `<= 2s`。

### 4.2 双路径标题打分
- **路径 A（严格匹配）**：`dice >= 0.85`，或括号核心 `coreDice >= 0.90`（打分 `max(dice, coreDice * 0.95)`），或 `containment >= 1.0 && dice >= 0.72 && overlap >= 4`。
- **路径 B（宽松子集 / 论文查重核心块）**——仅在路径 A 未命中、且 `(artistHit || albumHit)` 且双边时长满足上方紧凑容差时启用：
  1. **无长度限制子集包含**：`containment >= 1.0 && overlap >= 4` -> 命中（覆盖任意长度/语种/词序/无符号前后缀，如 `Midnight Breeze warm sunset` ↔ `Midnight Breeze`）；
  2. **双边不同前后缀公共连续块**：设 `blockRatio = blockRunes / minSideRunes`：
     - 艺人+专辑双中：`blockRunes >= 4 && blockRatio >= 0.45`
     - 仅专辑命中（兼容日文汉字 vs 罗马音艺人）：`blockRunes >= 5 && blockRatio >= 0.45`
     - 仅艺人命中（单曲/不同专辑名）：`blockRunes >= 6 && blockRatio >= 0.50`

### 4.3 置信层级与确定性排序
- **Tier 3**：命中艺人；
- **Tier 2**：命中专辑（兼容日文汉字 vs 罗马音艺人）；
- **Tier 1**：仅严格标题 + 紧凑时长 `<= 2s` + 重合字符 `>= 4`（不允许通过宽松标题进入 Tier 1）。

排序按严格字典序从高到低：
1. `tier`（3 > 2 > 1）
2. `playable`（可播优先）
3. `albumHit`（**艺人+专辑+歌名三全中**永远高于单中艺人，也永远高于标题 100% 全同但歌手不对的翻唱）
4. `artistRatio`（多艺人重合度高者优先）
5. `albumSim`（专辑相似度高者优先，若专辑内曲目序号一致再加 `+0.05`）
6. `titleSim`（标题相似度/查重分高者优先）
7. `diff`（时长差最小者优先）

---

## 5. 同专辑曲目表匹配与纯译名兜底（`MatchFromAlbumTracks`）

拿到已验证的同专辑曲目表后：
1. **第一遍**：全曲跑 `CompareFingerprints(tf, track, verifiedAlbumSim)`，有命中立即返回；
2. **第二遍（纯译名唯一时长兜底）**：仅当第一遍无任何标题重合、且 `tf.durationMs > 0`、且该专辑本身已通过艺人或发行年份确认（`albumTier >= 2`）时：
   - 同样先过**版本限定词闸门**与**序号互斥闸门**（彻底排除同秒伴奏/翻唱）；
   - 统计落在 `tf.durationMs ± 5s` 内的合法曲目数；
   - **仅当且仅当唯一 1 首**落在 `±5s` 内、且该曲 `diff <= 2s`、且若双边有 `trackNo` 则序号一致时才放行；出现 2 首及以上直接拒判（绝不瞎猜）。

---

## 6. 三跳概率早停召回漏斗

按命中概率由高到低依次推进，一旦拿到**可播的 Tier-2 / Tier-3 命中**立刻停止：

1. **Stage 1（快路径，覆盖约 90%，1 次请求即停）**：`cleanTitle + 主艺人`（多艺人补充前 3 艺人）。
2. **Stage 2（专辑曲目表反查，按专辑持久化缓存）**：有专辑名时搜目标平台同一专辑并拉取整张曲目表（同专辑其他歌后续 0 额外请求），送入 `MatchFromAlbumTracks`。
3. **Stage 3（格式无关短语补搜）**：调用 `ExtractFallbackPhrases` 提取最多 4 条短语（≥ 3 个有效字符、不硬编码任何分隔符）：
   - 去括号核心；
   - 按拉丁 vs 中日韩文字块拆出的连续短语（如 `Midnight Breeze ~月光小夜曲~` / `午后微风 Midnight Breeze` -> `Midnight Breeze` + 中文块）；
   - ≥ 3 词同语种标题的前 2 词与后 2 词（如 `Midnight Breeze warm sunset` / `warm sunset Midnight Breeze` -> `Midnight Breeze` + `warm sunset`）。
   - 组合 `短语 + 主艺人` 与 `歌名 + 专辑` 补搜，全部候选仍必须通过 `CompareFingerprints` 校验。
