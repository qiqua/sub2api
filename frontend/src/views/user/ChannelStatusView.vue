<template>
  <ChannelStatusV3View v-if="mode === 'v3'" />
  <ChannelStatusV1View v-else-if="mode === 'v1'" />
  <ChannelStatusV2View v-else />
</template>

<script setup lang="ts">
/**
 * [INPUT]: 依赖 @/utils/featureFlags 的监控模式判定与 V1/V2/V3 三套按需异步状态视图
 * [OUTPUT]: 按当前站点激活的渠道监控版本（v1 / v2 / v3）仅下载并渲染对应状态页
 * [POS]: views/user 的渠道状态路由分发入口，承载 /channel-status
 * [PROTOCOL]: Update this header on change, then check GEMINI.md
 */
import { computed, defineAsyncComponent } from 'vue'
import { isChannelMonitorV1Mode, isChannelMonitorV3Mode } from '@/utils/featureFlags'

const ChannelStatusV1View = defineAsyncComponent(() =>
  import('./ChannelStatusV1View.vue').then((m) => m.default)
)
const ChannelStatusV2View = defineAsyncComponent(() =>
  import('./ChannelStatusV2View.vue').then((m) => m.default)
)
const ChannelStatusV3View = defineAsyncComponent(() =>
  import('./ChannelStatusV3View.vue').then((m) => m.default)
)

const mode = computed(() => (isChannelMonitorV3Mode() ? 'v3' : isChannelMonitorV1Mode() ? 'v1' : 'v2'))
</script>
