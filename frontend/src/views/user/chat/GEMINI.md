# frontend/src/views/user/chat/
> L2 | Parent: /frontend/src/views/user/GEMINI.md

Member list
types.ts: 定义对话模式、多模态附件、推理遥测、生成图片、四套 PPT 主题版式契约与轻量附件元数据辅助函数
storage.ts: 基于浏览器 IndexedDB 与 localStorage 的用户隔离会话持久化及提示词预设存储
presets.ts: 内置高质量角色与系统提示词预设字典（代码审查、翻译、周报、SQL、PRD、费曼教学）
markdown.ts: 基于 marked + DOMPurify 的有界 LRU 缓存 Markdown 渲染器（轻量语法着色、数学公式排版、HTML/SVG/Mermaid 沙箱预览埋点）
fileParser.ts: 浏览器端零后端上传附件解析器（按需动态加载 xlsx，解析图片、OOXML .docx/.pptx、PDF 与源码）及会话 Markdown 导出
pptExport.ts: 零外部依赖原生 OOXML (.pptx) 压缩归档生成器（含多版式幻灯片 XML、配色主题、演讲备注与内嵌配图媒体）
api.ts: 直连网关 /v1/models、流式 /v1/chat/completions、/v1/images/* 与结构化多页 PPT 生成/单页重写/单页配图引擎
ChatSystemPromptBar.vue: 可折叠系统提示词与角色预设管理异步子组件，按需加载内置预设字典
ArtifactPreviewModal.vue: 隔离沙箱 HTML/SVG/Mermaid 实时预览弹窗（自动跟随深色画布、桌面/手机视口切换与源码下载）
PptPreviewCard.vue: 16:9 交互式多页幻灯片画布异步卡片（支持主题实时换肤、全版式原地文字编辑、单页 AI 重写/配图与 .pptx 导出）
PptFullscreenModal.vue: 全版式 16:9 全屏路演异步弹窗（完整呈现双栏、指标卡与配图，支持键盘翻页与 ESC 退出）
ChatSidebar.vue: 桌面侧栏与移动端抽屉复用的会话历史管理组件（搜索、置顶、双击重命名、删除与新建会话）
ChatMessageList.vue: 对话消息流展示组件（无密钥一键建 Key 引导、欢迎页示例卡片、思考链折叠、图片灯箱触发、异步 PPT 卡片与流式遥测栏）
ChatComposer.vue: 多模态底部输入台组件（单轮工具覆盖胶囊、附件预览条、自适应输入框、粘贴/上传文件与模式参数栏）
__tests__/chatStudio.spec.ts: Markdown 渲染安全、会话排序、文档提示词格式化与原生 .pptx 压缩归档单元测试

[PROTOCOL]: Update this header on change, then check GEMINI.md
