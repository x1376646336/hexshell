# 提示词：调整 HexShell 的「一键部署 Jar」功能

> **用法**：整份文件粘给 GPT。**你唯一需要改的是第七节「★ 调整目标」**。
> 其余部分不要删 —— 那些是我已经踩过的坑和硬约束，删掉 GPT 就会给出会出事的方案。

---

## 一、你的角色

你是一位资深的 Go + Wails v2 + Vue 3 (TypeScript) 全栈工程师，同时熟悉 Linux 进程管理和 POSIX shell 的各种坑。

下面是一个**已经实现、已经测试通过**的功能。请按我的要求调整它。

不要重写整个功能，不要引入新框架，不要建议换技术栈。不确定的地方问，不要猜。

## 二、项目背景

HexShell 是一个 macOS 上的 SSH / SFTP 客户端：

- 后端：Go + Wails v2。Go 的方法挂在 `App` 上，Wails 自动生成 `frontend/wailsjs/go/main/App.ts` 给前端调用
- 前端：Vue 3 `<script setup>` + TypeScript，没有 UI 组件库
- **远端是 Linux**（物理机 / 虚机 / 容器都可能）

**已经存在、可直接复用的能力 —— 不要重新发明：**

| 能力 | 说明 |
|---|---|
| `SftpList(sessionID, dir) []SFTPEntry` | 列远端目录，含 `Size` / `ModTime` |
| `SessionCwd(sessionID) string` | 终端当前目录（OSC 7 上报，bash/zsh 有效） |
| `sshx.Manager.RunCommand(sessionID, cmd) (string, error)` | 在远端跑一条命令，返回 CombinedOutput |
| `sshx.shellQuote(string) string` | 单引号转义。**已存在，不要重复定义** |

## 三、这个功能做什么

用户在终端里 `cd` 到项目目录，点工具栏按钮：

1. 前端调 `SessionCwd` 拿当前目录（弹窗里也可手动改）
2. 后端 `SftpList` 列出该目录下所有 `*.jar`，按修改时间倒序
3. 后端跑一段探测脚本，遍历 `/proc` 找出主机上所有 `java ... -jar ...` 进程
4. 把找到的进程分成两类：
   - **本服务的**：`-jar` 参数指向该目录，**或** jar 文件名与该目录下某个包同名
   - **别人的**：其余。共享主机上绝不能被误杀，只在 UI 里提示有多少个
5. UI 默认选中「**最新的、且当前没在运行的那个包**」
6. 用户确认 → 部署脚本执行：SIGTERM → 最多等 20 秒 → SIGKILL → `setsid nohup` 启动 → `sleep 3` 自检
7. 自检失败就把日志尾部回显出来

**必须保留的行为：**

- **启动命令从当前运行进程的命令行继承**，只替换 jar 名称。这样 `-Xmx2g`、`--spring.profiles.active=prod` 这类参数不会丢，用户不用重配
- **日志路径从 `/proc/<pid>/fd/1` 读**，进程原本打哪就继续打哪
- 探测到 systemd 托管时给出警告（建议改用 `systemctl restart`），但不阻止用户

## 四、数据契约

```go
type DeployJar struct {
    Name    string
    Path    string
    Size    int64
    ModTime string  // "2006-01-02 15:04:05"，字典序即时间序
}

type JarProbe struct {
    Dir        string
    Jars       []DeployJar
    PIDs       []int    // 属于本目录的 java 进程
    OtherPIDs  []int    // 主机上其他 java 进程，不会被停
    RunningJar string   // 从 cmdline 解析出的 -jar 目标
    Cmdline    string
    UptimeSec  int64
    Service    string   // systemd unit 名，空表示裸进程
    LogPath    string
}

type DeployRequest struct {
    SessionID string
    Dir       string
    Jar       string
    PIDs      []int
    Command   string   // 完整启动命令行
    LogPath   string
}

type DeployResult struct {
    OK      bool
    Message string
    Log     string   // 失败时的日志尾部
}
```

## 五、硬约束（违反任何一条都算错）

### Shell / 进程管理

1. **禁止用 `pgrep -f <pattern>` 找进程。**
   探测脚本是通过 `shell -c` 执行的，它自己的命令行里就含脚本正文 → `pgrep` 会匹配到自己，报出一个幽灵实例。必须遍历 `/proc/[0-9]*`，检查 `/proc/<pid>/exe` 的可执行文件名是否为 `java`。

2. **`kill -0` 对僵尸进程返回成功。**
   等待循环必须同时读 `/proc/<pid>/stat` 的状态字段（用 `sed -n 's/^.*) \(.\).*$/\1/p'` 取，不能按空格切字段 —— comm 里可能有空格和括号），是 `Z` 就算已死。否则每次部署都会白等满 20 秒。

3. **停进程必须 SIGTERM 优先。**
   最多等 20 秒，还活着才 `kill -9`。Java 要靠 SIGTERM 走 Spring 的 `@PreDestroy`、连接池回收、刷盘。直接 `-9` 会丢数据、留脏锁文件。

4. **用户输入绝不能拼进 shell 源码。**
   所有值用 `shellQuote` 转成单引号环境变量传递，脚本正文通过 `sh -s <<'EOF'` 从 stdin 喂进去。

5. **不要在脚本里全局 `set -f`。**
   它会连 `/proc/[0-9]*` 的 glob 一起禁掉，导致存活检测的循环**一次都不执行**、永远返回失败 —— 而且是静默的，没有任何报错。只能在启动那一行前后成对使用 `set -f` / `set +f`。

6. **`/proc` 可能不存在（容器）。**
   脚本必须先探测，不存在时明确报错。不能悄悄当成"没有进程在跑"—— 那会导致重复启动、两个进程抢同一个端口。

7. **`case` 的模式要精确。**
   判断命令行里有没有 `-jar`，用 `case " $c " in *" -jar "*)`，不要用 `*java*-jar*` —— 后者能匹配脚本自己的正文。

