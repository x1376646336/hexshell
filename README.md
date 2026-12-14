<div align="center">
  <img src="build/icon-preview.png" alt="HexShell Icon" width="112" height="112" />
  <h1>HexShell</h1>
  <p>
    <strong>简体中文</strong> | <a href="README.en.md">English</a>
  </p>
  <p>
    <a href="https://github.com/x1376646336/hexshell/actions/workflows/ci.yml"><img src="https://github.com/x1376646336/hexshell/actions/workflows/ci.yml/badge.svg" alt="CI" /></a>
    <a href="https://github.com/x1376646336/hexshell/releases"><img src="https://img.shields.io/github/v/release/x1376646336/hexshell?display_name=tag" alt="Release" /></a>
    <a href="LICENSE"><img src="https://img.shields.io/badge/License-Apache_2.0-blue.svg" alt="License: Apache-2.0" /></a>
    <img src="https://img.shields.io/badge/macOS-13%2B-111827?logo=apple&logoColor=white" alt="macOS 13+" />
  </p>
</div>

macOS 上的轻量级 SSH / SFTP 运维工作台。在一个窗口里管理连接、打开终端、实时看日志、传文件、配置端口转发与一键部署 JAR。

- **版本**：0.2.0
- **平台**：macOS 13 及以上
- **体积**：打包后约 12 MB（复用系统 WKWebView，不内置浏览器内核）
- **定位**：聚焦终端运维与 SFTP 工作流（覆盖 HexHub 的 Shell / SSH 能力；不含数据库客户端、SQL 编辑器与账号权限体系）

界面截图基于当前桌面端 Vue 界面通过隔离预览桥实时渲染，示例主机采用 RFC 5737 测试地址 `192.0.2.x`，不包含任何真实服务器、账号或凭据。更多样式与响应式验收细节见 [界面设计说明](docs/web-craft-interface.md)。

## 目录

