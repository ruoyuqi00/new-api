export type ApiKeyGroupProtocol =
  | 'openai'
  | 'claude'
  | 'gemini'
  | 'image'
  | 'video'

export type ApiKeyGroupFamily =
  | 'gpt'
  | 'claude'
  | 'gemini'
  | 'image'
  | 'video'
  | 'other'
export type ApiKeyGroupFamilyFilter = 'all' | ApiKeyGroupFamily

export type ProtocolFilterableGroup = {
  value: string
  label: string
  desc?: string
  ratio?: number | string
  protocols?: readonly ApiKeyGroupProtocol[]
  endpointPaths?: readonly string[]
  modelFamilies?: readonly ApiKeyGroupFamily[]
}

const familyLabels: Record<ApiKeyGroupFamilyFilter | 'mixed', string> = {
  all: 'All model groups',
  gpt: 'GPT model groups',
  claude: 'Claude model groups',
  gemini: 'Gemini model groups',
  image: 'Image generation routes',
  video: 'Video generation routes',
  other: 'Other model groups',
  mixed: 'Mixed model groups',
}

export function getGroupFamilyLabel(
  family: ApiKeyGroupFamilyFilter | 'mixed'
): string {
  return familyLabels[family]
}

export function getApiKeyGroupFamilies(
  option: ProtocolFilterableGroup
): readonly ApiKeyGroupFamily[] {
  if (option.modelFamilies?.length) return option.modelFamilies

  // Older API responses may lack family metadata. Never infer GPT from a
  // compatible Chat endpoint: Claude, Gemini and domestic models support it too.
  const identity = `${option.value} ${option.label}`
  if (/图片|生图|image/i.test(identity)) return ['image']
  if (/视频|video/i.test(identity)) return ['video']
  const families: ApiKeyGroupFamily[] = []
  if (/gpt|codex/i.test(identity)) families.push('gpt')
  if (/claude/i.test(identity)) families.push('claude')
  if (/gemini/i.test(identity)) families.push('gemini')
  return families.length ? families : ['other']
}

export function getApiKeyGroupProtocolNode(
  option: ProtocolFilterableGroup
): string {
  const identity = `${option.value} ${option.label}`
  if (/国模|国产/.test(identity)) {
    return 'CN'
  }
  if (/claude/i.test(identity)) {
    return 'CL'
  }
  if (/gemini/i.test(identity)) {
    return 'GM'
  }
  if (/图片|image/i.test(identity)) {
    return 'IM'
  }
  if (/视频|video/i.test(identity)) {
    return 'VD'
  }

  const families = getApiKeyGroupFamilies(option)
  if (families.length > 1) return 'MX'
  switch (families[0]) {
    case 'gpt':
      return 'GP'
    case 'claude':
      return 'CL'
    case 'gemini':
      return 'GM'
    case 'image':
      return 'IM'
    case 'video':
      return 'VD'
    default:
      return 'RT'
  }
}

export function filterApiKeyGroupOptions<T extends ProtocolFilterableGroup>(
  options: readonly T[],
  family: ApiKeyGroupFamilyFilter,
  searchValue: string
): T[] {
  const search = searchValue.trim().toLowerCase()

  return options.filter((option) => {
    if (family !== 'all' && !getApiKeyGroupFamilies(option).includes(family)) {
      return false
    }
    if (!search) return true

    return [
      option.value,
      option.label,
      option.desc ?? '',
      String(option.ratio ?? ''),
      ...(option.endpointPaths ?? []),
    ].some((value) => value.toLowerCase().includes(search))
  })
}

export function getApiKeyGroupSections<T extends ProtocolFilterableGroup>(
  options: readonly T[]
) {
  const families: Array<ApiKeyGroupFamily | 'mixed'> = [
    'gpt',
    'claude',
    'gemini',
    'image',
    'video',
    'other',
    'mixed',
  ]
  const grouped = new Map<ApiKeyGroupFamily | 'mixed', T[]>()
  for (const option of options) {
    const optionFamilies = getApiKeyGroupFamilies(option)
    const family = optionFamilies.length > 1 ? 'mixed' : optionFamilies[0]
    const group = grouped.get(family) ?? []
    group.push(option)
    grouped.set(family, group)
  }
  return families.flatMap((family) => {
    const group = grouped.get(family)
    return group ? [{ family, options: group }] : []
  })
}
