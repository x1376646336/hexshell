#!/usr/bin/env bash
#
# Headless end-to-end verification of the terminal.
#
# It answers the question "does connecting actually give me a working terminal":
# starts a throwaway local SSH server, points a temporary connection at it, runs
# the app in self-test mode (HEXSHELL_SELFTEST), and asserts that
#   1. the terminal measured a non-zero geometry (it is really on screen),
#   2. remote output arrived,
#   3. a command typed through the real input path came back.
#
# Your own connections and fingerprints are backed up and restored, and the
# temporary keychain entry is removed, even if the script fails.
#
# Usage: scripts/selftest.sh [seconds]        (default 16 seconds of runtime)

set -uo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
DATA_DIR="${HOME}/Library/Application Support/hexshell"
ASSET_ID="hexshell-selftest"
PORT="${HEXSHELL_SELFTEST_PORT:-2222}"
RUN_SECONDS="${1:-16}"
LOG="$(mktemp -t hexshell-selftest.XXXXXX)"
SERVER_LOG="$(mktemp -t hexshell-selftest-server.XXXXXX)"
ASSETS_BACKUP="$(mktemp -t hexshell-assets.XXXXXX)"
SETTINGS_BACKUP="$(mktemp -t hexshell-settings.XXXXXX)"
HAD_ASSETS=0
HAD_SETTINGS=0

export PATH="${HOME}/.local/share/go127/bin:${HOME}/.local/share/node24/bin:${PATH}"
export GOPATH="${GOPATH:-${HOME}/go}"
export GOPROXY="${GOPROXY:-https://goproxy.cn,direct}"
export GOSUMDB="${GOSUMDB:-sum.golang.google.cn}"
export GOTOOLCHAIN=local

cleanup() {
  [[ -n "${APP_PID:-}" ]] && kill "${APP_PID}" 2>/dev/null
  [[ -n "${SERVER_PID:-}" ]] && kill "${SERVER_PID}" 2>/dev/null
  sleep 1
  if [[ -f "${ASSETS_BACKUP}" && "${HAD_ASSETS}" == "1" ]]; then
    cp "${ASSETS_BACKUP}" "${DATA_DIR}/assets.json"
    chmod 600 "${DATA_DIR}/assets.json"
  else
    python3 - "${DATA_DIR}/assets.json" <<'PY'
import json, os, sys, pathlib
p = pathlib.Path(sys.argv[1])
if p.exists():
    data = json.loads(p.read_text())
    data['assets'] = [a for a in data.get('assets', []) if a.get('id') != 'hexshell-selftest']
    p.write_text(json.dumps(data, indent=2, ensure_ascii=False) + "\n")
PY
  fi
  # The resize assertion writes a panel width; put the user's settings back.
  if [[ -f "${SETTINGS_BACKUP}" && "${HAD_SETTINGS}" == "1" ]]; then
    cp "${SETTINGS_BACKUP}" "${DATA_DIR}/settings.json"
    chmod 600 "${DATA_DIR}/settings.json"
  fi
  security delete-generic-password -s hexshell -a "${ASSET_ID}" >/dev/null 2>&1
  # The self-test server reports the SFTP root it created; remove it.
  if [[ -f "${SERVER_LOG}" ]]; then
    SFTP_ROOT="$(sed -n 's/.*sftp_root=\([^ ]*\).*/\1/p' "${SERVER_LOG}" | head -1)"
    [[ -n "${SFTP_ROOT}" && -d "${SFTP_ROOT}" ]] && rm -rf "${SFTP_ROOT}"
  fi
  rm -f "${ASSETS_BACKUP}" "${SETTINGS_BACKUP}"
}
trap cleanup EXIT

fail() { echo "❌ $*"; echo; echo "--- 应用日志 ---"; cat "${LOG}"; exit 1; }

echo "▶ 1/5 构建自检用 SSH 服务器"
( cd "${ROOT}/scripts/selftest-server" && go mod tidy >/dev/null 2>&1 && go build -o "${ROOT}/build/selftest-server" . ) \
  || fail "自检 SSH 服务器构建失败"

if [[ ! -x "${ROOT}/build/bin/hexshell.app/Contents/MacOS/hexshell" ]]; then
  echo "▶ 构建应用（首次运行需要）"
  ( cd "${ROOT}" && ./build.sh build >/dev/null 2>&1 ) || fail "应用构建失败（请手动运行 ./build.sh build 查看原因）"
