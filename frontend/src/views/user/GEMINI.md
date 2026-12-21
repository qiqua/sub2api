# frontend/src/views/user/
> L2 | Parent: /frontend/src/views/GEMINI.md

成员清单（核心定制与融合模块）
ChatView.vue: 用户端 AI Studio 主页面，承载多模态对话、生图与 PPT 工作台，按需异步拆分预设栏、沙箱预览与文件解析器
KeysView.vue: 用户端 API 密钥管理页面，支持一键导入 CC Switch 及配额与限额配置
DashboardView.vue: 用户端数据概览仪表盘，展示余额、订阅消耗趋势与快捷引导
ChannelStatusView.vue: 用户端渠道监控状态入口页，按可见性策略展示公开探针实时状态
ChannelStatusV1View.vue: 用户端 V1 渠道监控列表与探测时序视图
ChannelStatusV2View.vue: 用户端 V2 被动聚合渠道监控热力视图
ChannelStatusV3View.vue: 用户端 V3 多维协议可用性与缓存命中监控视图
AvailableChannelsView.vue: 用户端可用渠道与分组模型费率查询页面
ImageWorkbenchView.vue: 用户端独立图片生成与编辑工作台页面
BatchImageGuideView.vue: 批量生图接口与调用示例指引页面
MCPView.vue: MCP 协议接入配置与本地客户端连接指引页面
UsageView.vue: 用户请求调用明细与计费扣费账单列表页面
UsageStatsView.vue: 用户多维 Token 用量与模型分布统计图表页面
SubscriptionsView.vue: 用户套餐订阅状态、日周总额度进度与续费页面
RechargeCenterView.vue: 用户在线充值中心与支付渠道选择页面
PaymentView.vue: 支付下单确认与状态流转页面
PaymentQRCodeView.vue: 扫码支付二维码展示与轮询核销页面
PaymentResultView.vue: 支付完成回调结果反馈页面
StripePaymentView.vue: Stripe 内嵌支付表单页面
StripePopupView.vue: Stripe 弹窗支付桥接页面
AirwallexPaymentView.vue: Airwallex 跨境收银台集成页面
paymentUx.ts: 支付交互体验辅助状态与文案映射模块
paymentWechatResume.ts: 微信支付移动端 H5 唤醒与会话恢复辅助工具
UserOrdersView.vue: 用户历史充值与订阅订单记录页面
RedeemView.vue: 兑换码核销与余额/套餐激活页面
AffiliateView.vue: 邀请返利统计与推广链接管理页面
LeaderboardView.vue: 公开算力消耗排行榜视图
RouteSettingsView.vue: 用户自定义模型路由与回退偏好配置页面
ProfileView.vue: 用户个人资料、安全密码与通知阈值设置页面
CustomPageView.vue: 管理员配置的动态自定义内嵌页面容器

[PROTOCOL]: Update this header on change, then check GEMINI.md
