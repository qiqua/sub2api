<!--
 * [INPUT]: 依赖 HomeView 传入的站点品牌配置、登录状态、API 地址及深色模式状态，使用 LocaleSwitcher 与 Icon 组件
 * [OUTPUT]: 对外提供默认公共落地页组件 YuyuLanding 与 toggle-theme 主题切换事件
 * [POS]: 位于 components/home 的核心公共门户渲染器，提供 SPA 路由跳转、SDK 示例复制、多语言与深浅色切换
 * [PROTOCOL]: Update this header on change, then check GEMINI.md
-->
<template>
  <div class="yuyu-landing" data-testid="yuyu-landing">
    <header class="yuyu-header">
      <a class="yuyu-brand" href="#top" aria-label="首页">
        <img :src="siteLogo || '/xiaoming-logo.svg'" :alt="`${siteName} 标志`" class="yuyu-brand-logo" />
        <span class="yuyu-brand-name">{{ siteName }}</span>
      </a>

      <nav class="yuyu-nav" aria-label="首页导航">
        <button
          class="yuyu-menu-toggle"
          type="button"
          :aria-expanded="mobileMenuOpen"
          aria-controls="home-navigation"
          @click="mobileMenuOpen = !mobileMenuOpen"
        >
          <span>{{ mobileMenuOpen ? '收起' : '菜单' }}</span>
          <Icon :name="mobileMenuOpen ? 'x' : 'menu'" size="sm" aria-hidden="true" />
        </button>
        <div id="home-navigation" class="yuyu-nav-links" :class="{ 'is-open': mobileMenuOpen }">
          <a href="#integration-section" @click="closeMobileMenu">接入方式</a>
          <a href="#models-section" @click="closeMobileMenu">模型与价格</a>
          <a href="#features-section" @click="closeMobileMenu">平台能力</a>
          <a href="#faq-section" @click="closeMobileMenu">常见问题</a>
          <router-link v-if="showPublicTransitEntry" to="/public/transit" @click="closeMobileMenu">公开资料</router-link>
          <router-link v-if="showModelPlazaEntry" to="/model-plaza" @click="closeMobileMenu">模型广场</router-link>
        </div>
      </nav>

      <div class="yuyu-header-actions">
        <LocaleSwitcher />
        <button
          type="button"
          class="yuyu-icon-button"
          :title="effectiveDark ? '切换浅色模式' : '切换深色模式'"
          :aria-label="effectiveDark ? '切换浅色模式' : '切换深色模式'"
          @click="handleToggleTheme"
        >
          <Icon :name="effectiveDark ? 'sun' : 'moon'" size="sm" />
        </button>
        <a v-if="effectiveDocsUrl" class="yuyu-text-button" :href="effectiveDocsUrl" target="_blank" rel="noopener noreferrer">API 文档</a>
        <router-link class="yuyu-outline-button" :to="authHref">{{ isAuthenticated ? '控制台' : '登录' }}</router-link>
        <router-link class="yuyu-primary-button yuyu-header-cta" :to="loginHref">{{ isAuthenticated ? '进入控制台' : '创建 API Key' }}</router-link>
      </div>
    </header>

    <main id="top">
      <section id="hero-section" class="yuyu-hero">
        <div class="yuyu-hero-copy">
          <p class="yuyu-eyebrow">{{ siteName }} · 模型中转服务</p>
          <h1>{{ siteName }}<br /><span>一个接口，接入多种模型。</span></h1>
          <p class="yuyu-hero-subtitle">{{ siteSubtitle }}</p>
          <p class="yuyu-hero-description">保留现有 OpenAI SDK，只需配置 API 地址和密钥，即可通过控制台选择模型线路并查看用量。</p>
          <div class="yuyu-hero-actions">
            <router-link class="yuyu-primary-button" :to="loginHref">{{ isAuthenticated ? '打开控制台' : '创建 API Key' }}</router-link>
            <a class="yuyu-secondary-button" href="#integration-section">查看接入代码</a>
          </div>
          <div class="yuyu-hero-meta"><span>OpenAI SDK 兼容</span><span>按量记录用量</span><span>密钥独立管理</span></div>
        </div>

        <div class="yuyu-hero-visual" aria-label="OpenAI 兼容 API 请求示例">
          <div class="yuyu-hero-console terminal-container">
            <div class="yuyu-window-bar"><span aria-hidden="true"></span><span aria-hidden="true"></span><span aria-hidden="true"></span><small>request example</small><b>示例</b></div>
            <div class="yuyu-console-content">
              <div class="yuyu-console-line"><i class="line-number">01</i><span class="syntax-key">POST</span> <span>/v1/chat/completions</span></div>
              <div class="yuyu-console-line"><i class="line-number">02</i><span class="syntax-muted">Authorization:</span> <span class="syntax-value">Bearer YOUR_API_KEY</span></div>
              <div class="yuyu-console-line"><i class="line-number">03</i><span class="syntax-muted">model:</span> <span class="syntax-value">your-model-name</span></div>
              <div class="yuyu-console-divider"></div>
              <div class="yuyu-console-line"><i class="line-number">04</i><span class="syntax-muted">messages:</span> <span class="syntax-value">[{ role: "user", ... }]</span></div>
              <div class="yuyu-console-line"><i class="line-number">05</i><span class="syntax-muted">stream:</span> <span class="syntax-value">true</span></div>
              <p class="yuyu-example-note">字段仅用于展示请求结构，不会发送真实请求。</p>
            </div>
          </div>
          <div class="yuyu-hero-brand-mark"><img :src="siteLogo || '/xiaoming-logo.svg'" :alt="`${siteName} 标志`" /><span>统一 API 入口</span></div>
        </div>
      </section>

      <section class="yuyu-trust-strip" aria-label="平台接入能力">
        <span>控制台可管理</span>
        <div class="yuyu-provider-list"><span>API 密钥</span><span>模型分组</span><span>用量记录</span><span>渠道状态</span></div>
      </section>

      <section id="integration-section" class="yuyu-section yuyu-integration-section">
        <div class="yuyu-section-heading yuyu-section-heading-row">
          <div><p class="yuyu-eyebrow">接入文档</p><h2>把 API 地址接入现有 SDK。</h2><p>使用控制台创建的密钥；模型名称和 API 地址请以你的站点配置为准。</p></div>
          <button class="yuyu-copy-button" type="button" @click="copyCode">{{ copied ? '已复制' : '复制代码' }}</button>
        </div>
        <div class="yuyu-code-panel">
          <div class="yuyu-code-panel-head"><span class="yuyu-code-panel-label">SDK 示例</span><div class="yuyu-code-tabs"><button type="button" :class="{ 'is-active': codeLanguage === 'js' }" @click="codeLanguage = 'js'">Node.js</button><button type="button" :class="{ 'is-active': codeLanguage === 'py' }" @click="codeLanguage = 'py'">Python</button></div></div>
          <pre><code>{{ activeCode }}</code></pre>
        </div>
      </section>

      <section v-if="showModelPlazaEntry" id="models-section" class="yuyu-section yuyu-models-section">
        <div class="yuyu-section-heading yuyu-section-heading-row"><div><p class="yuyu-eyebrow">模型目录</p><h2>按分组查看可用模型和价格。</h2><p>模型、计费方式和价格以模型广场的当前配置为准。</p></div><router-link class="yuyu-secondary-button" to="/model-plaza">打开模型广场</router-link></div>
        <div class="yuyu-model-preview">
          <div><span class="yuyu-model-preview-index">01</span><h3>筛选模型</h3><p>按平台、分组和模型名称缩小列表。</p></div>
          <div><span class="yuyu-model-preview-index">02</span><h3>核对计费</h3><p>查看当前分组的实际价格与官方参考价。</p></div>
          <div><span class="yuyu-model-preview-index">03</span><h3>复制模型名</h3><p>将目录中的模型 ID 用于 SDK 请求。</p></div>
        </div>
      </section>

      <section id="features-section" class="yuyu-section yuyu-features-section">
        <div class="yuyu-section-heading"><p class="yuyu-eyebrow">控制台</p><h2>请求配置和用量记录放在一处。</h2></div>
        <div class="yuyu-feature-grid"><article v-for="feature in features" :key="feature.title" class="yuyu-feature-card"><span class="yuyu-feature-number">{{ feature.number }}</span><h3>{{ feature.title }}</h3><p>{{ feature.description }}</p></article></div>
      </section>

      <section id="faq-section" class="yuyu-section yuyu-faq-section">
        <div class="yuyu-section-heading"><p class="yuyu-eyebrow">帮助</p><h2>接入前常见问题。</h2></div>
        <div class="yuyu-faq-list"><article v-for="(item, index) in faqs" :key="item.question" class="yuyu-faq-item" :class="{ 'is-open': openFaq === index }"><button type="button" :aria-expanded="openFaq === index" @click="openFaq = openFaq === index ? -1 : index"><span>{{ item.question }}</span><b aria-hidden="true">{{ openFaq === index ? '−' : '+' }}</b></button><div v-if="openFaq === index" class="yuyu-faq-answer"><p>{{ item.answer }}</p></div></article></div>
      </section>

      <section class="yuyu-cta-section"><div><p class="yuyu-eyebrow">下一步</p><h2>从一把 API Key 开始。</h2><p>创建密钥后，在 SDK 中设置 API 地址、密钥和模型名。</p></div><router-link class="yuyu-primary-button" :to="loginHref">{{ isAuthenticated ? '打开控制台' : '前往登录' }}</router-link></section>
    </main>

    <footer class="yuyu-footer"><div class="yuyu-footer-brand"><img :src="siteLogo || '/xiaoming-logo.svg'" :alt="`${siteName} 标志`" /><div><b>{{ siteName }}</b><p>统一模型接入与用量工作台</p></div></div><nav aria-label="页脚导航"><a href="#integration-section">接入代码</a><router-link v-if="showPublicTransitEntry" to="/public/transit">公开资料</router-link><a v-if="showModelPlazaEntry" href="#models-section">模型目录</a><a href="#faq-section">常见问题</a><a v-if="effectiveDocsUrl" :href="effectiveDocsUrl" target="_blank" rel="noopener noreferrer">API 文档</a></nav><small>&copy; {{ currentYear }} {{ siteName }}</small></footer>
  </div>
