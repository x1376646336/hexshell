const PASSWORD_PROMPT_RE =
  /(?:password|passphrase|passcode|pin|otp|verification\s*code|secret|token|enter\s+key|sudo\][^:：]*|口令|密码|验证码)(?:\s+for\s+[^:：]+)?(?:\s*\([^)]*\))?\s*[:：]\s*$/i

/** Detect interactive secret prompts (sudo, su, ssh, passwd, mysql -p, OTP). */
export function isPasswordPromptLine(line: string): boolean {
  const trimmed = (line ?? '').trim()
  if (!trimmed) return false
  return PASSWORD_PROMPT_RE.test(trimmed)
}

/** Decide whether a typed terminal line is safe and meaningful to record. */
export function shouldRecordTerminalCommand(
  command: string,
  context: { alternateBuffer: boolean; currentLine: string },
): boolean {
  if (context.alternateBuffer) return false
  if (!command || command.startsWith(' ') || command.startsWith('\t')) return false
  if (!command.trim()) return false
  if (isPasswordPromptLine(context.currentLine)) return false
  return true
}
