# Sub2API (小明 API 定制版) - 多协议 AI 模型网关与算力调度工作台

Go 1.27.5 + Gin 1.9.1 + Ent 0.14.5 + Wire 0.7.0 + PostgreSQL 15+ + Redis 6+ + Vue 3.5.43 + TypeScript 5.6.0 + Vite 5.0.10 + Pinia 2.1.7 + Tailwind CSS 3.4.0

<directory>
backend/ - Go 服务端网关核心服务、多平台协议转换、账号调度、计费与管理 API (4 subdirectories: cmd, ent, internal, migrations...)
frontend/ - Vue 3 单页应用：管理后台、用户工作台、无限画布与 AI 对话工作台 (2 subdirectories: public, src...)
deploy/ - Docker Compose 容器部署编排、初始化脚本与监控配置校验套件 (3 subdirectories: docker-compose, grafana, tests...)
docs/ - 架构设计、协议兼容、计费规则与公开资料接口说明文档
tools/ - 安全审计豁免校验与工程辅助脚本 (1 subdirectory: scripts...)
</directory>

<config>
Makefile - 前后端检查、关键单测与统一构建编排入口
Dockerfile - 多阶段构建前端静态产物并内嵌至 Go 二进制生产镜像
backend/go.mod - Go 1.27.5 模块依赖与版本锁定契约
backend/.golangci.yml - 后端分层依赖守卫 (depguard) 与静态检查规则
frontend/package.json - 前端依赖、类型检查、i18n 完整性测试与打包脚本
.github/workflows/backend-ci.yml - 执行后端 Lint/单测/集成测试、前端类型/单测与脚本校验
.github/workflows/custom-docker-image.yml - 在 custom/main 分支构建并推送定制容器镜像至 GHCR
.github/workflows/security-scan.yml - 执行 govulncheck 与 pnpm 生产依赖安全审计
</config>

[PROTOCOL]: Update this header on change, then check GEMINI.md
