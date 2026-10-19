# 提示词：调整 HexShell 的「快捷命令」体系

> **用法**：整份文件粘给 GPT。**你唯一需要改的是第八节「★ 调整目标」**。
> 其余部分不要删 —— 第五节是我读代码确认过的约束，第六节是我确认过的三个真问题。删了 GPT 就会给出会改坏已有数据的方案。

---

## 一、你的角色

你是一位资深的 Go + Wails v2 + Vue 3 (TypeScript) 全栈工程师，同时熟悉 POSIX shell 和终端模拟器的输入通道语义。

下面是一个**已经在线上跑、有用户数据**的功能。请按我的要求调整它。

不要重写整个功能，不要引入新框架/新依赖，不要建议换技术栈。不确定的地方问，不要猜。

## 二、项目背景

HexShell 是一个 macOS 上的 SSH / SFTP 客户端：

- 后端：Go + Wails v2。Go 的方法挂在 `App` 上，Wails 自动生成 `frontend/wailsjs/go/main/App.ts` 给前端调用
- 前端：Vue 3 `<script setup>` + TypeScript，**没有 UI 组件库，也没有测试框架**（`package.json` 里只有 `dev` / `build` / `preview`）
- 用户数据存在 `~/Library/Application Support/hexshell/*.json`，**是真实用户的文件，升级时必须向后兼容**
- 远端是 Linux

## 三、这个功能是什么

「快捷命令」= 用户预先存一条命令模板，点一下就发送到当前终端执行。

**完整链路：**

1. 工具栏「⚡」打开快捷菜单（`App.vue` 的 `quickMenuOpen`），菜单项来自 `QuickCmds()`
2. 点击一条命令 → `runQuickCmd(cmd)`
   - 如果 `cmd.params.length > 0` → 打开 `ParamDialog` 收集参数
   - 否则 → **直接** `executeInPane(cmd.content)`
3. `ParamDialog` 提交 → `submitParams(values)`
   - `applyParams(cmd.content, values)` 做文本替换
   - `executeInPane(text)` 发送
   - 逐个 `RememberQuickParam(cmd.id, key, value)`（失败被吞掉，不影响执行）
4. `executeInPane` → `TerminalPane.execute(text)` → 归一化换行 → `send()` 写入 xterm 的输入通道

**参数机制：**

- 语法是 `{{参数名}}`，写在命令内容里
- `SaveQuickCmd` 保存时由**后端**调 `extractParams(content)` 重算 `Params` 字段并写回。前端故意传 `params: []`
- 参数名按出现顺序去重，重复的名字只提示一次、替换时全部替换
- 每个参数的"历史值"存在 `QuickCmd.ParamHistory` 里，`ParamDialog` 用 `<datalist>` 下拉

**存储：** `internal/store` 的 `ListQuickCmds` / `UpsertQuickCmd` / `DeleteQuickCmd` / `RememberParam`，文件结构是 `{version: 1, items: [...]}`。

## 四、数据契约

```go
type QuickCmd struct {
    ID           string              `json:"id"`
    Name         string              `json:"name"`
    Content      string              `json:"content"`      // 命令模板，含 {{参数}}
    Note         string              `json:"note"`
    Params       []string            `json:"params"`       // 派生字段，保存时后端重算
    ParamHistory map[string][]string `json:"paramHistory"` // 参数名 → 历史值（≤20，新的在前）
    UpdatedAt    string              `json:"updatedAt"`    // 由 store 写入
}
```

前端对应的三个函数（**注意它们在缩放同一件事，但不完全一致，见第六节**）：

```ts
// frontend/src/lib/api.ts —— 执行时真正用的替换
export function applyParams(content: string, values: Record<string, string>): string {
  return content.replace(/\{\{\s*([^}]+?)\s*\}\}/g, (whole, name: string) => {
    const value = values[name.trim()]
    return value === undefined || value === '' ? whole : value
  })
}
```

```go
// app.go —— 参数的权威来源
func extractParams(content string) []string   // 按 `{{`…`}}` 切，TrimSpace，去重，保序
```

## 五、硬约束（违反任何一条都算错）

### 执行通道

1. **快捷命令是把按键注入终端输入通道，不是通过独立通道执行。**
   因此它**拿不到退出码、拿不到输出、命令会进 shell 历史**。任何"根据执行结果做判断"的需求，靠这个机制都做不到 —— 那种需求要做成后端绑定 + 独立对话框（参考已有的 `DeployJarDialog.vue`）。

2. **必须走 `TerminalPane.execute()`，不能改成 bracketed paste。**
   `execute()` 会把 `\r\n?` 归一成 `\n`、把 `\n` 换成 `\r`、去掉末尾多余的 `\r`、最后补一个 `\r`。代码注释里已经写明：bracketed paste 模式下 shell **故意不执行**粘贴进来的换行，工具栏命令会"看起来没反应"。不要推翻这个决定。

3. **多行内容是逐行敲进去的，不是原子的。**
   内容 `a\nb\nc` 会变成三次独立的回车。第二行失败第三行照跑。任何"整块一起发"的方案都要先想清楚这点。