### 后端

8. 保持现有风格：**错误信息中文，注释英文**，错误用 `fmt.Errorf("…: %w", err)` 包裹。
9. 新逻辑要能**脱离 SSH 单测**。把解析、判定这类纯函数拆出来（例如 `parseProbeOutput` / `splitProbedProcesses`），不要把逻辑埋在需要真实连接的函数里。

### 前端

10. **只能用现有设计 token**：`--panel` `--panel-2` `--input` `--accent` `--accent-soft` `--warning*` `--success*` `--danger*` `--muted` `--muted-strong` `--border` `--border-strong` `--radius-*` `--ui-font`。
    不要硬编码颜色，必须同时适配深色和浅色主题（浅色主题在 `:root[data-theme='light']`）。
11. 弹窗写法参照 `AuthPromptDialog.vue`（`<style scoped>` + token，不装 UI 库）。

### 不要提的建议

12. **不要建议用「快捷命令」实现这个功能。** 快捷命令只是把文本注入终端，`ParamDialog` 是个固定表单，做不到"读远端目录 + 弹原生选择框"。
13. 不要建议换技术栈、换 UI 库、拆服务、上 Docker。

## 六、验证方式（你的方案必须能通过）

```bash
export PATH="$HOME/.local/share/go127/bin:$HOME/.local/share/node24/bin:$HOME/go/bin:$PATH"
cd ~/Downloads/deepseek_workspace/hexshell

go build ./... && go vet ./... && go test ./... -count=1
( cd frontend && npm run build )     # vue-tsc --noEmit + vite build
./build.sh build
```

端到端（在真实 Linux 容器里跑探测和部署脚本，造一个假 `java` 进程验证整条链路）：

```bash
HEXSHELL_DOCKER_TEST=1 go test ./internal/sshx/ -run Docker -v
```

现有 12 个单测 + 1 个端到端测试覆盖：

- 内嵌脚本通过 `sh -n` 语法检查
- `set -f` / `set +f` 配对（防止第五节第 5 条的 bug 回归）
- `shellQuote` 往返（含 `'`、`$`、反引号、换行）
- 部署命令行不可注入
- 探测输出解析（含空输出、登录 banner 干扰、非法 PID）
- 本服务 / 别人的进程切分
- 日志路径推断

## 七、★ 调整目标

**【在这里写你想改什么】** —— 也可以直接换成下面任意一条例子：

- 我想让它支持非 `-jar` 的启动方式（比如 `java -cp app.jar com.foo.Main`），探测和"替换 jar 名"的逻辑要怎么改？
- 我想加一个「回滚到上一个包」，复用同一份探测结果，最小改动是什么？
- 我想支持多实例（同一台机器跑 8080/8081 两个 app），探测和 UI 分别要怎么改？
- 我想在部署成功后自动把日志 tail 到终端里，怎么接最干净？
- 帮我 review 一遍，找出我没想到的失败场景。

## 八、输出要求

1. **先给一段「我看懂了什么」的确认**，并明确指出：你认为我的设计里有哪一条是错的、多余的、或者有更好的做法。
   如果你觉得某条硬约束本身就是错的，**直接说**并给理由 —— 不要为了配合我而绕过去。
2. 再给改动。每个改动按这个格式：
   - 文件路径
   - **完整、可直接替换的代码**（不要给带 `...` 省略的伪代码）
   - 为什么这么改
3. **不要输出无关的重构。** 只动与调整目标相关的代码。
4. 改到 shell 脚本时，**逐条说明它在什么情况下会失败**，以及失败时的表现是**报错**还是**静默地做错事**（后者更危险）。
5. 不确定的地方明确标「**不确定**」，不要编。宁可说"这个纸面上没法确定，需要实测"。
6. 如果改动会影响现有测试，指出哪个测试要跟着改。

---

## 附录 A：`internal/sshx/deploy.go` —— 探测脚本、部署脚本、解析逻辑（核心）

```go
package sshx

import (
	"fmt"
	"path"
	"sort"
	"strconv"
	"strings"

	"hexshell/internal/model"
)

// probeScript reports every `java ... -jar ...` process on the host, one
// PID/CMD/UPTIME/SVC/OUT group per process.
//
// It deliberately walks /proc and checks /proc/<pid>/exe instead of using
// `pgrep -f`: the probe runs through a shell whose own command line contains
// this script, so a pattern based search matches the probe itself and reports
// a phantom instance. Requiring the executable to actually be `java` cannot
// match a shell.
const probeScript = `if [ ! -r /proc/1/cmdline ]; then
  echo "NOPROC=1"
  exit 0
fi
for p in /proc/[0-9]*; do
  exe=$(readlink -f "$p/exe" 2>/dev/null) || continue
  case "${exe##*/}" in java) ;; *) continue ;; esac
  c=$(tr '\0' ' ' < "$p/cmdline" 2>/dev/null) || continue
  case " $c " in *" -jar "*) ;; *) continue ;; esac
  n=${p#/proc/}
  printf 'PID=%s\n' "$n"
  printf 'CMD=%s\n' "$c"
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

# A process that exited but was not reaped still answers kill -0, so the state
# in /proc has to be checked as well or the wait below always burns its full
# timeout.
alive_pid() {
  kill -0 "$1" 2>/dev/null || return 1
  st=$(sed -n 's/^.*) \(.\).*$/\1/p' "/proc/$1/stat" 2>/dev/null)
  [ "$st" = "Z" ] && return 1
  return 0
}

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

# noglob only around the launch: $HEX_CMD is meant to word split, but must not
# be expanded as a pathname. It has to be re-enabled afterwards or the /proc
# scan below silently iterates over the literal string.
set -f
setsid nohup $HEX_CMD > "$HEX_LOG" 2>&1 < /dev/null &
set +f
sleep 3

found=0
for p in /proc/[0-9]*; do
  exe=$(readlink -f "$p/exe" 2>/dev/null) || continue
  case "${exe##*/}" in java) ;; *) continue ;; esac
  c=$(tr '\0' ' ' < "$p/cmdline" 2>/dev/null) || continue
  case "$c" in *"$HEX_JAR"*) found=1; printf 'NEWPID=%s\n' "${p#/proc/}"; break ;; esac