fi

echo "▶ 2/5 准备临时连接与钥匙串条目"
mkdir -p "${DATA_DIR}"
[[ -f "${DATA_DIR}/assets.json" ]] && { cp "${DATA_DIR}/assets.json" "${ASSETS_BACKUP}"; HAD_ASSETS=1; }
[[ -f "${DATA_DIR}/settings.json" ]] && { cp "${DATA_DIR}/settings.json" "${SETTINGS_BACKUP}"; HAD_SETTINGS=1; }
python3 - "${DATA_DIR}/assets.json" "${ASSET_ID}" "${PORT}" <<'PY'
import json, os, pathlib, sys, time
path, asset_id, port = pathlib.Path(sys.argv[1]), sys.argv[2], int(sys.argv[3])
data = {"version": 1, "assets": []}
if path.exists():
    try: data = json.loads(path.read_text())
    except Exception: pass
data.setdefault('assets', [])
data['assets'] = [a for a in data['assets'] if a.get('id') != asset_id]
now = time.strftime('%Y-%m-%dT%H:%M:%SZ', time.gmtime())
data['assets'].append({
  "id": asset_id, "name": "自检(本地SSH)", "host": "127.0.0.1", "port": port, "user": "tester",
  "authType": "password",
  "proxy": {"method": "none", "host": "", "port": 0, "user": "", "timeout": 0, "sshId": "", "hasSecret": False},
  "privateKeyPath": "", "jumpPrivateKeyPath": "", "agentSocket": "",
  "terminalType": "xterm-256color", "charset": "auto", "heartbeat": 30, "timeout": 12,
  "initialCommand": "", "workDir": "", "envVars": [], "enabledEnhanced": False, "enabledPureTerm": False,
  "enableSftp": True, "enableLog": False, "enableZmodem": False, "enableTrzsz": False, "enableX11": False,
  "sftpRoot": False, "initPath": "", "sftpCommand": "",
  "verifyHostKey": True, "environment": "dev", "color": "", "note": "scripts/selftest.sh 临时创建", "expiry": "",
  "tunnels": [], "hasSecret": True, "createdAt": now, "updatedAt": now, "lastUsedAt": ""
})
path.write_text(json.dumps(data, indent=2, ensure_ascii=False) + "\n")
os.chmod(path, 0o600)
PY
security add-generic-password -s hexshell -a "${ASSET_ID}" -U \
  -w "b64:$(printf 'secret' | base64)" >/dev/null 2>&1 || fail "无法写入钥匙串"

# A fresh server generates a new host key each run, so drop only this host's
# previous fingerprint (the app's own known_hosts, never ~/.ssh/known_hosts).
if [[ -f "${DATA_DIR}/known_hosts" ]]; then
  python3 - "${DATA_DIR}/known_hosts" "${PORT}" <<'PY'
import pathlib, sys
p, port = pathlib.Path(sys.argv[1]), sys.argv[2]
kept = [l for l in p.read_text().splitlines() if f'127.0.0.1]:{port}' not in l and l.strip()]
p.write_text("\n".join(kept) + ("\n" if kept else ""))
PY
fi

echo "▶ 3/5 启动 SSH 服务器"
"${ROOT}/build/selftest-server" > "${SERVER_LOG}" 2>&1 &
SERVER_PID=$!
sleep 1
grep -q READY "${SERVER_LOG}" || fail "自检 SSH 服务器未就绪"
sed -n '1p' "${SERVER_LOG}"

echo "▶ 4/5 运行应用自检模式（${RUN_SECONDS} 秒）"
APP_EXEC="${ROOT}/build/bin/hexshell.app/Contents/MacOS/hexshell"
pkill -f "${APP_EXEC}" 2>/dev/null
# 单实例锁的释放晚于 SIGTERM 发出时刻；立即重启会把自检参数
# 交给正在退出的旧进程，从而得到一份空日志。
for _ in {1..50}; do
  pgrep -f "${APP_EXEC}" >/dev/null 2>&1 || break
  sleep 0.1
done
pgrep -f "${APP_EXEC}" >/dev/null 2>&1 && fail "旧应用实例未能及时退出"
HEXSHELL_SELFTEST="${ASSET_ID}" HEXSHELL_SELFTEST_CMD='echo hexshell-selftest-ok' \
  "${APP_EXEC}" > "${LOG}" 2>&1 &
