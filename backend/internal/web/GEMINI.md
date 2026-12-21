# backend/internal/web/
> L2 | Parent: /GEMINI.md

Member list
embed_on.go: 启用 embed 构建标签时内嵌前端 dist 构建产物、注入公开设置与处理 SPA History 路由回退（含 BackendMode 公开中转白名单放行）
embed_off.go: 未启用 embed 标签时的空桩与构建提示
html_cache.go: 首页 index.html 设置脚本注入与多语言标题内存缓存
html_cache_headers.go: SPA 入口防缓存响应头控制策略
static_cache.go: 带指纹静态资源强缓存策略
embed_test.go: 内嵌前端静态托管与 SPA 回退测试
html_cache_headers_test.go: HTML 缓存响应头单元测试
public_transit_test.go: 仅后端模式下 /public/transit 路由放行回归测试
static_cache_test.go: 静态资源缓存头单元测试

[PROTOCOL]: Update this header on change, then check GEMINI.md
