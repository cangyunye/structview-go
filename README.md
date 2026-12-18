# structview-go

`structview` 的 Go 单二进制实现：YAML spec 配置驱动的定长/分隔符协议文件美化打印工具，面向 Linux 终端。

从 [cangyunye/structview](https://github.com/cangyunye/structview) 的 Go 版本独立而来，保留配置驱动解析与终端表格美化，去掉 Python 运行时。

## 特性

- **定长（fixed）**：按字节切片，`len` 一律按字节；支持 GBK 中文、隐含小数、日期、枚举；`allow_short` 允许记录尾部整段缺字段
- **变长分隔符（delimited）**：单字符分隔符走 CSV 引号规则，多字符走普通 split
- **配置驱动**：`.structview/config.yaml` + `specs/*.yaml`，改配置即生效
- **头/体/尾**：同名 `.head.yaml` / `.tail.yaml` sidecar
- **编码**：BOM / UTF-8 / GB18030 / GBK / Latin-1 / UTF-16 / UTF-32
- **终端编码**：输出跟随 locale 的字符集（GBK、GB18030、ISO-8859 等），GBK 终端下表格、提示与报错不再乱码；参数与交互输入按同一字符集解码；TUI 一并适配；`SV_IOENCODING` 可强制
- **行尾**：自动识别 DOS(CRLF) / Unix(LF) / Mac(CR) / 混用；UTF-16/32 的多字节行尾按编码切分，不计入字段字节
- **视图**：`table` / `detail` / `hex` / `json` / `yaml`，缺省 `detail`（`-t/--view` 或 `SV_VIEW` 可切），圆角全框线表格、类型着色、CJK 宽度、宽表按终端宽度分段；`json`/`yaml` 是给程序读的结构化输出
- **字段别名**：spec 的 `fields` 支持 `alias`，表格/详情/`spec check` 显示 `英文名 · 中文译名`
- **交互查看**：TTY 下 `table` / `detail` 自动进入 bubbletea 视图，支持滚动、翻页、字段分段切换、table↔detail；`--no-tui`、`SV_NO_TUI` 或管道输出保持静态
- **双文件比较（`sv diff`）**：共用协议的按位置差异比较（头部/体/尾部，不排序），比较原始值；支持仅差异、带“差异”列的 detail、JSON 三种输出；`-t/--view` 或 `SV_DIFF_VIEW` 控制
- **单文件检查（`sv check`）**：`sv check <file> '<表达式>'` 按预期表达式检查任意头/体/尾字段，位置参数可空；默认只比较原始值，`--strict` / `SV_CHECK_STRICT` 才额外校验引用字段的声明类型；另提供显式 `int/dec/date/time/trim` 语义函数
- **改值（`sv edit`）**：jq 风格表达式 `'#3.交易金额=200.00'`；`#1-5` / `#1,3` / `#*` 批量，`#0` / `#-1` 改文件头/尾；先全量校验、全有或全无，再原子写回，只动目标字段的字节，编码/BOM/行尾不变；`--dry-run`、交互模式、`--json`
- **`sv-web`**：独立二进制，在本机浏览器里按表单改值，逐字段校验、预览后写回
- **单静态二进制**：Linux amd64 约 8.4 MB（UPX 后约 2.3 MB）

## 安装

### 下载 Release

```bash
curl -L https://github.com/cangyunye/structview-go/releases/latest/download/structview_0.7.0_linux_amd64.tar.gz | tar xz
sudo install -m 0755 sv /usr/local/bin/sv
sudo install -m 0755 sv-web /usr/local/bin/sv-web   # 可选：浏览器编辑器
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
go install github.com/cangyunye/structview-go/cmd/sv-web@latest   # 可选
```

> `sv` 与 runit 的 `/usr/bin/sv` 同名。若 `command -v sv` 指向 runit，可把二进制重命名为 `structview` 使用。

## 构建

需要 Go 1.26+。

```bash
make build          # -> bin/sv
make build-web      # -> bin/sv-web（独立二进制；sv 本体不引入 net/http）
make test
make cross          # Linux amd64/arm64 静态二进制（sv 与 sv-web）
make size
```

手动构建：

```bash
CGO_ENABLED=0 go build -trimpath -buildvcs=false \
  -ldflags="-s -w -buildid=" -o bin/sv ./cmd/sv
CGO_ENABLED=0 go build -trimpath -buildvcs=false \
  -ldflags="-s -w -buildid=" -o bin/sv-web ./cmd/sv-web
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
sv read samples/data/prod.222.2026.txt -t table
sv read samples/data/T1.111.2020.csv -r 2-3
sv read samples/data/T2.333.2026.csv -t json | jq .records[0]   # 结构化输出（给程序读）
sv edit samples/data/T2.333.2026.csv --dry-run '#2.交易金额 = 100.00'   # 只预览
sv edit samples/data/T1.111.2020.csv '#*.状态 = "00"'                   # 批量写回
sv diff old.csv new.csv -p specs/t2-333.yaml
sv diff old.csv new.csv -p specs/t2-333.yaml -t detail
sv diff old.csv new.csv -p specs/t2-333.yaml -t json
sv check data/boss.03 -p specs/cdr.yaml 'head[1].1 == "H"; body[3].7 == "13502406455"'
sv check --strict data/boss.03 -p specs/cdr.yaml 'body[1].3 == "00038"'
sv spec check specs/t1-111.yaml
sv detect samples/data/unknown.dat
cat samples/data/T1.111.2020.csv | sv read -p specs/t1-111.yaml -e gbk -
```

在终端直接运行（缺省 `detail` 视图）时会进入交互视图（stdin/stdout 都是 TTY 时）：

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

### 双文件比较（`sv diff`）

```bash
sv diff [flags] <left> <right>
```

- 只做双文件比较，两侧必须共用同一协议，只保留 `-p/--proto`；自动识别到不同协议时报错，要求 `-p` 指定。
- 头部、体、尾部按原始序号位置比较，**不排序、不重新编号**；比较基于字段原始值 `Raw`，不按格式化显示值。
- 输出方式由 `-t/--view` 或 `SV_DIFF_VIEW` 控制，参数优先，缺省 `diff`：
  - `diff`：只输出差异；
  - `detail`：完整文档，字段表多一列“差异”（静态输出，不进入 TUI）；
  - `json`：结构化结果，编码跟 `read -t json` 一样跟随终端 locale；脚本需要 UTF-8 时用 `SV_IOENCODING=utf-8`。
- 退出码：`0` 无差异，`1` 有差异，`2` 用法/读取/协议错误。

### 单文件预期检查（`sv check`）

```bash
sv check [--strict] <file> '<预期表达式>'
```

- 只检查单个文件，不区分左右；表达式是必需的位置参数，可为空字符串 `""`（检查 0 项，直接通过）。
- 多项检查用 `;` 分隔：`head`/`body`/`tail` 表示整段，`head[1].1`、`head.2`、`body[3].7`、`body[3].交易金额`、`body[2-4].7`、`body[last].7`、`body[*].7`、`tail[1].2` 定位到记录/字段。
- 字段按协议 `name` 或 1 起始序号选择；`alias` 只展示，不作为选择器。
- 默认非严格：`==`、`!=`、`=~`、`!~` 只比较原始原文，不校验声明类型。预期值写文件里的原始格式（如日期 `20141230`、整数 `00038`、小数 `10050`、枚举 `00`、时间 `231000`）。
- `--strict` / `SV_CHECK_STRICT`（参数优先，默认关闭）只额外校验表达式引用字段的声明类型（`int/dec/date/time/hex` 解析合法；`enum` 原始码在 `map` 内），不转换预期值、不改变比较值。
- 显式语义函数与严格模式无关：`int(x)`、`dec(x)`、`date(x)`、`time(x)`、`trim(x)`、`count(x)`；语义函数返回规范值再比较，例如 `date(body[1].2) == "2026-01-01"`、`dec(body[1].3) == "100.50"`。
- 退出码：`0` 全部通过或空表达式，`1` 有检查失败，`2` 用法/读取/表达式语法错误。

完整语义见 [docs/diff-check-spec.md](docs/diff-check-spec.md)。

本仓库自带示例 `specs/`、`samples/` 和 `.structview/config.yaml`；spec/配置从任意目录都能命中，示例中的数据文件路径按实际位置调整（或使用绝对路径）。

spec 编写与校验见 [skills/sv-spec/SKILL.md](skills/sv-spec/SKILL.md)，双文件比较见 [skills/sv-diff/SKILL.md](skills/sv-diff/SKILL.md)，单文件预期检查见 [skills/sv-check/SKILL.md](skills/sv-check/SKILL.md)，`sv edit` 改值见 [skills/sv-edit/SKILL.md](skills/sv-edit/SKILL.md)（四份都是给 AI agent 用的独立 skill，可分别放入 `~/.agents/skills/` 或项目 `.zcode/skills/`）。

配置/路径解析：`specs_dir`、`overrides[].spec` 相对**项目根**（可执行文件向上找到的目录）解析；`specs_dir` 默认 `specs`、`.structview/specs`；`overrides` 的 glob 匹配 basename，优先于 spec 自带 `match`。CLI 显式参数（`-p/--proto`、输入文件路径）仍相对**当前工作目录**。

### 环境变量

| 变量 | 作用 |
|---|---|
| `SV_NO_TUI` | 非空时等同 `--no-tui`；`SV_NO_TUI= sv read …` 置空可临时恢复交互视图 |
| `SV_VIEW` | `sv read` 的缺省视图（`table`/`detail`/`hex`/`json`/`yaml`）；缺省 `detail`，`-t/--view` 优先 |
| `SV_DIFF_VIEW` | `sv diff` 的缺省视图（`diff`/`detail`/`json`）；缺省 `diff`，`-t/--view` 优先；不影响 `read` |
| `SV_CHECK_STRICT` | `1/true/on` 开启 `sv check --strict`，`0/false/off/空` 关闭；缺省关闭，`--strict=false` 可覆盖；其他值报用法错误 |
| `COLUMNS` | 正整数时作为表格布局宽度，优先于终端实际宽度 |
| `NO_COLOR` / `FORCE_COLOR` | 非空时禁用 / 强制彩色输出 |
| `SV_IOENCODING` | 强制终端字符集（`gbk`、`utf-8`、`gb18030`、`iso-8859-1`…），优先于 locale；locale 与终端实际编码不一致时用 |
| `TERM=dumb` | 禁用彩色与交互视图 |

表格布局宽度依次取 `COLUMNS` → stdout 所在终端 → stderr → stdin → 80，所以 `sv read f > out` 重定向时仍按当前终端宽度分段。需要固定宽度用 `COLUMNS`，或用 `--per-line N` 直接指定每行字段数（`0` = 不分段）。

### 终端编码（locale）

sv 自己的文字——表头、字段值、提示、警告、报错、TUI 帧、`sv edit` 交互界面、`sv-web` 控制台——按 **locale 的字符集**写：取 `SV_IOENCODING`，没有则取 `LC_ALL` → `LC_CTYPE` → `LANG` 的 codeset（`zh_CN.GBK` 的 `GBK`、`zh_CN.GB18030`、`en_US.ISO-8859-1`…）。locale 是 UTF-8、`C`/`POSIX`，或没写 codeset 时按 UTF-8 输出，与以前一致；Python 版靠 `sys.stdout.encoding` 自动得到的就是这个行为。

- GBK 终端：`✓` / `✗` / `⚠` 换成 GBK 里有的同宽度 `√` / `×` / `▲`；其余编不了的字符（emoji、生僻字）换成 `?`，两格宽的换 `〓` 以保持表格列对齐；圆角框线 `╭╮╰╯`、`·`、`→`、`…` 等 GBK 本身就有，保持原样
- 命令行参数按同一字符集解码：GBK 终端里 `sv read 对账.csv`、`sv edit f '#3.备注 = 人工核对'`、`-d '｜'` 都可用；文件仍以你敲的原始字节打开，显示用解码后的文字。UTF-8 写的脚本参数照常可用（合法 UTF-8 不转码）
- `sv edit` 交互模式里输入的行按 locale 解码；`sv-web` 页面里手输的路径同理，它和浏览器之间的 JSON 始终 UTF-8
- `-t json` / `-t yaml` 同样按 locale 的字符集输出（GBK 终端直接可读）；编不了的字符写成 `\uXXXX` 转义（JSON；emoji 用代理对）或 `\UXXXXXXXX`（YAML 双引号标量），数据不丢；`SV_IOENCODING=utf-8` 可强制 UTF-8
- 不受影响：`--json` 摘要（机器可读，始终 UTF-8）；`sv edit --stdout` / `-o` 写出的内容与 `sv read -` 读入的内容（文件自身编码）；被解析的文件（编码由 spec / `-e` / 探测决定）
- Windows：控制台由 Go 直接以 Unicode 写入，不做转码（重定向/管道才按 locale 生效）
- 支持 UTF-8、GBK / GB2312 / cp936 / ugbk / euc-cn、GB18030、ISO-8859-1…16、Windows-1250…1258、KOI8-R/U；其它 codeset（Big5、Shift_JIS…）按 UTF-8 输出

### 结构化输出（-t json / -t yaml）

`-t json` / `-t yaml` 把解析结果整体输出为 JSON / YAML，适合交给别的程序（`jq`、脚本、入库）：按终端 locale 的字符集输出（与其它视图一致，GBK 终端直接可读），locale 编不了的字符写成 `\uXXXX` 转义（JSON，emoji 用代理对）或 `\UXXXXXXXX`（YAML 双引号标量），数据不丢；没有表头、颜色和交互视图，备注与警告放在文档的 `notes` / `warnings` 里。`SV_IOENCODING=utf-8` 可强制 UTF-8（例如要用 `jq` 处理中文）。

```json
{
  "file": "T2.333.2026.csv",
  "spec": "T2 清算文件",
  "format": "delimited",
  "encoding": "gbk",
  "line_ending": "dos",
  "delimiter": "|",
  "header": {
    "name": "清算头",
    "fields": [
      {"name": "文件标识", "alias": "FILE_ID", "type": "str", "raw": "H", "value": "H"}
    ]
  },
  "records": [
    {
      "index": 1,
      "line": 2,
      "fields": [
        {"name": "商户号", "alias": "MERCHANT_ID", "type": "str", "raw": "M00012345", "value": "M00012345"},
        {"name": "交易金额", "alias": "TXN_AMT", "type": "dec", "raw": "10050", "value": "100.50", "scale": 2}
      ]
    }
  ],
  "trailer": {
    "name": "清算尾",
    "fields": [
      {"name": "校验码", "alias": "CHECK_CODE", "type": "hex", "raw": "A1B2C3D4", "value": "A1B2C3D4"}
    ]
  },
  "warnings": ["行尾混用 CRLF/LF/CR"],
  "notes": ["spec 来源: spec match: specs/t2-333.yaml"]
}
```

- 字段同时给 `raw`（文件里的原始文本，未 trim）与 `value`（展示值：`100.50`、枚举显示值等）；定长字段带 `offset` / `length`，`dec` 带 `scale`，`allow_short` 缺失的字段带 `missing: true`，解析错误带 `error`
- `records` 始终是数组（没有记录时为 `[]`）；`-r` 过滤照常生效；`header` / `trailer` / `delimiter` / `line_ending` 等按情况省略
- YAML 用 2 个空格缩进；`-t json` 与 `sv edit --json` 不是一回事——后者是修改摘要

## 修改记录值（`sv edit`）

`sv edit` 用 jq 风格的表达式改写字段值，默认原子写回原文件。`sv read` 只读，不再接受 `--edit`。

```bash
sv edit <file> ['#<记录>.<字段>=<值>' ...]
```

```text
  -p, --proto <spec.yaml>     强制指定协议 spec
  -f, --format fixed|delimited|auto
  -d, --delimiter '|'         强制分隔符
  -e, --encoding gbk|utf-8    强制编码
  -n, --dry-run               只预览，不写文件
  -o, --out <file>            写到副本，原文件不动
      --stdout                修改后的完整内容输出到 stdout，摘要走 stderr
      --verbose               批量修改时逐条列出
      --json                  输出机器可读的 JSON 摘要
      --no-color              禁用彩色
```

```bash
sv edit samples/data/T2.333.2026.csv '#2.交易金额 = 100.00'        # 写回
sv edit samples/data/T1.111.2020.csv '#*.状态 = "00"'              # 批量
sv edit samples/data/T1.111.2020.csv '#1-5.状态 = "01"'            # 闭区间
sv edit samples/data/T1.111.2020.csv '#1,3.备注 = "人工核对"'     # 列表
sv edit samples/data/T1.111.2020.csv '#3 | .备注 = "含;分号|竖线"'   # 管道写法；值含 ; 要加引号
sv edit samples/data/T1.111.2020.csv '#2[3] = 123'                 # 按列号
sv edit samples/data/T2.333.2026.csv '#0.总笔数 = 4'               # 文件头（需 .head.yaml）
sv edit samples/data/T2.333.2026.csv '#-1.总金额 = 142.00'         # 文件尾（需 .tail.yaml）
sv edit samples/data/T1.111.2020.csv --dry-run '#*.状态 = "00"'    # 只预览
```

```text
$ sv edit samples/data/T2.333.2026.csv '#2.交易金额 = 100.00'
✓ 已修改 samples/data/T2.333.2026.csv（gbk · Unix(LF)）
  记录 #2（行3）交易金额：31.50 → 100.00  [原始 3150 → 10000]
  仅改写 1 行，其余 4 行保持原样

$ sv edit samples/data/T2.333.2026.csv --dry-run '#2.交易金额 = 100.00'
预演（未写入） samples/data/T2.333.2026.csv（gbk · Unix(LF)）
  记录 #2（行3）交易金额：31.50 → 100.00  [原始 3150 → 10000]
  行3 旧: M00067890|20261002|3150|CNY|01
  行3 新: M00067890|20261002|10000|CNY|01
  仅改写 1 行，其余 4 行保持原样
```

目标字段已经是这个值时不写文件：

```text
· 目标字段已是相同值，文件未改动
  文件尾（行5）总金额：已是 142.00，未改动
```

### 选择器与字段

| 写法 | 含义 |
|---|---|
| `#3` | 第 3 条体记录（1-based，与表格 `#` 列一致） |
| `#1-5`、`#1,3,7`、`#1-3,7,9-10` | 闭区间、列表，可组合 |
| `#*` | 全部体记录（不含文件头/尾） |
| `#0` / `#-1` | 文件头 / 文件尾，仅在存在 `.head.yaml` / `.tail.yaml` 时可用 |
| `.交易金额` | 按 spec 字段名 |
| `["含.或空格的字段"]` | 字段名里有 `.` 或空格 |
| `[3]` | 第 3 列（1-based） |

- `#3.金额=1` 与 `#3 | .金额 = 1` 等价，`|` 可以省略。
- 多个赋值写成多个参数，或在一个参数里用 `;` 分隔（引号里的 `;` 不算分隔符）。
- 同一次调用重复指定同一“记录 + 字段”直接报错。
- 记录越界、没有头/尾 sidecar、`#*` 遇到没有体记录的文件都报错，不写文件。

### 值

值先按字符串解析，再按字段类型转换。文件里的**原始形式**总是可写，也可以写**展示形式**：

| 类型 | 可写形式 |
|---|---|
| `dec` | `100.50`（按 `scale` 还原为 `10050`）或原始形式 `10050` |
| `date` / `time` | `2026-01-02` / `09:30:00`，或 spec `fmt` 的原始形式 |
| `enum` | 键 `00` 或显示值 `成功`；不在 `map` 里的值报错并列出可选项 |
| `hex` | `AABB` 或 `AA BB` |
| `int` / `str` | 原样 |

- `""` 清空字段：分隔符文件写空单元格，定长补空格（不补 0）。
- 裸值自动去掉首尾空格；值里含 `;`、首尾空格、`|` 时用双引号包起来。
- 值不能含 CR/LF；`dec` 的小数位超过 `scale`（如 `dec(2)` 写 `1.005`）报错，不做有损写入。
- 定长金额字段若原值带小数点（如文件头的 `142.00`），展示形式按原样写入，不再按 `scale` 放大。

### 批量

`#*` / 区间 / 列表给同一个字段写同一个值。值只转换一次；**所有目标记录先校验，任何一条写不进去整次不写**，并列出是哪条：

```text
$ sv edit samples/data/prod.222.2026.txt '#*.ST = 停售'
✗ 记录 #4（行4）字段 ST：字段在行内不完整（偏移 43，长度 1，行长 43），记录可能被截断，整次未修改
```

已经是目标值的记录不算修改。改动的记录多于 5 条时摘要聚合，整行预览最多列 20 行：

```text
✓ 已修改 T1.111.2026.csv（gbk · Unix(LF)）
  #*.状态 → 00（成功）：修改 97 条（旧值 01×52、02×45）
    样例：#2（行2）、#14（行14）、#30（行30）...
    其中 903 条已是 00（成功），未改动
  改写 97 行，其余 903 行保持原样
```

`--verbose` 逐条列出。

### 写回了什么

- **分隔符文件**：只替换目标单元格在该行里的字节区间；其他单元格、引号风格、分隔符原样保留。新值含分隔符/引号时自动加引号并双写引号（摘要里标 `[写入 "含;分号|竖线"]`）；多字符分隔符且未开启引号时，值含分隔符报错。
- **定长文件**：只替换 `[offset, offset+len)`。不足时沿用原字段的补位风格（右空格/左空格/左 0），否则数值左补 0、文本右补空格，摘要注明（`左补 0 至 7B`）；超长报错（GBK 汉字按 2 字节）。
- 编码、BOM、目标行原有的行尾（CRLF/LF/CR/混用）不变；没改的行逐字节原样保留。
- 写回前重新解析校验：目标字段的原始值/展示值、记录数、非目标行逐字节一致、定长行长不变。全部通过才用临时文件（`.sv-edit-*`）+ fsync + 原子 rename 写回，保留权限位；只读或被其他程序占用的文件直接拒绝，不留半截文件。
- 限制：只支持定长/分隔符文件；`-`（stdin）和 JSON 不能编辑。

### 交互模式

`sv edit <file>` 不带表达式、且 stdin 是终端时进入交互模式。一次只显示一条记录，用 read 的 detail 风格浏览、选字段；不列记录清单，也不启动 bubbletea：

```text
$ sv edit samples/data/T2.333.2026.csv
T2.333.2026.csv · T2 清算文件 · 变长分隔符 '|' · gbk · Unix(LF) · 3 条记录
spec 来源: spec match: specs/t2-333.yaml

── 文件头 · 清算头 ────────────────────────────────────
╭───┬──────────┬──────────────┬────────┬───────────┬────────╮
│ # │ 字段     │ alias        │ 原始值 │ 解析值    │ 类型   │
├───┼──────────┼──────────────┼────────┼───────────┼────────┤
│ 1 │ 文件标识 │ FILE_ID      │ H      │ H(1)      │ str    │
│ 2 │ 机构号   │ ORG_CODE     │ 0001   │ 0001(4)   │ str    │
│ 3 │ 业务月份 │ BUS_MONTH    │ 202610 │ 202610(6) │ str    │
│ 4 │ 总笔数   │ TOTAL_COUNT  │ 3      │ 3(1)      │ int    │
│ 5 │ 总金额   │ TOTAL_AMOUNT │ 142.00 │ 142.00(6) │ dec(2) │
╰───┴──────────┴──────────────┴────────┴───────────┴────────╯

T2.333.2026.csv · 记录 1/3（行 2）
── 记录 #1（行 2） ────────────────────────────────────
╭───┬──────────┬─────────────┬───────────┬───────────────┬────────╮
│ # │ 字段     │ alias       │ 原始值    │ 解析值        │ 类型   │
├───┼──────────┼─────────────┼───────────┼───────────────┼────────┤
│ 1 │ 商户号   │ MERCHANT_ID │ M00012345 │ M00012345(9)  │ str    │
│ 2 │ 交易日期 │ TXN_DATE    │ 20261001  │ 2026-10-01(8) │ date   │
│ 3 │ 交易金额 │ TXN_AMT     │ 10050     │ 100.50(5)     │ dec(2) │
│ 4 │ 币种     │ CURRENCY    │ CNY       │ 人民币(3)     │ enum   │
│ 5 │ 状态     │ STATUS      │ 00        │ 成功(2)       │ enum   │
╰───┴──────────┴─────────────┴───────────┴───────────────┴────────╯
n 下一条 · b 上一条 · PgUp/PgDn 翻页 · 3 跳转 · e 编辑 · * 批量 · l 列表 · s 保存 · d 撤销 · q 退出 · ? 帮助
```

```text
n / ↓ / j      下一条         b / ↑ / k      上一条
PgDn / Space   下一页 20 条    PgUp / [       上一页
g / Home       第 1 条         G / End        最后一条
3              跳到第 3 条     0 / -1         文件头 / 文件尾
:50            同上（命令）    l              记录列表（n/b 翻页，数字回车跳转，q 返回）
e              编辑当前记录    e 3 / e3       直接编辑第 3 个字段
e 交易金额      按字段名编辑    *              批量编辑全部体记录
1-3 / 1,3      批量编辑这些记录
s / d / q      保存 / 撤销 / 退出     ?       帮助
```

- 交互全程复用 read 的 detail 表格（全框线、`#` 列、alias、原始值/解析值/类型）；`#` 列就是字段号，`字段>` 接受编号或字段名（alias 只展示，不参与选择）。
- TTY 下按键立即生效（raw mode，方向键/翻页键可用），每次按键只重画当前记录；记录列表同样单键翻页（`n`/`b`/`PgDn`/`PgUp`），`q` 或 `Esc` 返回浏览。stdin 不是终端、`SV_NO_TUI` 非空或 `TERM=dumb` 时为行模式：命令后回车，输出保留历史，便于脚本、日志和复制。
- 修改先进暂存区；`d` 撤销最后一条/最后一批，`q` 放弃退出，`s` 保存前重新解析校验，再一次写回。同一记录同一字段重复修改以后一次为准；批量之后可以再用单条覆盖其中某条。
- 批量（`*`、`1-3`、`1,3`）用当前记录的表选字段，预览显示命中/将修改/无变化的条数；有记录写不进去时整批不写。
- `--dry-run` 加无表达式同样进入交互，但 `s` 只预览。
- stdin 不是终端又没有表达式时直接报用法错误（退出码 2），不会停在提示上等输入。

### `--json`

摘要输出为单行 JSON，下例为便于阅读做了换行（出错时输出 `{"error":…,"failures":[…]}`，人类可读的报错走 stderr）：

```json
{"file":"samples/data/T2.333.2026.csv","out":"","mode":"dry-run","written":false,"changed":true,
 "encoding":"gbk","line_ending":"unix","total_lines":5,"changed_lines":2,
 "changes":[{"part":"body","record":2,"line":3,"field_no":3,"field":"交易金额","alias":"TXN_AMT",
             "old_raw":"3150","new_raw":"10000","old":"31.50","new":"100.00","token":"10000"}],
 "noop":[{"part":"body","record":1,"line":2,"field_no":5,"field":"状态","alias":"STATUS",
          "old_raw":"00","new_raw":"00","old":"成功","new":"成功"}]}
```

`part` 为 `body` / `header` / `trailer`；`token` 是实际写入的单元格（加引号时与 `new_raw` 不同）；`mode` 为 `write` / `copy` / `stdout` / `dry-run`。

### 退出码

| 退出码 | 含义 |
|---|---|
| `0` | 成功，包括“已是相同值，未改动” |
| `1` | 数据/校验错误：值非法、记录越界、批量里有一条写不进去、文件只读 |
| `2` | 用法错误：表达式语法、缺少文件、`-`、没有表达式且 stdin 不是终端 |

## `sv-web`：浏览器里的改值表单

`sv-web` 是独立二进制（单独构建、随 Release 一起发布；`sv` 本体不引入 `net/http`），把文件打开在本机浏览器里用表单改值，校验、预览、写回与 `sv edit` 是同一套代码：

```bash
sv-web samples/data/T2.333.2026.csv                 # 打开 http://127.0.0.1:8765
sv-web --open --addr 127.0.0.1:9000 T2.333.2026.csv  # 换端口并自动开浏览器
sv-web --root /data                                 # 不带文件：在页面里浏览目录
```

```text
sv-web · 个人测试编辑器
  打开 http://127.0.0.1:8765
  文件 /data/T2.333.2026.csv
  spec T2 清算文件（自动匹配）
  Ctrl-C 退出
```

| 页面 | 能做什么 |
|---|---|
| 打开文件 | 列出服务端 `--root` 目录的内容：子目录在前，点目录进入、点文件打开，面包屑和“上级”随时回退；也可以手输路径（填目录即浏览）。浏览器在另一台机器上时（Windows 访问 WSL 里的服务）同样能选文件 |
| 记录列表 | 文件头 / 体记录 / 文件尾分卡片显示，表头带 alias；点 `[编辑]` 进入表单 |
| 单条表单 | 每个字段一个控件（枚举为下拉）。输入即由服务端校验，“校验”列显示将写入的原始值、补位（`左补 0 至 7B`）或错误原因；定长字段提示字节数 |
| 批量修改 | 选字段、范围（全部 / 区间 / 列表）和新值，实时显示 `校验：N 条命中 / a 条将修改 / b 条无变化 / c 条失败`；有失败记录时不能应用 |
| 修改预览 | 逐字段的原值 / 新值 / 原始值，加整行新旧对比；**预览不写文件** |

保存时服务端重新校验并原子写回。页面打开之后文件被别处改过（另一个标签页、编辑器），保存会被拒绝并提示重新加载。

- 它是个人测试工具：没有登录、权限、路径白名单和审计。默认只监听 `127.0.0.1`，用完即关，不要暴露到网络。列目录与打开文件一样不限于 `--root`（可以一路点到上级），不显示点开头的条目，单个目录最多列出 2000 项。
- 服务端跑在 WSL 里时，在 Windows 浏览器里打开同一个 `http://127.0.0.1:端口`；`--open` 会调用 Windows 一侧的浏览器。
- 只编辑服务器上的文件，按文件名匹配 spec，规则与 `sv read` 相同（可执行文件所在目录的 `specs/` 优先，其次是 `--root`/当前目录）；没有做浏览器上传。
- Windows 上首次运行可能弹出防火墙提示，取消即可；`--open` 通过 `rundll32 url.dll,FileProtocolHandler` 打开默认浏览器。
- 页面是内嵌进二进制的单文件 HTML，靠这几个接口工作：`GET /api/file`（列表）、`GET /api/record`（表单，`n=0` 文件头、`n=-1` 文件尾）、`POST /api/preview`、`POST /api/save`、`POST /api/batch/preview`。

## 字段别名（alias）

```yaml
fields:
  - {name: PROD_CD, alias: 产品代码, len: 8,  type: str}
  - {name: RATE,    alias: 费率,     len: 7,  type: dec, scale: 5}
```

- `alias` 只影响展示，不改变解析、字节长度或格式化。
- table 表头、detail 字段列、head/tail、`sv spec check` 都显示 `name · alias`。
- `sv edit` 的交互首屏和修改预览用独立的 `alias` 列；alias 只展示，不参与字段选择（表达式写字段名或列号）。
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
| 加入 `sv edit` 与交互模式 | **8.3 MB** | **3.2 MB** |
| 加入 locale 编码适配（GBK/GB18030 等） | **8.4 MB** | — |
| 可选 UPX | 2.3 MB | 2.3 MB |

`sv-web` 是另一个二进制，Linux amd64 约 7.8 MB（UPX 后约 2.4 MB），不计入上表。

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

打 tag 后由 GitHub Actions + GoReleaser 构建 Linux amd64/arm64 资产（每个压缩包里是 `sv` 和 `sv-web` 两个二进制）：

```bash
git tag -a v0.7.0 -m "v0.7.0"
git push origin v0.7.0
```

手动构建 release 资产：

```bash
make cross VERSION=0.7.0
```

## License

MIT
