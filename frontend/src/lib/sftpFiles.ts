import type { Component } from 'vue'
import {
  Database,
  File,
  FileArchive,
  FileAudio,
  FileChartColumn,
  FileCode2,
  FileCog,
  FileImage,
  FileJson2,
  FileKey2,
  FileSpreadsheet,
  FileTerminal,
  FileText,
  FileType2,
  FileVideo,
  Folder,
  Link,
  Package,
} from 'lucide-vue-next'
import type { model } from '../../wailsjs/go/models'

export interface ArchiveType {
  label: string
  suffix: string
  single: boolean
}

export type FileIconTone =
  | 'archive'
  | 'code'
  | 'config'
  | 'data'
  | 'document'
  | 'folder'
  | 'generic'
  | 'image'
  | 'key'
  | 'link'
  | 'media'
  | 'package'
  | 'pdf'
  | 'presentation'
  | 'spreadsheet'

export interface FileVisual {
  icon: Component
  tone: FileIconTone
}

export const IMAGE_PREVIEW_LIMIT = 10 * 1024 * 1024

export const ARCHIVE_TYPES: ArchiveType[] = [
  { label: 'TAR.BZ2', suffix: '.tar.bz2', single: false },
  { label: 'TAR.GZ', suffix: '.tar.gz', single: false },
  { label: 'TAR.XZ', suffix: '.tar.xz', single: false },
  { label: 'TAR.ZST', suffix: '.tar.zst', single: false },
  { label: 'TBZ2', suffix: '.tbz2', single: false },
  { label: 'TBZ', suffix: '.tbz', single: false },
  { label: 'TGZ', suffix: '.tgz', single: false },
  { label: 'TXZ', suffix: '.txz', single: false },
  { label: 'TZST', suffix: '.tzst', single: false },
  { label: 'ZIP', suffix: '.zip', single: false },
  { label: 'TAR', suffix: '.tar', single: false },
  { label: '7Z', suffix: '.7z', single: false },
  { label: 'RAR', suffix: '.rar', single: false },
  { label: 'BZ2 单文件', suffix: '.bz2', single: true },
  { label: 'GZ 单文件', suffix: '.gz', single: true },
  { label: 'XZ 单文件', suffix: '.xz', single: true },
  { label: 'ZST 单文件', suffix: '.zst', single: true },
]

const FILE_VISUALS: Record<FileIconTone, FileVisual> = {
  archive: { icon: FileArchive, tone: 'archive' },
  code: { icon: FileCode2, tone: 'code' },
  config: { icon: FileCog, tone: 'config' },
  data: { icon: FileJson2, tone: 'data' },
  document: { icon: FileText, tone: 'document' },
  folder: { icon: Folder, tone: 'folder' },
  generic: { icon: File, tone: 'generic' },
  image: { icon: FileImage, tone: 'image' },
  key: { icon: FileKey2, tone: 'key' },
  link: { icon: Link, tone: 'link' },
  media: { icon: FileVideo, tone: 'media' },
  package: { icon: Package, tone: 'package' },
  pdf: { icon: FileText, tone: 'pdf' },
  presentation: { icon: FileChartColumn, tone: 'presentation' },
  spreadsheet: { icon: FileSpreadsheet, tone: 'spreadsheet' },
}

const AUDIO_FILE_VISUAL: FileVisual = { icon: FileAudio, tone: 'media' }
const DATABASE_FILE_VISUAL: FileVisual = { icon: Database, tone: 'data' }
const FONT_FILE_VISUAL: FileVisual = { icon: FileType2, tone: 'document' }
const SCRIPT_FILE_VISUAL: FileVisual = { icon: FileTerminal, tone: 'code' }

