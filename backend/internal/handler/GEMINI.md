# backend/internal/handler/
> L2 | Parent: /backend/GEMINI.md

Member list
gateway_handler.go: 承接 Anthropic Messages/CountTokens 与 Gemini 兼容转发请求并协调故障切换
openai_gateway_handler.go: 承接 OpenAI Responses/ChatCompletions HTTP 与 WebSocket 网关流式转发
openai_ws_turn_authority.go: 在每轮 WebSocket 推理前重验 API Key、分组权限、合成池候选平台与并发租约
api_key_auto_route.go: 执行多分组自动路由决策并同步请求上下文中的分组、订阅与合成路由状态
composite_platform.go: 解析 Composite 分组单目标平台与跨平台账号池候选集并施加推理强度策略
gateway_systemone.go: 校验 TypeSafe System One 协议信封、解析渠道/合成模型别名并代理上游请求
gemini_cached_contents_handler.go: 代理 Gemini v1beta CachedContents 创建请求并接入 API Key 自动路由
image_task_handler.go: 承接异步图像生成任务提交、轮询读取与配额结算
admin/excel_authorization_handler.go: 管理 Excel 插件授权策略配置（含 403 自动迁移分组开关）与账号操作

[PROTOCOL]: Update this header on change, then check GEMINI.md
