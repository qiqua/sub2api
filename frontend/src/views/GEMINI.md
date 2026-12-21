# frontend/src/views/
> L2 | Parent: /frontend/GEMINI.md

Member list
HomeView.vue: 按站点配置分发自定义首页、紧凑首页或默认公共落地页并同步深色主题状态
public/PublicTransitView.vue: 渲染公开中转服务披露页与被动监控可用性面板，引入请求序号防竞态守卫
public/publicTransitFormat.ts: 提供公开披露页的全平台标签着色、价格倍率格式化与监控数据转换纯函数
user/: 承载用户端控制台视图模块（详见 user/GEMINI.md，含 AI Studio、密钥、用量与排行页）
admin/AccountsView.vue: 管理上游账号池、代理绑定与配额状态，通过 defineAsyncComponent 与 useLazyModalMount 拆分全部 13 个管理弹窗
admin/SettingsView.vue: 提供系统全局配置多标签页工作台，异步按需拆分备份、邮件模板、支付渠道、充值阶梯、Excel 代理池与黑名单子面板
admin/GroupsView.vue: 管理流量分组、多平台复合路由与模型计费，异步拆分倍率覆盖与 RPM 限流弹窗
admin/UsersView.vue: 管理全站用户目录与平台用量明细，异步拆分全部 10 个余额、配额、密钥与分组管理弹窗
admin/PriceCatalogView.vue: 管理全局模型价格目录、上游价格源同步与差异审核
admin/PublicTransitPreviewView.vue: 提供管理端公开中转披露页实时配置预览视图
admin/ops/OpsDashboard.vue: 渲染实时运维监控大盘与告警规则，异步拆分请求明细、错误详情与监控设置弹窗
admin/ChannelMonitorView.vue: 切换站点渠道监控模式，按需异步拆分 V2/V3 监控配置面板、鹈鹕画廊与探针管理弹窗
admin/OAuth429ReviewView.vue: 配置 OpenAI OAuth 429 自动复测阈值、模型收窄与移出分组策略并展示证据链
admin/UsageView.vue: 展示管理端全局请求日志、推理强度映射列、错误日志排查、报表导出与历史数据清理
auth/MCPOAuthAuthorizeView.vue: 渲染 MCP OAuth 客户端授权确认页、权限范围选择器与管理员二次验证流程

[PROTOCOL]: Update this header on change, then check GEMINI.md
