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
import { ArrowUpRight, Copy } from 'lucide-react'
import { memo } from 'react'
import { useTranslation } from 'react-i18next'

import { StatusBadge } from '@/components/status-badge'
import { useCopyToClipboard } from '@/hooks/use-copy-to-clipboard'
import { getLobeIcon } from '@/lib/lobe-icon'
import { cn } from '@/lib/utils'

import { DEFAULT_TOKEN_UNIT } from '../constants'
import {
  getDynamicDisplayGroupRatio,
  getDynamicPricingSummary,
  isDynamicPricingModel,
} from '../lib/dynamic-price'
import { parseTags } from '../lib/filters'
import {
  formatImageResolutionPrice,
  getImageResolutionCardPrice,
} from '../lib/image-resolution-price'
import { isTokenBasedModel } from '../lib/model-helpers'
import { musicUnitLabel } from '../lib/music-model'
import { formatPrice, formatRequestPrice } from '../lib/price'
import {
  getVideoModelCapabilities,
  getVideoPricingLabelKey,
  isVideoModel,
} from '../lib/video-model'
import type { PricingModel, TokenUnit } from '../types'
import { AudioPerformanceCell } from './audio-recent-performance'
import { ModelPerfBadge, type ModelPerfBadgeData } from './model-perf-badge'
import { MusicPrice } from './music-model'
import { VideoModelSummary } from './video-model-summary'
import { VideoPriceSummary } from './video-price-summary'
import { VideoPerformanceCell } from './video-recent-performance'

export interface ModelCardProps {
  model: PricingModel
  onClick: () => void
  priceRate?: number
  usdExchangeRate?: number
  tokenUnit?: TokenUnit
  showRechargePrice?: boolean
  perf?: ModelPerfBadgeData
}

