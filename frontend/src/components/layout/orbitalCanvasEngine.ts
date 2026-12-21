/**
 * [INPUT]: depends on OrbitalSceneKey and xenonStrobeIntensity from ./orbitalScenes
 * [OUTPUT]: exports startOrbitalCanvasEngine lifecycle starter returning a deterministic teardown callback
 * [POS]: 60fps Canvas starfield drift and hardware-registered optical VFX renderer for OrbitalStationStage under components/layout
 * [PROTOCOL]: Update this header on change, then check GEMINI.md
 */

import { xenonStrobeIntensity, type OrbitalSceneKey } from './orbitalScenes'

export interface OrbitalCanvasState {
  getSceneKey: () => OrbitalSceneKey
  isHalted: () => boolean
  onTickTelemetry: (utc: string, rtt?: string) => void
  onTickRotation: (progress: number, advance: boolean) => void
  onUpdateCamera: (camX: number, camY: number) => void
  getSceneStartTime: () => number
  resetSceneStartTime: (now: number) => void
  rotationDelayMs: number
}

function drawOpticalPointGlow(
  ctx: CanvasRenderingContext2D,
  x: number,
  y: number,
  radius: number,
  rgb: string,
  alpha: number,
): void {
  if (alpha <= 0.01) return
  const grad = ctx.createRadialGradient(x, y, 0, x, y, radius)
  grad.addColorStop(0, `rgba(255, 255, 255, ${Math.min(1, alpha * 1.15)})`)
  grad.addColorStop(0.22, `rgba(${rgb}, ${alpha * 0.75})`)
  grad.addColorStop(1, `rgba(${rgb}, 0)`)
  ctx.fillStyle = grad
  ctx.beginPath()
  ctx.arc(x, y, radius, 0, Math.PI * 2)
  ctx.fill()
}

