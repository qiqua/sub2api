/**
 * [INPUT]: 无外部运行时依赖
 * [OUTPUT]: 导出在线对话、AI 生图与智能 PPT 工作台的核心数据结构与四套视觉主题常量
 * [POS]: views/user/chat 的基础类型契约层，供存储、解析、网关客户端与各子组件共享
 * [PROTOCOL]: Update this header on change, then check GEMINI.md
 */

export type ChatMode = 'chat' | 'image' | 'ppt'

export type ToolOverrideMode = null | 'image' | 'ppt'

export type EffortLevel = '' | 'none' | 'low' | 'medium' | 'high'

export type ImageSize = '1024x1024' | '1536x1024' | '1024x1536'

export type ImageQuality = 'medium' | 'high'

export type PptThemeId = 'ocean' | 'minimal' | 'midnight' | 'warm'

export type PptSlideLayout = 'cover' | 'agenda' | 'bullets' | 'two-column' | 'metrics' | 'closing'

export interface PptMetricItem {
  value: string
  label: string
  desc?: string
}

export interface PptSlide {
  layout: PptSlideLayout
  title: string
  subtitle?: string
  bullets?: string[]
  leftTitle?: string
  leftBullets?: string[]
  rightTitle?: string
  rightBullets?: string[]
  metrics?: PptMetricItem[]
  notes?: string
  imagePrompt?: string
  imageDataUrl?: string
}

export interface PptDeck {
  title: string
  subtitle?: string
  theme: PptThemeId
  slides: PptSlide[]
  createdAt: number
}

export interface ChatAttachment {
  id: string
  name: string
  mimeType: string
  dataUrl: string
  kind?: 'image' | 'file'
  textContent?: string
  sizeBytes?: number
  pageCount?: number
  sheetCount?: number
  truncated?: boolean
}

export interface GeneratedImageItem {
  dataUrl: string
  model: string
  size: string
  quality: string
  revisedPrompt?: string
  elapsedMs?: number
}

export interface ChatMessageUsage {
  prompt_tokens?: number
  completion_tokens?: number
  total_tokens?: number
}

export interface ChatMessage {
  id: string
  role: 'user' | 'assistant'
  content: string
  reasoning?: string
  reasoningMs?: number
  attachments?: ChatAttachment[]
  generatedImages?: GeneratedImageItem[]
  pptDeck?: PptDeck
  model?: string
  usage?: ChatMessageUsage
  ttftMs?: number
  elapsedMs?: number
  error?: string
  createdAt: number
}

export interface ChatSession {
  id: string
  title: string
  mode: ChatMode
  keyId: number | null
  model: string
  systemPrompt?: string
  pinned?: boolean
  messages: ChatMessage[]
  updatedAt: number
}

export interface PromptPreset {
  id: string
  title: string
  prompt: string
  builtIn?: boolean
}

export interface AllowedModelsResult {
  all: string[]
  chatModels: string[]
  imageModels: string[]
}

export interface PptThemeSpec {
  id: PptThemeId
  nameZh: string
  nameEn: string
  bg: string
  coverBg: string
  cardBg: string
  accent: string
  accentSoft: string
  text: string
  muted: string
  coverText: string
  coverMuted: string
  border: string
}

// ============================================================================
// 内置演示文稿配色主题规范
// ============================================================================

export const PPT_THEMES: Record<PptThemeId, PptThemeSpec> = {
  ocean: {
    id: 'ocean',
    nameZh: '商务深蓝',
    nameEn: 'Executive Ocean',
    bg: '#F8FAFC',
    coverBg: '#0F172A',
    cardBg: '#FFFFFF',
    accent: '#2563EB',
    accentSoft: '#DBEAFE',
    text: '#0F172A',
    muted: '#475569',
    coverText: '#F8FAFC',
    coverMuted: '#94A3B8',
    border: '#E2E8F0'
  },
  minimal: {
    id: 'minimal',
    nameZh: '极简留白',
    nameEn: 'Swiss Minimal',
    bg: '#FFFFFF',
    coverBg: '#18181B',
    cardBg: '#F4F4F5',
    accent: '#10B981',
    accentSoft: '#D1FAE5',
    text: '#18181B',
    muted: '#52525B',
    coverText: '#FAFAFA',
    coverMuted: '#A1A1AA',
    border: '#E4E4E7'
  },
  midnight: {
    id: 'midnight',
    nameZh: '科技暗夜',
    nameEn: 'Midnight Tech',
    bg: '#0B1120',
    coverBg: '#020617',
    cardBg: '#1E293B',
    accent: '#38BDF8',
    accentSoft: '#0C4A6E',
    text: '#F1F5F9',
    muted: '#94A3B8',
    coverText: '#F8FAFC',
    coverMuted: '#7DD3FC',
    border: '#334155'
  },
  warm: {
    id: 'warm',
    nameZh: '暖色创意',
    nameEn: 'Warm Editorial',
    bg: '#FFFBEB',
    coverBg: '#451A03',
    cardBg: '#FFFFFF',
    accent: '#EA580C',
    accentSoft: '#FFEDD5',
    text: '#292524',
    muted: '#78716C',
    coverText: '#FFFBEB',
    coverMuted: '#FDBA74',
    border: '#FDE68A'
  }
}
