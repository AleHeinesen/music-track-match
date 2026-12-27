# music-track-match

[English](README.md) | 简体中文

一套**编程语言无关的跨平台歌曲搜索匹配算法规范、可移植 JSON 词表与跨语言黄金测试用例集**，专为中日英混合曲库设计（适用于无通用 ISRC 编号的多音乐平台跨源对齐场景）。

## 解决什么问题

多数音乐平台接口不返回通用 `ISRC` 录音码，同一首歌在不同平台的命名差异极大：

- 任意分隔符或无分隔符的前后缀副标题（`Midnight Breeze ~月光小夜曲~`、`Midnight Breeze 午后微风`、`午后微风 Midnight Breeze`、`Midnight Breeze warm sunset`、`warm sunset Midnight Breeze`）
- 双边各自带不同前后缀（`Midnight Breeze ~月光小夜曲~` vs `夜色爵士 Midnight Breeze`）
- 同专辑下不同语言的纯译名（`星海序曲` vs `Starlight Overture`）
- 繁体中文 / 日文新字体 vs 简体中文（`夢の櫻樂` vs `梦の樱乐`）
- 日文假名 vs 罗马音（`ミライ` vs `Mirai`、`キラキラ` vs `kirakira`）
- **同艺人 + 同专辑 + 同歌名 + 同秒时长**的版本陷阱（原唱 vs `Instrumental` / `Off Vocal` / `カラオケ` / `伴奏` / `Cover` / `翻唱`）

本规范不依赖脆弱的符号正则补丁，而是由三部分组成：

1. **标准化歌曲身份指纹（`TrackFingerprint`）**：为每首歌一次性抽取清洗后的标题词集、括号核心词、独立序号、严格版本限定词、无序多艺人集合、专辑与时长。
2. **统一硬闸门 + 论文查重核心块比对器（`CompareFingerprints`）**：
   - 硬拒绝闸门：**原唱与 Inst/Cover/Live/Remix/钢琴版/语种版绝不互串**、序号冲突（`OST 01` ≠ `OST 08`）直接否决、自适应时长硬校验；
   - 论文查重式最长公共连续词块匹配 + 「歌名 + 多艺人 + 专辑 + 时长」联合排序（防止标题 100% 相同的翻唱截胡原版）。
3. **按命中概率排序的三跳早停召回漏斗**：
   - **Stage 1（快路径，覆盖约 90%，1 次请求即停）**：`完整歌名 + 艺人`；
   - **Stage 2（专辑曲目表反查，按专辑缓存复用）**：定位目标平台同一张专辑并拉出整张曲目表（含严格的纯译名唯一时长兜底）；
   - **Stage 3（格式无关短语补搜）**：不写死任何符号，按语种文字块（拉丁 vs 中日韩）与多词首尾短语（前 2 词 / 后 2 词）补搜，结果全部过同一套指纹校验器。

## 仓库结构

```text
music-track-match/
├── SPEC.md                          # 完整语言无关算法规范（英文）
├── SPEC.zh-CN.md                    # 完整语言无关算法规范（简体中文）
├── data/                            # 机器可读 JSON 词表与默认阈值（任意语言直接加载）
│   ├── cjk_fold.json                # 繁体/日文新字体 -> 简体归一表（289 条）
│   ├── kana_romaji.json             # 假名 -> [赫本式, 训令式] 罗马音表（122 条）
│   ├── version_qualifiers.json      # 版本限定词、多词短语、中文后缀、无害噪声词
│   └── config_defaults.json         # 全部默认阈值与时长容差
├── testdata/                        # 跨语言黄金测试用例集（JSON）
│   ├── track_match_cases.json       # 核心匹配、双边前后缀、Inst/Cover 隔离、编号冲突等
│   ├── album_match_cases.json       # 同专辑反查、纯译名唯一时长兜底、卷号冲突等
│   ├── fallback_phrase_cases.json   # 无符号语种块与首尾短语提取用例
│   └── recall_funnel_cases.json     # 端到端三跳早停召回场景
└── reference/
    └── go/                          # 独立 Go 参考实现（直接加载 data/ 并校验全部 testdata/）
```

## 如何在任意语言中使用

1. 阅读 [SPEC.zh-CN.md](SPEC.zh-CN.md)（或 [SPEC.md](SPEC.md)）；
2. 在你的语言（TypeScript / Python / Rust / Swift / Kotlin / Dart / Go 等）里直接读取 [`data/`](data/) 下的 4 个 JSON 文件；
3. 按规范实现 `BuildFingerprint`、`CompareFingerprints`、`MatchFromAlbumTracks`、`ExtractFallbackPhrases` 和三跳 `RecallEngine`；
4. 用 [`testdata/`](testdata/) 中的全部 JSON 用例跑一遍验收，100% 通过即符合规范。

## 直接引入 Go 参考包

[`reference/go`](reference/go/README.md) 是一个独立、零配置的标准 Go module（内置嵌入 `data/*.json` 词表，并由 CI 校验与根目录 `data/*.json` 逐字节一致）：

```bash
go get github.com/AleHeinesen/music-track-match/reference/go@main
```

```go
import trackmatch "github.com/AleHeinesen/music-track-match/reference/go"

m := trackmatch.Default()
best, ok := m.MatchTrack(target, candidates)
```

本地运行全量一致性测试：

```bash
cd reference/go
go test -count=1 -v -race ./...
```

## 欢迎贡献边界案例

如果遇到新的跨平台匹配边界场景，欢迎提 Issue / PR，将脱敏/虚构后的用例补充进 [`testdata/track_match_cases.json`](testdata/track_match_cases.json)。

## 开源协议

[MIT](LICENSE)
