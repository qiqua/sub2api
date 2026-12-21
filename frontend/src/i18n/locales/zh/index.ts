import adminAccessKeys from './adminAccessKeys'
import mcp from './mcp'
import landing from './landing'
import common from './common'
import dashboard from './dashboard'
import channelMonitorV2 from './channelMonitorV2'
import channelMonitorV3 from './channelMonitorV3'
import batchImage from './batchImage'
import canvas from './canvas'
import canvasLibrary from './canvasLibrary'
import admin from './admin'
import misc from './misc'
import consoleReplica from './consoleReplica'
import priceCatalog from './priceCatalog'
import publicTransit from './publicTransit'

export default {
  adminAccessKeys,
  mcp,
  ...landing,
  ...common,
  ...dashboard,
  ...channelMonitorV2,
  ...channelMonitorV3,
  ...batchImage,
  canvas,
  canvasLibrary,
  admin,
  ...misc,
  ...consoleReplica,
  priceCatalog,
  ...publicTransit,
}
