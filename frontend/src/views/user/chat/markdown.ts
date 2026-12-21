/**
 * [INPUT]: 依赖已安装的 marked、dompurify 与 @/i18n
 * [OUTPUT]: 导出带 FNV-1a 内容哈希缓存的安全 Markdown 渲染器（含轻量代码语法着色、预净化 LaTeX 公式排版与 HTML/SVG 沙箱预览按钮）
 * [POS]: views/user/chat 的消息富文本渲染引擎，零额外第三方包依赖
 * [PROTOCOL]: Update this header on change, then check GEMINI.md
 */
import { Marked, type Tokens } from 'marked'
import DOMPurify from 'dompurify'
import { i18n } from '@/i18n'

const PREVIEWABLE_LANGS = new Set(['html', 'htm', 'svg', 'mermaid'])

function toWellFormedString(raw: string): string {
  const candidate = raw as string & { toWellFormed?: () => string }
  if (typeof candidate.toWellFormed === 'function') {
    return candidate.toWellFormed()
  }
  return raw.replace(/[\uD800-\uDBFF](?![\uDC00-\uDFFF])|(?<![\uD800-\uDBFF])[\uDC00-\uDFFF]/g, '\uFFFD')
}

function safeEncodeURIComponent(raw: string): string {
  try {
    return encodeURIComponent(toWellFormedString(raw))
  } catch {
    return ''
  }
}

function translateOrFallback(key: string, fallback: string): string {
  try {
    if (!i18n.global.te(key)) return fallback
    const val = i18n.global.t(key)
    return typeof val === 'string' && val !== key ? val : fallback
  } catch {
    return fallback
  }
}

