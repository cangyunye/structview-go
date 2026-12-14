---
name: sv
description: 用 sv 在终端解析/美化协议数据文件（定长、分隔符变长），编写协议 spec（YAML），并按 jq 风格表达式批量改值。当用户需要查看、解析、核对协议文件/对账文件/定长文件/分隔符文件，要求编写或修改协议字段描述（YAML spec），或批量修改文件里的字段值时使用。
---

# sv（Go 版）—— 终端协议文件美化打印

sv 把协议数据文件解析成字段并美化打印到终端。本仓库是 **Go 单二进制版**：与 Python 版共用
spec 格式与语义（定长 `fixed`、变长分隔符 `delimited`），另外带 `sv edit`（按表达式改值）
和 `sv-web`（浏览器表单编辑器）。JSON 视图、`sv gen`、`sv spec infer`、`sv init` 不在 Go 版里。

安装：`go install github.com/cangyunye/structview-go/cmd/sv@latest`（`sv-web` 单独安装
`.../cmd/sv-web@latest`）。`sv` 与 runit 的服务管理命令同名，冲突时改用完整路径或重命名。

## 命令速查

```bash
sv read <file>                # 主力：自动识别协议+编码并美化打印
  -p, --proto <spec.yaml>     # 强制走某个协议 spec
  -f, --format fixed|delimited|auto   # 强制解析器（json 在 Go 版会明确报错）
  -d, --delimiter '|'         # 强制分隔符（配合 delimited）
  -e, --encoding gbk|utf-8|gb18030|auto    # 强制编码，覆盖 spec 声明
  -t, --view table|detail|hex|json|yaml # 输出形态，默认 detail（看解析值/类型/字节偏移）；json/yaml 给程序读；SV_VIEW 环境变量可改，-t 优先
  --per-line N                # table 每行字段数：缺省按终端宽度自动估算；0=不分段
  --raw                       # 不做类型格式化，显示原始值
  --no-color                  # 强制无色（也可用 NO_COLOR/FORCE_COLOR 环境变量控制）
  --no-tui                    # 禁用交互视图（SV_NO_TUI 环境变量同效）
  -r, --records 1-5,8         # 只看指定记录
sv detect <file>              # 诊断：猜测的协议/编码/行尾/分隔符/行长，不确定时先跑这个
sv spec check <spec.yaml>     # 校验 spec（字段表、record_len 合计、头/尾段）
sv edit <file> '表达式' ...    # 按表达式改值并原子写回，详见下文
cat resp.txt | sv read -      # stdin
```

退出码：`0` 成功；`1` 数据/校验错误；`2` 用法错误。

## detail 视图显示约定（缺省视图，-t table 可切表格）

每条记录一个字段块，列为 `# / 字段（name · alias）/ 原始值 / 解析值 / 类型 / [偏移]`（偏移列仅定长协议出现）：

```
 #   字段              原始值                解析值          类型       偏移
 1   PROD_CD            P0000001              P0000001(8)     str(8)     [0,8)
 2   PROD_NM · 产品名   货币基金············  货币基金(8)     str(20)    [8,28)
 3   RATE · 费率        0025000               0.25000(7)      dec(7,5)   [28,35)
 4   ST · 状态          1                     正常(1)         enum(1)    [43,44)
```

- **原始值**：文件中未 trim 的原始串，空格/制表符显示为 `·`/`→`（暗淡），可核对定长补位与格式化前的内容（枚举原始码、隐含小数原串、前导零等）
- **解析值**：`值(实际字节数)`，**按字节计**（GBK 汉字 ×2）——该字段在文件中的原始内容大小；枚举等映射字段按原始码计（如 `CNY→人民币(3)`）；`--raw` 时显示原始串
- **类型**：`str(8)` = 类型(协议字节长度)；dec 追加小数位 `dec(7,5)` = len,小数位；变长/兜底无协议长度，显示裸类型；行溢出内容标 `…尾料`
- **偏移**：`[start,end)` 左闭右开字节区间，对照协议文档逐字段核对切分
- **配色**：int 蓝、dec 品红、date/time 绿、hex 青、enum 黄、str 默认色（table 的值同样按类型着色）；原始值、`(字节数)`、偏移暗淡；解析错误红色。管道/重定向自动无色；`NO_COLOR=1` 强制无色；`FORCE_COLOR=1` 管道中强制彩色；`--no-color` 优先级最高

## 结构化输出（-t json / -t yaml）