### 参数

4. **参数替换是纯文本拼接，不做任何 shell 转义。**
   用户靠自己在模板里写引号（`"{{目录}}"`）。**已保存的命令全部依赖这个行为** —— 自动加转义会静默改坏每一个已有命令。要加转义只能是显式开关、或新的语法，且必须默认关闭。

5. **`extractParams`（Go）是参数的唯一权威来源。** 保存时后端重算，前端 `QuickCmdDialog.submit()` 故意传 `params: []`。不要把这个推导搬到前端去。

6. **`{{name}}` 目前没有转义机制** —— 见第六节 B。如果你要引入转义，必须同时考虑已有命令里合法的 `{{`。

7. **`ParamDialog` 拒绝空值** → 现在**没有可选参数、没有默认值**。要加必须同时改它的校验逻辑和提交契约。

### 存储

8. **`quickcmds.json` 是用户文件。** 加字段可以（Go 零值兜底、`version` 字段已在），但**不要改变已有字段的含义**，尤其是 `params`（派生字段、保存时重算）。

9. **`RememberParam` 的既有语义不要轻易改**：值为空直接返回 `nil`；同一个值先去重；历史最多保留 20 条、新的在前；命令不存在返回 `ErrNotFound`。

10. **前端 `RememberQuickParam` 的错误是故意吞掉的** —— 参数历史是便利功能，存不下不该让命令执行失败。不要"顺手"把它改成会报错。

### 前端

11. **只能用现有设计 token**：`--panel` `--panel-2` `--input` `--code-bg` `--accent` `--accent-soft` `--warning*` `--success*` `--danger*` `--muted` `--muted-strong` `--border` `--border-strong` `--radius-*` `--ui-font` `--modal-overlay` `--shadow-popover`。
    不要硬编码颜色，必须同时适配深色和浅色主题（`:root[data-theme='light']`）。

12. **Vue 模板里不要直接写 `{{...}}` 字面量** —— 会被当成真插值。现有代码用 `const paramSyntax = '{{参数名}}'` 常量绕过（见 `QuickCmdDialog.vue`）。你要加任何展示 `{{}}` 的地方都得照做。

### 不要提的建议

13. 不要把快捷命令扩展成会弹原生 UI 的东西（读远端目录、选远端文件、弹进度条）。它就是个文本注入器。需要 UI 的场景另做对话框 + 后端绑定。
14. 不要建议加 UI 组件库、状态管理库、测试框架或任何新依赖。

## 六、我确认过的三个真问题（可以直接拿去当调整目标）

这三条我逐行读过代码，不是猜的。

### A. 参数名带空格时，预览是错的

`{{ 路径 }}`（大括号内侧带空格）这一种写法，三处实现不一致：

| 位置 | 行为 |
|---|---|
| Go `extractParams` | `TrimSpace` → 参数名 `路径`。**且 `app_test.go` 里有 `"spaced {{ name }}"` → `["name"]` 的用例，说明这是有意支持的** |
| `applyParams`（执行时） | 正则 `/\{\{\s*([^}]+?)\s*\}\}/g` 容忍空格 → **替换成功** |
| `ParamDialog` 预览 | `out.split(\`{{${name}}}\`)` **精确匹配** → 匹配不到 `{{ 路径 }}` → **永远不替换** |

后果：用户在预览里看到参数没被填进去（显示成 `{{ 路径 }}`），但点执行后结果是**对的**。预览在骗人。

同一个概念现在有三套语义。修的时候要决定**统一到哪一套**，而不是再补第四套。

### B. 没有任何办法转义 `{{`

`docker ps --format '{{.Names}}'` 这种命令：

1. `extractParams` 会解析出一个名叫 `.Names` 的参数
2. `ParamDialog` 弹出来要求你填 `.Names`
3. 填了 → 命令变成 `--format '.Names'`（输出错的）
4. 不填 → 被"参数不能为空"拦住，走不下去

**也就是说这类命令（Docker `--format`、Helm 模板、Go 模板、`jq` 里的 `{{`）根本没法作为快捷命令保存并使用。** 现在只能绕：把命令写到远端脚本里再调用。

### C. 没有参数的命令一键直接执行，没有确认

`runQuickCmd` 里 `params.length === 0` 就直接 `executeInPane`。点错一下 `rm -rf` 之类就走掉了，而且**终端里立刻就发出去了**，没有撤销机会。

（这条是设计取舍，不一定算 bug —— 你判断。）

**另外两条我自己不确定、留给你判断的：**

- `ListQuickCmds` 按 `UpdatedAt` 倒序。**编辑一条老命令会把它顶到菜单最前面。** 用户可能预期菜单顺序是稳定/可自定义的。
- `QuickCmdDialog` 里「后端检测到的参数」显示的是**上次保存时**的值，不是当前 textarea 里正在编辑的内容（文案已经说明了"保存后由后端解析"，但编辑过程中看到旧值仍然容易误解）。

