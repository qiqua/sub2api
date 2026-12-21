/**
 * [INPUT]: 依赖 ./types 的 PptDeck、PptSlide、PPT_THEMES 与已安装的 file-saver
 * [OUTPUT]: 导出零第三方库依赖的标准 OOXML (.pptx) 归档生成器（exportDeckToPptx）
 * [POS]: views/user/chat 的演示文稿文件导出引擎，兼容 PowerPoint / WPS / Keynote / Google Slides
 * [PROTOCOL]: Update this header on change, then check GEMINI.md
 */
import { saveAs } from 'file-saver'
import { PPT_THEMES, type PptDeck, type PptSlide, type PptThemeId, type PptThemeSpec } from './types'

const EMU_PER_INCH = 914400
const SLIDE_W = Math.round(13.333 * EMU_PER_INCH) // 12191695 (16:9 Wide)
const SLIDE_H = Math.round(7.5 * EMU_PER_INCH) // 6858000

function hex(c: string): string {
  return c.replace(/^#/, '').toUpperCase()
}

function stripInvalidXmlChars(raw: string): string {
  let out = ''
  for (let i = 0; i < raw.length; i++) {
    const code = raw.charCodeAt(i)
    if (code === 0x09 || code === 0x0a || code === 0x0d || code >= 0x20) {
      out += raw[i]
    }
  }
  return out
}

function xmlEsc(raw: string): string {
  return stripInvalidXmlChars(raw || '')
    .replace(/&/g, '&amp;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;')
    .replace(/"/g, '&quot;')
    .replace(/'/g, '&apos;')
}

function emu(inches: number): number {
  return Math.round(inches * EMU_PER_INCH)
}

function sanitizeFilename(name: string): string {
  return (name || 'presentation').replace(/[\\/:*?"<>|]/g, '_').slice(0, 60)
}

// ============================================================================
// 零依赖标准 ZIP 归档打包器（CRC32 + STORED 模式，完美契合 OOXML 容器规范）
// ============================================================================

const CRC_TABLE = (() => {
  const table = new Uint32Array(256)
  for (let n = 0; n < 256; n++) {
    let c = n
    for (let k = 0; k < 8; k++) {
      c = c & 1 ? 0xedb88320 ^ (c >>> 1) : c >>> 1
    }
    table[n] = c >>> 0
  }
  return table
})()

function crc32(bytes: Uint8Array): number {
  let crc = 0xffffffff
  for (let i = 0; i < bytes.length; i++) {
    crc = CRC_TABLE[(crc ^ bytes[i]) & 0xff] ^ (crc >>> 8)
  }
  return (crc ^ 0xffffffff) >>> 0
}

interface ZipEntry {
  name: string
  data: Uint8Array
}

function buildStoredZip(entries: ZipEntry[]): Blob {
  const encoder = new TextEncoder()
  const localChunks: Uint8Array[] = []
  const centralChunks: Uint8Array[] = []
  let offset = 0

  for (const entry of entries) {
    const nameBytes = encoder.encode(entry.name)
    const data = entry.data
    const sum = crc32(data)

    const localHeader = new Uint8Array(30 + nameBytes.length)
    const lv = new DataView(localHeader.buffer)
    lv.setUint32(0, 0x04034b50, true)
    lv.setUint16(4, 20, true)
    lv.setUint16(6, 0x0800, true) // UTF-8 文件名标志
    lv.setUint16(8, 0, true) // STORED
    lv.setUint32(14, sum, true)
    lv.setUint32(18, data.length, true)
    lv.setUint32(22, data.length, true)
    lv.setUint16(26, nameBytes.length, true)
    localHeader.set(nameBytes, 30)

    localChunks.push(localHeader, data)

    const centralHeader = new Uint8Array(46 + nameBytes.length)
    const cv = new DataView(centralHeader.buffer)
    cv.setUint32(0, 0x02014b50, true)
    cv.setUint16(4, 20, true)
    cv.setUint16(6, 20, true)
    cv.setUint16(8, 0x0800, true)
    cv.setUint16(10, 0, true)
    cv.setUint32(16, sum, true)
    cv.setUint32(20, data.length, true)
    cv.setUint32(24, data.length, true)
    cv.setUint16(28, nameBytes.length, true)
    cv.setUint32(42, offset, true)
    centralHeader.set(nameBytes, 46)
    centralChunks.push(centralHeader)

    offset += localHeader.length + data.length
  }

  const centralSize = centralChunks.reduce((acc, c) => acc + c.length, 0)
  const eocd = new Uint8Array(22)
  const ev = new DataView(eocd.buffer)
  ev.setUint32(0, 0x06054b50, true)
  ev.setUint16(8, entries.length, true)
  ev.setUint16(10, entries.length, true)
  ev.setUint32(12, centralSize, true)
  ev.setUint32(16, offset, true)

  return new Blob([...localChunks, ...centralChunks, eocd] as BlobPart[], {
    type: 'application/vnd.openxmlformats-officedocument.presentationml.presentation'
  })
}

// ============================================================================
// OOXML 形状与文本框构建基元
// ============================================================================

function rectShapeXml(id: number, x: number, y: number, w: number, h: number, fillHex: string, borderHex?: string): string {
  const ln = borderHex
    ? `<a:ln w="12700"><a:solidFill><a:srgbClr val="${hex(borderHex)}"/></a:solidFill></a:ln>`
    : `<a:ln><a:noFill/></a:ln>`
  return `<p:sp><p:nvSpPr><p:cNvPr id="${id}" name="Rect ${id}"/><p:cNvSpPr/><p:nvPr/></p:nvSpPr><p:spPr><a:xfrm><a:off x="${emu(x)}" y="${emu(y)}"/><a:ext cx="${emu(w)}" cy="${emu(h)}"/></a:xfrm><a:prstGeom prst="rect"><a:avLst/></a:prstGeom><a:solidFill><a:srgbClr val="${hex(fillHex)}"/></a:solidFill>${ln}</p:spPr></p:sp>`
}

function textBoxXml(opts: {
  id: number
  x: number
  y: number
  w: number
  h: number
  lines: string[]
  fontSizePt: number
  colorHex: string
  bold?: boolean
  align?: 'l' | 'ctr' | 'r'
  bullet?: boolean
}): string {
  const sz = Math.round(opts.fontSizePt * 100)
  const algn = opts.align || 'l'
  const bAttr = opts.bold ? ' b="1"' : ''
  const paras = opts.lines
    .map((line) => {
      const prefix = opts.bullet ? '• ' : ''
      return `<a:p><a:pPr algn="${algn}"/><a:r><a:rPr lang="zh-CN" altLang="en-US" sz="${sz}"${bAttr} dirty="0"><a:solidFill><a:srgbClr val="${hex(opts.colorHex)}"/></a:solidFill><a:latin typeface="Microsoft YaHei"/><a:ea typeface="Microsoft YaHei"/></a:rPr><a:t>${xmlEsc(prefix + line)}</a:t></a:r></a:p>`
    })
    .join('')
  return `<p:sp><p:nvSpPr><p:cNvPr id="${opts.id}" name="Text ${opts.id}"/><p:cNvSpPr txBox="1"/><p:nvPr/></p:nvSpPr><p:spPr><a:xfrm><a:off x="${emu(opts.x)}" y="${emu(opts.y)}"/><a:ext cx="${emu(opts.w)}" cy="${emu(opts.h)}"/></a:xfrm><a:prstGeom prst="rect"><a:avLst/></a:prstGeom><a:noFill/></p:spPr><p:txBody><a:bodyPr wrap="square" rtlCol="0"/><a:lstStyle/>${paras}</p:txBody></p:sp>`
}

function pictureXml(id: number, rId: string, x: number, y: number, w: number, h: number): string {
  return `<p:pic><p:nvPicPr><p:cNvPr id="${id}" name="Picture ${id}"/><p:cNvPicPr><a:picLocks noChangeAspect="1"/></p:cNvPicPr><p:nvPr/></p:nvPicPr><p:blipFill><a:blip r:embed="${rId}"/><a:stretch><a:fillRect/></a:stretch></p:blipFill><p:spPr><a:xfrm><a:off x="${emu(x)}" y="${emu(y)}"/><a:ext cx="${emu(w)}" cy="${emu(h)}"/></a:xfrm><a:prstGeom prst="rect"><a:avLst/></a:prstGeom></p:spPr></p:pic>`
}

function parseDataUrlBytes(dataUrl: string): { ext: 'png' | 'jpeg'; bytes: Uint8Array } | null {
  const match = /^data:image\/(png|jpeg|jpg);base64,(.+)$/i.exec(dataUrl || '')
  if (!match) return null
  const ext = match[1].toLowerCase() === 'png' ? 'png' : 'jpeg'
  const bin = atob(match[2])
  const bytes = new Uint8Array(bin.length)
  for (let i = 0; i < bin.length; i++) bytes[i] = bin.charCodeAt(i)
  return { ext, bytes }
}

function buildSlideXml(slide: PptSlide, deck: PptDeck, idx: number, total: number, theme: PptThemeSpec, imgRelId?: string): string {
  const isCoverOrClosing = slide.layout === 'cover' || slide.layout === 'closing'
  const bgHex = hex(isCoverOrClosing ? theme.coverBg : theme.bg)
  const shapes: string[] = []
  let shapeId = 2

  if (slide.layout === 'cover') {
    shapes.push(rectShapeXml(shapeId++, 0.7, 1.5, 0.12, 3.6, theme.accent))
    const textW = imgRelId ? 6.8 : 11.4
    shapes.push(textBoxXml({ id: shapeId++, x: 1.05, y: 1.75, w: textW, h: 1.8, lines: [slide.title], fontSizePt: 36, colorHex: theme.coverText, bold: true }))
    if (slide.subtitle || deck.subtitle) {
      shapes.push(textBoxXml({ id: shapeId++, x: 1.05, y: 3.65, w: textW, h: 1.2, lines: [slide.subtitle || deck.subtitle || ''], fontSizePt: 18, colorHex: theme.coverMuted }))
    }
    if (imgRelId) {
      shapes.push(pictureXml(shapeId++, imgRelId, 8.2, 1.35, 4.5, 4.5))
    }
  } else if (slide.layout === 'closing') {
    shapes.push(rectShapeXml(shapeId++, 5.7, 2.0, 1.9, 0.08, theme.accent))
    shapes.push(textBoxXml({ id: shapeId++, x: 1.0, y: 2.35, w: 11.33, h: 1.4, lines: [slide.title], fontSizePt: 38, colorHex: theme.coverText, bold: true, align: 'ctr' }))
    if (slide.subtitle) {
      shapes.push(textBoxXml({ id: shapeId++, x: 1.6, y: 3.9, w: 10.13, h: 1.0, lines: [slide.subtitle], fontSizePt: 18, colorHex: theme.coverMuted, align: 'ctr' }))
    }
  } else {
    shapes.push(rectShapeXml(shapeId++, 0, 0, 13.333, 0.1, theme.accent))
    shapes.push(textBoxXml({ id: shapeId++, x: 0.75, y: 0.45, w: 11.8, h: 0.75, lines: [slide.title], fontSizePt: 25, colorHex: theme.text, bold: true }))
    if (slide.subtitle) {
      shapes.push(textBoxXml({ id: shapeId++, x: 0.75, y: 1.15, w: 11.8, h: 0.45, lines: [slide.subtitle], fontSizePt: 13.5, colorHex: theme.muted }))
    }
    const contentY = slide.subtitle ? 1.8 : 1.45

    if (slide.layout === 'two-column') {
      const cols = [
        { x: 0.75, title: slide.leftTitle || '要点一', bullets: slide.leftBullets || [] },
        { x: 6.85, title: slide.rightTitle || '要点二', bullets: slide.rightBullets || [] }
      ]
      for (const col of cols) {
        shapes.push(rectShapeXml(shapeId++, col.x, contentY, 5.75, 4.85, theme.cardBg, theme.border))
        shapes.push(textBoxXml({ id: shapeId++, x: col.x + 0.35, y: contentY + 0.3, w: 5.05, h: 0.55, lines: [col.title], fontSizePt: 17, colorHex: theme.accent, bold: true }))
        if (col.bullets.length > 0) {
          shapes.push(textBoxXml({ id: shapeId++, x: col.x + 0.35, y: contentY + 1.0, w: 5.05, h: 3.6, lines: col.bullets, fontSizePt: 14, colorHex: theme.text, bullet: true }))
        }
      }
    } else if (slide.layout === 'metrics' && slide.metrics?.length) {
      const list = slide.metrics.slice(0, 4)
      const gap = 0.25
      const cardW = (11.85 - gap * (list.length - 1)) / list.length
      list.forEach((m, mi) => {
        const cx = 0.75 + mi * (cardW + gap)
        shapes.push(rectShapeXml(shapeId++, cx, contentY + 0.2, cardW, 2.8, theme.cardBg, theme.border))
        shapes.push(textBoxXml({ id: shapeId++, x: cx + 0.25, y: contentY + 0.55, w: cardW - 0.5, h: 0.9, lines: [m.value], fontSizePt: 28, colorHex: theme.accent, bold: true }))
        shapes.push(textBoxXml({ id: shapeId++, x: cx + 0.25, y: contentY + 1.55, w: cardW - 0.5, h: 1.2, lines: [m.label, ...(m.desc ? [m.desc] : [])], fontSizePt: 13, colorHex: theme.text }))
      })
      if (slide.bullets?.length) {
        shapes.push(textBoxXml({ id: shapeId++, x: 0.75, y: contentY + 3.3, w: 11.8, h: 1.8, lines: slide.bullets, fontSizePt: 14, colorHex: theme.text, bullet: true }))
      }
    } else {
      const bulletW = imgRelId ? 7.1 : 11.8
      if (slide.bullets?.length) {
        shapes.push(textBoxXml({ id: shapeId++, x: 0.75, y: contentY + 0.1, w: bulletW, h: 4.9, lines: slide.bullets, fontSizePt: 16, colorHex: theme.text, bullet: true }))
      }
      if (imgRelId) {
        shapes.push(pictureXml(shapeId++, imgRelId, 8.25, contentY + 0.1, 4.35, 4.35))
      }
    }

    shapes.push(textBoxXml({ id: shapeId++, x: 11.5, y: 6.95, w: 1.2, h: 0.35, lines: [`${idx + 1} / ${total}`], fontSizePt: 10, colorHex: theme.muted, align: 'r' }))
  }

  return `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<p:sld xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships" xmlns:p="http://schemas.openxmlformats.org/presentationml/2006/main">
  <p:cSld>
    <p:bg><p:bgPr><a:solidFill><a:srgbClr val="${bgHex}"/></a:solidFill><a:effectLst/></p:bgPr></p:bg>
    <p:spTree>
      <p:nvGrpSpPr><p:cNvPr id="1" name=""/><p:cNvGrpSpPr/><p:nvPr/></p:nvGrpSpPr>
      <p:grpSpPr><a:xfrm><a:off x="0" y="0"/><a:ext cx="0" cy="0"/><a:chOff x="0" y="0"/><a:chExt cx="0" cy="0"/></a:xfrm></p:grpSpPr>
      ${shapes.join('')}
    </p:spTree>
  </p:cSld>
  <p:clrMapOvr><a:masterClrMapping/></p:clrMapOvr>
</p:sld>`
}

export async function exportDeckToPptx(deck: PptDeck, themeOverride?: PptThemeId): Promise<void> {
  const encoder = new TextEncoder()
  const addXml = (entries: ZipEntry[], name: string, xml: string) => {
    entries.push({ name, data: encoder.encode(xml) })
  }

  const theme = PPT_THEMES[themeOverride || deck.theme] || PPT_THEMES.ocean
  const entries: ZipEntry[] = []
  const slideContentTypes: string[] = []
  const presSlideIds: string[] = []
  const presRels: string[] = [
    `<Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/slideMaster" Target="slideMasters/slideMaster1.xml"/>`
  ]

  let hasPng = false
  let hasJpeg = false
  let hasNotes = false
  const notesMasterRelId = `rId${deck.slides.length + 2}`

  deck.slides.forEach((slide, i) => {
    const sNum = i + 1
    const rId = `rId${sNum + 1}`
    presSlideIds.push(`<p:sldId id="${256 + i}" r:id="${rId}"/>`)
    presRels.push(`<Relationship Id="${rId}" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/slide" Target="slides/slide${sNum}.xml"/>`)
    slideContentTypes.push(`<Override PartName="/ppt/slides/slide${sNum}.xml" ContentType="application/vnd.openxmlformats-officedocument.presentationml.slide+xml"/>`)

    const slideRels: string[] = [
      `<Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/slideLayout" Target="../slideLayouts/slideLayout1.xml"/>`
    ]

    let nextSlideRel = 2
    let imgRelId: string | undefined
    if (slide.imageDataUrl) {
      const parsedImg = parseDataUrlBytes(slide.imageDataUrl)
      if (parsedImg) {
        if (parsedImg.ext === 'png') hasPng = true
        else hasJpeg = true
        const mediaFile = `image${sNum}.${parsedImg.ext}`
        entries.push({ name: `ppt/media/${mediaFile}`, data: parsedImg.bytes })
        imgRelId = `rId${nextSlideRel++}`
        slideRels.push(`<Relationship Id="${imgRelId}" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/image" Target="../media/${mediaFile}"/>`)
      }
    }

    const notesText = (slide.notes || '').trim()
    if (notesText) {
      hasNotes = true
      const notesRelId = `rId${nextSlideRel++}`
      slideRels.push(`<Relationship Id="${notesRelId}" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/notesSlide" Target="../notesSlides/notesSlide${sNum}.xml"/>`)
      slideContentTypes.push(`<Override PartName="/ppt/notesSlides/notesSlide${sNum}.xml" ContentType="application/vnd.openxmlformats-officedocument.presentationml.notesSlide+xml"/>`)
      const notesParagraphs = notesText
        .split(/\r?\n/)
        .map((line) => `<a:p><a:r><a:rPr lang="zh-CN" sz="1200"/><a:t>${xmlEsc(line)}</a:t></a:r></a:p>`)
        .join('')
      addXml(
        entries,
        `ppt/notesSlides/notesSlide${sNum}.xml`,
        `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<p:notes xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships" xmlns:p="http://schemas.openxmlformats.org/presentationml/2006/main">
  <p:cSld><p:spTree>
    <p:nvGrpSpPr><p:cNvPr id="1" name=""/><p:cNvGrpSpPr/><p:nvPr/></p:nvGrpSpPr>
    <p:grpSpPr><a:xfrm><a:off x="0" y="0"/><a:ext cx="0" cy="0"/><a:chOff x="0" y="0"/><a:chExt cx="0" cy="0"/></a:xfrm></p:grpSpPr>
    <p:sp>
      <p:nvSpPr><p:cNvPr id="2" name="Notes Placeholder"/><p:cNvSpPr><a:spLocks noGrp="1"/></p:cNvSpPr><p:nvPr><p:ph type="body" idx="1"/></p:nvPr></p:nvSpPr>
      <p:spPr/>
      <p:txBody><a:bodyPr/><a:lstStyle/>${notesParagraphs}</p:txBody>
    </p:sp>
  </p:spTree></p:cSld>
  <p:clrMapOvr><a:masterClrMapping/></p:clrMapOvr>
</p:notes>`
      )
      addXml(
        entries,
        `ppt/notesSlides/_rels/notesSlide${sNum}.xml.rels`,
        `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/notesMaster" Target="../notesMasters/notesMaster1.xml"/><Relationship Id="rId2" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/slide" Target="../slides/slide${sNum}.xml"/></Relationships>`
      )
    }

    addXml(entries, `ppt/slides/slide${sNum}.xml`, buildSlideXml(slide, deck, i, deck.slides.length, theme, imgRelId))
    addXml(
      entries,
      `ppt/slides/_rels/slide${sNum}.xml.rels`,
      `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">${slideRels.join('')}</Relationships>`
    )
  })

  if (hasNotes) {
    presRels.push(`<Relationship Id="${notesMasterRelId}" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/notesMaster" Target="notesMasters/notesMaster1.xml"/>`)
    slideContentTypes.push(`<Override PartName="/ppt/notesMasters/notesMaster1.xml" ContentType="application/vnd.openxmlformats-officedocument.presentationml.notesMaster+xml"/>`)
    addXml(
      entries,
      'ppt/notesMasters/notesMaster1.xml',
      `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<p:notesMaster xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships" xmlns:p="http://schemas.openxmlformats.org/presentationml/2006/main">
  <p:cSld><p:spTree><p:nvGrpSpPr><p:cNvPr id="1" name=""/><p:cNvGrpSpPr/><p:nvPr/></p:nvGrpSpPr><p:grpSpPr><a:xfrm><a:off x="0" y="0"/><a:ext cx="0" cy="0"/><a:chOff x="0" y="0"/><a:chExt cx="0" cy="0"/></a:xfrm></p:grpSpPr></p:spTree></p:cSld>
  <p:clrMap bg1="lt1" tx1="dk1" bg2="lt2" tx2="dk2" accent1="accent1" accent2="accent2" accent3="accent3" accent4="accent4" accent5="accent5" accent6="accent6" hlink="hlink" folHlink="folHlink"/>
</p:notesMaster>`
    )
    addXml(
      entries,
      'ppt/notesMasters/_rels/notesMaster1.xml.rels',
      `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/theme" Target="../theme/theme1.xml"/></Relationships>`
    )
  }

  addXml(
    entries,
    '[Content_Types].xml',
    `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">
  <Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/>
  <Default Extension="xml" ContentType="application/xml"/>
  ${hasPng ? '<Default Extension="png" ContentType="image/png"/>' : ''}
  ${hasJpeg ? '<Default Extension="jpeg" ContentType="image/jpeg"/>' : ''}
  <Override PartName="/ppt/presentation.xml" ContentType="application/vnd.openxmlformats-officedocument.presentationml.presentation.main+xml"/>
  <Override PartName="/ppt/slideMasters/slideMaster1.xml" ContentType="application/vnd.openxmlformats-officedocument.presentationml.slideMaster+xml"/>
  <Override PartName="/ppt/slideLayouts/slideLayout1.xml" ContentType="application/vnd.openxmlformats-officedocument.presentationml.slideLayout+xml"/>
  <Override PartName="/ppt/theme/theme1.xml" ContentType="application/vnd.openxmlformats-officedocument.theme+xml"/>
  ${slideContentTypes.join('\n  ')}
</Types>`
  )

  addXml(
    entries,
    '_rels/.rels',
    `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">
  <Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="ppt/presentation.xml"/>
</Relationships>`
  )

  addXml(
    entries,
    'ppt/presentation.xml',
    `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<p:presentation xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships" xmlns:p="http://schemas.openxmlformats.org/presentationml/2006/main">
  <p:sldMasterIdLst><p:sldMasterId id="2147483648" r:id="rId1"/></p:sldMasterIdLst>
  ${hasNotes ? `<p:notesMasterIdLst><p:notesMasterId r:id="${notesMasterRelId}"/></p:notesMasterIdLst>` : ''}
  <p:sldIdLst>${presSlideIds.join('')}</p:sldIdLst>
  <p:sldSz cx="${SLIDE_W}" cy="${SLIDE_H}" type="custom"/>
  <p:notesSz cx="${SLIDE_H}" cy="${SLIDE_W}"/>
</p:presentation>`
  )

  addXml(
    entries,
    'ppt/_rels/presentation.xml.rels',
    `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">${presRels.join('')}</Relationships>`
  )

  addXml(
    entries,
    'ppt/slideLayouts/slideLayout1.xml',
    `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<p:sldLayout xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships" xmlns:p="http://schemas.openxmlformats.org/presentationml/2006/main" type="blank" preserve="1">
  <p:cSld name="Blank"><p:spTree><p:nvGrpSpPr><p:cNvPr id="1" name=""/><p:cNvGrpSpPr/><p:nvPr/></p:nvGrpSpPr><p:grpSpPr><a:xfrm><a:off x="0" y="0"/><a:ext cx="0" cy="0"/><a:chOff x="0" y="0"/><a:chExt cx="0" cy="0"/></a:xfrm></p:grpSpPr></p:spTree></p:cSld>
  <p:clrMapOvr><a:masterClrMapping/></p:clrMapOvr>
</p:sldLayout>`
  )

  addXml(
    entries,
    'ppt/slideLayouts/_rels/slideLayout1.xml.rels',
    `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/slideMaster" Target="../slideMasters/slideMaster1.xml"/></Relationships>`
  )

  addXml(
    entries,
    'ppt/slideMasters/slideMaster1.xml',
    `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<p:sldMaster xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships" xmlns:p="http://schemas.openxmlformats.org/presentationml/2006/main">
  <p:cSld><p:spTree><p:nvGrpSpPr><p:cNvPr id="1" name=""/><p:cNvGrpSpPr/><p:nvPr/></p:nvGrpSpPr><p:grpSpPr><a:xfrm><a:off x="0" y="0"/><a:ext cx="0" cy="0"/><a:chOff x="0" y="0"/><a:chExt cx="0" cy="0"/></a:xfrm></p:grpSpPr></p:spTree></p:cSld>
  <p:clrMap bg1="lt1" tx1="dk1" bg2="lt2" tx2="dk2" accent1="accent1" accent2="accent2" accent3="accent3" accent4="accent4" accent5="accent5" accent6="accent6" hlink="hlink" folHlink="folHlink"/>
  <p:sldLayoutIdLst><p:sldLayoutId id="2147483649" r:id="rId1"/></p:sldLayoutIdLst>
</p:sldMaster>`
  )

  addXml(
    entries,
    'ppt/slideMasters/_rels/slideMaster1.xml.rels',
    `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/slideLayout" Target="../slideLayouts/slideLayout1.xml"/><Relationship Id="rId2" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/theme" Target="../theme/theme1.xml"/></Relationships>`
  )

  addXml(
    entries,
    'ppt/theme/theme1.xml',
    `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<a:theme xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main" name="Office Theme">
  <a:themeElements>
    <a:clrScheme name="Custom">
      <a:dk1><a:srgbClr val="0F172A"/></a:dk1><a:lt1><a:srgbClr val="FFFFFF"/></a:lt1>
      <a:dk2><a:srgbClr val="334155"/></a:dk2><a:lt2><a:srgbClr val="F8FAFC"/></a:lt2>
      <a:accent1><a:srgbClr val="${hex(theme.accent)}"/></a:accent1><a:accent2><a:srgbClr val="10B981"/></a:accent2>
      <a:accent3><a:srgbClr val="38BDF8"/></a:accent3><a:accent4><a:srgbClr val="EA580C"/></a:accent4>
      <a:accent5><a:srgbClr val="6366F1"/></a:accent5><a:accent6><a:srgbClr val="EC4899"/></a:accent6>
      <a:hlink><a:srgbClr val="2563EB"/></a:hlink><a:folHlink><a:srgbClr val="7C3AED"/></a:folHlink>
    </a:clrScheme>
    <a:fontScheme name="Custom">
      <a:majorFont><a:latin typeface="Microsoft YaHei"/><a:ea typeface="Microsoft YaHei"/><a:cs typeface=""/></a:majorFont>
      <a:minorFont><a:latin typeface="Microsoft YaHei"/><a:ea typeface="Microsoft YaHei"/><a:cs typeface=""/></a:minorFont>
    </a:fontScheme>
    <a:fmtScheme name="Custom">
      <a:fillStyleLst><a:solidFill><a:schemeClr val="phClr"/></a:solidFill><a:solidFill><a:schemeClr val="phClr"/></a:solidFill><a:solidFill><a:schemeClr val="phClr"/></a:solidFill></a:fillStyleLst>
      <a:lnStyleLst><a:ln w="9525"><a:solidFill><a:schemeClr val="phClr"/></a:solidFill></a:ln><a:ln w="9525"><a:solidFill><a:schemeClr val="phClr"/></a:solidFill></a:ln><a:ln w="9525"><a:solidFill><a:schemeClr val="phClr"/></a:solidFill></a:ln></a:lnStyleLst>
      <a:effectStyleLst><a:effectStyle><a:effectLst/></a:effectStyle><a:effectStyle><a:effectLst/></a:effectStyle><a:effectStyle><a:effectLst/></a:effectStyle></a:effectStyleLst>
      <a:bgFillStyleLst><a:solidFill><a:schemeClr val="phClr"/></a:solidFill><a:solidFill><a:schemeClr val="phClr"/></a:solidFill><a:solidFill><a:schemeClr val="phClr"/></a:solidFill></a:bgFillStyleLst>
    </a:fmtScheme>
  </a:themeElements>
</a:theme>`
  )

  const blob = buildStoredZip(entries)
  saveAs(blob, `${sanitizeFilename(deck.title)}.pptx`)
}
