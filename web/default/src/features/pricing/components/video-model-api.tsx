import { Link } from '@tanstack/react-router'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import type { BundledLanguage } from 'shiki'

import {
  CodeBlock,
  CodeBlockCopyButton,
} from '@/components/ai-elements/code-block'
import { StaticDataTable } from '@/components/data-table'
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs'

import catalog from '../catalog/video-api.json'
import type { PricingModel } from '../types'

type VideoParameter = {
  type: string
  required?: boolean
  minimum?: number
  maximum?: number
  maxItems?: number
  maxLength?: number
  value?: string
  options?: (string | number)[]
  suggested?: boolean
  default?: string | number | boolean
  extraValues?: number[]
  alias?: string
  condition?: string
}

type VideoApiSpec = {
  parameters: Record<string, VideoParameter>
  example: Record<string, unknown>
  rule?: keyof typeof ruleLabels
  referenceExclusive?: boolean
  notes?: string[]
  fixedResolution?: string
  maxReferenceItems?: number
  pixelSizes?: string[][]
  parameterExample?: Record<string, unknown>
}

const ruleLabels = {
  last_requires_first: 'The last frame requires a first frame.',
  frames_no_aspect_ratio:
    'The last frame requires a first frame. Frames and reference media are mutually exclusive. Omit aspect_ratio when providing a first frame.',
  wan: 'The last frame requires a first frame. Frames and reference media are mutually exclusive. Use either file_url or link_url, with prompt_extend enabled.',
  frames_require_first:
    'The last frame requires a first frame. Frames and reference media are mutually exclusive.',
  kling:
    'Use 5 seconds without reference images, or 6 seconds with reference images. Frames and reference images are mutually exclusive.',
  kling_flash:
    'Use 5 or 10 seconds without reference images, or 11 seconds with reference images. The first frame and reference images are mutually exclusive.',
  director:
    'Use script or script_url for the script. The final duration follows the storyboard.',
  podcast:
    'Match speakers and voices by position. The result is MP3, and the video download endpoint does not support it.',
  topaz:
    'Supply a public HTTPS video. Upscale factor and target frame rate are strings. The result retains the source duration.',
  limited_routes: 'Some routes restrict 1080p, aspect ratios, or frame inputs.',
  continue:
    'For continuation, supply one public MP4. The requested total duration must exceed the source duration by at least one second.',
  omni: 'Reference images and videos must each be at most 8 MB and 1080p.',
  pixel_size: 'Use a supported pixel size for the selected tier.',
  timed_videos:
    'Include a URL and duration in seconds for each reference video.',
  auto_duration: 'Use -1 to set the duration automatically.',
} as const

const fieldLabels: Record<string, string> = {
  model: 'Use the model ID shown on this page.',
  prompt: 'Text prompt',
  duration: 'Output duration in seconds',
  seconds: 'Output duration in seconds',
  resolution: 'Resolution',
  aspect_ratio: 'Aspect ratio',
  size: 'Pixel dimensions',
  reference_image_urls: 'Public HTTPS reference image URLs',
  reference_videos: 'Public HTTPS reference video URLs',
  reference_audios: 'Public HTTPS reference audio URLs',
  images: 'Public HTTPS reference image URLs',
  videos: 'Reference video inputs',
  audios: 'Public HTTPS reference audio URLs',
  first_image_url: 'Public HTTPS URL for the first frame',
  last_image_url: 'Public HTTPS URL for the last frame',
  video_url: 'Public HTTPS source video URL',
  previous_video: 'Public HTTPS video URL for continuation',
  script: 'Video script',
  script_url: 'Public HTTPS script URL',
  target_fps: 'Output frame rate',
  upscale_factor: 'Upscale factor',
  topaz_model: 'Upscaling model',
  file_url: 'Public HTTPS file URL',
  link_url: 'Public HTTPS webpage URL',
  prompt_extend: 'Rewrite prompt',
  negative_prompt: 'Negative prompt',
  seed: 'Seed',
  generate_audio: 'Generate audio',
  watermark: 'Watermark',
  camera_movement: 'Camera movement',
  mute_voice: 'Mute voices',
  speakers: 'Speakers',
  voices: 'Voices',
  language: 'Language',
  style: 'Style',
  style_preset: 'Style preset',
  skill_preset: 'Camera movement preset',
  custom_style: 'Custom style notes',
  custom_skill: 'Custom camera instructions',
  character_bible: 'Character descriptions',
  storyboard: 'Storyboard',
  workflow_id: 'Workflow ID',
  ratio: 'Aspect ratio',
  image_urls: 'Public HTTPS reference image URLs',
  reference_images: 'Public HTTPS reference image URLs',
  input_reference: 'Public image URL',
  reference_video: 'Public HTTPS reference video URL',
  reference_audio: 'Public HTTPS reference audio URL',
  content: 'Text and media objects',
  materials: 'Reference media objects',
  input: 'Structured media input',
  mode: 'Mode',
  omni_reference_task_type: 'Reference task mode',
  output_format: 'Output format',
  return_last_frame: 'Return the last frame',
  web_search: 'Web search',
  camera_fixed: 'Fixed camera',
  prompt_enhance: 'Rewrite prompt',
  generateAudio: 'Generate audio',
}

