/**
 * [INPUT]: depends on AppLayout, AppSidebar, AppHeader, AuthLayout, OrbitalStationStage, and TablePageLayout under ./
 * [OUTPUT]: re-exports layout shell components for route views
 * [POS]: barrel entry of components/layout
 * [PROTOCOL]: Update this header on change, then check GEMINI.md
 */

export { default as AppLayout } from './AppLayout.vue'
export { default as AppSidebar } from './AppSidebar.vue'
export { default as AppHeader } from './AppHeader.vue'
export { default as AuthLayout } from './AuthLayout.vue'
export { default as OrbitalStationStage } from './OrbitalStationStage.vue'
