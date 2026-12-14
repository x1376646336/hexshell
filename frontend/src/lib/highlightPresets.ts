import type { HighlightRuleLike } from './api'

export type ResolvedTheme = 'light' | 'dark'

const DEFAULT_UI_FONT =
  "-apple-system, BlinkMacSystemFont, 'SF Pro Text', 'PingFang SC', 'Hiragino Sans GB', 'Helvetica Neue', sans-serif"
const LEGACY_BARE_NOTO_FONT = '"Noto Sans SC", "Source Han Sans SC", sans-serif'

export function resolveUiFontFamily(fontFamily?: string): string {
  const trimmed = (fontFamily ?? '').trim()
  if (!trimmed || trimmed === LEGACY_BARE_NOTO_FONT) return DEFAULT_UI_FONT
  return trimmed
}

export function builtInHighlightRules(theme: ResolvedTheme): HighlightRuleLike[] {
  const colors =
    theme === 'light'
      ? { error: '#c53c43', warning: '#a16207', success: '#147e52', link: '#165ecc', info: '#0e7490' }
      : { error: '#ff7b83', warning: '#f5c451', success: '#58d68d', link: '#61afef', info: '#56b6c2' }
  return [
    {
      pattern: '(?:错误|失败|拒绝|异常)|\\b(?:error|errors|failed|failure|fatal|denied|invalid|panic|exception)\\b',
      color: colors.error,
      regex: true,
      caseSensitive: false,
      enabled: true,
    },
    {
      pattern: '(?:警告|注意)|\\b(?:warn(?:ing)?|deprecated|restart required)\\b',
      color: colors.warning,
      regex: true,
      caseSensitive: false,
      enabled: true,
    },
    {
      pattern: '(?:成功|完成|正常)|\\b(?:success(?:ful)?|succeeded|done|completed|active|running|ok)\\b',
      color: colors.success,
      regex: true,
      caseSensitive: false,
      enabled: true,
    },
    {
      pattern: 'https?://[^\\s]+',
      color: colors.link,
      regex: true,
      caseSensitive: false,
      enabled: true,
    },
    {
      pattern: '\\b(?:\\d{1,3}\\.){3}\\d{1,3}\\b|(?:~|/)[A-Za-z0-9._~@%+,:=-]+(?:/[A-Za-z0-9._~@%+,:=-]+)*',
      color: colors.info,
      regex: true,
      caseSensitive: false,
      enabled: true,
    },
  ]
}
