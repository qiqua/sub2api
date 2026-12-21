/**
 * [INPUT]: depends on Vite static asset URLs from @/assets/orbital/*.jpg
 * [OUTPUT]: exports OrbitalSceneKey, OrbitalSceneConfig, ORBITAL_SCENES, and xenonStrobeIntensity
 * [POS]: pure configuration and optical timing module for OrbitalStationStage under components/layout
 * [PROTOCOL]: Update this header on change, then check GEMINI.md
 */

import orbitalGatewayUrl from '@/assets/orbital/orbital-gateway.jpg'
import orbitalRelayUrl from '@/assets/orbital/orbital-relay.jpg'
import orbitalCoreUrl from '@/assets/orbital/orbital-core.jpg'

export type OrbitalSceneKey = 'gateway' | 'relay' | 'core'

export interface OrbitalReticleSpec {
  x: string
  y: string
  title: string
  zh: string
  en: string
}

export interface OrbitalSceneConfig {
  key: OrbitalSceneKey
  code: string
  indexLabel: string
  src: string
  zhTitle: string
  zhDesc: string
  enTitle: string
  enDesc: string
  reticles: [OrbitalReticleSpec, OrbitalReticleSpec]
}

// ============================================================================
// Scene Catalog (Calibrated to 1344x756 Continuity-Linked Plates)
// ============================================================================

export const ORBITAL_SCENES: readonly OrbitalSceneConfig[] = [
  {
    key: 'gateway',
    code: '01',
    indexLabel: 'CAM 01 // EXTERIOR TRACKING',
    src: orbitalGatewayUrl,
    zhTitle: '天枢轨道 AI 网关全景',
    zhDesc: '晨曦越过地球电离层，相控阵天线与四翼光伏阵列驱动全球多模型低延迟调度。',
    enTitle: 'Orbital AI Gateway Panorama',
    enDesc: 'Sunrise crests the ionosphere as phased-array transceivers and quad solar wings power global model routing.',
    reticles: [
      {
        x: '54.8%',
        y: '47.6%',
        title: 'KA-BAND / OPTICAL · 192.4 Gbps',
        zh: '前端高增益通信馈源在线',
        en: 'High-gain optical transceiver locked',
      },
      {
        x: '39.5%',
        y: '49.2%',
        title: 'COMPUTE SPINE · 99.98%',
        zh: '64 组液冷推理机柜在线',
        en: '64 liquid-cooled blade racks nominal',
      },
    ],
  },
  {
    key: 'relay',
    code: '02',
    indexLabel: 'CAM 02 // SOLAR & RELAY WING',
    src: orbitalRelayUrl,
    zhTitle: '单晶硅光伏翼与通信转台',
    zhDesc: '深蓝光伏阵列迎向轨道日光，金色多层隔热膜保护液冷主母线。',
    enTitle: 'Sapphire Solar Array & Relay Hub',
    enDesc: 'Crystalline sapphire cells harvest orbital sunlight while gold Kapton insulation shields the cryogenic bus.',
    reticles: [
      {
        x: '54.4%',
        y: '46.8%',
        title: 'RELAY GIMBAL // LOCKED',
        zh: '轨道跟踪锁定 · 14.2ms RTT',
        en: 'Relay tracking locked · 14.2ms RTT',
      },
      {
        x: '32.8%',
        y: '51.2%',
        title: 'PV BUSBAR // 2.48 MW',
        zh: '单晶硅翼供电 · 转换率 38.4%',
        en: 'Quad wing output · 38.4% efficiency',
      },
    ],
  },
  {
    key: 'core',
    code: '03',
    indexLabel: 'CAM 03 // PRESSURIZED CORE BAY',
    src: orbitalCoreUrl,
    zhTitle: '加压液冷推理核心舱',
    zhDesc: '高密光纤交换矩阵毫秒级分发 Claude、GPT、Gemini 与 DeepSeek 请求流。',
    enTitle: 'Pressurized AI Routing Core Bay',
    enDesc: 'High-density optical racks dispatch Claude, GPT, Gemini, and DeepSeek streams in sub-millisecond hops.',
    reticles: [
      {
        x: '26.8%',
        y: '46.5%',
        title: 'RACK BAY A-04 // GATEWAY',
        zh: '多协议光纤交换矩阵正常运行',
        en: 'Multi-protocol optical fabric active',
      },
      {
        x: '53.2%',
        y: '49.5%',
        title: 'CUPOLA // LEO 408.6 KM',
        zh: '液冷回路 18.4°C · 舱压 101.3 kPa',
        en: 'Coolant 18.4°C · Cabin 101.3 kPa',
      },
    ],
  },
]

// ============================================================================
// Aerospace Double-Pulse Xenon Anti-Collision Strobe Curve
// ============================================================================

export function xenonStrobeIntensity(timeSec: number, periodSec: number, offsetSec: number): number {
  const cycle = (timeSec + offsetSec) % periodSec
  if (cycle < 0.07) {
    return Math.sin((cycle / 0.07) * Math.PI)
  }
  if (cycle > 0.18 && cycle < 0.25) {
    return Math.sin(((cycle - 0.18) / 0.07) * Math.PI) * 0.85
  }
  return 0
}
