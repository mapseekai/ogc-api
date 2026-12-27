# 搭建开发环境

[English](dependency-baseline.md) · 简体中文 · [文档目录](README.zh-CN.md)

工作区开发需要 Go 1.25.0 或更高版本。根模块脱离工作区时支持 Go 1.24.0。`make test` 支持 Python 3.8 及以上版本。完整检查还需安装带 venv 的 Python 3.9 或更高版本、Make 和 `xmllint`（Ubuntu 下由 `libxml2-utils` 提供）。

## Go 模块

| 模块 | `go` 声明 | 用途 |
| --- | --- | --- |
| 根模块 `github.com/mapseekai/ogc-api` | 1.24.0 | 协议、目录、引擎与响应接口 |
| `examples/fiber3` | 1.25.0 | Fiber 接入与测试 |
| `examples/gin` | 1.25.0 | Gin 接入与测试 |
| `go.work` | 1.25.0 | 三个模块的本地源码联调 |

核心模块只使用 Go 标准库。Gin 和 Fiber 示例模块各自管理框架依赖，标准 HTTP 示例复用共享的 `net/http` 辅助实现。

CI 在 Ubuntu 上运行 Go 1.25.x、1.26.x 和 1.27.x 完整检查矩阵。仅 Go 1.27.x 任务运行 `make lint` 和 `apidiff`。[工作流](../.github/workflows/check.yml)同时使用 Go 1.24.0、`GOWORK=off` 和 `CGO_ENABLED=0` 测试根模块。

## 固定依赖与开发工具

| 组件 | 固定版本 | 用途 |
| --- | --- | --- |
| Fiber | `github.com/gofiber/fiber/v3 v3.5.0` | Fiber 示例模块 |
| fasthttp | `github.com/valyala/fasthttp v1.73.0` | Fiber 底层 HTTP 与流生命周期 |
| Gin | `github.com/gin-gonic/gin v1.12.0` | Gin 示例模块 |
| goimports | `golang.org/x/tools v0.51.0` | 导入分组与 Go 源码格式 |
| golangci-lint | 2.16.0 | 三个模块的标准检查器，包括测试文件 |
| Staticcheck | `honnef.co/go/tools v0.8.2` | 兼容 Go 1.27 导出数据的静态分析 |
| apidiff | `golang.org/x/exp v0.0.0-20261218190411-d2ce13eaf1d9` | 比较 Go 公开导出声明 |
| Ruff | 0.9.10 | Python 脚本格式 |
| `make test` 需 Python 3.8+，完整检查需 3.9+ | `scripts/` | 检查编排、XML 与兼容表校验 |
| xmllint | 系统工具 | 本地 DTD 与 XSD 校验 |

传递依赖和校验和记录在各模块的 `go.mod` 与 `go.sum` 中。

## 安装工具

在仓库根目录执行以下命令。

```bash
python3 -m venv .artifacts/tools-venv
.artifacts/tools-venv/bin/pip install ruff==0.9.10
export PATH="$PWD/.artifacts/tools-venv/bin:$PATH"

make tools
```

