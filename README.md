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
- **视图**：`table` / `detail` / `hex`，类型着色、CJK 宽度、宽表按终端宽度分段
- **单静态二进制**：Linux amd64 约 6 MB

## 安装

### 下载 Release

```bash
curl -L https://github.com/cangyunye/structview-go/releases/latest/download/structview_0.2.0_linux_amd64.tar.gz | tar xz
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
sv spec check specs/t1-111.yaml
sv detect samples/data/unknown.dat
cat samples/data/T1.111.2020.csv | sv read -p specs/t1-111.yaml -e gbk -
```

本仓库自带示例 `specs/`、`samples/` 和 `.structview/config.yaml`；spec/配置从任意目录都能命中，示例中的数据文件路径按实际位置调整（或使用绝对路径）。

配置/路径解析：`specs_dir`、`overrides[].spec` 相对**项目根**（可执行文件向上找到的目录）解析；`specs_dir` 默认 `specs`、`.structview/specs`；`overrides` 的 glob 匹配 basename，优先于 spec 自带 `match`。CLI 显式参数（`-p/--proto`、输入文件路径）仍相对**当前工作目录**。

## 配置兼容性

保留：

- `.structview/config.yaml` 的 `specs_dir` / `overrides`
- spec 顶层 `name` / `match` / `format`（fixed/delimited）/ `encoding` / `delimiter` / `quote` / `escape` / `record_len` / `allow_short` / `fields`
- 字段 `name` / `type` / `len`（别名 `length`）/ `fmt` / `scale` / `map` / `encoding` / `sample`
- 同名 `.head.yaml` / `.tail.yaml` sidecar（映射式或顶层列表式）

不包含（与 Python 版相比）：

- JSON 视图（整体/JSON Lines/kv/pretty/内嵌日志）；`format: json` 会返回明确错误
- `sv gen`、`sv spec infer`、`sv init`、`.structview/spec_index.json` 索引缓存
- rich 的逐字节输出、自动换行、垂直分页
- Big5 编码（如需可加回，约 +337 KB）
- `detect` 对日志内嵌 JSON 块的提取（只识别整体 JSON / JSON Lines）

## 技术栈

| 用途 | 选择 | 说明 |
|---|---|---|
| CLI | `github.com/spf13/cobra` | 子命令、flag、help、版本 |
| 项目配置 | `gopkg.in/yaml.v3` | 直接读取 `.structview/config.yaml` |
| spec 文件 | `gopkg.in/yaml.v3` + `yaml.Node` | 保留 enum 键原文/前导零 |
| 日期时间 | `time.Parse` + `time.Format` | 严格校验，固定输出 |
| 表格 | `charm.land/lipgloss/v2/table` | 无左右外框、`─` 表头线、`│` 列分隔 |
| 编码 | `golang.org/x/text` | GBK/GB18030/Latin-1 + 手动 UTF-16/32 |
| 小数 | `github.com/shopspring/decimal` | 半偶舍入，对齐 Python `Decimal.quantize` |

### 体积

Linux amd64，`-s -w -trimpath -buildvcs=false`：

| 版本 | 二进制 | tar.gz |
|---|---:|---:|
| 初始（Viper + Carbon + Big5） | 9.3 MB | 3.7 MB |
| 去掉 Viper | 6.5 MB | — |
| 再去掉 Carbon + Big5 | **6.0 MB** | **2.4 MB** |
| 可选 UPX | 1.7 MB | 1.7 MB |

关键发现：Viper 的 `afero` 依赖会把 `net/http`、`crypto/tls`、`crypto/x509` 拉进二进制约 2.8 MB；项目配置只有两个键，直接用 `yaml.v3` 更合适。

## 与 Python 版的视觉差异

- 表头线为单线 `─`，没有 rich 的 `╺━┿╸` 重表头；无顶部 `╷` / 底部 `╵` 刻度
- 超宽单元格用 `…` 截断，不做自动换行
- `spec check` 的字段表、detail 表使用更简单的 Charm 风格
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
git tag -a v0.2.0 -m "v0.2.0"
git push origin v0.2.0
```

手动构建 release 资产：

```bash
make cross VERSION=0.2.0
```

## License

MIT
