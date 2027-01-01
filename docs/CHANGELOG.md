# 更新日志

本项目所有重要变更记录于此文件。本文件从 v1.0.6 起保留；更早的 v1.0.0~v1.0.5 记录已随仓库精简裁剪（可在 git 历史中查看）。

格式参考 [Keep a Changelog](https://keepachangelog.com/)，版本号遵循语义化版本（SemVer）。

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
