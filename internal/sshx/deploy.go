package sshx

import (
	"encoding/base64"
	"fmt"
	"path"
	"sort"
	"strconv"
	"strings"
	"time"

	"hexshell/internal/model"
)

// probeScript reports every `java ... -jar ...` process on the host, one
// PID/CMD/UPTIME/SVC/OUT group per process. CWD, JAR and START let the caller
// identify an instance without relying on a non-unique jar filename or PID.
//
// It deliberately walks /proc and checks /proc/<pid>/exe instead of using
// `pgrep -f`: the probe runs through a shell whose own command line contains
// this script, so a pattern based search matches the probe itself and reports
// a phantom instance. Requiring the executable to actually be `java` cannot
// match a shell.
const probeScript = `base=$(readlink -f "${HEX_DIR:-.}" 2>/dev/null)
printf 'BASE=%s\n' "$base"
if [ ! -r /proc/1/cmdline ]; then
  echo "NOPROC=1"
  exit 0
fi
for p in /proc/[0-9]*; do
  exe=$(readlink -f "$p/exe" 2>/dev/null) || continue
  case "${exe##*/}" in java) ;; *) continue ;; esac
  n=${p#/proc/}
  cwd=$(readlink -f "$p/cwd" 2>/dev/null)
  jar=$(tr '\0' '\n' < "$p/cmdline" 2>/dev/null | awk 'take { print; exit } $0 == "-jar" { take=1 }')
  [ -n "$jar" ] || continue
  case "$jar" in /*) ;; *) jar="$cwd/$jar" ;; esac
  printf 'PID=%s\n' "$n"
  printf 'START=%s\n' "$(awk '{print $22}' "$p/stat" 2>/dev/null)"
  printf 'CWD=%s\n' "$cwd"
  printf 'JAR=%s\n' "$jar"
  printf 'CMD64=%s\n' "$(base64 < "$p/cmdline" 2>/dev/null | tr -d '\r\n')"
  printf 'UPTIME=%s\n' "$(ps -o etimes= -p "$n" 2>/dev/null | tr -d ' ')"
  printf 'OUT=%s\n' "$(readlink -f "$p/fd/1" 2>/dev/null)"
  printf 'SVC=%s\n' "$(systemctl status "$n" --no-pager 2>/dev/null | head -n1 | grep -o '[A-Za-z0-9_@.-]*\.service' | head -n1)"
done
exit 0
`

