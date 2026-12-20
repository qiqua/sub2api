# backend/internal/handler/
> L2 | Parent: /GEMINI.md

成员清单（核心定制与融合模块）
openai_gateway_handler.go: OpenAI Responses / Chat Completions / WebSocket 网关 HTTP 控制器，承载流式与双向会话选号循环
grok_media.go: xAI Grok 图像生成/编辑与视频异步生成网关处理器，复用 OpenAI 账号池调度与计费链路
channel_monitor_visibility.go: 渠道监控管理员专属可见性守卫，对普通用户自动屏蔽内部探针与私有分组
channel_monitor_user_handler.go: 用户端渠道监控状态列表与历史读取处理器，接入可见性过滤规则
public_transit_handler.go: 公开资料出口（/.well-known/ai-transit.json 与匿名快照）HTTP 处理器
announcement_handler.go: 用户端公告读取与已读标记处理器，透传顶栏轮播字段

[PROTOCOL]: Update this header on change, then check GEMINI.md
