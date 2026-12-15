---
name: sv-spec
description: 为 sv 编写或修改协议 spec（YAML）：定长（fixed）与变长分隔符（delimited）协议/对账文件的字段定义，含头/尾 sidecar。当用户要把协议文档写成 spec、新增或修正字段（name/len/type/scale/map）、或校验 spec 时使用。
---

# sv spec 编写

spec 是 YAML 文件，放在 `specs/`（或 `.structview/config.yaml` 的 `specs_dir`）；协议变更 = 改 spec，立即生效。`match` 是文件名 glob（默认扫描 `specs/`、`.structview/specs/`），也可在 config 的 `overrides` 里按 glob 指到 spec。

## 顶层键

| 键 | 必填 | 说明 |
|---|---|---|
| name | 否 | 协议名 |
| match | 建议 | 文件名 glob，如 `["T1.111.*.csv"]` |
| format | **是** | `fixed` / `delimited`（`json` 不支持） |
| encoding | 建议 | 文件编码：`gbk` / `gb18030` / `utf-8` / `utf-16-le` / `auto`（缺省 auto） |
| delimiter | delimited 必填 | 分隔符；多字符分隔符不走引号规则 |
| quote | 否 | 引号字符，缺省 `"`；`null` 关闭引号规则 |
| escape | 否 | 转义字符 |
| record_len | fixed 可选 | 每行记录字节数；与字段 len 合计不一致会告警 |
| allow_short | fixed 可选 | `true` 允许记录在字段边界提前结束（尾部字段整段缺失） |
| fields | 必填 | 字段列表（fixed / delimited） |

## 字段键

| 键 | 说明 |
|---|---|
| name | 字段名（必填） |
| alias | 展示用译名，不影响解析 |
| type | `str`/`int`/`dec`/`date`/`time`/`hex`/`enum`；不写或未知按 str 兜底 |
| len | fixed 必填，**按字节**（GBK 汉字 2 字节）；也可写 `length` |
| fmt | date/time 输入格式（strptime 语法）；缺省 `%Y%m%d` / `%H%M%S`；输出 `2026-01-01` / `09:30:00` |
| scale | dec 隐含小数位：`10050` + scale 2 → `100.50`；原始带小数点则直接解析 |
| map | enum 映射，**键加引号**：`{"00": 成功}` |

## 硬规则

1. **len 按字节，不是字符**：GBK 一个汉字 2 字节（`货币基金` = 8 字节）。
2. 定长数值右对齐补 0、文本左对齐补空格（解析时自动 trim）。
3. **dec 的 scale 是隐含小数位**：`{len: 12, type: dec, scale: 2}`。
4. **enum 的 map 键一律加引号**，防 YAML 把 `00` 解析成 0。
5. **encoding 必须与文件一致**；拿不准先 `sv detect <file>`。疑似乱码用 `-e utf-8` 验证。
6. 日期 fmt 用 strptime 子集：`%Y %y %m %d %H %M %S %j %f %p`，其余指令报错；时间按 UTC。

## 示例

变长分隔符：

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

定长：

```yaml
name: 产品表文件
match: ["prod.222.*.txt"]
encoding: gbk
format: fixed
record_len: 44
fields:
  - {name: PROD_CD, alias: 产品代码, len: 8,  type: str}
  - {name: PROD_NM, alias: 产品名称, len: 20, type: str}   # 20 字节 ≈ 10 个汉字
  - {name: RATE,    alias: 费率,    len: 7,  type: dec, scale: 5}
  - {name: EFF_DT,  alias: 生效日期, len: 8,  type: date, fmt: "%Y%m%d"}
  - {name: ST,      alias: 状态,    len: 1,  type: enum, map: {"1": 正常, "0": 停售}}
```

## allow_short（尾部字段整段缺失）

- 加 `allow_short: true`：记录恰好在字段边界结束时，其后字段为“未提供”，不逐字段报“不足”；
- `record_len` 与各字段 `len` 仍按完整协议写；
- 行在字段中间结束（真实截断）或行尾多字节仍告警。

## 头/体/尾 sidecar

主 spec 不变，同目录放同名 sidecar（放才加载）：`t2-333.head.yaml`（首行）、`t2-333.tail.yaml`（末行），其余行为体。sidecar 只写 `name`（可选）和 `fields`，分隔符/编码/定长规则继承主 spec；按位置定位（首行→头、末行→尾），头/尾仅展示不与体核对。

```yaml
# t2-333.head.yaml
name: 清算头
fields:
  - {name: 文件标识, type: str}
  - {name: 总笔数,   type: int}
  - {name: 总金额,   type: dec, scale: 2}
```

## 校验

写完必跑：

```bash
sv spec check specs/xxx.yaml        # 字段表、record_len 合计、头/尾段
```

可选调用测试（用真实文件回读，看字段切分/解析值/字节偏移是否符合预期）：

```bash
sv read samples/data/xxx.csv -p specs/xxx.yaml -r 1   # 缺省 detail 视图；-t table 看表格
```

`sv detect <file>` 可先看文件编码/行尾/行长/分隔符。

## 限制

- `format: json` 不支持；引号字段内含换行的 CSV 不支持（含分隔符/转义引号可以）
- 头/体/尾按位置（首行/末行各一行），不支持多段头或按类型码分派
- `key_field`/`layouts` 为预留，声明会告警并按主布局解析
- 文件编码不支持 Big5；定长 binary（无换行）不支持