APP_PID=$!
sleep "${RUN_SECONDS}"

echo "▶ 5/5 断言"
STATUS=0
check() {
  if grep -q "$1" "${LOG}"; then echo "  ✅ $2"; else echo "  ❌ $2"; STATUS=1; fi
}
grep -q "backend ready" "${LOG}"   && echo "  ✅ 后端初始化" || { echo "  ❌ 后端初始化"; STATUS=1; }
grep -q "ui\]: mounted" "${LOG}"   && echo "  ✅ 前端挂载"   || { echo "  ❌ 前端挂载"; STATUS=1; }
echo "  --- 终端几何 ---"
grep -E "terminal (ready|layout collapsed)" "${LOG}" | sed 's/^/  /'
GEOMETRY="$(grep -o 'terminal ready: [0-9]*x[0-9]* cols=[0-9]* rows=[0-9]*' "${LOG}" | head -1)"
if [[ -n "${GEOMETRY}" ]]; then
  ROWS="$(sed -E 's/.*rows=([0-9]+)/\1/' <<<"${GEOMETRY}")"
  if [[ "${ROWS}" -ge 5 ]]; then echo "  ✅ 终端已渲染（${ROWS} 行可见）"; else echo "  ❌ 终端高度异常（${ROWS} 行）"; STATUS=1; fi
else
  echo "  ❌ 终端未渲染（几何为零或未上报）"; STATUS=1
fi
grep -q "layout collapsed" "${LOG}" && { echo "  ❌ 检测到布局塌陷"; STATUS=1; }
check "input round-trip OK" "命令输入回路（真的敲进去了）"
check "SFTP panel opened automatically" "启用SFTP 后文件面板自动出现"
if grep -qE "SFTP listed [1-9][0-9]* entries" "${LOG}"; then
  echo "  ✅ SFTP 列出远端目录：$(grep -o 'SFTP listed [0-9]* entries in .*' "${LOG}" | head -1)"
else
  echo "  ❌ SFTP 未能列出远端目录"; STATUS=1
fi
if grep -q "uploaded 1 file(s)" "${LOG}"; then
  echo "  ✅ 文件上传成功"
else
  echo "  ❌ 文件上传失败"; STATUS=1
fi
if grep -q "uploaded file is visible remotely: true" "${LOG}"; then
  echo "  ✅ 上传的文件在远端确实存在"
else
  echo "  ❌ 上传的文件未在远端出现"; STATUS=1
fi
check "drop inside the panel routed to its directory: true" "拖拽落点=SFTP 面板 → 上传到面板当前目录"
check "drop outside the panel routed to the terminal directory: true" "拖拽落点=终端区域 → 上传到 shell 当前目录"
check "paste upload landed in the panel directory: true" "粘贴上传：⌘V 把剪贴板文件传到面板当前目录"
check "SFTP-SUDO OK" "SFTP-SUDO 提权：以 root 运行 SFTP 子系统并可列目录"
if grep -q "SUDO password line received=true" "${SERVER_LOG}"; then
  echo "  ✅ 提权通道的第一行确实是 sudo 密码（协议未被污染）"
else
  echo "  ❌ 提权通道未收到密码行"; STATUS=1
fi
if grep -qE "panel width [0-9]+ -> [0-9]+" "${LOG}" && ! grep -q "panel width .* -> 0" "${LOG}"; then
  echo "  ✅ 面板宽度可拖拽：$(grep -o 'panel width [0-9]* -> [0-9]*' "${LOG}" | head -1)"
else
  echo "  ❌ 面板宽度拖拽未生效"; STATUS=1
fi
check "panel width persisted: true" "面板宽度已持久化到设置"
if grep -q "\[ui/error\]" "${LOG}"; then
  echo "  ❌ 前端有运行时错误："; grep "\[ui/error\]" "${LOG}" | sed 's/^/     /'; STATUS=1
else
  echo "  ✅ 前端零运行时错误"
fi

echo
if [[ "${STATUS}" == "0" ]]; then
  echo "全部通过：连接后终端可见、可输入、有回显，SFTP 面板自动打开且上传的文件确实落到远端。"
else
  echo "存在失败项，完整日志：${LOG}"
  exit 1
fi
