<template>
  <section
    class="orbital-stage"
    :class="{
      'is-away': isDocumentHidden,
      'is-paused': paused,
      'is-immersive': immersive
    }"
    :aria-label="isZh ? '在轨算力空间站动态背景' : 'Orbital computing station dynamic stage'"
    @touchstart.passive="handleTouchStart"
    @touchend.passive="handleTouchEnd"
    @touchcancel="handleTouchCancel"
  >
    <canvas ref="cosmosCanvasRef" class="orbital-cosmos-canvas" aria-hidden="true"></canvas>

    <div
      ref="cameraRigRef"
      class="orbital-framing"
      :style="cameraRigStyle"
    >
      <div class="orbital-plate">
        <div
          v-for="(scene, idx) in scenes"
          :key="scene.key"
          class="orbital-shot"
          :class="{ selected: idx === activeSceneIndex }"
          :data-scene="scene.key"
          :aria-hidden="idx !== activeSceneIndex ? 'true' : 'false'"
        >
          <div
            class="orbital-shot-art"
            :style="{ backgroundImage: `url('${scene.src}')` }"
          ></div>
        </div>
      </div>

      <canvas ref="opticsCanvasRef" class="orbital-optics-canvas" aria-hidden="true"></canvas>

      <div class="orbital-hud-overlay" :class="{ 'is-visible': hudEnabled }" aria-hidden="true">
        <div
          v-for="(reticle, rIdx) in activeScene.reticles"
          :key="`${activeScene.key}-${rIdx}`"
          class="orbital-hud-reticle"
          :style="{ left: reticle.x, top: reticle.y }"
        >
          <span class="orbital-reticle-ring"></span>
          <span class="orbital-reticle-line"></span>
          <div class="orbital-reticle-tag">
            <span>{{ reticle.title }}</span>
            <small>{{ isZh ? reticle.zh : reticle.en }}</small>
          </div>
        </div>
      </div>
    </div>
  </section>

  <section
    class="orbital-gallery"
    :class="{
      'is-paused': paused,
      'is-immersive': immersive
    }"
    :aria-label="isZh ? '轨道遥测与机位切换' : 'Orbital telemetry and camera angles'"
  >
    <div class="orbital-telemetry-strip" aria-hidden="true">
      <span class="orbital-telemetry-pill">
        <i></i>
        <span>ORBITAL LINK NOMINAL</span>
      </span>
      <span class="orbital-telemetry-kv">ALT <b>408.6 KM</b></span>
      <span class="orbital-telemetry-kv">VEL <b>7.66 KM/S</b></span>
      <span class="orbital-telemetry-kv hide-sm">RTT <b>{{ liveRtt }}</b></span>
      <span class="orbital-telemetry-kv hide-sm">UTC <b>{{ liveUtc }}</b></span>
    </div>

    <div class="orbital-gallery-bar">
      <div class="orbital-caption" aria-live="polite" aria-atomic="true">
        <p class="orbital-caption-index">{{ activeScene.indexLabel }}</p>
        <h2>{{ isZh ? activeScene.zhTitle : activeScene.enTitle }}</h2>
        <p>{{ isZh ? activeScene.zhDesc : activeScene.enDesc }}</p>
      </div>

      <div class="orbital-chooser-wrap">
        <div
          class="orbital-chooser"
          role="group"
          :aria-label="isZh ? '选择空间站机位' : 'Select station camera'"
        >
          <button
            v-for="(scene, idx) in scenes"
            :key="scene.key"
            type="button"
            class="orbital-view-btn"
            :data-scene-key="scene.key"
            :aria-label="isZh ? scene.zhTitle : scene.enTitle"
            :title="isZh ? scene.zhTitle : scene.enTitle"
            :aria-pressed="idx === activeSceneIndex ? 'true' : 'false'"
            @click="emit('select-scene', idx)"
          >
            <span
              class="orbital-thumb-art"
              :style="{ backgroundImage: `url('${scene.src}')` }"
            ></span>
            <span class="orbital-view-label">{{ scene.code }}</span>
            <span
              class="orbital-view-progress"
              :style="{
                transform: idx === activeSceneIndex && !paused ? `scaleX(${rotationProgress.toFixed(3)})` : 'scaleX(0)'
              }"
            ></span>
          </button>
        </div>

        <a
          v-if="immersive"
          :href="activeScene.src"
          :download="`Sub2API-Orbital-${activeScene.key}.jpg`"
          class="orbital-save-btn"
        >
          <svg class="orbital-icon" viewBox="0 0 24 24" aria-hidden="true">
            <path d="M12 3v12m-5-5 5 5 5-5M4 15v5h16v-5" />
          </svg>
          <span>{{ isZh ? '保存原图' : 'Save Plate' }}</span>
        </a>
      </div>
    </div>
  </section>
