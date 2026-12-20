# frontend/
> L2 | Parent: /GEMINI.md

Member list
package.json: 前端依赖契约、i18n 完整性测试、ESLint 静态检查、vue-tsc 类型检查与 Vite 构建脚本
src/api/: HTTP 接口客户端分层（含 admin/accounts.ts、admin/priceCatalog.ts、publicTransit.ts 等）
src/components/: 跨视图复用组件（含 common/AnnouncementTicker.vue、admin/account/AccountTableFilters.vue、public/、user/monitor/ 等）
src/i18n/: 中英双语严格键同构本地化字典（zh/ 与 en/，含 priceCatalog.ts、publicTransit.ts、common.ts、admin/*）
src/router/: Vue Router 路由表、权限守卫、功能开关拦截与动态标题解析（index.ts）
src/stores/: Pinia 状态管理中枢（auth、app、announcements、adminSettings 等）
src/views/: 页面级路由视图（admin/ 管理后台、public/ 公开落地与中转披露页、user/ 用户工作台与 AI 对话工作台）

[PROTOCOL]: Update this header on change, then check GEMINI.md