// deployScript is fed to `sh -s` over stdin with every value passed through the
// environment, so nothing the user types is ever spliced into shell source.
const deployScript = `set -u
cd "$HEX_DIR" || { echo "无法进入目录: $HEX_DIR" >&2; exit 1; }

old_umask=$(umask)
umask 077
env_dump=${TMPDIR:-/tmp}/hexshell-deploy-env.$$
launch_script=${TMPDIR:-/tmp}/hexshell-deploy-launch.$$.sh
cleanup_deploy_files() {
  rm -f "$env_dump" "$launch_script"
}
trap cleanup_deploy_files 0 HUP INT TERM

# Validate the exact command before touching the old service. Besides avoiding
# downtime on a typo, a file keeps quotes and backslashes out of nested sh -c
# parsing and preserves the command exactly as the user confirmed it.
printf '#!/bin/sh\n%s\n' "$HEX_CMD" > "$launch_script"
if ! syntax_error=$(sh -n "$launch_script" 2>&1); then
  echo "COMMAND_INVALID=1"
  printf '启动命令语法错误，原服务未停止：%s\n' "$syntax_error" >&2
  exit 43
fi

# SSH exec channels do not load the environment used by the visible terminal.
# Load the login config and then the interactive config before detaching Java.
login_shell=${SHELL:-}
if [ ! -x "$login_shell" ]; then
  login_shell=$(getent passwd "$(id -u)" 2>/dev/null | awk -F: 'NR == 1 { print $7 }')
fi
if [ ! -x "$login_shell" ] && [ -r /etc/passwd ]; then
  login_shell=$(awk -F: -v uid="$(id -u)" '$3 == uid { print $7; exit }' /etc/passwd)
fi
[ -x "$login_shell" ] || login_shell=/bin/sh

if HEX_LOGIN_SHELL="$login_shell" "$login_shell" -lc 'exec "$HEX_LOGIN_SHELL" -ic env' > "$env_dump" 2>/dev/null ||
   "$login_shell" -lc env > "$env_dump" 2>/dev/null; then
  while IFS= read -r env_line; do
    env_name=${env_line%%=*}
    [ "$env_line" != "$env_name" ] || continue
    case "$env_name" in
      ''|[0-9]*|*[!A-Za-z0-9_]*|BASHOPTS|EUID|PPID|SHELLOPTS|UID) continue ;;
    esac
    export "$env_line" 2>/dev/null || true
  done < "$env_dump"
fi
rm -f "$env_dump"
umask "$old_umask"

if ! command -v java >/dev/null 2>&1 && [ -n "${JAVA_HOME:-}" ] && [ -x "$JAVA_HOME/bin/java" ]; then
  PATH="$JAVA_HOME/bin:$PATH"
  export PATH
fi

# A process that exited but was not reaped still answers kill -0, so check its
# state in /proc as well.
alive_pid() {
  kill -0 "$1" 2>/dev/null || return 1
  st=$(sed -n 's/^.*) \(.\).*$/\1/p' "/proc/$1/stat" 2>/dev/null)
  [ "$st" = "Z" ] && return 1
  return 0
}

pid_start() {
  sed 's/^[^)]*) //' "/proc/$1/stat" 2>/dev/null | awk '{print $20}'
}

target_jar=$(readlink -f "$HEX_JAR_PATH" 2>/dev/null || printf '%s' "$HEX_JAR_PATH")
find_target_pid() {
  for p in /proc/[0-9]*; do
    exe=$(readlink -f "$p/exe" 2>/dev/null) || continue
    case "${exe##*/}" in java) ;; *) continue ;; esac
    cwd=$(readlink -f "$p/cwd" 2>/dev/null)
    jar=$(tr '\0' '\n' < "$p/cmdline" 2>/dev/null | awk 'take { print; exit } $0 == "-jar" { take=1 }')
    case "$jar" in /*) ;; *) jar="$cwd/$jar" ;; esac
    jar=$(readlink -f "$jar" 2>/dev/null || printf '%s' "$jar")
    if [ "$jar" = "$target_jar" ]; then
      printf '%s\n' "${p#/proc/}"
      return 0
    fi
  done
  return 1
}

# 校验必须紧挨停止操作执行，避免扫描完成后 PID 被复用而误停其他服务。
for target in $HEX_TARGETS; do
  n=${target%%:*}
  expected=${target#*:}
  actual=$(pid_start "$n")
  if [ -z "$actual" ] || [ "$actual" != "$expected" ]; then
    echo "进程状态已变化，PID $n 不再是刚才检测到的服务" >&2
    exit 42
  fi
done

for n in $HEX_PIDS; do
  kill "$n" 2>/dev/null || true
done

i=0
while [ "$i" -lt 20 ]; do
  alive=0
  for n in $HEX_PIDS; do
    alive_pid "$n" && alive=1
  done
  [ "$alive" -eq 0 ] && break
  sleep 1
  i=$((i + 1))
done

for n in $HEX_PIDS; do
  if alive_pid "$n"; then
    echo "PID $n 未响应 SIGTERM，强制结束"
    kill -9 "$n" 2>/dev/null || true
  fi
done
echo "STOPPED=1"

logdir=$(dirname "$HEX_LOG")
[ -d "$logdir" ] || mkdir -p "$logdir" 2>/dev/null || true

setsid nohup sh "$launch_script" > "$HEX_LOG" 2>&1 < /dev/null &
launcher_pid=$!
printf 'STARTPID=%s\n' "$launcher_pid"

# JVM 启动和包装脚本可能需要时间。持续识别目标进程，不能固定等待几秒
# 就把仍在初始化的服务误判为失败。
new_pid=
i=0
while [ "$i" -lt 30 ]; do
  new_pid=$(find_target_pid || true)
  [ -z "$new_pid" ] || break
  alive_pid "$launcher_pid" || break
  sleep 1
  i=$((i + 1))
done

if [ -n "$new_pid" ]; then
  sleep 2
  if alive_pid "$new_pid"; then
    printf 'NEWPID=%s\n' "$new_pid"
    echo "ALIVE=1"
  else
    echo "ALIVE=0"
  fi
elif alive_pid "$launcher_pid"; then
  echo "STARTING=1"
else
  echo "ALIVE=0"
fi

echo "--- 启动日志尾部 ---"
tail -n 80 "$HEX_LOG" 2>/dev/null
exit 0
`

