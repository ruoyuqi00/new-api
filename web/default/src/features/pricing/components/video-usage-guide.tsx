import { useTranslation } from 'react-i18next'

import catalog from '../catalog/video-api.json'
import { getVideoModelCapabilities } from '../lib/video-model'
import type { PricingModel } from '../types'
import { VideoModelSummary } from './video-model-summary'

export function VideoUsageGuide(props: { model: PricingModel }) {
  const { t } = useTranslation()
  const name = props.model.model_name
  const info = getVideoModelCapabilities(props.model)
  if (!info) return null

  let recommended = 'Generate a clip from a text prompt.'
  let cautions =
    'Choose the duration, aspect ratio and media fields listed for this model.'
  const seconds = info.duration?.max
  const details = (
    catalog as Record<
      string,
      {
        parameters: Record<
          string,
          { required?: boolean; default?: string | number | boolean }
        >
        notes?: string[]
        fixedResolution?: string
        maxReferenceItems?: number
      }
    >
  )[name]
  const defaults = Object.entries(details?.parameters ?? {})
    .filter(
      ([field, parameter]) =>
        !parameter.required &&
        parameter.default !== undefined &&
        ['duration', 'seconds', 'resolution', 'aspect_ratio', 'ratio'].includes(
          field
        )
    )
    .map(([field, parameter]) => `${field}: ${parameter.default}`)
  const required = Object.entries(details?.parameters ?? {})
    .filter(
      ([field, parameter]) =>
        parameter.required && !['model', 'prompt'].includes(field)
    )
    .map(([field]) => field)
  if (name === 'gemini-omni-1.2-flash') {
    recommended =
      'Generate from text, anchor the opening shot with a first frame, or guide the clip with reference images and videos.'
    cautions = 'Choose either a first frame or reference media.'
  } else if (name === 'kling-4.5' || name === 'kling-4.5-s') {
    recommended = 'Generate a 4–45 second clip from text, images or keyframes.'
    cautions =
      name === 'kling-4.5'
        ? '480p only. Up to six reference images; video and audio references are unavailable.'
        : 'Up to two images in total, including the first and last frames. Reference images are interpreted as opening and closing frames. Video and audio references are unavailable.'
  } else if (name === 'muse-video-2.0') {
    recommended =
      'Create a continuous 4–30 second clip with sound using multimodal references or continue an existing video.'
    cautions = 'Native 720p at 24 fps with sound. Omit resolution.'
  } else if (
    name.startsWith('mu1-muse-video-') ||
    name === 'muse-video-60s'
  ) {
    recommended =
      'Create a 720p, 24 fps clip with sound up to {{seconds}} seconds, or continue from the end of a shorter video.'
    cautions =
      'For continuation, put one public HTTPS MP4 in reference_videos. Set duration to the total output length, at least one second longer than the source, up to {{seconds}} seconds. Continuation follows the source style.'
  } else if (name === 'mu1-muse-video') {
    recommended =
      'Create a short 720p, 24 fps clip with sound from a prompt, images or keyframes.'
    cautions = 'Use the 20–60 second Muse models to continue an existing clip.'
  } else if (name === 'mu1-muse-director') {
    recommended =
      'Turn a script into a narrated video with multiple shots and recurring characters.'
    cautions =
      'Use script or script_url, character_bible for characters, and storyboard for shot directions.'
  } else if (name === 'mu1-muse-podcast') {
    recommended = 'Create a multi-speaker conversation and receive MP3 audio.'
    cautions =
      'Match speakers and voices by position. The result is MP3, and the video download endpoint does not support it.'
  } else if (name === 'topaz-video-upscale') {
    recommended = 'Upscale an existing clip or increase its frame rate.'
    cautions =
      'Supply a public HTTPS video. Upscale factor and target frame rate are strings. The result retains the source duration.'
  } else if (name.startsWith('omni-fast')) {
    recommended =
      'Turn a prompt, reference images or paired first and last frames into a short clip.'
    cautions = 'Each task produces about 10 seconds at 720p.'
  } else if (name.startsWith('omni-v2v')) {
    recommended =
      'Use an existing clip as a video reference for a short 720p result.'
    cautions =
      'Reference images and videos must each be at most 8 MB and 1080p.'
  } else if (name === 'vd1-vidu-q4') {
    recommended = 'Animate a reference image with optional audio.'
    cautions = 'Provide at least one reference image and an aspect ratio.'
  } else if (name.includes('grok-imagine-video-1.5')) {
    recommended =
      'Generate a short clip from a prompt or up to seven reference images.'
    cautions =
      'Use images as references. Video editing, continuation and frame inputs are unavailable.'
  } else if (name.endsWith('grok-imagine-video')) {
    recommended =
      'Generate a short clip from text or one image, or edit one source video.'
    cautions = 'Pass one source clip in reference_videos for video editing.'
  } else if (name === 'minimax-h3') {
    recommended =
      'Generate from text, use multiple media references, or animate keyframes.'
    cautions = 'Pick workflow_id before choosing size and reference inputs.'
  } else if (name === 'kl4-kling-4.0') {
    recommended =
      'Create a short 720p video using a prompt, images or keyframes.'
    cautions =
      'Use 5 seconds without reference images, or 6 seconds with reference images. Frames and reference images are mutually exclusive.'
  } else if (name === 'kl4-kling-4.0-flash') {
    recommended =
      'Create a short 720p video using a prompt, images or a first frame.'
    cautions =
      'Use 5 or 10 seconds without reference images, or 11 seconds with reference images. The first frame and reference images are mutually exclusive.'
  } else if (name === 'wan3.0-video' || name === 'wan3.0-video-prime') {
    recommended =
      'Generate from a prompt or guide the result with image, video and audio references.'
    cautions = 'Include a URL and duration in seconds for each reference video.'
  } else if (info.frames === 'both') {
    recommended =
      'Generate from text or guide the shot with first and last frames.'
    cautions = 'Check the frame and reference combinations in the API tab.'
  } else if (info.frames === 'first') {
    recommended = 'Generate from text or anchor the opening shot with an image.'
    cautions = 'Use a first frame only.'
  } else if (info.videos) {
    recommended =
      'Generate from a prompt or guide the result with video references.'
  } else if (info.audios) {
    recommended = 'Generate a clip with optional audio references.'
  } else if (info.images) {
    recommended =
      'Generate from a prompt or use reference images to guide the shot.'
  }

  return (
    <dl className='bg-card/60 grid gap-3 rounded-xl border p-4 text-sm leading-relaxed'>
      <div className='grid gap-1 sm:grid-cols-[7rem_1fr]'>
        <dt className='font-semibold'>{t('Recommended for')}</dt>
        <dd className='text-muted-foreground space-y-1'>
          <p>{t(recommended, { seconds })}</p>
          <p className='text-xs'>
            <VideoModelSummary model={props.model} />
          </p>
        </dd>
      </div>
      <div className='grid gap-1 sm:grid-cols-[7rem_1fr]'>
        <dt className='font-semibold'>{t('Usage notes')}</dt>
        <dd className='text-muted-foreground space-y-1'>
          <p>{t(cautions, { seconds })}</p>
          {(/^mu1-muse-video(?:-|$)/.test(name) ||
            name === 'muse-video-2.0' ||
            name === 'muse-video-60s') && (
            <p>
              {t(
                'Use style_preset for the look, skill_preset for camera effects, or custom_style and custom_skill for extra instructions.'
              )}
            </p>
          )}
          {defaults.length > 0 && (
            <p>{t('Default: {{value}}', { value: defaults.join(' · ') })}</p>
          )}
          {required.length > 0 && (
            <p>
              {t('Required')} · {required.join(' / ')}
            </p>
          )}
          {details?.notes
            ?.filter((note) => note !== cautions)
            .map((note) => (
              <p key={note}>
                {t(note, { resolution: details.fixedResolution })}
              </p>
            ))}
          {!!details?.maxReferenceItems && (
            <p>
              {t('Up to {{count}} reference items in total', {
                count: details.maxReferenceItems,
              })}
            </p>
          )}
        </dd>
      </div>
    </dl>
  )
}
