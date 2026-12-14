export interface DangerousCommandMatch {
  id: string
  label: string
  reason: string
  segment: string
}

const READ_ONLY_COMMANDS = new Set([
  'grep',
  'egrep',
  'fgrep',
  'rg',
  'ag',
  'ack',
  'echo',
  'printf',
  'cat',
  'head',
  'tail',
  'less',
  'more',
  'man',
  'history',
  'which',
  'type',
  'whatis',
  'help',
])

const WRAPPER_COMMANDS = new Set(['sudo', 'env', 'nohup', 'time', 'command', 'builtin', 'exec'])

/**
 * Split a command line into logical command segments separated by newlines,
 * `;`, `&&`, `||`, or `|`, while preserving quoted strings.
 */
function splitCommandSegments(input: string): string[] {
  const segments: string[] = []
  let current = ''
  let quote: '"' | "'" | '' = ''
  let escaped = false

  for (let i = 0; i < input.length; i++) {
    const ch = input[i]
    if (escaped) {
      current += ch
      escaped = false
      continue
    }
    if (ch === '\\' && quote !== "'") {
      current += ch
      escaped = true
      continue
    }
    if (quote) {
      current += ch
      if (ch === quote) quote = ''
      continue
    }
    if (ch === '"' || ch === "'") {
      quote = ch
      current += ch
      continue
    }
    if (ch === '\n' || ch === '\r' || ch === ';') {
      if (current.trim()) segments.push(current.trim())
      current = ''
      continue
    }
    if ((ch === '&' && input[i + 1] === '&') || (ch === '|' && input[i + 1] === '|')) {
      if (current.trim()) segments.push(current.trim())
      current = ''
      i++
      continue
    }
    if (ch === '|') {
      if (current.trim()) segments.push(current.trim())
      current = ''
      continue
    }
    current += ch
  }
  if (current.trim()) segments.push(current.trim())
  return segments
}

/**
 * Strip leading environment variable assignments and shell wrappers like
 * `sudo -u root`, `env`, `nohup`, or `time` to reveal the effective command.
 */