const ARCHIVE_EXTENSIONS = new Set(['cab', 'lz', 'lz4', 'lzh', 'arj'])
const SPREADSHEET_EXTENSIONS = new Set(['xls', 'xlsx', 'xlsm', 'xlsb', 'ods', 'csv', 'tsv', 'numbers'])
const DOCUMENT_EXTENSIONS = new Set(['doc', 'docx', 'odt', 'rtf', 'txt', 'md', 'markdown', 'pages'])
const PRESENTATION_EXTENSIONS = new Set(['ppt', 'pptx', 'pptm', 'odp', 'key'])
const IMAGE_EXTENSIONS = new Set(['png', 'jpg', 'jpeg', 'gif', 'webp', 'svg', 'bmp', 'ico', 'tif', 'tiff', 'heic', 'avif'])
const VIDEO_EXTENSIONS = new Set(['mp4', 'mkv', 'mov', 'avi', 'webm', 'flv', 'wmv', 'm4v', 'mpeg', 'mpg'])
const AUDIO_EXTENSIONS = new Set(['mp3', 'wav', 'flac', 'aac', 'm4a', 'ogg', 'opus', 'wma'])
const CODE_EXTENSIONS = new Set([
  'c', 'cc', 'cpp', 'cs', 'css', 'dart', 'go', 'h', 'hpp', 'html', 'java', 'js', 'jsx', 'kt', 'kts',
  'less', 'lua', 'php', 'py', 'rb', 'rs', 'sass', 'scala', 'scss', 'sql', 'swift', 'ts', 'tsx', 'vue',
])
const SCRIPT_EXTENSIONS = new Set(['sh', 'bash', 'zsh', 'fish', 'bat', 'cmd', 'ps1'])
const DATA_EXTENSIONS = new Set(['json', 'jsonl', 'xml', 'yaml', 'yml', 'toml', 'properties'])
const DATABASE_EXTENSIONS = new Set(['db', 'db3', 'sqlite', 'sqlite3', 'mdb', 'accdb'])
const PACKAGE_EXTENSIONS = new Set(['jar', 'war', 'ear', 'apk', 'deb', 'rpm', 'dmg', 'iso', 'pkg', 'whl'])
const KEY_EXTENSIONS = new Set(['pem', 'key', 'crt', 'cer', 'p12', 'pfx', 'pub'])
const FONT_EXTENSIONS = new Set(['ttf', 'otf', 'woff', 'woff2', 'eot'])
const CONFIG_NAMES = new Set([
  '.dockerignore', '.editorconfig', '.env', '.gitattributes', '.gitignore', '.npmrc', '.prettierrc',
  'dockerfile', 'jenkinsfile', 'makefile', 'nginx.conf', 'procfile',
])

const IMAGE_MIME_BY_EXT: Record<string, string> = {
  png: 'image/png',
  jpg: 'image/jpeg',
  jpeg: 'image/jpeg',
  gif: 'image/gif',
  webp: 'image/webp',
  bmp: 'image/bmp',
  ico: 'image/x-icon',
  svg: 'image/svg+xml',
  avif: 'image/avif',
}

export function imageMimeType(name: string): string {
  const dot = name.lastIndexOf('.')
  if (dot < 0) return ''
  return IMAGE_MIME_BY_EXT[name.slice(dot + 1).toLowerCase()] ?? ''
}

export function formatBytes(n: number): string {
  const v = Number(n)
  if (!Number.isFinite(v) || v < 0) return '-'
  if (v < 1024) return `${Math.round(v)} B`
  const units = ['KB', 'MB', 'GB', 'TB']
  let value = v / 1024
  let i = 0
  while (value >= 1024 && i < units.length - 1) {
    value /= 1024
    i++
  }
  const digits = value >= 100 ? 0 : 1
  return `${value.toFixed(digits)} ${units[i]}`
}

export function entrySize(entry: model.SFTPEntry): string {
  return entry.dir ? '—' : formatBytes(entry.size)
}

export function entryType(entry: model.SFTPEntry): string {
  if (entry.symlink) return entry.dir ? '链接 → 目录' : '链接'
  if (entry.dir) return '目录'
  const dot = entry.name.lastIndexOf('.')
  if (dot <= 0 || dot === entry.name.length - 1) return '文件'
  return `${entry.name.slice(dot + 1).toLowerCase()} 文件`
}

export function archiveType(name: string): ArchiveType | null {
  const lower = (name ?? '').trim().toLowerCase()
  return ARCHIVE_TYPES.find((type) => lower.length > type.suffix.length && lower.endsWith(type.suffix)) ?? null
}

export function archiveStem(name: string, type: ArchiveType): string {
  const stem = name.slice(0, Math.max(0, name.length - type.suffix.length)).trim()
  return stem || '解压内容'
}

