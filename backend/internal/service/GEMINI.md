# backend/internal/service/
> L2 | Parent: /backend/GEMINI.md

Member list
domain_constants.go: 全局领域常量与系统设置键定义，统一站点默认品牌与功能开关常量
setting_features.go: 系统设置功能开关、站点品牌与业务策略读写实现模块
setting_parse.go: 系统设置键值反序列化、默认值合并与结构化校验解析层
setting_public.go: 公开系统设置与管理端设置聚合输出，承载渠道监控、公开资料出口等开关解析
gateway_scheduling.go: 执行通用网关与 Composite 跨平台账号池的负载均衡选号、粘性会话与渠道限制预检
openai_gateway_scheduling.go: 执行 OpenAI 兼容族 L1/L2 调度、Compact 能力分级与利润控制准入裁决
openai_iq_scheduling.go: OpenAI 智商分层排序、粘性会话让渡与校验专属/订阅/隐私/模型白名单策略的跨组空池回退引擎
openai_credential_readiness.go: OpenAI OAuth 仅含 refresh_token 账号的首轮凭据就绪门禁与延后调度标记
account_iq_filter.go: 账号智商巡检状态、套餐类型与 Codex 窗口上下文过滤契约及汇总委托接口
account_priority_defaults.go: OpenAI OAuth 账号按套餐类型（Plus/Pro/Free）初始化默认调度优先级策略
openai_gateway_passthrough.go: 处理 OpenAI 直通流式转发、首包超时切换、指纹收敛与模型级容量退避
openai_gateway_response_handling.go: 解析上游 SSE 事件流、维护首输出暂存缓冲并在可见/语义 TTFT 模式下发送心跳
openai_gateway_messages.go: 实现 Anthropic Messages 经 OpenAI Responses 上游转发及缓冲终态上下文超限/客户端错误识别
openai_compact_stream_bridge.go: 将 OpenAI Compact JSON 响应与请求级确定性错误桥接为标准 SSE 帧序列
openai_upstream_client_error.go: 识别确定性上游 400 客户端错误并隔离账号健康状态避免误切号与误拉黑
api_key_auth_cache_impl.go: 实现 API Key L1/L2 认证快照缓存（v30 含密钥并发限额与分组 8K 图像单价）及跨实例失效广播
gemini_interactions_service.go: 实现 Gemini Interactions API 多模态生成、8K 图像计价核算与 camelCase 用量解析
openai_ws_client.go: OpenAI Responses WebSocket 上游连接建立、错误证据采样与帧收发客户端封装
openai_plugin_transport.go: 串联 OpenAI OAuth 插件传输、账号质量熔断守卫、Codex zstd 请求压缩与 429 采样
bps_exit_pool.go: BasisPoints 多出口代理池健康探测、会话粘性租约与无状态瞬态防泄漏负载均衡引擎
openai_excel_bps.go: 协调 Excel BasisPoints 授权校验、出口代理分配与 Responses 协议桥接流水线
openai_excel_bps_transport.go: 通过 BasisPoints 代理池转发 Excel Responses 流并施加空闲进度超时保护
openai_excel_bps_output.go: 扫描 Excel SSE 输出流、识别截断或超时错误并解码使用量
excel_authorization.go: 在账号专属 BPS 出口代理上下文中完成 Excel OAuth 授权码交换与令牌刷新
basispoints/: Excel BasisPoints 协议信封编解码、工具修复、图像中继与流式搜索转换子包（详见 basispoints/GEMINI.md）
api_key_auto_router.go: 按分组可用容量、OAuth/隐私门禁、订阅窗口与 Composite 路由决策选择最优候选分组
admin_group.go: 管理端分组配置与 API Key 改绑服务，确保分组变更原子重置持久化自动路由状态
account_inspection.go: 后台账号周期健康巡检、自动停调与保护性删除任务编排服务
account_health_classification.go: 将账号探测错误精确归类为欠费 402、配额耗尽、认证失效、限流或代理异常
account_quality.go: 账号智商巡检任务轮次、题库配置、并发租约与取消安全收尾的核心领域服务
account_quality_probe_transport.go: 账号质量巡检出站请求构造器，兼容 OpenAI/Anthropic/Gemini/国产 Responses 载荷归一
account_test_service.go: 管理端与定时巡检账号连通性测试编排器，按入站协议分派探测链路
scheduled_test_runner_service.go: 分钟级账号定时测试与质量探针执行器，集成跨实例 Leader 互斥锁、后台功能门禁与停机取消
account_test_service_cn_adaptive.go: 为国产模型与 Ollama Cloud 自适应协议选择单端点或双协议探测路径
oauth_429_observer.go: 采样 OpenAI Codex OAuth 高阶模型（含 gpt-6.3-astra）业务 429 响应并触发复测
channel_monitor_v3.go: 聚合渠道监控 V3 窗口可用率并在历史窗口下保持实时活跃故障计数
channel_monitor_v3_gateway.go: 构造渠道空闲探测请求并支持 Composite 账号池选号与推理模型充足输出预算
gateway_systemone.go: 封装多平台原生 System One 上游请求构造、计费前置门禁、响应校验与错误故障切换策略
account_systemone.go: 抽取支持原生 System One 协议账号（TypeSafe / Ollama Cloud）的密钥与去 /v1 上游基址
systemone_platform.go: 定义原生 System One 协议支持平台注册表与能力判定契约
balance_notify_service.go: 用户余额不足与订阅日周总额度阈值告警邮件异步通知服务
public_transit.go: 公开资料出口发现文档与带 singleflight + 短 TTL 内存缓存的匿名目录快照服务
public_transit_catalog.go: 公开资料出口分组模型价格目录、模型白名单过滤与缓存窗口合成模块
public_transit_passive.go: 基于 V2/V3 被动监控聚合数据的隐私脱敏可用性与缓存命中率快照计算器
pricing_service.go: LiteLLM 定价加载基座，将文件哈希与元数据读取置于写锁之外以保护网关读锁吞吐
price_catalog.go: 全局多源模型价卡管理服务，支持核价并发互斥、长上下文阶梯保留、派生档位清理与快速停机取消
price_catalog_sources.go: LiteLLM 主源/镜像与本地新模型种子价卡加载及标准化解析器
price_catalog_review.go: 多源模型单价差异比对与待审快照生成器

[PROTOCOL]: Update this header on change, then check GEMINI.md
