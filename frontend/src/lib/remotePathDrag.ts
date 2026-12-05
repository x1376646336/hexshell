// Internal text drags must never be mistaken for local files to upload.
export const REMOTE_PATH_MIME = 'application/x-hexshell-remote-paths'

function validatePaths(paths: unknown): asserts paths is string[] {
  if (!Array.isArray(paths) || paths.length === 0 || paths.length > 1000) {
    throw new Error('拖入的文件路径无效')
  }
  for (const path of paths) {
    // Never feed Enter, Escape, Tab, or other terminal control bytes as a name.
    if (typeof path !== 'string' || !path.startsWith('/') || /[\x00-\x1f\x7f-\x9f\u2028\u2029]/.test(path)) {
      throw new Error('路径无效或包含换行、控制字符，不能拖入终端')
    }
  }
}

function normalizeDirectory(path: string): string {
  // Don't resolve '..' or symlinks locally: only the server knows their target.
  return path.replace(/\/+$/, '') || '/'
}

export function remotePathsText(paths: unknown, cwd = ''): string {
  validatePaths(paths)
  const directory = cwd.startsWith('/') ? normalizeDirectory(cwd) : ''
  // Literal text, irrespective of extension: same directory -> basename;
  // different/unknown directory -> full path. Never append an interpreter/Enter.
  return paths.map((path) => {
    const trimmed = normalizeDirectory(path)
    const slash = trimmed.lastIndexOf('/')
    const parent = trimmed.slice(0, slash) || '/'
    return trimmed !== '/' && directory === parent ? trimmed.slice(slash + 1) : path
  }).join(' ')
}

export function isRemotePathDrag(data: DataTransfer | null): data is DataTransfer {
  return !!data && Array.from(data.types).includes(REMOTE_PATH_MIME)
}

export function setRemotePathDrag(data: DataTransfer, paths: string[]) {
  const text = remotePathsText(paths)
  data.setData(REMOTE_PATH_MIME, JSON.stringify(paths))
  data.setData('text/plain', text)
  data.effectAllowed = 'copy'
}

export function readRemotePathDragPaths(data: DataTransfer): string[] {
  const paths: unknown = JSON.parse(data.getData(REMOTE_PATH_MIME))
  validatePaths(paths)
  return paths
}

export function readRemotePathDrag(data: DataTransfer, cwd = ''): string {
  return remotePathsText(readRemotePathDragPaths(data), cwd)
}
