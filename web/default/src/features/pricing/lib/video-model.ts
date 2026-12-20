import catalog from '../catalog/video-models.json'
import type { PricingModel, VideoTierPricingMetadata } from '../types'

export type VideoModelCapabilities = {
  resolutions: string[]
  duration?: { min: number; max: number; approximate?: boolean }
  durationMode?: 'source' | 'storyboard'
  images?: number
  videos?: number
  audios?: number
  frames?: 'first' | 'both'
}

export function isVideoModel(model: PricingModel): boolean {
  return model.supported_endpoint_types?.includes('openai-video') ?? false
}

export function getVideoModelCapabilities(
  model: PricingModel
): VideoModelCapabilities | undefined {
  if (!isVideoModel(model)) return undefined
  return (catalog as Record<string, VideoModelCapabilities>)[model.model_name]
}

const topazTiers = [
  '≤720p · ≤30 fps',
  '≤1080p · ≤30 fps',
  '>1080p · ≤30 fps',
  '≤720p · >30 fps',
  '≤1080p · >30 fps',
  '>1080p · >30 fps',
]
const topazPrices = [0.18, 0.36, 1.44, 0.36, 0.72, 2.88]
const topazPricing: VideoTierPricingMetadata = {
  billing_unit: 'per_second',
  inherited: false,
  tiers: topazTiers,
  prices: Object.fromEntries(
    topazTiers.map((tier, index) => [tier, { standard: topazPrices[index] }])
  ),
}

export function getVideoTierPricing(
  model: PricingModel
): VideoTierPricingMetadata | undefined {
  if (model.video_tier_pricing) return model.video_tier_pricing
  if (isVideoModel(model) && model.model_name === 'topaz-video-upscale') {
    return topazPricing
  }
}

export function getVideoPricingLabelKey(model: PricingModel): string {
  switch (getVideoTierPricing(model)?.billing_unit) {
    case 'per_second':
      return 'Billed per second'
    case 'per_successful_task':
      return 'Billed per successful task'
    case 'per_1m_video_tokens':
      return 'Billed per million video tokens'
    default:
      return 'Billed by usage'
  }
}