export const ModelCard = memo(function ModelCard(props: ModelCardProps) {
  const { t } = useTranslation()
  const { copyToClipboard } = useCopyToClipboard()
  const tokenUnit = props.tokenUnit ?? DEFAULT_TOKEN_UNIT
  const priceRate = props.priceRate ?? 1
  const usdExchangeRate = props.usdExchangeRate ?? 1
  const showRechargePrice = props.showRechargePrice ?? false
  const isPerCallExpression = props.model.billing_mode === 'per_call_expr'
  const isTokenBased = !isPerCallExpression && isTokenBasedModel(props.model)
  const tokenUnitLabel = tokenUnit === 'K' ? '1K' : '1M'
  const tags = parseTags(props.model.tags)
  const groups = props.model.enable_groups || []
  const endpoints = props.model.supported_endpoint_types || []
  const modelIconKey = props.model.icon || props.model.vendor_icon
  const modelIcon = modelIconKey ? getLobeIcon(modelIconKey, 28) : null
  const initial = props.model.model_name?.charAt(0).toUpperCase() || '?'
  const isDynamicPricing = isDynamicPricingModel(props.model)
  const imageResolutionPricing = props.model.image_resolution_pricing
  const video = isVideoModel(props.model)
  const audio = !!props.model.music_pricing
  const hasCachedPrice = isTokenBased && props.model.cache_ratio != null
  const dynamicSummary = isDynamicPricing
    ? getDynamicPricingSummary(props.model, {
        tokenUnit,
        showRechargePrice,
        priceRate,
        usdExchangeRate,
        groupRatioMultiplier: getDynamicDisplayGroupRatio(props.model),
      })
    : null

  const primaryGroup = groups[0]
  const bottomTags = [...endpoints.slice(0, 2), ...tags.slice(0, 2)]
  const hiddenCount =
    Math.max(groups.length - 1, 0) +
    Math.max(endpoints.length - 2, 0) +
    Math.max(tags.length - 2, 0)

  const handleCopy = (e: React.MouseEvent) => {
    e.stopPropagation()
    copyToClipboard(props.model.model_name || '')
  }

  let priceSummary: React.ReactNode
  if (props.model.music_pricing) {
    priceSummary = (
      <MusicPrice
        model={props.model}
        showRechargePrice={showRechargePrice}
        priceRate={priceRate}
        usdExchangeRate={usdExchangeRate}
      />
    )
  } else if (imageResolutionPricing) {
    priceSummary = (
      <span className='text-muted-foreground whitespace-nowrap'>
        {t('From')}{' '}
        <span className='text-foreground font-mono font-semibold'>
          {formatImageResolutionPrice(
            getImageResolutionCardPrice(
              imageResolutionPricing,
              groups,
              props.model.group_ratio || {}
            ),
            { showRechargePrice, priceRate, usdExchangeRate }
          )}
        </span>{' '}
        / {t('per image')}
      </span>
    )
  } else if (video) {
    priceSummary = (
      <VideoPriceSummary
        model={props.model}
        showRechargePrice={showRechargePrice}
        priceRate={priceRate}
        usdExchangeRate={usdExchangeRate}
      />
    )
  } else if (
    dynamicSummary?.isPerCall &&
    dynamicSummary.fixedPriceEntries.length > 0
  ) {
    priceSummary = (
      <>
        {dynamicSummary.fixedPriceEntries.slice(0, 2).map((entry) => (
          <span
            key={entry.key}
            className='text-muted-foreground whitespace-nowrap'
          >
            {entry.label && `${entry.label} `}
            <span className='text-foreground font-mono font-semibold'>
              {entry.formatted}
            </span>{' '}
            / {t('request')}
          </span>
        ))}
      </>
    )
  } else if (dynamicSummary?.isSpecialExpression) {
    priceSummary = (
      <span className='min-w-0'>
        <span className='text-amber-700 dark:text-amber-300'>
          {t('Special billing expression')}
        </span>
        <code className='text-muted-foreground/70 mt-0.5 line-clamp-1 block font-mono text-[11px] break-all'>
          {dynamicSummary.rawExpression}
        </code>
      </span>
    )
  } else if (dynamicSummary && dynamicSummary.primaryEntries.length > 0) {
    priceSummary = (
      <>
        {dynamicSummary.primaryEntries.map((entry) => (
          <span
            key={entry.key}
            className='text-muted-foreground whitespace-nowrap'
          >
            {t(entry.shortLabel)}{' '}
            <span className='text-foreground font-mono font-semibold'>
              {entry.formatted}
            </span>
            /{tokenUnitLabel}
          </span>
        ))}
      </>
    )
  } else if (dynamicSummary) {
    priceSummary = (
      <span className='text-muted-foreground text-xs'>
        {t('Dynamic Pricing')}
      </span>
    )
  } else if (isTokenBased) {
    priceSummary = (
      <>
        <span className='text-muted-foreground whitespace-nowrap'>
          {t('Input')}{' '}
          <span className='text-foreground font-mono font-semibold'>
            {formatPrice(
              props.model,
              'input',
              tokenUnit,
              showRechargePrice,
              priceRate,
              usdExchangeRate
            )}
          </span>
          /{tokenUnitLabel}
        </span>
        <span className='text-muted-foreground whitespace-nowrap'>
          {t('Output')}{' '}
          <span className='text-foreground font-mono font-semibold'>
            {formatPrice(
              props.model,
              'output',
              tokenUnit,
              showRechargePrice,
              priceRate,
              usdExchangeRate
            )}
          </span>
          /{tokenUnitLabel}
        </span>
        {hasCachedPrice && (
          <span className='text-muted-foreground/60 whitespace-nowrap'>
            {t('Cached')}{' '}
            <span className='font-mono'>
              {formatPrice(
                props.model,
                'cache',
                tokenUnit,
                showRechargePrice,
                priceRate,
                usdExchangeRate
              )}
            </span>
          </span>
        )}
      </>
    )
  } else {
    priceSummary = (
      <span className='text-muted-foreground whitespace-nowrap'>
        <span className='text-foreground font-mono font-semibold'>
          {formatRequestPrice(
            props.model,
            showRechargePrice,
            priceRate,
            usdExchangeRate
          )}
        </span>{' '}
        / {t('request')}
      </span>
    )
  }

  let billingTypeLabel = t('Per Request')
  if (props.model.music_pricing) {
    billingTypeLabel = t(musicUnitLabel(props.model.music_pricing))
  }
  if (video) billingTypeLabel = t(getVideoPricingLabelKey(props.model))
  else if (isTokenBased) billingTypeLabel = t('Token-based')
  const billingUnitLabel = isTokenBased ? tokenUnitLabel : t('request')

  return (
    <div
      className={cn(
        'yucore-model-card group bg-card relative flex min-w-0 flex-col overflow-hidden rounded-[1.25rem] border border-border/70 p-4 transition-colors sm:p-5',
        'border-t-2 border-t-emerald-600/40 hover:border-t-emerald-500'
      )}
    >
      {/* Header: icon + name + price + actions */}
      <div className='flex items-start justify-between gap-2.5 sm:gap-3'>
        <div className='flex min-w-0 items-start gap-2.5 sm:gap-3'>
          <div className='bg-muted/40 flex size-9 shrink-0 items-center justify-center rounded-lg sm:size-10 sm:rounded-xl'>
            {modelIcon || (
              <span className='text-muted-foreground text-sm font-bold'>
                {initial}
              </span>
            )}
          </div>
          <div className='min-w-0'>
            <h3 className='text-foreground text-base leading-snug font-semibold break-all'>
              {props.model.model_name}
            </h3>
            <div className='mt-0.5 flex flex-wrap items-baseline gap-x-2 gap-y-0.5 text-xs sm:mt-1 sm:gap-x-3'>
              {priceSummary}
            </div>
          </div>
        </div>

        <div className='flex shrink-0 items-center gap-1.5'>
          <button
            type='button'
            onClick={props.onClick}
            className='text-muted-foreground hover:text-foreground hover:bg-muted inline-flex items-center gap-1 rounded-md border px-2 py-1 text-xs transition-colors sm:px-2.5 sm:py-1.5'
          >
            {t('Details')}
            <ArrowUpRight className='size-3.5' />
          </button>
          <button
            type='button'
            aria-label={t('Copy model ID')}
            onClick={handleCopy}
            className='text-muted-foreground hover:text-foreground hover:bg-muted rounded-md border p-1.5 transition-colors'
            title={t('Copy')}
          >
            <Copy className='size-3.5' />
          </button>
        </div>
      </div>

      {/* Description */}
      <p className='text-muted-foreground mt-3 flex-1 text-[13px] leading-relaxed sm:mt-4'>
        {getVideoModelCapabilities(props.model) ? (
          <VideoModelSummary model={props.model} />
        ) : (
          <span className='line-clamp-2'>
            {props.model.description || t('No description available.')}
          </span>
        )}
      </p>

      {(video || audio) && (
        <div className='mt-2 border-t pt-2 sm:mt-3'>
          <div className='text-muted-foreground mb-1 text-xs'>
            {t('Recent performance')}
          </div>
          {video ? (
            <VideoPerformanceCell modelName={props.model.model_name} />
          ) : (
            <AudioPerformanceCell modelName={props.model.model_name} />
          )}
        </div>
      )}

      {/* Footer: left metadata and right performance summary share row alignment */}
      <div className='mt-2 grid grid-cols-[minmax(0,1fr)_auto] items-start gap-x-2 gap-y-1 sm:mt-4'>
        <div className='flex min-w-0 flex-wrap items-center gap-x-2 gap-y-1'>
          {primaryGroup && (
            <span className='text-muted-foreground text-xs font-medium'>
              {primaryGroup} {t('Groups')}
            </span>
          )}
          <span className='text-muted-foreground text-xs font-medium'>
            {billingTypeLabel}
          </span>
          {isDynamicPricing && (
            <StatusBadge
              label={t('Dynamic Pricing')}
              variant='warning'
              copyable={false}
              size='sm'
            />
          )}
        </div>
        {!video && !audio && (
          <ModelPerfBadge perf={props.perf} className='row-span-2 self-start' />
        )}

        <div className='flex min-w-0 flex-wrap items-center gap-x-2.5 gap-y-0.5 sm:gap-x-3 sm:gap-y-1'>
          {bottomTags.map((item) => (
            <span key={item} className='text-muted-foreground/70 text-xs'>
              {item === 'audio' ? t('Audio') : item}
            </span>
          ))}
          {!video && (
            <span className='text-muted-foreground/50 text-xs'>
              {billingUnitLabel}
            </span>
          )}
          {hiddenCount > 0 && (
            <span className='text-muted-foreground/40 text-xs'>
              +{hiddenCount}
            </span>
          )}
        </div>
      </div>
    </div>
  )
})
