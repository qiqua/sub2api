/**
 * [INPUT]: 依赖 vitest、file-saver mock 与 ../markdown、../fileParser、../pptExport、../storage
 * [OUTPUT]: 验证在线对话工作台的 Markdown 渲染（代码保护、公式排版、XSS 净化、预览埋点）、会话导出与原生 .pptx 归档生成
 * [POS]: views/user/chat/__tests__ 的核心单元测试套件
 * [PROTOCOL]: Update this header on change, then check GEMINI.md
 */
import { describe, expect, it, vi } from 'vitest'
import { saveAs } from 'file-saver'
import { renderMarkdown } from '../markdown'
import { formatFileAttachmentsForPrompt, sessionToMarkdown } from '../fileParser'
import { exportDeckToPptx } from '../pptExport'
import { sortSessions } from '../storage'
import type { ChatSession, PptDeck } from '../types'

vi.mock('file-saver', () => ({
  saveAs: vi.fn()
}))

describe('Chat Studio core modules', () => {
  it('renders code syntax tokens, preserves $HOME inside backticks, formats math, and strips XSS', () => {
    const raw = [
      'Inline env `$HOME/bin` and formula $E = mc^2$ with Greek $\\alpha + \\beta$.',
      '',
      '```html',
      '<div class="demo">Hello</div>',
      '```',
      '',
      '<img src="x" onerror="alert(1)" />'
    ].join('\n')

    const html = renderMarkdown(raw)
    expect(html).toContain('$HOME/bin')
    expect(html).toContain('chat-math-inline')
    expect(html).toContain('α + β')
    expect(html).toContain('data-preview-code=')
    expect(html).toContain('data-preview-lang="html"')
    expect(html).not.toContain('onerror=')
  })

  it('sorts pinned sessions ahead of newer unpinned sessions', () => {
    const list: ChatSession[] = [
      { id: '1', title: 'Recent', mode: 'chat', keyId: 1, model: 'gpt-5.4', pinned: false, messages: [], updatedAt: 200 },
      { id: '2', title: 'Pinned Old', mode: 'chat', keyId: 1, model: 'gpt-5.4', pinned: true, messages: [], updatedAt: 100 }
    ]
    const sorted = sortSessions(list)
    expect(sorted.map((s) => s.id)).toEqual(['2', '1'])
  })

  it('formats attached documents and exports session transcript as Markdown', () => {
    const promptBlock = formatFileAttachmentsForPrompt([
      {
        id: 'att1',
        name: 'metrics.csv',
        mimeType: 'text/csv',
        dataUrl: '',
        kind: 'file',
        textContent: 'day,qps\n1,1200',
        sheetCount: 1
      }
    ])
    expect(promptBlock).toContain('<attached_file name="metrics.csv (1 个工作表)">')
    expect(promptBlock).toContain('day,qps')

    const md = sessionToMarkdown({
      id: 's1',
      title: 'Gateway Design',
      mode: 'chat',
      keyId: 1,
      model: 'gpt-5.4',
      messages: [
        { id: 'u1', role: 'user', content: 'How does IQ routing work?', createdAt: 1000 },
        { id: 'a1', role: 'assistant', content: 'Prioritizes verified accounts.', reasoning: 'Checking pool...', createdAt: 2000 }
      ],
      updatedAt: 2000
    })
    expect(md).toContain('# Gateway Design')
    expect(md).toContain('Prioritizes verified accounts.')
  })

  it('builds a valid OOXML .pptx ZIP archive with PK signature and embedded media', async () => {
    const saveMock = vi.mocked(saveAs)
    saveMock.mockClear()

    const deck: PptDeck = {
      title: 'Architecture Upgrade',
      subtitle: 'Q4 Review',
      theme: 'ocean',
      createdAt: Date.now(),
      slides: [
        {
          layout: 'cover',
          title: 'Architecture Upgrade',
          subtitle: 'Zero-dependency OOXML Export',
          imageDataUrl:
            'data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg=='
        },
        {
          layout: 'metrics',
          title: 'Core SLA',
          metrics: [{ value: '99.95%', label: 'Availability', desc: 'Multi-region' }],
          bullets: ['Sub-millisecond routing overhead']
        },
        {
          layout: 'closing',
          title: 'Thank You'
        }
      ]
    }

    await exportDeckToPptx(deck, 'midnight')
    expect(saveMock).toHaveBeenCalledTimes(1)
    const [blobArg, filenameArg] = saveMock.mock.calls[0]
    expect(String(filenameArg)).toBe('Architecture Upgrade.pptx')
    expect(blobArg).toBeInstanceOf(Blob)
    const blob = blobArg as Blob
    expect(blob.size).toBeGreaterThan(1000)
    expect(blob.type).toBe('application/vnd.openxmlformats-officedocument.presentationml.presentation')

    const buf = await new Promise<ArrayBuffer>((resolve, reject) => {
      const reader = new FileReader()
      reader.onload = () => resolve(reader.result as ArrayBuffer)
      reader.onerror = () => reject(reader.error)
      reader.readAsArrayBuffer(blob)
    })
    const bytes = new Uint8Array(buf)
    // 标准 ZIP Local File Header 魔数 PK\x03\x04
    expect(bytes[0]).toBe(0x50)
    expect(bytes[1]).toBe(0x4b)
    expect(bytes[2]).toBe(0x03)
    expect(bytes[3]).toBe(0x04)
  })
})