## 七、验证方式

```bash
export PATH="$HOME/.local/share/go127/bin:$HOME/.local/share/node24/bin:$HOME/go/bin:$PATH"
cd ~/Downloads/deepseek_workspace/hexshell

go build ./... && go vet ./... && go test ./... -count=1
( cd frontend && npm run build )     # vue-tsc --noEmit + vite build，这是前端唯一的自动检查
./build.sh build
```

**现有测试覆盖（改到就要同步改）：**

- `app_test.go` → `TestExtractParams`：表格用例含 `tail -f {{path}}`、`ssh {{user}}@{{host}} -p {{port}}`、`echo {{a}} {{a}} {{b}}`（去重）、`no params here`、`broken {{name`（不闭合）、`spaced {{ name }}`
- `internal/store/store_test.go` → `TestHistoryAndQuickCommands`：upsert / list / remember / delete

**没有被覆盖的地方（所以第六节 A 才会存在）：**

- `applyParams`、`ParamDialog.preview` 都在前端，**前端零测试**
- 如果你要修 A，请把"参数解析 + 替换"收敛成**一份实现**，并且能进 Go 单测（把语义搬到后端，或在前端抽成纯函数再加测试框架 —— 二选一，说明你选哪个和为什么）

## 八、★ 调整目标

**【在这里写你想改什么】** —— 也可以直接换成下面任意一条例子：

- 修掉第六节 A（三套语义不一致），统一成一套，并补上测试。
- 修掉第六节 B —— 给 `{{` 加一个转义机制，要求：已有命令的解析结果**完全不变**，新的转义语法要能和参数共存。
- 加"可选参数"和"默认值"（现在 `ParamDialog` 强制非空），要考虑老命令不受影响。
- 加"执行前确认"（针对没有参数的命令，或针对所有命令，做成可配置）。
- 让模板支持多行 + 原子发送（先想清楚 bracketing 和 shell 的问题，第二节第 3 条）。
- 帮我 review 一遍，找我没发现的问题。

## 九、输出要求

1. **先给一段「我看懂了什么」的确认**，并明确指出：你认为我列的约束/判断里有哪一条是错的、多余的、或者有更好做法。
   特别是第六节 A/B/C —— 如果你认为其中某一条根本不是问题，**直接说**并给理由，不要为了配合我而绕过去。
2. 再给改动。每个改动按这个格式：
   - 文件路径
   - **完整、可直接替换的代码**（不要给带 `...` 省略的伪代码）
   - 为什么这么改
3. **向后兼容必须显式论证。** 只要改动会碰到 `quickcmds.json` 的读或写，就说明：老文件读进来会怎样、老命令的参数解析结果会不会变。
4. **不要输出无关的重构。** 只动与调整目标相关的代码。
5. 如果一次改动同时动了 Go 和 TypeScript 两侧对 `{{}}` 的处理，**把两侧的语义并排列出来**，逐条说明是否一致；有不一致的地方要标出来。
6. 不确定的地方明确标「**不确定**」，不要编。宁可说"这个纸面上没法确定，需要实测"。
7. 指出哪个现有测试要跟着改，以及要新增哪些用例。

---

## 附录 A：`internal/model/model.go` —— `QuickCmd` 数据结构

```go
// ---------- command history and quick commands ----------

// HistoryEntry is one command the user ran in a session.
type HistoryEntry struct {
	ID      string `json:"id"`
	AssetID string `json:"assetID"`
	Command string `json:"command"`
	At      string `json:"at"`
}

// QuickCmd is a saved snippet. Params are the placeholders found in Content;
// ParamHistory stores previously used values per placeholder.
type QuickCmd struct {
	ID           string              `json:"id"`
	Name         string              `json:"name"`
	Content      string              `json:"content"`
	Note         string              `json:"note"`
	Params       []string            `json:"params"`
	ParamHistory map[string][]string `json:"paramHistory"`
	UpdatedAt    string              `json:"updatedAt"`
}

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

## 附录 B：`app.go` —— 快捷命令的绑定 + `extractParams`（参数的权威来源）

```go
// ---------- command history and quick commands ----------

// History lists recorded commands.
func (a *App) History(assetID, filter string, limit int) ([]model.HistoryEntry, error) {
	if err := a.ready(); err != nil {
		return nil, err
	}
	return a.store.ListHistory(assetID, filter, limit)
}

// RecordHistory stores one executed command.
func (a *App) RecordHistory(assetID, command string) error {
	if err := a.ready(); err != nil {
		return err
	}
	command = strings.TrimSpace(command)
	if command == "" || strings.HasPrefix(command, " ") {
		return nil // leading space means "do not record", as in most shells
	}
	return a.store.AppendHistory(assetID, command)
}

// ClearHistory removes recorded commands, optionally for one asset.
func (a *App) ClearHistory(assetID string) error {
	if err := a.ready(); err != nil {
		return err
	}
	return a.store.ClearHistory(assetID)
}

