/**
 * [INPUT]: depends on public/user locale modules and shared admin overview/resources namespaces in ./admin
 * [OUTPUT]: exports the core Chinese locale dictionary loaded on initial application startup
 * [POS]: first-paint Chinese i18n bundle in i18n/locales/zh, paired with ./adminLazy.ts
 * [PROTOCOL]: Update this header on change, then check GEMINI.md
 */
import mcp from './mcp'
import landing from './landing'
import common from './common'
import dashboard from './dashboard'
import channelMonitorV2 from './channelMonitorV2'
import channelMonitorV3 from './channelMonitorV3'
import batchImage from './batchImage'
import canvas from './canvas'
import canvasLibrary from './canvasLibrary'
import misc from './misc'
import consoleReplica from './consoleReplica'
import publicTransit from './publicTransit'
import overview from './admin/overview'
import resources from './admin/resources'

export default {
  mcp,
  ...landing,
  ...common,
  ...dashboard,
  ...channelMonitorV2,
  ...channelMonitorV3,
  ...batchImage,
  canvas,
  canvasLibrary,
  admin: {
    ...overview,
    ...resources,
  },
  ...misc,
  ...consoleReplica,
  ...publicTransit,
}
