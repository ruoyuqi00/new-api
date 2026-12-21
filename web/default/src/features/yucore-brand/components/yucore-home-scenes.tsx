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
import { ArrowRight, Check, FilePlus2, Network, Waves } from 'lucide-react'
import { useTranslation } from 'react-i18next'

const gatewayStages = [
  { label: 'Request', icon: FilePlus2 },
  { label: 'Model routing', icon: Network },
  { label: 'Streaming response', icon: Waves },
] as const

export function YucoreGatewayScene() {
  const { t } = useTranslation()

  return (
    <figure
      className='yucore-scroll-scene yucore-scroll-gateway'
      aria-label={t('API request, model routing, and streaming response')}
    >
      <svg
        className='yucore-gateway-rail'
        viewBox='0 0 600 140'
        preserveAspectRatio='none'
        aria-hidden='true'
      >
        <path d='M0 70 H600' />
        <path d='M116 70 C170 70 174 17 235 17 H353 C414 17 440 70 484 70' />
        <path d='M116 70 C170 70 174 123 235 123 H353 C414 123 440 70 484 70' />
        <path className='yucore-gateway-ink' d='M0 70 H600' pathLength={1} />
        <path
          className='yucore-gateway-ink yucore-gateway-branch'
          d='M116 70 C170 70 174 17 235 17 H353 C414 17 440 70 484 70'
          pathLength={1}
        />
        <path
          className='yucore-gateway-ink yucore-gateway-branch'
          d='M116 70 C170 70 174 123 235 123 H353 C414 123 440 70 484 70'
          pathLength={1}
        />
      </svg>
      <div className='yucore-gateway-stages' aria-hidden='true'>
        {gatewayStages.map(({ label, icon: Icon }) => (
          <div className='yucore-gateway-step' key={label}>
            <span className='yucore-gateway-emblem'>
              <Icon size={21} />
            </span>
            <span className='yucore-gateway-label'>{t(label)}</span>
          </div>
        ))}
      </div>
      <div className='yucore-gateway-send' aria-hidden='true'>
        <span>POST</span> <code>/v1/responses</code>
      </div>
      <div className='yucore-gateway-stream' aria-hidden='true'>
        <span />
        <span />
        <span />
      </div>
    </figure>
  )
}

const keyframe = '/yucore/prompt-library/image-to-video-motion.webp'

export function YucoreStudioScene() {
  const { t } = useTranslation()

  return (
    <figure
      className='yucore-scroll-scene yucore-scroll-studio'
      aria-label={t('A reference image becomes a moving scene')}
    >
      <div className='yucore-studio-frames' aria-hidden='true'>
        <div className='yucore-studio-reference'>
          <img
            src={keyframe}
            width={1024}
            height={1024}
            loading='lazy'
            decoding='async'
            alt=''
          />
          <span>{t('Reference image')}</span>
        </div>
        <ArrowRight className='yucore-studio-thread' size={20} />
        <div className='yucore-studio-result'>
          <div className='yucore-studio-film'>
            <img
              src={keyframe}
              width={1024}
              height={1024}
              loading='lazy'
              decoding='async'
              alt=''
            />
            <div className='yucore-studio-timeline'>
              <i />
            </div>
          </div>
          <span>{t('Video preview')}</span>
        </div>
      </div>
    </figure>
  )
}

const exampleUsage = [
  { id: '01', input: '784', output: '240' },
  { id: '02', input: '1,280', output: '412' },
  { id: '03', input: '560', output: '182' },
]

export function YucoreUsageScene() {
  const { t } = useTranslation()

  return (
    <figure
      className='yucore-scroll-scene yucore-scroll-usage'
      aria-labelledby='yucore-scroll-usage-example'
    >
      <figcaption id='yucore-scroll-usage-example'>
        {t('Example usage record')}
      </figcaption>
      <table>
        <thead>
          <tr>
            <th scope='col'>{t('Request')}</th>
            <th scope='col'>{t('Input tokens')}</th>
            <th scope='col'>{t('Output tokens')}</th>
            <th scope='col'>{t('Status')}</th>
          </tr>
        </thead>
        <tbody>
          {exampleUsage.map((row) => (
            <tr key={row.id}>
              <th scope='row'>#{row.id}</th>
              <td>{row.input}</td>
              <td>{row.output}</td>
              <td>
                <span className='yucore-usage-stamp'>
                  <Check size={14} aria-hidden='true' />
                  {t('Completed')}
                </span>
              </td>
            </tr>
          ))}
        </tbody>
      </table>
    </figure>
  )
}