// QuickCmds lists saved snippets.
func (a *App) QuickCmds() ([]model.QuickCmd, error) {
	if err := a.ready(); err != nil {
		return nil, err
	}
	return a.store.ListQuickCmds()
}

// SaveQuickCmd creates or updates a snippet. Parameters are derived from the
// {{name}} placeholders in the content.
func (a *App) SaveQuickCmd(cmd model.QuickCmd) (model.QuickCmd, error) {
	if err := a.ready(); err != nil {
		return model.QuickCmd{}, err
	}
	if strings.TrimSpace(cmd.Content) == "" {
		return model.QuickCmd{}, errors.New("命令内容不能为空")
	}
	cmd.Params = extractParams(cmd.Content)
	return a.store.UpsertQuickCmd(cmd)
}

// DeleteQuickCmd removes a snippet.
func (a *App) DeleteQuickCmd(id string) error {
	if err := a.ready(); err != nil {
		return err
	}
	return a.store.DeleteQuickCmd(id)
}

// RememberQuickParam stores a previously used parameter value.
func (a *App) RememberQuickParam(cmdID, param, value string) error {
	if err := a.ready(); err != nil {
		return err
	}
	return a.store.RememberParam(cmdID, param, value)
}

// extractParams finds {{name}} placeholders in order, without duplicates.
func extractParams(content string) []string {
	var out []string
	seen := map[string]bool{}
	for {
		start := strings.Index(content, "{{")
		if start < 0 {
			break
		}
		end := strings.Index(content[start:], "}}")
		if end < 0 {
			break
		}
		name := strings.TrimSpace(content[start+2 : start+end])
		content = content[start+end+2:]
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		out = append(out, name)
	}
	return out
}
```

## 附录 C：`internal/store/store.go` —— 持久化（注意 `RememberParam` 的既有语义）

```go
// ---------- quick commands ----------

type quickDoc struct {
	Version int              `json:"version"`
	Items   []model.QuickCmd `json:"items"`
}

// ListQuickCmds returns saved snippets, newest first.
func (s *Store) ListQuickCmds() ([]model.QuickCmd, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	doc := quickDoc{Version: 1}
	if err := s.read("quickcmds", &doc); err != nil {
		return nil, err
	}
	items := doc.Items
	if items == nil {
		items = []model.QuickCmd{}
	}
	sort.SliceStable(items, func(i, j int) bool { return items[i].UpdatedAt > items[j].UpdatedAt })
	return items, nil
}

// UpsertQuickCmd inserts or replaces a snippet.
func (s *Store) UpsertQuickCmd(cmd model.QuickCmd) (model.QuickCmd, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	doc := quickDoc{Version: 1}
	if err := s.read("quickcmds", &doc); err != nil {
		return model.QuickCmd{}, err
	}
	if cmd.ID == "" {
		id, err := newID()
		if err != nil {
			return model.QuickCmd{}, err
		}
		cmd.ID = id
	}
	cmd.UpdatedAt = now()
	found := false
	for i := range doc.Items {
		if doc.Items[i].ID == cmd.ID {
			doc.Items[i] = cmd
			found = true
			break
		}
	}
	if !found {
		doc.Items = append(doc.Items, cmd)
	}
	if err := s.write("quickcmds", doc); err != nil {
		return model.QuickCmd{}, err
	}
	return cmd, nil
}

// DeleteQuickCmd removes a snippet.
func (s *Store) DeleteQuickCmd(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	doc := quickDoc{Version: 1}
	if err := s.read("quickcmds", &doc); err != nil {
		return err
	}
	kept := make([]model.QuickCmd, 0, len(doc.Items))
	for _, c := range doc.Items {
		if c.ID != id {
			kept = append(kept, c)
		}
	}
	doc.Items = kept
	return s.write("quickcmds", doc)
}

// RememberParam values are appended to a snippet's per-parameter history.
func (s *Store) RememberParam(cmdID, param, value string) error {
	if value == "" {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	doc := quickDoc{Version: 1}
	if err := s.read("quickcmds", &doc); err != nil {
		return err
	}
	for i := range doc.Items {
		if doc.Items[i].ID != cmdID {
			continue
		}
		if doc.Items[i].ParamHistory == nil {
			doc.Items[i].ParamHistory = map[string][]string{}
		}
		existing := doc.Items[i].ParamHistory[param]
		for _, v := range existing {
			if v == value {
				return nil
			}
		}
		existing = append([]string{value}, existing...)
		if len(existing) > 20 {
			existing = existing[:20]
		}
		doc.Items[i].ParamHistory[param] = existing
		return s.write("quickcmds", doc)
	}
	return ErrNotFound
}
```

## 附录 D：`frontend/src/lib/api.ts` —— `applyParams`（执行时真正用的替换）

```ts
export function applyParams(content: string, values: Record<string, string>): string {
  return content.replace(/\{\{\s*([^}]+?)\s*\}\}/g, (whole, name: string) => {
    const value = values[name.trim()]
    return value === undefined || value === '' ? whole : value
  })
}

