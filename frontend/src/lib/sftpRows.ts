export type SftpSortKey = 'name' | 'size' | 'modTime'
export type SftpSortDir = 'asc' | 'desc'

export interface SftpEntryLike {
  name: string
  dir: boolean
  size: number
  modTime: string
}

export function nextSftpSort(
  currentKey: SftpSortKey,
  currentDir: SftpSortDir,
  clickedKey: SftpSortKey,
): { key: SftpSortKey; dir: SftpSortDir } {
  if (clickedKey === currentKey) {
    return { key: currentKey, dir: currentDir === 'asc' ? 'desc' : 'asc' }
  }
  return { key: clickedKey, dir: clickedKey === 'name' ? 'asc' : 'desc' }
}

function compareNames(a: string, b: string): number {
  return a.localeCompare(b, undefined, { numeric: true, sensitivity: 'base' })
}

export function filterAndSortSftpRows<T extends { entry: SftpEntryLike }>(
  rows: T[],
  opts: {
    showDotfiles: boolean
    query: string
    sortKey: SftpSortKey
    sortDir: SftpSortDir
  },
): T[] {
  const needle = opts.query.trim().toLowerCase()
  const filtered = rows.filter((row) => {
    const name = row.entry.name || ''
    if (!opts.showDotfiles && name.startsWith('.')) return false
    if (needle && !name.toLowerCase().includes(needle)) return false
    return true
  })

  const factor = opts.sortDir === 'desc' ? -1 : 1
  return [...filtered].sort((a, b) => {
    if (a.entry.dir !== b.entry.dir) return a.entry.dir ? -1 : 1
    let cmp = 0
    if (opts.sortKey === 'size') {
      cmp = (Number(a.entry.size) || 0) - (Number(b.entry.size) || 0)
      if (cmp === 0) cmp = compareNames(a.entry.name, b.entry.name)
    } else if (opts.sortKey === 'modTime') {
      cmp = (a.entry.modTime || '').localeCompare(b.entry.modTime || '')
      if (cmp === 0) cmp = compareNames(a.entry.name, b.entry.name)
    } else {
      cmp = compareNames(a.entry.name, b.entry.name)
    }
    return cmp * factor
  })
}
