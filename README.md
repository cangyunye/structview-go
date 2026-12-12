# structview-go

`structview` 的 Go 单二进制实现：YAML spec 配置驱动的定长/分隔符协议文件美化打印工具，面向 Linux 终端。

从 [cangyunye/structview](https://github.com/cangyunye/structview) 的 Go 版本独立而来，保留配置驱动解析与终端表格美化，去掉 Python 运行时。

## 特性

- **定长（fixed）**：按字节切片，`len` 一律按字节；支持 GBK 中文、隐含小数、日期、枚举；`allow_short` 允许记录尾部整段缺字段
- **变长分隔符（delimited）**：单字符分隔符走 CSV 引号规则，多字符走普通 split
- **配置驱动**：`.structview/config.yaml` + `specs/*.yaml`，改配置即生效
- **头/体/尾**：同名 `.head.yaml` / `.tail.yaml` sidecar
- **编码**：BOM / UTF-8 / GB18030 / GBK / Latin-1 / UTF-16 / UTF-32
- **行尾**：自动识别 DOS(CRLF) / Unix(LF) / Mac(CR) / 混用；UTF-16/32 的多字节行尾按编码切分，不计入字段字节
- **视图**：`table` / `detail` / `hex`，圆角全框线表格、类型着色、CJK 宽度、宽表按终端宽度分段
- **字段别名**：spec 的 `fields` 支持 `alias`，表格/详情/`spec check` 显示 `英文名 · 中文译名`
- **交互查看**：TTY 下 `table` / `detail` 自动进入 bubbletea 视图，支持滚动、翻页、字段分段切换、table↔detail；`--no-tui`、`SV_NO_TUI` 或管道输出保持静态
- **按序号改值**：`--edit 3.字段=值` 只改写目标行中的目标字段，保留编码/BOM/行尾；`--dry-run` 预览
- **单静态二进制**：Linux amd64 约 7.6 MB（UPX 后约 2.2 MB）

## 安装

### 下载 Release

```bash
curl -L https://github.com/cangyunye/structview-go/releases/latest/download/structview_0.3.0_linux_amd64.tar.gz | tar xz
sudo install -m 0755 sv /usr/local/bin/sv
```

### 发布平台

| 系统 | 架构 | 压缩 |
|---|---|---|
| Linux | 386 / amd64 / armv7 / arm64 | UPX |
| Windows | amd64 | UPX（zip） |
| macOS | amd64 / arm64 | 普通 tar.gz |

UPX 5.x 不支持 macOS；`--force-macos` 生成的 arm64 二进制会崩溃，因此 macOS 资产保持普通 tar.gz（下载仍是压缩包，只是二进制未经过 UPX）。Linux/Windows 资产全部使用 `upx --best --lzma`。

### go install

```bash
go install github.com/cangyunye/structview-go/cmd/sv@latest
```

> `sv` 与 runit 的 `/usr/bin/sv` 同名。若 `command -v sv` 指向 runit，可把二进制重命名为 `structview` 使用。

## 构建

需要 Go 1.26+。

```bash
make build          # -> bin/sv
make test
make cross          # Linux amd64/arm64 静态二进制
make size
```

手动构建：

```bash
CGO_ENABLED=0 go build -trimpath -buildvcs=false \
  -ldflags="-s -w -buildid=" -o bin/sv ./cmd/sv
```

可选压缩（Linux/Windows 二进制）：

```bash
make upx            # 约 6.0 MB -> 1.7 MB
```

UPX 会增加启动解压时间，也可能被安全软件误报，默认不使用；macOS 不支持 UPX。

## 使用

把 `sv` 放在包含 `.structview/config.yaml` 或 `specs/` 的目录（也支持放在其 `bin/` 子目录），即可从**任意工作目录**运行：程序会从可执行文件所在目录向上查找项目根；只有找不到时才回退到当前工作目录（兼容 `go install` 到 GOBIN 的旧用法）。

```bash
sv read samples/data/T1.111.2020.csv
sv read samples/data/T2.333.2026.csv
sv read samples/data/prod.222.2026.txt -t detail
sv read samples/data/T1.111.2020.csv -r 2-3
sv read samples/data/T1.111.2020.csv --edit 2.交易金额=20000 --dry-run
sv read samples/data/T1.111.2020.csv --edit 2.交易金额=200.00
sv spec check specs/t1-111.yaml
sv detect samples/data/unknown.dat
cat samples/data/T1.111.2020.csv | sv read -p specs/t1-111.yaml -e gbk -
```

在终端直接运行 `table` / `detail` 时会进入交互视图（stdin/stdout 都是 TTY 时）：

| 按键 | table | detail |
|---|---|---|
| `↑/↓`、`j/k` | 逐记录滚动 | 滚动当前记录 |
| `PgUp/PgDn`、`Space`、`b` | 翻页 | 翻页 |
| `Home/End`、`g/G` | 首条/末条 | — |
| `←/→`、`h/l` | 切换字段分段 | — |
| `d` / `t` | 进入详情 / — | 返回表格 |
| `n` / `p` | — | 下/上一条记录 |
| `q`、`Esc`、`Ctrl-C` | 退出 | 退出 |

管道、重定向、`TERM=dumb`、`--no-tui` 或 `SV_NO_TUI` 时仍输出完整静态结果，适合 `less` 和脚本。交互视图使用 alt-screen；退出后会把最后一帧回显到普通 scrollback，再输出 trailer/警告。

本仓库自带示例 `specs/`、`samples/` 和 `.structview/config.yaml`；spec/配置从任意目录都能命中，示例中的数据文件路径按实际位置调整（或使用绝对路径）。

配置/路径解析：`specs_dir`、`overrides[].spec` 相对**项目根**（可执行文件向上找到的目录）解析；`specs_dir` 默认 `specs`、`.structview/specs`；`overrides` 的 glob 匹配 basename，优先于 spec 自带 `match`。CLI 显式参数（`-p/--proto`、输入文件路径）仍相对**当前工作目录**。

### 环境变量

| 变量 | 作用 |
|---|---|
| `SV_NO_TUI` | 非空时等同 `--no-tui`；`SV_NO_TUI= sv read …` 置空可临时恢复交互视图 |
| `COLUMNS` | 正整数时作为表格布局宽度，优先于终端实际宽度 |
| `NO_COLOR` / `FORCE_COLOR` | 非空时禁用 / 强制彩色输出 |
| `TERM=dumb` | 禁用彩色与交互视图 |

表格布局宽度依次取 `COLUMNS` → stdout 所在终端 → stderr → stdin → 80，所以 `sv read f > out` 重定向时仍按当前终端宽度分段。需要固定宽度用 `COLUMNS`，或用 `--per-line N` 直接指定每行字段数（`0` = 不分段）。

## 修改记录值（`--edit`）

`read` 支持 `--edit <序号>.<字段>=<值>`，按表格 `#` 列的体记录序号直接改写文件；可重复指定多个字段：

```bash
sv read samples/data/T1.111.2020.csv --edit 2.交易金额=20000 --dry-run  # 只预览
sv read samples/data/T1.111.2020.csv --edit 2.交易金额=200.00          # 写回
sv read samples/data/prod.222.2026.txt --edit 1.RATE=0.5 --edit 3.ST=停售
```

- 字段可写 spec 里的名字，也可写 1-based 列序号（如 `3.2=...`）；头/尾段不参与序号，只改体记录。
- `-r/--records` 只影响打印，不影响 `--edit` 的序号定位（序号始终是完整文件的体记录序号）。
- 值可写文件里的原始形式，也可写展示形式：金额 `100.50`（按 `scale` 还原为 `10050`）、日期 `2026-01-02`、时间 `09:30:00`、枚举显示值、带空格的十六进制。
- **CSV/分隔符**：只替换目标单元格在该行中的字节区间；其他单元格、引号风格、分隔符原样保留。新值含分隔符/引号时自动加引号；含换行则拒绝。
- **定长**：只替换字段的 `[offset, offset+len)` 字节区间；长度不足时沿用原字段补位风格（右侧空格/左侧空格/左侧 0），否则按“数值左补 0、文本右补空格”；超长报错（GBK 汉字按 2 字节）。
- 编码、BOM、目标行原有行尾（CRLF/LF/CR）保持不变；未修改的行逐字节原样保留。
- 写回前会重新解析校验目标字段，并校验只有目标行发生变化；通过后临时文件 + 原子 rename 写回。`--dry-run` 显示旧/新行预览，不落盘。
- 限制：仅支持定长/分隔符；`-`（stdin）、JSON、头/尾段不支持编辑；引号内含换行的 CSV 本就不支持。

## 字段别名（alias）

```yaml
fields:
  - {name: PROD_CD, alias: 产品代码, len: 8,  type: str}
  - {name: RATE,    alias: 费率,     len: 7,  type: dec, scale: 5}
```

- `alias` 只影响展示，不改变解析、字节长度或格式化。
- table 表头、detail 字段列、head/tail、`sv spec check` 都显示 `name · alias`。
- alias 与 name 相同时只显示一次。
- Python 版会忽略这个附加键，spec 可共用。

## 配置兼容性

保留：

- `.structview/config.yaml` 的 `specs_dir` / `overrides`
- spec 顶层 `name` / `match` / `format`（fixed/delimited）/ `encoding` / `delimiter` / `quote` / `escape` / `record_len` / `allow_short` / `fields`
- 字段 `name` / `alias` / `type` / `len`（别名 `length`）/ `fmt` / `scale` / `map` / `encoding` / `sample`
- 同名 `.head.yaml` / `.tail.yaml` sidecar（映射式或顶层列表式）

不包含（与 Python 版相比）：

- JSON 视图（整体/JSON Lines/kv/pretty/内嵌日志）；`format: json` 会返回明确错误
- `sv gen`、`sv spec infer`、`sv init`、`.structview/spec_index.json` 索引缓存
- rich 的逐字节输出；Go 版 detail/spec check 自动换行，TUI 提供分页/滚动
- Big5 编码（如需可加回，约 +337 KB）
- `detect` 对日志内嵌 JSON 块的提取（只识别整体 JSON / JSON Lines）

## 技术栈

| 用途 | 选择 | 说明 |
|---|---|---|
| CLI | `github.com/spf13/cobra` | 子命令、flag、help、版本 |
| 项目配置 | `gopkg.in/yaml.v3` | 直接读取 `.structview/config.yaml` |
| spec 文件 | `gopkg.in/yaml.v3` + `yaml.Node` | 保留 enum 键原文/前导零 |
| 日期时间 | `time.Parse` + `time.Format` | 严格校验，固定输出 |
| 表格 | `charm.land/lipgloss/v2/table` | 圆角全框线、表头线、列分隔、宽度上限 |
| 交互 TUI | `charm.land/bubbletea/v2` + `charm.land/bubbles/v2` | viewport 滚动、key 绑定、翻页与 table↔detail |
| 编码 | `golang.org/x/text` | GBK/GB18030/Latin-1 + 手动 UTF-16/32 |
| 小数 | `github.com/shopspring/decimal` | 半偶舍入，对齐 Python `Decimal.quantize` |

### 体积

Linux amd64，`-s -w -trimpath -buildvcs=false`：

| 版本 | 二进制 | tar.gz |
|---|---:|---:|
| 初始（Viper + Carbon + Big5） | 9.3 MB | 3.7 MB |
| 去掉 Viper | 6.5 MB | — |
| 再去掉 Carbon + Big5 | 6.0 MB | 2.4 MB |
| 加入 bubbletea/bubbles（交互 TUI） | **7.6 MB** | **2.9 MB** |
| 可选 UPX | 2.2 MB | 2.2 MB |

关键发现：Viper 的 `afero` 依赖会把 `net/http`、`crypto/tls`、`crypto/x509` 拉进二进制约 2.8 MB；项目配置只有两个键，直接用 `yaml.v3` 更合适。

## 与 Python 版的视觉差异

- Go 版所有表格使用圆角全框线（`╭┬╮ ├┼┤ ╰┴╯`）；Python rich 的 table 使用 `MINIMAL_HEAVY_HEAD`，无外框
- Go 版 TTY 下 table/detail 进入 bubbletea 交互视图；Python 版用 rich 逐页打印
- Go 版 table 超宽单元格用 `…` 截断；detail/spec check 自动换行，不丢内容
- detail、head/tail、spec check 与 table 统一为框线表格
- 语义（字段值、类型、偏移、警告、头/尾段、记录数）保持一致

## 开发

```bash
go test ./...
go vet ./...
gofmt -w .
```

## 发布

打 tag 后由 GitHub Actions + GoReleaser 构建 Linux amd64/arm64 资产：

```bash
git tag -a v0.3.0 -m "v0.3.0"
git push origin v0.3.0
```

手动构建 release 资产：

```bash
make cross VERSION=0.3.0
```

## License

MIT