`-t json` / `-t yaml` 把整次解析输出为一个 JSON / YAML 文档，供 `jq`、脚本或入库使用。按终端 locale 的字符集输出（与其它视图一致，GBK 终端直接可读）；locale 编不了的字符用 `\u`/`\U` 转义，数据不丢，`SV_IOENCODING=utf-8` 可强制 UTF-8。没有表头/颜色/TUI，备注与警告在文档里。

```json
{
  "file": "T2.333.2026.csv", "spec": "T2 清算文件",
  "format": "delimited", "encoding": "gbk", "line_ending": "dos", "delimiter": "|",
  "header":  {"name": "清算头", "fields": [{"name": "文件标识", "alias": "FILE_ID", "type": "str", "raw": "H", "value": "H"}]},
  "records": [{"index": 1, "line": 2, "fields": [
    {"name": "商户号", "alias": "MERCHANT_ID", "type": "str", "raw": "M00012345", "value": "M00012345"},
    {"name": "交易金额", "alias": "TXN_AMT", "type": "dec", "raw": "10050", "value": "100.50", "scale": 2}
  ]}],
  "trailer": {"name": "清算尾", "fields": [{"name": "校验码", "type": "hex", "raw": "A1B2", "value": "A1B2"}]},
  "warnings": ["行尾混用 CRLF/LF/CR"],
  "notes": ["spec 来源: spec match: specs/t2-333.yaml"]
}
```

- 字段同时有 `raw`（文件原始文本，未 trim）和 `value`（展示值）；定长带 `offset`/`length`，`dec` 带 `scale`，`allow_short` 缺失字段带 `missing: true`，解析错误带 `error`
- `records` 总是数组（无记录为 `[]`），`-r` 过滤照常生效；`header`/`trailer`/`delimiter` 等按情况省略
- 与 `sv edit --json`（修改摘要）无关；YAML 为 2 空格缩进

## 交互视图与分段（TTY）

table/detail 在 stdin、stdout 都是终端时自动进入 bubbletea 交互视图（缺省进 detail；alt-screen，退出后把最后一帧回显到 scrollback 再输出 trailer/警告）：

| 按键 | table | detail |
|---|---|---|
| `↑/↓`、`j/k` | 逐记录滚动 | 滚动当前记录 |
| `PgUp/PgDn`、`Space`、`b` | 翻页 | 翻页 |
| `Home/End`、`g/G` | 首条/末条 | — |
| `←/→`、`h/l` | 切换字段分段 | — |
| `d` / `t` | 进入详情 / — | 返回表格 |
| `n` / `p` | — | 下/上一条记录 |
| `q`、`Esc`、`Ctrl-C` | 退出 | 退出 |

管道、重定向、`TERM=dumb`、`--no-tui` 或 `SV_NO_TUI` 时输出完整静态结果（适合 `less`/脚本）。
表格过宽时按终端宽度自动分段，续段标题「接上 · 字段 11-20/24（# 同上）」；`--per-line N` 固定每段字段数，`--per-line 0` 恢复单表。Go 版没有 `--page-size/--page`：记录多时靠交互视图按窗口高度分页，或在脚本里用 `-r` 缩小范围。

## 协议识别优先级

1. CLI 显式：`--proto` / `--format` / `--delimiter`
2. 项目配置 `.structview/config.yaml` 的 `overrides`（glob → spec，优先级高于 spec 自带 match）
3. spec 自带 `match` 模式：扫描 `specs_dir`（默认 `specs/`、`.structview/specs/`），文件名命中即用
4. 内容启发式：整体/逐行 JSON 仅做格式识别（Go 版不解析 JSON）→ 行字节长一致 → 定长 → 分隔符频率一致（`| \t ; , ^ ~`）→ 兜底表格

Go 版没有 spec 索引缓存：`match` 命中前会逐个解析 `specs_dir` 里的 spec。spec 很多时要留意启动耗时。

配置/路径解析：`specs_dir`、`overrides[].spec` 相对**项目根**（可执行文件向上找到的目录，找不到才用当前目录）；CLI 的 `-p` 与输入文件路径相对**当前工作目录**。

行尾风格自动识别：DOS(CRLF)/Unix(LF)/Mac(CR)/混用/无换行。`sv detect` 详报，`sv read` 头部暗淡标注（如 `· DOS(CRLF)`）；混用追加 ⚠ 告警。解析不受影响：`\r\n`/`\r`/`\n` 都按行尾切分、不计入字段字节（UTF-16/32 的多字节行尾同样处理）；若仍出现"尾料"，说明行内确有协议未声明的字节。

