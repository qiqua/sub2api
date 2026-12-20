# backend/internal/pkg/apicompat/
> L2 | Parent: /GEMINI.md

成员清单（核心定制与融合模块）
types.go: Anthropic Messages、OpenAI Responses 与 Chat Completions 跨协议双向转换数据结构契约
response_format.go: JSON Schema 结构化输出在 Chat、Responses 与 Anthropic output_config.format 间的无损转换
chatcompletions_to_responses.go: Chat Completions 转 Responses 转换器，提供面向原生 Anthropic 桥接的无下限与停止词保留入口
responses_to_anthropic_request.go: Responses 转 Anthropic Messages 转换器，支持 NativeTarget 停止词、结构化输出与自适应思考映射
anthropic_to_responses.go: Anthropic Messages 转 Responses 转换器，保留 GPT-5.6 / GPT-6.x max 推理档位
responses_to_chatcompletions.go: Responses 非流式响应转 Chat Completions 转换器，保证无正文消息输出标准 null

[PROTOCOL]: Update this header on change, then check GEMINI.md