[Makefile](../Makefile) 使用 `GOTOOLCHAIN=go1.27.2` 和 `GOWORK=off` 将 `goimports`、`staticcheck` 和 `apidiff` 安装到 `.artifacts/tools`。首次运行需要允许 Go 下载该工具链。[Staticcheck 2026.2.2（v0.8.2）](https://github.com/dominikh/go-tools/releases/tag/2026.2.2) 支持 Go 1.27.2 导出数据，`goimports` 使用配套的 `x/tools v0.51.0` 标签。Staticcheck、`go vet`、测试、race、fuzz、构建与消费者验证仍使用调用环境选择的 Go 版本。可用 `GOIMPORTS` 和 `STATICCHECK` 覆盖工具路径。

`make lint-tool` 按系统和处理器架构下载官方 Linux 或 macOS 压缩包，校验 SHA-256 后将二进制文件安装到 `.artifacts/tools`。需要 curl、tar 和 shasum。`make tools` 包含此步骤和 `make go-tools`。如果已安装相同版本，可只运行 `make go-tools`。`make lint` 优先使用项目内工具，其次从 PATH 查找，也可以通过 `GOLANGCI_LINT` 指定路径。

[检查配置](../.golangci.yml)只排除四项风格提示，保留测试中的错误检查。现有独立 Staticcheck 和 `go vet` 仍逐模块运行。

## 选择检查命令

| 命令 | 执行内容 |
| --- | --- |
| `make fmt` | 同步双语兼容表，格式化 Go、Python 和 Markdown 中的 Go 代码块 |
| `make test` | 运行工作区全部三个模块的测试 |
| `make schema` | 按[固定定义](schemas.lock.json)校验 XML 夹具 |
| `make lint` | 按 `go.work` 逐模块运行 golangci-lint |
| `make check` | 运行 lint 和不含外部消费者的项目检查 |
| `./scripts/check.sh --consumers` | 运行原有检查及独立构建、模块校验和外部调用验证，lint 需另运行 `make lint` |
| `make apidiff` | 与[已发布基线](public-api.zh-CN.md)比较公开 API |
| `make tidy` | 关闭工作区后逐个更新模块清单 |

`go run scripts/check_go.go` 检查测试文件配对、声明顺序、辅助函数标记、接收者一致性和公开 GoDoc。检查日志和机器报告写入 `.artifacts/check/`（`report.json` 记录命令、退出码、耗时和日志名）。构建产物位于 `.artifacts/check/build/`。官方 XML Schema 与 DTD 存放在 `testdata/schemas/`，来源和 SHA-256 摘要固定在 [schemas.lock.json](schemas.lock.json)。

文本样式遵循 `.editorconfig`（UTF-8、LF 换行、文件末尾换行与行尾空白清理）。示例默认监听 `127.0.0.1:8080`，可通过 `OGC_ADDR` 覆盖。

## 运行和排查模糊测试

`make check` 先在普通 Go 测试中运行种子语料，再对 12 个目标逐一执行主动模糊测试，每个目标使用两个工作进程。[检查脚本](../scripts/check.py)根据 `go env GOVERSION` 选择 `-fuzztime`。旧版 Go 的协调器可能在计时结束时返回 `context deadline exceeded`（见 [Go 问题 75804](https://go.dev/issue/75804) 与 [1.26.12 修复记录](https://go.dev/issue/82362)）。

| 工具链 | 每个目标的预算 |
| --- | --- |
| Go 1.25.x 和 1.26.0 至 1.26.11 | 使用 `FUZZ_TARGETS` 中的执行次数 |
| Go 1.26.12 及后续稳定版 | `3s` |
| 开发版、预发布版或无法识别的版本 | 使用 `FUZZ_TARGETS` 中的执行次数 |

次数预算按两个工作进程约 3 秒的执行量分别设定。`FuzzParseQuery` 将[一次 CI 运行](https://github.com/mapseekai/ogc-api/actions/runs/50586078598/job/156089525950)的 100,739 次执行取整为 `100000x`。并行工作进程可能略微超出预算。检查脚本为每条模糊测试命令设置 120 秒外层超时，涵盖编译和失败输入缩减。外层超时退出码为 124。任何失败都会停止检查，不自动重试。

在仓库根目录运行策略测试和 Go 1.25 查询检查。

```sh
python3 scripts/check_test.py
go test -run='^$' -fuzz='^FuzzParseQuery$' -fuzztime=100000x -parallel=2 ./features
```

### 排查失败

1. 本地重跑前先保存 `.artifacts/check/`。CI 矩阵任务失败后，在 14 天内下载 `check-go-<matrix.go>-<run_id>-<run_attempt>`。归档包含 `report.json`、`check-runner.log`、`fuzz-*.log` 和 `corpus/` 下的新增失败输入。
2. 在 `report.json` 中核对 `analysis_toolchain` 和失败命令，查看 `timed_out` 与最后的 `fuzz_executions` 值。计数为 `null` 表示 Go 未输出执行总数。即使 Go 报告内部超时，也需要检查是否留下了失败输入。
3. 若 `samples` 列出了输入，从 `corpus/` 复制到失败版本干净工作区的同一相对路径，并在对应包中运行日志里的 `go test -run` 命令。查询解析输入也可通过 `go test -count=1 -run '^FuzzParseQuery$' ./features` 重放全部种子。若没有保存输入，按报告中的原命令复跑并保留原始日志。

## 复现消费者构建

Gin 和 Fiber 示例模块均依赖 `github.com/mapseekai/ogc-api@v0.2.6`，并在 `go.sum` 中保留该版本校验和。默认情况下，`go.work` 将该版本映射到本地源码。在仓库根目录运行以下命令可验证用户下载到的已发布版本。

```sh
GOWORK=off CGO_ENABLED=0 go test -count=1 ./...
(cd examples/gin && GOWORK=off go test -mod=readonly ./...)
(cd examples/fiber3 && GOWORK=off go test -mod=readonly ./...)
```

运行 `make consumers` 还会执行独立构建和 `go mod tidy -diff` 检查。整理依赖时不要替换为本地模块路径，以免丢失示例模块中的发布校验和。`replace` 指令应保留在 `go.work` 中。

升级框架后，请复验请求数据生命周期、延迟流发送、Context 取消和真实 TCP 契约。升级工具后，执行格式化与 Staticcheck 检查，并保留工具链版本与命令日志。

## 历史工具链验证（2026-10-15）

基于 `4100269` 的工作树在 Linux amd64 上通过 `GOTOOLCHAIN=local ./scripts/check.sh --consumers`（`GOMAXPROCS=3`、`GOFLAGS=-p=3`）完成了完整验证。

| Go 版本 | 验证范围 | 结果 |
| --- | --- | --- |
| 1.24.0 | `GOWORK=off CGO_ENABLED=0 go test -count=1 ./...`（独立核心） | 通过 |
| 1.25.14 | 三模块完整检查及独立消费者 | 32/32 通过 |
| 1.26.9 | 三模块完整检查及独立消费者 | 32/32 通过 |
| 1.27.2 | 三模块完整检查及独立消费者 | 32/32 通过 |

该历史提交包含 10 个 fuzz 目标。Staticcheck v0.8.0 在 Go 1.27.2 下报 `export data version 5 is greater than maximum supported version 4`，升级至 v0.8.2 后通过。机器报告与日志保存在 `.artifacts/toolchain-validation/`。