// ProbeJar lists the jars in dir and reports every running java -jar process.
func (m *Manager) ProbeJar(sessionID, dir string) (model.JarProbe, error) {
	probe := model.JarProbe{Dir: dir, Jars: []model.DeployJar{}, PIDs: []int{}}
	if strings.TrimSpace(dir) == "" {
		return probe, fmt.Errorf("无法确定当前目录，请先在终端里 cd 到项目目录")
	}

	entries, err := m.SFTPList(sessionID, dir)
	if err != nil {
		return probe, fmt.Errorf("读取目录 %s 失败: %w", dir, err)
	}
	for _, entry := range entries {
		if entry.Dir || !strings.HasSuffix(strings.ToLower(entry.Name), ".jar") {
			continue
		}
		probe.Jars = append(probe.Jars, model.DeployJar{
			Name:    entry.Name,
			Path:    entry.Path,
			Size:    entry.Size,
			ModTime: entry.ModTime,
		})
	}
	// Newest first. ModTime is formatted "2006-01-02 15:04:05", which sorts
	// chronologically as plain text.
	sort.SliceStable(probe.Jars, func(i, j int) bool {
		return probe.Jars[i].ModTime > probe.Jars[j].ModTime
	})

	probeCommand := "HEX_DIR=" + shellQuote(dir) + " sh -s <<'HEX_PROBE'\n" + probeScript + "\nHEX_PROBE"
	out, err := m.RunCommandWithTimeout(sessionID, probeCommand, 15*time.Second)
	if err != nil && strings.TrimSpace(out) == "" {
		return probe, fmt.Errorf("探测远程进程失败: %w", err)
	}
	if strings.Contains(out, "NOPROC=1") {
		return probe, fmt.Errorf("远端没有 /proc 文件系统，无法探测进程")
	}

	// Split the host's java processes into "the service this directory deploys"
	// and "something else". Killing every java process on a shared host would
	// be destructive, so only processes whose -jar argument lives in this
	// directory are treated as ours.
	canonicalDir := parseProbeBase(out)
	if canonicalDir == "" {
		canonicalDir = path.Clean(dir)
	}
	ours, others := splitProbedProcesses(parseProbeOutput(out), canonicalDir)
	probe.OtherPIDs = append(probe.OtherPIDs, others...)
	for _, proc := range ours {
		probe.PIDs = append(probe.PIDs, proc.PID)
		probe.Processes = append(probe.Processes, model.JarProcess{
			PID:       proc.PID,
			StartTime: proc.StartTime,
			JarPath:   proc.Jar,
			Cwd:       proc.Cwd,
			Cmdline:   proc.Cmdline,
			UptimeSec: proc.Uptime,
			Service:   proc.Service,
			LogPath:   proc.LogPath,
		})
		if probe.Cmdline == "" {
			probe.Cmdline = proc.Cmdline
			probe.RunningJar = proc.Jar
			probe.UptimeSec = proc.Uptime
			probe.Service = proc.Service
			probe.LogPath = proc.LogPath
		}
	}
	if probe.LogPath == "" || probe.LogPath == "/dev/null" {
		probe.LogPath = defaultLogPath(dir, probe.RunningJar, probe.Jars)
	}
	return probe, nil
}

// splitProbedProcesses 只接收启动参数中的 Jar 路径确实位于部署目录的进程。
// 共享主机上经常存在同名 app.jar，仅按文件名匹配可能误停其他服务。
func splitProbedProcesses(procs []probedProcess, dir string) (ours []probedProcess, others []int) {
	dir = path.Clean(dir)
	for _, proc := range procs {
		if proc.Jar != "" && path.Clean(path.Dir(proc.Jar)) == dir {
			ours = append(ours, proc)
			continue
		}
		others = append(others, proc.PID)
	}
	return ours, others
}

