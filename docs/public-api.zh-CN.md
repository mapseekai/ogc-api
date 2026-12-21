# Go 公共包与兼容策略

[English](public-api.md) · 简体中文 · [文档目录](README.zh-CN.md)

导入 `github.com/mapseekai/ogc-api` 的子包。根模块要求 Go 1.24.0。工作区开发以及 Gin 和 Fiber 示例要求 Go 1.25.0。开发中的变更见[变更记录](../CHANGELOG.zh-CN.md)。

| 包 | 用途和支持边界 | 引入版本 |
| --- | --- | --- |
| `wfs`、`wcs` | 只读要素查询与原生网格覆盖读取 | [v0.2.0](release-v0.2.0.zh-CN.md) |
| `api`、`server`、`response` | 引擎、目录快照、响应所有权和完成回调 | v0.1.0-rc.1 |
| `common`、`cql2`、`features` | 资源元数据、类型化过滤与只读要素查询。Reader 负责过滤执行与坐标转换。 | v0.1.0-rc.1 |
| `tiles`、`maps`、`coverages`、`processes` | 瓦片、渲染、草案覆盖读取（19-087 1.0.0rc4）与执行接口。作业存储由宿主负责。 | v0.1.0-rc.1 |
| `kvp`、`owscore`、`wms`、`wmts`、`exception` | 参数解析、服务描述、操作与异常文档 | v0.1.0-rc.1 |
| `adaptertest` | 宿主测试用的 HTTP 契约，夹具基于 `examples/demo` 构造 | v0.1.0-rc.1 |
| `providertest` | 针对调用方夹具的 Features Reader 契约测试 | [v0.1.0-rc.2](release-v0.1.0-rc.2.zh-CN.md) |

测试包只用于测试代码。核心运行包不依赖 `adaptertest`、`providertest`、Web 框架或演示后端。`internal/` 下的包均为私有实现。示例、脚本与测试夹具不承诺导入兼容。

## 升级与验证

升级时固定具体版本，并查阅[变更记录](../CHANGELOG.zh-CN.md)与 [v0.2.4 发行说明](release-v0.2.4.zh-CN.md)。构造公开结构体时使用带字段名的字面量，以免新增可选字段破坏构建。如果将 `processes.Execute` 序列化为 JSON，请注意 v0.2.1 把 `Outputs` 的标签从 `omitempty` 改为 `omitzero`，以区分非空映射、空映射和 `nil`。

v0 演进期间，优先通过可选配置字段或独立小接口扩展能力，避免向既有 Reader 和 Renderer 接口添加必需方法。删除或替换公开契约前须注明替代方式和迁移步骤。协议支持范围与 Go API 版本分开维护，见[协议支持说明](compatibility.zh-CN.md)。

运行 `make tools` 和 `make apidiff`。[check_api.py](../scripts/check_api.py) 以 `v0.2.4` 为基线比较全部 19 个公共包（含 `adaptertest` 和 `providertest`）。缺少包或出现不兼容声明会使检查失败。新版本发布后更新 `scripts/check_api.py` 中的基线。

`make consumers` 独立验证各模块，并从外部模块导入当前源码发起调用。导出声明比较无法覆盖默认值、状态码、验证器、错误身份或资源归还，这些行为由单元测试、可运行示例与 TCP 契约测试验证。

## 接入示例与诊断

[ExampleNew](../api/config_test.go) 从 Reader 构建快照并读取一页数据。[ExamplePlan_Finish](../response/plan_test.go) 演示 GET 和 HEAD 处理。取得响应计划后，无论是否发送正文、客户端是否取消或写入是否失败，都应将实际字节数与读写错误传给 `Plan.Finish`，并检查返回值。完整 HTTP 写出流程见 [net/http 示例](../examples/internal/nethttp/)。

从 rc.2 起，使用 `errors.Is(err, features.ErrFeatureTooLarge)` 检查 `EncodeFeature` 返回错误、流读取错误或 `Plan.ProtocolError`，不要匹配错误文本。单要素超限返回通用 500。如果流已开始发送，终止传输并将传输错误交给 `Finish`，不要再写第二份错误正文。

[ExampleCheckFeatures](../providertest/features_test.go) 使用带字符串 ID 的固定夹具。先用 `features.ParseQuery` 构造查询，再将完整且有序的预期 ID 列表交给 `providertest.CheckFeatures`。从首个游标页或 `offset=0` 开始，确保非末页至少包含一条要素。该辅助函数检查分页、单条查找、EOF、提前关闭、预取消的 `Next` 和 CRS 回执。请另外用已知坐标验证投影精度，并为阻塞 I/O 设置测试期限。
