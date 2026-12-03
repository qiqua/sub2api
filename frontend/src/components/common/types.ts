/**
 * Common component types
 */

export interface Column {
  key: string
  label: string
  sortable?: boolean
  class?: string
  /** Desktop column sizing, in CSS pixels, on tables that opt in. */
  width?: number
  minWidth?: number
  maxWidth?: number
  resizable?: boolean
  formatter?: (value: any, row: any) => string
}
