# Sub2API (小明 API 定制版) - 多协议 AI 模型网关与算力调度工作台

Go 1.27.5 + Gin + Ent + PostgreSQL 15+ + Redis 6+ + Vue 3.5 + TypeScript 5.6 + Vite 5 + TailwindCSS 3.4

<directory>
backend/ - Go 服务端网关、调度器、计费与管理 API (4 核心子目录: cmd, ent, internal, migrations...)
frontend/ - Vue 3 单页应用：管理后台、用户工作台、无限画布与 AI 对话工作台 (2 核心子目录: public, src...)
deploy/ - Docker Compose 与容器化部署脚本及配置校验套件 (1 核心子目录: tests...)
docs/ - 架构设计、协议兼容、计费规则与公开资料接口说明文档
</directory>

<config>
Makefile - 前后端统一构建与关键测试编排入口
Dockerfile - 多阶段前后端嵌入式生产镜像构建定义
backend/go.mod - Go 1.27.5 模块依赖与版本锁定契约
backend/.golangci.yml - 后端分层依赖守卫 (depguard) 与静态检查规则
frontend/package.json - 前端依赖、类型检查、i18n 完整性测试与打包脚本
</config>

[PROTOCOL]: Update this header on change, then check GEMINI.md
