/**
 * [INPUT]: 依赖已安装的 xlsx 与浏览器原生 FileReader / DecompressionStream API
 * [OUTPUT]: 导出本地多模态附件解析器（图片、Excel .xlsx/.xls、Word .docx、PPT .pptx、PDF 文本流与代码文本）及会话 Markdown 导出
 * [POS]: views/user/chat 的浏览器端附件解析层，零额外 npm 包依赖
 * [PROTOCOL]: Update this header on change, then check GEMINI.md
 */
import * as XLSX from 'xlsx'
import type { ChatAttachment, ChatSession } from './types'

export const ACCEPTED_FILE_EXTENSIONS = [
  'image/*',
  '.pdf',
  '.docx',
  '.pptx',
  '.xlsx',
  '.xls',
  '.csv',
  '.txt',
  '.md',
  '.markdown',
  '.json',
  '.yaml',
  '.yml',
  '.xml',
  '.html',
  '.htm',
  '.svg',
  '.css',
  '.scss',
  '.js',
  '.mjs',
  '.cjs',
  '.ts',
  '.tsx',
  '.jsx',
  '.vue',
  '.py',
  '.go',
  '.rs',
  '.java',
  '.kt',
  '.swift',
  '.c',
  '.cpp',
  '.h',
  '.hpp',
  '.cs',
  '.php',
  '.rb',
  '.sh',
  '.zsh',
  '.sql',
  '.toml',
  '.ini',
  '.conf',
  '.env',
  '.log'
].join(',')

const MAX_TEXT_CHARS = 60_000

const TEXT_EXTENSIONS = new Set([
  'txt', 'md', 'markdown', 'csv', 'json', 'yaml', 'yml', 'xml',
  'html', 'htm', 'svg', 'css', 'scss', 'less',
  'js', 'mjs', 'cjs', 'ts', 'tsx', 'jsx', 'vue',
  'py', 'go', 'rs', 'java', 'kt', 'swift', 'c', 'cpp', 'h', 'hpp',
  'cs', 'php', 'rb', 'sh', 'bash', 'zsh', 'sql',
  'toml', 'ini', 'conf', 'cfg', 'env', 'log', 'dockerfile'
])

function getExt(name: string): string {
  const idx = name.lastIndexOf('.')
  if (idx < 0) return ''
  return name.slice(idx + 1).toLowerCase()
}

function clampText(raw: string): { text: string; truncated: boolean } {
  const cleaned = raw.replace(/\r\n/g, '\n').trim()
  if (cleaned.length <= MAX_TEXT_CHARS) {
    return { text: cleaned, truncated: false }
  }
  return {
    text: cleaned.slice(0, MAX_TEXT_CHARS) + `\n\n[... 内容过长，已自动截取前 ${MAX_TEXT_CHARS.toLocaleString()} 字符 ...]`,
    truncated: true
  }
}

