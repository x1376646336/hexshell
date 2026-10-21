# HexShell

> 面向使用者的功能介绍见 [`docs/功能介绍.md`](docs/功能介绍.md)（含各界面截图）；本文件面向开发与构建。

本地 macOS SSH 客户端。用 Wails v2（Go 后端 + 系统 WKWebView）重写，覆盖源码丢失的 HexHub 的
**Shell / SSH 部分**：不含数据库客户端、不含 SQL 编辑器、不含登录与权限体系。

打包产物约 **10 MB**（原工具 232 MB），界面是本地内嵌资源、运行时复用系统 WebView，因此不需要自带 CEF。

## 与六角工具（HexHub）的功能对照

功能清单来自对该应用前端资源的静态分析（Service Worker 预缓存清单列出全部功能 chunk），
逐项对照实现：

| HexHub 的 Shell 功能 | HexShell | 说明 |
| --- | --- | --- |
| SSH 连接配置（标准/隧道/代理/环境变量/高级 五段） | ✅ | 全部字段 |
| 认证：密码 / 私钥 / 私钥密码 / ssh-agent / 不验证 | ✅ | 跳板机私钥独立配置 |
| 代理：HTTP / HTTPS / SOCKS5 / **SSH 跳板** | ✅ | 含代理认证、独立超时 |
| 隧道：本地 / 远程 / 本地SOCKS5 / 远程SOCKS5 | ✅ | 绑定IP+端口、目标、自动启动、禁用 |
| 交互终端（xterm、PTY、尺寸、回滚） | ✅ | xterm.js 6 + 远端 `xterm-256color` |
| 多标签 + **水平/垂直分屏** | ✅ | 分屏为同资产的独立会话 |
| **SFTP 面板**（浏览/上传/下载/批量/权限/在线编辑） | ✅ | 含目录递归、覆盖开关 |
| **启用SFTP 后自动显示文件列表** | ✅ | 与原工具语义一致：连上即在终端侧边展开 |
| **拖拽文件上传** | ✅ | 原生拖拽（Wails `EnableFileDrop`）：落在面板内 → 上传到面板当前目录；落在终端 → 上传到 shell 当前目录 |
| **粘贴上传** | ✅ | 超出原工具：Finder ⌘C 后在面板 ⌘V 即上传（截图可直接粘贴）；文件清单由 Go 侧读 NSPasteboard，绕开 WebView 拿不到本地路径的限制 |
| 传输进度与**文件同步历史** | ✅ | 实时进度条 + 历史记录与清空 |
| **命令历史**（过滤、回填、清空） | ✅ | 按连接隔离，输入行级记录 |
| **快捷命令**（`{{参数}}`、历史参数、预览） | ✅ | 参数历史自动累积 |
| **输入广播**（多会话同步输入） | ✅ | 工具条勾选目标 |
| **批量执行命令** | ✅ | 向广播目标发送同一条命令 |
| **终端高亮规则** | ✅ | 正则/关键字，颜色可配 |
| 录制终端输出到日志 | ✅ | 可配目录，附加会话头 |
| 终端工作目录上报（OSC 7 路径联动） | ✅ | bash/zsh；不依赖终端增强模式开关 |
| 纯终端模式 | ✅ | 布尔配置已接入（隐藏侧栏类信息） |
| 编码（auto / utf-8 / gbk） | ✅ | 收发双向转码 |
| 终端心跳、连接超时 | ✅ | 心跳兼作 keepalive |
| 资产导入导出（JSON / CSV / SSH config） | ✅ | 自动识别格式 |
| 批量修改连接 | ✅ | 选中字段批量下发 |
| **ssh-copy-id**（上传公钥） | ✅ | 可顺手改本机连接为私钥认证 |
| 主机指纹校验（含"不验证"开关） | ✅ | 默认校验；指纹变化直接拒绝 |
| **SFTP-SUDO**（以 root 操作文件） | ✅ | 用 `sudo -S` 在服务器上运行 SFTP 子系统：密码作为通道第一行，之后全是 SFTP 协议；提权成功与否以真实列目录验证 |
| 面板宽度可拖拽调整 | ✅ | 拖动分隔条，宽度持久化到设置 |
| 到期时间、环境标签、颜色标签、备注 | ✅ | |
| X11 转发 | ❌ | `golang.org/x/crypto/ssh` 的 `Session` 未暴露 `x11-req`；可用 `Client.OpenChannel` + 手工 `x11-req` + `HandleChannelOpen` 实现（我已确认该路径可用），但这要替换会话通道的核心实现，风险最高，故未做 |
| lrzsz(rz/sz) / trzsz | ❌ | 需要 ZMODEM/trzsz 协议栈。**已确认本机装有 `/opt/homebrew/bin/{sz,rz}`，因此可以对着真实 lrzsz 做验证**，属下一轮计划 |
| `hex-rz/hex-sz/hex-edit/hex-open` 增强命令 | ❌ | 原工具的私有增强命令，无法从外部复刻；可自定义等价语义（shell 函数 + OSC 触发），未做 |
| 服务器监控 / Oracle 实时信息 / 数据库编辑器 | — | 明确不在范围内（数据库侧不做） |

