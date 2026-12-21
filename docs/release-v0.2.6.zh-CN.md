# v0.2.6 发行说明

[English](release-v0.2.6.md) · 简体中文 · [已知问题](../KNOWN_ISSUES.zh-CN.md)

2026 年 12 月 21 日

- WFS 原始 GeoJSON 字段可接受多种 JSON 类型。集合可以逐个批准静态声明之外的属性。
- WFS 可限制分页链接的偏移量，从请求位置计算上一页，并按扩展名允许非空的纯空白过滤值。
- FES 和 CQL2 Text 可按原文转发数字，不展开指数。

## 从 v0.2.5 升级

核心模块要求 Go 1.24.0 或更高版本。新选项默认关闭。请使用带字段名的结构体字面量。在使用该模块的项目中运行以下命令。

```sh
GOWORK=off go get github.com/mapseekai/ogc-api@v0.2.6
GOWORK=off go test ./...
```

参见 [WFS 接入示例](wfs-options.zh-CN.md)。只有在嵌套内容均可公开时才使用 `JSONKindAny`。分页偏移上限只约束生成的链接。宿主仍须检查请求偏移量和过滤表达式。仅转发数字时，在 FES 和 CQL2 两端启用 `LexicalNumbers`。该选项不保证数据库能计算这些数值。
