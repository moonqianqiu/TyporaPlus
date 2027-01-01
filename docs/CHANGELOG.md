# 更新日志

本项目所有重要变更记录于此文件。版本流水账从 v1.0.6 起保留；更早的 v1.0.0~v1.0.5 发行记录已随仓库精简裁剪（可在 git 历史中查看），文末「历史机制改造对照」保留机制级摘要。

格式参考 [Keep a Changelog](https://keepachangelog.com/)，版本号遵循语义化版本（SemVer）。

---

## [1.2.1] - 2027-01-02

### 变更
- **使用教程窗口重做**：由朴素多行文本框改为与主界面一致的 760×640 浅色卡片式界面——顶部品牌 Logo 与标题，两列六张圆角卡片（快速开始、备份与回滚、轻量便携、机器码与邮箱、安装位置、常见问题），步骤使用蓝色圆标，段落改用左对齐多行 `STATIC`（新增 `ui.StyleParagraph`）。
- **教程文案同步现状**：移除已不存在的「绿色版」与旧版离线激活/控制台操作说明，统一为机器码与邮箱自动处理、安装位置示例与选层自动纠正、默认与勾选两种备份模式及回滚说明，并压缩常见问题为三条简短回答。
- **主界面紧凑化**：主窗口保持 640×520，上半区收紧布局为日志腾出空间；路径卡去掉「安装位置」小标签，复选框精简为「保留回滚备份」，初始日志精简为单行「就绪」；日志标题与正文间距收紧，日志框改为带纵向滚动条（`WS_VSCROLL`）并可视 9 行。
- 清理教程重做后不再使用的 `ui.StyleLogEdit` 与 `wsBorder` 样式常量（`wsVScroll` 改用于日志滚动条），并同步 `typoraGO/README.md` 与 `docs/TECHNICAL.md` 的界面与教程描述。
- **激活实体署名改为英文祝福**：`license` 由 `Cracked_By_DreamNya` 改为 `May your code always compile and your tests pass.`，`type` 由 `DreamNya` 改为 `Blessing`；注册表 `SLicense` 格式保持不变。

### 验证
- `gofmt`、`go vet ./...`、`git diff --check` 通过；临时副本构建通过；`PrintWindow` 截取主界面与教程窗口核对布局完整、文字未明显裁切。
- 日志框确认带 `WS_VSCROLL`（样式 `0x50211844`），注入 40 行后滚动范围 `nMax=40 / nPage=9`，发送滚动消息后 `nPos` 与首行均从 0 变为 8。
- 激活实体序列化确认 `license`/`type` 已替换为新值且不再含 `DreamNya`；`go vet ./...` 与临时副本构建通过（未改动真实 Typora 安装目录）。

### 提交
- 以 `git rev-parse v1.2.1` 为准。

## [1.2.0] - 2027-01-02

### 变更
- **图形界面重做**：窗口标题与顶部品牌统一为 `TyporaPlus`；改为浅色卡片式紧凑布局（640×520），自绘圆角按钮、复选框、卡片阴影与顶部强调条；安装位置改成无边框圆角输入框并修正文字垂直居中；所有标签统一垂直居中；日志区收紧并增加「复制」「清空」按钮；去掉副标题、右上角标与底部提示；教程窗口、控制台抬头与提示框标题同步品牌名。
- 清理界面重做后遗留的未使用配色、样式常量与旧配色别名。

### 验证
- 卡片界面的路径读取、复选框切换、日志复制到剪贴板与清空冒烟验证通过；标签垂直居中后截图核对布局。
- `gofmt`、`go vet ./...`、`git diff --check` 通过；清理未使用符号后以临时副本执行 `go build -buildvcs=false -trimpath -ldflags '-s -w -H=windowsgui'` 通过。

### 提交
- 以 `git rev-parse v1.2.0` 为准。

## [1.0.9] - 2027-01-01

### 变更
- **完全绿色化**：移除 `%USERPROFILE%\.typoratool.json` 配置缓存读写与 `TYPORATOOL_DEBUG` 调试日志；安装目录/机器码/邮箱仅本次运行内存有效，旧缓存与旧调试日志不自动处理，也不提供清理按钮。
- **移除 `resources\app.bak\` 整目录副本**：fs 重定向改为窄 Hook，仅把 `resources\app\launch.dist.js` 的读取重定向到同目录 `launch.dist.orig.js`；不再复制整个 app 目录。
- **备份改为可选**：GUI 增加复选框「保留回滚备份」（默认不勾，CLI 对应 `--keep-backup`）。默认模式补丁期间只在 `%TEMP%\typoratool-backup-*` 临时备份 `Typora.exe`（`app.asar` 直接改名保留原字节）并在成功后清理，原 `app.asar` 移入 `resources\app\app.asar.orig`（Electron 只有原 `app.asar` 缺席时才加载解包目录）；勾选时在安装目录保留 `Typora.exe.bak` / `app.asar.bak`。回滚在无 `.bak` 模式下通过反向恢复 `OnlyLoadAppFromAsar`、移回 `app.asar.orig` 完成。
- `--status` 与 `releasecheck` 同步新布局；文档同步备份、缓存与状态字段说明。
- **失败回滚恢复修正**：默认模式临时备份位于 `%TEMP%`，可能与安装目录跨卷；原先 undo 先删 `Typora.exe` 再 `Rename` 跨卷会失败并丢失 exe，现改为先复制到安装目录临时文件再原子替换；保留备份模式直接同目录替换 `.bak`。成功路径临时备份清理失败会在日志中给出保留路径；`releasecheck` 增加 `--keep-backup` 往返断言。

### 验证
- `go build ./src` 通过；隔离 1.14.15 副本实测默认模式与 `--keep-backup` 模式打补丁/回滚，`Typora.exe` 与 `app.asar` 哈希均还原，临时备份目录清理干净；默认模式启动 Typora 日志出现 `[L] pass`，无 `Integrity check failed`，4 个进程稳定存活。
- `releasecheck` 在隔离夹具上通过：`PASS=46 FAIL=0 WARN=1`（唯一 WARN 为可选锚点 `privateDecrypt` 缺失），覆盖默认模式与 `--keep-backup` 往返；跨卷恢复 `Typora.exe` 单测通过。

### 提交
- 以 `git rev-parse v1.0.9` 为准。

---

## [1.0.8] - 2026-12-30

### 说明
- **绿色版内置 Typora 由 1.14.17 升级到 1.14.18**（issue #6：反馈 1.14.17 对 Mermaid 渲染异常）。官方 1.14.18 更新说明只有一条：`Fix mermaid rendering.`（绿色版已随仓库精简移除，本版仅保留兼容性核查记录）。
- **补丁模板与 Go 工具源码均未改**。`typoratool-v1.0.8.exe` 是打 tag 后用同一份源码重编的二进制，仅嵌入的 VCS 元数据随 tag 变化。

### 验证
- **官方安装包**：Authenticode 签名 `Valid`，签署者 Qiyun (Shanghai) Technology Co., Ltd.，`FileVersion` / `ProductVersion` 均为 `1.14.18`；SHA256 `459E34A1240010FB54D05CDC830778CC118C9A685132A13F3369C191BBECDF1E`。安装包内 `resources/package.json`：`version` = `1.14.18`，`releaseId` = `1df8b0e1`。
- **补丁兼容**：在隔离目录用 `typoratool.exe`（v1.0.7，`TYPORATOOL_TEST=1` 不写真实注册表、不清真实 `%APPDATA%\Typora`）打补丁后实际启动一次：`%APPDATA%\Typora\typora.log` 在 `renewLicense` 之后出现 `[L] pass`，随后记录 `typora version: 1.14.18`。
- **相对 1.14.17 的文件变化**：`Typora.exe`、`resources\appsrc\window\frame.js`、`resources\window.html`、`resources\package.json` 及若干 Chromium / 原生 DLL 有变化；`lib.asar`、`node_modules.asar` 哈希一致。
- **Mermaid 实测**：含 `graph TD` 流程图与 `sequenceDiagram` 时序图的 Markdown 在 1.14.18 打开渲染正常（1.14.17 对这两张基础图也能显示，issue #6 未附具体失败图表，未能复现其异常）。

### 提交
- 以 `git rev-parse v1.0.8` 为准。

---

## [1.0.7] - 2026-12-16

### 修复
- **Go 版 `typoratool.exe` 注册表缺键激活失败**：`HKCU\Software\Typora` 不存在时，原流程直接打开该键，报「激活失败: 打开注册表键失败（Software\Typora）：错误码 2」。现在写入授权值前会自动补建注册表键。
- **UAC 提权后写入错误用户配置**：以内置 Administrator 确认提权时，进程 `HKCU` 会切换到 Administrator。现在提权前保存原登录用户 SID 与配置目录（`--user-sid` / `--user-profile`），提权后把注册表操作重定向回原用户（临时挂载其 `NTUSER.DAT`），确保 `SLicense` / `IDate` 写入实际运行 Typora 的用户配置。

### 新增
- **注册表缺键写入回归测试**（`typoraGO/src/system/registry_test.go`）：验证键不存在时 `RegWriteString` 能创建并写回值。该文件按约定不纳入 git，构建前本地执行。

### 验证
- `go build ./src`、`go test ./src/...` 通过。
- 实机回滚为官方原版后，删除 `HKCU\Software\Typora` 键，再用修复后的 `typoratool.exe` 全新激活：注册表键被自动创建，`SLicense` / `IDate` 写入成功，Typora 正常启动，`--status` 显示已打补丁。

### 变更
- **脚本版停止独立发行**（维护者决定），源码此后迁至 `script-release/` 归档；已于本次仓库精简时移除。
- `dist\typoratool-v1.0.7.exe` 由 `typoraGO\` 源码重新编译；`dist\`、`typoraGO\*.exe` 与本地测试文件均不进 git。

---

## [1.0.6] - 2026-10-24

### 新增：Go 版激活工具 typoratool（`typoraGO/`）
- **形态**：2.9MB 单文件 exe，零第三方依赖，不需要 Node.js；默认原生 Win32 图形界面（不弹 CMD 窗口），`--cli` 进控制台菜单，另有 `--status` / `--activate --yes` / `--rollback --yes` 可脚本化。
- **全自动激活**：机器码与邮箱自动生成（本地校验只比对 fingerprint，运行时由注入代码取本机真实值覆盖；deviceId 不参与比对），无需用户粘贴任何内容。
- **界面细节**：单实例锁（重复双击只唤前台）、Per-Monitor V2 DPI 感知（清单 + 运行时双保险）、路径自动检测（App Paths → 常见位置）+「浏览…」+ 选错层级自动向上纠正、T 图标加绿勾徽章（与原版 Typora 区分）、激活/状态日志带 Typora 版本号。
- **工程**：源码按职责分包（`ui`/`console`/`system`/`asar`/`fuses`/`patcher`）；`build.bat` 一键编译（GUI 子系统，自动补生成图标资源）；图标由 `tools/make_icon.py` 从 Typora 原版 1024px T 图标按尺寸重绘。
- **验证**：本地测试覆盖 asar 往返/真实归档解包、保险丝翻转、机器码解码与自动生成、注入点定位、代码生成、假安装端到端（激活→校验→回滚→校验）；真机实测：回滚后 SHA256 与母本逐字节一致 → Go 工具全新激活 → `typora.log` 出现 `[L] pass`。
- **发行**：`typoratool-v1.0.6.exe` 单独发布。

### 修复：换机器必回「未激活 + 15 天试用」—— 根因是 fingerprint 覆盖的时序竞态
- **现象**：别人机器上激活后始终未激活；日志里 `SLicense` 有值、`pure = undefined` 之后直接 `no info` → `onUnfillLicense`，而 `[machineCode] <本机指纹>` 这一行出现在 `no info` **之后**。
- **根因**：`license.machineCode` 是**异步**处理器（返回 Promise），Typora 的首次许可校验却是**同步**取 fingerprint 的。v1.0.5 只在 5 个 hook 里临时调一次 `__getRealFp()`，永远慢半拍 —— 实体构建时 `__realFp` 仍是 null，只能用烘焙的指纹，于是**只有烘焙值＝本机值的那台机器能通过**，换机器必然 `no info`。
- **对照实验**（本机、全新 profile）：只把烘焙指纹改成假值 `AAAAAAAAAA`，立刻复现 `pure = undefined → no info → onUnfillLicense`，且 `[machineCode]` 在 35 行之后才出现 —— 与系统/环境无关，纯时序问题。
- **修复**（注入模板）：
  1. `const electron = require("electron")` 之后新增 `__warmRealFp()`：在 jsc 加载前就每 8ms 轮询，`license.machineCode` 一注册就立刻取本机指纹并缓存（实测 70–80ms 就位，首次校验在 250–310ms，稳赢）；
  2. 取到后把指纹写入 `HKCU\Software\Typora\MFp`，之后每次启动**同步命中**缓存，彻底消除竞态（指纹跨机器固定、跨版本稳定）；
  3. 原 `__getRealFp()` 懒取路径保留作兜底。
- **验证**（本机三种场景，以 `typora.log` 为准）：
  - 烘焙指纹改假 + 全新 profile + 无缓存 → `handle license.machineCode`(75ms) → `[machineCode]`(79ms) → `renew` → **`[L] pass`**；
  - 烘焙指纹与 deviceId **同时**改成别人机器的值（`AAAAAAAAAA` / `OTHERS-PC`）+ 全新 profile + 无缓存 → **`[L] pass`**（再次确认 deviceId 不参与比对）；
  - 真实路径（本机 profile，走注册表缓存）→ **`[L] pass`**。

### 其他（历史记录，相关文件已随精简移除）
- 绿色版启动器 `START-Typora.exe`（C#）、首次运行标记三态与快捷方式自检自愈、绿色版包说明文件等随绿色版一起移除；
- JS 脚本版源码（`typora_crack.js`、`start.bat` 等）随后续版本归档并在精简时移除。

---

## 历史机制改造对照（v1.0.0–v1.0.8）

> 本节由原 `docs/TECHNICAL.md` §5 并入。v1.0.0–v1.0.5 的发行记录已裁剪，仅保留机制摘要；JS 脚本版与绿色版已从仓库移除，下文提到它们仅作历史背景。

> 这里有两个版本号，别混：
> - **发行版本（v1.0.x）** = 本工具（注入模板 + 工具）的版本号
> - **Typora 原生版本（1.14.x）** = 被改造的软件版本

### 版本基线

| 版本 | 日期 | 主题 | 基于 Typora |
|---|---|---|---|
| v1.0.0 | 2026-07-20 | 首个可用版本（早期 JS 脚本版，已随精简移除） | 用户自装，未绑定 |
| v1.0.1 | 2026-07-26 | SLicense 定时恢复，堵 2nd 二次验证清空 | 用户自装，未绑定 |
| v1.0.2 | 2026-08-24 | 静默化试用弹窗（提前 + 高频恢复） | 用户自装，未绑定 |
| v1.0.3 | 2026-09-10 | 屏蔽 2nd 定时器，根治运行中「试用 0 天」 | 用户自装 |
| v1.0.4 | 2026-10-23 | 拦截自动更新，根治次日授权失效 | 实测于 1.14.10 |
| v1.0.5 | 2026-10-23 | 指纹运行时匹配（`__getRealFp`） | 1.14.10 |
| v1.0.6 | 2026-10-24 | 修指纹竞态（`__warmRealFp` + `MFp`）；引入 Go 版 typoratool | 1.14.10 |
| v1.0.7 | 2026-12-16 | 修 Go 工具注册表缺键与提权用户配置 | 1.14.17（历史绿色版内置） |
| v1.0.8 | 2026-12-30 | 绿色版内置 Typora 升 1.14.18（绿色版已随精简移除）；typoratool 同源码重编 | 1.14.18 |

### 改造总表（每行一项能力）

| 改造 | 首次生效版本 | 落在哪 | 解决的问题 |
|---|---|---|---|
| 注入 Hook（fs 重定向 + `crypto.publicDecrypt` + `protocol.handle`） | v1.0.0 | `typoraGO/src/patcher/hook.go` 注入模板 | 伪造授权实体、让 app 读 `app.bak\` |
| SLicense 定时恢复 | v1.0.1 | `restoreSLicense()` | 二次验证把注册表 license 清空 |
| 试用弹窗静默化（提前 + 高频） | v1.0.2 | `restoreSLicense()` + 窗口 dom-ready | 启动空窗期弹「试用 X 天」 |
| 2nd 定时器屏蔽 | v1.0.3 | `__hookSetTimeout` | 运行约 8 分 50 秒概率性无条件吊销 |
| IDate 兜底刷新 | v1.0.3 | `refreshIDate()` | 漏网吊销后显示「试用 0 天」 |
| `electron.net.request` 拦截 | v1.0.3 | 注入模板 | electron-fetch 走的是 net.request 而非 net.fetch |
| 自动更新拦截（4 个网络出口） | v1.0.4 | `isUpdateUrl()` | 静默更新覆盖补丁 → 次日失效 |
| 指纹运行时匹配（`__getRealFp`） | v1.0.5 | 注入模板 | 换机器后实体指纹与构建机不符 |
| **指纹预热 + 注册表缓存（`__warmRealFp` / `MFp`）** | **v1.0.6** | 注入模板 | **v1.0.5 的竞态：异步取指纹赶不上同步校验** |
| **Go 版激活工具 typoratool** | **v1.0.6** | `typoraGO/` | **图形界面、单文件 exe、零依赖，替代 Node 脚本** |
| **Go 工具自动创建 Typora 注册表键** | **v1.0.7** | `typoraGO/src/system/registry.go` | `HKCU\Software\Typora` 不存在时激活报错误码 2 |
| **UAC 提权保留原登录用户 HKCU** | **v1.0.7** | `typoraGO/src/system/elevate.go`、`registry.go`、`main.go` | 内置 Administrator 确认提权后授权写到错误用户 |
| **绿色版内置 Typora 升级到 1.14.18** | **v1.0.8** | 已随精简移除（兼容核查见 [RELEASE-CHECK.md](RELEASE-CHECK.md) §八） | 1.14.17 Mermaid 渲染异常；官方 1.14.18 更新说明：Fix mermaid rendering |

### 怎么用这张表

- **想知道某功能哪版加的** → 查「改造总表」的「首次生效版本」；v1.0.6+ 的详细修复记录见上方对应版本条目；
- **想改某块逻辑** → 查「落在哪」，再去对应文件；改注入模板务必读 [TECHNICAL.md](TECHNICAL.md) §1.3 的纪律与 [TROUBLESHOOTING.md](TROUBLESHOOTING.md) §一的判据表；
- **回退到某版行为** → 以「版本基线」的日期为基线查 git 历史（标签 `v1.0.x`），注意 v1.0.5 的已知缺陷。
