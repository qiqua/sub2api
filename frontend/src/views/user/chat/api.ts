/**
 * [INPUT]: 依赖 ./types 契约与附件元数据格式化辅助函数，使用用户选定 API Key 直连当前站点 /v1 网关端点
 * [OUTPUT]: 导出权限作用域模型加载、SSE 流式对话、文生图/改图与结构化 PPT 生成/单页重写/单页配图 API
 * [POS]: views/user/chat 的网关协议通信层，严格遵守用户密钥分组权限与计费链路
 * [PROTOCOL]: Update this header on change, then check GEMINI.md
 */
import { i18n } from '@/i18n'
import {
  formatFileAttachmentsForPrompt,
  isImageAttachment,
  type AllowedModelsResult,
  type ChatAttachment,
  type ChatMessage,
  type ChatMessageUsage,
  type EffortLevel,
  type GeneratedImageItem,
  type ImageQuality,
  type ImageSize,
  type PptDeck,
  type PptSlide,
  type PptSlideLayout,
  type PptThemeId
} from './types'

const IMAGE_MODEL_RE = /^(gpt-image-|grok-imagine|banana|gemini-.*-image|dall-e-|flux-)/i

const CHAT_MODEL_PRIORITY = [
  'gpt-5.4',
  'gpt-5.3-codex',
  'gpt-5.2',
  'claude-opus-4-6',
  'claude-sonnet-4-6',
  'gemini-2.5-pro',
  'deepseek-r1',
  'deepseek-v3'
]

const IMAGE_MODEL_PRIORITY = [
  'gpt-image-2',
  'gpt-image-1.5',
  'gpt-image-1',
  'grok-imagine-image',
  'gemini-2.5-flash-image'
]

function sortByPriority(models: string[], priority: string[]): string[] {
  const rank = new Map(priority.map((m, i) => [m.toLowerCase(), i]))
  return [...models].sort((a, b) => {
    const ra = rank.get(a.toLowerCase()) ?? 999
    const rb = rank.get(b.toLowerCase()) ?? 999
    if (ra !== rb) return ra - rb
    return a.localeCompare(b)
  })
}

export function getGatewayV1Base(): string {
  return `${window.location.origin}/v1`
}

async function extractErrorMessage(resp: Response): Promise<string> {
  const text = await resp.text().catch(() => '')
  if (!text) return `HTTP ${resp.status}`
  try {
    const parsed = JSON.parse(text)
    const msg = parsed?.error?.message || parsed?.message || parsed?.detail
    if (typeof msg === 'string' && msg.trim()) return msg.trim()
  } catch {
    // 非 JSON 文本原样截取返回
  }
  return text.slice(0, 280)
}

// ============================================================================
// 权限作用域模型列表拉取与对话历史构建
// ============================================================================

export async function fetchAllowedModels(apiKey: string, signal?: AbortSignal): Promise<AllowedModelsResult> {
  const resp = await fetch(`${getGatewayV1Base()}/models`, {
    method: 'GET',
    headers: {
      Authorization: `Bearer ${apiKey}`
    },
    signal
  })
  if (!resp.ok) {
    throw new Error(await extractErrorMessage(resp))
  }
  const payload = await resp.json()
  const rawList: Array<{ id?: string }> = Array.isArray(payload?.data) ? payload.data : []
  const unique = Array.from(
    new Set(
      rawList
        .map((m) => (typeof m?.id === 'string' ? m.id.trim() : ''))
        .filter(Boolean)
    )
  )

  const imageModels = sortByPriority(
    unique.filter((id) => IMAGE_MODEL_RE.test(id)),
    IMAGE_MODEL_PRIORITY
  )
  const chatModels = sortByPriority(
    unique.filter((id) => !IMAGE_MODEL_RE.test(id)),
    CHAT_MODEL_PRIORITY
  )

  return {
    all: [...chatModels, ...imageModels],
    chatModels,
    imageModels
  }
}

