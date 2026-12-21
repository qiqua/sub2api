# frontend/
> L2 | Parent: /GEMINI.md

Member list
package.json: 前端依赖契约、i18n 完整性测试、ESLint 静态检查、vue-tsc 类型检查与 Vite 构建脚本
vite.config.ts: 配置开发态安全转义公开设置注入、API 代理与跨平台路径归一 Rollup 按需分包策略
src/style.css: 定义全局设计令牌、AppLayout 滚动所有权契约（app-page-scroll / app-page-fixed）与深浅色主题样式
src/api/: HTTP 接口客户端分层（含 admin/accounts.ts、admin/priceCatalog.ts、publicTransit.ts 等）
src/i18n/: 中英双语本地化运行时（含隐私沙箱安全存储守卫），按路由域拆分 core 与 adminLazy 词条
src/router/index.ts: 注册公共页、用户工作台、AI Studio 与管理后台路由守卫、简易模式拦截及管理端词条预加载
src/composables/: 提供弹窗粘性懒挂载 useLazyModalMount、表格选择、剪贴板与二次验证等组合式能力（详见 src/composables/GEMINI.md）
src/stores/: 管理全局应用公开配置、登录会话、公告状态、管理端设置与新手指引状态
src/components/home/YuyuLanding.vue: 渲染「小明 API」公共落地页、SDK 代码示例复制、语言切换与深浅色主题切换
src/components/layout/: 提供 AppLayout 单滚动容器骨架、AppSidebar 导航菜单以及融合写实空间站动态背景与光学遥测的 AuthLayout 认证外壳（详见 components/layout/GEMINI.md）
src/components/admin/account/: 提供智商筛选栏 AccountTableFilters、健康巡检弹窗 AccountHealthCheckModal 与 BPS 代理池面板
src/components/keys/: 提供 API Key 批量编辑弹窗 BulkEditKeysModal 与并发上限输入校验组件
src/components/user/UserRequestLogsTable.vue: 渲染用户请求日志明细表、缓存命中率计算与深色模式样式
src/features/channel-monitor-v3/: 提供渠道监控 V3 状态页、事件弹窗与管理端动态多语言配置面板
src/features/image-canvas/: 提供无限画布图像工作台、快捷键交互与 Blob 对象 URL 生命周期管理
src/views/: 承载公共首页与中转披露页、用户端控制台（含 AI 对话/PPT 工作台与鹈鹕画廊）及管理端运营视图

[PROTOCOL]: Update this header on change, then check GEMINI.md
