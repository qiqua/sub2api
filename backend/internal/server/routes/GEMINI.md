# backend/internal/server/routes/
> L2 | Parent: /backend/internal/server/GEMINI.md

成员清单（核心定制与融合模块）
gateway.go: 多协议网关（Claude/OpenAI/Gemini/xAI/SystemOne）数据面路由注册表，统一挂载 API Key 鉴权与并发守卫
admin.go: 管理后台 `/api/v1/admin/*` 全量路由注册表，统一挂载鉴权、限流、审计与合规守卫
admin_account_operations.go: 账号巡检、BPS 代理池、Excel 授权、429 复测与质量治理路由装配模块
channel_monitor_v3.go: 渠道监控 V3 用户状态页与管理端配置路由注册模块
user.go: 登录用户 `/api/v1/*` 业务路由与鹈鹕基准画廊只读渲染端点注册表
public_transit.go: 公开资料出口 `/.well-known/ai-transit.json` 与 `/api/public/transit/*` 匿名快照路由注册

[PROTOCOL]: Update this header on change, then check GEMINI.md
