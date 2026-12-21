<template>
  <div
    class="orbital-portal dark"
    :class="{ 'is-immersive': isImmersive }"
    :data-paused="String(isPaused)"
    :data-hud="String(hudEnabled)"
  >
    <!-- Top Aerospace Masthead -->
    <header class="orbital-mast">
      <router-link to="/home" class="orbital-identity">
        <span class="orbital-logo-shell">
          <img :src="siteLogo || '/xiaoming-logo.svg'" alt="Logo" class="h-full w-full object-contain" />
        </span>
        <span class="orbital-brand-text">
          <span class="orbital-wordmark">
            <span class="max-w-[12rem] truncate">{{ siteName }}</span>
            <span class="orbital-wordmark-tag">ORBITAL GATEWAY</span>
          </span>
          <span v-if="settingsLoaded" class="orbital-brand-sub truncate">{{ siteSubtitle }}</span>
        </span>
      </router-link>

      <div class="orbital-utilities" role="toolbar" :aria-label="isZh ? '轨道背景控制栏' : 'Orbital stage controls'">
        <router-link to="/home" class="orbital-utility hidden sm:inline-flex">
          {{ homeLabel }}
        </router-link>

        <span class="orbital-util-sep hidden sm:block" aria-hidden="true"></span>

        <button
          type="button"
          class="orbital-utility"
          data-testid="orbital-hud-toggle"
          :aria-pressed="hudEnabled ? 'true' : 'false'"
          :title="hudLabel"
          :aria-label="hudLabel"
          @click="hudEnabled = !hudEnabled"
        >
          <svg class="orbital-icon" viewBox="0 0 24 24" aria-hidden="true">
            <circle cx="12" cy="12" r="7.5" stroke-dasharray="3 2.5" />
            <circle cx="12" cy="12" r="2.2" />
            <path d="M12 2v3m0 14v3M2 12h3m14 0h3" />
          </svg>
          <span class="orbital-util-label">{{ hudLabel }}</span>
        </button>

        <button
          type="button"
          class="orbital-utility"
          data-testid="orbital-motion-toggle"
          :aria-pressed="isPaused ? 'true' : 'false'"
          :title="motionLabel"
          :aria-label="motionLabel"
          @click="isPaused = !isPaused"
        >
          <svg v-if="!isPaused" class="orbital-icon" viewBox="0 0 24 24" aria-hidden="true">
            <path d="M8.5 5.5v13m7-13v13" stroke-width="2.4" />
          </svg>
          <svg v-else class="orbital-icon" viewBox="0 0 24 24" aria-hidden="true">
            <path d="M6.5 4.8 19 12 6.5 19.2Z" />
          </svg>
          <span class="orbital-util-label">{{ motionLabel }}</span>
        </button>

        <button
          type="button"
          class="orbital-utility"
          data-testid="orbital-immersive-toggle"
          aria-controls="orbital-access-panel"
          :aria-pressed="isImmersive ? 'true' : 'false'"
          :title="immersiveLabel"
          :aria-label="immersiveLabel"
          @click="toggleImmersive"
        >
          <svg v-if="!isImmersive" class="orbital-icon" viewBox="0 0 24 24" aria-hidden="true">
            <path d="M4 9V4h5m6 0h5v5M9 20H4v-5m16 0v5h-5" />
          </svg>
          <svg v-else class="orbital-icon" viewBox="0 0 24 24" aria-hidden="true">
            <path d="M9 4v5H4m16 0h-5V4M4 15h5v5m6 0v-5h5" />
          </svg>
          <span class="orbital-util-label">{{ immersiveLabel }}</span>
        </button>

        <span class="orbital-util-sep" aria-hidden="true"></span>

        <div class="orbital-locale-wrap">
          <LocaleSwitcher />
        </div>
      </div>
    </header>

    <!-- Photorealistic Dynamic Orbital Space Station Stage & Scene Switcher -->
    <OrbitalStationStage
      :active-scene-index="activeSceneIndex"
      :paused="isPaused"
      :hud-enabled="hudEnabled"
      :immersive="isImmersive"
      :is-zh="isZh"
      @select-scene="handleSelectScene"
      @exit-immersive="isImmersive = false"
    />

    <!-- Right-Side Smoked-Sapphire Glass Authentication Surface -->
    <section
      id="orbital-access-panel"
      class="orbital-access"
      :aria-hidden="isImmersive ? 'true' : 'false'"
    >
      <div class="orbital-card-eyebrow">
        <i></i>
        <span>{{ gatewayBadgeLabel }}</span>
      </div>

      <div class="orbital-slot-body">
        <slot />
      </div>

      <div v-if="$slots.footer" class="orbital-card-footer">
        <slot name="footer" />
      </div>

      <div class="orbital-copyright">
        &copy; {{ currentYear }} {{ siteName }}. All rights reserved.
      </div>
    </section>
  </div>