export function formatFileSize(bytes?: number): string {
  if (!bytes || bytes <= 0) return ''
  if (bytes < 1024) return `${bytes} B`
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`
  return `${(bytes / (1024 * 1024)).toFixed(1)} MB`
}

function readAsDataUrl(file: File): Promise<string> {
  return new Promise((resolve, reject) => {
    const reader = new FileReader()
    reader.onload = () => resolve(String(reader.result || ''))
    reader.onerror = () => reject(new Error(`无法读取文件：${file.name}`))
    reader.readAsDataURL(file)
  })
}

// ============================================================================
// 原生 OOXML (.docx / .pptx) ZIP 解压与 XML 文本提取（基于浏览器 DecompressionStream）
// ============================================================================

async function inflateRawBytes(compressed: Uint8Array): Promise<Uint8Array> {
  if (typeof DecompressionStream === 'undefined') {
    throw new Error('当前浏览器环境不支持原生 ZIP 解压')
  }
  const ds = new DecompressionStream('deflate-raw')
  const writer = ds.writable.getWriter()
  void writer.write(compressed as unknown as BufferSource)
  void writer.close()
  const reader = ds.readable.getReader()
  const chunks: Uint8Array[] = []
  let total = 0
  while (true) {
    const { done, value } = await reader.read()
    if (done) break
    if (value) {
      chunks.push(value)
      total += value.byteLength
    }
  }
  const out = new Uint8Array(total)
  let offset = 0
  for (const c of chunks) {
    out.set(c, offset)
    offset += c.byteLength
  }
  return out
}

async function readZipEntriesText(buffer: ArrayBuffer, matchPath: (name: string) => boolean): Promise<Map<string, string>> {
  const bytes = new Uint8Array(buffer)
  const view = new DataView(buffer)
  const decoder = new TextDecoder('utf-8')
  const out = new Map<string, string>()

  // 从尾部定位 End of Central Directory (0x06054b50)
  let eocdOffset = -1
  const minPos = Math.max(0, bytes.length - 65557)
  for (let i = bytes.length - 22; i >= minPos; i--) {
    if (view.getUint32(i, true) === 0x06054b50) {
      eocdOffset = i
      break
    }
  }
  if (eocdOffset < 0) return out

  const cdCount = view.getUint16(eocdOffset + 10, true)
  let ptr = view.getUint32(eocdOffset + 16, true)

  for (let idx = 0; idx < cdCount && ptr + 46 <= bytes.length; idx++) {
    if (view.getUint32(ptr, true) !== 0x02014b50) break
    const method = view.getUint16(ptr + 10, true)
    const compSize = view.getUint32(ptr + 20, true)
    const nameLen = view.getUint16(ptr + 28, true)
    const extraLen = view.getUint16(ptr + 30, true)
    const commentLen = view.getUint16(ptr + 32, true)
    const localHeaderOffset = view.getUint32(ptr + 42, true)
    const entryName = decoder.decode(bytes.subarray(ptr + 46, ptr + 46 + nameLen))
    ptr += 46 + nameLen + extraLen + commentLen

    if (!matchPath(entryName) || localHeaderOffset + 30 > bytes.length) continue
    if (view.getUint32(localHeaderOffset, true) !== 0x04034b50) continue
    const localNameLen = view.getUint16(localHeaderOffset + 26, true)
    const localExtraLen = view.getUint16(localHeaderOffset + 28, true)
    const dataStart = localHeaderOffset + 30 + localNameLen + localExtraLen
    const rawSlice = bytes.subarray(dataStart, dataStart + compSize)

    if (method === 0) {
      out.set(entryName, decoder.decode(rawSlice))
    } else if (method === 8) {
      const inflated = await inflateRawBytes(rawSlice)
      out.set(entryName, decoder.decode(inflated))
    }
  }
  return out
}

function decodeXmlEntities(raw: string): string {
  return raw
    .replace(/&lt;/g, '<')
    .replace(/&gt;/g, '>')
    .replace(/&quot;/g, '"')
    .replace(/&apos;/g, "'")
    .replace(/&amp;/g, '&')
}

async function parseDocxFile(file: File): Promise<{ text: string; truncated: boolean }> {
  const entries = await readZipEntriesText(await file.arrayBuffer(), (name) => name === 'word/document.xml')
  const xml = entries.get('word/document.xml') || ''
  if (!xml) {
    throw new Error(`未能从 ${file.name} 提取正文内容`)
  }
  const paragraphs = xml
    .split(/<\/w:p>/i)
    .map((p) => {
      const runs = Array.from(p.matchAll(/<w:t(?:\s[^>]*)?>([\s\S]*?)<\/w:t>/gi)).map((m) => decodeXmlEntities(m[1]))
      return runs.join('').trim()
    })
    .filter(Boolean)
  return clampText(paragraphs.join('\n'))
}

async function parsePptxFile(file: File): Promise<{ text: string; pageCount: number; truncated: boolean }> {
  const entries = await readZipEntriesText(await file.arrayBuffer(), (name) => /^ppt\/slides\/slide\d+\.xml$/i.test(name))
  const sortedKeys = Array.from(entries.keys()).sort((a, b) => {
    const na = Number(a.match(/slide(\d+)\.xml/i)?.[1] || 0)
    const nb = Number(b.match(/slide(\d+)\.xml/i)?.[1] || 0)
    return na - nb
  })
  const slidesText = sortedKeys.map((key, idx) => {
    const xml = entries.get(key) || ''
    const texts = Array.from(xml.matchAll(/<a:t>([\s\S]*?)<\/a:t>/gi))
      .map((m) => decodeXmlEntities(m[1]).trim())
      .filter(Boolean)
    return `[第 ${idx + 1} 页]\n${texts.join('\n')}`
  })
  const clamped = clampText(slidesText.join('\n\n'))
  return { ...clamped, pageCount: sortedKeys.length }
}

// ============================================================================
// Excel (.xlsx / .xls) 与轻量 PDF 文本流提取
// ============================================================================

async function parseExcelFile(file: File): Promise<{ text: string; sheetCount: number; truncated: boolean }> {
  const workbook = XLSX.read(await file.arrayBuffer(), { type: 'array' })
  const sheetNames = workbook.SheetNames || []
  const sections: string[] = []
  for (const name of sheetNames.slice(0, 12)) {
    const sheet = workbook.Sheets[name]
    if (!sheet) continue
    const csv = XLSX.utils.sheet_to_csv(sheet, { blankrows: false }).trim()
    if (csv) {
      sections.push(`### 工作表：${name}\n${csv}`)
    }
  }
  const clamped = clampText(sections.join('\n\n'))
  return { ...clamped, sheetCount: sheetNames.length }
}

