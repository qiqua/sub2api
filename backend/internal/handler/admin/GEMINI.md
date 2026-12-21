# backend/internal/handler/admin/
> L2 | Parent: /backend/internal/handler/GEMINI.md

成员清单（核心定制与融合模块）
account_handler.go: 管理端账号列表、创建、更新、批量操作与 ETag 协商缓存主处理器
account_health_check.go: 管理端批量账号健康巡检控制器，支持游标分页、并发限流、单号探测超时与淘汰取消保护
account_iq_summary_handler.go: 管理端账号智商巡检实时汇总（iq-summary）与异常账号一键清理（delete-error）处理器
announcement_handler.go: 管理端公告 CRUD 与已读统计处理器，支持按条配置顶栏轮播开关
price_catalog.go: 管理端全局多源模型价卡查询、核价触发、手工改价与按源审批应用处理器
pelican_showcase_handler.go: 鹈鹕骑自行车基准测试作品安全沙箱渲染、轮播配置与脱敏画廊处理器
setting_handler.go: 管理端系统设置读取与更新处理器，覆盖公开资料出口等功能开关

[PROTOCOL]: Update this header on change, then check GEMINI.md