export function fileVisual(entry: model.SFTPEntry): FileVisual {
  if (entry.dir) return FILE_VISUALS.folder
  if (entry.symlink) return FILE_VISUALS.link

  const lower = entry.name.trim().toLowerCase()
  const dot = lower.lastIndexOf('.')
  const extension = dot >= 0 && dot < lower.length - 1 ? lower.slice(dot + 1) : ''

  if (archiveType(lower) || ARCHIVE_EXTENSIONS.has(extension)) return FILE_VISUALS.archive
  if (SPREADSHEET_EXTENSIONS.has(extension)) return FILE_VISUALS.spreadsheet
  if (extension === 'pdf') return FILE_VISUALS.pdf
  if (DOCUMENT_EXTENSIONS.has(extension) || ['license', 'readme', 'changelog'].includes(lower)) return FILE_VISUALS.document
  if (PRESENTATION_EXTENSIONS.has(extension)) return FILE_VISUALS.presentation
  if (IMAGE_EXTENSIONS.has(extension)) return FILE_VISUALS.image
  if (VIDEO_EXTENSIONS.has(extension)) return FILE_VISUALS.media
  if (AUDIO_EXTENSIONS.has(extension)) return AUDIO_FILE_VISUAL
  if (SCRIPT_EXTENSIONS.has(extension)) return SCRIPT_FILE_VISUAL
  if (CODE_EXTENSIONS.has(extension)) return FILE_VISUALS.code
  if (CONFIG_NAMES.has(lower) || ['cfg', 'conf', 'config', 'env', 'ini'].includes(extension)) return FILE_VISUALS.config
  if (DATA_EXTENSIONS.has(extension)) return FILE_VISUALS.data
  if (DATABASE_EXTENSIONS.has(extension)) return DATABASE_FILE_VISUAL
  if (PACKAGE_EXTENSIONS.has(extension)) return FILE_VISUALS.package
  if (KEY_EXTENSIONS.has(extension)) return FILE_VISUALS.key
  if (FONT_EXTENSIONS.has(extension)) return FONT_FILE_VISUAL
  if (['log', 'out', 'trace'].includes(extension)) return FILE_VISUALS.document
  return FILE_VISUALS.generic
}

export function ownerMode(mode: string): string {
  const text = (mode ?? '').trim()
  if (text.length < 10) return text || '-'
  return text.slice(1, 10)
}

export function octalFromMode(mode: string): string {
  const text = (mode ?? '').trim()
  if (text.length < 10) return ''
  const triples = [text.slice(1, 4), text.slice(4, 7), text.slice(7, 10)]
  let out = ''
  for (const triple of triples) {
    if (!/^[rwxsStT-]{3}$/.test(triple)) return ''
    let value = 0
    if (triple[0] === 'r') value += 4
    if (triple[1] === 'w') value += 2
    if (/[xs]/.test(triple[2])) value += 1
    if (/[sS]/.test(triple[2])) value += 4
    if (/[tT]/.test(triple[2])) value += 4
    out += String(value & 7)
  }
  return out
}

export function splitPath(p: string): Array<{ label: string; path: string }> {
  const text = (p ?? '').trim()
  if (!text || text === '/') return []
  const parts = text.split('/').filter((s) => s.length > 0)
  const out: Array<{ label: string; path: string }> = []
  let acc = ''
  for (const part of parts) {
    acc += `/${part}`
    out.push({ label: part, path: acc })
  }
  return out
}

export function normalize(dir: string): string {
  const text = (dir ?? '').trim()
  if (!text) return ''
  const absolute = text.startsWith('/')
  const out: string[] = []
  for (const part of text.split('/')) {
    if (part === '' || part === '.') continue
    if (part === '..') {
      if (out.length > 0 && out[out.length - 1] !== '..') out.pop()
      else if (!absolute) out.push('..')
      continue
    }
    out.push(part)
  }
  const joined = out.join('/')
  if (absolute) return joined ? `/${joined}` : '/'
  return joined
}

export function joinPath(dir: string, name: string): string {
  const d = (dir ?? '').trim()
  const n = (name ?? '').trim()
  if (!d) return n
  if (!n) return d
  return normalize(`${d.replace(/\/+$/, '')}/${n}`)
}

export function parentOf(dir: string): string {
  return normalize(joinPath(dir, '..')) || '/'
}