function escapeHtml(raw: string): string {
  return raw
    .replace(/&/g, '&amp;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;')
    .replace(/"/g, '&quot;')
    .replace(/'/g, '&#39;')
}

// ============================================================================
// 零外部依赖轻量语法着色器（覆盖主流编程语言关键字、字符串、注释、数值与标签）
// ============================================================================

const CODE_TOKEN_RE =
  /(\/\/[^\n]*|#[^\n]*|\/\*[\s\S]*?\*\/|<!--[\s\S]*?-->)|("(?:\\.|[^"\\\n])*"|'(?:\\.|[^'\\\n])*'|`(?:\\.|[^`\\])*`)|\b(async|await|break|case|catch|class|const|continue|def|default|defer|delete|do|else|enum|export|extends|fallthrough|false|finally|fn|for|from|func|function|go|if|impl|import|in|interface|let|loop|match|mod|mut|new|nil|None|null|package|priv|pub|public|private|protected|return|select|self|static|struct|super|switch|then|throw|trait|true|True|False|try|type|typeof|undefined|use|var|void|where|while|yield|SELECT|FROM|WHERE|JOIN|LEFT|INNER|GROUP|ORDER|BY|INSERT|INTO|UPDATE|DELETE|CREATE|ALTER|TABLE|INDEX|AND|OR|NOT|NULL|AS|LIMIT)\b|\b(\d+(?:\.\d+)?)\b/g

function highlightCode(code: string, lang: string): string {
  const norm = lang.toLowerCase()
  if (norm === 'text' || norm === 'plaintext' || norm === 'mermaid') {
    return escapeHtml(code)
  }
  let result = ''
  let lastIndex = 0
  CODE_TOKEN_RE.lastIndex = 0
  let match: RegExpExecArray | null
  while ((match = CODE_TOKEN_RE.exec(code)) !== null) {
    if (match.index > lastIndex) {
      result += escapeHtml(code.slice(lastIndex, match.index))
    }
    const [full, comment, str, kw, num] = match
    if (comment) {
      result += `<span class="hljs-comment">${escapeHtml(full)}</span>`
    } else if (str) {
      result += `<span class="hljs-string">${escapeHtml(full)}</span>`
    } else if (kw) {
      result += `<span class="hljs-keyword">${escapeHtml(full)}</span>`
    } else if (num) {
      result += `<span class="hljs-number">${escapeHtml(full)}</span>`
    } else {
      result += escapeHtml(full)
    }
    lastIndex = match.index + full.length
  }
  if (lastIndex < code.length) {
    result += escapeHtml(code.slice(lastIndex))
  }
  return result
}

// ============================================================================
// Marked 自定义渲染器（代码块复制、HTML/SVG/Mermaid 沙箱预览埋点与外链安全化）
// ============================================================================

const renderer = {
  code(token: Tokens.Code): string {
    const rawLang = (token.lang || 'text').trim().split(/\s+/)[0] || 'text'
    const lang = rawLang.toLowerCase()
    const encoded = safeEncodeURIComponent(token.text)
    const highlighted = highlightCode(token.text, lang)
    const isPreviewable = PREVIEWABLE_LANGS.has(lang)
    const livePreviewLabel = escapeHtml(translateOrFallback('chatStudio.preview.title', 'Live Preview'))
    const copyLabel = escapeHtml(translateOrFallback('common.copy', 'Copy'))

    const previewBtn = isPreviewable
      ? `<button type="button" data-preview-code="${encoded}" data-preview-lang="${escapeHtml(lang)}" class="chat-preview-code-btn inline-flex items-center gap-1 rounded bg-primary-600/90 px-2.5 py-0.5 text-xs font-medium text-white transition hover:bg-primary-500">▶ ${livePreviewLabel}</button>`
      : ''

    return (
      `<div class="chat-code-block my-3 overflow-hidden rounded-xl border border-gray-200 bg-[#0d1117] text-gray-100 dark:border-dark-700">` +
      `<div class="flex items-center justify-between gap-2 border-b border-gray-800 bg-[#161b22] px-3.5 py-1.5 text-xs text-gray-400">` +
      `<span class="font-mono uppercase tracking-wide">${escapeHtml(rawLang)}</span>` +
      `<div class="flex items-center gap-1.5">` +
      previewBtn +
      `<button type="button" data-copy-code="${encoded}" class="chat-copy-code-btn inline-flex items-center gap-1 rounded px-2 py-0.5 text-xs text-gray-300 transition hover:bg-gray-800 hover:text-white">${copyLabel}</button>` +
      `</div>` +
      `</div>` +
      `<pre class="overflow-x-auto p-3.5 text-[13px] leading-relaxed"><code class="hljs font-mono">${highlighted}</code></pre>` +
      `</div>`
    )
  },
  link(token: Tokens.Link): string {
    const href = token.href || ''
    const safeHref =
      /^https?:\/\//i.test(href) || (href.startsWith('/') && !href.startsWith('//')) ? href : '#'
    const text = token.text || safeHref
    return `<a href="${escapeHtml(safeHref)}" target="_blank" rel="noopener noreferrer" class="text-primary-600 underline decoration-primary-400/50 underline-offset-2 hover:text-primary-700 dark:text-primary-400">${escapeHtml(text)}</a>`
  }
}

const md = new Marked({
  gfm: true,
  breaks: true,
  renderer
})

// ============================================================================
// 零依赖数学公式安全可读化排版（随机一次性令牌 + DOMPurify 前展开，彻底阻断属性突破注入）
// ============================================================================

const LATEX_SYMBOLS: Record<string, string> = {
  '\\alpha': 'α', '\\beta': 'β', '\\gamma': 'γ', '\\delta': 'δ', '\\epsilon': 'ε',
  '\\theta': 'θ', '\\lambda': 'λ', '\\mu': 'μ', '\\pi': 'π', '\\sigma': 'σ',
  '\\omega': 'ω', '\\Delta': 'Δ', '\\Sigma': 'Σ', '\\Omega': 'Ω', '\\infty': '∞',
  '\\sum': '∑', '\\prod': '∏', '\\int': '∫', '\\sqrt': '√', '\\approx': '≈',
  '\\neq': '≠', '\\leq': '≤', '\\geq': '≥', '\\le': '≤', '\\ge': '≥',
  '\\times': '×', '\\cdot': '·', '\\pm': '±', '\\rightarrow': '→', '\\to': '→',
  '\\Rightarrow': '⇒', '\\leftrightarrow': '↔', '\\in': '∈', '\\notin': '∉',
  '\\subset': '⊂', '\\subseteq': '⊆', '\\cup': '∪', '\\cap': '∩', '\\forall': '∀', '\\exists': '∃'
}

function looksLikePlainCurrency(expr: string): boolean {
  return /^\d[\d,]*(?:\.\d+)?\s+[^+\-*/=^_<>\\|()[\]{}]/.test(expr.trim())
}

let nonceSeq = 0
function makeRenderNonce(): string {
  nonceSeq = (nonceSeq + 1) >>> 0
  if (typeof crypto !== 'undefined' && typeof crypto.getRandomValues === 'function') {
    const buf = new Uint32Array(2)
    crypto.getRandomValues(buf)
    return `${buf[0].toString(36)}${buf[1].toString(36)}${nonceSeq.toString(36)}`
  }
  return `${Math.random().toString(36).slice(2)}${Date.now().toString(36)}${nonceSeq.toString(36)}`
}

function formatMathSafe(expr: string, displayMode: boolean): string {
  let formatted = expr.trim()
  formatted = formatted.replace(/\\frac\{([^{}]+)\}\{([^{}]+)\}/g, '($1)/($2)')
  formatted = formatted.replace(/\\sqrt\{([^{}]+)\}/g, '√($1)')
  for (const [cmd, sym] of Object.entries(LATEX_SYMBOLS)) {
    formatted = formatted.split(cmd).join(sym)
  }
  const safe = escapeHtml(formatted)
  return displayMode
    ? `<div class="chat-math-block my-3 overflow-x-auto rounded-lg bg-gray-50 px-4 py-2.5 text-center font-serif text-[15px] italic text-gray-800 dark:bg-dark-800/80 dark:text-dark-100">${safe}</div>`
    : `<span class="chat-math-inline rounded bg-gray-100/80 px-1.5 py-0.5 font-serif italic text-gray-800 dark:bg-dark-800 dark:text-dark-100">${safe}</span>`
}

function preprocessMath(source: string): { processed: string; mathMap: Map<string, string> } {
  const nonce = makeRenderNonce()
  const codePlaceholders = new Map<string, string>()
  let codeIdx = 0

  let work = source.replace(/(```[\s\S]*?```|~~~[\s\S]*?~~~|`[^`\n]+`)/g, (m) => {
    const token = `CHATCODEHOLD${nonce}N${codeIdx++}END`
    codePlaceholders.set(token, m)
    return token
  })

  const mathMap = new Map<string, string>()
  let mathIdx = 0
  const stashMath = (expr: string, displayMode: boolean): string => {
    const token = `CHATMATHTOKEN${nonce}N${mathIdx++}END`
    mathMap.set(token, formatMathSafe(expr, displayMode))
    return displayMode ? `\n\n${token}\n\n` : token
  }

  work = work.replace(/\$\$([\s\S]+?)\$\$/g, (_, expr: string) => stashMath(expr, true))
  work = work.replace(/\\\[([\s\S]+?)\\\]/g, (_, expr: string) => stashMath(expr, true))
  work = work.replace(/\\\(([^)\n]+?(?:\)[^)\n]*?)*?)\\\)/g, (_, expr: string) => stashMath(expr, false))
  work = work.replace(/(?<![\\$\w])\$(?!\s)([^$\n]+?)(?<!\s)\$(?![\w$])/g, (full, expr: string) => {
    if (looksLikePlainCurrency(expr)) return full
    return stashMath(expr, false)
  })

  for (const [token, original] of codePlaceholders) {
    work = work.split(token).join(original)
  }

  return { processed: work, mathMap }
}

export function renderMarkdown(source: string): string {
  if (!source) return ''
  const hasMathHint = source.includes('$') || source.includes('\\(') || source.includes('\\[')
  let work = source
  let mathMap: Map<string, string> | null = null

  if (hasMathHint) {
    const res = preprocessMath(source)
    work = res.processed
    mathMap = res.mathMap
  }

  let rawHtml = md.parse(work) as string
  if (mathMap && mathMap.size > 0) {
    for (const [token, mathHtml] of mathMap) {
      rawHtml = rawHtml.split(token).join(mathHtml)
    }
  }

  return DOMPurify.sanitize(rawHtml, {
    ADD_ATTR: ['target', 'rel', 'data-copy-code', 'data-preview-code', 'data-preview-lang']
  })
}

function fnv1a32(str: string): string {
  let hash = 0x811c9dc5
  for (let i = 0; i < str.length; i++) {
    hash ^= str.charCodeAt(i)
    hash = Math.imul(hash, 0x01000193)
  }
  return (hash >>> 0).toString(36)
}

const RENDER_CACHE_MAX = 300
const renderCache = new Map<string, string>()

export function renderMarkdownCached(cacheId: string, source: string): string {
  if (!source) return ''
  const loc = String(i18n.global.locale.value || 'zh')
  const key = `${loc}:${cacheId}:${source.length}:${fnv1a32(source)}`
  const hit = renderCache.get(key)
  if (hit !== undefined) return hit
  const html = renderMarkdown(source)
  renderCache.set(key, html)
  if (renderCache.size > RENDER_CACHE_MAX) {
    const firstKey = renderCache.keys().next().value
    if (firstKey !== undefined) renderCache.delete(firstKey)
  }
  return html
}