/** Best-effort path join for remote (POSIX) paths. */
```

## 附录 E：`frontend/src/App.vue` —— 菜单点击到发送的整条链路

```ts
async function runQuickCmd(cmd: model.QuickCmd) {
  quickMenuOpen.value = false
  const pane = focusedPane.value
  if (!pane) {
    toast('error', '请先打开一个会话')
    return
  }
  if ((cmd.params ?? []).length > 0) {
    paramCmd.value = cmd
    return
  }
  if (executeInPane(cmd.content)) {
    toast('info', `已发送快捷命令：${cmd.name || cmd.content.split('\n')[0]}`)
  }
}

function sendToPane(text: string) {
  const api = paneApi()
  if (!api) {
    toast('error', '当前终端尚未就绪')
    return false
  }
  api.write(text)
  return true
}

function executeInPane(text: string) {
  const api = paneApi()
  if (!api) {
    toast('error', '当前终端尚未就绪')
    return false
  }
  api.execute(text)
  return true
}

async function submitParams(values: Record<string, string>) {
  const cmd = paramCmd.value
  paramCmd.value = null
  if (!cmd) return
  const text = applyParams(cmd.content, values)
  if (!executeInPane(text)) return
  toast('info', `已发送快捷命令：${cmd.name || text.split('\n')[0]}`)
  for (const [key, value] of Object.entries(values)) {
    try {
      await RememberQuickParam(cmd.id, key, value)
    } catch {
      // Parameter history is a convenience; failing to store it is not fatal.
    }
  }
}
```

## 附录 F：`frontend/src/components/TerminalPane.vue` —— `execute()` 的换行归一化

```ts
/**
 * Execute a command through the terminal input path without treating it as a
 * clipboard paste. Bracketed-paste shells deliberately do not execute pasted
 * newlines, which made toolbar commands appear to do nothing.
 */
function execute(text: string) {
  if (!text) return
  const normalized = text.replace(/\r\n?/g, '\n').replace(/\n/g, '\r').replace(/\r+$/, '') + '\r'
  trackCommand(normalized)
  send(normalized)
  term?.focus()
}
```

## 附录 G：`frontend/src/components/ParamDialog.vue` —— 完整文件（第六节 A 的预览在这里）

```vue
<script lang="ts" setup>
import { computed, nextTick, onMounted, ref } from 'vue'
import { model } from '../../wailsjs/go/models'

const props = defineProps<{ cmd: model.QuickCmd }>()
const emit = defineEmits<{ (e: 'submit', values: Record<string, string>): void; (e: 'cancel'): void }>()

const values = ref<Record<string, string>>({})
const touched = ref(false)
const firstInput = ref<HTMLInputElement | null>(null)
/** Unique datalist id prefix so several dialogs never share an option list. */
const historyPrefix = `param-history-${Math.random().toString(36).slice(2, 9)}`

const params = computed<string[]>(() => (Array.isArray(props.cmd.params) ? props.cmd.params : []))

const historyFor = computed<Record<string, string[]>>(() => {
  const src = props.cmd.paramHistory ?? {}
  const out: Record<string, string[]> = {}
  for (const name of params.value) {
    const list = src[name]
    out[name] = Array.isArray(list) ? list : []
  }
  return out
})

const emptyParams = computed<string[]>(() =>
  params.value.filter((name) => (values.value[name] ?? '').trim() === ''),
)

/** Live preview with the currently typed values substituted. */
const preview = computed(() => {
  let out = props.cmd.content ?? ''
  for (const name of params.value) {
    const value = values.value[name] ?? ''
    out = out.split(`{{${name}}}`).join(value === '' ? `{{${name}}}` : value)
  }
  return out
})

onMounted(() => {
  const initial: Record<string, string> = {}
  for (const name of params.value) initial[name] = ''
  values.value = initial
  void nextTick(() => firstInput.value?.focus())
})

function submit() {
  touched.value = true
  if (emptyParams.value.length > 0) return
  const payload: Record<string, string> = {}
  for (const name of params.value) payload[name] = (values.value[name] ?? '').trim()
  emit('submit', payload)
}
</script>

<template>
  <div class="modal-backdrop">
    <div class="modal" @keydown.enter.prevent="submit" @keydown.esc.prevent="emit('cancel')">
      <header class="modal-head">
        <h2>{{ cmd.name || '填充参数' }}</h2>
        <button class="mini" title="关闭" @click="emit('cancel')">✕</button>
      </header>

      <div class="modal-body">
        <p v-if="cmd.note" class="note">{{ cmd.note }}</p>

        <p v-if="params.length === 0" class="empty">这条命令没有参数，直接确认即可执行。</p>

        <label v-for="(name, i) in params" :key="name" class="field">
          <span>{{ name }}</span>
          <input
            :ref="i === 0 ? 'firstInput' : undefined"
            v-model="values[name]"
            :list="`${historyPrefix}-${i}`"
            :placeholder="`输入 ${name}`"
            autocomplete="off"
            spellcheck="false"
          />
          <datalist :id="`${historyPrefix}-${i}`">
            <option v-for="h in historyFor[name]" :key="h" :value="h"></option>
          </datalist>
          <small class="hint">历史参数：{{ historyFor[name].length }} 条（下拉或直接输入新值）</small>
        </label>

        <div class="field">
          <span>最终命令预览</span>
          <pre class="preview">{{ preview }}</pre>
        </div>

        <p v-if="touched && emptyParams.length > 0" class="error">
          以下参数不能为空：{{ emptyParams.join('、') }}
        </p>
      </div>

      <footer class="modal-foot">
        <span class="foot-hint">Enter 确认 · Esc 取消</span>
        <button class="btn ghost" @click="emit('cancel')">取消</button>
        <button class="btn primary" @click="submit">执行</button>
      </footer>
    </div>
  </div>
