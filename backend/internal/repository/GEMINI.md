# backend/internal/repository/
> L2 | Parent: /backend/GEMINI.md

Member list
account_repo.go: 账号持久化主仓储，承载账号 CRUD、多状态条件查询、排序与调度快照同步
account_repo_iq_filter.go: 账号智商巡检状态（hookai_iq_check）、套餐类型、Codex 5h/7d 窗口过滤与汇总查询扩展
scheduler_cache.go: Redis 调度器精简账号元数据投影与分桶快照原子切换实现
announcement_repo.go: 公告持久化仓储，维护公告正文、定向条件与顶栏轮播字段映射
public_transit_passive.go: 基于渠道监控 V2 聚合表读取匿名脱敏成功率、延迟与缓存命中率指标
pricing_service.go: LiteLLM 远端价格拉取与全局模型价卡 PostgreSQL 持久化仓储实现
bps_pool_repo.go: 管理 BasisPoints 出口代理池持久化并校验排除 agentidentity 模式的 OAuth 账号资格
custom_proxy_options.go: 查询可用且未过期的活跃代理选项列表供管理端选择器使用
migrations_runner.go: 按序执行嵌入式 SQL 迁移并强制校验已应用迁移文件的 SHA256 一致性

[PROTOCOL]: Update this header on change, then check GEMINI.md