</template>

<script setup lang="ts">
/**
 * [INPUT]: depends on ORBITAL_SCENES from ./orbitalScenes and startOrbitalCanvasEngine from ./orbitalCanvasEngine
 * [OUTPUT]: renders the multi-layer photorealistic orbital space station stage, telemetry strip, and scene switcher
 * [POS]: visual background and camera gallery component owned exclusively by AuthLayout under components/layout
 * [PROTOCOL]: Update this header on change, then check GEMINI.md
 */
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { ORBITAL_SCENES } from './orbitalScenes'
import { startOrbitalCanvasEngine } from './orbitalCanvasEngine'

const props = defineProps<{
  activeSceneIndex: number
  paused: boolean
  hudEnabled: boolean
  immersive: boolean
  isZh: boolean
}>()

const emit = defineEmits<{
  'select-scene': [index: number]
  'exit-immersive': []
}>()

const scenes = ORBITAL_SCENES
const ROTATION_DELAY_MS = 8500

const cosmosCanvasRef = ref<HTMLCanvasElement | null>(null)
const opticsCanvasRef = ref<HTMLCanvasElement | null>(null)
const cameraRigRef = ref<HTMLElement | null>(null)

const rotationProgress = ref(0)
const liveUtc = ref('00:00:00.0')
const liveRtt = ref('14.1 MS')
const isDocumentHidden = ref(false)
const camX = ref(0)
const camY = ref(0)

const activeScene = computed(() => scenes[props.activeSceneIndex] || scenes[0])
const cameraRigStyle = computed(() => ({
  '--cam-x': `${camX.value.toFixed(2)}px`,
  '--cam-y': `${camY.value.toFixed(2)}px`,
  '--cam-rot': `${(camX.value * 0.011).toFixed(3)}deg`,
}))

let sceneStartTime = 0
let stopCanvasEngine: (() => void) | null = null
let touchOrigin: { x: number; y: number } | null = null

watch(
  () => [props.activeSceneIndex, props.paused],
  () => {
    sceneStartTime = typeof performance !== 'undefined' ? performance.now() : 0
    rotationProgress.value = 0
  },
)

function cycleScene(delta: number): void {
  const next = (props.activeSceneIndex + delta + scenes.length) % scenes.length
  emit('select-scene', next)
}

function handleTouchStart(event: TouchEvent): void {
  touchOrigin = event.touches.length === 1
    ? { x: event.touches[0].clientX, y: event.touches[0].clientY }
    : null
}

function handleTouchEnd(event: TouchEvent): void {
  if (!touchOrigin || event.changedTouches.length === 0) return
  const dx = event.changedTouches[0].clientX - touchOrigin.x
  const dy = event.changedTouches[0].clientY - touchOrigin.y
  touchOrigin = null
  if (Math.abs(dx) > 44 && Math.abs(dx) > 1.6 * Math.abs(dy)) {
    cycleScene(dx < 0 ? 1 : -1)
  }
}

function handleTouchCancel(): void {
  touchOrigin = null
}

function handleKeydown(event: KeyboardEvent): void {
  if (event.key === 'Escape' && props.immersive) {
    emit('exit-immersive')
    return
  }
  const target = event.target as HTMLElement | null
  if (target?.closest('input, textarea, select, [contenteditable="true"]')) return
  if (event.altKey || event.ctrlKey || event.metaKey) return
  if (event.key === 'ArrowLeft' || event.key === 'ArrowRight') {
    event.preventDefault()
    cycleScene(event.key === 'ArrowLeft' ? -1 : 1)
  }
}

function handleVisibilityChange(): void {
  isDocumentHidden.value = document.hidden
  sceneStartTime = performance.now()
}