export function buildConversationTranscript(messages: ChatMessage[], maxChars = 16000): string {
  const parts: string[] = []
  for (const m of messages) {
    if (m.error) continue
    const role = m.role === 'user' ? '用户' : '助手'
    const segs: string[] = []
    if (m.content?.trim()) segs.push(m.content.trim())
    const docBlock = formatFileAttachmentsForPrompt(m.attachments)
    if (docBlock) segs.push(docBlock)
    if (m.pptDeck) {
      segs.push(`[已生成 PPT：${m.pptDeck.title}，共 ${m.pptDeck.slides.length} 页]`)
    }
    if (segs.length) {
      parts.push(`${role}：\n${segs.join('\n')}`)
    }
  }
  const merged = parts.join('\n\n')
  if (merged.length <= maxChars) return merged
  return merged.slice(merged.length - maxChars)
}

function buildOpenAIMessages(messages: ChatMessage[], systemPrompt?: string) {
  const out: Array<{ role: string; content: unknown }> = []
  if (systemPrompt && systemPrompt.trim()) {
    out.push({ role: 'system', content: systemPrompt.trim() })
  }

  for (const m of messages) {
    if (m.error) continue
    const imageAtts = (m.attachments || []).filter((a) => isImageAttachment(a))
    const filePromptBlock = formatFileAttachmentsForPrompt(m.attachments)

    if (m.role === 'user') {
      const mergedText = [m.content.trim(), filePromptBlock].filter(Boolean).join('\n\n')
      if (imageAtts.length > 0) {
        const parts: Array<Record<string, unknown>> = []
        if (mergedText) {
          parts.push({ type: 'text', text: mergedText })
        }
        for (const att of imageAtts) {
          parts.push({
            type: 'image_url',
            image_url: { url: att.dataUrl }
          })
        }
        out.push({ role: 'user', content: parts })
      } else if (mergedText) {
        out.push({ role: 'user', content: mergedText })
      }
      continue
    }

    if (m.content.trim()) {
      out.push({ role: 'assistant', content: m.content })
    } else if (m.pptDeck) {
      const outline = m.pptDeck.slides.map((s, i) => `${i + 1}. ${s.title}`).join('；')
      out.push({
        role: 'assistant',
        content: `已生成演示文稿《${m.pptDeck.title}》（共 ${m.pptDeck.slides.length} 页）：${outline}`
      })
    } else if (m.generatedImages?.length) {
      out.push({
        role: 'assistant',
        content: `已使用 ${m.generatedImages[0].model} 生成 ${m.generatedImages.length} 张图片。`
      })
    }
  }
  return out
}

// ============================================================================
// 流式对话生成（SSE 实时解析推理链、内容与首字延迟 TTFT）
// ============================================================================

export interface StreamChatOptions {
  apiKey: string
  model: string
  messages: ChatMessage[]
  systemPrompt?: string
  reasoningEffort?: EffortLevel
  signal?: AbortSignal
  onDelta: (chunk: { content?: string; reasoning?: string; usage?: ChatMessageUsage }) => void
}