const museFields: Record<string, string> = {
  prompt:
    'Describe the subject, action, lighting and camera. Chinese and English prompts are supported.',
  aspect_ratio:
    'Use 16:9 for landscape, 9:16 for portrait or 1:1 for square. Output is 720p at 24 fps.',
  camera_movement:
    'Describe the camera move in words or use a cue such as pan_left, zoom_in or orbit.',
  custom_skill:
    'Add specific camera or staging instructions to the motion preset.',
  custom_style: 'Add visual details to the selected style preset.',
  duration:
    'Set the total output length in seconds. For continuation, include the source clip in that total.',
  negative_prompt: 'List elements to avoid, such as blur, watermarks or text.',
  script: 'Send the script as text for a scripted sequence.',
  seed: 'Reuse a seed with the same prompt and aspect ratio for more consistent composition. Omit it for a random seed.',
  skill_preset:
    'Try occlusion_wipe or micro_drama_hook for a specific camera effect.',
  style: 'Describe the visual style or choose a value from style_preset.',
  style_preset: 'Choose a visual preset or use none for free-form styling.',
  reference_videos:
    'For continuation, provide one publicly accessible HTTPS MP4.',
}

function videoFieldDescription(model: string, field: string) {
  if (model === 'mu1-muse-video' && field === 'duration') return undefined
  if (model === 'muse-video-2.0') {
    if (field === 'duration') return fieldLabels.duration
    if (field === 'reference_videos') return fieldLabels.reference_videos
    if (field === 'aspect_ratio')
      return 'Native 720p at 24 fps with sound; six aspect ratios are supported.'
    return museFields[field] ?? fieldLabels[field]
  }
  return /^mu1-muse-video(?:-|$)/.test(model) || model === 'muse-video-60s'
    ? museFields[field]
    : undefined
}

const languages = [
  { id: 'curl', label: 'cURL', highlighter: 'bash' },
  { id: 'python', label: 'Python', highlighter: 'python' },
  { id: 'node', label: 'Node.js', highlighter: 'javascript' },
  { id: 'go', label: 'Go', highlighter: 'go' },
] as const satisfies readonly {
  id: string
  label: string
  highlighter: BundledLanguage
}[]
type Language = (typeof languages)[number]['id']

const mediaHost = 'https://vip.yuaiapi.com'
const createPath = '/v1/videos'
const pollPath = '/v1/videos/{task_id}'
const downloadPath = '/v1/videos/{task_id}/content'

function requestSample(language: Language, body?: string): string {
  const url = mediaHost + createPath
  const post = body !== undefined
  if (language === 'python') {
    return [
      'import json, os, requests',
      '',
      post ? `url = "${url}"` : `url = "${url}/" + os.environ["TASK_ID"]`,
      'headers = {"Authorization": "Bearer " + os.environ["YUAPI_API_KEY"]}',
      ...(post ? [`body = json.loads('''${body}''')`] : []),
      post
        ? 'response = requests.post(url, headers=headers, json=body, timeout=60)'
        : 'response = requests.get(url, headers=headers, timeout=30)',
      'response.raise_for_status()',
      'print(response.json())',
    ].join('\n')
  }
  if (language === 'node') {
    return [
      post
        ? `const url = "${url}"`
        : `const url = "${url}/" + encodeURIComponent(process.env.TASK_ID)`,
      'const response = await fetch(url, {',
      ...(post
        ? ['  method: "POST",', `  body: JSON.stringify(${body}),`]
        : []),
      '  headers: { Authorization: "Bearer " + process.env.YUAPI_API_KEY, "Content-Type": "application/json" },',
      '})',
      'if (!response.ok) throw new Error(await response.text())',
      'console.log(await response.json())',
    ].join('\n')
  }
  if (language === 'go') {
    return [
      'package main',
      '',
      'import ("fmt"; "io"; "net/http"; "os"; "strings"; "time")',
      '',
      'func main() {',
      ...(post ? [`  body := ${JSON.stringify(body)}`] : []),
      post
        ? `  req, err := http.NewRequest("POST", "${url}", strings.NewReader(body))`
        : `  req, err := http.NewRequest("GET", "${url}/" + strings.TrimSpace(os.Getenv("TASK_ID")), nil)`,
      '  if err != nil { panic(err) }',
      '  req.Header.Set("Authorization", "Bearer " + os.Getenv("YUAPI_API_KEY"))',
      ...(post ? ['  req.Header.Set("Content-Type", "application/json")'] : []),
      '  client := &http.Client{Timeout: 60 * time.Second}',
      '  response, err := client.Do(req)',
      '  if err != nil { panic(err) }',
      '  defer response.Body.Close()',
      '  fmt.Println(response.Status)',
      '  _, _ = io.Copy(os.Stdout, response.Body)',
      '}',
    ].join('\n')
  }
  return [
    `curl --fail-with-body "${url}${post ? '' : '/$TASK_ID'}" \\`,
    `  -H "Authorization: Bearer $YUAPI_API_KEY"${post ? ' \\' : ''}`,
    ...(post
      ? [
          "  -H 'Content-Type: application/json' \\",
          `  --data-binary '${body}'`,
        ]
      : []),
  ].join('\n')
}

