# backend/internal/server/graceful/
> L2 | Parent: /backend/internal/server/GEMINI.md

Member list
protocol.go: 定义蓝绿热升级跨平台运行契约、退场信号模式与监听套接字排空封装
graceful_other.go: 为 Windows 等非 Unix 平台提供单进程信号直通运行时实现
supervisor_unix.go: 实现常驻主守护进程、共享 TCP 套接字移交与蓝绿子进程状态机
worker_unix.go: 实现受管子进程监听套接字重建、控制管道通信与 Unix IPC 常量构造
listener_unix.go: 实现 Unix 监听套接字文件描述符克隆与继承辅助函数

[PROTOCOL]: Update this header on change, then check GEMINI.md
