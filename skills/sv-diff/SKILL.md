---
name: sv-diff
description: 用 sv diff 比较两个共用协议的定长/分隔符数据文件（对账/协议文件）：按原始序号位置比较头部、体、尾部，不排序，按原始值判断差异；支持仅差异、带差异列的 detail 和 JSON 输出。当用户要比较两个协议文件、查新旧文件差异、核对两份数据文件时使用。
---

# sv diff —— 双文件差异比较

```bash
sv diff [flags] <left> <right>
```

只做双文件比较，不接受预期表达式；单文件检查使用 `sv check`。

```text
-p, --proto <spec.yaml>      两侧共用协议（唯一协议参数，没有单侧协议参数）
-f, --format auto|fixed|delimited
-d, --delimiter '|'
-e, --encoding gbk|utf-8
-t, --view diff|detail|json  输出形态（缺省读 SV_DIFF_VIEW，再缺省 diff）
    --no-color
```

## 共用协议规则

1. 指定 `-p/--proto`：两侧都用该 spec 解析，不再看文件名匹配。
2. 未指定 `-p` 时分别自动识别：
   - 两侧命中同一 spec → 共用；
   - 两侧命中不同 spec → 报错，要求用 `-p` 指定，不猜测；
   - 只有一侧命中 spec → 用命中的 spec 解析两侧；
   - 两侧都未命中 → 都用兜底解析并警告。

## 比较语义

- 头部、体、尾部分别按**原始序号位置**比较；不排序、不重新编号、不按主键配对。
- 比较字段**原始值 `Raw`**（解码后、未 trim），不按格式化显示值 `Value`：
  - `001` 与 `01` 即使解析值都是 `1`，仍算差异；
  - `20141230` 与 `2014-12-30` 是不同原文；实际文件应保持同一协议格式。
- 字段数量、记录数量、一侧独有记录/字段都算差异。
- 文件级元数据也会比较：格式、编码、行尾、分隔符（协议已共用，格式/分隔符通常相同）。
- 遇到中途插入/删除时，后续记录会按位置整体错位，这是不做排序的正常结果。

## 输出形态

优先级：`-t/--view` > `SV_DIFF_VIEW` > 默认 `diff`。`SV_VIEW` 只影响 `sv read`。

```bash
sv diff old.csv new.csv -p specs/t2-333.yaml                # 默认：仅差异
sv diff old.csv new.csv -p specs/t2-333.yaml -t detail      # 完整文档 + 差异列
SV_DIFF_VIEW=detail sv diff old.csv new.csv -p specs/t2-333.yaml
sv diff old.csv new.csv -p specs/t2-333.yaml -t diff        # 覆盖环境变量
sv diff old.csv new.csv -p specs/t2-333.yaml -t json
SV_IOENCODING=utf-8 sv diff old.csv new.csv -p specs/t2-333.yaml -t json | jq .
```

- `diff`（默认）：只列差异；文件级差异、变化字段、仅左/仅右记录、汇总。
- `detail`：完整文档；字段表列 `# | 字段 | alias | 原始值 | 解析值 | 差异 | 类型 [| 偏移]`。
  - “差异”列对变化字段显示**右侧原始值**；仅左侧字段显示“仅左侧”，仅右侧显示“仅右侧”；
  - 只一侧存在的记录标“仅左侧存在/仅右侧存在”；
  - **静态输出，不进入 TUI**。
- `json`：结构化结果；编码跟 `sv read -t json` 一样跟随终端 locale，需要 UTF-8 时设 `SV_IOENCODING=utf-8`（不另设 `--json`）。

## 退出码

```text
0  无差异
1  有差异
2  用法、读取或协议解析错误
```

有差异时输出结果后静默以 1 退出，不额外打印错误行。

## 示例

```text
$ sv diff old/T2.333.202612.csv new/T2.333.202612.csv -p specs/t2-333.yaml
L  T2.333.202612.csv  T2 清算文件 · 变长分隔符 · gbk · DOS(CRLF) · 3 条体记录
R  new/T2.333.202612.csv  T2 清算文件 · 变长分隔符 · gbk · Unix(LF) · 4 条体记录

文件级
  ⚠ 行尾：DOS(CRLF) → Unix(LF)

体 #2
  #8 备注 · REMARK：right → changed

体 #4
  仅右侧存在

差异：3 处（文件级 1，头部 0，体 2，尾部 0）
```

## 限制

- 不做排序、不按流水号/主键自动对齐；
- 不接收 `--expect`，字段预期校验用 `sv check`；
- 两个输入不能同时是标准输入 `-`；
- `detail` 为静态输出，没有交互式视图。

完整规范见 `docs/diff-check-spec.md`。
