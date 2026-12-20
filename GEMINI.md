# Sub2API - 多模型 AI 网关与订阅配额中转平台

Go 1.27.5 + Gin 1.9.1 + Ent 0.14.5 + Wire 0.7.0 + PostgreSQL + Redis + Vue 3.5.43 + TypeScript 5.6.0 + Vite 5.0.10 + Pinia 2.1.7 + Tailwind CSS 3.4.0

<directory>
backend/ - 网关核心服务、多平台协议转换、账号调度、计费与管理 API (4 subdirectories: cmd, internal, migrations, ent...)
frontend/ - 管理后台与用户工作台单页应用 (2 subdirectories: src, public...)
deploy/ - 容器部署编排、初始化脚本与监控配置 (3 subdirectories: docker-compose, grafana, prometheus...)
tools/ - 安全审计豁免校验与工程辅助脚本 (1 subdirectory: scripts...)
</directory>

<config>
Makefile - 定义前后端检查、关键单测与构建命令入口
Dockerfile - 多阶段构建前端静态产物并内嵌至 Go 二进制镜像
.github/workflows/ci.yml - 执行后端 Lint/单测、前端类型/单测与构建校验
.github/workflows/custom-docker-image.yml - 在 custom/main 分支构建并推送定制容器镜像至 GHCR
.github/workflows/security.yml - 执行 govulncheck、pnpm 生产依赖审计与 Trivy 扫描
</config>

[PROTOCOL]: Update this header on change, then check GEMINI.md
