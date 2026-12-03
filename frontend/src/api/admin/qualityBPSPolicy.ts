export interface QualityBPSPolicy {
  failure_threshold: number
  usage_percent: number
  require_all: boolean
  all_models: boolean
  models: string[]
  pass_threshold: number
  hold_on_usage: boolean
  auto_restore: boolean
}

export function defaultQualityBPSPolicy(): QualityBPSPolicy {
  return {
    failure_threshold: 2,
    usage_percent: 0,
    require_all: false,
    all_models: true,
    models: [],
    pass_threshold: 2,
    hold_on_usage: true,
    auto_restore: false,
  }
}
