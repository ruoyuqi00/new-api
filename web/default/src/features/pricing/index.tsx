import {
  AudioLines,
  Clapperboard,
  Grid2X2,
  ImageIcon,
  MessageSquare,
  Radio,
} from 'lucide-react'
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
import { useCallback, useMemo, useState } from 'react'

import { PublicLayout } from '@/components/layout'
import { PageTransition } from '@/components/page-transition'
import {
  YUCORE_BRAND_NAME,
  YucoreBrandMark,
  YucorePageShell,
} from '@/features/yucore-brand'
import { useYucoreTranslation } from '@/features/yucore-brand/i18n/use-yucore-translation'
import { cn } from '@/lib/utils'

import {
  LoadingSkeleton,
  EmptyState,
  SearchBar,
  PricingTable,
  PricingToolbar,
  ModelCardGrid,
  ModelDetailsDrawer,
} from './components'
import { ENDPOINT_TYPES, EXCLUDED_GROUPS, VIEW_MODES } from './constants'
import { useFilters } from './hooks/use-filters'
import { usePricingData } from './hooks/use-pricing-data'

const modelShelves = [
  { value: ENDPOINT_TYPES.ALL, label: 'All models', icon: Grid2X2 },
  { value: ENDPOINT_TYPES.OPENAI_VIDEO, label: 'Video', icon: Clapperboard },
  { value: ENDPOINT_TYPES.IMAGE_GENERATION, label: 'Image', icon: ImageIcon },
  { value: ENDPOINT_TYPES.OPENAI_MUSIC, label: 'Audio', icon: AudioLines },
  { value: ENDPOINT_TYPES.OPENAI, label: 'Chat', icon: MessageSquare },
  { value: ENDPOINT_TYPES.EMBEDDINGS, label: 'Embeddings', icon: Radio },
] as const