export async function streamChatCompletion(
  opts: StreamChatOptions
): Promise<{ content: string; reasoning: string; usage?: ChatMessageUsage; ttftMs?: number; elapsedMs: number }> {
  const startedAt = Date.now()
  const body: Record<string, unknown> = {
    model: opts.model,
    messages: buildOpenAIMessages(opts.messages, opts.systemPrompt),
    stream: true,
    stream_options: { include_usage: true }
  }
  if (opts.reasoningEffort) {
    body.reasoning_effort = opts.reasoningEffort
  }

  const resp = await fetch(`${getGatewayV1Base()}/chat/completions`, {
    method: 'POST',
    headers: {
      Authorization: `Bearer ${opts.apiKey}`,
      'Content-Type': 'application/json'
    },
    body: JSON.stringify(body),
    signal: opts.signal
  })

  if (!resp.ok) {
    throw new Error(await extractErrorMessage(resp))
  }

  const contentType = resp.headers.get('content-type') || ''
  if (!resp.body || contentType.includes('application/json')) {
    const data = await resp.json()
    if (data?.error) {
      throw new Error(typeof data.error === 'string' ? data.error : data.error.message || JSON.stringify(data.error))
    }
    const choice = data?.choices?.[0]?.message || {}
    const content = typeof choice.content === 'string' ? choice.content : ''
    const reasoning =
      typeof choice.reasoning_content === 'string'
        ? choice.reasoning_content
        : typeof choice.reasoning === 'string'
          ? choice.reasoning
          : ''
    const usage = data?.usage as ChatMessageUsage | undefined
    const elapsedMs = Date.now() - startedAt
    opts.onDelta({ content, reasoning, usage })
    return { content, reasoning, usage, ttftMs: elapsedMs, elapsedMs }
  }

  const reader = resp.body.getReader()
  const decoder = new TextDecoder('utf-8')
  let buffer = ''
  let fullContent = ''
  let fullReasoning = ''
  let finalUsage: ChatMessageUsage | undefined
  let ttftMs: number | undefined

  const processLine = (rawLine: string) => {
    const line = rawLine.trim()
    if (!line || !line.startsWith('data:')) return
    const payloadStr = line.slice(5).trim()
    if (!payloadStr || payloadStr === '[DONE]') return
    let evt: Record<string, any> | null = null
    try {
      evt = JSON.parse(payloadStr)
    } catch {
      // 忽略心跳与非 JSON SSE 片段
      return
    }
    if (evt?.error) {
      const msg = typeof evt.error === 'string' ? evt.error : evt.error.message || JSON.stringify(evt.error)
      throw new Error(msg)
    }
    if (evt?.usage) {
      finalUsage = evt.usage
    }
    const delta = evt?.choices?.[0]?.delta
    if (!delta) {
      if (evt?.usage) opts.onDelta({ usage: finalUsage })
      return
    }
    const rText =
      typeof delta.reasoning_content === 'string'
        ? delta.reasoning_content
        : typeof delta.reasoning === 'string'
          ? delta.reasoning
          : ''
    const cText = typeof delta.content === 'string' ? delta.content : ''
    if (rText || cText || evt?.usage) {
      if ((rText || cText) && ttftMs === undefined) {
        ttftMs = Date.now() - startedAt
      }
      fullReasoning += rText
      fullContent += cText
      opts.onDelta({
        content: cText || undefined,
        reasoning: rText || undefined,
        usage: finalUsage
      })
    }
  }

  try {
    while (true) {
      const { done, value } = await reader.read()
      if (done) break
      buffer += decoder.decode(value, { stream: true })
      let nlIdx = buffer.indexOf('\n')
      while (nlIdx !== -1) {
        const line = buffer.slice(0, nlIdx)
        buffer = buffer.slice(nlIdx + 1)
        processLine(line)
        nlIdx = buffer.indexOf('\n')
      }
    }
    buffer += decoder.decode()
    if (buffer.trim()) {
      for (const tailLine of buffer.split('\n')) {
        processLine(tailLine)
      }
    }
  } finally {
    reader.releaseLock()
  }

  return {
    content: fullContent,
    reasoning: fullReasoning,
    usage: finalUsage,
    ttftMs,
    elapsedMs: Date.now() - startedAt
  }
}

// ============================================================================
// 原生生图与参考图编辑（/v1/images/generations 与 /v1/images/edits）
// ============================================================================

async function imageSourceToBlob(source: string, signal?: AbortSignal): Promise<Blob> {
  if (/^https?:\/\//i.test(source) || source.startsWith('blob:')) {
    const resp = await fetch(source, { signal })
    if (!resp.ok) {
      throw new Error(`Failed to load reference image (HTTP ${resp.status})`)
    }
    return await resp.blob()
  }
  const [header, b64] = source.split(',')
  if (!b64) {
    throw new Error('Invalid reference image data URL')
  }
  const mimeMatch = header.match(/data:([^;]+);/)
  const mime = mimeMatch?.[1] || 'image/png'
  const bin = atob(b64)
  const arr = new Uint8Array(bin.length)
  for (let i = 0; i < bin.length; i++) {
    arr[i] = bin.charCodeAt(i)
  }
  return new Blob([arr], { type: mime })
}

