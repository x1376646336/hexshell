import assert from 'node:assert/strict'
import test from 'node:test'
import { isPasswordPromptLine, shouldRecordTerminalCommand } from '../src/lib/terminalHistory.ts'

test('recognizes interactive password, passphrase and OTP prompts', () => {
  for (const prompt of [
    '[sudo] password for ops: ',
    'Password:',
    "root@10.0.0.1's password: ",
    "Enter passphrase for key '/Users/ops/.ssh/id_ed25519':",
    'Enter password: ',
    'Verification code: ',
    '请输入密码：',
    '动态口令：',
    'OTP (6 digits): ',
  ]) {
    assert.equal(isPasswordPromptLine(prompt), true, `expected prompt to match: ${prompt}`)
  }
})

test('does not misclassify ordinary shell prompts as password prompts', () => {
  for (const line of [
    'ops@prod-01:/var/log$ sudo systemctl status nginx',
    'root@web:~# ls -la',
    '[deploy@host ~]$ mysql -u root -p',
    'error: connection refused',
  ]) {
    assert.equal(isPasswordPromptLine(line), false, `unexpected match: ${line}`)
  }
})

test('blocks recording in alternate screen, on password prompts, and with leading whitespace', () => {
  assert.equal(
    shouldRecordTerminalCommand('mySecretPass', {
      alternateBuffer: false,
      currentLine: '[sudo] password for deploy: ',
    }),
    false,
  )
  assert.equal(
    shouldRecordTerminalCommand(':wq', {
      alternateBuffer: true,
      currentLine: ':wq',
    }),
    false,
  )
  assert.equal(
    shouldRecordTerminalCommand(' export TOKEN=abc', {
      alternateBuffer: false,
      currentLine: 'ops@host:~$  export TOKEN=abc',
    }),
    false,
  )
  assert.equal(
    shouldRecordTerminalCommand('\tls -la', {
      alternateBuffer: false,
      currentLine: 'ops@host:~$ \tls -la',
    }),
    false,
  )
  assert.equal(
    shouldRecordTerminalCommand('systemctl status nginx', {
      alternateBuffer: false,
      currentLine: 'ops@host:~$ systemctl status nginx',
    }),
    true,
  )
})
