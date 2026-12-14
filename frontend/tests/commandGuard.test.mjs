import assert from 'node:assert/strict'
import test from 'node:test'
import { detectDangerousCommand, extractTerminalLineCommand } from '../src/lib/commandGuard.ts'

test('detects high-risk shell, power, disk, firewall, container, and SQL commands', () => {
  assert.equal(detectDangerousCommand('rm -rf /srv/app/data')[0]?.id, 'rm-rf')
  assert.equal(detectDangerousCommand('sudo rm -fr /tmp/cache')[0]?.id, 'rm-rf')
  assert.equal(detectDangerousCommand('rm -r /')[0]?.id, 'rm-root')
  assert.equal(detectDangerousCommand('sudo systemctl reboot')[0]?.id, 'power')
  assert.equal(detectDangerousCommand('shutdown -h now')[0]?.id, 'power')
  assert.equal(detectDangerousCommand('dd if=/dev/zero of=/dev/sda bs=1M')[0]?.id, 'disk-wipe')
  assert.equal(detectDangerousCommand('mkfs.ext4 /dev/sdb1')[0]?.id, 'disk-wipe')
  assert.equal(detectDangerousCommand('sudo chmod -R 777 /etc')[0]?.id, 'root-perm')
  assert.equal(detectDangerousCommand('iptables -F')[0]?.id, 'firewall-flush')
  assert.equal(detectDangerousCommand('killall -9 java')[0]?.id, 'mass-kill')
  assert.equal(detectDangerousCommand('docker system prune -af')[0]?.id, 'container-destroy')
  assert.equal(detectDangerousCommand('kubectl delete namespace prod')[0]?.id, 'container-destroy')
  assert.equal(detectDangerousCommand('mysql -uroot -e "DROP DATABASE orders;"')[0]?.id, 'db-drop')
  assert.equal(detectDangerousCommand('TRUNCATE TABLE audit_logs;')[0]?.id, 'db-drop')
})

test('detects dangerous commands inside chained pipelines and sudo wrappers', () => {
  const hits = detectDangerousCommand('cd /srv/app && sudo -u root rm -rf ./old && reboot')
  assert.deepEqual(
    hits.map((item) => item.id),
    ['rm-rf', 'power'],
  )
})

test('avoids false positives on safe inspection, comments, and help flags', () => {
  assert.deepEqual(detectDangerousCommand('ls -la /srv/app'), [])
  assert.deepEqual(detectDangerousCommand('grep "rm -rf" deploy.sh'), [])
  assert.deepEqual(detectDangerousCommand('echo "reboot"'), [])
  assert.deepEqual(detectDangerousCommand('# rm -rf /'), [])
  assert.deepEqual(detectDangerousCommand('rm --help'), [])
  assert.deepEqual(detectDangerousCommand('chmod -R 755 /srv/app/releases'), [])
  assert.deepEqual(detectDangerousCommand('docker ps -a'), [])
  assert.deepEqual(detectDangerousCommand('kubectl get pods -n prod'), [])
})

test('extracts recalled commands from shell prompt lines cleanly', () => {
  assert.equal(extractTerminalLineCommand('root@prod-01:/srv/app# rm -rf /tmp/foo'), 'rm -rf /tmp/foo')
  assert.equal(extractTerminalLineCommand('deploy@web-1:~$ sudo reboot'), 'sudo reboot')
  assert.equal(extractTerminalLineCommand('# comment line should not match'), '')
})