// DeployJar stops the requested processes, starts the command detached from the
// SSH channel and checks that a java process for the chosen jar survived.
func (m *Manager) DeployJar(req model.DeployRequest) (model.DeployResult, error) {
	command := strings.TrimSpace(req.Command)
	if command == "" {
		return model.DeployResult{}, fmt.Errorf("启动命令不能为空")
	}
	if strings.TrimSpace(req.Jar) == "" {
		return model.DeployResult{}, fmt.Errorf("请先选择要部署的 jar 包")
	}
	if path.Base(req.Jar) != req.Jar || !strings.HasSuffix(strings.ToLower(req.Jar), ".jar") {
		return model.DeployResult{}, fmt.Errorf("选择的 jar 文件名无效")
	}
	if commandJarName(command) != req.Jar {
		return model.DeployResult{}, fmt.Errorf("启动命令中的 jar 必须是当前选择的 %s", req.Jar)
	}

	// 用户确认和实际执行之间服务可能发生变化。重新探测并要求 PID、
	// 启动时间和 Jar 路径完全一致，避免停止已被复用的 PID。
	live, err := m.ProbeJar(req.SessionID, req.Dir)
	if err != nil {
		return model.DeployResult{}, fmt.Errorf("部署前重新检查服务失败: %w", err)
	}
	var selected *model.DeployJar
	for i := range live.Jars {
		if live.Jars[i].Name == req.Jar {
			selected = &live.Jars[i]
			break
		}
	}
	if selected == nil {
		return model.DeployResult{}, fmt.Errorf("待部署文件已不存在，请刷新后重试")
	}
	if err := validateDeployProcesses(req.Processes, live.Processes); err != nil {
		return model.DeployResult{}, err
	}
	for _, proc := range live.Processes {
		if proc.Service != "" {
			return model.DeployResult{}, fmt.Errorf("服务由 %s 托管，为避免 systemd 自动拉起旧版本，不能直接停止；请先调整服务配置或使用 systemctl 部署", proc.Service)
		}
	}
	req.Dir = live.Dir
	req.JarPath = selected.Path
	req.Processes = append([]model.JarProcess(nil), live.Processes...)
	req.PIDs = req.PIDs[:0]
	for _, proc := range live.Processes {
		req.PIDs = append(req.PIDs, proc.PID)
	}
	logPath := strings.TrimSpace(req.LogPath)
	if logPath == "" {
		logPath = defaultLogPath(req.Dir, req.Jar, nil)
	}

	script := buildDeployCommand(req, logPath)

	out, err := m.RunCommandWithTimeout(req.SessionID, script, 90*time.Second)
	result := model.DeployResult{
		Log:     strings.TrimSpace(out),
		LogPath: logPath,
		PID:     parseDeployPID(out),
	}
	if err != nil && result.Log == "" {
		return result, fmt.Errorf("部署命令执行失败: %w", err)
	}
	if strings.Contains(out, "COMMAND_INVALID=1") {
		result.Message = "启动命令存在语法错误，原服务未停止"
		return result, nil
	}

	// Shell 的即时标记可能因为包装脚本、符号链接或启动较慢而漏掉。
	// 最终结果必须和远端真实进程对账，不能在目标 Java 已运行时仍提示失败。
	post, probeErr := m.ProbeJar(req.SessionID, req.Dir)
	if probeErr == nil {
		if proc := findNewDeploymentProcess(post.Processes, req.Jar, req.Processes); proc != nil {
			result.OK = true
			result.Pending = false
			result.PID = proc.PID
			result.Message = "Java 进程已启动，请继续观察启动日志"
			if len(req.PIDs) > 0 {
				result.Message = "已停止旧进程，新 Java 进程已启动"
			}
			return result, nil
		}
	}
	if strings.Contains(out, "ALIVE=1") {
		result.OK = true
		result.Message = "Java 进程已启动，请继续观察启动日志"
		if len(req.PIDs) > 0 {
			result.Message = "已停止旧进程，新 Java 进程已启动"
		}
		return result, nil
	}
	if strings.Contains(out, "STARTING=1") {
		result.Pending = true
		result.Message = "启动命令仍在运行，尚未识别到目标 Java 进程，请继续观察日志"
		return result, nil
	}
	result.Message = "命令已执行，但没有检测到对应的 java 进程"
	if err != nil {
		result.Message = "启动失败"
	}
	return result, nil
}

func findNewDeploymentProcess(current []model.JarProcess, jar string, previous []model.JarProcess) *model.JarProcess {
	old := make(map[string]struct{}, len(previous))
	for _, proc := range previous {
		old[strconv.Itoa(proc.PID)+":"+proc.StartTime] = struct{}{}
	}
	for i := range current {
		proc := &current[i]
		if path.Base(proc.JarPath) != jar {
			continue
		}
		if _, existed := old[strconv.Itoa(proc.PID)+":"+proc.StartTime]; !existed {
			return proc
		}
	}
	return nil
}