export interface GenerateImageOptions {
  apiKey: string
  model: string
  prompt: string
  size: ImageSize
  quality: ImageQuality
  referenceImages?: ChatAttachment[]
  signal?: AbortSignal
}

export async function generateOrEditImage(opts: GenerateImageOptions): Promise<GeneratedImageItem[]> {
  const startedAt = Date.now()
  const refImgs = (opts.referenceImages || []).filter((a) => isImageAttachment(a))
  const isEdit = refImgs.length > 0
  let resp: Response

  if (isEdit) {
    const form = new FormData()
    form.append('model', opts.model)
    form.append('prompt', opts.prompt)
    form.append('size', opts.size)
    form.append('quality', opts.quality)
    form.append('n', '1')
    const refs = refImgs.slice(0, 4)
    if (refs.length === 1) {
      form.append('image', await imageSourceToBlob(refs[0].dataUrl, opts.signal), refs[0].name || 'image.png')
    } else {
      for (const att of refs) {
        form.append('image[]', await imageSourceToBlob(att.dataUrl, opts.signal), att.name || 'image.png')
      }
    }
    resp = await fetch(`${getGatewayV1Base()}/images/edits`, {
      method: 'POST',
      headers: {
        Authorization: `Bearer ${opts.apiKey}`
      },
      body: form,
      signal: opts.signal
    })
  } else {
    resp = await fetch(`${getGatewayV1Base()}/images/generations`, {
      method: 'POST',
      headers: {
        Authorization: `Bearer ${opts.apiKey}`,
        'Content-Type': 'application/json'
      },
      body: JSON.stringify({
        model: opts.model,
        prompt: opts.prompt,
        size: opts.size,
        quality: opts.quality,
        n: 1
      }),
      signal: opts.signal
    })
  }

  if (!resp.ok) {
    throw new Error(await extractErrorMessage(resp))
  }

  const payload = await resp.json()
  const items: Array<{ b64_json?: string; url?: string; revised_prompt?: string }> = Array.isArray(payload?.data)
    ? payload.data
    : []
  if (items.length === 0) {
    throw new Error(String(i18n.global.t('chatStudio.ppt.errNoImage')))
  }

  const elapsedMs = Date.now() - startedAt
  return items
    .map((item) => {
      const dataUrl = item.b64_json ? `data:image/png;base64,${item.b64_json}` : item.url || ''
      return {
        dataUrl,
        model: opts.model,
        size: opts.size,
        quality: opts.quality,
        revisedPrompt: item.revised_prompt,
        elapsedMs
      }
    })
    .filter((i) => Boolean(i.dataUrl))
}

// ============================================================================
// 智能多页 PPT 结构化规划、单页重写与单页 AI 配图
// ============================================================================

function extractJsonObject(raw: string): Record<string, unknown> {
  const cleaned = raw
    .trim()
    .replace(/^```(?:json)?\s*/i, '')
    .replace(/\s*```$/i, '')
    .trim()
  const start = cleaned.indexOf('{')
  const end = cleaned.lastIndexOf('}')
  if (start === -1 || end === -1 || end <= start) {
    throw new Error(String(i18n.global.t('chatStudio.ppt.errInvalidJson')))
  }
  return JSON.parse(cleaned.slice(start, end + 1))
}

const VALID_LAYOUTS = new Set<PptSlideLayout>(['cover', 'agenda', 'bullets', 'two-column', 'metrics', 'closing'])