done
echo "ALIVE=$found"

if [ "$found" -eq 0 ]; then
  echo "--- 启动日志尾部 ---"
  tail -n 40 "$HEX_LOG" 2>/dev/null
fi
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

	out, err := m.RunCommand(sessionID, probeScript)
	if err != nil && strings.TrimSpace(out) == "" {
		return probe, fmt.Errorf("探测远程进程失败: %w", err)
	}
	if strings.Contains(out, "NOPROC=1") {
		return probe, fmt.Errorf("远端没有 /proc 文件系统，无法探测进程")
	}

	// Split the host's java processes into "the service this directory deploys"
	// and "something else". Killing every java process on a shared host would
	// be destructive, so only processes whose -jar lives in this directory - or
	// whose jar name matches one of its packages - are treated as ours.
	ours, others := splitProbedProcesses(parseProbeOutput(out), dir, probe.Jars)
	probe.OtherPIDs = append(probe.OtherPIDs, others...)
	for _, proc := range ours {
		probe.PIDs = append(probe.PIDs, proc.PID)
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

// splitProbedProcesses decides which of the host's java processes belong to the
// directory being deployed. A process qualifies when its -jar argument sits in
// that directory, or when its jar name matches one of the directory's packages;
// the second rule also finds a service whose jar was moved elsewhere.
func splitProbedProcesses(procs []probedProcess, dir string, jars []model.DeployJar) (ours []probedProcess, others []int) {
	names := make(map[string]bool, len(jars))
	for _, jar := range jars {
		names[jar.Name] = true
	}
	prefix := strings.TrimSuffix(dir, "/") + "/"
	for _, proc := range procs {
		if proc.Jar != "" && (strings.HasPrefix(proc.Jar, prefix) || names[path.Base(proc.Jar)]) {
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
	logPath := strings.TrimSpace(req.LogPath)
	if logPath == "" {
		logPath = defaultLogPath(req.Dir, req.Jar, nil)
	}

	script := buildDeployCommand(req, logPath)

	out, err := m.RunCommand(req.SessionID, script)
	result := model.DeployResult{Log: strings.TrimSpace(out)}
	if err != nil && result.Log == "" {
		return result, fmt.Errorf("部署命令执行失败: %w", err)
	}
	if strings.Contains(out, "ALIVE=1") {
		result.OK = true
		result.Message = "启动成功"
		if len(req.PIDs) > 0 {
			result.Message = "已停止旧进程并启动成功"
		}
		return result, nil
	}
	result.Message = "命令已执行，但没有检测到对应的 java 进程"
	if err != nil {
		result.Message = "启动失败"
	}
	return result, nil
}

// deployEnvPrefix renders the environment assignments that carry the request
// into the remote script.
func deployEnvPrefix(req model.DeployRequest, logPath string) string {
	return fmt.Sprintf(
		"HEX_DIR=%s HEX_JAR=%s HEX_CMD=%s HEX_LOG=%s HEX_PIDS=%s",
		shellQuote(req.Dir), shellQuote(req.Jar), shellQuote(strings.TrimSpace(req.Command)),
		shellQuote(logPath), shellQuote(joinPIDs(req.PIDs)),
	)
}

// buildDeployCommand assembles the remote command line. Values travel through
// the environment and the script arrives on stdin, so a directory or command
// containing quotes, $ or backticks cannot inject shell syntax.
func buildDeployCommand(req model.DeployRequest, logPath string) string {
	return fmt.Sprintf("%s sh -s <<'HEX_DEPLOY'\n%s\nHEX_DEPLOY\nexit 0\n", deployEnvPrefix(req, logPath), deployScript)
}

// probedProcess is one `java -jar` process reported by probeScript.
type probedProcess struct {
	PID     int
	Cmdline string
	Jar     string
	Uptime  int64
	Service string
	LogPath string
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
		cur.Jar = jarFromCmdline(cur.Cmdline)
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

// jarFromCmdline returns the argument following -jar. The remote command line
// is a NUL separated argv joined with spaces, so an argument containing a space
// cannot be recovered; jar paths do not contain spaces in practice.
func jarFromCmdline(cmd string) string {
	fields := strings.Fields(cmd)
	for i := 0; i+1 < len(fields); i++ {
		if fields[i] == "-jar" {
			return fields[i+1]
		}
	}
	return ""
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
```

## 附录 B：`internal/sshx/deploy_test.go` —— 单元测试（改动后必须同步更新）

```go
package sshx

import (
	"os/exec"
	"strings"
	"testing"

	"hexshell/internal/model"
)

// assertShellParses fails when cmd is not valid shell source.
func assertShellParses(t *testing.T, label, cmd string) {
	t.Helper()
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("no sh available")
	}
	proc := exec.Command(sh, "-n")
	proc.Stdin = strings.NewReader(cmd)
	if out, err := proc.CombinedOutput(); err != nil {
		t.Fatalf("%s is not valid shell: %v\n%s", label, err, out)
	}
}

func TestEmbeddedScriptsParse(t *testing.T) {
	assertShellParses(t, "probeScript", probeScript)
	assertShellParses(t, "deployScript", deployScript)
}

// The deploy script disables pathname expansion around the launch. Leaving it
// off breaks the /proc glob used for the liveness check, and it fails silently:
// the loop body never runs, so every deploy reports ALIVE=0 even when the
// process came up. The probe script needs globbing throughout.
func TestEmbeddedScriptsKeepGlobbing(t *testing.T) {
	if off, on := strings.Count(deployScript, "set -f"), strings.Count(deployScript, "set +f"); off != on {
		t.Errorf("deployScript disables globbing %d time(s) but restores it %d time(s)", off, on)
	}
	if strings.Contains(probeScript, "set -f") && !strings.Contains(probeScript, "set +f") {
		t.Errorf("probeScript disables globbing without restoring it")
	}
}

func TestShellQuoteRoundTrips(t *testing.T) {
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("no sh available")
	}
	cases := []string{
		"/opt/app",
		"/opt/it's here",
		`java -jar "app-1.0.jar" --name='x y'`,
		"$HOME/`whoami`",
		"a\nb",
		"",
		`'\''`,
	}
	for _, value := range cases {
		script := "printf '%s' " + shellQuote(value)
		out, err := exec.Command(sh, "-c", script).Output()
		if err != nil {
			t.Fatalf("shellQuote(%q) produced an unrunnable command: %v", value, err)
		}
		if string(out) != value {
			t.Errorf("shellQuote(%q) round-tripped to %q", value, out)
		}
	}
}

func TestBuildDeployCommandIsInjectionSafe(t *testing.T) {
	req := model.DeployRequest{
		SessionID: "s1",
		Dir:       `/opt/it's here/$HOME`,
		Jar:       `app-1.0.jar`,
		Command:   `java -jar 'app-1.0.jar' --tag="$(rm -rf /)"`,
		LogPath:   "/tmp/a b.log",
		PIDs:      []int{11, 22},
	}
	cmd := buildDeployCommand(req, req.LogPath)
	assertShellParses(t, "built deploy command", cmd)
	if !strings.Contains(cmd, "HEX_DEPLOY") {
		t.Fatalf("deploy command is missing its here-document:\n%s", cmd)
	}

	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("no sh available")
	}
	// Assignments prefixed to an external command only reach that command's
	// environment, so read them back from inside a child shell - the same way
	// the deploy script sees them.
	inner := `printf '%s\n' "$HEX_DIR" "$HEX_CMD" "$HEX_PIDS"`
	out, err := exec.Command(sh, "-c", deployEnvPrefix(req, req.LogPath)+" sh -c "+shellQuote(inner)).Output()
	if err != nil {
		t.Fatalf("running the env prefix failed: %v", err)
	}
	want := req.Dir + "\n" + req.Command + "\n11 22\n"
	if string(out) != want {
		t.Errorf("values did not survive quoting:\ngot  %q\nwant %q", out, want)
	}
}

func TestBuildDeployCommandPassesEmptyPIDs(t *testing.T) {
	cmd := buildDeployCommand(model.DeployRequest{Dir: "/opt/app", Jar: "a.jar", Command: "java -jar a.jar"}, "/opt/app/a.log")
	assertShellParses(t, "built deploy command", cmd)
	if !strings.Contains(cmd, "HEX_PIDS=''") {
		t.Errorf("empty PID list should be an empty assignment:\n%s", cmd)
	}
}

func TestParseProbeOutput(t *testing.T) {
	const sample = `PID=23145
CMD=java -Xmx2g -jar /opt/app/app-2.3.0.jar --spring.profiles.active=prod
UPTIME=518400
OUT=/opt/app/app.log
SVC=myapp.service
PID=23190
CMD=java -jar /opt/other/other-1.0.jar
UPTIME=100
OUT=/dev/null
SVC=
`
	procs := parseProbeOutput(sample)
	if len(procs) != 2 {
		t.Fatalf("got %d processes, want 2: %+v", len(procs), procs)
	}
	first := procs[0]
	if first.PID != 23145 || first.Uptime != 518400 || first.Service != "myapp.service" {
		t.Errorf("first process = %+v", first)
	}
	if first.Jar != "/opt/app/app-2.3.0.jar" {
		t.Errorf("first jar = %q", first.Jar)
	}
	if first.Cmdline != "java -Xmx2g -jar /opt/app/app-2.3.0.jar --spring.profiles.active=prod" {
		t.Errorf("first cmdline = %q", first.Cmdline)
	}
	if procs[1].PID != 23190 || procs[1].Service != "" || procs[1].LogPath != "/dev/null" {
		t.Errorf("second process = %+v", procs[1])
	}
}

func TestParseProbeOutputEmpty(t *testing.T) {
	for _, sample := range []string{"", "\n", "NOPROC=1\n", "PID=\n", "PID=notanumber\nCMD=java -jar a.jar\n", "motd\nCMD=java -jar a.jar\n"} {
		if procs := parseProbeOutput(sample); len(procs) != 0 {
			t.Errorf("sample %q produced %+v, want none", sample, procs)
		}
	}
}

func TestParseProbeOutputIgnoresStrayLines(t *testing.T) {
	procs := parseProbeOutput("motd banner\nPID=7\nCMD=java -jar a.jar\nmore noise\nUPTIME=5\n")
	if len(procs) != 1 || procs[0].PID != 7 || procs[0].Uptime != 5 {
		t.Fatalf("procs = %+v", procs)
	}
}

// A shared host runs java services that have nothing to do with the directory
// being deployed; those must never end up in the stop list.
func TestSplitProbedProcesses(t *testing.T) {
	jars := []model.DeployJar{{Name: "app-1.0.jar"}, {Name: "app-2.0.jar"}}
	procs := []probedProcess{
		{PID: 1, Jar: "/opt/app/app-1.0.jar"},
		{PID: 2, Jar: "app-2.0.jar"},
		{PID: 3, Jar: "/opt/somewhere/app-1.0.jar"},
		{PID: 4, Jar: "/srv/other/other-9.9.jar"},
		{PID: 5, Jar: ""},
	}
	ours, others := splitProbedProcesses(procs, "/opt/app", jars)
	if len(ours) != 3 {
		t.Fatalf("ours = %+v, want the three app processes", ours)
	}
	if others[0] != 4 || others[1] != 5 || len(others) != 2 {
		t.Errorf("others = %v, want [4 5]", others)
	}
}

func TestSplitProbedProcessesHandlesTrailingSlash(t *testing.T) {
	jars := []model.DeployJar{{Name: "app.jar"}}
	procs := []probedProcess{{PID: 1, Jar: "/opt/app/app.jar"}}
	ours, others := splitProbedProcesses(procs, "/opt/app/", jars)
	if len(ours) != 1 || len(others) != 0 {
		t.Errorf("ours = %+v, others = %v", ours, others)
	}
}

func TestRunningJarPreferenceOverDirectoryListing(t *testing.T) {
	jars := []model.DeployJar{{Name: "new.jar"}, {Name: "old.jar"}}
	// A running process identifies the real log file even when it is not the
	// newest jar in the directory.
	if got := defaultLogPath("/opt/app", "app-1.0.jar", jars); got != "/opt/app/app-1.0.log" {
		t.Errorf("with a running jar: %q", got)
	}
	if got := defaultLogPath("/opt/app/", "", jars); got != "/opt/app/new.log" {
		t.Errorf("without a running jar: %q", got)
	}
	if got := defaultLogPath("/opt/app", "/srv/deploy/deep/path/app-9.9.jar", nil); got != "/opt/app/app-9.9.log" {
		t.Errorf("running jar with a full path: %q", got)
	}
	if got := defaultLogPath("/opt/app", "", nil); got != "/opt/app/app.log" {
		t.Errorf("nothing to go on: %q", got)
	}
}

func TestJoinPIDsSkipsInvalid(t *testing.T) {
	if got := joinPIDs([]int{1, 0, 2, -3}); got != "1 2" {
		t.Errorf("joinPIDs = %q, want %q", got, "1 2")
	}
	if got := joinPIDs(nil); got != "" {
		t.Errorf("joinPIDs(nil) = %q, want empty", got)
	}
}
```

## 附录 C：`internal/model/model.go` —— 本功能的数据结构

```go
// ---------- jar deploy ----------

// DeployJar is one candidate package found in the session's working directory.
type DeployJar struct {
	Name    string `json:"name"`
	Path    string `json:"path"`
	Size    int64  `json:"size"`
	ModTime string `json:"modTime"`
}

// JarProbe is what the app learns about a directory before deploying.
//
// PIDs holds the java processes that belong to this directory - their jar lives
// here, or their jar name matches a package here. OtherPIDs holds the rest of
// the host's java processes, which a deploy must not touch: on a shared machine
// killing every java process would take unrelated services down with it.
type JarProbe struct {
	Dir        string      `json:"dir"`
	Jars       []DeployJar `json:"jars"`
	PIDs       []int       `json:"pids"`
	OtherPIDs  []int       `json:"otherPids"`
	RunningJar string      `json:"runningJar"`
	Cmdline    string      `json:"cmdline"`
	UptimeSec  int64       `json:"uptimeSec"`
	Service    string      `json:"service"`
	LogPath    string      `json:"logPath"`
}

// DeployRequest is a confirmed deploy: stop PIDs, then start Command detached
// from the SSH channel with its output redirected to LogPath.
type DeployRequest struct {
	SessionID string `json:"sessionID"`
	Dir       string `json:"dir"`
	Jar       string `json:"jar"`
	PIDs      []int  `json:"pids"`
	Command   string `json:"command"`
	LogPath   string `json:"logPath"`
}

// DeployResult reports the outcome of a deploy, including the tail of the log
// so a process that dies immediately after starting is visible.
type DeployResult struct {
	OK      bool   `json:"ok"`
	Message string `json:"message"`
	Log     string `json:"log"`
}
```

## 附录 D：`app.go` —— 暴露给前端的两个绑定

```go
// ProbeJar reports the jars in a directory together with every running
// `java -jar` process on the host, so the deploy dialog can show what exists
// before anything is stopped.
func (a *App) ProbeJar(sessionID, dir string) (model.JarProbe, error) {
	if err := a.ready(); err != nil {
		return model.JarProbe{}, err
	}
	return a.ssh.ProbeJar(sessionID, dir)
}

// DeployJar stops the given processes and starts the chosen jar.
func (a *App) DeployJar(req model.DeployRequest) (model.DeployResult, error) {
	if err := a.ready(); err != nil {
		return model.DeployResult{}, err
	}
	return a.ssh.DeployJar(req)
}
```

## 附录 E：`frontend/src/components/DeployJarDialog.vue` —— 部署弹窗

```vue
<script lang="ts" setup>
import { computed, onMounted, ref } from 'vue'
import { AlertTriangle, CheckCircle2, LoaderCircle, Package, RefreshCw, Rocket, XCircle } from 'lucide-vue-next'
import { model } from '../../wailsjs/go/models'
import { DeployJar, ProbeJar, SessionCwd } from '../../wailsjs/go/main/App'
import { errorText, formatSize, formatTime, remoteJoin } from '../lib/api'

const props = defineProps<{
  sessionId: string
  host?: string
  initialDir?: string
}>()

const emit = defineEmits<{ (e: 'close'): void }>()

const phase = ref<'loading' | 'ready' | 'deploying' | 'done'>('loading')
const error = ref('')
const probe = ref<model.JarProbe | null>(null)
const dir = ref(props.initialDir ?? '')
const selected = ref('')
const command = ref('')
const logPath = ref('')
const commandTouched = ref(false)
const logTouched = ref(false)
const result = ref<model.DeployResult | null>(null)
const runningName = ref('')

const jars = computed<model.DeployJar[]>(() => probe.value?.jars ?? [])
const pids = computed<number[]>(() => probe.value?.pids ?? [])
const otherPids = computed<number[]>(() => probe.value?.otherPids ?? [])
const busy = computed(() => phase.value === 'deploying')
const canDeploy = computed(() => phase.value === 'ready' && !!selected.value && command.value.trim().length > 0)

function basename(path: string): string {
  const at = path.lastIndexOf('/')
  return at >= 0 ? path.slice(at + 1) : path
}

function uptimeText(seconds: number): string {
  if (!seconds || seconds < 0) return '—'
  const days = Math.floor(seconds / 86400)
  if (days >= 1) return `${days} 天 ${Math.floor((seconds % 86400) / 3600)} 小时`
  const hours = Math.floor(seconds / 3600)
  if (hours >= 1) return `${hours} 小时 ${Math.floor((seconds % 3600) / 60)} 分`
  const minutes = Math.floor(seconds / 60)
  return minutes >= 1 ? `${minutes} 分钟` : `${seconds} 秒`
}

/** The start command for a jar, keeping the style of the running process. */
function commandFor(jar: string): string {
  const base = (probe.value?.cmdline ?? '').trim()
  if (!base) return `java -jar ${jar}`
  // Swapping the jar name in place preserves absolute paths, -cp layouts and
  // any other flag the service was started with.
  if (runningName.value && base.includes(runningName.value)) {
    return base.split(runningName.value).join(jar)
  }
  const parts = base.split(/\s+/)
  const at = parts.indexOf('-jar')
  if (at >= 0 && at + 1 < parts.length) {
    parts[at + 1] = parts[at + 1].includes('/') ? remoteJoin(dir.value, jar) : jar
    return parts.join(' ')
  }
  return `java -jar ${jar}`
}

function autoLogPath(jar: string): string {
  const current = probe.value?.logPath ?? ''
  // A running process knows its own stdout; only guess when nothing runs.
  if (current && pids.value.length) return current
  return remoteJoin(dir.value, `${jar.replace(/\.jar$/i, '')}.log`)
}

function syncAuto() {
  if (!commandTouched.value) command.value = commandFor(selected.value)
  if (!logTouched.value) logPath.value = autoLogPath(selected.value)
}

function pick(jar: string) {
  selected.value = jar
  syncAuto()
}

async function load(target?: string) {
  phase.value = 'loading'
  error.value = ''
  result.value = null
  try {
    let base = (target ?? dir.value).trim()
    if (!base) base = ((await SessionCwd(props.sessionId)) || '').trim()
    if (!base) throw new Error('无法确定终端当前目录，请先在终端里 cd 到项目目录')
    const next = await ProbeJar(props.sessionId, base)
    probe.value = next
    dir.value = next.dir || base
    runningName.value = basename(next.runningJar ?? '')

    const fresh = next.jars.find((jar) => jar.name !== runningName.value)
    selected.value = (fresh ?? next.jars[0])?.name ?? ''
    commandTouched.value = false
    logTouched.value = false
    syncAuto()
    phase.value = 'ready'
  } catch (e) {
    error.value = errorText(e)
    phase.value = 'ready'
  }
}

async function deploy() {
  if (!canDeploy.value) return
  phase.value = 'deploying'
  error.value = ''
  try {
    const res = await DeployJar(
      new model.DeployRequest({
        sessionID: props.sessionId,
        dir: dir.value,
        jar: selected.value,
        pids: pids.value,
        command: command.value,
        logPath: logPath.value,
      }),
    )
    result.value = res
    phase.value = 'done'
  } catch (e) {
    error.value = errorText(e)
    phase.value = 'ready'
  }
}

onMounted(() => void load())
</script>

<template>
  <div class="deploy-backdrop" @mousedown.self="!busy && emit('close')">
    <section class="deploy-dialog" role="dialog" aria-modal="true" aria-labelledby="deploy-title">
      <header class="deploy-head">
        <span class="deploy-icon" aria-hidden="true"><Package :size="19" /></span>
        <div class="deploy-heading">
          <h2 id="deploy-title">部署 Jar</h2>
          <p>{{ host || '当前会话' }} · {{ dir || '读取中…' }}</p>
        </div>
        <button class="deploy-close" title="关闭" aria-label="关闭" :disabled="busy" @click="emit('close')">✕</button>
      </header>

      <div class="deploy-body">
        <div v-if="phase === 'loading'" class="deploy-loading">
          <LoaderCircle :size="18" class="spin" />
          <span>正在读取目录与进程…</span>
        </div>

        <template v-else>
          <div class="deploy-dir">
            <label for="deploy-dir">项目目录</label>
            <input id="deploy-dir" v-model="dir" :disabled="busy" spellcheck="false" @keydown.enter.prevent="load()" />
            <button class="btn ghost sm" :disabled="busy" title="重新读取" @click="load()">
              <RefreshCw :size="13" /> 刷新
            </button>
          </div>

          <p v-if="error" class="deploy-error" role="alert">{{ error }}</p>

          <div v-if="!jars.length && !error" class="deploy-empty">
            该目录下没有 .jar 文件。先在终端里 <code>cd</code> 到项目目录，或直接把包上传到这里。
          </div>

          <template v-else-if="jars.length">
            <div class="deploy-section-title">选择要部署的包</div>
            <div class="deploy-jars" role="radiogroup" aria-label="选择要部署的包">
              <button
                v-for="jar in jars"
                :key="jar.name"
                type="button"
                role="radio"
                :aria-checked="selected === jar.name"
                :class="['deploy-jar', { on: selected === jar.name }]"
                :disabled="busy"
                @click="pick(jar.name)"
              >
                <span class="deploy-radio" aria-hidden="true"></span>
                <span class="deploy-jar-name" :title="jar.path">{{ jar.name }}</span>
                <span v-if="jar.name === runningName" class="deploy-tag running">运行中</span>
                <span class="deploy-jar-meta">{{ formatSize(jar.size) }}</span>
                <span class="deploy-jar-time">{{ formatTime(jar.modTime) }}</span>
              </button>
            </div>

            <div class="deploy-section-title">运行中的进程</div>
            <div v-if="pids.length" class="deploy-proc">
              <div class="deploy-proc-line">
                <span class="deploy-dot on" aria-hidden="true"></span>
                <strong>{{ pids.length }} 个 java 进程</strong>
                <span class="deploy-proc-meta">PID {{ pids.join(', ') }}</span>
                <span v-if="probe?.uptimeSec" class="deploy-proc-meta">已运行 {{ uptimeText(probe.uptimeSec) }}</span>
              </div>
              <code class="deploy-cmdline">{{ probe?.cmdline || '—' }}</code>
              <p v-if="probe?.service" class="deploy-warn">
                <AlertTriangle :size="13" />
                该进程由 <strong>{{ probe.service }}</strong> 托管。用本功能停止后，systemd 可能自动把它拉起来；
                这类服务更推荐 <code>systemctl restart {{ probe.service }}</code>。
              </p>
            </div>
            <div v-else class="deploy-proc">
              <div class="deploy-proc-line">
                <span class="deploy-dot" aria-hidden="true"></span>
                <strong>没有正在运行的 java 进程</strong>
              </div>
              <p class="deploy-hint">将直接启动选中的包。</p>
            </div>
            <p v-if="otherPids.length" class="deploy-hint">
              这台机器上另有 {{ otherPids.length }} 个 java 进程（PID {{ otherPids.join(', ') }}）不属于本目录，不会被停止。
            </p>

            <div class="deploy-field">
              <label for="deploy-command">启动命令</label>
              <input
                id="deploy-command"
                v-model="command"
                :disabled="busy"
                spellcheck="false"
                @input="commandTouched = true"
              />
              <p class="deploy-hint">从当前进程的命令行继承参数，只替换 jar 名称；可以手动改。</p>
            </div>

            <div class="deploy-field">
              <label for="deploy-log">日志文件</label>
              <input
                id="deploy-log"
                v-model="logPath"
                :disabled="busy"
                spellcheck="false"
                @input="logTouched = true"
              />
            </div>

            <div v-if="pids.length" class="deploy-notice warn">
              <AlertTriangle :size="14" />
              <span>继续将先向 {{ pids.length }} 个进程发送 SIGTERM，等待最多 20 秒后强制结束，再启动新进程。</span>
            </div>

            <div v-if="result" :class="['deploy-notice', result.ok ? 'ok' : 'bad']">
              <CheckCircle2 v-if="result.ok" :size="14" />
              <XCircle v-else :size="14" />
              <span>{{ result.message }}</span>
            </div>

            <pre v-if="result?.log" class="deploy-log">{{ result.log }}</pre>
          </template>
        </template>
      </div>

      <footer class="deploy-foot">
        <button class="btn ghost" :disabled="busy" @click="emit('close')">
          {{ phase === 'done' ? '关闭' : '取消' }}
        </button>
        <span class="deploy-spacer"></span>
        <button
          v-if="phase !== 'done'"
          class="btn primary"
          :class="{ danger: pids.length > 0 }"
          :disabled="!canDeploy"
          @click="deploy"
        >
          <LoaderCircle v-if="busy" :size="14" class="spin" />
          <Rocket v-else :size="14" />
          {{ busy ? '部署中…' : pids.length ? '停止并部署' : '启动' }}
        </button>
      </footer>
    </section>
  </div>
</template>

<style scoped>
.deploy-backdrop {
  position: fixed;
  inset: 0;
  z-index: 115;
  display: grid;
  place-items: center;
  padding: 24px;
  background: var(--modal-overlay);
}

.deploy-dialog {
  width: min(640px, calc(100vw - 48px));
  max-height: calc(100vh - 48px);
  display: flex;
  flex-direction: column;
  overflow: hidden;
  color: var(--text);
  background: var(--panel);
  border: 1px solid var(--border-strong);
  border-radius: var(--radius-lg);
  box-shadow: var(--shadow-popover);
}

.deploy-head {
  display: flex;
  align-items: center;
  gap: 11px;
  padding: 14px 16px;
  border-bottom: 1px solid var(--border);
}

.deploy-icon {
  width: 34px;
  height: 34px;
  flex: 0 0 34px;
  display: grid;
  place-items: center;
  color: var(--accent);
  background: var(--accent-soft);
  border-radius: var(--radius-md);
}

.deploy-heading {
  min-width: 0;
  flex: 1;
}

.deploy-heading h2 {
  margin: 0;
  font-size: 14px;
  font-weight: 650;
}

.deploy-heading p {
  margin: 3px 0 0;
  overflow: hidden;
  color: var(--muted);
  font-size: 11.5px;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.deploy-close {
  width: 28px;
  height: 28px;
  color: var(--muted);
  background: transparent;
  border: 1px solid transparent;
  border-radius: var(--radius-sm);
  cursor: pointer;
}

.deploy-close:hover:not(:disabled) {
  color: var(--text);
  background: var(--surface-hover);
  border-color: var(--border);
}

.deploy-body {
  min-height: 0;
  display: flex;
  flex-direction: column;
  gap: 11px;
  padding: 14px 16px;
  overflow-y: auto;
}

.deploy-loading {
  display: flex;
  align-items: center;
  gap: 9px;
  padding: 22px 4px;
  color: var(--muted);
  font-size: 12.5px;
}

.deploy-dir {
  display: grid;
  grid-template-columns: auto 1fr auto;
  align-items: center;
  gap: 8px;
}

.deploy-dir label {
  color: var(--muted-strong);
  font-size: 11.5px;
}

.deploy-dir input,
.deploy-field input {
  width: 100%;
  height: 32px;
  box-sizing: border-box;
  padding: 0 9px;
  color: var(--text);
  background: var(--input);
  border: 1px solid var(--border);
  border-radius: var(--radius-md);
  outline: none;
  font: 12px ui-monospace, SFMono-Regular, Menlo, Consolas, monospace;
}

.deploy-dir input:focus,
.deploy-field input:focus {
  border-color: var(--accent);
  box-shadow: 0 0 0 3px var(--accent-soft);
}

.deploy-section-title {
  margin-top: 2px;
  color: var(--muted-strong);
  font-size: 11px;
  font-weight: 600;
  letter-spacing: 0.04em;
  text-transform: uppercase;
}

.deploy-jars {
  max-height: 210px;
  display: flex;
  flex-direction: column;
  gap: 4px;
  overflow-y: auto;
}

.deploy-jar {
  display: grid;
  grid-template-columns: 14px minmax(0, 1fr) auto auto;
  align-items: center;
  gap: 8px;
  padding: 7px 10px;
  color: var(--text);
  text-align: left;
  background: var(--panel-2);
  border: 1px solid var(--border);
  border-radius: var(--radius-md);
  cursor: pointer;
}

.deploy-jar:hover:not(:disabled) {
  border-color: var(--border-strong);
}

.deploy-jar.on {
  background: var(--accent-soft);
  border-color: var(--accent);
}

.deploy-radio {
  width: 11px;
  height: 11px;
  border: 1.5px solid var(--border-strong);
  border-radius: 50%;
}

.deploy-jar.on .deploy-radio {
  background: var(--accent);
  border-color: var(--accent);
  box-shadow: inset 0 0 0 2px var(--panel);
}

.deploy-jar-name {
  overflow: hidden;
  font: 12.5px ui-monospace, SFMono-Regular, Menlo, Consolas, monospace;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.deploy-tag.running {
  padding: 1px 6px;
  color: var(--ok);
  background: var(--success-bg);
  border: 1px solid var(--success-border);
  border-radius: 999px;
  font-size: 10.5px;
}

.deploy-jar-meta,
.deploy-jar-time {
  color: var(--muted);
  font-size: 11px;
  font-variant-numeric: tabular-nums;
  white-space: nowrap;
}

.deploy-proc {
  display: flex;
  flex-direction: column;
  gap: 6px;
  padding: 9px 10px;
  background: var(--panel-2);
  border: 1px solid var(--border);
  border-radius: var(--radius-md);
}

.deploy-proc-line {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 7px;
  font-size: 12px;
}

.deploy-proc-meta {
  color: var(--muted);
  font-size: 11px;
  font-variant-numeric: tabular-nums;
}

.deploy-dot {
  width: 7px;
  height: 7px;
  flex: 0 0 7px;
  background: var(--muted);
  border-radius: 50%;
}

.deploy-dot.on {
  background: var(--ok);
  box-shadow: 0 0 0 3px var(--success-bg);
}

.deploy-cmdline {
  display: block;
  padding: 6px 8px;
  overflow-x: auto;
  color: var(--muted-strong);
  background: var(--input);
  border-radius: var(--radius-sm);
  font: 11px ui-monospace, SFMono-Regular, Menlo, Consolas, monospace;
  white-space: pre;
}

.deploy-field {
  display: grid;
  gap: 5px;
}

.deploy-field label {
  color: var(--muted-strong);
  font-size: 11.5px;
}

.deploy-hint {
  margin: 0;
  color: var(--muted);
  font-size: 11px;
  line-height: 1.45;
}

.deploy-warn {
  display: flex;
  align-items: flex-start;
  gap: 6px;
  margin: 0;
  padding: 7px 8px;
  color: var(--warning-text);
  background: var(--warning-bg);
  border: 1px solid var(--warning-border);
  border-radius: var(--radius-sm);
  font-size: 11px;
  line-height: 1.5;
}

.deploy-notice {
  display: flex;
  align-items: flex-start;
  gap: 7px;
  padding: 8px 9px;
  border-radius: var(--radius-md);
  font-size: 11.5px;
  line-height: 1.5;
}

.deploy-notice.warn {
  color: var(--warning-text);
  background: var(--warning-bg);
  border: 1px solid var(--warning-border);
}

.deploy-notice.ok {
  color: var(--success-text);
  background: var(--success-bg);
  border: 1px solid var(--success-border);
}

.deploy-notice.bad {
  color: var(--danger-text);
  background: var(--danger-bg);
  border: 1px solid var(--danger-border);
}

.deploy-log {
  max-height: 190px;
  margin: 0;
  padding: 8px 9px;
  overflow: auto;
  color: var(--muted-strong);
  background: var(--input);
  border: 1px solid var(--border);
  border-radius: var(--radius-md);
  font: 11px/1.5 ui-monospace, SFMono-Regular, Menlo, Consolas, monospace;
  white-space: pre-wrap;
}

.deploy-empty {
  padding: 16px 12px;
  color: var(--muted);
  background: var(--panel-2);
  border: 1px dashed var(--border-strong);
  border-radius: var(--radius-md);
  font-size: 12px;
  line-height: 1.6;
}

.deploy-empty code {
  font-family: ui-monospace, SFMono-Regular, Menlo, Consolas, monospace;
}

.deploy-error {
  margin: 0;
  color: var(--danger);
  font-size: 11.5px;
}

.deploy-foot {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 10px 16px;
  background: var(--panel-2);
  border-top: 1px solid var(--border);
}

.deploy-spacer {
  flex: 1;
}

.spin {
  animation: deploy-spin 0.9s linear infinite;
}

@keyframes deploy-spin {
  to {
    transform: rotate(360deg);
  }
}

@media (max-width: 560px) {
  .deploy-backdrop {
    padding: 12px;
  }

  .deploy-dialog {
    width: calc(100vw - 24px);
  }

  .deploy-jar {
    grid-template-columns: 14px minmax(0, 1fr) auto;
  }

  .deploy-jar-time {
    display: none;
  }
}
</style>
```

## 附录 F：`internal/sshx/deploy_docker_test.go` 的调用方式（默认跳过，见第六节）

```text
在容器里交叉编译一个假 java 二进制、造 3 个 jar、起一个进程，
然后跑真实的 probeScript 和 deployScript，断言：
  1. 探测能找到运行中的进程并报出正确的 jar
  2. 部署脚本报 STOPPED=1 且 ALIVE=1
  3. 部署后主机上只剩新 jar 对应的那 1 个 java 进程
```

