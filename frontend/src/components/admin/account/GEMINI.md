# frontend/src/components/admin/account/
> L2 | Parent: /frontend/GEMINI.md

Member list
AccountTableFilters.vue: 管理端账号列表多维筛选栏（平台、类型、套餐、状态、分组、隐私模式、额度窗口与智商状态）
AccountHealthCheckModal.vue: 后台账号健康巡检控制台弹窗，采用串行非重叠 setTimeout 轮询并完整同步套餐/窗口/智商筛选
accountHealthCheckHelpers.ts: 后台账号巡检筛选清洗、数值钳制、配置归一化与状态样式映射纯函数模块
BPSPoolPanel.vue: 账号专属 BasisPoints 出口代理池成员配置、粘性租约模式与节点健康探测面板
QualityPlanFields.vue: 定时账号质量巡检题库、阈值与冻结处置动作表单组件
QualityHistory.vue: 账号质量巡检运行历史、动作审计与挂起状态释放组件
QualityBPSPolicyPanel.vue: 质量巡检联动 BasisPoints 代理池策略配置面板
CompletedOAuthImport.vue: 2FA 验证通过后的 OpenAI OAuth 账号导入表单组件

[PROTOCOL]: Update this header on change, then check GEMINI.md