1. [核心功能](#核心功能)
2. [界面预览](#界面预览)
3. [安装与配置](#安装与配置)
4. [开发、测试与构建](#开发测试与构建)

---

## 核心功能

### 连接与资产管理

左侧按「快速连接」和自定义分类列出资产。「快速连接」取最近使用的 4 条（按 `lastUsedAt`，没有则按 `updatedAt`）；其余连接先按自定义分类、再按环境（生产 / 测试 / 开发 / 自动识别 / 未分类）分组。顶部搜索框支持按连接名、主机名、IP、备注、分类与环境实时过滤，可通过 `⌘K` 直接聚焦。

每条连接的编辑器分为五个标签页：

| 页签 | 内容 |
| --- | --- |
| 标准 | 名称、环境、分类、主机、端口、用户名、认证方式 |
| 隧道 | 本地 / 远程 / 本地 SOCKS5 / 远程 SOCKS5，支持自动启动或单条禁用 |
| 代理 | 无、HTTP、HTTPS、SOCKS5、SSH 跳板；跳板机可单独指定私钥与口令 |
| 环境变量 | 会话建立后自动注入远端 Shell，例如 `LANG=zh_CN.UTF-8` |
| 高级 | 终端类型、编码、心跳、超时、初始命令、工作路径、SFTP、录制与纯终端模式 |

支持认证方式：密码、私钥、ssh-agent、不验证，以及交互式认证（含键盘交互 / OTP 弹窗）。私钥口令、代理密码与跳板私钥口令相互独立保存。保存前可使用「测试连接」仅做握手与指纹校验，不启动终端。

其他资产管理能力：

- 导入 JSON、CSV 或 OpenSSH `config`，自动识别格式
- 导出连接配置（不含钥匙串密码），支持多选批量修改共有字段与批量删除
- 从明御运维安全管理系统通过协议或参数唤起临时会话（见 [从明御启动](#从明御启动)）

### 终端与运维防呆

- **高性能终端**：基于 xterm.js 6（含 WebGL / Search / Fit / Unicode 11 插件），远端默认 `xterm-256color`，支持窗口尺寸同步、本地回滚、透明悬浮滚动条与一键回到底部按钮
- **多标签与分屏**：支持水平/垂直分屏（每一屏为独立 SSH 会话）、标签/窗格右键快捷菜单、会话专注模式（小屏自动折叠侧边栏，也支持手动折叠）
- **生产环境强警示 & 高危命令二次确认**：
  - 标记为「生产环境（PROD）」的连接在侧栏、标签与顶栏均有明显视觉警示；录制中（实时显示 `MM:SS` 计时）、广播目标数与 SFTP Root 提权状态会以高亮胶囊常驻工具栏
  - 在生产会话执行/粘贴，或向生产主机/多台会话批量广播高危命令（如 `rm -rf`、`reboot`/`shutdown`、`mkfs`/`dd`、`iptables -F`、`docker rm/system prune`、`kubectl delete`、`DROP/TRUNCATE` 等）时，自动弹出高危二次确认，避免误操作
- **异常断线自动重连与隧道恢复**：网络中断等非正常断开时按指数退避（1s → 上限 30s）自动重连单个窗格，重连成功后自动恢复断线前处于运行状态的端口转发隧道；遇到认证/指纹错误或用户手动断开时自动停止重试
- **快捷命令与输入广播**：顶栏快捷命令浮层支持关键词搜索、`{{参数}}` 占位填写与参数历史记忆；输入广播勾选多个会话后可同步下发命令或批量执行
- **安全的命令历史**：按连接隔离，选中仅回填到输入行由用户回车确认；在密码/口令/OTP 输入提示、全屏交互程序（如 `vim`/`top`/`less`）及前导空格命令下自动跳过采集，不记录敏感输入
- **高亮、编码与联动**：内置错误/警告/成功/URL/IP 与路径高亮规则（保存自定义规则后整体覆盖内置规则）；支持按连接或全局配置字符编码双向转码；支持 OSC 7 目录上报联动 SFTP 路径；纯终端模式放行全部按键，不拦截本地快捷键

### 远程文件、日志追踪与部署

启用 SFTP 后，连接成功会在终端右侧自动展开文件面板：

- **浏览与检索**：支持混合面包屑地址栏（点击逐级跳转、点击空白或编辑图标切换路径输入）、当前目录关键词实时过滤、按名称（自然排序）/ 大小 / 修改时间升序降序排列（目录置顶）、列表/网格视图切换、可选显示类型列
- **文件操作**：上传、下载、新建目录、重命名、在线文本编辑（含文件内查找）、修改权限（可视化勾选与八进制同步）、图片预览、远程压缩包解压（ZIP / TAR / 7Z / RAR 及单文件压缩格式）
- **实时远程日志追踪（Tail）**：对日志或文本文件右键「实时追踪日志」，增量拉取远端最新内容，支持暂停/继续、自动滚底、关键词过滤、高亮错误行、清屏，并可一键切入在线编辑器
- **高效传输**：
  - 拖拽上传：拖入 SFTP 面板/传输中心上传至面板当前目录，拖入终端区域上传至 Shell 当前目录
  - 粘贴上传：在 Finder 复制文件后，在 SFTP 面板内按 `⌘V` 直接上传
  - ≥ 2 MiB 的文件自动按 1 MiB 分片 4 并发读写，任一分片失败自动回退单流重传
  - 独立「传输中心」弹窗支持查看实时进度、取消传输、按方向筛选与查看同步历史
- **高级运维能力**：
  - **SFTP-SUDO**：通过 `sudo -S` 提权运行远端 SFTP 子系统，并在提权后真实列目录确认
  - **跨服务器复制**：右键「复制到服务器」，经本机中转到另一个已打开的会话，无需在源主机配置免密或执行 `scp`
  - **JAR 快速部署**：右键 `.jar` 选择「快速部署」，自动探测目录中的包与运行中的 Java 进程，接管启动参数完成上传与重启

连接后终端底栏会持续采样上行/下行带宽、CPU、内存（含总量）、磁盘和运行时间；点击「详细」可展开 Bento 实时曲线与健康度抽屉，高负载或高占用时会高亮告警。

### 安全机制

- 前后端走 Wails 进程内 IPC，应用不监听任何本地管理端口
- 密码、私钥口令、代理密码与跳板机口令全部写入 macOS 钥匙串（service 为 `hexshell`，账号分别为 `assetID`、`assetID:proxy`、`assetID:jump`），绝不落盘到 JSON
- 钥匙串不可用时直接返回保存失败，不会降级明文写入配置文件
- 默认开启主机指纹校验：首次连接记录并提示；指纹变更时默认拒绝，对比双方指纹并在「测试连接」中显式确认后才更新。应用独立维护自己的 `known_hosts`，同时只读复用 `~/.ssh/known_hosts` 中已有信任
- 外部堡垒机唤起的临时会话不写入左侧连接列表，凭据不入钥匙串

---

## 界面预览

当前版本采用 **Liquid Glass / Titanium Obsidian** 双外观设计：全宽透明顶栏承载品牌徽标、侧栏折叠按钮、多会话标签与工具操作，下方以独立的浮岛玻璃卡片并排呈现连接列表、终端舞台与按需滑出的 SFTP 文件栏（配合底栏主机遥测与 Bento 详情抽屉），浅色与深色模式支持径向视口过渡动画，面板切换条采用滑动水滴高亮。

### 工作台概览（浅色 / 深色）

未打开会话时展示最近使用的 4 条连接、资产统计概览与快捷入口，可一键切换浅色 / 深色外观。

![浅色工作台](docs/screenshots/web-craft-home-light.png)

![深色工作台](docs/screenshots/web-craft-home-dark.png)

### 会话工作区（终端、SFTP 文件栏与遥测面板）

连接成功后，终端与可滑出/拖拽调宽的 SFTP 文件栏并排显示，支持底栏实时主机遥测与展开式 Bento 监控抽屉，以及终端和面板中的指针高光反馈。

![浅色会话：终端与 SFTP 文件面板](docs/screenshots/web-craft-session.png)

![深色会话：Titanium Obsidian 与 Bento 遥测抽屉](docs/screenshots/web-craft-session-dark.png)

### 快捷命令与命令历史

快捷命令从顶栏工具打开，支持搜索过滤与 `{{参数}}` 模板填写；命令历史按连接隔离，选中后仅回填到输入行，由用户确认执行。

![快捷命令菜单](docs/screenshots/web-craft-quickcmd.png)

![命令历史](docs/screenshots/web-craft-history.png)

### 连接编辑器与偏好设置

新建 / 编辑连接与全局偏好设置均采用双栏布局：左侧分类导航支持标准、隧道、代理、环境变量、高级以及样式、终端、交互、传输、高亮规则分组；「样式」页支持主题切换、界面字体、动效与状态栏开关，并带实时外观预览。

![新建连接](docs/screenshots/web-craft-connection.png)

![应用设置](docs/screenshots/web-craft-settings.png)

### 最小窗口适配（1024 × 640）

在最小桌面窗口尺寸下，顶栏标签支持横向滚动收敛、核心工具按钮保持完整可见，终端与文件面板保持无遮挡显示。

![最小窗口工作台](docs/screenshots/web-craft-compact.png)

![最小窗口会话](docs/screenshots/web-craft-session-compact.png)

---

## 安装与配置

### 安装与首次打开

1. 将 `hexshell.app` 拖入 `/Applications`。
2. 首次打开请右键应用选择「打开」（当前构建采用 ad-hoc 签名，直接双击会被 Gatekeeper 拦截）。
3. 首次连接一台新主机时会记录并提示主机指纹，写入应用独立的 `known_hosts`。

已安装时的可执行文件路径：

```text
/Applications/hexshell.app/Contents/MacOS/hexshell
```

从源码仓库自行打包时，对应路径为 `build/bin/hexshell.app/Contents/MacOS/hexshell`。外部系统调用时请填写包内可执行文件，直接填写 `.app` 目录无法启动。

### 新建连接

1. 点击左侧「新建连接」或顶栏 `+`。
2. 在「标准」页填写名称、主机、端口、用户名与认证方式。
3. 按需补充隧道、代理、环境变量和高级配置。
4. 点击「测试连接」验证连通性与指纹后再点「保存」。

环境标签用于分组与视觉标识（可选：无、自动、开发、测试、生产；其中「生产」会启用高危命令二次确认和醒目视觉提醒）。自定义分类可通过左侧「新建分类」创建并在「所属分类」中选用。

认证方式说明：

| 方式 | 适用场景 |
| --- | --- |
| 密码 | 常规口令登录，密码写入 macOS 钥匙串 |
| 私钥 | 指定本地私钥文件；如私钥带口令，单独保存在钥匙串 |
| ssh-agent | 复用本机 `ssh-agent` 已加载密钥 |
| 不验证 | 目标服务器不要求认证时使用，界面会提示安全风险 |

「高级」页常用配置：

- **启用 SFTP**：连接成功后自动展开右侧文件面板
- **录制日志**：将该会话终端输出持续写入日志目录
- **初始执行命令 / 工作路径**：登录后自动执行命令或切换目录
- **SFTP 以 root 身份操作**：通过 `sudo` 提权读写文件
- **终端心跳 / 连接超时**：填 `0` 时沿用应用设置中的全局默认值

> 注：X11 转发、lrzsz、trzsz 在界面中可见，当前未实现，对应开关保持禁用状态。

### 隧道、代理与跳板

隧道配置保存在对应连接上，保存后即时生效：

| 类型 | 作用 |
| --- | --- |
| 本地 | 将本机 `绑定地址:端口` 转发到远端目标，例如 `127.0.0.1:3306` → `10.20.30.40:3306` |
| 远程 | 在远端监听端口并转发回本机或内网目标 |
| 本地 SOCKS5 | 在本机开启 SOCKS5 代理端口，流量经当前 SSH 会话发出 |
| 远程 SOCKS5 | 在远端开启 SOCKS5 代理端口 |

每条隧道支持独立启停或禁用；勾选「自动启动」后，会话建立时自动拉起，异常断线自动重连后也会恢复原先运行中的隧道。

目标机器不可直连时，可在「代理」页配置：

- **HTTP / HTTPS / SOCKS5**：填写代理主机、端口及可选认证信息（代理密码入钥匙串）
- **SSH 跳板**：从已有连接中选择一台跳板机，先连跳板再连目标；跳板机可独立指定私钥与口令

连接超时填 `0` 时默认 12 秒。

### 应用设置

点击右上角齿轮图标或按 `⌘,` 打开设置，共五个分组：

| 页签 | 可配置项 | 默认值 |
| --- | --- | --- |
| 样式 | 主题模式、界面字体、动效开关、远程状态栏开关 | 跟随系统；动效与状态栏开启 |
| 终端 | 字体、字号、行高、回滚行数、光标样式与闪烁 | Menlo 13、行高 1.25、回滚 10000 行、方块闪烁光标 |
| 交互 | 选中即复制、多行粘贴确认、关闭标签确认 | 选中即复制关闭；后两项默认开启 |
| 传输与日志 | 日志目录、SFTP 本地目录、心跳、超时、终端类型、编码 | `~/Documents/hexshell-logs`、`~/Downloads`、心跳 30s、超时 12s、`xterm-256color`、自动 |
| 高亮规则 | 关键词或正则、颜色、开关 | 空列表（启用内置规则） |

编码支持自动、UTF-8、GB18030、GBK、BIG5、ISO-8859-1，单条连接可在「高级」页单独覆盖终端类型和编码。保存自定义高亮规则后会整体替换内置规则；删除所有自定义规则并保存即可恢复内置着色。

### 导入、导出与批量管理

左侧工具条提供：

- **导入**：支持 HexShell JSON、CSV 与 OpenSSH `config`，自动识别格式并合并
- **导出**：导出当前连接配置为 JSON（不含钥匙串内的密码和口令）
- **批量管理**：勾选多条连接后批量修改共有字段或批量删除

鼠标悬停在单条连接上可快速执行编辑、复制与删除。

### 从明御启动

明御的本地客户端列表是固定的，可借用其中的 **ZOC** 参数模板，将启动程序指向 HexShell（本机无需安装官方 ZOC）。

打开明御「运维配置 → SSH / TELNET / Rlogin」：

| 配置项 | 建议值 | 说明 |
| --- | --- | --- |
| 本地客户端 | `ZOC` | 用于生成启动参数 |
| 启动路径 | `/Applications/hexshell.app/Contents/MacOS/hexshell` | 指向应用包内的可执行文件 |
| 终端类型 | `xterm-256color` | 如明御无此项可先选 `VT100` |
| 编码 | `UTF-8（默认）` | 目标系统编码不同时按需调整 |
| 会话标题 | `资产IP` | 也可选择明御提供的其他标题字段 |

保存后在明御资产列表发起 SSH，HexShell 会弹出「堡垒机连接请求」：

1. 核对来源、目标主机、端口与账号。
2. 点击「确认并连接」打开临时会话。
3. 临时会话不写入左侧连接列表，凭据不落盘也不写入钥匙串；断开后需从明御重新发起。
4. HexShell 已在运行时通过单实例锁直接切到当前窗口，不会打开第二个主窗口。

若提示「无法识别目标参数」，可查看诊断文件：

```text
~/Library/Application Support/hexshell/integration/last-external-launch.json
```

该诊断文件只记录参数数量、选项名和 URL 字段名，不记录主机、账号或密码。

若环境没有「启动路径」配置项、只能按应用名唤起，可使用仓库中的 `scripts/build-zoc-adapter.sh`（或 `./build.sh adapter`）构建 `ZOC.app` 转发器。

### 数据存放位置

| 内容 | 路径 |
| --- | --- |
| 连接配置（含隧道） | `~/Library/Application Support/hexshell/assets.json`（权限 `0600`） |
| 快捷命令 | `~/Library/Application Support/hexshell/quickcmds.json` |
| 命令历史 | `~/Library/Application Support/hexshell/history.json` |
| 文件同步历史 | `~/Library/Application Support/hexshell/synchistory.json` |
| 应用设置（含高亮规则） | `~/Library/Application Support/hexshell/settings.json` |
| 主机指纹 | `~/Library/Application Support/hexshell/known_hosts` |
| 会话录制日志 | 设置中的日志目录，默认 `~/Documents/hexshell-logs` |
| 密码 / 口令 / 代理密码 | macOS 钥匙串，service `hexshell` |

备份连接配置时可直接备份上述 JSON 文件；迁移到新电脑后密码需重新输入（钥匙串条目不会随 JSON 迁移）。

### 快捷键

应用菜单「标签 / 终端 / 显示」绑定的快捷键：

| 快捷键 | 作用 |
| --- | --- |
| `⌘T` | 新建标签 |
| `⌘K` | 聚焦连接搜索框（侧栏收起时自动展开） |
| `⌘W` | 关闭当前标签或分屏 |
| `⌘⇧[` / `⌘⇧]` | 上一个 / 下一个标签 |
| `⌘1`–`⌘9` | 切换到对应序号标签 |
| `⌘,` | 打开应用设置 |
| `⌘F` | 搜索终端内容；SFTP 在线编辑打开时改为搜索文件内容 |
| `⌘⇧K` | 清除本地终端回滚 |
| `⌘D` | 垂直分屏 |
| `⌘⇧D` | 水平分屏 |
| `⌘+` / `⌘-` / `⌘0` | 放大、缩小、恢复终端字体大小 |

纯终端模式下，上述本地菜单快捷键会自动停用，所有按键原样透传给远端。

---

## 开发、测试与构建

### 环境要求

- macOS 13+（Go 运行时按 macOS 13.0 链接）
- Go 1.26+（Wails v2.16 最低要求 Go 1.25+）
- Node.js 20+（用于 Vue 3 + TypeScript + Vite 前端构建及前端单元测试）
- `wails` CLI：`go install github.com/wailsapp/wails/v2/cmd/wails@v2.16.0`

默认情况下，`build.sh` 会自动探测本地最新工具链，并配置 `goproxy.cn` / `npmmirror` 镜像（也可通过环境变量覆盖）。

```bash
./build.sh test     # 运行 Go 竞态测试（含进程内 SSH 端到端测试）
./build.sh build    # 编译前端并打包到 build/bin/hexshell.app
./build.sh app      # 打包并立即启动应用
./build.sh dev      # 启动 Wails 热重载开发模式
```

前端构建与单元测试：

```bash
cd frontend
npm run build                  # vue-tsc 类型检查 + vite 生产打包
node --test tests/*.test.mjs   # 运行前端核心逻辑单元测试（35 项用例）
```

如需跳过依赖交互式弹窗的 macOS 钥匙串测试（例如 CI 或无头终端环境）：

```bash
HEXSHELL_SKIP_KEYCHAIN_TEST=1 ./build.sh test
```

端到端无头自检脚本（验证真实渲染、输入回显、SFTP 自动展开、上传、拖拽路由、粘贴上传、SFTP-SUDO 与面板宽度持久化，结束时自动恢复原有数据）：

```bash
./scripts/selftest.sh
```

### GitHub Actions 自动测试与发布打包

仓库内置两套 GitHub Actions 工作流（均基于 `macos-15` 运行，零配置即可直接使用）：

- **[CI](.github/workflows/ci.yml)**：在 `main`/`master` 推送和 PR 时自动执行前端类型检查与打包、35 项前端单测、Go 竞态测试及 macOS `.app` 构建校验。
- **[Release macOS](.github/workflows/release.yml)**：推送形如 `v0.2.0` 的标签（或在 Actions 页面手动点击 `Run workflow`）后自动运行测试并并行打包三种架构：
  - `HexShell-<version>-macos-arm64.{dmg,zip}`（Apple Silicon）
  - `HexShell-<version>-macos-amd64.{dmg,zip}`（Intel x86_64）
  - `HexShell-<version>-macos-universal.{dmg,zip}`（Universal 通用版）
  - 标签触发时自动生成 `SHA256SUMS.txt` 并发布 GitHub Release（含 `-` 后缀的标签如 `v0.3.0-beta.1` 自动标为 Pre-release）。

发布新版本只需：

```bash
git tag v0.2.0
git push origin v0.2.0
```

默认采用 ad-hoc 签名，无需配置任何 Secret。如后续需要正式 Apple Developer ID 签名与公证，在仓库 **Settings → Secrets and variables → Actions** 中按需配置以下 Secrets 即可自动启用：

| Secret | 说明 |
| --- | --- |
| `APPLE_CERTIFICATE_P12` | Developer ID Application `.p12` 证书的 Base64 编码 |
| `APPLE_CERTIFICATE_PASSWORD` | `.p12` 证书导出密码 |
| `APPLE_SIGNING_IDENTITY` | 证书签名身份名称（如 `Developer ID Application: Name (TEAMID)`） |
| `APPLE_ID` / `APPLE_TEAM_ID` / `APPLE_APP_SPECIFIC_PASSWORD` | 可选，用于 `notarytool` 公证与 `stapler` 装订票据 |

### 与 HexHub Shell 功能对照

| HexHub 的 Shell 功能 | HexShell | 说明 |
| --- | --- | --- |
| SSH 连接配置（标准 / 隧道 / 代理 / 环境变量 / 高级） | 已实现 | 完整字段支持 |
| 认证：密码 / 私钥 / 私钥口令 / ssh-agent / 不验证 / 键盘交互 | 已实现 | 跳板机私钥与口令独立配置，支持 OTP 弹窗 |
| 代理：HTTP / HTTPS / SOCKS5 / SSH 跳板 | 已实现 | 支持代理认证与独立超时 |
| 隧道：本地 / 远程 / 本地 SOCKS5 / 远程 SOCKS5 | 已实现 | 支持自动启动、禁用与断线重连自动恢复 |
| 交互终端 | 已实现 | xterm.js 6，远端默认 `xterm-256color` |
| 多标签 + 水平 / 垂直分屏 | 已实现 | 分屏为同资产独立会话 |
| SFTP 浏览、过滤、排序、上传、下载、权限、在线编辑、图片预览 | 已实现 | 含目录递归、覆盖确认与远程解压 |
| 实时远程日志追踪（Tail） | 已实现 | 增量拉取、关键词过滤、高亮与自动滚底 |
| 启用 SFTP 自动展开、拖拽上传、粘贴上传 | 已实现 | 粘贴上传由 Go 读取 NSPasteboard |
| 传输中心弹窗与同步历史 | 已实现 | 并发分片传输、取消任务与按方向筛选 |
| 命令历史、快捷命令、输入广播、批量执行 | 已实现 | 历史敏感输入过滤；生产/多会话高危命令二次确认 |
| 终端高亮、会话录制、OSC 7 目录联动 | 已实现 | 自定义高亮整体覆盖内置规则 |
| 导入导出、批量修改、主机指纹校验 | 已实现 | 指纹变更默认拒绝；后端另提供 `CopyID` 公钥推送绑定 |
| SFTP-SUDO、面板宽度拖拽 | 已实现 | 提权后真实列目录验证，宽度持久化 |
| 会话之间复制文件 | 已实现 | 本机中转，右键「复制到服务器」 |
| JAR 快速部署 | 已实现 | 自动探测进程与启动参数 |
| X11 转发 / lrzsz / trzsz | 未实现 | 界面开关保持禁用 |
| `hex-rz` / `hex-sz` / `hex-edit` / `hex-open` | 未实现 | 原工具私有命令，未复刻 |
| 数据库客户端 / SQL 编辑器 | 不做 | 明确不在范围之内 |

### 代码结构

```text
.github/workflows/                     GitHub Actions CI 测试与 macOS 多架构发布工作流
main.go                                窗口配置、原生菜单快捷键、单实例锁
app.go                                 暴露给前端的 Wails 绑定 API
external_launch.go                     外部堡垒机（如明御）唤起协议与参数解析
internal/model/                        前后端共享数据模型（不含明文密钥）
internal/store/                        JSON 持久化存储（资产、设置、快捷命令、历史）
internal/secret/                       macOS 钥匙串存取封装
internal/sshx/                         SSH 拨号、会话、SFTP、分片传输、日志 Tail、解压、隧道、代理、JAR 部署
frontend/vite.config.ts                Vite 构建与 vendor 分包策略（vue / icons / xterm）
frontend/src/App.vue                   主工作台框架、标签、分屏、侧栏与异步弹窗调度
frontend/src/components/               终端、SFTP、连接编辑器、设置、遥测、快捷命令与右键菜单组件
frontend/src/components/sftp/          按需懒加载的 SFTP 弹窗集合（编辑器、日志追踪、预览、权限、跨服复制、传输中心）
frontend/src/lib/                      纯逻辑工具（高危命令检测、目录过滤排序、敏感历史过滤、高亮预设、自检脚本）
frontend/tests/                        基于 node:test 的前端核心逻辑单测与 UI 冒烟测试
```

四个关键实现细节：

- **分片并发传输**：≥ 2 MiB 的文件切分为 1 MiB 分片，4 个 worker 并行读写；任一分片失败自动丢弃残片并回退单流传输。
- **首帧横幅防丢失**：`OpenSession` 返回时远端可能已输出登录横幅，后端先缓冲最多 512 KB 输出，待前端终端挂载后调用 `ReadySession` 完整回放。
- **ANSI 安全高亮**：高亮引擎仅处理可打印文本片段，CSI / OSC 控制序列原样透传；非法正则自动跳过，不中断终端渲染。
- **按需懒加载与首屏瘦身**：所有非首屏弹窗、SFTP 面板与 xterm 终端组件均通过 `defineAsyncComponent` 延迟加载，首屏实际加载 JS 约 216 kB（gzip 76 kB），xterm 运行时（~496 kB）仅在首次打开终端会话时按需加载。

### 已知限制

- 当前构建采用 ad-hoc 签名；公开分发需配置 Apple Developer ID 签名与公证
- X11 转发、lrzsz / trzsz 与 `hex-*` 增强命令暂未实现
- 分屏本质上是同一资产下的多个独立 SSH 会话，并非远端终端多路复用（如 `tmux`）
- 单实例锁标识为 `com.hexshell.desktop`，同一时间仅保留一个主窗口

### 参与贡献与开源协议

欢迎提交 Issue 或 Pull Request，开发与自测流程请见 [CONTRIBUTING.md](CONTRIBUTING.md)。

本项目基于 [Apache License 2.0](LICENSE) 开源。
