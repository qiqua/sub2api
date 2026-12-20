# backend/internal/pkg/
> L2 | Parent: /backend/GEMINI.md

Member list
typesafe/: 定义 TypeSafe System One 原生协议常量、JSON 信封严格键名校验器与响应使用量解码器
openai/: 维护 OpenAI Codex 模型目录（含 gpt-6.3-astra）、推理强度归一化与系统指令注入规则
claude/: 维护 Anthropic Claude 标准模型映射与请求兼容辅助函数
gemini/: 提供 Google Gemini 原生内容结构体与流式块解析器
antigravity/: 封装 Antigravity 上游协议转换与签名头构造
apicompat/: 实现跨协议（OpenAI Chat/Responses、Anthropic Messages、Gemini）双向无损转换器
httpclient/: 提供连接池复用与代理感知的上游 HTTP 客户端管理
httputil/: 提供受内存预算约束的请求体读取器与限流包装器
tlsfingerprint/: 提供上游客户端 TLS 指纹模拟配置与拨号器
ctxkey/: 集中声明跨中间件、Handler 与 Service 共享的类型安全 Context 键

[PROTOCOL]: Update this header on change, then check GEMINI.md
