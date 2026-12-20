# backend/
> L2 | Parent: /GEMINI.md

Member list
cmd/server/main.go: 启动网关 HTTP 服务、依赖注入容器与优雅停机流程
cmd/server/wire.go: 声明全局 Provider 装配图并生成编译期注入代码
internal/config/: 加载环境变量与 YAML 配置并维护网关运行时参数
internal/domain/: 定义平台枚举、计费模型与跨层共享领域契约
internal/handler/: 承接入站协议请求、API Key 自动路由与管理端接口
internal/service/: 执行账号选号、协议转发、健康巡检、渠道监控与计费结算
internal/repository/: 封装 Ent/SQL 数据访问、Redis 缓存与 BPS 出口代理池查询
internal/server/: 注册路由组、鉴权准入中间件与请求体预算限制
internal/pkg/: 提供 OpenAI/Claude/Gemini/TypeSafe 协议工具与并发安全基础库
internal/web/: 在 embed 构建模式下内嵌前端静态产物并提供 SPA 路由回退
migrations/: 按序存储不可变 SQL 迁移脚本并由启动期校验 SHA256 摘要

[PROTOCOL]: Update this header on change, then check GEMINI.md
