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
import { useEffect, useMemo, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
import { cn } from '@/lib/utils'

import type { ArtworkAnswer } from '../lib/artwork-answers'

// Generated pages never enter the application DOM. HTML animation scripts run
// in an opaque sandbox with no parent access, storage, forms or external assets.
export function ArtworkFrame(props: {
  artwork: ArtworkAnswer
  index: number
  compact?: boolean
}) {
  const { t } = useTranslation()
  const container = useRef<HTMLDivElement>(null)
  const [inView, setInView] = useState(false)
  const [pageVisible, setPageVisible] = useState(false)
  useEffect(() => {
    const target = container.current
    if (!target) return
    if (!('IntersectionObserver' in window)) {
      setInView(true)
      return
    }
    const observer = new IntersectionObserver(
      ([entry]) => setInView(entry.isIntersecting),
      { threshold: 0.01 }
    )
    observer.observe(target)
    return () => observer.disconnect()
  }, [])
  useEffect(() => {
    const update = () => setPageVisible(!window.document.hidden)
    update()
    window.document.addEventListener('visibilitychange', update)
    return () => window.document.removeEventListener('visibilitychange', update)
  }, [])
  const active = inView && pageVisible
  const document = useMemo(() => {
    if (!active) return undefined
    const isHtml = props.artwork.kind === 'html'
    const purifier = DOMPurify(window)
    const scripts = new Map<string, string>()
    if (isHtml) {
      purifier.addHook('uponSanitizeElement', (node, data) => {
        if (
          data.tagName !== 'script' ||
          !(node instanceof Element) ||
          node.namespaceURI !== 'http://www.w3.org/1999/xhtml'
        ) {
          return
        }
        const id = Array.from(
          window.crypto.getRandomValues(new Uint32Array(4)),
          (value) => value.toString(16)
        ).join('-')
        const marker = `__MONITOR_SCRIPT_${id}__`
        scripts.set(marker, node.textContent || '')
        // DOMPurify's XML guard interprets ordinary JS comparisons such as
        // a<6 as markup. Keep the guard for mixed SVG/HTML and restore script
        // text only inside surviving script tags in the isolated document.
        node.textContent = marker
      })
    }
    purifier.addHook('uponSanitizeAttribute', (_node, attribute) => {
      if (['href', 'xlink:href', 'src'].includes(attribute.attrName)) {
        const value = attribute.attrValue.trim()
        attribute.keepAttr =
          value.startsWith('#') ||
          /^data:image\/(png|jpeg|gif|webp);base64,[\da-z+/=\s]+$/i.test(value)
      }
    })
    let content = purifier.sanitize(props.artwork.source, {
      USE_PROFILES: { html: isHtml, svg: true, svgFilters: true },
      ADD_TAGS: [
        'animate',
        'animateTransform',
        'animateMotion',
        'mpath',
        'set',
        ...(isHtml ? ['script'] : []),
      ],
      FORBID_TAGS: [
        'foreignObject',
        'a',
        'base',
        'meta',
        'link',
        'iframe',
        'frame',
        'object',
        'embed',
        'form',
        ...(isHtml ? [] : ['script']),
      ],
      FORBID_ATTR: [
        'action',
        'formaction',
        'target',
        'download',
        'ping',
        'srcset',
      ],
      WHOLE_DOCUMENT: isHtml,
      FORCE_BODY: !isHtml,
    })
    if (isHtml) {
      content = content.replaceAll(
        /(<script\b[^>]*>)(__MONITOR_SCRIPT_[\da-f-]+__)(<\/script>)/gi,
        (tag, open: string, marker: string, close: string) =>
          scripts.has(marker) ? open + scripts.get(marker) + close : tag
      )
    }
    const scriptPolicy = isHtml ? "'unsafe-inline'" : "'none'"
    const layout = isHtml
      ? ''
      : 'body{display:grid;place-items:center;padding:16px;box-sizing:border-box}svg{max-width:100%;height:auto;max-height:560px}'
    const bootstrap = isHtml
      ? `<script>for(const key of ['RTCPeerConnection','webkitRTCPeerConnection']){Object.defineProperty(globalThis,key,{value:undefined,writable:false,configurable:false})}</script>`
      : ''
    const guard = `<meta charset="utf-8"><meta http-equiv="Content-Security-Policy" content="default-src 'none'; script-src ${scriptPolicy}; style-src 'unsafe-inline'; img-src data:; font-src 'none'; connect-src 'none'; child-src 'none'; frame-src 'none'; worker-src 'none'; object-src 'none'; base-uri 'none'; form-action 'none'"><meta name="referrer" content="no-referrer">${bootstrap}<style>html,body{margin:0;min-height:100%;background:#fff;color:#172033}*{box-sizing:border-box}${layout}</style>`
    const inner = isHtml
      ? `<!doctype html>${content.replace(/<head\b[^>]*>/i, (head) => head + guard)}`
      : `<!doctype html><html><head>${guard}</head><body>${content}</body></html>`
    const escaped = inner
      .replaceAll('&', '&amp;')
      .replaceAll('"', '&quot;')
      .replaceAll('<', '&lt;')
      .replaceAll('>', '&gt;')
    // Keep generated pages in a nested opaque context. If a generated script
    // tries to navigate itself, the outer srcdoc policy prevents network loads.
    return `<!doctype html><html><head><meta http-equiv="Content-Security-Policy" content="default-src 'none'; script-src ${scriptPolicy}; style-src 'unsafe-inline'; img-src data:; child-src about:; frame-src about:; connect-src 'none'; object-src 'none'; base-uri 'none'; form-action 'none'"><meta name="referrer" content="no-referrer"><style>html,body{margin:0;height:100%;background:#fff}iframe{display:block;width:100%;height:100%;min-height:100%;border:0}</style></head><body><iframe title="Generated animation" sandbox="${isHtml ? 'allow-scripts' : ''}" referrerpolicy="no-referrer" srcdoc="${escaped}"></iframe></body></html>`
  }, [props.artwork, active])
  return (
    <div
      ref={container}
      className={cn(
        'relative w-full overflow-hidden bg-white',
        props.compact ? 'h-full' : 'h-96 rounded-lg border sm:h-[32rem]'
      )}
    >
      {!active && (
        <div className='absolute inset-0 grid place-items-center p-4 text-xs text-slate-500'>
          {t('Animation preview')}
        </div>
      )}
      {active && (
        <iframe
          title={t('Animation preview {{number}}', { number: props.index + 1 })}
          sandbox={props.artwork.kind === 'html' ? 'allow-scripts' : ''}
          referrerPolicy='no-referrer'
          allow="camera 'none'; microphone 'none'; geolocation 'none'; payment 'none'; clipboard-read 'none'; clipboard-write 'none'"
          loading='lazy'
          srcDoc={document}
          className={cn(
            'h-full w-full border-0 bg-white',
            props.compact && 'pointer-events-none'
          )}
          tabIndex={props.compact ? -1 : undefined}
        />
      )}
    </div>
  )
}

export function AnswerPreview(props: { artworks: ArtworkAnswer[] }) {
  const { t } = useTranslation()
  const [visible, setVisible] = useState(true)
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
          {visible ? t('Hide animation') : t('Show animation')}
        </Button>
      </div>
      {visible &&
        props.artworks
          .slice(0, 6)
          .map((artwork, index) => (
            <ArtworkFrame
              key={artwork.offset}
              artwork={artwork}
              index={index}
            />
          ))}
      {visible && props.artworks.length > 6 && (
        <p className='text-muted-foreground text-xs'>
          {t('Showing the first 6 animations.')}
        </p>
      )}
    </div>
  )
}
