# backend/internal/handler/admin/
> L2 | Parent: /backend/internal/handler/GEMINI.md

成员清单（核心定制与融合模块）
account_handler.go: 管理端账号列表、创建、更新、批量操作（含套餐/额度窗口/智商状态筛选契约）与 ETag 协商缓存主处理器
account_health_check.go: 管理端批量账号健康巡检控制器，支持游标分页、多维筛选上下文注入、单号探测超时与淘汰取消保护
account_inspection_handler.go: 定时/手动后台账号巡检配置读写、启动冲突（409）识别与停止指令控制器
account_iq_summary_handler.go: 管理端账号智商巡检实时汇总（iq-summary）与带完整筛选作用域的异常账号一键清理处理器
bps_pool_handler.go: 账号专属 BasisPoints 出口代理池配置、健康探测与可用代理分页查询控制器
excel_authorization_handler.go: 管理 Excel 插件 OIDC 授权配置、账号登录流与 403 自动迁移策略控制器
oauth_429_handler.go: OpenAI OAuth 业务 429 自动复测规则配置、证据分页查看与人工恢复控制器
oauth_import_config.go: OAuth 账号导入安全门禁配置与 2FA 授权完成导入处理器（异步深拷贝同步隐私配置）
scheduled_test_quality_handler.go: 定时账号质量巡检即时触发、运行记录、动作审计与冻结挂起手动释放控制器
announcement_handler.go: 管理端公告 CRUD 与已读统计处理器，支持按条配置顶栏轮播开关
price_catalog.go: 管理端全局多源模型价卡查询、核价触发、手工改价与按源审批应用处理器
pelican_showcase_handler.go: 鹈鹕骑自行车基准测试作品不透明源沙箱 CSP 渲染、原子临时文件写入、目录归属校验与脱敏画廊处理器
setting_handler.go: 管理端系统设置读取与更新处理器，覆盖公开资料出口等功能开关

[PROTOCOL]: Update this header on change, then check GEMINI.md
