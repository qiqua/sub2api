# backend/migrations/
> L2 | Parent: /GEMINI.md

成员清单（新增定制迁移）
migrations.go: 嵌入式 SQL 迁移文件系统导出入口
270_hookai_announcement_show_in_header.sql: 为 announcements 表幂等新增 show_in_header 顶栏轮播开关列
271_hookai_global_price_catalog.sql: 幂等创建 global_price_catalog 与 global_price_catalog_audit 全局多源模型价卡表

[PROTOCOL]: Update this header on change, then check GEMINI.md
