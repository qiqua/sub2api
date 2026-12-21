/**
 * [INPUT]: depends on ./core and ./adminLazy Chinese locale bundles
 * [OUTPUT]: exports the full merged Chinese locale dictionary for schema validation tests and static consumers
 * [POS]: full Chinese locale aggregator in i18n/locales/zh
 * [PROTOCOL]: Update this header on change, then check GEMINI.md
 */
import core from './core'
import adminLazy from './adminLazy'

export default {
  ...core,
  adminAccessKeys: adminLazy.adminAccessKeys,
  priceCatalog: adminLazy.priceCatalog,
  admin: {
    ...core.admin,
    ...adminLazy.admin,
  },
}
