# backend/internal/server/routes/
> L2 | Parent: /GEMINI.md

成员清单（核心定制与融合模块）
gateway.go: 多协议网关（Claude/OpenAI/Gemini/xAI）数据面路由注册表，统一挂载 API Key 鉴权与并发守卫
admin.go: 管理后台 `/api/v1/admin/*` 全量路由注册表，统一挂载鉴权、限流、审计与合规守卫
user.go: 登录用户 `/api/v1/*` 业务路由与鹈鹕基准画廊只读渲染端点注册表
public_transit.go: 公开资料出口 `/.well-known/ai-transit.json` 与 `/api/public/transit/*` 匿名快照路由注册

[PROTOCOL]: Update this header on change, then check GEMINI.md
