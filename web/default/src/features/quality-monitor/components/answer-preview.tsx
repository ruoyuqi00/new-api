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
import DOMPurify from 'dompurify'
import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'

import { extractSvgAnswers } from '../lib/svg-answers'

// SVGs stay in an opaque, scriptless frame. CSP also blocks CSS/image network
// requests, while native SVG and CSS animations remain available for review.
function SvgFrame(props: { svg: string; index: number }) {
  const { t } = useTranslation()
  const document = useMemo(() => {
    const purifier = DOMPurify(window)
    purifier.addHook('uponSanitizeAttribute', (_node, attribute) => {
      if (['href', 'xlink:href', 'src'].includes(attribute.attrName)) {
        const value = attribute.attrValue.trim()
        attribute.keepAttr =
          value.startsWith('#') ||
          /^data:image\/(png|jpeg|gif|webp);base64,[\da-z+/=\s]+$/i.test(value)
      }
    })
    const svg = purifier.sanitize(props.svg, {
      USE_PROFILES: { svg: true, svgFilters: true },
      ADD_TAGS: [
        'animate',
        'animateTransform',
        'animateMotion',
        'mpath',
        'set',
      ],
      FORBID_TAGS: ['script', 'foreignObject', 'a'],
    })
    return `<!doctype html><html><head><meta charset="utf-8"><meta http-equiv="Content-Security-Policy" content="default-src 'none'; script-src 'none'; style-src 'unsafe-inline'; img-src data:; font-src 'none'; connect-src 'none'; frame-src 'none'; object-src 'none'; base-uri 'none'; form-action 'none'"><meta name="referrer" content="no-referrer"><style>html,body{margin:0;min-height:100%;background:#fff;color:#172033}body{display:grid;place-items:center;padding:16px;box-sizing:border-box}svg{max-width:100%;height:auto;max-height:560px}</style></head><body>${svg}</body></html>`
  }, [props.svg])
  return (
    <iframe
      title={t('SVG preview {{number}}', { number: props.index + 1 })}
      sandbox=''
      referrerPolicy='no-referrer'
      srcDoc={document}
      className='h-96 w-full rounded-lg border bg-white sm:h-[32rem]'
    />
  )
}

export function AnswerPreview(props: { answer: string }) {
  const { t } = useTranslation()
  const [visible, setVisible] = useState(false)
  const svgs = useMemo(() => extractSvgAnswers(props.answer), [props.answer])
  if (svgs.length === 0) return null
  return (
    <div className='grid min-w-0 gap-3'>
      <div className='flex flex-wrap items-center gap-3'>
        <Button
          type='button'
          variant='outline'
          size='sm'
          aria-expanded={visible}
          onClick={() => setVisible(!visible)}
        >
          {visible ? t('Hide SVG preview') : t('Preview SVG animation')}
        </Button>
        <p className='text-muted-foreground text-xs'>
          {t(
            'SVG and CSS animations can be previewed. Scripts and external resources are disabled.'
          )}
        </p>
      </div>
      {visible &&
        svgs
          .slice(0, 6)
          .map((svg, index) => (
            <SvgFrame key={svg.offset} svg={svg.source} index={index} />
          ))}
      {visible && svgs.length > 6 && (
        <p className='text-muted-foreground text-xs'>
          {t(
            'Showing the first 6 SVG previews. The full source is available below.'
          )}
        </p>
      )}
    </div>
  )
}
