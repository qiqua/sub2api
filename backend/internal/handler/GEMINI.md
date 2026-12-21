# backend/internal/handler/
> L2 | Parent: /backend/GEMINI.md

Member list
gateway_handler.go: 承接 Anthropic Messages/CountTokens 与 Gemini 兼容转发请求并协调故障切换
openai_gateway_handler.go: 承接 OpenAI Responses / Chat Completions HTTP 与 WebSocket 网关流式转发及选号循环
openai_ws_turn_authority.go: 在每轮 WebSocket 推理前重验 API Key、分组权限、合成池候选平台与并发租约
grok_media.go: xAI Grok 图像生成/编辑与视频异步生成网关处理器，复用 OpenAI 账号池调度与计费链路
api_key_auto_route.go: 执行多分组自动路由决策并同步请求上下文中的分组、订阅与合成路由状态
composite_platform.go: 解析 Composite 分组单目标平台与跨平台账号池候选集并施加推理强度策略
gateway_systemone.go: 校验原生 System One 协议信封，兼容 TypeSafe 与 Ollama Cloud 分组并支持自动路由及渠道/合成别名改写
gemini_cached_contents_handler.go: 代理 Gemini v1beta CachedContents 创建请求并接入 API Key 自动路由
image_task_handler.go: 承接异步图像生成任务提交、轮询读取与配额结算
channel_monitor_visibility.go: 渠道监控管理员专属可见性守卫，对普通用户自动屏蔽内部探针与私有分组
channel_monitor_user_handler.go: 用户端渠道监控状态列表与历史读取处理器，接入可见性过滤规则
public_transit_handler.go: 公开资料出口（/.well-known/ai-transit.json 与匿名快照）HTTP 处理器
announcement_handler.go: 用户端公告读取与已读标记处理器，透传顶栏轮播字段
admin/excel_authorization_handler.go: 管理 Excel 插件授权策略配置（含 403 自动迁移分组开关）与账号操作

[PROTOCOL]: Update this header on change, then check GEMINI.md