function normalizeSlide(raw: Record<string, unknown>, idx: number, total: number): PptSlide {
  let layout = String(raw.layout || '') as PptSlideLayout
  if (!VALID_LAYOUTS.has(layout)) {
    if (idx === 0) layout = 'cover'
    else if (idx === total - 1) layout = 'closing'
    else layout = 'bullets'
  }

  const toStrList = (val: unknown): string[] =>
    Array.isArray(val) ? val.map((v) => String(v ?? '').trim()).filter(Boolean) : []

  const metrics = Array.isArray(raw.metrics)
    ? raw.metrics
        .map((m) => {
          const obj = (m || {}) as Record<string, unknown>
          return {
            value: String(obj.value ?? '').trim(),
            label: String(obj.label ?? '').trim(),
            desc: obj.desc ? String(obj.desc).trim() : undefined
          }
        })
        .filter((m) => m.value || m.label)
    : undefined

  return {
    layout,
    title: String(raw.title || `第 ${idx + 1} 页`).trim(),
    subtitle: raw.subtitle ? String(raw.subtitle).trim() : undefined,
    bullets: toStrList(raw.bullets),
    leftTitle: raw.leftTitle ? String(raw.leftTitle).trim() : undefined,
    leftBullets: toStrList(raw.leftBullets),
    rightTitle: raw.rightTitle ? String(raw.rightTitle).trim() : undefined,
    rightBullets: toStrList(raw.rightBullets),
    metrics: metrics && metrics.length > 0 ? metrics : undefined,
    notes: raw.notes ? String(raw.notes).trim() : undefined,
    imagePrompt: raw.imagePrompt ? String(raw.imagePrompt).trim() : undefined
  }
}

export interface GeneratePptOptions {
  apiKey: string
  model: string
  topic: string
  theme: PptThemeId
  previousDeck?: PptDeck | null
  conversationContext?: string
  attachments?: ChatAttachment[]
  autoIllustrate?: boolean
  imageModel?: string
  signal?: AbortSignal
  onStatus?: (status: string) => void
}

function extractHintedSlideCount(text: string): number | null {
  const m = /(?:共|做|生成|约|大概|需要|来)?\s*(\d{1,2})\s*(?:页|张|slides?|pages?)/i.exec(text)
  if (!m?.[1]) return null
  const n = Number(m[1])
  return n >= 2 && n <= 40 ? n : null
}

