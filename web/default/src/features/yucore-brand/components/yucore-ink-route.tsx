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
import { useEffect, useId, useRef } from 'react'
import { useTranslation } from 'react-i18next'

const route =
  'M119 457 C195 418 194 365 273 378 S422 435 480 342 S516 221 609 225 S765 161 902 154'
const branches = [
  {
    path: 'M480 342 C583 383 643 338 754 373',
    endX: 754,
    endY: 373,
    start: 0.37,
    end: 0.63,
  },
  {
    path: 'M609 225 C668 229 711 278 769 276',
    endX: 769,
    endY: 276,
    start: 0.47,
    end: 0.73,
  },
]
const stations = [
  {
    label: 'API request',
    x: 119,
    y: 457,
    labelY: 515,
    leader: 'M119 470 V495',
    activation: 0.08,
  },
  {
    label: 'Model routing',
    x: 480,
    y: 342,
    labelY: 400,
    leader: 'M480 355 V380',
    activation: 0.36,
  },
  {
    label: 'Usage records',
    x: 902,
    y: 154,
    labelY: 108,
    leader: 'M902 141 V123',
    activation: 0.65,
  },
]
const duration = '8s'

export function YucoreInkRoute(props: { animated: boolean; playing: boolean }) {
  const { t } = useTranslation()
  const routeId = useId()
  const svgRef = useRef<SVGSVGElement>(null)

  useEffect(() => {
    const svg = svgRef.current
    if (!svg) return
    if (props.playing) svg.unpauseAnimations()
    else svg.pauseAnimations()
  }, [props.animated, props.playing])

  return (
    <svg
      ref={svgRef}
      className='yucore-ink-route'
      viewBox='0 0 1000 580'
      aria-hidden='true'
      focusable='false'
    >
      <defs>
        <path id={routeId} d={route} />
      </defs>
      <path className='yucore-ink-route-guide' d={route} />
      {branches.map(({ path, endX, endY }) => (
        <g key={path} className='yucore-ink-route-guide'>
          <path d={path} />
          <circle
            cx={endX}
            cy={endY}
            r='3.5'
            fill='var(--paper-route-station)'
          />
        </g>
      ))}
      <g className='yucore-ink-route-drawn' fill='none' strokeLinecap='round'>
        {props.animated && (
          <animate
            attributeName='opacity'
            values='1;1;0;0'
            keyTimes='0;0.81;0.96;1'
            dur={duration}
            repeatCount='indefinite'
          />
        )}
        <path
          d={route}
          pathLength={1}
          strokeDasharray={1}
          strokeDashoffset={props.animated ? 1 : 0}
        >
          {props.animated && (
            <animate
              attributeName='stroke-dashoffset'
              values='1;1;0;0'
              keyTimes='0;0.08;0.66;1'
              dur={duration}
              repeatCount='indefinite'
            />
          )}
        </path>
        {branches.map(({ path, start, end }) => (
          <path
            key={path}
            className='yucore-ink-route-branch'
            d={path}
            pathLength={1}
            strokeDasharray={1}
            strokeDashoffset={props.animated ? 1 : 0}
          >
            {props.animated && (
              <animate
                attributeName='stroke-dashoffset'
                values='1;1;0;0'
                keyTimes={`0;${start};${end};1`}
                dur={duration}
                repeatCount='indefinite'
              />
            )}
          </path>
        ))}
      </g>
      {stations.map(({ label, x, y, labelY, leader, activation }) => (
        <g key={label} className='yucore-ink-route-station'>
          <path d={leader} />
          <circle cx={x} cy={y} r='13' />
          <circle cx={x} cy={y} r='4.5' />
          {props.animated && (
            <circle
              className='yucore-ink-route-ripple'
              cx={x}
              cy={y}
              r='13'
              opacity='0'
            >
              <animate
                attributeName='r'
                values='13;13;29;29'
                keyTimes={`0;${activation};${activation + 0.15};1`}
                dur={duration}
                repeatCount='indefinite'
              />
              <animate
                attributeName='opacity'
                values='0;0;0.8;0;0'
                keyTimes={`0;${activation};${activation + 0.03};${activation + 0.15};1`}
                dur={duration}
                repeatCount='indefinite'
              />
            </circle>
          )}
          <text x={x} y={labelY} textAnchor='middle'>
            {t(label)}
          </text>
        </g>
      ))}
      {props.animated && (
        <g className='yucore-ink-route-tracer' opacity='0'>
          <circle r='14' />
          <circle r='6' />
          <animate
            attributeName='opacity'
            values='0;0;1;1;0;0'
            keyTimes='0;0.07;0.10;0.69;0.78;1'
            dur={duration}
            repeatCount='indefinite'
          />
          <animateMotion
            calcMode='linear'
            keyTimes='0;0.08;0.66;1'
            keyPoints='0;0;1;1'
            dur={duration}
            repeatCount='indefinite'
          >
            <mpath href={`#${routeId}`} />
          </animateMotion>
        </g>
      )}
    </svg>
  )
}