export function Pricing() {
  const { t } = useYucoreTranslation()
  const [selectedModelName, setSelectedModelName] = useState<string | null>(
    null
  )

  const {
    models,
    vendors,
    groupRatio,
    usableGroup,
    endpointMap,
    autoGroups,
    isLoading,
    priceRate,
    usdExchangeRate,
  } = usePricingData()

  const {
    searchInput,
    sortBy,
    vendorFilter,
    groupFilter,
    quotaTypeFilter,
    endpointTypeFilter,
    tagFilter,
    tokenUnit,
    viewMode,
    showRechargePrice,
    setSearchInput,
    setSortBy,
    setVendorFilter,
    setGroupFilter,
    setQuotaTypeFilter,
    setEndpointTypeFilter,
    setTagFilter,
    setTokenUnit,
    setViewMode,
    setShowRechargePrice,
    filteredModels,
    hasActiveFilters,
    activeFilterCount,
    availableTags,
    clearFilters,
    clearSearch,
  } = useFilters(models || [])

  const handleModelClick = useCallback((modelName: string) => {
    setSelectedModelName(modelName)
  }, [])

  const selectedModel = useMemo(
    () =>
      selectedModelName
        ? (models || []).find(
            (model) => model.model_name === selectedModelName
          ) || null
        : null,
    [models, selectedModelName]
  )

  const availableGroups = useMemo(
    () =>
      Object.keys(usableGroup || {}).filter(
        (g) => !EXCLUDED_GROUPS.includes(g)
      ),
    [usableGroup]
  )

  const handleClearAll = useCallback(() => {
    clearFilters()
    clearSearch()
  }, [clearFilters, clearSearch])

  const renderPricingContent = () => {
    if (filteredModels.length === 0) {
      return (
        <EmptyState
          searchQuery={searchInput}
          hasActiveFilters={hasActiveFilters}
          onClearFilters={handleClearAll}
        />
      )
    }

    if (viewMode === VIEW_MODES.CARD) {
      return (
        <ModelCardGrid
          models={filteredModels}
          onModelClick={handleModelClick}
          priceRate={priceRate}
          usdExchangeRate={usdExchangeRate}
          tokenUnit={tokenUnit}
          showRechargePrice={showRechargePrice}
        />
      )
    }

    return (
      <PricingTable
        models={filteredModels}
        priceRate={priceRate}
        usdExchangeRate={usdExchangeRate}
        tokenUnit={tokenUnit}
        showRechargePrice={showRechargePrice}
        onModelClick={handleModelClick}
      />
    )
  }

  if (isLoading) {
    return (
      <PublicLayout
        showMainContainer={false}
        logo={<YucoreBrandMark compact />}
        siteName={YUCORE_BRAND_NAME}
        headerProps={{
          className:
            'text-foreground [&_nav]:border [&_nav]:border-border/60 [&_nav]:bg-background/70 [&_nav]:backdrop-blur-2xl [&_nav_a]:text-muted-foreground [&_nav_a:hover]:text-foreground',
        }}
      >
        <YucorePageShell
          intensity='calm'
          persistentCoreClassName='yucore-persistent-core-public'
          showPersistentCore
        >
          <LoadingSkeleton viewMode={viewMode} />
        </YucorePageShell>
      </PublicLayout>
    )
  }

  return (
    <PublicLayout
      showMainContainer={false}
      logo={<YucoreBrandMark compact />}
      siteName={YUCORE_BRAND_NAME}
      headerProps={{
        className:
          'text-foreground [&_nav]:border [&_nav]:border-border/60 [&_nav]:bg-background/70 [&_nav]:backdrop-blur-2xl [&_nav_a]:text-muted-foreground [&_nav_a:hover]:text-foreground',
      }}
    >
      <YucorePageShell
        intensity='workbench'
        persistentCoreClassName='yucore-persistent-core-public'
        showPersistentCore
      >
        <PageTransition className='mx-auto max-w-[1440px]'>
          <header className='yucore-model-catalog-hero relative overflow-hidden rounded-[2rem] border border-emerald-200/15 bg-[#12221e] px-5 pt-8 pb-6 text-[#f0f5ed] sm:px-10 sm:pt-12'>
            <div
              className='pointer-events-none absolute inset-0 bg-[radial-gradient(ellipse_at_top_right,rgba(150,190,130,.18),transparent_60%)]'
              aria-hidden='true'
            />
            <div className='relative grid gap-6 lg:grid-cols-[minmax(0,1fr)_minmax(280px,420px)] lg:items-end'>
              <div>
                <p className='mb-2 text-xs font-semibold tracking-[.2em] text-emerald-200/75'>
                  {YUCORE_BRAND_NAME}
                </p>
                <h1 className='text-4xl font-semibold tracking-tight sm:text-6xl'>
                  {t('Model catalog')}
                </h1>
                <p className='mt-3 max-w-lg text-sm leading-6 text-emerald-50/70'>
                  {t(
                    'Compare model prices, supported inputs and API parameters.'
                  )}
                </p>
              </div>
              <SearchBar
                value={searchInput}
                onChange={setSearchInput}
                onClear={clearSearch}
                placeholder={t(
                  'Search model name, provider, endpoint, or tag...'
                )}
                className='min-w-0 [&_input]:bg-[#edf5ed]! [&_input]:text-[#172c23]! [&_input]:placeholder:text-[#435b51]!'
              />
            </div>
            <nav
              aria-label={t('Model categories')}
              className='yucore-model-catalog-shelves relative mt-7 flex flex-wrap gap-2 border-t border-white/12 pt-5'
            >
              {modelShelves.map(({ value, label, icon: Icon }) => (
                <button
                  type='button'
                  key={value}
                  aria-pressed={endpointTypeFilter === value}
                  onClick={() => setEndpointTypeFilter(value)}
                  className={cn(
                    'inline-flex min-h-11 items-center gap-2 rounded-full border px-4 text-sm font-medium transition-colors',
                    endpointTypeFilter === value
                      ? 'border-[#c9e5ac] bg-[#c9e5ac] text-[#162c21]'
                      : 'border-white/12 text-white/85 hover:bg-white/10'
                  )}
                >
                  <Icon aria-hidden='true' className='size-4' />
                  {t(label)}
                </button>
              ))}
            </nav>
          </header>

          <div className='mt-5'>
            <main className='min-w-0 space-y-4'>
              <PricingToolbar
                filteredCount={filteredModels.length}
                totalCount={models?.length}
                sortBy={sortBy}
                onSortChange={setSortBy}
                tokenUnit={tokenUnit}
                onTokenUnitChange={setTokenUnit}
                showRechargePrice={showRechargePrice}
                onRechargePriceChange={setShowRechargePrice}
                viewMode={viewMode}
                onViewModeChange={setViewMode}
                quotaTypeFilter={quotaTypeFilter}
                endpointTypeFilter={endpointTypeFilter}
                vendorFilter={vendorFilter}
                groupFilter={groupFilter}
                tagFilter={tagFilter}
                onQuotaTypeChange={setQuotaTypeFilter}
                onEndpointTypeChange={setEndpointTypeFilter}
                onVendorChange={setVendorFilter}
                onGroupChange={setGroupFilter}
                onTagChange={setTagFilter}
                vendors={vendors || []}
                groups={availableGroups}
                groupRatios={groupRatio}
                tags={availableTags}
                models={models || []}
                hasActiveFilters={hasActiveFilters}
                activeFilterCount={activeFilterCount}
                onClearFilters={clearFilters}
              />

              {renderPricingContent()}
            </main>
          </div>

          {selectedModel && (
            <ModelDetailsDrawer
              open={Boolean(selectedModel)}
              onOpenChange={(open) => {
                if (!open) setSelectedModelName(null)
              }}
              model={selectedModel}
              groupRatio={groupRatio || {}}
              usableGroup={usableGroup || {}}
              endpointMap={
                (endpointMap as Record<
                  string,
                  { path?: string; method?: string }
                >) || {}
              }
              autoGroups={autoGroups || []}
              priceRate={priceRate ?? 1}
              usdExchangeRate={usdExchangeRate ?? 1}
              tokenUnit={tokenUnit}
              showRechargePrice={showRechargePrice}
            />
          )}
        </PageTransition>
      </YucorePageShell>
    </PublicLayout>
  )
}
