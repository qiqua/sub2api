# backend/internal/repository/
> L2 | Parent: /backend/GEMINI.md

Member list
account_repo.go: 账号持久化主仓储，承载账号 CRUD、关联质量冻结（account_quality_holds）前置清理与调度快照同步
account_repo_iq_filter.go: 账号智商巡检状态、套餐类型与正则保护的 Codex 5h/7d 数值窗口过滤及汇总扩展
account_inspection_repo.go: 后台账号健康巡检配置、运行历史与 ILIKE 通配符转义候选池查询实现
account_inspection_repo_lease.go: 后台账号巡检跨实例租约抢占、续租心跳与停机收尾 SQL 实现
account_quality_store.go: 账号质量巡检轮次、配置纪元乐观锁与冻结挂起状态机持久化仓储
api_key_repo.go: API Key 持久化仓储，支持字段掩码精确部分更新、自动路由配置写回与墓碑软删除
bps_pool_repo.go: 管理 BasisPoints 出口代理池持久化并校验排除 agentidentity 模式的 OAuth 账号资格
channel_monitor_v3_repo.go: 渠道监控 V3 组件、探测样本与故障事件窗口聚合仓储
excel_authorization.go: Excel BasisPoints OAuth 加密凭据、状态令牌与会话目录缓存仓储
oauth_429_store.go: OpenAI OAuth 业务 429 采样事件、复测任务队列与规则版本化持久化仓储
oauth_import_config.go: OAuth 账号导入策略与去重入库持久化实现
scheduler_cache.go: Redis 调度器精简账号元数据投影与分桶快照原子切换实现
announcement_repo.go: 公告持久化仓储，维护公告正文、定向条件与顶栏轮播字段映射
public_transit_passive.go: 基于渠道监控 V2 聚合表读取匿名脱敏成功率、延迟与缓存命中率指标
usage_log_repo_leaderboard.go: 聚合余额/订阅/模型维度的窗口算力消耗排行榜查询
custom_proxy_options.go: 查询可用且未过期的活跃代理选项列表供管理端选择器使用
migrations_runner.go: 按序执行嵌入式 SQL 迁移并强制校验已应用迁移文件的 SHA256 一致性

[PROTOCOL]: Update this header on change, then check GEMINI.md