export function VideoModelApi(props: { model: PricingModel }) {
  const { t } = useTranslation()
  const [language, setLanguage] = useState<Language>('curl')
  const spec = (catalog as Record<string, VideoApiSpec>)[props.model.model_name]
  const selected =
    languages.find((item) => item.id === language) ?? languages[0]
  const requestBody = JSON.stringify(
    {
      model: props.model.model_name,
      ...(spec?.parameters.prompt
        ? { prompt: 'A red cube sits on a white table.' }
        : {}),
      ...spec?.example,
    },
    null,
    2
  )
  const parameters = Object.entries(spec?.parameters ?? {}).map(
    ([name, parameter]) => ({ name, ...parameter })
  )
  const endpoints = [
    { verb: 'POST', path: createPath, label: 'Create a video task' },
    { verb: 'GET', path: pollPath, label: 'Poll the task and get the result' },
    {
      verb: 'POST',
      path: '/v1/video/quote',
      label: 'Quote without generating',
    },
  ]
  if (props.model.model_name !== 'mu1-muse-podcast') {
    endpoints.splice(2, 0, {
      verb: 'GET',
      path: downloadPath,
      label: 'Download the video',
    })
  }

  return (
    <div className='space-y-6'>
      <section className='bg-card/60 space-y-3 rounded-xl border p-4'>
        <h3 className='text-sm font-semibold'>{t('API endpoints')}</h3>
        <dl className='space-y-2 text-sm'>
          {endpoints.map((item) => (
            <div
              key={item.path}
              className='flex flex-wrap items-baseline gap-x-3 gap-y-1'
            >
              <dt>
                <code className='bg-muted rounded px-1.5 py-0.5 text-xs'>
                  {item.verb} {item.path}
                </code>
              </dt>
              <dd className='text-muted-foreground text-xs'>{t(item.label)}</dd>
            </div>
          ))}
        </dl>
      </section>

      {spec && (
        <section className='space-y-3'>
          <div className='flex flex-wrap items-center justify-between gap-2'>
            <h3 className='text-sm font-semibold'>{t('Code samples')}</h3>
            <Tabs
              value={language}
              onValueChange={(id) => setLanguage(id as Language)}
            >
              <TabsList>
                {languages.map((item) => (
                  <TabsTrigger key={item.id} value={item.id}>
                    {item.label}
                  </TabsTrigger>
                ))}
              </TabsList>
            </Tabs>
          </div>
          <p className='text-muted-foreground text-xs'>
            {t(
              'Set YUAPI_API_KEY to your API key. Set TASK_ID to the returned id.'
            )}
          </p>
          <h4 className='text-muted-foreground text-xs font-medium'>
            {t('Create a video task')}
          </h4>
          <CodeBlock
            code={requestSample(selected.id, requestBody)}
            language={selected.highlighter}
          >
            <CodeBlockCopyButton />
          </CodeBlock>
          <h4 className='text-muted-foreground text-xs font-medium'>
            {t('Poll the task and get the result')}
          </h4>
          <CodeBlock
            code={requestSample(selected.id)}
            language={selected.highlighter}
          >
            <CodeBlockCopyButton />
          </CodeBlock>
        </section>
      )}

      {spec && parameters.length > 0 && (
        <section className='space-y-3'>
          <h3 className='text-sm font-semibold'>{t('Supported parameters')}</h3>
          <StaticDataTable
            tableClassName='table-fixed text-xs'
            data={parameters}
            getRowKey={(p) => p.name}
            columns={[
              {
                id: 'field',
                header: t('Parameter'),
                className: 'w-[37%] sm:w-[30%]',
                cellClassName: 'align-top whitespace-normal',
                cell: (p) => (
                  <div className='space-y-1'>
                    <code className='break-all'>{p.name}</code>
                    <div className='text-muted-foreground break-words'>
                      <code>{p.type}</code>
                      {p.required && <span> · {t('Required')}</span>}
                    </div>
                  </div>
                ),
              },
              {
                id: 'constraints',
                header: t('Description and constraints'),
                cellClassName: 'align-top whitespace-normal',
                cell: (p) => {
                  const description =
                    videoFieldDescription(props.model.model_name, p.name) ??
                    fieldLabels[p.name]
                  const constraints: string[] = []
                  if (p.value !== undefined) constraints.push(p.value)
                  if (p.options?.length) {
                    constraints.push(
                      p.suggested
                        ? t('Suggested values: {{values}}', {
                            values: p.options.join(' / '),
                          })
                        : p.options.join(' / ')
                    )
                  } else if (
                    p.minimum !== undefined &&
                    p.maximum !== undefined
                  ) {
                    constraints.push(`${p.minimum}–${p.maximum}`)
                  } else if (p.minimum !== undefined) {
                    constraints.push(`≥${p.minimum}`)
                  } else if (p.maximum !== undefined) {
                    constraints.push(`≤${p.maximum}`)
                  }
                  if (p.extraValues?.length) {
                    constraints.push(p.extraValues.join(' / '))
                  }
                  if (p.maxItems !== undefined) {
                    constraints.push(
                      t('Up to {{count}} items', { count: p.maxItems })
                    )
                  }
                  if (p.maxLength !== undefined) {
                    constraints.push(
                      t('Up to {{count}} characters', { count: p.maxLength })
                    )
                  }
                  if (p.default !== undefined) {
                    constraints.push(
                      t('Default: {{value}}', { value: p.default })
                    )
                  }
                  if (p.alias) {
                    constraints.push(
                      t('Alias for {{field}}', { field: p.alias })
                    )
                  }
                  return (
                    <div className='space-y-1 break-words'>
                      {description && (
                        <div>{t(description, { seconds: p.maximum })}</div>
                      )}
                      {constraints.length > 0 && (
                        <div className='text-muted-foreground'>
                          {constraints.join(' · ')}
                        </div>
                      )}
                      {p.condition && <div>{t(p.condition)}</div>}
                    </div>
                  )
                },
              },
            ]}
          />
        </section>
      )}

      {spec &&
        (spec.notes?.length ||
          spec.rule ||
          spec.referenceExclusive ||
          spec.maxReferenceItems) && (
          <section className='space-y-2'>
            <h3 className='text-sm font-semibold'>
              {t('Parameter combinations and media requirements')}
            </h3>
            <ul className='text-muted-foreground list-disc space-y-1 pl-5 text-sm'>
              {spec.notes?.map((note) => (
                <li key={note}>
                  {t(note, { resolution: spec.fixedResolution })}
                </li>
              ))}
              {spec.referenceExclusive && (
                <li>
                  {t('Frames and reference media are mutually exclusive.')}
                </li>
              )}
              {spec.rule && <li>{t(ruleLabels[spec.rule])}</li>}
              {spec.maxReferenceItems && (
                <li>
                  {t('Up to {{count}} reference items in total', {
                    count: spec.maxReferenceItems,
                  })}
                </li>
              )}
            </ul>
          </section>
        )}
      {spec?.pixelSizes && (
        <section className='space-y-2'>
          <h3 className='text-sm font-semibold'>{t('Pixel dimensions')}</h3>
          <StaticDataTable<string[]>
            tableClassName='text-xs'
            data={spec.pixelSizes}
            getRowKey={(row) => row[0]}
            columns={[t('Aspect ratio'), '480p', '768p', '1080p'].map(
              (header, index) => ({
                id: header,
                header,
                cell: (row) => <code>{row[index]}</code>,
              })
            )}
          />
        </section>
      )}
      {spec?.parameterExample && (
        <section className='space-y-2'>
          <h3 className='text-sm font-semibold'>
            {t('Reference media example')}
          </h3>
          <CodeBlock
            code={JSON.stringify(
              { model: props.model.model_name, ...spec.parameterExample },
              null,
              2
            )}
            language='json'
          >
            <CodeBlockCopyButton />
          </CodeBlock>
        </section>
      )}
      <Link
        to='/docs'
        className='text-primary text-sm underline underline-offset-4'
      >
        {t('API documentation')}
      </Link>
    </div>
  )
}
