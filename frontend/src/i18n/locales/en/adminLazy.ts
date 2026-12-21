/**
 * [INPUT]: depends on admin-only English locale domain modules under ./admin and ./adminAccessKeys
 * [OUTPUT]: exports the lazy-loaded English admin locale extension merged upon entering /admin routes
 * [POS]: on-demand admin English i18n chunk in i18n/locales/en, paired with ./core.ts
 * [PROTOCOL]: Update this header on change, then check GEMINI.md
 */
import adminAccessKeys from './adminAccessKeys'
import priceCatalog from './priceCatalog'
import channels from './admin/channels'
import accounts from './admin/accounts'
import ops from './admin/ops'
import settings from './admin/settings'
import audit from './admin/audit'
import promptAudit from './admin/promptAudit'
import plugins from './admin/plugins'
import qualityTests from './admin/qualityTests'
import qualityPlan from './admin/qualityPlan'
import qualityBPS from './admin/qualityBPS'
import qualityHistory from './admin/qualityHistory'
import bpsPool from './admin/bpsPool'
import oauth429 from './admin/oauth429'
import oauthImport from './admin/oauthImport'

export default {
  adminAccessKeys,
  priceCatalog,
  admin: {
    qualityPlan,
    qualityBPS,
    qualityHistory,
    bpsPool,
    oauth429,
    oauthImport,
    ...channels,
    ...accounts,
    ...ops,
    ...settings,
    ...audit,
    ...promptAudit,
    ...plugins,
    ...qualityTests,
  },
}
