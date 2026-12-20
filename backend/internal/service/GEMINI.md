# backend/internal/service/
> L2 | Parent: /GEMINI.md

成员清单（核心定制与融合模块）
domain_constants.go: 全局领域常量与系统设置键定义，统一站点默认品牌与功能开关常量
setting_features.go: 系统设置功能开关、站点品牌与业务策略读写实现模块
setting_parse.go: 系统设置键值反序列化、默认值合并与结构化校验解析层
setting_public.go: 公开系统设置与管理端设置聚合输出，承载渠道监控、公开资料出口等开关解析
account_quality_probe_transport.go: 账号质量巡检出站请求构造器，兼容 OpenAI/Anthropic/Gemini/国产 Responses 载荷归一
account_quality.go: 账号智商巡检任务轮次、题库配置、并发租约与取消安全收尾的核心领域服务
account_test_service.go: 管理端与定时巡检账号连通性测试编排器，按入站协议分派探测链路
account_test_service_cn_adaptive.go: 国产多协议自适应账号（智谱/DeepSeek/Kimi）原生端点连通性探测实现
gateway_scheduling.go: 多平台网关账号选择、混合池负载感知排序、粘性会话与选号诊断调度核心
openai_gateway_passthrough.go: OpenAI Responses 原样透传代理引擎，处理首字超时守卫、指纹收敛与流式回退
openai_gateway_response_handling.go: OpenAI 网关上游 SSE 流式/非流式响应解析、首包保活抑制与计费采样模块
openai_ws_client.go: OpenAI Responses WebSocket 上游连接建立、错误证据采样与帧收发客户端封装
balance_notify_service.go: 用户余额不足与订阅日周总额度阈值告警邮件异步通知服务
account_iq_filter.go: 账号智商巡检状态、套餐类型与 Codex 窗口上下文过滤契约及汇总委托接口
account_priority_defaults.go: OpenAI OAuth 账号按套餐类型（Plus/Pro/Free）初始化默认调度优先级策略
openai_credential_readiness.go: OpenAI OAuth 仅含 refresh_token 账号的首轮凭据就绪门禁与延后调度标记
openai_iq_scheduling.go: OpenAI 智商分层（满血/未测/异常/降智/Free 兜底）排序、粘性会话让渡与跨组空池回退引擎
public_transit.go: 公开资料出口（ai-transit v1/v2）发现文档与匿名目录快照生成服务
public_transit_catalog.go: 公开资料出口分组模型价格目录、模型白名单过滤与缓存窗口合成模块
public_transit_passive.go: 基于 V2/V3 被动监控聚合数据的隐私脱敏可用性与缓存命中率快照计算器
price_catalog.go: 全局多源模型价卡管理服务，串联主镜像核价、管理员手工改价与版本乐观锁应用
price_catalog_sources.go: LiteLLM 主源/镜像与本地新模型种子价卡加载及标准化解析器
price_catalog_review.go: 多源模型单价差异比对与待审快照生成器

[PROTOCOL]: Update this header on change, then check GEMINI.md