## 终端编码（locale）

输出按终端 locale 的字符集写（`LC_ALL` → `LC_CTYPE` → `LANG` 的 codeset，如 `zh_CN.GBK` 的 GBK；`SV_IOENCODING` 可强制）。GBK 终端里中文正常显示，GBK 没有的 `✓ ✗ ⚠` 换成 `√ × ▲`，其它编不了的字符换成 `?`。命令行参数与 `sv edit` 交互输入按同一字符集解码，所以 GBK 终端可以 `sv read 对账.csv`、`sv edit f '#3.备注=人工核对'`。`--json` 和 `sv edit --stdout`/`-o` 的内容始终 UTF-8/文件自身编码。这是查看"乱码"类问题的第一检查点：先确认 `locale charmap` 或 `-e`。

## spec 编写规范

spec 是 YAML 文件，协议变更 = 改 spec，改完立即生效（零编译）。

### 顶层键

| 键 | 必填 | 说明 |
|---|---|---|
| name | 否 | 协议名，打印在表头 |
| match | 建议 | 文件名 glob 列表，如 `["T1.111.*.csv"]`，供自动识别 |
| format | **是** | `fixed` / `delimited`（`json` 在 Go 版报错） |
| encoding | 建议 | spec 声明的文件编码：`gbk` / `gb18030` / `utf-8` / `utf-16-le` 等 / `auto`（缺省 auto） |
| delimiter | delimited 必填 | 分隔符；多字符分隔符不走引号规则 |
| quote | 否 | 引号字符，缺省 `"`；设为 null 关闭引号规则 |
| escape | 否 | 转义字符 |
| record_len | fixed 可选 | 每行记录字节数；缺省按字段 len 合计，不一致会告警 |
| allow_short | fixed 可选 | `true` 时允许记录在字段边界提前结束（尾部字段整段缺失），缺失字段按"未提供"展示；缺省 false，中途截断/尾料仍告警 |
| fields | fixed/delimited 必填 | 字段列表 |

### 字段键

| 键 | 说明 |
|---|---|
| name | 字段名（必填） |
| alias | 展示用译名：table 表头、detail 字段列、`spec check` 显示 `name · alias`；不影响解析与字节长度 |
| type | `str`/`int`/`dec`/`date`/`time`/`hex`/`enum`；**不写或写未知类型一律按 str 兜底** |
| len | fixed 必填，**按字节**（GBK 一个汉字占 2 字节）；也接受 `length` |
| fmt | date/time 的输入格式（strptime 语法，见硬规则）；缺省 `%Y%m%d` / `%H%M%S`；输出统一 `2026-01-01` / `09:30:00` |
| scale | dec 的隐含小数位数：原始 `10050` + scale 2 → 显示 `100.50`；原始带小数点则直接解析 |
| map | enum 的取值映射，**键加引号**：`{"00": 成功}`（不加引号 YAML 会把 00 解析成整数 0） |
| encoding | 字段级编码覆盖（混编码文件预留） |
| sample | 取值池；Go 版无 `sv gen`，解析但不生成数据 |

### 尾部字段整段缺失（allow_short）

部分 CDR/话单协议末尾的可选字段可能整段不落盘（不是空格填充，而是记录提前结束）。在 spec 里加 `allow_short: true`：

- 记录恰好在某个字段边界结束 → 其后的字段标为"未提供"：table 显示 `—`，detail 显示 `— 未提供`，不再逐字段报"不足"；
- `record_len` 与各字段 `len` 仍按完整协议写，不需要改小；
- 行在字段中间结束（真实截断）或行尾多出字节，仍然告警；
- 输出一条汇总提示"N 条记录短于协议长度"，不逐记录刷屏。

### 完整示例

变长分隔符（T1 对账文件）：

```yaml
name: T1 对账文件
match: ["T1.111.*.csv"]
encoding: gbk
format: delimited
delimiter: "|"
fields:
  - {name: 商户号,   type: str}
  - {name: 交易日期, type: date, fmt: "%Y%m%d"}
  - {name: 交易金额, type: dec,  scale: 2}
  - {name: 币种,     type: enum, map: {CNY: 人民币, USD: 美元}}
  - {name: 状态,     type: enum, map: {"00": 成功, "01": 待清算, "02": 失败}}
  - {name: 备注,     type: str}
```

定长（产品表文件）：