</template>

<script setup lang="ts">
/**
 * [INPUT]: 接收站点名称、Logo、副标题、文档链接、公开资料与模型广场开关等门户属性
 * [OUTPUT]: 渲染「小明 API」默认公开落地页（含 SDK 接入代码切换、模型目录、语言切换、平台能力与 FAQ）
 * [POS]: components/home 的默认品牌首页组件，由 HomeView 承载
 * [PROTOCOL]: Update this header on change, then check GEMINI.md
 */
import { computed, onBeforeUnmount, ref } from 'vue'
import LocaleSwitcher from '@/components/common/LocaleSwitcher.vue'
import Icon from '@/components/icons/Icon.vue'

export interface YuyuLandingProps {
  siteName?: string
  siteLogo?: string
  siteSubtitle?: string
  isAuthenticated?: boolean
  dashboardPath?: string
  loginPath?: string
  loginHref?: string
  docsUrl?: string
  docUrl?: string
  showModelPlazaEntry?: boolean
  showPublicTransitEntry?: boolean
  apiBaseUrl?: string
  isDark?: boolean
}

const props = withDefaults(defineProps<YuyuLandingProps>(), {
  siteName: '小明 API',
  siteSubtitle: '统一模型接入与用量工作台',
  siteLogo: '/xiaoming-logo.svg',
  isAuthenticated: false,
  dashboardPath: '/dashboard',
  loginPath: '/login',
  loginHref: '',
  docsUrl: '',
  docUrl: '',
  showModelPlazaEntry: false,
  showPublicTransitEntry: false,
  apiBaseUrl: '',
  isDark: undefined,
})

