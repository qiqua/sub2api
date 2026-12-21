# frontend/src/views/
> L2 | Parent: /frontend/GEMINI.md

Member list
HomeView.vue: 按站点配置分发自定义首页、紧凑首页或默认公共落地页并同步深色主题状态
user/KeysView.vue: 提供 API Key 搜索、分组/状态筛选、接入点浮层、列显隐设置与密钥生命周期管理
user/UsageView.vue: 展示用户请求日志、CSV 批量导出与错误请求分类排查视图
user/UsageStatsView.vue: 聚合展示当前账户按日期/小时或按模型的 Token 与成本统计
user/LeaderboardView.vue: 按站点公开配置动态展示余额/订阅排行、模型排行与 API Key 用量排行
user/RouteSettingsView.vue: 配置单个 API Key 的主分组与同平台多分组自动路由候选集
user/ChannelStatusV3View.vue: 承载用户端渠道监控 V3 实时与历史时间窗状态页
admin/AccountsView.vue: 管理上游账号池、代理绑定与配额状态，通过 defineAsyncComponent 与懒挂载拆分全部 13 个管理弹窗
admin/SettingsView.vue: 提供系统全局配置多标签页工作台，异步按需拆分备份、邮件模板、支付渠道与访问密钥子面板
admin/GroupsView.vue: 管理流量分组、多平台复合路由与模型计费，异步拆分倍率覆盖与 RPM 限流弹窗
admin/UsersView.vue: 管理全站用户目录与平台用量明细，异步拆分全部 10 个余额、配额、密钥与分组管理弹窗
admin/ops/OpsDashboard.vue: 渲染实时运维监控大盘与告警规则，异步拆分请求明细、错误详情与监控设置弹窗
admin/ChannelMonitorView.vue: 切换站点渠道监控模式并托管 V2/V3 监控配置面板
admin/OAuth429ReviewView.vue: 配置 OpenAI OAuth 429 自动复测阈值、模型收窄与移出分组策略并展示证据链
admin/UsageView.vue: 展示管理端全局请求日志、推理强度映射列、错误日志排查、报表导出与历史数据清理
auth/MCPOAuthAuthorizeView.vue: 渲染 MCP OAuth 客户端授权确认页、权限范围选择器与管理员二次验证流程

[PROTOCOL]: Update this header on change, then check GEMINI.md
