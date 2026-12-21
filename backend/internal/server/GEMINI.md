# backend/internal/server/
> L2 | Parent: /backend/GEMINI.md

Member list
http.go: 构建全局 Gin HTTP 服务器引擎、挂载跨域与安全中间件并绑定优雅停机钩子
router.go: 装配全局中间件链、WebSocket 排空会话计数与各业务面路由组注册入口
drain/: 维护进程排空状态原子标志与网关劫持型 WebSocket 活跃连接计数器
graceful/: 实现 Unix 进程级零外部依赖蓝绿热升级守护进程、共享监听套接字移交与优雅排空协议（详见 graceful/GEMINI.md）
middleware/: API Key 并发准入队列、JWT 鉴权、后台模式门禁、面板限流与审计日志中间件
routes/: 数据面网关、管理面、登录用户面与公开资料出口路由注册表（详见 routes/GEMINI.md）

[PROTOCOL]: Update this header on change, then check GEMINI.md