export async function generatePptDeck(opts: GeneratePptOptions): Promise<PptDeck> {
  const hintedCount = extractHintedSlideCount(opts.topic)
  opts.onStatus?.(
    opts.previousDeck
      ? `正在用 ${opts.model} 按新要求优化调整 PPT…`
      : opts.conversationContext
        ? `正在提炼当前对话内容，用 ${opts.model} 规划 PPT 大纲…`
        : hintedCount
          ? `正在用 ${opts.model} 规划 ${hintedCount} 页 PPT 结构与内容…`
          : `正在用 ${opts.model} 自由规划 PPT 结构与内容…`
  )

  const systemPrompt = [
    '你是顶级商业与技术演示文稿设计师与内容策划师。',
    '请严格只输出一个合法 JSON 对象，不要包含任何 Markdown 代码块围栏、解释文字或额外前缀后缀。',
    'JSON 结构定义：',
    '{',
    '  "title": "整套 PPT 主标题",',
    '  "subtitle": "副标题或汇报日期",',
    '  "slides": [',
    '    {',
    '      "layout": "cover | agenda | bullets | two-column | metrics | closing",',
    '      "title": "页面标题（简洁有力，<=18字）",',
    '      "subtitle": "可选副标题或核心结论（<=36字）",',
    '      "bullets": ["要点1（精炼，<=30字）", "要点2", "要点3", "要点4"],',
    '      "leftTitle": "two-column 左侧小标题",',
    '      "leftBullets": ["左栏要点1", "左栏要点2", "左栏要点3"],',
    '      "rightTitle": "two-column 右侧小标题",',
    '      "rightBullets": ["右栏要点1", "右栏要点2", "右栏要点3"],',
    '      "metrics": [{"value": "99.8%", "label": "核心指标名", "desc": "简短说明"}],',
    '      "notes": "演讲者口播备注（2-3句）",',
    '      "imagePrompt": "仅给封面页和 1-2 个最适合视觉展示的 bullets 页写简洁英文插画/摄影提示词（无文字），其余页省略此字段"',
    '    }',
    '  ]',
    '}',
    '页数与版式规则：',
    '1. 如果用户在需求中明确指定了页数，必须严格按用户指定的页数生成；未指定时按内容复杂度自主规划（通常 8-12 页）。',
    '2. 第1页为 cover，中间灵活混合 agenda / bullets / two-column / metrics 保持节奏，最后一页为 closing；严格使用用户提问语言。',
    '3. 修改已有 PPT 时保留未要求改动的部分，仅精准更新指定页面。'
  ].join('\n')

  const docBlock = formatFileAttachmentsForPrompt(opts.attachments)
  const extraParts: string[] = []
  if (opts.conversationContext?.trim()) {
    extraParts.push(`以下是此前多轮对话的完整讨论记录，请充分提炼核心信息：\n\n${opts.conversationContext.trim()}`)
  }
  if (docBlock) {
    extraParts.push(`以下是用户上传的参考资料：\n\n${docBlock}`)
  }

  let userContent = [...extraParts, `请根据以下需求直接生成完整的 PPT JSON：\n\n${opts.topic}`].join('\n\n')
  if (opts.previousDeck) {
    const compactPrev = {
      title: opts.previousDeck.title,
      subtitle: opts.previousDeck.subtitle,
      slides: opts.previousDeck.slides.map(({ imageDataUrl: _omit, ...rest }) => rest)
    }
    userContent = [
      `以下是当前已有 PPT 的结构化内容：\n\n${JSON.stringify(compactPrev)}`,
      ...extraParts,
      `请严格按我的新要求修改并输出完整的新版 PPT JSON：\n${opts.topic}`
    ].join('\n\n')
  }

  let fullContent = ''
  await streamChatCompletion({
    apiKey: opts.apiKey,
    model: opts.model,
    systemPrompt,
    messages: [
      {
        id: 'ppt-req',
        role: 'user',
        content: userContent,
        attachments: (opts.attachments || []).filter((a) => isImageAttachment(a)),
        createdAt: Date.now()
      }
    ],
    signal: opts.signal,
    onDelta: ({ content }) => {
      if (content) {
        fullContent += content
        const slideMatches = fullContent.match(/"layout"\s*:/g)
        if (slideMatches && slideMatches.length > 0) {
          const progress = hintedCount ? `${slideMatches.length}/${hintedCount} 页` : `${slideMatches.length} 页`
          opts.onStatus?.(`正在生成幻灯片内容（已规划 ${progress}）…`)
        }
      }
    }
  })

  const parsed = extractJsonObject(fullContent)
  const rawSlides = Array.isArray(parsed.slides) ? (parsed.slides as Record<string, unknown>[]) : []
  if (rawSlides.length === 0) {
    throw new Error('未能解析出幻灯片页面，请重试')
  }
  const slides = rawSlides.map((s, i) => normalizeSlide(s, i, rawSlides.length))

  if (opts.previousDeck) {
    const prevImagesByTitle = new Map<string, string>()
    for (const prev of opts.previousDeck.slides) {
      if (prev.imageDataUrl) {
        prevImagesByTitle.set(prev.title.trim(), prev.imageDataUrl)
      }
    }
    for (const sl of slides) {
      const reused = prevImagesByTitle.get(sl.title.trim())
      if (reused) sl.imageDataUrl = reused
    }
  }

  if (opts.autoIllustrate && opts.imageModel) {
    const candidates = slides
      .map((s, idx) => ({ slide: s, idx }))
      .filter((x) => !x.slide.imageDataUrl && x.slide.imagePrompt && (x.slide.layout === 'cover' || x.slide.layout === 'bullets'))
      .slice(0, 3)

    for (let i = 0; i < candidates.length; i++) {
      if (opts.signal?.aborted) break
      const { slide } = candidates[i]
      opts.onStatus?.(
        String(
          i18n.global.t('chatStudio.ppt.statusIllustrating', {
            current: i + 1,
            total: candidates.length
          })
        )
      )
      try {
        const imgs = await generateOrEditImage({
          apiKey: opts.apiKey,
          model: opts.imageModel,
          prompt: `${slide.imagePrompt}. Clean editorial presentation visual, no text, no watermark, high aesthetic quality.`,
          size: '1536x1024',
          quality: 'medium',
          signal: opts.signal
        })
        if (imgs[0]?.dataUrl) {
          slide.imageDataUrl = imgs[0].dataUrl
        }
      } catch {
        // 单张配图失败不中断整套 PPT 生成
      }
    }
  }

  return {
    title: String(parsed.title || slides[0]?.title || '演示文稿').trim(),
    subtitle: parsed.subtitle ? String(parsed.subtitle).trim() : slides[0]?.subtitle,
    theme: opts.theme,
    slides,
    createdAt: Date.now()
  }
}

