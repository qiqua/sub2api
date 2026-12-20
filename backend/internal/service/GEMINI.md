# backend/internal/service/
> L2 | Parent: /backend/GEMINI.md

Member list
gateway_scheduling.go: 执行通用网关与 Composite 跨平台账号池的负载均衡选号、粘性会话与渠道限制预检
openai_gateway_scheduling.go: 执行 OpenAI 兼容族 L1/L2 调度、Compact 能力分级与利润控制准入裁决
openai_gateway_passthrough.go: 处理 OpenAI 直通流式转发、首包超时切换与模型级容量退避
openai_gateway_response_handling.go: 解析上游 SSE 事件流、维护首输出暂存缓冲并在可见/语义 TTFT 模式下发送心跳
openai_plugin_transport.go: 串联 OpenAI OAuth 插件传输、账号质量熔断守卫、Codex zstd 请求压缩与 429 采样
openai_excel_bps_transport.go: 通过 BasisPoints 代理池转发 Excel Responses 流并施加空闲进度超时保护
openai_excel_bps_output.go: 扫描 Excel SSE 输出流、识别截断或超时错误并解码使用量
excel_authorization.go: 在账号专属 BPS 出口代理上下文中完成 Excel OAuth 授权码交换与令牌刷新
api_key_auto_router.go: 按分组可用容量、订阅窗口与 Composite 路由决策选择最优候选分组
account_health_classification.go: 将账号探测错误精确归类为欠费 402、配额耗尽、认证失效、限流或代理异常
account_test_service.go: 执行各平台账号连通性探测与手动挑战验证
account_test_service_cn_adaptive.go: 为国产模型与 Ollama Cloud 自适应协议选择单端点或双协议探测路径
oauth_429_observer.go: 采样 OpenAI Codex OAuth 高阶模型（含 gpt-6.3-astra）业务 429 响应并触发复测
channel_monitor_v3.go: 聚合渠道监控 V3 窗口可用率并在历史窗口下保持实时活跃故障计数
channel_monitor_v3_gateway.go: 构造渠道空闲探测请求并支持 Composite 账号池选号与推理模型充足输出预算
gateway_systemone.go: 封装 TypeSafe System One 上游请求构造、响应校验与错误故障切换策略

[PROTOCOL]: Update this header on change, then check GEMINI.md