```yaml
name: 产品表文件
match: ["prod.222.*.txt"]
encoding: gbk
format: fixed
record_len: 44
fields:
  - {name: PROD_CD, alias: 产品代码, len: 8,  type: str}
  - {name: PROD_NM, alias: 产品名称, len: 20, type: str}  # 20 字节 ≈ 10 个汉字
  - {name: RATE,    alias: 费率,    len: 7,  type: dec, scale: 5}
  - {name: EFF_DT,  alias: 生效日期, len: 8,  type: date, fmt: "%Y%m%d"}
  - {name: ST,      alias: 状态,    len: 1,  type: enum, map: {"1": 正常, "0": 停售}}
```

## 硬规则（违反会导致解析错误）

1. **len 单位是字节，不是字符**。GBK 下汉字占 2 字节：`货币基金` = 8 字节。写 spec 前先确认编码，再用字节数算 len；工具校验 `record_len` 与字段合计是否一致。
2. **定长数值右对齐补 0，文本左对齐补空格**（生成时的约定，解析时自动 trim）。
3. **dec 的 scale 是隐含小数位**：协议写"金额 12 位，末 2 位是小数"就是 `{len: 12, type: dec, scale: 2}`，原始数据里通常没有小数点。
4. **enum 的 map 键一律加引号**，尤其是 `{"00": ...}` 这类前导零编码。
5. **encoding 必须与文件实际编码一致**；拿不准时先 `sv detect`。spec 声明编码解码失败会自动降级探测，但 GBK 文件声明成 gbk 而实际是 utf-8 时可能解码"成功"却显示乱码——看到疑似乱码就用 `-e utf-8` 验证。
6. 日期/时间 fmt 用 Python strptime 语法的**子集**：`%Y %y %m %d %H %M %S %j %f %p`，其余指令（如 `%b %z`）报错；时间按 UTC 解析。

## 头/体/尾文件（同名 sidecar spec）

部分文件带文件头（业务月份、总笔数等元信息）和文件尾（校验行），结构与体不同。**主 spec 不变**，在 spec 同目录放同名 sidecar，存在才加载：

```bash
specs/
  t2-333.yaml          # 体：多记录字段（原有格式不变）
  t2-333.head.yaml     # 可选：文件头字段定义（解析首行）
  t2-333.tail.yaml     # 可选：文件尾字段定义（解析末行）
```

```yaml
# t2-333.head.yaml —— 只声明字段，分隔符/编码/定长 len 规则继承主 spec；name 可选（拼进段标题）
name: 清算头
fields:
  - {name: 文件标识, type: str}
  - {name: 总笔数,   type: int}
  - {name: 总金额,   type: dec, scale: 2}
```

- 定位规则：**首行→头、末行→尾、中间→体**（按位置，不看类型码）；`.yml` 主 spec 对应 `.head.yml`/`.tail.yml`
- 输出顺序：文件头 kv 块 → 体（table/detail）→ 文件尾 kv 块；`sv spec check` 会列出三段字段表
- 头/尾仅展示，不与体自动核对笔数/金额
- sidecar 解析失败只告警并忽略该段，不影响体；内容写 `fields:` 键或顶层直接写字段列表
- Go 版没有 `sv gen`；改头/尾用 `sv edit` 的 `#0` / `#-1`（见下）；JSON 格式不适用

## 改值（`sv edit`）

```bash
sv edit <file> ['#<记录>.<字段>=<值>' ...]
```

```
  -p, --proto <spec.yaml>     强制指定协议 spec
  -f, --format fixed|delimited|auto
  -d, --delimiter '|'         强制分隔符
  -e, --encoding gbk|utf-8    强制编码
  -n, --dry-run               只预览，不写文件
  -o, --out <file>            写到副本，原文件不动
      --stdout                修改后的完整内容输出到 stdout，摘要走 stderr
      --verbose               批量修改时逐条列出
      --json                  输出机器可读的 JSON 摘要（始终 UTF-8）
      --no-color              禁用彩色
```

```bash
sv edit T1.111.2020.csv '#2.交易金额 = 100.00'        # 写回
sv edit T1.111.2020.csv '#*.状态 = "00"'              # 批量
sv edit T1.111.2020.csv '#1-5.状态 = "01"'            # 闭区间
sv edit T1.111.2020.csv '#1,3.备注 = "人工核对"'      # 列表
sv edit T1.111.2020.csv '#2[3] = 123'                 # 按列号
sv edit T2.333.2026.csv '#0.总笔数 = 4'               # 文件头（需 .head.yaml）
sv edit T2.333.2026.csv '#-1.总金额 = 142.00'         # 文件尾（需 .tail.yaml）
sv edit T1.111.2020.csv --dry-run '#*.状态 = "00"'    # 只预览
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
- 同一次调用重复指定同一"记录 + 字段"直接报错；记录越界、没有头/尾 sidecar、`#*` 遇到没有体记录的文件都报错，不写文件。

