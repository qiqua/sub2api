import { describe, expect, it, vi } from 'vitest'
import { renderMarkdown, renderMarkdownCached } from '../markdown'
import { streamChatCompletion } from '../api'
import { exportDeckToPptx } from '../pptExport'
import type { PptDeck } from '../types'

const savedBlobs: Array<{ blob: Blob; filename: string }> = []
vi.mock('file-saver', () => ({
  saveAs: (blob: Blob, filename: string) => {
    savedBlobs.push({ blob, filename })
  }
}))

describe('AI Studio Markdown & Math Security', () => {
  it('blocks post-DOMPurify attribute breakout via math placeholder spoofing', () => {
    const malicious = `[click](https://example.com/CHATMATHTOKEN0END) and $x + y = z$`
    const html = renderMarkdown(malicious)
    expect(html).toContain('class="chat-math-inline')
    expect(html).toContain('href="https://example.com/CHATMATHTOKEN0END"')
    expect(html).not.toMatch(/href="https:\/\/example\.com\/<span/i)
  })

  it('rejects protocol-relative external links while allowing root-relative paths', () => {
    const protocolRel = renderMarkdown('[bad](//evil.example/payload)')
    const rootRel = renderMarkdown('[ok](/docs/guide)')
    expect(protocolRel).toContain('href="#"')
    expect(rootRel).toContain('href="/docs/guide"')
  })

  it('handles lone UTF-16 surrogates inside fenced code blocks without throwing URIError', () => {
    const brokenSurrogate = '```js\nconst s = "' + '\uD800' + '";\n```'
    expect(() => renderMarkdown(brokenSurrogate)).not.toThrow()
    const html = renderMarkdown(brokenSurrogate)
    expect(html).toContain('chat-code-block')
  })

  it('invalidates cached markdown when middle characters change with identical length and suffix', () => {
    const tail = '_0123456789abcdef0123456789abcdef'
    const first = renderMarkdownCached('msg-1', `Alpha_${tail}`)
    const second = renderMarkdownCached('msg-1', `Bravo_${tail}`)
    expect(first).toContain('Alpha_')
    expect(second).toContain('Bravo_')
    expect(first).not.toBe(second)
  })
})

describe('AI Studio SSE Stream Error Propagation', () => {
  it('surfaces mid-stream JSON error events instead of resolving empty output', async () => {
    const encoder = new TextEncoder()
    const stream = new ReadableStream<Uint8Array>({
      start(controller) {
        controller.enqueue(
          encoder.encode('data: {"error":{"message":"upstream_rate_limit_exceeded"}}\n\n')
        )
        controller.close()
      }
    })
    const fetchSpy = vi.spyOn(globalThis, 'fetch').mockResolvedValueOnce(
      new Response(stream, {
        status: 200,
        headers: { 'Content-Type': 'text/event-stream' }
      })
    )

    await expect(
      streamChatCompletion({
        apiKey: 'sk-test',
        model: 'gpt-5.4',
        messages: [{ id: 'u1', role: 'user', content: 'hi', createdAt: 1 }],
        onDelta: () => {}
      })
    ).rejects.toThrow('upstream_rate_limit_exceeded')

    fetchSpy.mockRestore()
  })
})

describe('AI Studio OOXML .pptx Export', () => {
  it('strips XML 1.0 illegal control characters and embeds speaker notes slides', async () => {
    savedBlobs.length = 0
    const deck: PptDeck = {
      title: 'Architecture\x0BReview',
      subtitle: 'Q4\x0CReport',
      theme: 'ocean',
      createdAt: Date.now(),
      slides: [
        {
          layout: 'bullets',
          title: 'Slide\x01Title',
          subtitle: 'Sub\x0CDeck',
          bullets: ['Point A\x07'],
          notes: 'Speaker note line 1\nSpeaker note line 2'
        }
      ]
    }
    await exportDeckToPptx(deck)
    expect(savedBlobs).toHaveLength(1)
    const rawZipBytes = await new Promise<Uint8Array>((resolve, reject) => {
      const reader = new FileReader()
      reader.onload = () => resolve(new Uint8Array(reader.result as ArrayBuffer))
      reader.onerror = () => reject(reader.error)
      reader.readAsArrayBuffer(savedBlobs[0].blob)
    })
    const rawZipText = new TextDecoder('utf-8', { fatal: false }).decode(rawZipBytes)
    expect(rawZipText).toContain('ppt/notesSlides/notesSlide1.xml')
    expect(rawZipText).toContain('ppt/notesMasters/notesMaster1.xml')
    expect(rawZipText).toContain('Speaker note line 1')
    expect(rawZipText).toContain('<a:t>SlideTitle</a:t>')
    expect(rawZipText).toContain('<a:t>SubDeck</a:t>')
    expect(rawZipText).toContain('Point A</a:t>')
  })
})