</template>

<style scoped>
.modal-backdrop {
  position: fixed;
  inset: 0;
  background: var(--modal-overlay);
  display: flex;
  align-items: center;
  justify-content: center;
  z-index: 45;
}
.modal {
  width: 520px;
  max-width: calc(100vw - 40px);
  height: min(520px, calc(100vh - 40px));
  display: flex;
  flex-direction: column;
  background: var(--panel);
  border: 1px solid var(--border);
  border-radius: 12px;
  box-shadow: var(--shadow-popover);
  overflow: hidden;
}
.modal-head {
  flex: 0 0 auto;
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 14px 16px;
  border-bottom: 1px solid var(--border);
}
.modal-head h2 {
  margin: 0;
  font-size: 14px;
  font-weight: 600;
}
.modal-body {
  flex: 1;
  min-height: 0;
  overflow-x: hidden;
  overflow-y: auto;
  scrollbar-gutter: stable;
  padding: 16px;
  display: flex;
  flex-direction: column;
  gap: 12px;
}
.modal-foot {
  flex: 0 0 auto;
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 12px 16px;
  border-top: 1px solid var(--border);
}
.foot-hint {
  flex: 1;
  font-size: 11px;
  color: var(--muted);
}
.field {
  display: flex;
  flex-direction: column;
  gap: 6px;
}
.field > span {
  font-size: 12px;
  color: var(--muted);
}
input {
  width: 100%;
  height: 34px;
  box-sizing: border-box;
  background: var(--input);
  border: 1px solid var(--border);
  border-radius: 7px;
  color: var(--text);
  padding: 8px 10px;
  font-size: 13px;
  outline: none;
}
input:focus {
  border-color: var(--accent);
}
.preview {
  margin: 0;
  background: var(--code-bg);
  border: 1px solid var(--border);
  border-radius: 7px;
  padding: 10px 12px;
  font-family: Menlo, Monaco, monospace;
  font-size: 12px;
  line-height: 1.6;
  color: var(--text);
  white-space: pre-wrap;
  word-break: break-all;
  max-height: 160px;
  overflow: auto;
}
.note {
  margin: 0;
  font-size: 12px;
  color: var(--muted);
  line-height: 1.6;
}
.hint {
  font-size: 11px;
  color: var(--muted);
}
.error {
  margin: 0;
  color: var(--danger);
  font-size: 12px;
}
.empty {
  margin: 0;
}
</style>
```

## 附录 H：`frontend/src/components/QuickCmdDialog.vue` —— 完整文件（编辑器）

```vue
<script lang="ts" setup>
import { computed, onMounted, ref } from 'vue'
import { model } from '../../wailsjs/go/models'
import { DeleteQuickCmd, QuickCmds, SaveQuickCmd } from '../../wailsjs/go/main/App'
import { errorText } from '../lib/api'

const props = withDefaults(defineProps<{ startNew?: boolean }>(), { startNew: false })
const emit = defineEmits<{ (e: 'close'): void; (e: 'saved'): void }>()

/** The editor state is a fresh instance, never aliased into the list. */
const editor = ref<model.QuickCmd | null>(null)
const items = ref<model.QuickCmd[]>([])
const loading = ref(true)
const saving = ref(false)
const deleting = ref(false)
const error = ref('')
const notice = ref('')
/** Two-step delete confirmation: the id awaiting the second click. */
const confirmDeleteId = ref('')

/** Rendered literally so the Vue template compiler never sees a real mustache. */
const paramSyntax = '{{参数名}}'
const params = computed<string[]>(() => {
  const editorParams = editor.value && editor.value.id !== '' ? editor.value.params : null
  return Array.isArray(editorParams) ? editorParams : []
})

function clone(cmd: model.QuickCmd): model.QuickCmd {
  return new model.QuickCmd({
    id: cmd.id,
    name: cmd.name,
    content: cmd.content,
    note: cmd.note,
    params: Array.isArray(cmd.params) ? [...cmd.params] : [],
    paramHistory: { ...(cmd.paramHistory ?? {}) },
    updatedAt: cmd.updatedAt,
  })
}

function emptyCmd(): model.QuickCmd {
  return new model.QuickCmd({ id: '', name: '', content: '', note: '', params: [], paramHistory: {} })
}

