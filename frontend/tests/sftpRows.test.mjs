import assert from 'node:assert/strict'
import test from 'node:test'
import { filterAndSortSftpRows, nextSftpSort } from '../src/lib/sftpRows.ts'

const sampleRows = [
  { key: '1', entry: { name: 'app-10.jar', dir: false, size: 5000, modTime: '2026-12-10 08:00:00' } },
  { key: '2', entry: { name: 'app-2.jar', dir: false, size: 12000, modTime: '2026-12-12 09:00:00' } },
  { key: '3', entry: { name: '.env', dir: false, size: 128, modTime: '2026-12-11 10:00:00' } },
  { key: '4', entry: { name: 'logs', dir: true, size: 4096, modTime: '2026-12-14 07:00:00' } },
  { key: '5', entry: { name: 'config', dir: true, size: 4096, modTime: '2026-12-09 07:00:00' } },
]

test('keeps directories before files and uses natural numeric name sorting', () => {
  const out = filterAndSortSftpRows(sampleRows, {
    showDotfiles: false,
    query: '',
    sortKey: 'name',
    sortDir: 'asc',
  })
  assert.deepEqual(
    out.map((r) => r.entry.name),
    ['config', 'logs', 'app-2.jar', 'app-10.jar'],
  )
})

test('sorts by size and modTime descending while preserving directory grouping', () => {
  const bySize = filterAndSortSftpRows(sampleRows, {
    showDotfiles: true,
    query: '',
    sortKey: 'size',
    sortDir: 'desc',
  })
  assert.deepEqual(
    bySize.map((r) => r.entry.name),
    ['logs', 'config', 'app-2.jar', 'app-10.jar', '.env'],
  )

  const byTime = filterAndSortSftpRows(sampleRows, {
    showDotfiles: true,
    query: '',
    sortKey: 'modTime',
    sortDir: 'desc',
  })
  assert.deepEqual(
    byTime.map((r) => r.entry.name),
    ['logs', 'config', 'app-2.jar', '.env', 'app-10.jar'],
  )
})

test('filters by case-insensitive filename substring and respects dotfile visibility', () => {
  const onlyApp = filterAndSortSftpRows(sampleRows, {
    showDotfiles: true,
    query: 'APP',
    sortKey: 'name',
    sortDir: 'asc',
  })
  assert.deepEqual(
    onlyApp.map((r) => r.entry.name),
    ['app-2.jar', 'app-10.jar'],
  )

  const hiddenEnv = filterAndSortSftpRows(sampleRows, {
    showDotfiles: false,
    query: 'env',
    sortKey: 'name',
    sortDir: 'asc',
  })
  assert.deepEqual(hiddenEnv, [])
})

test('nextSftpSort flips active column and picks sensible defaults for new columns', () => {
  assert.deepEqual(nextSftpSort('name', 'asc', 'name'), { key: 'name', dir: 'desc' })
  assert.deepEqual(nextSftpSort('name', 'asc', 'size'), { key: 'size', dir: 'desc' })
  assert.deepEqual(nextSftpSort('name', 'asc', 'modTime'), { key: 'modTime', dir: 'desc' })
  assert.deepEqual(nextSftpSort('size', 'desc', 'name'), { key: 'name', dir: 'asc' })
})