onMounted(() => {
  liveUtc.value = new Date().toISOString().slice(11, 21)
  window.addEventListener('keydown', handleKeydown)
  document.addEventListener('visibilitychange', handleVisibilityChange)

  const isJsdom = typeof navigator !== 'undefined' && /jsdom/i.test(navigator.userAgent)
  if (isJsdom) return

  if (typeof Image !== 'undefined') {
    scenes.forEach((scene) => {
      const preload = new Image()
      preload.src = scene.src
    })
  }

  if (cosmosCanvasRef.value && opticsCanvasRef.value) {
    stopCanvasEngine = startOrbitalCanvasEngine(
      cosmosCanvasRef.value,
      opticsCanvasRef.value,
      () => cameraRigRef.value,
      {
        getSceneKey: () => activeScene.value.key,
        isHalted: () => props.paused || isDocumentHidden.value,
        onTickTelemetry: (utc, rtt) => {
          liveUtc.value = utc
          if (rtt) liveRtt.value = rtt
        },
        onTickRotation: (progress, advance) => {
          rotationProgress.value = progress
          if (advance) cycleScene(1)
        },
        onUpdateCamera: (x, y) => {
          camX.value = x
          camY.value = y
        },
        getSceneStartTime: () => sceneStartTime,
        resetSceneStartTime: (now) => {
          sceneStartTime = now
        },
        rotationDelayMs: ROTATION_DELAY_MS,
      },
    )
  }
})

onBeforeUnmount(() => {
  if (stopCanvasEngine) {
    stopCanvasEngine()
    stopCanvasEngine = null
  }
  window.removeEventListener('keydown', handleKeydown)
  document.removeEventListener('visibilitychange', handleVisibilityChange)
})
</script>

<style scoped>
.orbital-stage {
  position: fixed;
  z-index: -1;
  inset: 0;
  overflow: hidden;
  touch-action: pan-y pinch-zoom;
  user-select: none;
}

.orbital-cosmos-canvas {
  position: absolute;
  inset: 0;
  width: 100%;
  height: 100%;
  display: block;
  pointer-events: none;
}

.orbital-framing {
  position: absolute;
  width: var(--plate-w);
  aspect-ratio: 16 / 9;
  left: 0;
  top: 48.5%;
  transform: translate3d(var(--cam-x, 0px), calc(-50% + var(--cam-y, 0px)), 0) rotate(var(--cam-rot, 0deg));
  transition: left 0.76s var(--ease-out), top 0.76s var(--ease-out), width 0.76s var(--ease-out);
  will-change: transform;
}

.orbital-plate,
.orbital-shot,
.orbital-shot-art,
.orbital-shot::before,
.orbital-shot::after,
.orbital-optics-canvas,
.orbital-hud-overlay,
.orbital-stage::after {
  position: absolute;
  inset: 0;
}