async function load(keepSelection = false) {
  loading.value = true
  error.value = ''
  try {
    const list = await QuickCmds()
    items.value = Array.isArray(list) ? list : []
    if (!keepSelection) {
      editor.value = props.startNew || items.value.length === 0 ? emptyCmd() : clone(items.value[0])
    } else if (editor.value) {
      const current = editor.value
      if (current.id === '') {
        // keep the unsaved draft as-is
      } else {
        const found = items.value.find((c) => c.id === current.id)
        editor.value = found ? clone(found) : emptyCmd()
      }
    }
  } catch (e) {
    error.value = `读取快捷命令失败：${errorText(e)}`
  } finally {
    loading.value = false
  }
}

onMounted(() => {
  void load()
})

function select(cmd: model.QuickCmd) {
  confirmDeleteId.value = ''
  notice.value = ''
  error.value = ''
  editor.value = clone(cmd)
}

function startNew() {
  confirmDeleteId.value = ''
  notice.value = ''
  error.value = ''
  editor.value = emptyCmd()
}

async function submit() {
  const cmd = editor.value
  if (!cmd) return
  error.value = ''
  notice.value = ''
  if (cmd.content.trim() === '') {
    error.value = '命令内容不能为空。'
    return
  }

  saving.value = true
  try {
    const saved = await SaveQuickCmd(
      new model.QuickCmd({
        id: cmd.id,
        name: cmd.name,
        content: cmd.content,
        note: cmd.note,
        params: [],
        paramHistory: { ...(cmd.paramHistory ?? {}) },
        updatedAt: cmd.updatedAt,
      }),
    )
    await load()
    const found = items.value.find((c) => c.id === saved.id)
    editor.value = clone(found ?? saved)
    notice.value =
      saved.params && saved.params.length > 0
        ? `已保存，检测到 ${saved.params.length} 个参数。`
        : '已保存，未检测到参数。'
    emit('saved')
  } catch (e) {
    error.value = `保存失败：${errorText(e)}`
  } finally {
    saving.value = false
  }
}

function askDelete(id: string) {
  if (id === '') {
    // Unsaved draft: nothing to delete on the backend.
    editor.value = emptyCmd()
    return
  }
  error.value = ''
  notice.value = ''
  confirmDeleteId.value = id
}

function cancelDelete() {
  confirmDeleteId.value = ''
}

async function doDelete(id: string) {
  error.value = ''
  deleting.value = true
  try {
    await DeleteQuickCmd(id)
    confirmDeleteId.value = ''
    if (editor.value && editor.value.id === id) editor.value = emptyCmd()
    await load()
    notice.value = '已删除。'
    emit('saved')
  } catch (e) {
    error.value = `删除失败：${errorText(e)}`
  } finally {
    deleting.value = false
  }
}
</script>

<template>
  <div class="modal-backdrop">
    <div class="modal">
      <header class="modal-head">
        <h2>快捷命令</h2>
        <button class="mini" title="关闭" @click="emit('close')">✕</button>
      </header>

      <div class="modal-body split">
        <aside class="side">
          <button class="btn block" @click="startNew">＋ 新建命令</button>
          <div class="side-list">
            <p v-if="loading" class="empty">读取中…</p>
            <template v-else>
              <p v-if="items.length === 0" class="empty">还没有快捷命令。</p>
              <button
                v-for="cmd in items"
                :key="cmd.id"
                class="side-item"
                :class="{ active: editor && editor.id === cmd.id }"
                @click="select(cmd)"
              >
                <span class="side-name">{{ cmd.name || '(未命名)' }}</span>
                <span class="side-note">{{ cmd.note || cmd.content.split('\n')[0] }}</span>
                <span v-if="cmd.params.length > 0" class="badge">{{ cmd.params.length }} 参数</span>
              </button>
            </template>
          </div>
        </aside>

        <section class="editor">
          <p v-if="!editor" class="empty">选择左侧命令，或新建一条。</p>

          <template v-else>
            <label class="field">
              <span>名称</span>
              <input v-model="editor.name" placeholder="例如：查看磁盘占用" />
            </label>

            <label class="field">
              <span>备注</span>
              <input v-model="editor.note" placeholder="可选，说明这条命令的用途" />
            </label>

            <label class="field">
              <span>命令内容</span>
              <textarea
                v-model="editor.content"
                rows="7"
                spellcheck="false"
                placeholder="df -h {{路径}}"
              ></textarea>
              <small class="hint">
                点击快捷命令后会直接执行；使用 <code>{{ paramSyntax }}</code> 声明参数，执行前会先填写参数。
              </small>
            </label>

            <label class="field">
              <span>后端检测到的参数</span>
              <input class="readonly" readonly :value="params.length > 0 ? params.join('  ') : '（尚未检测到参数）'" />
              <small class="hint">保存后由后端从命令内容中解析，只读展示。</small>
            </label>

            <div v-if="confirmDeleteId === editor.id && editor.id !== ''" class="confirm">
              <span>确定删除「{{ editor.name || '(未命名)' }}」？此操作不可撤销。</span>
              <div class="confirm-actions">
                <button class="btn ghost" @click="cancelDelete">取消</button>
                <button class="btn danger" :disabled="deleting" @click="doDelete(editor.id)">
                  {{ deleting ? '删除中…' : '确认删除' }}
                </button>
              </div>
            </div>

            <p v-if="notice" class="notice">{{ notice }}</p>
            <p v-if="error" class="error">{{ error }}</p>

            <div class="editor-actions">
              <button class="btn danger ghost" @click="askDelete(editor.id)">
                {{ editor.id === '' ? '放弃草稿' : '删除' }}
              </button>
              <span class="spacer"></span>
              <button class="btn primary" :disabled="saving" @click="submit">
                {{ saving ? '保存中…' : '保存' }}
              </button>
            </div>
          </template>
        </section>
      </div>

      <footer class="modal-foot">
        <button class="btn ghost" @click="emit('close')">关闭</button>
      </footer>
    </div>
  </div>
