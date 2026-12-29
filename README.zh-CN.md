# music-track-match

[English](README.md) | 简体中文

用歌曲元数据在另一个音乐平台寻找同一版录音。可以直接对已有候选排序，也可以限定时间和请求次数，边搜索边比较。离线匹配只需 JSON 元数据，无需音频文件或账号。在线搜索由接入方提供平台接口。

[Go 接入指南](reference/go/README.md) · [匹配规则](SPEC.zh-CN.md) · [JSON 词表](data/) · [测试样例](testdata/) · [MIT 许可](LICENSE)

## 怎样判断是不是同一版录音？

同一版录音可能收录在多张专辑里。现场版、翻唱或混音版也可能与录音室版同名、同歌手，甚至时长相同。程序先核对录音身份，接入方再从合适的版本里选择音质。

| 目标歌名 | 候选歌名 | 歌手、专辑和时长一致时的判断 |
| --- | --- | --- |
| `XXX Tea Funk` | `Tea Funk XXX` | 可以匹配。完整词组发生移位，原词序完全一致的候选仍然优先。 |
| `Warm Sunset Tea Funk` | `Tea Funk Summer Nights` | 只供复核。共同的 `Tea Funk` 在两侧标题中占比都偏低。 |
| `微风电影主题曲` | `微风` | 识别“电影主题曲”这段描述后，比较歌名正文。 |
| `Rain (Live)` | `Snow (Live)` | 拒绝。共同的现场版标签不计入歌名相似度。 |
| `Rain (Alice Remix)` | `Rain (Bob Remix)` | 拒绝。两侧标明的混音师不同。 |

匹配器按字段分别比较。歌名和专辑名看连续词块、词序，以及重合部分在**两边各占多少**。歌手按一对一配对，同时核对专辑版次、时长、碟号和曲序。假名与罗马音、繁简异体字、合作署名、可信别名和有效的 ISRC 录音码也会参与判断。时长缺失时保留未知状态，“未知专辑”等占位名称不加分。

有的平台会附上“翻自”署名，有的平台会略去副标题或部分艺人。若其他字段能相互印证且时差不超过一秒，匹配器可以推荐对应音源。仅凭这两种补充规则不会自动写入歌单。详见[判定规则](SPEC.zh-CN.md)。

## 用 Go 试一遍

在 Go 项目中安装[参考实现](reference/go/go.mod)。模块已经内置词表。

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

运行结果

```text
studio title=0.96 confident=true write=true
```

## 如何使用返回结果

| 场景 | 接口 | 使用方法 |
| --- | --- | --- |
| 展示备选歌曲 | `RankCandidates` 或 `MatchTrack` | 返回的候选可能仍需复核。可查看评分中的 `Path`、`CoverageTarget`、`CoverageCandidate`、`Margin` 和 `Ambiguous`。 |
| 自动换源播放 | `Score.Confident` 加平台音质核验 | 确认候选有可播音质。核验失败且找不到合适替代时保留原曲。 |
| 加入歌单或按元数据查重 | `Score.SafeForWrite()` | 用入选的目标平台 ID 提交并回读。不同平台的 ID 不能直接互认。 |

`Score.Value` 用于排序，`TitleSim` 表示歌名相似度。两者都不能解读为匹配成功的概率。即使只请求第一名，匹配器也会先比较不同录音之间的差距，标记无法可靠区分的结果。

## 怎样减少搜索请求？

实现 `Provider` 接口，调用 [`RecallWithOptions`](reference/go/README.md)。默认最多进行 **8 次检索**。传入验证函数时，默认最多核验 **3 个候选**。一次平台接口调用可能包含多个 HTTP 请求。

1. 优先复用已核验的专辑曲目表。缓存未命中时，先搜完整清洗歌名和主艺人。
2. 每次查询后，按目标平台 ID 合并候选并重新排序。高置信候选通过核验后即可结束。
3. 证据不足时，按结果补搜完整署名、别名、专辑、纯歌名或短语。例如 `Morning Tea Funk Evening` 可以抽出中间的 `Tea Funk` 搜索。通过 `Frequency` 传入该平台的词频，可以降低常见词的检索优先级。
4. 音质核验失败后，继续检查同一录音的其他发行或补搜。`PageProvider` 支持追加一页。平台请求应绑定同一个上下文，让取消信号传到正在进行的网络请求。

排序范围限于平台在预算内返回的候选。字段定义、评分细节、缓存键和判定条件见[匹配规范](SPEC.zh-CN.md)。

## 复现离线评估

在仓库根目录执行以下命令。

```sh
cd reference/go
go vet ./...
go test -count=1 -race ./...
go run ./cmd/evaluate -repeat 50
go test -run '^$' -bench '^BenchmarkMixedCatalogPage$' -benchmem -count=5 .
```

[26 个合成样例](testdata/recording_decisions.json)中，16 个有对应录音，10 个没有。固定候选集里，16 个可匹配样例中有 15 个把正确录音排在第一位。全部 26 个样例中，模拟自动播放接受 13 个，模拟歌单写入接受 11 个，两者均未误接收。18 个有排序结果的样例中，有 3 个首位不正确，其中 2 个在目标平台没有对应录音。这 3 个结果都只供复核。

这些结果用于回归测试。`-repeat` 只增加计时次数。性能基准每批比较 50 个混合候选，仅测本地排序。评估线上准确率和速度还需要按平台方向采集有标注的样本并测量网络耗时。

## 移植与贡献

移植到其他语言时，可对照[算法规范](SPEC.zh-CN.md)、[归一化词表和阈值](data/)以及[跨语言测试数据](testdata/)。遇到新的边界情况，欢迎补充合成或脱敏用例。目标平台没有对应录音时将 `correctIds` 设为空数组。同一录音有多个发行时可列出多个正确 ID。可用 `groups` 标记缺失字段、多人署名等场景，分别查看统计结果。
