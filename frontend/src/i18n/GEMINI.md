# frontend/src/i18n/
> L2 | Parent: /frontend/GEMINI.md

Member list
index.ts: 创建全局 vue-i18n 实例，首屏仅加载 core 词条并在进入 /admin 路由时按需合并 adminLazy 词条
locales/en/core.ts: 聚合英文公共页、公开中转披露页、用户控制台与共享概览词条的首屏基础包
locales/en/adminLazy.ts: 聚合英文管理后台专属模块（账号、设置、价格目录、渠道、运维、审计）的按需扩展包
locales/en/index.ts: 合并英文 core 与 adminLazy 词条供完整性校验测试与全量导入使用
locales/zh/core.ts: 聚合中文公共页、公开中转披露页、用户控制台与共享概览词条的首屏基础包
locales/zh/adminLazy.ts: 聚合中文管理后台专属模块（账号、设置、价格目录、渠道、运维、审计）的按需扩展包
locales/zh/index.ts: 合并中文 core 与 adminLazy 词条供完整性校验测试与全量导入使用

[PROTOCOL]: Update this header on change, then check GEMINI.md