.orbital-plate {
  overflow: hidden;
  mask-image: linear-gradient(to bottom, transparent 0%, #000 8%, #000 88%, transparent 100%);
  -webkit-mask-image: linear-gradient(to bottom, transparent 0%, #000 8%, #000 88%, transparent 100%);
}

.orbital-shot {
  opacity: 0;
  mask-image: linear-gradient(to right, #000 0%, #000 61%, rgba(0, 0, 0, 0.36) 80%, transparent 96%);
  -webkit-mask-image: linear-gradient(to right, #000 0%, #000 61%, rgba(0, 0, 0, 0.36) 80%, transparent 96%);
  transition: opacity 0.88s cubic-bezier(0.22, 1, 0.36, 1);
  transform-origin: 28% 48%;
}

.orbital-shot.selected { opacity: 1; }

.orbital-shot-art {
  z-index: 0;
  background-size: cover;
  background-position: center;
  background-repeat: no-repeat;
  transform-origin: 38% 48%;
}

.orbital-shot::before,
.orbital-shot::after,
.orbital-optics-canvas,
.orbital-hud-overlay { pointer-events: none; }

.orbital-shot::before { z-index: 1; content: ''; }
.orbital-shot::after { z-index: 2; content: ''; mix-blend-mode: screen; }

.orbital-optics-canvas {
  z-index: 3;
  width: 100%;
  height: 100%;
  mix-blend-mode: screen;
  mask-image: linear-gradient(to right, #000 0%, #000 65%, transparent 92%);
  -webkit-mask-image: linear-gradient(to right, #000 0%, #000 65%, transparent 92%);
}

.orbital-shot.selected .orbital-shot-art {
  will-change: transform;
  animation: orbital-gateway-drift 10s ease-in-out infinite alternate;
}
.orbital-shot[data-scene='relay'].selected .orbital-shot-art { animation-name: orbital-relay-glide; animation-duration: 9.2s; }
.orbital-shot[data-scene='core'].selected .orbital-shot-art { animation-name: orbital-core-drift; animation-duration: 8.6s; }

.orbital-shot[data-scene='gateway']::after {
  background:
    radial-gradient(ellipse 18% 24% at 1.2% 43.5%, rgba(255, 222, 166, 0.68), rgba(242, 156, 64, 0.22) 42%, transparent 78%),
    radial-gradient(ellipse 34% 20% at 24% 76%, rgba(82, 176, 255, 0.22), transparent 72%);
}
.orbital-shot.selected::after { animation: orbital-sunlight-breathe 6.2s ease-in-out infinite alternate; }

.orbital-shot[data-scene='relay']::after {
  background: radial-gradient(ellipse 18% 24% at 12% 34%, rgba(255, 226, 166, 0.44), rgba(250, 173, 81, 0.15) 45%, transparent 78%);
}
.orbital-shot[data-scene='relay'].selected::after { animation-name: orbital-relay-glint; animation-duration: 6.4s; }
.orbital-shot[data-scene='relay']::before {
  opacity: 0;
  clip-path: polygon(0 65%, 22.5% 44.5%, 43% 58.5%, 35% 100%, 0 100%);
  background: linear-gradient(112deg, transparent 36%, rgba(255, 232, 188, 0.15) 44%, rgba(255, 246, 220, 0.72) 49.5%, rgba(140, 212, 255, 0.3) 54%, transparent 62%);
  mix-blend-mode: screen;
}
.orbital-shot[data-scene='relay'].selected::before { animation: orbital-panel-sweep 6.2s cubic-bezier(0.42, 0, 0.2, 1) infinite; }

.orbital-shot[data-scene='core']::after {
  background: radial-gradient(ellipse 13% 21% at 53.2% 49.5%, rgba(182, 226, 255, 0.4), transparent 74%);
}
.orbital-shot[data-scene='core'].selected::after { animation-name: orbital-cupola-glow; animation-duration: 5s; }

.orbital-stage::after {
  content: '';
  background:
    linear-gradient(180deg, rgba(3, 5, 9, 0.62) 0%, transparent 15%, transparent 82%, rgba(3, 5, 9, 0.88) 100%),
    linear-gradient(90deg, transparent 50%, rgba(3, 5, 9, 0.72) 78%, rgba(3, 5, 9, 0.95) 100%);
  pointer-events: none;
}

.orbital-hud-overlay { z-index: 4; opacity: 0; transition: opacity 0.32s ease; }
.orbital-hud-overlay.is-visible { opacity: 1; }

.orbital-hud-reticle {
  position: absolute;
  display: flex;
  align-items: center;
  gap: 7px;
  transform: translate(-10px, -50%);
  transition: left 0.45s var(--ease-out), top 0.45s var(--ease-out);
}
.orbital-reticle-ring {
  position: relative;
  width: 18px;
  height: 18px;
  border: 1px solid rgba(176, 224, 255, 0.58);
  border-radius: 50%;
  flex-shrink: 0;
}
.orbital-reticle-ring::before {
  content: '';
  position: absolute;
  inset: 6px;
  border-radius: 50%;
  background: #d8f3ff;
  box-shadow: 0 0 8px #5ce1e6;
}
.orbital-reticle-line { width: 20px; height: 1px; background: linear-gradient(90deg, rgba(176, 224, 255, 0.65), transparent); }
.orbital-reticle-tag {
  padding: 3px 8px;
  border-radius: 4px;
  border-left: 2px solid #9cd4ff;
  background: rgba(4, 9, 17, 0.62);
  backdrop-filter: blur(8px);
  -webkit-backdrop-filter: blur(8px);
  font-family: 'JetBrains Mono', 'SFMono-Regular', Consolas, monospace;
  font-size: 11px;
  line-height: 1.35;
  letter-spacing: 0.04em;
  color: #e2f0ff;
  white-space: nowrap;
}
.orbital-reticle-tag small { display: block; font-size: 10px; color: #9bb4cf; }

.orbital-gallery {
  grid-area: 3 / 1;
  align-self: end;
  display: flex;
  flex-direction: column;
  gap: 11px;
  margin: 0 clamp(16px, 3.8vw, 72px) clamp(18px, 3svh, 34px) 0;
  z-index: 6;
}
.orbital-telemetry-strip {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 6px 14px;
  font-family: 'JetBrains Mono', 'SFMono-Regular', Consolas, monospace;
  font-size: 11px;
  letter-spacing: 0.05em;
  color: #a6bdd6;
  text-shadow: 0 1px 8px #000;
}
.orbital-telemetry-pill {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 2px 9px;
  border-radius: 999px;
  border: 1px solid rgba(132, 224, 188, 0.28);
  background: rgba(7, 22, 24, 0.72);
  color: #8bf2c9;
  font-weight: 600;
}
.orbital-telemetry-pill i {
  width: 6px;
  height: 6px;
  border-radius: 50%;
  background: #4ade80;
  box-shadow: 0 0 8px #4ade80;
  animation: orbital-beacon-pulse 2s ease-in-out infinite;
}
.orbital-telemetry-kv b { color: #eef5fc; font-weight: 600; }

.orbital-gallery-bar { display: flex; align-items: flex-end; justify-content: space-between; gap: 16px; }
.orbital-caption { text-shadow: 0 2px 12px #000; max-width: 440px; }
.orbital-caption-index {
  font-family: 'JetBrains Mono', Consolas, monospace;
  font-size: 10.5px;
  letter-spacing: 0.14em;
  color: #f3cb8e;
  text-transform: uppercase;
  margin-bottom: 3px;
}
.orbital-caption h2 { margin: 0; font-size: clamp(17px, 1.5vw, 26px); font-weight: 600; line-height: 1.3; color: #f4f7fb; }
.orbital-caption p:last-child { margin: 4px 0 0; color: #c8d4e3; font-size: 12.5px; line-height: 1.55; }

.orbital-chooser-wrap { display: flex; align-items: center; gap: 10px; }
.orbital-chooser { display: flex; align-items: center; gap: 8px; }

.orbital-view-btn {
  position: relative;
  overflow: hidden;
  width: clamp(60px, 5.6vw, 98px);
  height: clamp(40px, 3.7vw, 62px);
  padding: 0;
  border: 1px solid rgba(255, 255, 255, 0.24);
  border-radius: 7px;
  background: #070d16;
  cursor: pointer;
  transition: border-color 0.18s ease, box-shadow 0.18s ease, transform 0.18s ease;
}
.orbital-view-btn:active { transform: scale(0.97); }
.orbital-thumb-art {
  position: absolute;
  inset: 0;
  background-size: cover;
  background-position: 28% 50%;
  transform: scale(1.14);
  opacity: 0.66;
  transition: transform 0.35s var(--ease-out), opacity 0.22s ease;
}
.orbital-view-label {
  position: absolute;
  left: 5px;
  bottom: 4px;
  font-family: 'JetBrains Mono', Consolas, monospace;
  font-size: 10px;
  font-weight: 600;
  color: rgba(255, 255, 255, 0.9);
  text-shadow: 0 1px 4px #000;
  pointer-events: none;
}
.orbital-view-progress {
  position: absolute;
  left: 0;
  bottom: 0;
  height: 2.5px;
  width: 100%;
  background: #f3cb8e;
  transform-origin: left center;
  transform: scaleX(0);
  opacity: 0;
  pointer-events: none;
}
.orbital-view-btn[aria-pressed='true'] { border-color: #f3cb8e; box-shadow: 0 0 0 1px #f3cb8e, 0 8px 22px rgba(0, 0, 0, 0.6); }
.orbital-view-btn[aria-pressed='true'] .orbital-view-progress { opacity: 1; }
.orbital-view-btn:hover .orbital-thumb-art,
.orbital-view-btn[aria-pressed='true'] .orbital-thumb-art { opacity: 1; }
.orbital-view-btn:hover .orbital-thumb-art { transform: scale(1.2); }

.orbital-save-btn {
  min-height: 36px;
  padding: 0 12px;
  border-radius: 999px;
  border: 1px solid rgba(206, 226, 248, 0.3);
  background: rgba(10, 18, 30, 0.78);
  display: inline-flex;
  align-items: center;
  gap: 6px;
  font-size: 12px;
  font-weight: 500;
  color: #e2ecf7;
  text-decoration: none;
  white-space: nowrap;
}
.orbital-save-btn:hover { color: #fff; background: rgba(20, 32, 52, 0.9); }
.orbital-icon { width: 16px; height: 16px; fill: none; stroke: currentColor; stroke-linecap: round; stroke-linejoin: round; stroke-width: 1.75; }

@keyframes orbital-sunlight-breathe { from { opacity: 0.3; } to { opacity: 0.94; } }
@keyframes orbital-gateway-drift {
  from { transform: scale(1.045) translate3d(-1.3%, 0.8%, 0) rotate(-0.38deg); }
  to { transform: scale(1.17) translate3d(1.15%, -0.75%, 0) rotate(0.38deg); }
}
@keyframes orbital-relay-glide {
  from { transform: scale(1.045) translate3d(1.25%, 0.48%, 0) rotate(-0.22deg); }
  to { transform: scale(1.175) translate3d(-1.12%, -0.68%, 0) rotate(0.34deg); }
}
@keyframes orbital-core-drift {
  from { transform: scale(1.04) translate3d(0.95%, -0.45%, 0) rotate(-0.2deg); }
  to { transform: scale(1.15) translate3d(-1.02%, 0.6%, 0) rotate(0.28deg); }
}
@keyframes orbital-relay-glint { from { opacity: 0.22; transform: translate3d(-0.9%, 0, 0); } to { opacity: 0.95; transform: translate3d(0.9%, 0, 0); } }
@keyframes orbital-panel-sweep {
  0% { opacity: 0; transform: translate3d(-46%, 0, 0); }
  16%, 70% { opacity: 0.92; }
  100% { opacity: 0; transform: translate3d(48%, 0, 0); }
}
@keyframes orbital-cupola-glow { 0%, 100% { opacity: 0.26; transform: translate3d(0, 0.28%, 0); } 50% { opacity: 0.9; transform: translate3d(0.55%, -0.22%, 0); } }
@keyframes orbital-beacon-pulse { 0%, 100% { opacity: 0.45; transform: scale(0.88); } 50% { opacity: 1; transform: scale(1.08); } }

.orbital-gallery.is-immersive { grid-column: 1 / -1; margin-right: 0; }
.orbital-stage.is-immersive .orbital-framing { --plate-w: min(142vw, 170svh); top: 48.5%; left: calc(50% - var(--plate-w) * 0.335); }
.orbital-stage.is-immersive .orbital-shot {
  mask-image: linear-gradient(90deg, transparent 0%, #000 6%, #000 68%, transparent 88%);
  -webkit-mask-image: linear-gradient(90deg, transparent 0%, #000 6%, #000 68%, transparent 88%);
}
.orbital-stage.is-immersive::after { background: linear-gradient(180deg, rgba(3, 5, 9, 0.48) 0%, transparent 16%, transparent 82%, rgba(3, 5, 9, 0.84) 100%); }

.orbital-stage.is-paused .orbital-shot-art,
.orbital-stage.is-paused .orbital-shot::before,
.orbital-stage.is-paused .orbital-shot::after,
.orbital-gallery.is-paused .orbital-telemetry-pill i,
.orbital-stage.is-away .orbital-shot-art,
.orbital-stage.is-away .orbital-shot::before,
.orbital-stage.is-away .orbital-shot::after { animation-play-state: paused; }

@media (max-width: 1080px) and (min-width: 681px) {
  .orbital-framing { left: -3%; }
  .orbital-telemetry-kv.hide-sm { display: none; }
  .orbital-gallery { margin-right: 14px; margin-bottom: 14px; gap: 8px; }
  .orbital-gallery-bar { flex-wrap: wrap; gap: 10px; }
  .orbital-caption h2 { font-size: 17px; }
  .orbital-caption p:last-child { font-size: 12px; }
}

@media (max-width: 680px) {
  .orbital-stage { position: absolute; bottom: auto; height: calc(var(--art-height) + var(--head)); }
  .orbital-hud-overlay, .orbital-telemetry-kv.hide-sm { display: none; }
  .orbital-framing { width: calc(var(--art-height) * 16 / 9); top: auto; bottom: 0; left: max(-10vw, calc((100vw - var(--art-height) * 1.3) / 2)); transform: none; }
  .orbital-shot { mask-image: linear-gradient(90deg, transparent, #000 5%, #000 72%, transparent 92%); -webkit-mask-image: linear-gradient(90deg, transparent, #000 5%, #000 72%, transparent 92%); }
  .orbital-stage::after { background: linear-gradient(0deg, #030509 2%, rgba(3, 5, 9, 0.35) 28%, transparent 55%); }
  .orbital-gallery { width: 100%; margin: calc(var(--art-height) * 0.72) 0 0; gap: 8px; }
  .orbital-gallery-bar { flex-wrap: wrap; gap: 10px; }
  .orbital-stage.is-immersive { position: fixed; height: 100%; }
  .orbital-stage.is-immersive .orbital-framing { top: 45%; bottom: auto; transform: translateY(-50%); left: calc(50% - var(--plate-w) * 0.34); }
  .orbital-gallery.is-immersive { margin-top: auto; }
}
</style>