</template>

<style scoped>
.modal-backdrop {
  position: fixed;
  inset: 0;
  background: var(--modal-overlay);
  display: flex;
  align-items: center;
  justify-content: center;
  z-index: 40;
}
.modal {
  width: 800px;
  max-width: calc(100vw - 40px);
  height: min(640px, calc(100vh - 40px));
  display: flex;
  flex-direction: column;
  background: var(--panel);
  border: 1px solid var(--border);
  border-radius: 12px;
  box-shadow: var(--shadow-popover);
  overflow: hidden;
}
.modal-head {
  flex: 0 0 auto;
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 14px 16px;
  border-bottom: 1px solid var(--border);
}
.modal-head h2 {
  margin: 0;
  font-size: 14px;
  font-weight: 600;
}
.modal-body.split {
  flex: 1;
  min-height: 0;
  display: flex;
}
.modal-foot {
  flex: 0 0 auto;
  display: flex;
  justify-content: flex-end;
  padding: 12px 16px;
  border-top: 1px solid var(--border);
}
.side {
  width: 250px;
  flex: 0 0 250px;
  border-right: 1px solid var(--border);
  padding: 12px;
  display: flex;
  flex-direction: column;
  gap: 10px;
  min-height: 0;
}
.side-list {
  flex: 1;
  min-height: 0;
  overflow: auto;
  display: flex;
  flex-direction: column;
  gap: 5px;
}
.side-item {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: 3px;
  text-align: left;
  background: transparent;
  border: 1px solid transparent;
  border-radius: 8px;
  padding: 8px 9px;
  color: var(--text);
  cursor: pointer;
}
.side-item:hover {
  background: var(--surface-hover);
}
.side-item.active {
  background: var(--surface-hover);
  border-color: var(--border-strong);
}
.side-name {
  font-size: 12.5px;
  max-width: 100%;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.side-note {
  font-size: 11px;
  color: var(--muted);
  max-width: 100%;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.editor {
  flex: 1;
  min-width: 0;
  min-height: 0;
  overflow: auto;
  padding: 16px;
  display: flex;
  flex-direction: column;
  gap: 12px;
}
.field {
  display: flex;
  flex-direction: column;
  gap: 6px;
}
.field > span {
  font-size: 12px;
  color: var(--muted);
}
input,
textarea {
  background: var(--input);
  border: 1px solid var(--border);
  border-radius: 7px;
  color: var(--text);
  padding: 8px 10px;
  font-size: 13px;
  outline: none;
}
input {
  height: 34px;
  box-sizing: border-box;
}
textarea {
  font-family: Menlo, Monaco, monospace;
  font-size: 12px;
  line-height: 1.6;
  resize: vertical;
}
input:focus,
textarea:focus {
  border-color: var(--accent);
}
.readonly {
  background: var(--code-bg);
  color: var(--muted);
  font-family: Menlo, Monaco, monospace;
  font-size: 12px;
  cursor: default;
}
.hint {
  font-size: 11px;
  color: var(--muted);
  line-height: 1.6;
}
.hint code {
  font-size: 11px;
}
.confirm {
  display: flex;
  flex-direction: column;
  gap: 8px;
  border: 1px solid var(--danger-border);
  background: var(--danger-bg);
  border-radius: 8px;
  padding: 10px 12px;
  font-size: 12px;
  color: var(--danger-text);
}
.confirm-actions {
  display: flex;
  gap: 8px;
  justify-content: flex-end;
}
.editor-actions {
  display: flex;
  align-items: center;
  gap: 8px;
  margin-top: auto;
  padding-top: 4px;
}
.spacer {
  flex: 1;
}
.btn.danger {
  background: var(--danger);
  border-color: var(--danger);
  color: #fff;
}
.btn.danger.ghost {
  background: transparent;
  color: var(--danger);
}
.notice {
  margin: 0;
  font-size: 12px;
  color: var(--ok);
}
.error {
  margin: 0;
  color: var(--danger);
  font-size: 12px;
  white-space: pre-wrap;
}
.empty {
  margin: 0;
}
</style>
```