</template>

<script setup lang="ts">
/**
 * [INPUT]: depends on i18n from @/i18n, useAppStore from @/stores, sanitizeUrl from @/utils/url, LocaleSwitcher, and OrbitalStationStage
 * [OUTPUT]: renders the orbital space station authentication shell with dynamic multi-angle background, masthead controls, and smoked-glass card slot
 * [POS]: shared authentication layout wrapper for login/register/reset/callback views under components/layout
 * [PROTOCOL]: Update this header on change, then check GEMINI.md
 */
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { i18n } from '@/i18n'
import { useAppStore } from '@/stores'
import { sanitizeUrl } from '@/utils/url'
import LocaleSwitcher from '@/components/common/LocaleSwitcher.vue'
import OrbitalStationStage from './OrbitalStationStage.vue'

const locale = i18n.global.locale
const appStore = useAppStore()

const activeSceneIndex = ref(0)
const isPaused = ref(
  typeof window !== 'undefined' && typeof window.matchMedia === 'function'
    ? window.matchMedia('(prefers-reduced-motion: reduce)').matches
    : false,
)
const hudEnabled = ref(false)
const isImmersive = ref(false)

const isZh = computed(() => String(locale.value || 'zh').toLowerCase().startsWith('zh'))
const homeLabel = computed(() => (isZh.value ? '首页' : 'Home'))
const hudLabel = computed(() => (isZh.value ? '靶标遥测' : 'HUD'))
const motionLabel = computed(() => {
  if (isPaused.value) {
    return isZh.value ? '继续轨道' : 'Resume Orbit'
  }
  return isZh.value ? '暂停轨道' : 'Pause Orbit'
})
const immersiveLabel = computed(() => {
  if (isImmersive.value) {
    return isZh.value ? '退出观景' : 'Exit View'
  }
  return isZh.value ? '观景模式' : 'Cupola View'
})
const gatewayBadgeLabel = computed(() =>
  isZh.value ? 'SUB2API GATEWAY · 节点就绪' : 'SUB2API GATEWAY · ONLINE',
)

const siteName = computed(() => appStore.siteName || '小明 API')
const siteLogo = computed(() =>
  sanitizeUrl(appStore.siteLogo || '/xiaoming-logo.svg', {
    allowRelative: true,
    allowDataUrl: true,
  }),
)
const siteSubtitle = computed(
  () =>
    appStore.cachedPublicSettings?.site_subtitle ||
    (isZh.value ? '统一模型接入与在轨算力调度中心' : 'Unified AI Model Gateway & Usage Console'),
)
const settingsLoaded = computed(() => appStore.publicSettingsLoaded)
const currentYear = computed(() => new Date().getFullYear())

let motionMediaQuery: MediaQueryList | null = null

function handleReducedMotionChange(event: MediaQueryListEvent): void {
  isPaused.value = event.matches
}