// deployEnvPrefix renders the environment assignments that carry the request
// into the remote script.
func deployEnvPrefix(req model.DeployRequest, logPath string) string {
	jarPath := req.JarPath
	if jarPath == "" {
		jarPath = path.Join(req.Dir, req.Jar)
	}
	return fmt.Sprintf(
		"HEX_DIR=%s HEX_JAR=%s HEX_JAR_PATH=%s HEX_CMD=%s HEX_LOG=%s HEX_PIDS=%s HEX_TARGETS=%s",
		shellQuote(req.Dir), shellQuote(req.Jar), shellQuote(jarPath),
		shellQuote(strings.TrimSpace(req.Command)), shellQuote(logPath),
		shellQuote(joinPIDs(req.PIDs)), shellQuote(processTargets(req.Processes)),
	)
}

// buildDeployCommand assembles the remote command line. Values travel through
// the environment and the script arrives on stdin, so a directory or command
// containing quotes, $ or backticks cannot inject shell syntax.
func buildDeployCommand(req model.DeployRequest, logPath string) string {
	return fmt.Sprintf("%s sh -s <<'HEX_DEPLOY'\n%s\nHEX_DEPLOY\n", deployEnvPrefix(req, logPath), deployScript)
}

// probedProcess is one `java -jar` process reported by probeScript.
type probedProcess struct {
	PID       int
	StartTime string
	Cmdline   string
	Jar       string
	Cwd       string
	Uptime    int64
	Service   string
	LogPath   string
}