### 值的形式

值先按字符串解析，再按字段类型转换。文件里的**原始形式**总是可写，也可以写**展示形式**：

| 类型 | 可写形式 |
|---|---|
| `dec` | `100.50`（按 `scale` 还原为 `10050`）或原始形式 `10050` |
| `date` / `time` | `2026-01-02` / `09:30:00`，或 spec `fmt` 的原始形式 |
| `enum` | 键 `00` 或显示值 `成功`；不在 `map` 里的值报错并列出可选项 |
| `hex` | `AABB` 或 `AA BB` |
| `int` / `str` | 原样 |

- `""` 清空字段：分隔符文件写空单元格，定长补空格（不补 0）。
- 裸值自动去掉首尾空格；值里含 `;`、首尾空格、`|` 时用双引号包起来；值不能含 CR/LF。
- `dec` 小数位超过 `scale`（如 `dec(2)` 写 `1.005`）报错，不做有损写入。

### 写回了什么

- 分隔符文件：只替换目标单元格在该行里的字节区间，其他单元格、引号风格、分隔符原样保留；新值含分隔符/引号时自动加引号并双写引号。
- 定长文件：只替换 `[offset, offset+len)`；不足时沿用原字段的补位风格（右空格/左空格/左 0），否则数值左补 0、文本右补空格，摘要注明（如 `左补 0 至 7B`）；超长报错（GBK 汉字按 2 字节）。
- 编码、BOM、目标行原有的行尾（CRLF/LF/CR/混用）不变；没改的行逐字节原样保留。
- 写回前重新解析校验（目标字段值、记录数、非目标行逐字节一致、定长行长不变），全部通过才用临时文件 + fsync + 原子 rename 写回；只读或被占用直接拒绝。
- 批量（`#*` / 区间 / 列表）：所有目标记录先校验，**任何一条写不进去整次不写**；已经是目标值的记录不算修改；改动超过 5 条时摘要聚合。
- 限制：只支持定长/分隔符文件；`-`（stdin）和 JSON 不能编辑。

### 交互模式

`sv edit <file>` 不带表达式、且 stdin 是终端时进入交互模式（一次显示一条记录，detail 风格浏览）：

```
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

- TTY 下按键立即生效（raw mode），每次按键只重画当前记录；stdin 不是终端、`SV_NO_TUI` 非空或 `TERM=dumb` 时为行模式（命令后回车），输出保留历史，便于脚本、日志和复制。
- 修改先进暂存区；`d` 撤销最后一条/最后一批，`q` 放弃退出，`s` 保存前重新解析校验；`--dry-run` 加无表达式同样进入交互，但 `s` 只预览。
- stdin 不是终端又没有表达式时直接报用法错误（退出码 2），不会停在提示上等输入。

### `--json`

摘要输出为单行 JSON（下例为便于阅读做了换行；出错时输出 `{"error":…,"failures":[…]}`）：

```json
{"file":"samples/data/T2.333.2026.csv","out":"","mode":"dry-run","written":false,"changed":true,
 "encoding":"gbk","line_ending":"unix","total_lines":5,"changed_lines":2,
 "changes":[{"part":"body","record":2,"line":3,"field_no":3,"field":"交易金额","alias":"TXN_AMT",
             "old_raw":"3150","new_raw":"10000","old":"31.50","new":"100.00","token":"10000"}],
 "noop":[{"part":"body","record":1,"line":2,"field_no":5,"field":"状态","alias":"STATUS",
          "old_raw":"00","new_raw":"00","old":"成功","new":"成功"}]}
