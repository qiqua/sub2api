/**
 * [INPUT]: depends on ./core and ./adminLazy English locale bundles
 * [OUTPUT]: exports the full merged English locale dictionary for schema validation tests and static consumers
 * [POS]: full English locale aggregator in i18n/locales/en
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