export function startOrbitalCanvasEngine(
  cosmosCanvas: HTMLCanvasElement,
  opticsCanvas: HTMLCanvasElement,
  getRigElement: () => HTMLElement | null,
  state: OrbitalCanvasState,
): () => void {
  const cosmosCtx = cosmosCanvas.getContext('2d')
  const opticsCtx = opticsCanvas.getContext('2d')
  if (!cosmosCtx || !opticsCtx) {
    return () => {}
  }

  let cw = 0
  let ch = 0
  let ow = 0
  let oh = 0
  let targetX = 0
  let targetY = 0
  let currentX = 0
  let currentY = 0
  let rafId = 0

  const starPalette = ['#d6e6ff', '#f5f8ff', '#fff4e4', '#ffdcb0', '#b3d4ff']
  const stars = Array.from({ length: 210 }, () => ({
    x: Math.random(),
    y: Math.random(),
    z: 0.25 + Math.random() * 0.75,
    r: 0.35 + Math.random() * 0.95,
    color: starPalette[Math.floor(Math.random() * starPalette.length)],
    phase: Math.random() * Math.PI * 2,
    speed: 0.5 + Math.random() * 1.4,
  }))

  const spineGlints = Array.from({ length: 14 }, (_, i) => ({
    x: 0.332 + (i % 7) * 0.022,
    y: 0.452 + Math.floor(i / 7) * 0.044,
    warm: i % 3 === 0,
    phase: i * 1.15,
  }))

  const rackLeds: Array<{ x: number; y: number; rgb: string; rate: number; offset: number }> = []
  for (let row = 0; row < 15; row++) {
    rackLeds.push({
      x: 0.052 + (row % 3) * 0.036,
      y: 0.252 + row * 0.043,
      rgb: row % 6 === 0 ? '246, 193, 119' : row % 2 === 0 ? '92, 225, 230' : '98, 168, 255',
      rate: 2.8 + (row % 4) * 1.9,
      offset: row * 1.43,
    })
  }
  for (let row = 0; row < 12; row++) {
    rackLeds.push({
      x: 0.246 + (row % 2) * 0.026,
      y: 0.19 + row * 0.05,
      rgb: row % 4 === 0 ? '92, 225, 230' : '104, 172, 255',
      rate: 3.3 + (row % 3) * 2.1,
      offset: row * 2.07,
    })
  }

  const cabinMotes = Array.from({ length: 20 }, () => ({
    x: 0.34 + Math.random() * 0.25,
    y: 0.28 + Math.random() * 0.46,
    r: 0.6 + Math.random() * 1.15,
    vx: (Math.random() - 0.5) * 0.004,
    vy: -0.002 - Math.random() * 0.004,
    phase: Math.random() * 6.28,
  }))

  const resizeCanvases = (): void => {
    const dpr = Math.min(window.devicePixelRatio || 1, 2)
    cw = cosmosCanvas.clientWidth || window.innerWidth
    ch = cosmosCanvas.clientHeight || window.innerHeight
    cosmosCanvas.width = Math.round(cw * dpr)
    cosmosCanvas.height = Math.round(ch * dpr)
    cosmosCtx.setTransform(dpr, 0, 0, dpr, 0, 0)

    const rigRect = getRigElement()?.getBoundingClientRect()
    ow = Math.max(320, rigRect?.width || window.innerWidth * 0.75)
    oh = Math.max(180, rigRect?.height || ow * (9 / 16))
    opticsCanvas.width = Math.round(ow * dpr)
    opticsCanvas.height = Math.round(oh * dpr)
    opticsCtx.setTransform(dpr, 0, 0, dpr, 0, 0)
  }

  const handlePointerMove = (event: PointerEvent): void => {
    if (state.isHalted() || window.innerWidth <= 680) return
    const nx = (event.clientX / window.innerWidth) * 2 - 1
    const ny = (event.clientY / window.innerHeight) * 2 - 1
    targetX = -nx * 14
    targetY = -ny * 8.5
  }

  const handleMouseLeave = (): void => {
    targetX = 0
    targetY = 0
  }

  resizeCanvases()
  window.addEventListener('resize', resizeCanvases, { passive: true })
  window.addEventListener('pointermove', handlePointerMove, { passive: true })
  document.addEventListener('mouseleave', handleMouseLeave)

  state.resetSceneStartTime(performance.now())
  let lastClockTick = 0
  let lastRttTick = 0

  const renderFrame = (now: number): void => {
    const t = now * 0.001
    const halted = state.isHalted()

    if (now - lastClockTick >= 100) {
      lastClockTick = now
      let rttSample: string | undefined
      if (!halted && now - lastRttTick >= 1500) {
        lastRttTick = now
        rttSample = `${(13.9 + Math.sin(t * 0.85) * 0.5).toFixed(1)} MS`
      }
      state.onTickTelemetry(new Date().toISOString().slice(11, 21), rttSample)
    }

    if (!halted) {
      const elapsed = now - state.getSceneStartTime()
      const progress = Math.min(1, elapsed / state.rotationDelayMs)
      const advance = elapsed >= state.rotationDelayMs
      if (advance) {
        state.resetSceneStartTime(now)
      }
      state.onTickRotation(advance ? 0 : progress, advance)

      currentX += (targetX - currentX) * 0.055
      currentY += (targetY - currentY) * 0.055
      state.onUpdateCamera(currentX, currentY)
    }

    cosmosCtx.clearRect(0, 0, cw, ch)
    const driftX = halted ? 0 : t * -2.6
    const driftY = halted ? 0 : t * 0.9

    for (let i = 0; i < stars.length; i++) {
      const s = stars[i]
      const twinkle = halted ? 0.75 : 0.58 + 0.42 * Math.sin(t * s.speed + s.phase)
      const sx = (((s.x * cw + driftX * s.z + currentX * s.z * 0.6) % cw) + cw) % cw
      const sy = (((s.y * ch + driftY * s.z + currentY * s.z * 0.6) % ch) + ch) % ch
      cosmosCtx.globalAlpha = twinkle * (sx > cw * 0.54 ? 0.82 : 0.28)
      cosmosCtx.fillStyle = s.color
      cosmosCtx.beginPath()
      cosmosCtx.arc(sx, sy, s.r, 0, Math.PI * 2)
      cosmosCtx.fill()
    }
    cosmosCtx.globalAlpha = 1

    opticsCtx.clearRect(0, 0, ow, oh)
    const sceneKey = state.getSceneKey()

    if (sceneKey === 'gateway') {
      const sunY = oh * 0.435
      const sunBreathe = halted ? 0.5 : 0.42 + 0.35 * Math.sin(t * 0.95)
      const streak = opticsCtx.createLinearGradient(0, sunY, ow * 0.36, sunY)
      streak.addColorStop(0, `rgba(255, 236, 198, ${0.42 * sunBreathe})`)
      streak.addColorStop(0.35, `rgba(148, 208, 255, ${0.16 * sunBreathe})`)
      streak.addColorStop(1, 'rgba(148, 208, 255, 0)')
      opticsCtx.fillStyle = streak
      opticsCtx.fillRect(0, sunY - 2.2, ow * 0.36, 4.4)

      const strobe1 = halted ? 0.4 : xenonStrobeIntensity(t, 3.6, 0.2)
      drawOpticalPointGlow(opticsCtx, ow * 0.568, oh * 0.476, 18, '165, 232, 255', strobe1)
      drawOpticalPointGlow(opticsCtx, ow * 0.568, oh * 0.476, 5, '165, 232, 255', 0.32)

      const aftPulse = halted ? 0.3 : 0.15 + 0.45 * Math.max(0, Math.sin(t * 2.1))
      drawOpticalPointGlow(opticsCtx, ow * 0.104, oh * 0.528, 9, '255, 176, 92', aftPulse)

      for (let i = 0; i < spineGlints.length; i++) {
        const g = spineGlints[i]
        const a = halted ? 0.35 : 0.14 + 0.38 * Math.max(0, Math.sin(t * 2.3 + g.phase))
        drawOpticalPointGlow(
          opticsCtx,
          g.x * ow,
          g.y * oh,
          3.2,
          g.warm ? '255, 208, 132' : '132, 214, 255',
          a,
        )
      }
    } else if (sceneKey === 'relay') {
      const strobe2 = halted ? 0.45 : xenonStrobeIntensity(t, 3.4, 0.8)
      drawOpticalPointGlow(opticsCtx, ow * 0.576, oh * 0.476, 19, '175, 236, 255', strobe2)
      drawOpticalPointGlow(opticsCtx, ow * 0.576, oh * 0.476, 5.5, '175, 236, 255', 0.36)
    } else if (sceneKey === 'core') {
      for (let i = 0; i < rackLeds.length; i++) {
        const led = rackLeds[i]
        const wave = Math.sin(t * led.rate + led.offset) * Math.cos(t * (led.rate * 0.39) + i)
        const on = halted ? i % 2 === 0 : wave > -0.12
        if (!on) continue
        const intensity = halted ? 0.5 : 0.28 + Math.abs(wave) * 0.62
        drawOpticalPointGlow(opticsCtx, led.x * ow, led.y * oh, 4.2, led.rgb, intensity)
      }

      for (let i = 0; i < cabinMotes.length; i++) {
        const m = cabinMotes[i]
        const mx = (((m.x + (halted ? 0 : t * m.vx)) % 0.62) + 0.62) % 0.62
        const my = (((m.y + (halted ? 0 : t * m.vy)) % 0.82) + 0.82) % 0.82
        const alpha = halted ? 0.2 : 0.12 + 0.18 * Math.sin(t * 1.1 + m.phase)
        opticsCtx.fillStyle = `rgba(204, 232, 255, ${alpha})`
        opticsCtx.beginPath()
        opticsCtx.arc(mx * ow, my * oh, m.r, 0, Math.PI * 2)
        opticsCtx.fill()
      }
    }

    rafId = window.requestAnimationFrame(renderFrame)
  }

  rafId = window.requestAnimationFrame(renderFrame)

  return () => {
    if (rafId) {
      window.cancelAnimationFrame(rafId)
      rafId = 0
    }
    window.removeEventListener('resize', resizeCanvases)
    window.removeEventListener('pointermove', handlePointerMove)
    document.removeEventListener('mouseleave', handleMouseLeave)
  }
}