## 安全设计

- **不监听任何端口。** Go 后端与前端之间走 Wails 的进程内 IPC。原工具需要 `127.0.0.1:35580` 本地 HTTP/WS 服务，
  这里没有这类攻击面。
- **密钥进钥匙串。** 密码、私钥口令、代理密码分别以 `assetID`、`assetID:proxy`、`assetID:jump`
  为账号存入 macOS Keychain，经 stdin 写入（不出现在进程参数里），并以 base64 存储
  —— 因为 `security -w` 会把非可打印数据回读成十六进制，直接存原文会让中文密码静默失效。
- **没有明文降级。** 钥匙串不可用时保存直接失败，而不是悄悄写进 JSON。
- **主机指纹默认校验。** 首次连接记录指纹（TOFU）并提示；指纹变化时**直接拒绝**并列出双方指纹；
  只有用户在「测试连接」里看到对比并显式确认后，才会更新记录。校验文件是应用自己的 `known_hosts`，
  同时只读复用 `~/.ssh/known_hosts` 的既有信任。「不验证」是一个显式选项，选中会给出风险提示。

## 环境要求

- macOS 13+（Go 运行时对象按 13.0 链接）
- Go **1.25+**（Wails v2.16 要求）
- Node（前端构建）
- `wails` CLI：`go install github.com/wailsapp/wails/v2/cmd/wails@v2.16.0`

本机网络下 `proxy.golang.org` 与 `github.com` 不可达，`build.sh` 已固定走 goproxy.cn / npmmirror。

## 构建与运行

```bash
./build.sh test     # Go 测试（含进程内 SSH 服务器端到端测试）
./build.sh build    # 打包 → build/bin/hexshell.app
./build.sh app      # 打包并启动
./build.sh dev      # 热重载开发模式
```

## 怎么确认"连接之后真的有个能用的终端"

终端有没有渲染出来、键盘输入有没有真的送到远端，只有把终端挂起来才能验证——看代码或看日志都可能自欺。
应用内置了**自检模式**，配一个一次性 SSH 服务器即可无头验证：

```bash
./scripts/selftest.sh        # 约 20 秒；全部通过时退出码为 0
```

它依次完成：编译 `scripts/selftest-server`（一个只会回显、但**带 SFTP 子系统**的迷你 SSH 服务器）→ 临时插入一条指向它的连接
→ 以 `HEXSHELL_SELFTEST=<连接 ID>` 启动应用 → 断言：

1. 终端实测几何尺寸非零（终端真的在屏幕上，不是被 CSS 藏起来的黑块）；
2. 远端横幅到达；
3. 一条命令经真实输入通道（xterm → Go 绑定 → SSH）发出并收到回显；
4. 启用SFTP 的连接**自动弹出文件面板**并列出远端目录；
5. 上传的文件（`/etc/hosts`）**真的落到远端**；
6. 拖拽落点路由正确：面板内的落点进面板目录，终端区域的落点进 shell 目录；
7. **粘贴上传走通**（合成 ⌘V 粘贴事件，文件落到面板当前目录）；
8. **SFTP-SUDO 提权通道可用**（以 root 列目录），且服务器收到的第一行确实是 sudo 密码；
9. **面板宽度可拖拽并持久化**（脚本真的派发 mousedown/mousemove/mouseup）；
10. 前端零运行时错误。

你原有的连接、指纹与钥匙串条目都会在结束时还原（脚本用 `trap` 保证失败时也还原）。

> **布局注意（踩过的坑，已修）**：会话区的高度链由 `App.vue` 全权负责
> （`.body > .panes > .tab-panes > .pane`）。`style.css` 里**不要**再出现
> `.pane { display: none }` 这类全局规则：scoped 样式只覆盖它自己声明的属性，`display` 会被全局规则赢走，
> 结果就是标签栏和工具栏都正常、终端区域整个是黑的，看起来像"连上了但没有能输入的地方"。
> `terminal layout collapsed` 这条日志与自检脚本的几何断言就是为了拦住这种回归。

## 数据位置