async function parsePdfFile(file: File): Promise<{ text: string; pageCount: number; truncated: boolean }> {
  const buffer = await file.arrayBuffer()
  const latin = new TextDecoder('latin1').decode(new Uint8Array(buffer))
  const pageMatches = latin.match(/\/Type\s*\/Page\b/g)
  const pageCount = pageMatches ? pageMatches.length : 1

  const chunks: string[] = []
  for (const m of latin.matchAll(/\(([^()\\]*(?:\\.[^()\\]*)*)\)\s*Tj/g)) {
    const cleaned = m[1].replace(/\\([()\\])/g, '$1').trim()
    if (cleaned && /[\x20-\x7E\u4e00-\u9fa5]/.test(cleaned)) {
      chunks.push(cleaned)
    }
  }
  const merged = chunks.join(' ').replace(/\s+/g, ' ').trim()
  if (!merged) {
    return {
      text: `[PDF 文件：${file.name}（约 ${pageCount} 页）。该 PDF 为扫描件或压缩字体流，建议截图拖入开启多模态视觉识图。]`,
      pageCount,
      truncated: false
    }
  }
  const clamped = clampText(merged)
  return { ...clamped, pageCount }
}

export async function parseAttachmentFile(
  file: File,
  idFactory: (prefix?: string) => string
): Promise<ChatAttachment> {
  const ext = getExt(file.name)

  if (file.type.startsWith('image/')) {
    const dataUrl = await readAsDataUrl(file)
    return {
      id: idFactory('img'),
      name: file.name,
      mimeType: file.type || 'image/png',
      dataUrl,
      kind: 'image',
      sizeBytes: file.size
    }
  }

  if (ext === 'pdf' || file.type === 'application/pdf') {
    const parsed = await parsePdfFile(file)
    return {
      id: idFactory('att'),
      name: file.name,
      mimeType: 'application/pdf',
      dataUrl: '',
      kind: 'file',
      textContent: parsed.text,
      sizeBytes: file.size,
      pageCount: parsed.pageCount,
      truncated: parsed.truncated
    }
  }

  if (ext === 'docx' || file.type === 'application/vnd.openxmlformats-officedocument.wordprocessingml.document') {
    const parsed = await parseDocxFile(file)
    return {
      id: idFactory('att'),
      name: file.name,
      mimeType: 'application/vnd.openxmlformats-officedocument.wordprocessingml.document',
      dataUrl: '',
      kind: 'file',
      textContent: parsed.text,
      sizeBytes: file.size,
      truncated: parsed.truncated
    }
  }

  if (ext === 'pptx' || file.type === 'application/vnd.openxmlformats-officedocument.presentationml.presentation') {
    const parsed = await parsePptxFile(file)
    return {
      id: idFactory('att'),
      name: file.name,
      mimeType: 'application/vnd.openxmlformats-officedocument.presentationml.presentation',
      dataUrl: '',
      kind: 'file',
      textContent: parsed.text,
      sizeBytes: file.size,
      pageCount: parsed.pageCount,
      truncated: parsed.truncated
    }
  }

  if (ext === 'xlsx' || ext === 'xls' || file.type.includes('spreadsheet') || file.type.includes('excel')) {
    const parsed = await parseExcelFile(file)
    return {
      id: idFactory('att'),
      name: file.name,
      mimeType: file.type || 'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet',
      dataUrl: '',
      kind: 'file',
      textContent: parsed.text,
      sizeBytes: file.size,
      sheetCount: parsed.sheetCount,
      truncated: parsed.truncated
    }
  }

  if (file.type.startsWith('text/') || TEXT_EXTENSIONS.has(ext) || file.type === 'application/json') {
    const raw = await file.text()
    const clamped = clampText(raw)
    return {
      id: idFactory('att'),
      name: file.name,
      mimeType: file.type || 'text/plain',
      dataUrl: '',
      kind: 'file',
      textContent: clamped.text,
      sizeBytes: file.size,
      truncated: clamped.truncated
    }
  }

  throw new Error(`暂不支持该文件格式：${file.name}（支持图片、Word .docx、PPT .pptx、Excel .xlsx/.xls、PDF、CSV、Markdown 及代码文件）`)
}

