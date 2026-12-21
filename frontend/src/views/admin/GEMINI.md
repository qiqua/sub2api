# frontend/src/views/admin/
> L2 | Parent: /frontend/src/views/GEMINI.md

Member list
AccountsView.vue: 管理上游账号池、代理绑定与配额状态，常驻创建/编辑弹窗并用 useLazyModalMount 按需挂载其余 11 个低频管理弹窗
GroupsView.vue: 管理流量分组、复合路由与模型计费，通过 useLazyModalMount 按需挂载倍率覆盖与 RPM 限流弹窗
UsersView.vue: 管理全站用户目录与平台用量明细，通过 useLazyModalMount 按需挂载全部 10 个管理与账变弹窗
SettingsView.vue: 系统全局配置多标签页工作台，按需异步拆分备份、邮件模板、支付渠道、访问密钥、Excel 代理池与黑名单编辑器
PriceCatalogView.vue: 管理全局模型价卡、多源核价对比与手工覆盖（遵循 app-page-scroll 滚动契约）
PublicTransitPreviewView.vue: 在管理端 app-page-scroll 容器内实时预览公开中转资料披露页
ChannelMonitorView.vue: 切换渠道监控模式并按需异步挂载 V2/V3 配置面板、鹈鹕画廊与探针管理弹窗
OAuth429ReviewView.vue: 配置 OpenAI OAuth 429 自动复测阈值、模型收窄与移出分组策略
OAuth429History.vue: 展示 OpenAI OAuth 429 复测审计与历史证据记录
OAuthImportConfigView.vue: 配置 OAuth 账号导入安全策略与 2FA 授权门禁
UsageView.vue: 展示管理端全局请求日志、错误排查、异步 xlsx 报表导出与历史数据清理
ops/OpsDashboard.vue: 实时运维监控大盘，通过 useLazyModalMount 按需挂载告警规则、请求明细、错误详情与设置弹窗

[PROTOCOL]: Update this header on change, then check GEMINI.md