| 内容 | 路径 |
| --- | --- |
| 连接配置（含隧道） | `~/Library/Application Support/hexshell/assets.json`（0600） |
| 快捷命令 | `.../hexshell/quickcmds.json` |
| 命令历史 | `.../hexshell/history.json` |
| 文件同步历史 | `.../hexshell/synchistory.json` |
| 应用设置（含高亮规则） | `.../hexshell/settings.json` |
| 主机指纹 | `.../hexshell/known_hosts` |
| 会话日志（录制） | 设置中的日志目录，默认 `~/Documents/hexshell-logs` |
| 密码 / 口令 / 代理密码 | macOS 钥匙串，service `hexshell` |

## 代码结构

```
main.go                     Wails 窗口与嵌入前端
app.go                      全部绑定 API（75 个方法）
internal/model/             前后端共享结构（不含密钥）
internal/store/             资产/隧道/快捷命令/历史/设置/同步历史的 JSON 持久化
internal/secret/            macOS 钥匙串封装
internal/sshx/
  dial.go                   代理与跳板拨号、认证、指纹策略
  manager.go                会话、PTY、缓冲回放、录制、编码、OSC 7 解析
  sftp.go                   SFTP 浏览与传输（含递归、进度、在线编辑）
  transfer.go               分片并行传输（失败自动回退单流）
  tunnel.go                 本地/远程/SOCKS5 转发
  proxy.go                  HTTP CONNECT、SOCKS5 客户端与最小 SOCKS5 服务端
scripts/
  selftest.sh               一键无头验证终端（连接→几何→输入→回显）
  selftest-server/          自检用的一次性 SSH 服务器（独立 Go 模块，不随应用打包）
frontend/src/
  App.vue                   标签、分屏、工具条、广播、面板编排、自检驱动
  components/TerminalPane   终端（高亮、历史捕获、粘贴确认、广播输入、几何上报）
  components/SftpPanel      SFTP 面板（文件浏览、传输、进度、历史）
  components/AssetEditor    五段式连接编辑器 + 隧道编辑 + 测试连接
  components/*Dialog        设置、快捷命令、参数、历史、隧道、导入、批量
  lib/api.ts                绑定包装、base64、高亮实现、参数替换
```

### 三个值得说明的实现细节

**大文件传输是分片并行的。** 单流 `io.Copy` 每 32 KiB 就要等一次往返，链路稍有延迟吞吐就塌。
`transfer.go` 把 ≥2 MiB 的文件切成 1 MiB 分片、4 个 worker 通过 `ReadAt`/`WriteAt` 在不同偏移上
并行读写，让往返重叠起来；任一分片失败就丢弃半截数据、自动回退到原来的单流模式重传
（`transfer_test.go` 有用拒绝乱序写入的假目标锁定该回退行为）。上传、下载同构，
SFTP-SUDO 的提权通道也开启了同样的并发支持。

**终端输出与 UI 挂载的竞态。** `OpenSession` 返回时远端可能已打印登录横幅，而前端此刻还没订阅事件。
后端先把输出缓冲（上限 512 KB），前端挂载终端后调用 `ReadySession` 按序回放；`manager_test.go`
有专门断言锁定该行为。

**终端高亮不会破坏控制序列。** 高亮是在写入 xterm 前对「可打印片段」注入 SGR 序列实现的：
解析时跳过 CSI/OSC 等转义序列原样透传，匹配区间按顺序合并、只重置前景色（`ESC[39m`），
用户写的非法正则会静默跳过而不是打断终端输出。

## 测试

```bash
go test -race ./... -count=1
```

- `internal/sshx`：进程内 SSH 服务器（支持 shell、SFTP 子系统、direct-tcpip），覆盖
  会话生命周期与缓冲回放、TOFU 记录、**指纹变更必须被拒绝**、密码错误不留会话、
  **SFTP 上传/下载/目录递归/覆盖保护/在线读写**、**本地转发与 SOCKS5 转发的真实流量**
- `internal/store`：资产与隧道增删改查、历史与快捷命令、同步历史、设置往返、0600 权限、损坏文件报错
- `internal/secret`：真实钥匙串往返（含中文/Unicode 口令）、覆盖写、缺失报 `ErrNotFound`
- `app_test.go`：快捷命令参数提取、导入格式识别、CSV / SSH config / 异构 JSON 解析

## 已知限制

- 应用图标仍是 Wails 默认图标；构建为 ad-hoc 签名（对外分发需 Developer ID + 公证）
- X11 转发、lrzsz/trzsz、`hex-*` 增强命令未实现（见上表）；SFTP-SUDO 已实现并会在提权后真实验证目录访问
- 分屏仅是同一资产的多个独立会话，不是 xterm 的多路复用