const emit = defineEmits<{ (e: 'toggle-theme'): void }>()
const localDark = ref(typeof document !== 'undefined' && document.documentElement.classList.contains('dark'))
const effectiveDark = computed(() => props.isDark ?? localDark.value)

function handleToggleTheme() {
  if (props.isDark !== undefined) {
    emit('toggle-theme')
    return
  }
  localDark.value = !localDark.value
  document.documentElement.classList.toggle('dark', localDark.value)
  localStorage.setItem('theme', localDark.value ? 'dark' : 'light')
}

const mobileMenuOpen = ref(false)
const codeLanguage = ref<'js' | 'py'>('js')
const copied = ref(false)
const openFaq = ref(-1)
const effectiveDocsUrl = computed(() => props.docsUrl || props.docUrl)
const authHref = computed(() => props.isAuthenticated ? props.dashboardPath : props.loginPath)
const loginHref = computed(() => props.loginHref || authHref.value)
const currentYear = new Date().getFullYear()

const configuredBaseUrl = computed(() => {
  const configured = String(props.apiBaseUrl || '').trim().replace(/\/$/, '')
  return configured ? (/\/v1$/i.test(configured) ? configured : `${configured}/v1`) : ''
})
const displayedBaseUrl = computed(() => configuredBaseUrl.value || 'YOUR_API_BASE_URL/v1')

const features = [
  { number: '01', title: 'API 密钥', description: '按项目创建密钥，在控制台调整启停和访问范围。' },
  { number: '02', title: '模型分组', description: '为密钥选择可用分组，并按站点配置使用模型线路。' },
  { number: '03', title: '用量记录', description: '查询请求时间、模型、Token 用量和计费金额。' },
  { number: '04', title: '请求排查', description: '查看渠道状态与请求记录，定位失败请求。' },
]

