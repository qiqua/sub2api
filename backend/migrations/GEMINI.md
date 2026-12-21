# backend/migrations/
> L2 | Parent: /backend/GEMINI.md

成员清单（新增定制迁移）
migrations.go: 嵌入式 SQL 迁移文件系统导出入口
150_scheduled_account_tests_enabled.sql: 为定时账号探测计划补充启用开关与默认索引
151_account_inspection.sql: 创建后台账号健康巡检配置与运行历史表
152_account_inspection_rules.sql: 扩展后台账号健康巡检连续失败与冷却保护规则列
182_api_key_auto_routing.sql: 为 api_keys 新增 routing_mode 与 auto_route_group_ids 自动路由字段
251_usage_request_metadata.sql: 扩展调用日志请求级元数据持久化表结构
253_account_inspection_run_lease.sql: 为账号巡检运行记录补充分布式租约与所有权心跳列
255_account_quality.sql: 创建账号智商巡检轮次、动作审计、冻结挂起（account_quality_holds）与配置纪元触发器
256_excel_authorization.sql: 创建 Excel BasisPoints OAuth 加密凭据、会话目录缓存与选项归一化函数
256_quality_bps_policy.sql: 创建质量巡检联动 BasisPoints 代理池策略表
264_account_epoch_legacy_extra.sql: 收敛旧版非对象 extra 的 Excel 选项提取与质量配置纪元守卫函数
266_auth_cache_invalidation_outbox.sql: 创建认证缓存失效事务发件箱与触发器
270_hookai_announcement_show_in_header.sql: 为 announcements 表幂等新增 show_in_header 顶栏轮播开关列
271_hookai_global_price_catalog.sql: 幂等创建 global_price_catalog 与 global_price_catalog_audit 全局多源模型价卡表
272_fix_auth_cache_invalidation_trigger_jsonb.sql: 修复分组变更触发器对 JSONB 列 auto_route_group_ids 的包含查询并剔除纯名称变更抖动
273_quality_epoch_ignore_runtime_extra.sql: 将运行时智商探测与上游计费探测写入纳入 quality_account_epoch_guard 忽略集，保留 privacy_mode 等调度策略变更纪元递增

[PROTOCOL]: Update this header on change, then check GEMINI.md
