# 文档目录

[English](README.md) · 简体中文

本页按任务类型组织全部文档，方便快速查找指南、参考表、架构说明和历史记录。

## 快速上手

首次使用 `ogc-api` 时，按以下三步阅读：

1. [运行示例服务](../README.zh-CN.md#运行示例服务)，请求一次本地接口。
2. 阅读[发布 OGC API 服务](ogc-api.zh-CN.md)或[接入 WMS 或 WMTS 后端](provider-guide.zh-CN.md)，把自己的数据接进来。
3. 阅读[接入 HTTP 服务](adapter-guide.zh-CN.md)，将引擎挂载到 `net/http`、Gin 或 Fiber。

## 任务指南

面向具体接入、配置和验证任务的步骤文档。

- [发布 OGC API 服务](ogc-api.zh-CN.md)。构造目录，绑定 Features、Tiles、Maps、Coverages 或 Processes，并在不中断在途请求的情况下替换快照。
- [发布集合目录和 OpenAPI 文档](api-publication.zh-CN.md)。使用已授权的元数据描述公开操作，无需绑定后端。
- [接入 HTTP 服务](adapter-guide.zh-CN.md)。转发路径与请求头，流式发送 `response.Plan`，正确调用 `Finish`，并运行真实 TCP 契约测试。
- [接入 WMS 或 WMTS 后端](provider-guide.zh-CN.md)。注册图层、样式、维度和瓦片矩阵集，在回调中返回字节切片或流。
- [映射 WFS 过滤字段和保留 GeoJSON](wfs-options.zh-CN.md)。处理公开别名，控制要素的输出形式。
- [配置 Features 多坐标系请求](features-crs.zh-CN.md)。开启原生轴序，区分 `bbox-crs` 与输出 `crs`，返回 `Content-Crs`。
- [使用 CQL2 过滤要素](features-filtering.zh-CN.md)。声明可查询字段，将 CQL2 Text 或 JSON 解析为类型化表达式，并设置过滤预算。
- [扩展 CQL2 Text](cql2-extensions.zh-CN.md)。按需查询字段，读取字面量原文，验证表达式往返编码。
- [分页读取要素与目录](pagination.zh-CN.md)。为要素、集合、处理过程和作业配置游标或可选的 offset 分页。
- [处理条件读取与空结果](conditional-responses.zh-CN.md)。转发 `If-None-Match` 与 `Accept-Encoding`，返回 304 或可选的 204，并合并 `Vary`。
- [并发配置与资源预算](high-concurrency.zh-CN.md)。设置并发准入、超时和内存预算，并排空被替换的后端。
- [运行 OGC 符合性测试](cite.zh-CN.md)。使用 CITE 宿主和本地 ETS 工具测试服务。

## 参考手册

供查阅协议规则、公共包、工具版本与当前限制的客观文档。

- [协议支持说明](compatibility.zh-CN.md)。WMS、WMTS、WFS、WCS 和 OGC API 的版本矩阵、线协议规则、轴序、维度与默认限制。
- [Go 公共包与兼容策略](public-api.zh-CN.md)。导出的包列表、稳定性边界和 API 比较范围。
- [搭建开发环境](dependency-baseline.zh-CN.md)。Go 版本要求、固定工具版本、工作区模块和检查命令。
- [代码规范](code-style.zh-CN.md)。格式化、命名、导入分组和测试约定。
- [已知问题](../KNOWN_ISSUES.zh-CN.md)。`v0.2.7` 中仍存在的限制和符合性缺口。

## 架构与设计说明

解释内部工作方式及关键取舍的原因。

- [架构说明](architecture.zh-CN.md)。`api.Engine` 和 `server.Engine` 的请求流、快照发布与响应所有权。
- [标准语义与实现来源](standards-decisions.zh-CN.md)。实现所依据的标准文档、固定 Schema 和协议语义。
- [复用设计记录](ponytail-review.zh-CN.md)。各协议包共享的辅助逻辑及边界。
- [Go 模块发布标准](release-policy.zh-CN.md)。版本规则以及库检查与 OGC 服务认证的界限。

## 发行说明

升级前请阅读最新发行说明和[变更记录](../CHANGELOG.zh-CN.md)。

- [v0.2.7 发行说明](release-v0.2.7.zh-CN.md)。WMS 操作链接、空间校验、流清理与要素查询复用。
- [v0.2.6 发行说明](release-v0.2.6.zh-CN.md)。WFS 属性授权、分页边界和数字原文转发。
- [v0.2.5 发行说明](release-v0.2.5.zh-CN.md)。WFS 多行过滤、跨日期变更线分页、数字限制与嵌套属性。
- [v0.2.4 发行说明](release-v0.2.4.zh-CN.md)。WFS 分阶段校验、公开 ID 与分页、精确过滤及独立 GeoJSON 属性。
- [v0.2.3 发行说明](release-v0.2.3.zh-CN.md)。WFS 和 WCS 请求预校验、精确过滤、公开要素标识、独立发现文档和 WMTS 网格。
- [v0.2.2 发行说明](release-v0.2.2.zh-CN.md)。独立发布集合目录、CQL2 Text 扩展、已解码请求和协议输出选项。
- [v0.2.1 发行说明](release-v0.2.1.zh-CN.md)。过程输出选择（`omitzero`）、HTTP 内容协商、撤销作业和严格时间校验。
- [v0.2.0 发行说明](release-v0.2.0.zh-CN.md)。新增只读 WFS 2.0.0 与 WCS 1.0.0、WMS 和 WMTS 扩展钩子及可选 OGC API profile。
- [v0.1.0 发行说明](release-v0.1.0.zh-CN.md)。首个稳定版 Go 模块。
- [v0.1.0-rc.2 升级指南](release-v0.1.0-rc.2.zh-CN.md)。过程分页链接、Schema 声明和契约测试。
- [v0.1.0-rc.1 核心库技术预览](release-v0.1.0-rc.1.zh-CN.md)。Go 核心库首个技术预览版的范围说明。

## 历史验证与审查记录

按时间点保留的测试、审查和发布评估记录，仅供追溯。

- [发布就绪评估（2026-10-15）](release-readiness-2026-10-15.zh-CN.md)
- [官方符合性测试记录（2026-10-15）](cite-results-2026-10-15.zh-CN.md)
- [发布就绪评估（2026-10-14）](release-readiness-2026-10-14.zh-CN.md)
- [ogc-api 修复与五轮深度复核报告](fix-review-20261014.zh-CN.md)
- [2026-10-14 升级验证](upgrade-test-report.zh-CN.md)
- [Go 代码质量检查](go-review.zh-CN.md)
- [行为与回归记录](go-review-fixes.zh-CN.md)
- [本地验证记录](test-report.zh-CN.md)