const faqs = [
  { question: '如何接入 OpenAI SDK？', answer: '创建 API Key 后，在 SDK 中配置站点提供的 API 地址和密钥，再选择控制台可用的模型名称。' },
  { question: '模型和价格在哪里看？', answer: '站点启用模型广场后，可按平台和分组查看模型、实际价格与官方参考价格。具体信息以当前页面配置为准。' },
  { question: '在哪里查看请求用量？', answer: '登录后打开控制台的用量记录，可按时间筛选请求及对应的 Token 和计费数据。' },
]

const codeSnippets = computed(() => ({
  js: `import OpenAI from 'openai'\n\nconst client = new OpenAI({\n  apiKey: process.env.API_KEY,\n  baseURL: '${displayedBaseUrl.value}',\n})\n\nconst completion = await client.chat.completions.create({\n  model: 'YOUR_MODEL_NAME',\n  messages: [{ role: 'user', content: 'Hello' }],\n})`,
  py: `import os\nfrom openai import OpenAI\n\nclient = OpenAI(\n    api_key=os.environ['API_KEY'],\n    base_url='${displayedBaseUrl.value}',\n)\n\ncompletion = client.chat.completions.create(\n    model='YOUR_MODEL_NAME',\n    messages=[{'role': 'user', 'content': 'Hello'}],\n)`,
}))
const activeCode = computed(() => codeSnippets.value[codeLanguage.value])

function closeMobileMenu() {
  mobileMenuOpen.value = false
}

let copyTimer: number | undefined

async function copyCode() {
  try {
    await navigator.clipboard.writeText(activeCode.value)
    copied.value = true
    if (copyTimer !== undefined) window.clearTimeout(copyTimer)
    copyTimer = window.setTimeout(() => {
      copied.value = false
      copyTimer = undefined
    }, 1800)
  } catch {
    copied.value = false
  }
}

onBeforeUnmount(() => {
  if (copyTimer !== undefined) {
    window.clearTimeout(copyTimer)
    copyTimer = undefined
  }
})
</script>