function handleSelectScene(index: number): void {
  activeSceneIndex.value = index
}

function toggleImmersive(): void {
  isImmersive.value = !isImmersive.value
}

onMounted(() => {
  appStore.fetchPublicSettings()
  if (typeof window !== 'undefined' && typeof window.matchMedia === 'function') {
    motionMediaQuery = window.matchMedia('(prefers-reduced-motion: reduce)')
    isPaused.value = motionMediaQuery.matches
    if (typeof motionMediaQuery.addEventListener === 'function') {
      motionMediaQuery.addEventListener('change', handleReducedMotionChange)
    }
  }
})

onBeforeUnmount(() => {
  if (motionMediaQuery && typeof motionMediaQuery.removeEventListener === 'function') {
    motionMediaQuery.removeEventListener('change', handleReducedMotionChange)
  }
})
</script>

<style scoped>
.orbital-portal {
  --night: #030509;
  --paper: #f4f7fb;
  --muted: #a4b4c7;
  --accent: #f3cb8e;
  --accent-hover: #ffdfad;
  --accent-ink: #1c1306;
  --cool: #9cd4ff;
  --cyan: #5ce1e6;
  --edge: rgba(206, 226, 248, 0.16);
  --ease-out: cubic-bezier(0.19, 1, 0.22, 1);
  --gutter: clamp(24px, 4.2vw, 90px);
  --panel: clamp(360px, 30.5vw, 452px);
  --side: calc(100vw - var(--panel) - var(--gutter));
  --plate-w: min(calc(var(--side) * 1.5), 174svh, 104vw);
  --bar: clamp(64px, 8.8svh, 96px);
  color-scheme: dark;
  isolation: isolate;
  position: relative;
  overflow-x: clip;
  display: grid;
  grid-template: var(--bar) minmax(min-content, 1fr) auto / minmax(0, 1fr) var(--panel);
  min-height: 100vh;
  min-height: 100svh;
  padding-inline: var(--gutter);
  background: radial-gradient(ellipse 64% 56% at 16% 52%, rgba(16, 30, 52, 0.45) 0%, transparent 76%), var(--night);
  color: var(--paper);
}

/* ==================== Top Masthead ==================== */
.orbital-mast {
  grid-area: 1 / 1 / 2 / -1;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  z-index: 20;
}

.orbital-identity {
  display: inline-flex;
  align-items: center;
  gap: 11px;
  min-width: 0;
  color: var(--paper);
  text-decoration: none;
}

.orbital-logo-shell {
  width: 36px;
  height: 36px;
  border-radius: 10px;
  padding: 2px;
  background: rgba(255, 255, 255, 0.08);
  border: 1px solid rgba(255, 255, 255, 0.16);
  box-shadow: 0 10px 24px rgba(15, 58, 168, 0.42);
  display: flex;
  align-items: center;
  justify-content: center;
  overflow: hidden;
  flex-shrink: 0;
}

.orbital-brand-text {
  display: flex;
  flex-direction: column;
  gap: 2px;
  min-width: 0;
}

.orbital-wordmark {
  display: flex;
  align-items: center;
  gap: 8px;
  font-size: clamp(14px, 1.15vw, 18px);
  font-weight: 700;
  letter-spacing: 0.03em;
  white-space: nowrap;
}

.orbital-wordmark-tag {
  font-family: 'JetBrains Mono', Consolas, monospace;
  font-size: 10px;
  font-weight: 600;
  letter-spacing: 0.13em;
  padding: 2px 6px;
  border-radius: 4px;
  border: 1px solid rgba(156, 212, 255, 0.26);
  background: rgba(14, 30, 52, 0.65);
  color: var(--cool);
}

.orbital-brand-sub {
  font-size: 11px;
  letter-spacing: 0.04em;
  color: var(--muted);
  max-width: 24rem;
}

