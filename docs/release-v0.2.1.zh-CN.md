# v0.2.1 发行说明

[English](release-v0.2.1.md) · 简体中文 · [已知问题](../KNOWN_ISSUES.zh-CN.md)

2026 年 12 月 20 日。本次补丁调整了 HTTP 内容协商、作业输出选择的持久化和时间过滤条件校验。使用 JSON 存储作业的服务请在升级前检查编码方式。

## 过程结果与作业存储

假设过程声明了 `message` 和 `copy` 两个输出。下表列出的选择在同步执行和读取已完成作业时会生成相同的结果文档。

| 请求字段 | 结果文档内容 |
| --- | --- |
| 省略 `outputs` | 两个输出 |
| `"outputs":{}` | 空对象 `{}` |
| `"outputs":{"message":{}}` | 仅 `message` |

在 Go 中，`processes.Execute.Outputs` 为 nil 时选择全部输出，非 nil 的空 map 表示不选择任何输出。该字段的 JSON 标签从 `omitempty` 改为 `omitzero`。Go 1.24 及以上版本的 `encoding/json` 能保留这两种状态。请检查自定义编码器、反射逻辑和数据库映射。如果旧编码器已经丢弃空 map，仅凭存储的 JSON 无法还原原始选择。修复历史记录前请核对原请求。

- `OutputTransmission` 列表为空时，`Service.Normalize` 默认使用 `value`。如需返回链接，请声明 `reference`。
- 客户端指定无效输出时返回 400。从存储读取的选择无效时返回 500，请核对保存的输出名和当前过程声明。
- 在 64 位系统上，即使 `MaxDocumentBytes = math.MaxInt`，结果文档也能保留流的完整内容。建议按编码后的文档大小设置合理上限，预留 base64 膨胀空间。默认上限为 8 MiB。

## HTTP 客户端与适配器

- 撤销作业时请发送 `Accept: application/json`。对于可见作业，引擎在调用 `Dismiss` 前检查协商结果和请求取消状态。`Accept: application/json;q=0, application/json;profile=""` 排除了普通 JSON，引擎返回 406。空值参数只匹配含有该参数的表示。
- 参照 net/http、Gin 和 Fiber 示例，按顺序转发所有 `Accept` 和 `Prefer` 字段行。引擎忽略媒体范围列表中的空项。列表只有逗号和空格时返回 406，省略请求头时仍使用默认值。
- 同时支持同步和异步执行时，`Prefer: respond-async` 与 `Prefer: respond-async=""` 都会请求提交作业。提交成功返回 201 和 `Location`。可通过 `Preference-Applied: respond-async` 判断引擎是否采纳偏好。扩展值引号内的文本和外形相似的非 ASCII 令牌不会触发异步执行。生成的 OpenAPI 文档也说明了输出选择和可选的响应头。
- 作业列表的 `self` 链接保留游标和条数限制。集合、要素和作业分页链接编码后必须满足 `MaxParameters` 和 `MaxQueryBytes` 限制。请为分页参数和百分号编码后的游标预留空间。

## 时间过滤条件

`datetime` 和 WFS 时间戳的小时需要写两位，小数秒用英文句点分隔，UTC 偏移量必须有效。小数秒第九位之后可以补零。若纳秒之后仍有非零数字，时间点或区间的任一端点都会校验失败。请在客户端确定取舍规则后再发送高精度时间戳。

## 从 v0.2.0 升级

核心库仍要求 Go 1.24.0 及以上版本，只使用标准库。导入路径和提供方方法保持不变。在导入了[公开包](public-api.zh-CN.md)的模块中执行以下命令。

```sh
GOWORK=off go get github.com/mapseekai/ogc-api@v0.2.1
GOWORK=off go mod verify
GOWORK=off go test ./...
```

预期看到 `all modules verified` 且测试全部通过。[README 示例程序](../README.zh-CN.md#在-go-模块中安装)输出 `200 Roads`。

从仓库根目录验证源码时，请使用 Go 1.25 及以上版本，运行 `go test ./... ./examples/gin/... ./examples/fiber3/...`。工作区使用本地源码。v0.2.1 标签中的 Gin 和 Fiber 独立示例依赖 v0.2.0。请在各示例模块中执行上方升级命令来验证新版本。断连测试现在会在有限时间内检查并发名额是否恢复。引擎仍在结束观察器返回后释放名额。

另见[资源 API 指南](ogc-api.zh-CN.md)和[协议支持表](compatibility.zh-CN.md)。WMTS 与 Features 保留历史套件结论。WFS 与 WCS 有本地互操作测试，暂无官方 ETS 结果。
