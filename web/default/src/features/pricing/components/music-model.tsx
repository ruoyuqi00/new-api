import { useTranslation } from 'react-i18next'

import {
  CodeBlock,
  CodeBlockCopyButton,
} from '@/components/ai-elements/code-block'
import { useStatus } from '@/hooks/use-status'
import { resolvePublicAddresses } from '@/lib/public-addresses'

import {
  formatVideoTierPrice,
  type VideoTierFormatOptions,
} from '../lib/video-tier-price'
import type { PricingModel } from '../types'

export function MusicPrice(
  props: VideoTierFormatOptions & {
    model: PricingModel
    allTiers?: boolean
    groupRatio?: number
  }
) {
  const { t } = useTranslation()
  const price = props.model.music_pricing
  if (!price) return null
  const ratio = props.groupRatio ?? props.model.group_ratio?.MUSIC ?? 1
  const tiers = price.tiers ?? []
  if (props.allTiers && tiers.length) {
    return (
      <div className='space-y-2'>
        <p className='text-muted-foreground text-sm'>
          {t('Each duration and format is priced per successful task.')}
        </p>
        <div className='overflow-x-auto rounded-lg border'>
          <table className='w-full text-sm'>
            <thead className='bg-muted/50 text-left'>
              <tr>
                <th scope='col' className='p-2'>
                  {t('Duration')}
                </th>
                <th scope='col' className='p-2'>
                  {t('Format')}
                </th>
                <th scope='col' className='p-2'>
                  {t('Price')}
                </th>
              </tr>
            </thead>
            <tbody>
              {tiers.map((tier) => (
                <tr
                  key={`${tier.seconds}:${tier.format ?? ''}`}
                  className='border-t'
                >
                  <td className='p-2'>
                    {t('{{seconds}} seconds', { seconds: tier.seconds })}
                  </td>
                  <td className='p-2'>{tier.format ?? 'mp3 / mp3_hq'}</td>
                  <td className='p-2 font-mono tabular-nums'>
                    {formatVideoTierPrice(tier.amount * ratio, props)}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      </div>
    )
  }
  const amount = tiers.length
    ? Math.min(...tiers.map((tier) => tier.amount))
    : price.amount
  return (
    <span className='text-muted-foreground text-sm'>
      {tiers.length > 0 && <>{t('From')} </>}
      <span className='text-foreground font-mono font-semibold tabular-nums'>
        {formatVideoTierPrice(amount * ratio, props)}
      </span>
      {' / '}
      {price.unit === 'input_minute' ? t('input minute') : t('successful task')}
    </span>
  )
}

const modelNotes: Record<string, string> = {
  'elevenlabs-audio-isolation':
    'Provide the recording URL and its actual length in minutes. The shortest accepted recording is about 4.6 seconds.',
  'elevenlabs-voice-changer':
    'Register a voice with consent at POST /v1/audio/voices, then send its voice_id. The source MP3 or WAV may be up to five minutes.',
}

export function MusicModelApi(props: { model: PricingModel }) {
  const { t } = useTranslation()
  const { status } = useStatus()
  const base = resolvePublicAddresses(status).apiAddress
  const price = props.model.music_pricing
  if (!price) return null
  const example = [
    `curl "${base}/v1/music" \\`,
    '  -H "Authorization: Bearer $YUAI_API_KEY" \\',
    '  -H "Idempotency-Key: replace-with-a-unique-id" \\',
    '  -H "Content-Type: application/json" \\',
    `  -d '${JSON.stringify(price.example, null, 2)}'`,
  ].join('\n')
  const note = modelNotes[props.model.model_name]
  return (
    <div className='space-y-4'>
      <p className='text-sm'>{t(price.description)}</p>
      <p className='text-muted-foreground text-sm'>
        {t(
          'Use a key for the MUSIC group. Submit the JSON body, then poll the returned task ID. Download each data[].url using the same account.'
        )}
      </p>
      <div className='flex flex-wrap gap-2 font-mono text-xs'>
        {['POST /v1/music', 'POST /v1/music/quote', 'GET /v1/music/{id}'].map(
          (path) => (
            <code className='bg-muted rounded-md px-2 py-1' key={path}>
              {path}
            </code>
          )
        )}
      </div>
      <CodeBlock code={example} language='bash'>
        <CodeBlockCopyButton />
      </CodeBlock>
      {props.model.model_name.startsWith('suno-v6') && (
        <div className='text-muted-foreground space-y-2 text-sm'>
          <p>
            {t(
              'For Suno covers and continuations, send one MP3 or WAV reference. Reference-based generation accepts one to four. Each is limited to 10 MiB and 30 seconds. Continuations require continue_at, and Wild also requires suno_preview=true.'
            )}
          </p>
          <p>
            {t(
              'Custom lyrics require instrumental=false. Duration and preview controls require suno_preview=true and either lyrics or instrumental=true. Vocal gender requires lyrics. Negative tags apply to custom vocal songs.'
            )}
          </p>
        </div>
      )}
      {note && <p className='text-muted-foreground text-sm'>{t(note)}</p>}
      {props.model.model_name === 'elevenlabs-voice-changer' && (
        <CodeBlock
          code={`POST /v1/audio/voices\n${JSON.stringify({ model: props.model.model_name, name: 'My voice', url: 'https://example.com/sample.wav', consent: true }, null, 2)}`}
          language='text'
        >
          <CodeBlockCopyButton />
        </CodeBlock>
      )}
      <div className='overflow-x-auto rounded-lg border'>
        <table className='w-full text-left text-sm'>
          <thead className='bg-muted/50'>
            <tr>
              <th scope='col' className='p-2'>
                {t('Parameter')}
              </th>
              <th scope='col' className='p-2'>
                {t('Type')}
              </th>
              <th scope='col' className='p-2'>
                {t('Supported values')}
              </th>
            </tr>
          </thead>
          <tbody>
            <tr className='border-t'>
              <td className='p-2 font-mono'>model</td>
              <td className='p-2'>string</td>
              <td className='p-2'>{props.model.model_name}</td>
            </tr>
            <tr className='border-t'>
              <td className='p-2 font-mono'>async</td>
              <td className='p-2'>boolean</td>
              <td className='p-2'>
                {t(
                  'Default: true. false waits up to 25 seconds before returning a task ID.'
                )}
              </td>
            </tr>
            {Object.entries(price.parameters).map(([name, rule]) => {
              const details = [
                rule.required ? t('Required') : t('Optional'),
                rule.options?.join(' / '),
                rule.min !== undefined ? `${t('Minimum')} ${rule.min}` : '',
                rule.max !== undefined ? `${t('Maximum')} ${rule.max}` : '',
                rule.minLength !== undefined
                  ? t('At least {{count}} characters', {
                      count: rule.minLength,
                    })
                  : '',
                rule.maxLength !== undefined
                  ? t('At most {{count}} characters', { count: rule.maxLength })
                  : '',
                rule.default !== undefined
                  ? t('Default: {{value}}', { value: String(rule.default) })
                  : '',
              ].filter(Boolean)
              let kind = rule.type
              if (kind === 'choice') kind = 'string / number'
              if (kind === 'audio') kind = 'URL / URL[]'
              return (
                <tr className='border-t align-top' key={name}>
                  <td className='p-2 font-mono'>{name}</td>
                  <td className='p-2'>{kind}</td>
                  <td className='p-2'>{details.join(' · ')}</td>
                </tr>
              )
            })}
          </tbody>
        </table>
      </div>
    </div>
  )
}