.orbital-utilities {
  display: flex;
  align-items: center;
  gap: 4px;
  padding: 4px 6px;
  border-radius: 999px;
  border: 1px solid var(--edge);
  background: rgba(8, 13, 22, 0.64);
  backdrop-filter: blur(16px);
  -webkit-backdrop-filter: blur(16px);
}

.orbital-utility {
  min-height: 34px;
  padding: 0 11px;
  border-radius: 999px;
  border: none;
  background: transparent;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 6px;
  font-size: 12px;
  font-weight: 500;
  text-decoration: none;
  color: #c6d3e3;
  white-space: nowrap;
  cursor: pointer;
  transition: color 0.18s ease, background-color 0.18s ease;
}

.orbital-utility:hover {
  color: #fff;
  background: rgba(255, 255, 255, 0.08);
}

.orbital-utility[aria-pressed='true'] {
  color: var(--paper);
  background: rgba(156, 212, 255, 0.16);
}

.orbital-util-sep {
  width: 1px;
  height: 14px;
  background: var(--edge);
}

.orbital-icon {
  width: 16px;
  height: 16px;
  fill: none;
  stroke: currentColor;
  stroke-linecap: round;
  stroke-linejoin: round;
  stroke-width: 1.75;
  flex-shrink: 0;
}

/* ==================== Right Smoked-Sapphire Access Panel ==================== */
.orbital-access {
  grid-area: 2 / 2 / 4 / 3;
  align-self: center;
  margin-block: 8px clamp(16px, 2.8svh, 30px);
  position: relative;
  padding: clamp(22px, 2.3vw, 34px) clamp(20px, 2.2vw, 34px) 20px;
  border-radius: 20px;
  border: 1px solid var(--edge);
  background: linear-gradient(145deg, rgba(15, 22, 34, 0.85) 0%, rgba(6, 10, 18, 0.94) 74%);
  box-shadow:
    0 28px 76px rgba(0, 0, 0, 0.72),
    inset 0 1px 0 rgba(255, 255, 255, 0.12);
  backdrop-filter: blur(24px) saturate(1.3);
  -webkit-backdrop-filter: blur(24px) saturate(1.3);
  transition: opacity 0.34s ease, transform 0.56s var(--ease-out), visibility 0.34s ease;
  z-index: 10;
}

.orbital-access::before {
  content: '';
  position: absolute;
  top: -1px;
  left: 24px;
  right: 24px;
  height: 1px;
  background: linear-gradient(90deg, transparent, rgba(243, 203, 142, 0.55), rgba(156, 212, 255, 0.55), transparent);
  pointer-events: none;
}

.orbital-portal.is-immersive .orbital-access {
  visibility: hidden;
  opacity: 0;
  transform: translateX(28px);
  pointer-events: none;
}

.orbital-card-eyebrow {
  display: inline-flex;
  align-items: center;
  gap: 7px;
  padding: 3px 10px;
  border-radius: 999px;
  border: 1px solid rgba(156, 212, 255, 0.2);
  background: rgba(15, 27, 45, 0.65);
  font-family: 'JetBrains Mono', Consolas, monospace;
  font-size: 10.5px;
  letter-spacing: 0.08em;
  color: var(--cool);
  margin-bottom: 14px;
}

.orbital-card-eyebrow i {
  width: 6px;
  height: 6px;
  border-radius: 50%;
  background: var(--cyan);
  box-shadow: 0 0 8px var(--cyan);
}

.orbital-card-footer {
  margin-top: 16px;
  padding-top: 14px;
  border-top: 1px solid var(--edge);
  text-align: center;
  font-size: 13px;
}

.orbital-copyright {
  margin-top: 14px;
  text-align: center;
  font-size: 11.5px;
  color: rgba(164, 180, 199, 0.62);
}

/* ==================== Deep Form & OAuth Surface Adaptation ==================== */
.orbital-access :deep(.space-y-6 > .text-center:first-child) {
  text-align: left;
}

