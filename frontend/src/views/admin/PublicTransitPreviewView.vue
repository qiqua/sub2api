<template>
  <AppLayout>
    <div class="app-page-scroll overflow-x-hidden rounded-xl">
      <PublicTransitView :admin-preview="true" />
    </div>
  </AppLayout>
</template>

<script setup lang="ts">
/**
 * [INPUT]: 依赖 AppLayout 与 PublicTransitView
 * [OUTPUT]: 在管理端布局壳层中内嵌渲染公开中转资料预览页（免受公开页开关限制）
 * [POS]: views/admin 的公开资料预览容器，承载 /admin/public-transit 路由
 * [PROTOCOL]: Update this header on change, then check GEMINI.md
 */
import AppLayout from '@/components/layout/AppLayout.vue'
import PublicTransitView from '@/views/public/PublicTransitView.vue'
</script>
