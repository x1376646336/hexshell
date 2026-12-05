import assert from 'node:assert/strict'
import test from 'node:test'
import { REMOTE_PATH_MIME, isRemotePathDrag, readRemotePathDrag, setRemotePathDrag, remotePathsText } from '../src/lib/remotePathDrag.ts'

function transfer() {
  const values = new Map()
  return {
    get types() { return [...values.keys()] },
    effectAllowed: 'none',
    setData(type, text) { values.set(type, text) },
    getData(type) { return values.get(type) ?? '' },
  }
}

test('inserts only the full path, with no interpreter or Enter', () => {
  assert.equal(remotePathsText(['/data/app/start.sh']), '/data/app/start.sh')
})

test('all file types and directories insert names when the terminal is in the parent directory', () => {
  for (const name of ['app.jar', 'start.sh', 'application.yml', 'file.zip', 'README', 'logs']) {
    assert.equal(remotePathsText([`/data/app/${name}`], '/data/app'), name)
  }
})

test('different, unknown and merely prefix-matching directories keep the full path', () => {
  for (const cwd of ['/data', '/data/app/logs', '/data/application', '', '.']) {
    assert.equal(remotePathsText(['/data/app/app.jar'], cwd), '/data/app/app.jar')
  }
})

test('root and trailing directory slashes are handled without changing names', () => {
  assert.equal(remotePathsText(['/data/app/app.jar'], '/data/app/'), 'app.jar')
  assert.equal(remotePathsText(['/app.jar'], '/'), 'app.jar')
  assert.equal(remotePathsText(['/data/logs/'], '/data'), 'logs')
  assert.equal(remotePathsText(['/'], '/'), '/')
  assert.equal(remotePathsText(["/data/中文 name's.jar"], '/data'), "中文 name's.jar")
})

test('multi-selection uses the destination pane directory for each item', () => {
  assert.equal(remotePathsText(['/data/app/app.jar', '/backup/start.sh'], '/data/app'), 'app.jar /backup/start.sh')
})

test('keeps spaces, quotes and Unicode literal for shells and editors', () => {
  const path = "/data/中文目录/my script's name.sh"
  assert.equal(remotePathsText([path]), path)
})

test('multiple selected files use a space, not a newline', () => {
  assert.equal(remotePathsText(['/data/a.sh', '/data/b.py']), '/data/a.sh /data/b.py')
})

test('internal drags round-trip and do not advertise local files', () => {
  const data = transfer()
  setRemotePathDrag(data, ['/data/a.sh'])
  assert.equal(data.effectAllowed, 'copy')
  assert.equal(data.getData('text/plain'), '/data/a.sh')
  assert.equal(isRemotePathDrag(data), true)
  assert.equal(readRemotePathDrag(data), '/data/a.sh')
  assert.equal(readRemotePathDrag(data, '/data'), 'a.sh')
  assert.equal(readRemotePathDrag(data, '/other'), '/data/a.sh')
  assert.equal(data.types.includes('Files'), false)
  assert.equal(isRemotePathDrag({ types: ['Files'] }), false)
  assert.equal(isRemotePathDrag({ types: ['text/plain'] }), false)
  assert.equal(isRemotePathDrag(null), false)
})

test('rejects controls and malformed paths before they reach the terminal', () => {
  for (const paths of [null, [], [123], ['relative.sh'], ['/a\nb'], ['/a\rb'], ['/a\tb'], ['/a\x1bb'], ['/a\0b'], ['/a\x7fb']]) {
    assert.throws(() => remotePathsText(paths))
  }
  const data = transfer()
  data.setData(REMOTE_PATH_MIME, 'not JSON')
  assert.throws(() => readRemotePathDrag(data))
})
