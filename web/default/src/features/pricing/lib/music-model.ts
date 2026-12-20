import type { MusicPricingMetadata } from '../types'

export function musicUnitLabel(pricing: MusicPricingMetadata): string {
  if (pricing.unit === 'input_minute') return 'per input minute'
  if (pricing.unit === 'duration_tier') {
    return 'Duration tier per successful task'
  }
  return 'per successful task'
}