export async function regenerateSinglePptSlide(opts: {
  apiKey: string
  model: string
  deck: PptDeck
  slideIndex: number
  instruction?: string
  signal?: AbortSignal
}): Promise<PptSlide> {
  const current = opts.deck.slides[opts.slideIndex]
  if (!current) throw new Error('未找到目标幻灯片')

  const { imageDataUrl: preservedImg, ...currentNoImg } = current
  const outlineSummary = opts.deck.slides.map((s, i) => `${i + 1}. [${s.layout}] ${s.title}`).join('\n')

  const systemPrompt = [
    '你是顶级 PPT 设计师。请仅重写指定的单页幻灯片，严格只输出该页的一个合法 JSON 对象（不要数组、不要 Markdown 围栏、不要多余说明）。',
    '字段定义：layout (cover|agenda|bullets|two-column|metrics|closing), title, subtitle, bullets[], leftTitle, leftBullets[], rightTitle, rightBullets[], metrics[{value,label,desc}], notes, imagePrompt。'
  ].join('\n')

  const userContent = [
    `整套 PPT 主题：《${opts.deck.title}》`,
    `全部页面大纲：\n${outlineSummary}`,
    `当前需要重写的第 ${opts.slideIndex + 1} 页原内容：\n${JSON.stringify(currentNoImg)}`,
    opts.instruction?.trim()
      ? `用户对本页的修改要求：${opts.instruction.trim()}`
      : '请优化这一页的表达密度、逻辑结构与视觉版式，让它更专业有力。'
  ].join('\n\n')

  let fullContent = ''
  await streamChatCompletion({
    apiKey: opts.apiKey,
    model: opts.model,
    systemPrompt,
    messages: [{ id: 'ppt-slide-regen', role: 'user', content: userContent, createdAt: Date.now() }],
    signal: opts.signal,
    onDelta: ({ content }) => {
      if (content) fullContent += content
    }
  })

  const parsed = extractJsonObject(fullContent)
  const slide = normalizeSlide(parsed, opts.slideIndex, opts.deck.slides.length)
  if (preservedImg && !opts.instruction?.includes('去图')) {
    slide.imageDataUrl = preservedImg
  }
  return slide
}

export async function illustrateSinglePptSlide(opts: {
  apiKey: string
  imageModel: string
  deckTitle: string
  slide: PptSlide
  signal?: AbortSignal
}): Promise<string> {
  const basePrompt =
    opts.slide.imagePrompt?.trim() ||
    `Editorial visual illustration representing "${opts.slide.title}" for a presentation about "${opts.deckTitle}"`
  const imgs = await generateOrEditImage({
    apiKey: opts.apiKey,
    model: opts.imageModel,
    prompt: `${basePrompt}. Clean modern editorial presentation visual, minimal composition, no text, no watermark, high aesthetic quality.`,
    size: '1536x1024',
    quality: 'medium',
    signal: opts.signal
  })
  if (!imgs[0]?.dataUrl) throw new Error('未生成配图')
  return imgs[0].dataUrl
}
