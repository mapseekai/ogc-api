# 复用设计记录

[English](ponytail-review.md) · 简体中文 · [文档目录](README.zh-CN.md)

`ogc-api` 把协议共性集中在参数、目录和响应层，同时把版本差异留在各自协议包中。这种拆分既避免了重复编写边界校验和所有权逻辑，也不会强行把 WMS、WMTS 和资源式 API 塞进同一套请求模型。修改跨越多个协议时，应从负责该规则的层入手。

## 共享实现

| 能力 | 共享位置 | 保持独立的部分 |
| --- | --- | --- |
| 原始查询读取、列表与数值 | [kvp](../kvp/) | WMS 与 WMTS 参数名 |
| 协议类型、错误、版本、维度与限额 | [owscore](../owscore/) | 轴序、矩阵边界与操作规则 |
| XML 转义与输出字节限额 | [xmlutil](../internal/xmlutil/) | Capabilities 与异常元素 |
| 矩阵、Limits 与像素范围 | [wmts/catalog.go](../wmts/catalog.go) | 请求校验与 REST 地址生成 |
| 内容、响应头、长度、验证器与关闭保护 | [response](../response/) | 各操作允许的状态码 |
| HTTP 同步写出 | [examples/internal/nethttp](../examples/internal/nethttp/) | Fiber 与 Gin 的框架所有权 |
| 真实 TCP HTTP 契约测试 | [adaptertest](../adaptertest/) | 宿主中间件与延迟读取 |

## 请求与内容路径

KVP 解析生成可复用的 `kvp.Params`，WMTS REST 的 `MatchParams` 也接收同一份参数。WMS 各版本共用一个请求模型，操作名、参数名、轴序和 XML 结构保持独立。列表解析在分配切片前先检查元素数量，REST 匹配在创建字段 Map 前先校验候选路径。

后端返回 `response.Payload`，引擎构造 `response.Plan`，宿主负责发送并调用 `Finish`。关闭、完成事件和 Context 取消遵循一次所有权交付流程。异常文档由协议编码器生成，图片、瓦片与查询内容由业务回调提供。标准 HTTP 与 Fiber 示例复用同一套引擎错误分类。

## 目录、更新与桥接

Snapshot 深拷贝目录元数据，调用方通过替换快照引用发布更新。Capabilities 与内容校验使用同一个目录，REST 资源地址与请求匹配共用同一套模板。动态授权通过 `CatalogProvider` 为当前调用者选择资源视图，自定义维度规则通过回调接入。

API Maps 和 API Tiles 可通过[协议桥接](ogc-api.zh-CN.md#复用瓦片读取器或地图渲染器)调用与 WMS 和 WMTS 相同的后端。共享渲染器不会改变线协议轴序。只要旧快照仍可能被调用，就要保持对应后端存活。完整生命周期见[请求如何到达后端](architecture.zh-CN.md)。

## 工程入口与记录

`scripts/check.sh` 统一运行格式检查、GoDoc、Staticcheck、测试、race、XML 校验和基准测试。开发工具安装在 `.artifacts/tools`，构建产物写入 `.artifacts/check/build`。运行 `make test` 测试整个工作区，运行 `make consumers` 在工作区外验证包边界。历史记录见[本地验证记录](test-report.zh-CN.md)和[行为与回归记录](go-review-fixes.zh-CN.md)。
