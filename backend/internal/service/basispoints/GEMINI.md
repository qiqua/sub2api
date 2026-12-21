# backend/internal/service/basispoints/
> L2 | Parent: /backend/internal/service/GEMINI.md

Member list
request.go: 将 OpenAI Responses 请求体编译为 BasisPoints 桥接信封并执行协议体积门禁
envelope.go: 定义 BasisPoints 上下游 JSON 信封、事件帧与会话状态载体结构
stream.go: 解码 BasisPoints 上游 SSE 流并还原为标准 OpenAI Responses 增量事件
tools.go: 转换函数工具定义、自定义传输工具与内置工具映射规则
tool_schema.go: 归一化并校验工具 JSON Schema，输出结构化诊断摘要
tool_repair.go: 修复模型输出的工具参数尾随碎片与未知工具名漂移
images.go: 处理多模态输入图像编码、容量预算核算与工具返回图像提取
image_relay.go: 提供磁盘配额受控、像素炸弹防护与常时令牌校验的本地图像中继服务
web_search.go: 桥接 Responses web_search 工具配置与上游搜索事件流转换
catalog.go: 维护会话级工具与附件目录快照以支撑多轮引用重放
progress_timeout.go: 监控上游流式输出有效推进并在停滞超时时主动中断连接

[PROTOCOL]: Update this header on change, then check GEMINI.md