func parseProbeBase(out string) string {
	for _, line := range strings.Split(out, "\n") {
		if value, ok := strings.CutPrefix(strings.TrimRight(line, "\r"), "BASE="); ok {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

// parseProbeOutput turns the probe's grouped key=value lines into processes.
// A PID line starts a new group; anything before the first PID is ignored so a
// login banner cannot be mistaken for a process.
func parseProbeOutput(out string) []probedProcess {
	var (
		procs []probedProcess
		cur   *probedProcess
	)
	flush := func() {
		if cur == nil {
			return
		}
		if cur.Jar == "" {
			cur.Jar = jarFromCmdline(cur.Cmdline)
		}
		procs = append(procs, *cur)
		cur = nil
	}

	for _, line := range strings.Split(out, "\n") {
		key, value, ok := strings.Cut(strings.TrimRight(line, "\r"), "=")
		if !ok {
			continue
		}
		switch key {
		case "PID":
			flush()
			if n, err := strconv.Atoi(strings.TrimSpace(value)); err == nil && n > 0 {
				cur = &probedProcess{PID: n}
			}
		case "CMD":
			if cur != nil {
				cur.Cmdline = value
			}
		case "CMD64":
			if cur != nil {
				if raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(value)); err == nil {
					cur.Cmdline = shellJoinCommandLine(raw)
				}
			}
		case "START":
			if cur != nil {
				cur.StartTime = strings.TrimSpace(value)
			}
		case "CWD":
			if cur != nil {
				cur.Cwd = value
			}
		case "JAR":
			if cur != nil {
				cur.Jar = value
			}
		case "UPTIME":
			if cur != nil {
				cur.Uptime, _ = strconv.ParseInt(strings.TrimSpace(value), 10, 64)
			}
		case "OUT":
			if cur != nil {
				cur.LogPath = value
			}
		case "SVC":
			if cur != nil {
				cur.Service = value
			}
		}
	}
	flush()
	return procs
}

func shellJoinCommandLine(raw []byte) string {
	parts := strings.Split(string(raw), "\x00")
	if len(parts) > 0 && parts[len(parts)-1] == "" {
		parts = parts[:len(parts)-1]
	}
	for i, arg := range parts {
		parts[i] = shellCommandArg(arg)
	}
	return strings.Join(parts, " ")
}

func shellCommandArg(arg string) string {
	if arg != "" && strings.IndexFunc(arg, func(r rune) bool {
		return !((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') ||
			(r >= '0' && r <= '9') || strings.ContainsRune("_./:@%+=,-", r))
	}) == -1 {
		return arg
	}
	return shellQuote(arg)
}

// jarFromCmdline returns the argument following -jar from the shell-safe
// command rendered by probeScript.
func jarFromCmdline(cmd string) string {
	fields, ok := shellFields(cmd)
	if !ok {
		return ""
	}
	for i := 0; i+1 < len(fields); i++ {
		if fields[i] == "-jar" {
			return fields[i+1]
		}
	}
	return ""
}

// commandJarName 解析用户确认后的启动命令，确保高级编辑没有把目标换成
// 其他 Jar。这里只接受直接的 java -jar 形式，复杂脚本应在终端中执行。
func commandJarName(command string) string {
	fields, ok := shellFields(command)
	if !ok {
		return ""
	}
	for i := 0; i+1 < len(fields); i++ {
		if fields[i] == "-jar" {
			return path.Base(fields[i+1])
		}
	}
	return ""
}

// shellFields 处理部署命令中常见的单引号、双引号和反斜杠，使带空格的
// Jar 文件名也能被可靠校验；它不执行任何变量或命令替换。
func shellFields(input string) ([]string, bool) {
	var (
		fields  []string
		current strings.Builder
		quote   rune
		escaped bool
		started bool
	)
	flush := func() {
		if started {
			fields = append(fields, current.String())
			current.Reset()
			started = false
		}
	}
	for _, r := range input {
		if escaped {
			current.WriteRune(r)
			escaped = false
			started = true
			continue
		}
		if quote == '\'' {
			if r == '\'' {
				quote = 0
			} else {
				current.WriteRune(r)
			}
			started = true
			continue
		}
		if quote == '"' {
			switch r {
			case '"':
				quote = 0
			case '\\':
				escaped = true
			default:
				current.WriteRune(r)
			}
			started = true
			continue
		}
		switch r {
		case '\'', '"':
			quote = r
			started = true
		case '\\':
			escaped = true
			started = true
		case ' ', '\t', '\r', '\n':
			flush()
		default:
			current.WriteRune(r)
			started = true
		}
	}
	if quote != 0 || escaped {
		return nil, false
	}
	flush()
	return fields, true
}

// defaultLogPath guesses where the new process should write its output: prefer
// the jar that is already running, otherwise the newest jar in the directory.
func defaultLogPath(dir, runningJar string, jars []model.DeployJar) string {
	name := runningJar
	if name == "" && len(jars) > 0 {
		name = jars[0].Name
	}
	name = name[strings.LastIndex(name, "/")+1:]
	name = strings.TrimSuffix(name, ".jar")
	if name == "" {
		name = "app"
	}
	return strings.TrimSuffix(dir, "/") + "/" + name + ".log"
}

// joinPIDs renders PIDs as a space separated list for the deploy script.
func joinPIDs(pids []int) string {
	parts := make([]string, 0, len(pids))
	for _, pid := range pids {
		if pid > 0 {
			parts = append(parts, strconv.Itoa(pid))
		}
	}
	return strings.Join(parts, " ")
}

func processTargets(processes []model.JarProcess) string {
	parts := make([]string, 0, len(processes))
	for _, proc := range processes {
		if proc.PID > 0 && proc.StartTime != "" {
			parts = append(parts, strconv.Itoa(proc.PID)+":"+proc.StartTime)
		}
	}
	return strings.Join(parts, " ")
}

// validateDeployProcesses 确保确认弹窗展示的实例仍是当前实例。expected 为空
// 表示用户确认的是直接启动，此时若新出现进程也必须中止，避免重复启动。
func validateDeployProcesses(expected, live []model.JarProcess) error {
	if len(expected) != len(live) {
		return fmt.Errorf("服务运行状态已经变化，请刷新后重新确认")
	}
	byPID := make(map[int]model.JarProcess, len(expected))
	for _, proc := range expected {
		byPID[proc.PID] = proc
	}
	for _, proc := range live {
		before, ok := byPID[proc.PID]
		if !ok || before.StartTime == "" || before.StartTime != proc.StartTime || path.Clean(before.JarPath) != path.Clean(proc.JarPath) {
			return fmt.Errorf("服务运行状态已经变化，请刷新后重新确认")
		}
	}
	return nil
}

func parseDeployPID(out string) int {
	launcherPID := 0
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if value, ok := strings.CutPrefix(line, "NEWPID="); ok {
			pid, _ := strconv.Atoi(strings.TrimSpace(value))
			return pid
		}
		if value, ok := strings.CutPrefix(line, "STARTPID="); ok {
			launcherPID, _ = strconv.Atoi(strings.TrimSpace(value))
		}
	}
	return launcherPID
}
