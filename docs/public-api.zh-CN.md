# Go 公共包与兼容策略

[English](public-api.md) · 简体中文 · [文档目录](README.zh-CN.md)

模块路径为 `github.com/mapseekai/ogc-api`。请按需导入下表中的子包。根模块最低 Go 1.24.0，工作区、Gin 和 Fiber 示例最低 Go 1.25.0。版本列说明可用的基线，开发中的新增接口见[变更记录](../CHANGELOG.zh-CN.md)。

| 包 | 用途和支持边界 | 版本 |
| --- | --- | --- |
| `wfs`、`wcs` | 只读要素查询与原生网格覆盖读取 | [v0.2.0](release-v0.2.0.zh-CN.md) |
| `api`、`server`、`response` | 资源式和传统协议引擎、目录快照、响应所有权和完成回调 | v0.1.0-rc.1 |
| `common`、`cql2`、`features` | OGC API 共享模型、过滤表达式与只读要素查询。Reader 负责过滤执行与坐标转换 | v0.1.0-rc.1 |
| `tiles`、`maps`、`coverages`、`processes` | 读取、渲染和执行接口。Coverages 仅覆盖 19-087 / 1.0.0rc4 草案的部分读取操作。作业存储由宿主负责 | v0.1.0-rc.1 |
| `kvp`、`owscore`、`wms`、`wmts`、`exception` | 传统协议参数、目录、操作和异常文档 | v0.1.0-rc.1 |
| `adaptertest` | 公开测试工具。维护真实 HTTP 契约和基于 `examples/demo` 构造的夹具，仅在宿主测试中导入 | v0.1.0-rc.1 |
| `providertest` | 公开测试工具。使用调用方提供的固定数据检查 Features Reader | [v0.1.0-rc.2](release-v0.1.0-rc.2.zh-CN.md) |

`internal/` 仅供仓库实现使用。`examples/` 下可编译的包、私有 handler、演示数据、脚本与测试夹具不承诺导入兼容。应用自行持有 HTTP 适配层，用 `adaptertest.RunAPI` 或 `adaptertest.Run` 校验。核心运行包不依赖这两个测试工具、框架或演示后端。

## 升级与验证

- v0.x 仍在演进。升级时固定具体版本，并检查 [CHANGELOG](../CHANGELOG.zh-CN.md) 中的行为差异和迁移说明。调用方构建公开结构体时使用带字段名的字面量。
- 优先以可选配置或独立小接口扩展能力，保留原有 Reader、Renderer 的方法集和零值含义。删除或替换公开能力前需注明受影响版本、迁移路径和对应测试。协议能力范围与 Go API 版本分开维护，见[协议矩阵](compatibility.zh-CN.md)和[发行说明](release-v0.2.0.zh-CN.md)。
- 运行 `make tools` 后执行 `make apidiff`。脚本从已发布的 `v0.2.0` 枚举 19 个公开包，包括 `adaptertest` 和 `providertest`，逐包与当前源码比较。删除包或发现不兼容声明会使检查失败。更新基线时在 `scripts/check_api.py` 中选择已发布的版本，新包随其首次发布纳入下一轮比较。
- `make consumers` 独立验证三个模块及两个框架示例的已发布依赖，再从临时模块代理导入当前源码，发出请求并调用 `Finish`。导出声明比较无法覆盖默认值、状态码、缓存、错误身份和资源归还，这些行为由单元测试、可运行示例与 TCP 契约测试验证。

## 接入和诊断

[ExampleNew](../api/config_test.go) 从 Reader 构建快照并读取一页数据。[ExamplePlan_Finish](../response/plan_test.go) 演示 GET 和 HEAD。取得响应计划后，即使没有发送正文、客户端取消或写入失败，也应将实际字节数和读写错误传给 `Plan.Finish` 并检查返回值。完整的 HTTP 发送流程见 [net/http 示例](../examples/internal/nethttp/)。

从 rc.2 起提供 `features.ErrFeatureTooLarge`。用 `errors.Is` 检查 `EncodeFeature` 的返回错误、流读取错误或单要素请求的 `Plan.ProtocolError`。单要素超限保持通用 500 响应。流已开始发送时终止传输并传递错误给 `Finish`，避免再写一份错误文档。请勿按诊断文本分支。

[ExampleCheckFeatures](../providertest/features_test.go) 演示如何用已知结果验证 Reader。给 `features.ParseQuery` 传入实际支持的过滤条件，再将完整、有序的预期字符串 ID 列表交给 `providertest.CheckFeatures`。从首个游标页或 `offset=0` 开始，固定顺序和数据，确保非末页至少返回一条。检查包含逐条读取、分页、单条查询、提前关闭、预取消的 Next 和 CRS 回执。请另外用已知坐标验证投影精度，并为阻塞 I/O 设置测试期限。