```

`part` 为 `body`/`header`/`trailer`；`token` 是实际写入的单元格；`mode` 为 `write`/`copy`/`stdout`/`dry-run`。

## `sv-web`：浏览器里的改值表单

独立二进制，把文件打开在本机浏览器里用表单改值；校验、预览、写回与 `sv edit` 是同一套代码：

```bash
sv-web samples/data/T2.333.2026.csv                 # 打开 http://127.0.0.1:8765
sv-web --open --addr 127.0.0.1:9000 T2.333.2026.csv  # 换端口并自动开浏览器
sv-web --root /data                                 # 不带文件：在页面里浏览目录
```

- 页面：打开文件（列出服务端 `--root` 目录，子目录在前）/ 记录列表 / 单条表单（枚举为下拉）/ 批量修改 / 修改预览（预览不写文件）
- 接口（JSON，始终 UTF-8）：`GET /api/file`、`GET /api/record`、`POST /api/preview`、`POST /api/save`、`POST /api/batch/preview`、`GET /api/list`
- 个人测试工具：无登录、无权限、无路径白名单，默认只监听 `127.0.0.1`，用完即关

## 标准工作流（拿到一个新协议时）

1. **读协议文档**，确认：编码、记录切分方式（定长/分隔符）、字段表（名称/长度/类型/小数位/枚举值）
2. **写 spec** 到 `specs/` 目录，`match` 写上文件名规律（需要时加 `alias` 译名）
3. **校验**：`sv spec check specs/xxx.yaml`
4. **解析真实文件**：`sv read 实际文件`（按 match 自动匹配；缺省就是 detail，可直接看类型、字节偏移与解析值+实际字节数）；要紧凑表格用 `-t table`，对照协议文档修 spec
5. **造测试数据**：Go 版没有 `sv gen`。用 Python 版 `sv gen --spec ... --count 5 --seed 1` 生成，或手写几行样例；生成/手写后用 `sv read` 回读确认 spec 自洽
6. 协议变更时：只改 spec 的 `fields`，无需动任何代码

## 何时用强制参数

| 场景 | 用法 |
|---|---|
| 想看紧凑表格 / 想核对原始字节 | `-t table` / `-t hex`（缺省是 detail） |
| 想把解析结果交给别的程序 | `-t json`（配 `jq`）或 `-t yaml`；按 locale 输出（编不了的字符转义，`SV_IOENCODING=utf-8` 可强制 UTF-8），`records[].fields[]` 带 raw 与展示值 |
| 想长期换缺省视图 | `SV_VIEW=table`（或 `detail`/`hex`/`json`/`yaml`），`-t` 仍然优先 |
| 文件名与 spec 的 match 冲突 | `sv read f -p 正确的spec.yaml` |
| 字段太多表格被挤压看不清 | 缺省按终端宽度自动估算每行字段数并分段；`--per-line N` 固定，`--per-line 0` 恢复单表 |
| 记录太多，一次刷屏 | TTY 下自动进入交互视图按页浏览；管道输出完整结果；脚本里用 `-r/--records` 缩小范围 |
| spec 声明的编码不对/想试其它编码 | `-e gbk` / `-e utf-8` / `-e auto` |
| 没写 spec，只想快速看分隔符文件 | `sv read f -f delimited -d '|'` |
| 怀疑识别结果 | 先 `sv detect f` 看诊断 |
| 只想看原始字节 | `-t hex`；只看原始值不做类型格式化 `--raw` |
| 终端不支持色彩 / 输出到管道 | 管道默认自动无色；`NO_COLOR=1` 强制无色，`FORCE_COLOR=1` 管道中强制彩色（`--no-color` 优先级最高） |
| 终端/locale 编码不一致 | `SV_IOENCODING=utf-8`（或 `gbk`）覆盖自动判断 |

## 当前版本限制（Go 版与 Python 版的差异）

- **JSON 视图未启用**：`format: json` 返回明确错误；`detect` 只做文件级 JSON/JSON Lines 识别，不解析、不提取日志内嵌 JSON
- **没有 `sv gen`、`sv spec infer`、`sv init`、spec 索引缓存**；`sample` 键可写但不生成数据
- **没有 `--page-size` / `--page`**：分页靠交互视图（TTY）或 `-r`
- **Big5 文件解码不支持**（需解码的文件编码只有 BOM/UTF-8/GB18030/GBK/Latin-1/UTF-16/UTF-32）；终端编码同样不覆盖 Big5、Shift_JIS 等，按 UTF-8 输出
- 引号字段内含换行的 CSV 不支持（引号内含分隔符/转义引号支持）
- 头/体/尾按位置定位（首行/末行各一行，sidecar spec），不支持多段头或每行类型码分派
- `key_field`/`layouts`（多记录类型分叉）为预留功能，声明了会告警并按主布局解析
- 定长 binary 模式（无换行、按记录长切）、gRPC/RPC、DCC 均为二期预留
- 单文件一次性载入内存；table 视图按页渲染，超大文件仍建议用 `-r` 缩小范围
