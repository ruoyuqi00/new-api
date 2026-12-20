import { cn } from '@/lib/utils'

interface YucoreMistDuelProps {
  className?: string
  intensity?: 'calm' | 'hero' | 'workbench'
}

export function YucoreMistDuel(props: YucoreMistDuelProps) {
  return (
    <div
      aria-hidden='true'
      className={cn(
        'yucore-mist-duel pointer-events-none absolute inset-0 z-[2] overflow-hidden',
        `yucore-mist-duel-${props.intensity ?? 'calm'}`,
        props.className
      )}
    >
      <div className='yucore-mist-duel-fog yucore-mist-duel-fog-back' />
      <div className='yucore-mist-duel-fog yucore-mist-duel-fog-front' />
      <svg
        className='yucore-mist-duel-scene absolute inset-x-0 bottom-[-4%] h-[min(62vh,38rem)] w-full'
        viewBox='0 0 1000 500'
        preserveAspectRatio='xMidYMax slice'
        focusable='false'
      >
        <defs>
          <linearGradient
            id='yucore-mist-duel-cyan'
            x1='0'
            x2='1'
            y1='0'
            y2='1'
          >
            <stop offset='0' stopColor='#bffaff' stopOpacity='0.8' />
            <stop offset='0.5' stopColor='#67e8f9' stopOpacity='0.42' />
            <stop offset='1' stopColor='#0e7490' stopOpacity='0' />
          </linearGradient>
          <linearGradient
            id='yucore-mist-duel-amber'
            x1='1'
            x2='0'
            y1='0'
            y2='1'
          >
            <stop offset='0' stopColor='#fff4b0' stopOpacity='0.78' />
            <stop offset='0.5' stopColor='#facc15' stopOpacity='0.4' />
            <stop offset='1' stopColor='#a16207' stopOpacity='0' />
          </linearGradient>
          <radialGradient id='yucore-mist-duel-aura'>
            <stop offset='0' stopColor='#d9fbff' stopOpacity='0.28' />
            <stop offset='0.42' stopColor='#67e8f9' stopOpacity='0.08' />
            <stop offset='1' stopColor='#67e8f9' stopOpacity='0' />
          </radialGradient>
          <linearGradient
            id='yucore-mist-duel-ground'
            x1='0'
            x2='0'
            y1='0'
            y2='1'
          >
            <stop offset='0' stopColor='#07191f' stopOpacity='0' />
            <stop offset='0.55' stopColor='#07191f' stopOpacity='0.48' />
            <stop offset='1' stopColor='#02070b' stopOpacity='0.92' />
          </linearGradient>
          <filter
            id='yucore-mist-duel-glow'
            x='-80%'
            y='-80%'
            width='260%'
            height='260%'
          >
            <feGaussianBlur stdDeviation='5' result='blur' />
            <feMerge>
              <feMergeNode in='blur' />
              <feMergeNode in='SourceGraphic' />
            </feMerge>
          </filter>
        </defs>

        <ellipse
          className='yucore-mist-duel-aura'
          cx='500'
          cy='270'
          rx='250'
          ry='190'
          fill='url(#yucore-mist-duel-aura)'
        />
        <path
          className='yucore-mist-duel-mountain-line'
          d='M0 362C130 328 202 348 302 320s155 36 251 2 166-44 248-8 132 24 199 5'
        />

        <g className='yucore-mist-duel-figure yucore-mist-duel-figure-cyan'>
          <circle className='yucore-mist-duel-head' cx='425' cy='226' r='14' />
          <path
            className='yucore-mist-duel-body'
            d='M421 242c-9 22-12 45-8 72l-12 58 25 4 15-45 15 46 25-6-23-61c-2-25-10-48-23-68z'
          />
          <path
            className='yucore-mist-duel-limb'
            d='M432 257 385 286 355 267'
          />
          <path
            className='yucore-mist-duel-limb'
            d='M450 254 492 262 526 241'
          />
          <path
            className='yucore-mist-duel-limb'
            d='M427 310 389 376 357 416'
          />
          <path
            className='yucore-mist-duel-limb'
            d='M451 314 482 375 515 408'
          />
          <path
            className='yucore-mist-duel-sash'
            d='M409 273c22 12 42 13 63 4'
          />
          <path
            className='yucore-mist-duel-blade yucore-mist-duel-blade-cyan'
            d='M492 262 574 218'
          />
        </g>

        <g className='yucore-mist-duel-figure yucore-mist-duel-figure-amber'>
          <circle className='yucore-mist-duel-head' cx='575' cy='220' r='14' />
          <path
            className='yucore-mist-duel-body'
            d='M568 237c11 20 14 44 10 70l12 57-25 5-16-44-14 45-25-6 23-61c2-25 10-48 22-66z'
          />
          <path
            className='yucore-mist-duel-limb'
            d='M565 253 517 265 486 240'
          />
          <path
            className='yucore-mist-duel-limb'
            d='M582 250 631 281 664 260'
          />
          <path
            className='yucore-mist-duel-limb'
            d='M571 306 610 370 643 409'
          />
          <path
            className='yucore-mist-duel-limb'
            d='M548 309 517 371 484 406'
          />
          <path
            className='yucore-mist-duel-sash'
            d='M529 267c22 12 42 12 64 3'
          />
          <path
            className='yucore-mist-duel-blade yucore-mist-duel-blade-amber'
            d='M517 265 435 215'
          />
        </g>

        <path
          className='yucore-mist-duel-crossing-blade'
          d='M486 257 527 239'
        />
        <path
          className='yucore-mist-duel-energy-arc yucore-mist-duel-energy-arc-cyan'
          d='M370 225Q500 120 630 236'
        />
        <path
          className='yucore-mist-duel-energy-arc yucore-mist-duel-energy-arc-amber'
          d='M405 302Q500 382 595 292'
        />
        <path
          className='yucore-mist-duel-ground'
          d='M0 356C188 326 322 392 500 360s322-25 500 4v136H0z'
          fill='url(#yucore-mist-duel-ground)'
        />
      </svg>
      <div className='yucore-mist-duel-vignette absolute inset-0' />
    </div>
  )
}