function stripCommandPrefixes(segment: string): string {
  let rest = segment.trim()
  while (rest) {
    // Leading KEY=VALUE assignment
    const envMatch = rest.match(/^[A-Za-z_][A-Za-z0-9_]*=(?:"[^"]*"|'[^']*'|\S*)\s+/)
    if (envMatch) {
      rest = rest.slice(envMatch[0].length).trimStart()
      continue
    }
    const wordMatch = rest.match(/^(\S+)(?:\s+|$)/)
    if (!wordMatch) break
    const word = wordMatch[1]
    if (!WRAPPER_COMMANDS.has(word)) break
    rest = rest.slice(wordMatch[0].length).trimStart()
    if (word === 'sudo') {
      // Skip sudo flags such as -u root, -E, -H, -i, -n, --
      while (rest) {
        const flagWithArg = rest.match(/^-(?:u|g|p|C|r|t|U)\s+\S+(?:\s+|$)/)
        if (flagWithArg) {
          rest = rest.slice(flagWithArg[0].length).trimStart()
          continue
        }
        const shortFlag = rest.match(/^-[A-Za-z]+(?:\s+|$)/)
        if (shortFlag) {
          rest = rest.slice(shortFlag[0].length).trimStart()
          continue
        }
        if (rest === '--' || rest.startsWith('-- ')) {
          rest = rest.slice(2).trimStart()
          break
        }
        break
      }
    }
  }
  return rest.trim()
}

function hasShortFlag(tokens: string[], flagChars: string[]): boolean {
  for (const token of tokens) {
    if (token === '--') break
    if (!token.startsWith('-') || token.startsWith('--') || token.length < 2) continue
    for (const ch of flagChars) {
      if (token.slice(1).includes(ch)) return true
    }
  }
  return false
}

function hasAnyFlag(tokens: string[], shortChars: string[], longFlags: string[]): boolean {
  if (hasShortFlag(tokens, shortChars)) return true
  for (const token of tokens) {
    if (token === '--') break
    if (longFlags.includes(token)) return true
  }
  return false
}

function tokenizeSimple(command: string): string[] {
  return command.match(/(?:"[^"]*"|'[^']*'|\S+)/g) ?? []
}

function unquote(token: string): string {
  if ((token.startsWith('"') && token.endsWith('"')) || (token.startsWith("'") && token.endsWith("'"))) {
    return token.slice(1, -1)
  }
  return token
}

/**
 * Extract the editable command portion from a terminal buffer line when the
 * user recalled a command via shell history (e.g. Up Arrow) instead of typing.
 */
export function extractTerminalLineCommand(line: string): string {
  const trimmed = line.trim()
  if (!trimmed || trimmed.startsWith('#')) return ''
  // Common POSIX prompts: user@host:/path$ cmd, [root@host dir]# cmd, zsh% cmd, starship ❯ cmd
  const promptMatch = trimmed.match(/^(?:.+?[@:\]~\/)][^\n]*?[$#%❯>]|[^\s#]+[$#%❯])\s+(.+)$/)
  if (promptMatch) return promptMatch[1].trim()
  return ''
}

export function detectDangerousCommand(raw: string): DangerousCommandMatch[] {
  const text = (raw ?? '').trim()
  if (!text) return []

  const matches: DangerousCommandMatch[] = []
  const seen = new Set<string>()
  const push = (id: string, label: string, reason: string, segment: string) => {
    if (seen.has(id)) return
    seen.add(id)
    matches.push({ id, label, reason, segment })
  }

  for (const rawSegment of splitCommandSegments(text)) {
    if (!rawSegment || rawSegment.startsWith('#')) continue
    const effective = stripCommandPrefixes(rawSegment)
    if (!effective || effective.startsWith('#')) continue

    const tokens = tokenizeSimple(effective)
    const cmd = (tokens[0] ?? '').toLowerCase()
    const args = tokens.slice(1)

    if (!cmd || READ_ONLY_COMMANDS.has(cmd)) continue
    if (args.includes('--help') || (cmd !== 'shutdown' && args.length === 1 && args[0] === '-h')) continue

    // 1. Recursive force deletion / root deletion
    if (cmd === 'rm') {
      const recursive = hasAnyFlag(args, ['r', 'R'], ['--recursive'])
      const force = hasAnyFlag(args, ['f'], ['--force'])
      const targets = args.filter((t) => !t.startsWith('-')).map(unquote)
      const hitsCriticalRoot = targets.some((t) => /^(\/+|\/\*|~\/?|~\/\*|\$HOME\/?)$/.test(t))
      if (recursive && hitsCriticalRoot) {
        push('rm-root', '删除根目录或主目录', '正在对根目录或关键路径执行递归删除', effective)
      } else if (recursive && force) {
        push('rm-rf', '强制递归删除', 'rm -rf 会跳过确认直接删除目标目录与文件', effective)
      }
      continue
    }

    // 2. Power / reboot commands
    if (
      cmd === 'reboot' ||
      cmd === 'shutdown' ||
      cmd === 'poweroff' ||
      cmd === 'halt' ||
      (cmd === 'init' && /^(0|6)$/.test(args[0] ?? '')) ||
      (cmd === 'systemctl' && /^(reboot|poweroff|halt)$/.test(args[0] ?? ''))
    ) {
      push('power', '系统重启或关机', '该命令会中断远程主机当前所有在线服务', effective)
      continue
    }

    // 3. Disk formatting / raw device overwrite
    if (
      /^mkfs(\.\w+)?$/.test(cmd) ||
      cmd === 'wipefs' ||
      cmd === 'fdisk' ||
      cmd === 'parted' ||
      (cmd === 'dd' && /\bof=\/dev\//.test(effective))
    ) {
      push('disk-wipe', '磁盘格式化或覆写', '直接写入块设备可能导致数据永久丢失', effective)
      continue
    }

    // 4. Recursive chmod/chown on root or top-level system directories
    if (cmd === 'chmod' || cmd === 'chown') {
      const recursive = hasAnyFlag(args, ['R'], ['--recursive'])
      const targets = args.filter((t) => !t.startsWith('-')).slice(1).map(unquote)
      const hitsSystemDir = targets.some((t) => /^(\/+|\/\*|\/(?:etc|usr|var|bin|sbin|lib|boot|root)\/?(?:\*)?)$/.test(t))
      if (recursive && hitsSystemDir) {
        push('root-perm', '递归修改系统目录权限', '递归修改系统关键目录权限可能导致 SSH 或服务不可用', effective)
        continue
      }
    }

    // 5. Firewall flush / disable
    if (
      ((cmd === 'iptables' || cmd === 'ip6tables') && hasAnyFlag(args, ['F'], ['--flush'])) ||
      (cmd === 'ufw' && (args[0] ?? '').toLowerCase() === 'disable')
    ) {
      push('firewall-flush', '清空或关闭防火墙', '清空防火墙规则可能引发访问策略失控或失联', effective)
      continue
    }

    // 6. Mass or PID 1 force kill
    if (
      ((cmd === 'killall' || cmd === 'pkill') && (args.includes('-9') || args.includes('-KILL') || args.includes('-SIGKILL'))) ||
      (cmd === 'kill' && (args.includes('-9') || args.includes('-KILL')) && args.some((a) => a === '1' || a === '-1'))
    ) {
      push('mass-kill', '强制终止批量或关键进程', '强杀进程可能直接中断线上业务或系统守护进程', effective)
      continue
    }

    // 7. Container / Kubernetes destructive prune or delete
    if (
      (cmd === 'docker' && (args[0] === 'system' || args[0] === 'volume') && args[1] === 'prune') ||
      (cmd === 'kubectl' &&
        args[0] === 'delete' &&
        /^(ns|namespace|namespaces|node|nodes|pv|pvc|deployment|deployments|deploy|statefulset|statefulsets|sts|all)$/i.test(args[1] ?? ''))
    ) {
      push('container-destroy', '容器或集群资源销毁', '该操作会大范围清理容器数据卷或删除集群工作负载', effective)
      continue
    }

    // 8. SQL DROP DATABASE / SCHEMA / TABLE or TRUNCATE TABLE (interactive or via CLI -e/-c)
    if (/\b(?:DROP\s+(?:DATABASE|SCHEMA|TABLE)|TRUNCATE\s+TABLE)\b/i.test(effective)) {
      push('db-drop', '数据库删库或清表', '检测到破坏性 SQL（DROP / TRUNCATE），请确认目标库表', effective)
    }
  }

  return matches
}
