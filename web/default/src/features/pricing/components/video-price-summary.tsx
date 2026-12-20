/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/
import { useTranslation } from 'react-i18next'

import { getVideoTierPricing } from '../lib/video-model'
import {
  formatVideoTierPrice,
  getVideoPriceUnitLabelKey,
  getVideoTierCardPrice,
  type VideoTierFormatOptions,
} from '../lib/video-tier-price'
import type { PricingModel } from '../types'

export function VideoPriceSummary(
  props: VideoTierFormatOptions & { model: PricingModel }
) {
  const { t } = useTranslation()
  const pricing = getVideoTierPricing(props.model)
  if (!pricing) {
    if (props.model.model_name === 'mu1-muse-director') {
      return (
        <span className='font-mono text-sm'>
          {t('{{imagePrice}} per generated image + {{videoPrice}} per second', {
            imagePrice: formatVideoTierPrice(0.072, props),
            videoPrice: formatVideoTierPrice(0.048, props),
          })}
        </span>
      )
    }
    return (
      <span className='text-muted-foreground text-xs'>
        {t('See model pricing')}
      </span>
    )
  }

  const startingPrice = getVideoTierCardPrice(
    pricing,
    props.model.enable_groups,
    props.model.group_ratio ?? {}
  )
  const hasHigherTier = pricing.tiers.some((tier) => {
    const price = pricing.prices[tier]
    const first = pricing.prices[pricing.tiers[0]]
    return (
      price.standard !== first.standard ||
      (price.with_reference_video !== undefined &&
        price.with_reference_video !== first.standard)
    )
  })
  return (
    <span className='text-muted-foreground whitespace-nowrap'>
      {hasHigherTier && <>{t('From')} </>}
      <span className='text-foreground font-mono text-sm font-semibold tabular-nums'>
        {formatVideoTierPrice(startingPrice, props)}
      </span>
      /{t(getVideoPriceUnitLabelKey(pricing.billing_unit))}
    </span>
  )
}