<style scoped>
.yuyu-landing {
  --brand: #2454ff;
  --brand-dark: #173bbd;
  --cyan: #24b8ae;
  --ink: #101828;
  --muted: #526074;
  --line: #dfe5ed;
  --surface: #fff;
  min-height: 100vh;
  color: var(--ink);
  background: #f6f8fb;
  font-family: 'Noto Sans SC', ui-sans-serif, system-ui, -apple-system, BlinkMacSystemFont, 'Segoe UI', sans-serif;
}
.yuyu-landing *, .yuyu-landing *::before, .yuyu-landing *::after { box-sizing: border-box; }
.yuyu-header { position: relative; z-index: 3; display: flex; align-items: center; gap: 24px; width: min(1180px, calc(100% - 48px)); margin: 0 auto; padding: 18px 0; }
.yuyu-brand { display: inline-flex; flex-shrink: 0; align-items: center; gap: 10px; color: var(--ink); text-decoration: none; white-space: nowrap; }
.yuyu-brand-logo { width: 38px; height: 38px; border-radius: 10px; object-fit: contain; }
.yuyu-brand-name { font-size: 15px; font-weight: 750; }
.yuyu-nav { min-width: 0; margin-left: auto; }
.yuyu-menu-toggle { display: none; }
.yuyu-nav-links { display: flex; align-items: center; gap: clamp(12px, 1.8vw, 24px); }
.yuyu-nav-links a, .yuyu-header a { color: #46566d; font-size: 13px; font-weight: 650; text-decoration: none; transition: color .18s ease, background-color .18s ease; }
.yuyu-nav-links a:hover, .yuyu-header a:hover { color: var(--brand); }
.yuyu-header-actions { display: flex; flex-shrink: 0; align-items: center; gap: 8px; }
.yuyu-text-button { min-height: 42px; padding: 10px 4px; }
.yuyu-outline-button, .yuyu-primary-button, .yuyu-secondary-button, .yuyu-copy-button, .yuyu-icon-button { display: inline-flex; min-height: 44px; align-items: center; justify-content: center; gap: 8px; border-radius: 7px; cursor: pointer; font: inherit; font-size: 13px; font-weight: 700; text-decoration: none; transition: transform .18s ease, border-color .18s ease, background-color .18s ease, color .18s ease; }
.yuyu-icon-button { width: 40px; min-height: 40px; padding: 0; border: 1px solid #d2dbe8; background: #fff; color: #26364d; }
.yuyu-icon-button:hover { border-color: #a7b7ce; background: #f4f7fb; }
.yuyu-outline-button { padding: 9px 13px; border: 1px solid #d2dbe8; background: #fff; color: #26364d !important; }
.yuyu-primary-button { padding: 11px 17px; border: 1px solid var(--brand); background: var(--brand); color: #fff !important; }
.yuyu-primary-button:hover { transform: translateY(-1px); background: var(--brand-dark); }
.yuyu-primary-button:active, .yuyu-secondary-button:active, .yuyu-outline-button:active { transform: translateY(1px); }
.yuyu-secondary-button { padding: 10px 16px; border: 1px solid #d2dbe8; background: #fff; color: #26364d !important; }
.yuyu-secondary-button:hover, .yuyu-outline-button:hover { border-color: #a7b7ce; background: #f4f7fb; }
.yuyu-primary-button:focus-visible, .yuyu-secondary-button:focus-visible, .yuyu-outline-button:focus-visible, .yuyu-copy-button:focus-visible, .yuyu-menu-toggle:focus-visible, .yuyu-nav-links a:focus-visible, .yuyu-faq-item button:focus-visible, .yuyu-code-tabs button:focus-visible { outline: 3px solid #0c7f9c; outline-offset: 3px; }
.yuyu-hero { display: grid; grid-template-columns: minmax(0, 1.05fr) minmax(390px, .85fr); align-items: center; gap: clamp(40px, 7vw, 92px); width: min(1180px, calc(100% - 48px)); min-height: 610px; margin: 0 auto; padding: 62px 0 74px; }
.yuyu-hero-copy { min-width: 0; }
.yuyu-eyebrow { margin: 0 0 16px; color: var(--brand); font-size: 12px; font-weight: 750; }
.yuyu-hero h1 { max-width: 690px; margin: 0; color: #0d1728; font-size: clamp(40px, 4.8vw, 66px); font-weight: 820; line-height: 1.12; text-wrap: balance; }
.yuyu-hero h1 span { display: inline-block; margin-top: 5px; color: var(--brand); }
.yuyu-hero-subtitle { max-width: 560px; margin: 22px 0 8px; color: #25364e; font-size: 20px; font-weight: 650; line-height: 1.45; }
.yuyu-hero-description { max-width: 570px; margin: 0; color: var(--muted); font-size: 15px; line-height: 1.8; }
.yuyu-hero-actions { display: flex; flex-wrap: wrap; gap: 10px; margin-top: 25px; }
.yuyu-hero-meta { display: flex; flex-wrap: wrap; gap: 10px 22px; margin-top: 25px; color: #40516a; font-size: 12px; }
.yuyu-hero-meta span::before { content: '•'; margin-right: 8px; color: var(--cyan); }
.yuyu-hero-visual { display: grid; min-width: 0; gap: 20px; justify-items: end; }
.yuyu-hero-console { width: min(100%, 520px); overflow: hidden; border: 1px solid #263b64; border-radius: 10px; background: #101827; box-shadow: 0 20px 38px rgb(16 24 39 / 14%); }
.yuyu-window-bar { display: flex; min-height: 42px; align-items: center; gap: 7px; padding: 0 15px; border-bottom: 1px solid #263752; background: #162137; }
.yuyu-window-bar > span { width: 8px; height: 8px; border-radius: 50%; background: #e2706c; }
.yuyu-window-bar > span:nth-child(2) { background: #e4ad4c; }
.yuyu-window-bar > span:nth-child(3) { background: #48b889; }
.yuyu-window-bar small { margin-left: 8px; color: #aab6ca; font: 12px ui-monospace, SFMono-Regular, Menlo, monospace; }
.yuyu-window-bar b { margin-left: auto; color: #b7c3d5; font-size: 11px; font-weight: 600; }
.yuyu-console-content { min-height: 244px; padding: 23px clamp(16px, 2.2vw, 26px); color: #e0e7f0; font: 13px/2 ui-monospace, SFMono-Regular, Menlo, monospace; }
.yuyu-console-line { display: flex; flex-wrap: wrap; gap: 7px; overflow-wrap: anywhere; }
.line-number { width: 20px; color: #97a4b8; font-style: normal; }
.syntax-key { color: #7fbcff; }
.syntax-value { color: #f2cf86; }
.syntax-muted { color: #b1bed1; }
.yuyu-console-divider { height: 1px; margin: 14px 0; background: #34435a; }
.yuyu-example-note { margin: 18px 0 0 27px; color: #bdc8d8; font: 12px/1.6 'Noto Sans SC', sans-serif; }
.yuyu-hero-brand-mark { display: flex; align-items: center; gap: 11px; color: #34445d; font-size: 13px; font-weight: 650; }
.yuyu-hero-brand-mark img { width: 34px; height: 34px; border-radius: 9px; }
.yuyu-trust-strip { display: flex; flex-wrap: wrap; align-items: center; gap: 18px 30px; width: min(1180px, calc(100% - 48px)); margin: 0 auto; padding: 17px 0 19px; border-top: 1px solid var(--line); border-bottom: 1px solid var(--line); color: #34445d; font-size: 13px; font-weight: 650; }
.yuyu-provider-list { display: flex; flex-wrap: wrap; gap: 12px 30px; color: #526074; font-size: 13px; }
.yuyu-section { width: min(1180px, calc(100% - 48px)); margin: 0 auto; padding: 88px 0; }
.yuyu-section-heading { max-width: 670px; }
.yuyu-section-heading h2 { margin: 0; color: #111c2e; font-size: clamp(27px, 3.1vw, 42px); font-weight: 780; line-height: 1.2; text-wrap: balance; }
.yuyu-section-heading > div > p:last-child, .yuyu-section-heading > p:last-child { margin: 14px 0 0; color: var(--muted); font-size: 15px; line-height: 1.75; }
.yuyu-section-heading-row { display: flex; align-items: end; justify-content: space-between; gap: 24px; max-width: none; }
.yuyu-section-heading-row > :first-child { max-width: 680px; }
.yuyu-code-panel { margin-top: 30px; overflow: hidden; border: 1px solid #263b64; border-radius: 9px; background: #101827; color: #e0e7f0; box-shadow: 0 14px 30px rgb(16 24 39 / 12%); }
.yuyu-code-panel-head { display: flex; min-height: 54px; align-items: center; justify-content: space-between; gap: 12px; padding: 0 18px; border-bottom: 1px solid #33435b; }
.yuyu-code-panel-label { color: #d3ddeb; font-size: 13px; font-weight: 650; }
.yuyu-code-tabs { display: flex; gap: 4px; }
.yuyu-code-tabs button { min-height: 40px; padding: 8px 12px; border: 0; border-radius: 5px; background: transparent; color: #c2cede; cursor: pointer; font: inherit; font-size: 12px; }
.yuyu-code-tabs button.is-active { background: #263653; color: #fff; }
.yuyu-code-panel pre { overflow-x: auto; margin: 0; padding: 22px; color: #e2e8f0; font: 13px/1.85 ui-monospace, SFMono-Regular, Menlo, monospace; tab-size: 2; }
.yuyu-model-preview { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); margin-top: 32px; border-top: 1px solid var(--line); border-bottom: 1px solid var(--line); }
.yuyu-model-preview > div { min-width: 0; padding: 24px 24px 24px 0; }
.yuyu-model-preview > div + div { padding-left: 24px; border-left: 1px solid var(--line); }
.yuyu-model-preview-index { color: var(--brand); font: 12px ui-monospace, SFMono-Regular, Menlo, monospace; }
.yuyu-model-preview h3 { margin: 16px 0 5px; color: #1a2940; font-size: 17px; }
.yuyu-model-preview p { margin: 0; color: var(--muted); font-size: 13px; line-height: 1.65; }
.yuyu-feature-grid { display: grid; grid-template-columns: repeat(4, minmax(0, 1fr)); gap: 12px; margin-top: 30px; }
.yuyu-feature-card { min-width: 0; min-height: 185px; padding: 20px; border: 1px solid var(--line); border-radius: 8px; background: var(--surface); }
.yuyu-feature-number { color: var(--brand); font: 12px ui-monospace, SFMono-Regular, Menlo, monospace; }
.yuyu-feature-card h3 { margin: 24px 0 8px; color: #1b2940; font-size: 16px; }
.yuyu-feature-card p { margin: 0; color: #46566d; font-size: 13px; line-height: 1.7; }
.yuyu-faq-list { max-width: 850px; margin-top: 30px; border-top: 1px solid var(--line); }
.yuyu-faq-item { border-bottom: 1px solid var(--line); }
.yuyu-faq-item button { display: flex; min-height: 56px; align-items: center; justify-content: space-between; gap: 18px; width: 100%; padding: 15px 0; border: 0; background: transparent; color: #25334a; cursor: pointer; font: inherit; font-size: 15px; font-weight: 680; text-align: left; }
.yuyu-faq-item button b { flex: 0 0 auto; color: var(--brand-dark); font-size: 20px; font-weight: 500; }
.yuyu-faq-answer { padding: 0 36px 18px 0; }
.yuyu-faq-answer p { margin: 0; color: #40516a; font-size: 14px; line-height: 1.75; }
.yuyu-cta-section { display: flex; align-items: center; justify-content: space-between; gap: 28px; width: min(1180px, calc(100% - 48px)); margin: 0 auto 74px; padding: 34px 0; border-top: 1px solid var(--line); border-bottom: 1px solid var(--line); }
.yuyu-cta-section h2 { margin: 0; color: #111f39; font-size: clamp(26px, 3vw, 38px); line-height: 1.2; }
.yuyu-cta-section > div > p:last-child { margin: 10px 0 0; color: var(--muted); font-size: 14px; line-height: 1.65; }
.yuyu-footer { display: grid; grid-template-columns: minmax(0, 1fr) auto auto; align-items: center; gap: 25px; width: min(1180px, calc(100% - 48px)); margin: 0 auto; padding: 24px 0 32px; border-top: 1px solid var(--line); }
.yuyu-footer-brand { display: flex; align-items: center; gap: 10px; }
.yuyu-footer-brand img { width: 34px; height: 34px; border-radius: 8px; }
.yuyu-footer-brand b { color: #202e45; font-size: 13px; }
.yuyu-footer-brand p { margin: 3px 0 0; color: var(--muted); font-size: 12px; }
.yuyu-footer nav { display: flex; flex-wrap: wrap; gap: 12px 18px; }
.yuyu-footer nav a, .yuyu-footer small { color: #40516a; font-size: 12px; text-decoration: none; }
.yuyu-footer nav a:hover { color: var(--brand); }
.yuyu-landing :is(a, button) { cursor: pointer; }
.yuyu-landing :is(a, button):focus-visible { outline: 3px solid #0c7f9c; outline-offset: 3px; }

.dark .yuyu-landing { --ink: #ecf2fa; --muted: #c0cadd; --line: #2d3a4f; --surface: #111a29; background: #090f1b; color: var(--ink); }
.dark .yuyu-brand, .dark .yuyu-hero h1, .dark .yuyu-section-heading h2, .dark .yuyu-model-preview h3, .dark .yuyu-feature-card h3, .dark .yuyu-faq-item button, .dark .yuyu-cta-section h2, .dark .yuyu-footer-brand b { color: #f2f5fa; }
.dark .yuyu-hero-subtitle, .dark .yuyu-hero-description, .dark .yuyu-hero-meta, .dark .yuyu-provider-list, .dark .yuyu-section-heading > div > p:last-child, .dark .yuyu-section-heading > p:last-child, .dark .yuyu-model-preview p, .dark .yuyu-feature-card p, .dark .yuyu-faq-answer p, .dark .yuyu-cta-section > div > p:last-child, .dark .yuyu-footer-brand p, .dark .yuyu-footer nav a, .dark .yuyu-footer small { color: #c0cadd; }
.dark .yuyu-outline-button, .dark .yuyu-secondary-button, .dark .yuyu-icon-button { border-color: #44536a; background: #141f30; color: #ecf2fa !important; }
.dark .yuyu-outline-button:hover, .dark .yuyu-secondary-button:hover, .dark .yuyu-icon-button:hover { border-color: #7385a0; background: #1a2940; }
.dark .yuyu-feature-card { border-color: var(--line); background: var(--surface); }
.dark .yuyu-model-preview, .dark .yuyu-model-preview > div + div, .dark .yuyu-faq-list, .dark .yuyu-faq-item { border-color: var(--line); }
.dark .yuyu-code-panel { border-color: #34445d; }
.dark .yuyu-code-panel pre { color: #e0e8f3; }
.dark .yuyu-cta-section { border-color: var(--line); }

@media (max-width: 1080px) {
  .yuyu-header { flex-wrap: wrap; gap: 10px 16px; }
  .yuyu-nav { order: 3; width: 100%; margin-left: 0; }
  .yuyu-nav-links { justify-content: center; }
  .yuyu-hero { grid-template-columns: minmax(0, 1fr) minmax(330px, .9fr); gap: 36px; }
}
@media (max-width: 760px) {
  .yuyu-header, .yuyu-hero, .yuyu-section, .yuyu-trust-strip, .yuyu-footer, .yuyu-cta-section { width: min(100% - 32px, 1180px); }
  .yuyu-header { min-height: 64px; flex-wrap: nowrap; gap: 8px; padding: 12px 0; }
  .yuyu-brand-logo { width: 34px; height: 34px; }
  .yuyu-brand-name { max-width: 120px; overflow: hidden; text-overflow: ellipsis; font-size: 14px; }
  .yuyu-nav { order: initial; width: auto; margin-left: auto; }
  .yuyu-menu-toggle { display: inline-flex; min-height: 44px; align-items: center; gap: 8px; padding: 8px 10px; border: 1px solid var(--line); border-radius: 7px; background: var(--surface); color: var(--ink); cursor: pointer; font: inherit; font-size: 13px; font-weight: 650; }
  .yuyu-nav-links { position: absolute; top: calc(100% - 1px); right: 0; left: 0; display: none; align-items: stretch; gap: 0; padding: 6px 16px; border: 1px solid var(--line); border-radius: 8px; background: var(--surface); box-shadow: 0 12px 26px rgb(16 24 39 / 12%); }
  .yuyu-nav-links.is-open { display: flex; flex-direction: column; }
  .yuyu-nav-links a { display: flex; min-height: 44px; align-items: center; padding: 8px 10px; border-bottom: 1px solid var(--line); }
  .yuyu-nav-links a:last-child { border-bottom: 0; }
  .yuyu-header-actions { gap: 6px; }
  .yuyu-header-actions .yuyu-text-button, .yuyu-header-cta { display: none; }
  .yuyu-outline-button { min-height: 44px; padding-inline: 10px; }
  .yuyu-hero { grid-template-columns: 1fr; min-height: auto; gap: 34px; padding: 45px 0 48px; }
  .yuyu-hero h1 { max-width: 620px; font-size: clamp(36px, 9.2vw, 56px); }
  .yuyu-hero-subtitle { margin-top: 18px; font-size: 18px; }
  .yuyu-hero-description { font-size: 14px; }
  .yuyu-hero-actions { display: grid; grid-template-columns: 1fr 1fr; }
  .yuyu-hero-actions > a { padding-inline: 10px; text-align: center; }
  .yuyu-hero-meta { gap: 9px 16px; font-size: 11px; }
  .yuyu-hero-visual { justify-items: stretch; gap: 12px; }
  .yuyu-hero-console { width: 100%; }
  .yuyu-console-content { min-height: auto; padding: 17px 13px; font-size: 11px; }
  .yuyu-console-line { gap: 5px; }
  .line-number { width: 16px; }
  .yuyu-example-note { margin-left: 21px; font-size: 11px; }
  .yuyu-trust-strip { align-items: flex-start; flex-direction: column; gap: 10px; padding-block: 15px; }
  .yuyu-provider-list { gap: 9px 18px; font-size: 12px; }
  .yuyu-section { padding: 58px 0; }
  .yuyu-section-heading h2 { font-size: clamp(25px, 7vw, 34px); }
  .yuyu-section-heading > div > p:last-child, .yuyu-section-heading > p:last-child { font-size: 14px; }
  .yuyu-section-heading-row { align-items: flex-start; flex-direction: column; gap: 16px; }
  .yuyu-model-preview { grid-template-columns: 1fr; }
  .yuyu-model-preview > div, .yuyu-model-preview > div + div { padding: 17px 0; border-left: 0; }
  .yuyu-model-preview > div + div { border-top: 1px solid var(--line); }
  .yuyu-model-preview h3 { margin-top: 8px; }
  .yuyu-feature-grid { grid-template-columns: 1fr 1fr; gap: 9px; }
  .yuyu-feature-card { min-height: 172px; padding: 15px; }
  .yuyu-feature-card h3 { margin-top: 19px; font-size: 15px; }
  .yuyu-feature-card p { font-size: 12px; }
  .yuyu-code-panel pre { padding: 16px 13px; font-size: 11px; }
  .yuyu-code-panel-head { padding-inline: 12px; }
  .yuyu-code-tabs button { min-height: 44px; padding-inline: 9px; }
  .yuyu-cta-section { align-items: flex-start; flex-direction: column; margin-bottom: 48px; padding: 26px 0; }
  .yuyu-footer { grid-template-columns: 1fr; gap: 16px; }
  .yuyu-footer nav { gap: 10px 16px; }
}
@media (max-width: 400px) {
  .yuyu-header, .yuyu-hero, .yuyu-section, .yuyu-trust-strip, .yuyu-footer, .yuyu-cta-section { width: min(100% - 28px, 1180px); }
  .yuyu-brand { gap: 7px; }
  .yuyu-brand-name { max-width: 86px; font-size: 12px; }
  .yuyu-menu-toggle { gap: 5px; padding-inline: 8px; font-size: 12px; }
  .yuyu-header-actions { gap: 4px; }
  .yuyu-outline-button { padding-inline: 8px; font-size: 12px; }
  .yuyu-hero-actions { grid-template-columns: 1fr; }
  .yuyu-feature-grid { grid-template-columns: 1fr; }
  .yuyu-feature-card { min-height: auto; }
}
@media (prefers-reduced-motion: reduce) {
  .yuyu-landing *, .yuyu-landing *::before, .yuyu-landing *::after { scroll-behavior: auto !important; transition-duration: .01ms !important; animation-duration: .01ms !important; }
}
</style>