.orbital-access :deep(.input-label) {
  color: #e3eaf3;
  font-size: 13.5px;
  font-weight: 500;
}

.orbital-access :deep(.input) {
  min-height: 46px;
  border-radius: 10px;
  border-color: rgba(132, 156, 184, 0.28);
  background-color: rgba(5, 10, 18, 0.76);
  color: var(--paper);
  caret-color: var(--accent);
}

.orbital-access :deep(.input::placeholder) {
  color: #6f8094;
}

.orbital-access :deep(.input:hover:not(:disabled)) {
  border-color: rgba(156, 184, 214, 0.48);
}

.orbital-access :deep(.input:focus) {
  border-color: var(--cool);
  background-color: rgba(8, 15, 26, 0.94);
  box-shadow: 0 0 0 3px rgba(156, 212, 255, 0.15);
}

.orbital-access :deep(.input.input-error) {
  border-color: #f28b82;
}

.orbital-access :deep(.btn-primary) {
  min-height: 46px;
  border-radius: 10px;
  background: var(--accent);
  color: var(--accent-ink);
  font-weight: 650;
  letter-spacing: 0.02em;
  box-shadow: 0 12px 26px -10px rgba(243, 203, 142, 0.48);
}

.orbital-access :deep(.btn-primary:hover:not(:disabled)) {
  background: var(--accent-hover);
  color: var(--accent-ink);
}

.orbital-access :deep(.btn-primary svg) {
  color: var(--accent-ink);
}

.orbital-access :deep(.btn-secondary) {
  border-radius: 10px;
  border-color: rgba(148, 174, 204, 0.24);
  background: rgba(11, 18, 30, 0.72);
  color: #e2ecf7;
}

.orbital-access :deep(.btn-secondary:hover:not(:disabled)) {
  border-color: rgba(156, 212, 255, 0.46);
  background: rgba(20, 32, 52, 0.86);
  color: #fff;
}

.orbital-access :deep(a.text-primary-600),
.orbital-card-footer :deep(a.text-primary-600) {
  color: var(--cool);
}

.orbital-access :deep(a.text-primary-600:hover),
.orbital-card-footer :deep(a.text-primary-600:hover) {
  color: #fff;
  text-decoration: underline;
  text-underline-offset: 4px;
}

.orbital-locale-wrap :deep(> div > button) {
  border-radius: 999px;
  padding: 5px 9px;
  font-size: 12px;
  color: #c6d3e3;
}

.orbital-locale-wrap :deep(> div > button:hover) {
  background: rgba(255, 255, 255, 0.08);
  color: #fff;
}

/* ==================== Responsive Breakpoints ==================== */
@media (max-width: 1080px) and (min-width: 681px) {
  .orbital-portal {
    --gutter: 18px;
    --panel: clamp(304px, 41vw, 376px);
    --plate-w: min(calc(var(--side) * 1.62), 165svh, 112vw);
    --bar: 58px;
  }
  .orbital-brand-sub { display: none; }
  .orbital-access { padding: 20px 18px 16px; }
}

@media (max-width: 680px) {
  .orbital-portal {
    --gutter: 16px;
    --art-height: min(70vw, 36svh, 290px);
    --head: calc(54px + env(safe-area-inset-top));
    display: flex;
    flex-direction: column;
    align-items: center;
    padding-bottom: calc(20px + env(safe-area-inset-bottom));
  }
  .orbital-mast {
    width: 100%;
    height: var(--head);
    flex-shrink: 0;
  }
  .orbital-brand-sub,
  .orbital-wordmark-tag,
  .orbital-util-label,
  .orbital-util-sep {
    display: none;
  }
  .orbital-utility {
    padding: 0 9px;
  }
  .orbital-access {
    width: min(100%, 440px);
    margin-top: 12px;
    padding: 20px 18px 16px;
  }
  .orbital-portal.is-immersive .orbital-access {
    display: none;
  }
}
</style>
