# HexShell · Liquid Glass / Titanium 界面

本次方案已接入实际 Vue 页面。基于 Web Craft Pro 的液态玻璃、深钛黑、非对称布局、柔焦入场和减少动画规范，适配 SSH 桌面工作台。

## 设计与功能

| 区域 | 设计 | 操作与数据 |
| --- | --- | --- |
| 顶栏 | 46px 全宽磨砂顶栏，左侧集成 Logo、版本徽标与侧栏折叠键，右侧收纳会话标签与操作图标 | 为 macOS 交通灯预留 `80px` 左侧空白，保留窗口拖拽区与 1024px 宽度工具栏自适应收敛 |
| 首页 | 银灰玻璃主卡与翡翠色新建连接卡 | 最近四条连接、保存数量、环境数量均由当前资产计算；点击连接调用已有会话逻辑 |
| 侧栏 | 256px 浮岛玻璃卡片 | 保留搜索、分类、导入导出、批量操作与双击连接 |
| 会话 | 轻量标签、分组工具、终端舞台与滑出式 SFTP 文件面板 | 支持明暗双色终端、滑动水滴标签与视图切换、指针高光与底栏 Bento 遥测抽屉 |
| 弹窗 | 双栏 Studio 玻璃面板与柔化遮罩 | 新建连接与设置统一使用左导航 + 右卡片样式；设置页含水滴主题切换器与预览卡片 |
| 外观 | 浅色翡翠强调，深色香槟钛金强调 | 右上角即时切换并触发视口切换动画，桌面宿主中持久保存；保存失败回退并提示 |

首页底部的导入、快捷命令与偏好设置直接打开对应功能。`⌘K` / `Ctrl+K` 聚焦连接搜索；弹窗与纯终端模式下不拦截。侧栏搜索不影响首页最近连接列表。

## 动效与桌面适配

- 首页使用一次性柔焦入场；新建卡支持局部光泽和轻量悬停反馈。
- 系统 `prefers-reduced-motion` 和应用“关闭动画”都会停止新界面动画。
- 终端区不使用视差、滚轮翻页、循环背景动画，保证滚动与输入行为稳定。
- 使用本地 Logo、Lucide 图标与 CSS 图形，没有外部字体或图片请求。思源字体未安装时由系统 `sans-serif` 回退，已保存的字体偏好仍受尊重。
- 主要验证窗口为 1440 × 900 与应用最小尺寸 1024 × 640；小窗口首页允许纵向滚动。

## 预览

截图来自当前 Vue 页面及隔离的 Wails 模拟桥，使用 `192.0.2.x` 示例连接。截图不代表连接到真实服务器，模拟数据只存在于测试脚本中。

### 浅色工作台

![浅色工作台](screenshots/web-craft-home-light.png)

### 深色工作台

![深色工作台](screenshots/web-craft-home-dark.png)

### 新建连接

![新建连接](screenshots/web-craft-connection.png)

### 会话与文件面板（浅色 / 深色 Bento）

![会话与文件面板](screenshots/web-craft-session.png)

![深色会话与 Bento 遥测抽屉](screenshots/web-craft-session-dark.png)

### 设置与快捷操作

![设置弹窗](screenshots/web-craft-settings.png)

![快捷命令菜单](screenshots/web-craft-quickcmd.png)

![命令历史](screenshots/web-craft-history.png)

### 最小桌面窗口

![1024 × 640 工作台](screenshots/web-craft-compact.png)

![1024 × 640 会话](screenshots/web-craft-session-compact.png)

## 验证

- `cd frontend && npm run build`：类型检查和生产构建通过。现有主包仍有 Vite 500 KB 体积提示。
- `node --test frontend/tests/*.test.mjs`：24 项通过。新增回归覆盖异步连接成功后会话计数响应更新。
- Chrome / WebKit 浏览器检查通过：最近连接排序与数量、搜索隔离、主题保存与失败回退、主要弹窗入口、快捷键、减少动画、终端及 SFTP 挂载、最小窗口工具栏可见性。未发现页面运行异常。
- Web Craft Pro 的 `audit.mjs` 分别检查新首页和 `workbench.css`：均为 94/100，无失败项；唯一提示为没有官网式核心滚轮动效。这是桌面工作台的有意适配，不把评分当作性能测量。
- 未在真实远程主机上执行 SSH、上传、部署，也未重打包或安装桌面应用。

### 重跑浏览器检查

先在 `frontend` 中运行 `npm run dev -- --host 127.0.0.1`，再从仓库根目录运行：

```sh
node frontend/tests/workspace-ui.smoke.mjs chrome
node frontend/tests/workspace-ui.smoke.mjs webkit
```

检查脚本要求本机有 Playwright 和相应浏览器。Chrome 使用本机 Chrome；WebKit 默认使用 Playwright 管理的版本。脚本默认访问 5173 端口，可通过 `HEXSHELL_PREVIEW_URL` 指定实际地址；若复用外部 Playwright，可用 `PLAYWRIGHT_MODULE` 指定其入口文件，`HEXSHELL_WEBKIT_EXECUTABLE` 可指定已有 WebKit 启动器。脚本会重新生成本文的截图。

## 文件与来源

- `frontend/src/components/WorkspaceHome.vue`：首页布局与交互。
- `frontend/src/style.css`：明暗语义变量与基础样式。
- `frontend/src/workbench.css`：桌面外框、顶栏、标签、弹窗与动效的样式适配。
- `frontend/src/App.vue`：连接入口、主题切换、快捷键及响应式会话状态。
- `frontend/tests/workspace-ui.smoke.mjs`：隔离浏览器检查与截图。

设计来源：[GitUser-Ov/web-craft-pro](https://github.com/GitUser-Ov/web-craft-pro)，使用其 `SKILL.md`、`visual-tokens.md`、`motion-vocabulary.md`、`zero-cls-loading.md` 和静态审计脚本。没有安装额外 Skill 或运行时依赖。上游许可见 [web-craft-pro-LICENSE.txt](web-craft-pro-LICENSE.txt)。
