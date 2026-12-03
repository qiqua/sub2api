import overview from './overview'
import channels from './channels'
import accounts from './accounts'
import resources from './resources'
import ops from './ops'
import settings from './settings'
import audit from './audit'
import promptAudit from './promptAudit'
import plugins from './plugins'
import qualityTests from './qualityTests'

import qualityPlan from './qualityPlan'
import qualityBPS from './qualityBPS'
import qualityHistory from './qualityHistory'
import bpsPool from './bpsPool'
import oauth429 from './oauth429'
import oauthImport from './oauthImport'

export default {
  qualityPlan,
  qualityBPS,
  qualityHistory,
  bpsPool,
  oauth429,
  oauthImport,
  ...overview,
  ...channels,
  ...accounts,
  ...resources,
  ...ops,
  ...settings,
  ...audit,
  ...promptAudit,
  ...plugins,
  ...qualityTests,
}