export function isImageAttachment(att: ChatAttachment): boolean {
  if (att.kind) return att.kind === 'image'
  return Boolean(att.dataUrl && att.mimeType.startsWith('image/'))
}

export function formatFileAttachmentsForPrompt(attachments?: ChatAttachment[]): string {
  if (!attachments?.length) return ''
  const docs = attachments.filter((a) => !isImageAttachment(a) && a.textContent)
  if (!docs.length) return ''
  return docs
    .map((d) => {
      const meta: string[] = []
      if (d.pageCount) meta.push(`${d.pageCount} 页`)
      if (d.sheetCount) meta.push(`${d.sheetCount} 个工作表`)
      if (d.truncated) meta.push('已截取前段')
      const header = meta.length ? `${d.name} (${meta.join(', ')})` : d.name
      return `<attached_file name="${header}">\n${d.textContent}\n</attached_file>`
    })
    .join('\n\n')
}

export function sessionToMarkdown(session: ChatSession): string {
  const lines: string[] = [
    `# ${session.title || '对话记录'}`,
    '',
    `- 导出时间：${new Date().toLocaleString()}`,
    `- 模式：${session.mode}`,
    `- 模型：${session.model || '-'}`,
    '',
    '---',
    ''
  ]

  for (const msg of session.messages) {
    const roleTitle = msg.role === 'user' ? '## 用户' : `## 助手${msg.model ? ` (${msg.model})` : ''}`
    lines.push(roleTitle, '')

    if (msg.attachments?.length) {
      lines.push(`> 附件：${msg.attachments.map((a) => a.name).join('、')}`, '')
    }
    if (msg.reasoning) {
      lines.push('<details><summary>思考过程</summary>', '', msg.reasoning, '', '</details>', '')
    }
    if (msg.content) {
      lines.push(msg.content, '')
    }
    if (msg.pptDeck) {
      lines.push(`### PPT：${msg.pptDeck.title}（${msg.pptDeck.slides.length} 页）`, '')
      msg.pptDeck.slides.forEach((s, idx) => {
        lines.push(`#### 第 ${idx + 1} 页 · ${s.title}`)
        if (s.subtitle) lines.push(`*${s.subtitle}*`)
        for (const b of s.bullets || []) {
          lines.push(`- ${b}`)
        }
        if (s.leftBullets?.length || s.rightBullets?.length) {
          if (s.leftTitle) lines.push(`**${s.leftTitle}**`)
          for (const b of s.leftBullets || []) lines.push(`- ${b}`)
          if (s.rightTitle) lines.push(`**${s.rightTitle}**`)
          for (const b of s.rightBullets || []) lines.push(`- ${b}`)
        }
        for (const m of s.metrics || []) {
          lines.push(`- **${m.value}** ${m.label}${m.desc ? `：${m.desc}` : ''}`)
        }
        if (s.notes) lines.push(`> 备注：${s.notes}`)
        lines.push('')
      })
    }
    if (msg.generatedImages?.length) {
      lines.push(`> 已生成 ${msg.generatedImages.length} 张图片（${msg.generatedImages.map((i) => `${i.model} ${i.size}`).join(', ')}）`, '')
    }
    lines.push('---', '')
  }

  return lines.join('\n')
}
