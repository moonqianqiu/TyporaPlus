# 技术手册（原理与实现）

本文只写**当前有效**的原理与实现。其他主题各有单一出处：

- 新版安装包怎么核查、实测记录 → [RELEASE-CHECK.md](RELEASE-CHECK.md)
- 各 Typora 版本支持状态、未验证项、已知风险 → [COMPATIBILITY.md](COMPATIBILITY.md)
- 日志判据、常见问题、实机验证 → [TROUBLESHOOTING.md](TROUBLESHOOTING.md)
- 版本历史与机制改造对照 → [CHANGELOG.md](CHANGELOG.md)
- 1.14.10 逆向证据 → [REVERSE-1.14.10/REVERSE-1.14.10.md](REVERSE-1.14.10/REVERSE-1.14.10.md)
- 文档怎么维护 → [DOC-MAINTENANCE.md](DOC-MAINTENANCE.md)

---

## 一、注入原理

### 1.1 为什么能改

Typora 是 Electron 应用，主进程代码在 `resources/app.asar` 里：

- `app.asar` 内只有 3 个文件：`atom.compiled.dist.jsc`（V8 字节码，改不动）、`launch.dist.js`（纯 JS 文本，**最早执行的入口**）、`package.json`；
- `launch.dist.js` 是明文且最先执行 —— 所有补丁都选它做注入点；
- `lib.asar`、`node_modules.asar` **不需要改动**：授权校验走的是 Node 的 `crypto` / `fs` / `net` 等 API，在更早的 JS 层面劫持即可；
- `Typora.exe` 里的 Electron 保险丝 `OnlyLoadAppFromAsar = 1` 必须翻成 `0`，Electron 才会在 `app.asar` 缺失时回退加载解包目录 `resources/app/`。

> 授权链路的完整逆向证据（字符串偏移、机器码字段、公钥存放、路线评估）见 [docs/REVERSE-1.14.10/](REVERSE-1.14.10/REVERSE-1.14.10.md)。

### 1.2 补丁落地流程（激活时发生什么）

```
校验安装目录
  → 不保留备份（默认）：在 %TEMP%\typoratool-backup-* 临时备份 Typora.exe（app.asar 直接改名保留原字节）
  → 清理试用期数据
  → 解包 app.asar → resources\app\
  → 保存原始 launch.dist.js → resources\app\launch.dist.orig.js
  → 原 app.asar 移出原位置：
      不保留备份 → resources\app\app.asar.orig
      保留备份   → resources\app.asar.bak
  → 备份 Typora.exe（保留备份 → Typora.exe.bak；默认用临时备份）
  → 翻转 OnlyLoadAppFromAsar 1→0
  → 注入 launch.dist.js（窄 fs 重定向 + 授权实体等）
  → 写入注册表授权 SLicense / IDate
  → 不保留备份：清理临时备份目录；启动 Typora
```

`resources\app.asar` 必须离开原位置：Electron 即使关闭了 OnlyLoadAppFromAsar，也会在原 `app.asar` 仍存在时优先加载归档而不是解包目录 `resources\app\`。因此默认模式把原归档移入 `resources\app\app.asar.orig`（不是 `.bak` 命名，但保留原始字节供回滚）；勾选保留备份时则改名为 `resources\app.asar.bak`。

半途失败时，已完成的破坏性步骤按逆序撤销（`patcher/patch.go` 的 `undo` 栈），包括解包目录、`launch.dist.orig.js`、`app\app.asar.orig` 或 `app.asar.bak`、`Typora.exe` 与已写入的授权注册表值；默认模式从 `%TEMP%` 恢复 `Typora.exe` 时先复制到安装目录临时文件再原子替换，避免跨卷 `Rename` 失败；若撤销成功会清理临时备份，若撤销本身失败则保留临时备份并在错误里给出路径；成功路径临时备份清理失败会在日志中给出保留路径。回滚 `RollbackPatch` 先从 `Typora.exe.bak` 还原 exe（默认模式没有 `.bak` 时把 `OnlyLoadAppFromAsar` 翻回 `1`），再还原 `app.asar`（来自 `app.asar.bak` 或 `app\app.asar.orig`），删除解包目录并清理授权注册表值；`StateUnknown` 时明确报错，不会误报回滚成功。

**激活后安装目录的变更**：

| 文件 | 操作 |
|---|---|
| `Typora.exe` | 修改 Fuses（仅 1 位：`OnlyLoadAppFromAsar` 1→0） |
| `Typora.exe.bak` | 仅勾选「保留回滚备份」时创建（原始 exe） |
| `resources/app.asar` | 移出原位置：默认 → `resources/app/app.asar.orig`；勾选保留备份 → `resources/app.asar.bak` |
| `resources/app/` | 新建（解包目录，含注入后的 `launch.dist.js` 与未修改的 `launch.dist.orig.js`） |
| `resources/app.bak/` | 旧版本遗留目录，不再创建（回滚时若发现会清理） |
| `%TEMP%/typoratool-backup-*` | 默认模式下补丁期间仅临时备份 `Typora.exe`（`app.asar` 改名保留原字节，不复制），补丁成功后删除 |

工具不读写 `%USERPROFILE%\.typoratool.json`，也不写调试日志；安装目录之外仅保留必要的注册表授权值，以及补丁期间自动清理的临时备份。旧版本遗留的 `.typoratool.json` / `%TEMP%\typoratool-debug.log` 不会被自动删除（也没有「清理旧缓存」按钮）。

**注册表值**（`HKCU\Software\Typora`，键不存在时自动创建；提权场景重定向回原登录用户，见 §2.3）：

```
SLicense = "RHJlYW1OeWE=#0#1/1/2059"     ← base64("DreamNya") # 计数器 # 远期有效期
IDate    = "{当天日期 MM/DD/YYYY}"
MFp      = "<本机真实 fingerprint>"      ← 注入代码运行时写入的指纹缓存
```

**清理的试用期数据**（`patcher.CleanTrialData`）：`%APPDATA%\Typora` 下的 Chromium 存储目录（`Local Storage`、`Session Storage`、`SharedStorage`、`DIPS`、`Code Cache`、`Cache`、`GPUCache`、`DawnGraphiteCache`、`DawnWebGPUCache`、`Shared Dictionary`、`Network`）与注册表试用值（`SLicense`、`IDate`、`TrialStart`、`TDate`、`FirstLaunch`、`LaunchCount`）。

### 1.3 注入模板都做了什么

注入代码由 `typoraGO/src/patcher/hook.go` 的 `hookTemplate` 生成（`BuildHookCode` / `InjectHook`），**最终写进 `launch.dist.js` 的那段 JS 代码**：

| 机制 | 作用 |
|---|---|
| `fs` / `fs.promises` Hook | **窄重定向**：只把 `resources\app\launch.dist.js` 的读取重定向到同目录 `launch.dist.orig.js`，让完整性校验仍读到未修改的原始入口；不再复制整个 app 目录到 `app.bak\` |
| `crypto.publicDecrypt` / `privateDecrypt` Hook | 不真验签，返回本地构造的授权实体（`deviceId`、`fingerprint`、`email`、`license: "May your code always compile and your tests pass."`、`version`、`date`、`type: "Blessing"`） |
| `net.request` / `protocol.handle` / `net.fetch` 拦截 | 对 `api/client/activate`、`api/client/renew` 请求返回伪成功响应 |
| 自动更新拦截 `isUpdateUrl()` | 拦掉 `typora.io` / `typoraio.cn` 域下 `/releases/`、`downloads.typoraio`、`download.typora`、`typora-update` 的 4 个网络出口（`globalThis.fetch`、`electron.net.request`、`electron.protocol.handle("https")`、`electron.net.fetch`），命中返回 204 |
| `2nd` 定时器屏蔽 `__hookSetTimeout` | 拦截启动 120 秒内注册的、延迟落在 520000~545000ms 的第一个定时器（Typora 约 530 秒后的概率性二次校验，约 20% 概率无条件吊销授权），返回永不触发的假 timer；只拦一次 |
| `restoreSLicense` / `refreshIDate` | 每 5 秒检查 `SLicense` 被清空即写回；启动即执行 + 每 30 分钟把 `IDate` 写回当天 |
| 指纹预热 `__warmRealFp` + `MFp` 缓存 | jsc 加载前每 8ms 轮询 `electron.ipcMain._invokeHandlers["license.machineCode"]`，一注册就取本机真实 fingerprint 写入 `HKCU\Software\Typora\MFp`，之后每次启动同步命中缓存 |
| `__getRealFp()` | 懒取兜底：各伪实体实例化后把 `fingerprint` 覆盖为运行时真实值 |

各项机制的首次引入版本与改动原因见 [CHANGELOG.md](CHANGELOG.md) 文末「历史机制改造对照」。

**注入位置**：由 `patcher.FindFirstRequire` 定位第一个**完整语句** `require(...);`（规则见 [RELEASE-CHECK.md](RELEASE-CHECK.md) §4.4，不是简单正则）。`launch.dist.js` 开头的 `require("module");` 命中（char 98–115），插入点在其后（char 116），位于 `require("./atom.compiled.dist.jsc")` 之前，Hook 早于业务代码执行。

**⚠️ 修改模板的纪律**：`hookTemplate` 是补丁行为本体。改动它（或注入位置）后必须在真实 Typora 上实机验证 —— 启动后 `%APPDATA%\Typora\typora.log` 出现 `[L] pass`，且 `[machineCode]` 行排在许可校验之前。没有实机验证条件的改动不要提交。

---

## 二、typoratool（Go 版）实现

### 2.1 包结构与职责

```
typoraGO/src/
├── main.go        入口：命令行参数、提权、单实例锁、控制台菜单与 --status/--activate/--rollback
├── core.go        控制台与图形界面共用：resolveActivation（机器码/邮箱解析）、inspect（状态检查）
├── gui.go         图形界面（业务层）：布局、消息路由、动作、教程窗口
├── ui/            原生 Win32 控件封装：窗口 / DPI / 自绘按钮 / 复选框 / 调色板 / 消息 / 文件夹选择框
├── console/       控制台界面（--cli 用）
├── system/        Windows 系统层：注册表、进程、提权、用户 hive 重定向、系统自检
├── asar/          asar 归档解析与解包（只读）
├── fuses/         Electron 保险丝读写（关闭/恢复 OnlyLoadAppFromAsar）
└── patcher/       补丁核心：实体 / 机器码 / 注入模板 / 补丁 / 回滚
```

依赖方向单向：`main → ui / console / patcher / system`，`patcher → asar / fuses / system`，无循环依赖、无第三方包（全部 syscall 直调）。

`typoraGO/tools/releasecheck/` 是新版兼容性核查工具（独立 `main` 包，由 `tools/check-release.ps1` 调用），不参与 `typoratool.exe` 构建。

### 2.2 激活与回滚核心

- **机器码**：命令行/控制台菜单显式传入 `--machine` 时解析该值；否则 `AutoMachineCode` —— `fingerprint` 优先取注册表 `MFp`，取不到用占位符 `auto`（运行时由注入代码覆盖为本机真实值），`deviceId` 用随机 16 位十六进制，`version` 取 Typora 版本号。
- **邮箱**：显式传入优先，否则 `AutoEmail()`（`<用户名>@local.device`）。
- 两者都在 `core.go` 的 `resolveActivation` 里解析，GUI 与 CLI 共用；**不落盘**，仅本次进程内存有效，也不读写 `%USERPROFILE%\.typoratool.json`。
- **备份开关**：GUI 复选框「保留回滚备份」（默认不勾）与 CLI `--keep-backup` 对应；不勾时仅在 `%TEMP%\typoratool-backup-*` 临时备份 `Typora.exe`，成功后清理；勾上时在安装目录保留 `Typora.exe.bak` / `app.asar.bak`。
- **状态检查**：`core.go` 的 `inspect` 返回 `statusInfo`（校验结果、状态描述、版本号、`app.asar`/`app.asar.bak`/`app.asar.orig`/`app` 目录/exe 备份是否存在、保险丝状态、是否已注入、注册表 `SLicense`/`IDate`），`--status` 与 GUI「刷新状态」共用。

### 2.3 提权与用户注册表重定向

- 非管理员启动时，`system.RelaunchElevated` 用 `ShellExecuteW("runas")` 重启自己，并把原登录用户的 **SID 与配置目录**通过内部参数 `--user-sid` / `--user-profile` 传给提权后的进程。
- 提权后的进程调用 `system.UseUserHive`：把 HKCU 操作重定向到原用户——若 `HKEY_USERS\<SID>` 已挂载（含本机已登录用户），直接指向该键；否则把原用户的 `NTUSER.DAT` 临时挂到 `HKEY_USERS\TyporaTool_HKU_<SID>` 再重定向。无论命令行直接退出（`--status` / `--activate` / `--rollback`）还是控制台 EOF 退出，退出前都会清理重定向状态并卸载本工具临时挂载的配置单元，确保授权值写入**真正运行 Typora 的用户**。
- `RegWriteString` 在键不存在时会自动创建（`RegCreateKeyW`），不再报错误码 2。

### 2.4 图形界面（Win32 自绘）

- 布局：主窗口 640×520、使用教程窗口 760×640（96 DPI 基准），Per-Monitor V2 DPI 感知（清单 + 运行时 `SetProcessDpiAwarenessContext` 双保险）；
- 所有按钮走 owner-draw 自绘（`ui.StyleOwnerButton`）：强调按钮（一键激活）主色实心 `#2563EB`，次要按钮浅灰底 `#EEF2F7`（按下 `#E2E8F0`、禁用 `#F1F5F9`），「复制」「清空」为白底透明按钮，含按下 / 禁用态配色，圆角 10px；
- 背景与卡片通过 `SetBackdrop` 自绘：窗口背景 `#F2F5FA`，卡片白底 `#FFFFFF`、`#E2E8F0` 描边与阴影，正文 `#0F172A`、次要文字 `#64748B`；卡片内标签与日志区经 `SetPanel` 使用白底（`WM_CTLCOLORSTATIC` / `WM_CTLCOLOREDIT` / `WM_CTLCOLORBTN`）；日志区使用多行只读 `EDIT`（`ui.StyleLogPlain`，含 `WS_VSCROLL`），内容上下内边距 2px，标题行与正文紧贴分隔线；
- 操作按钮下方为复选框「保留回滚备份」，默认不勾；动作执行期间该复选框与按钮、路径框一起禁用，结束后恢复；
- 单实例锁（命名互斥体 `Local\TyporaTool.SingleInstance`）：重复双击只把已有窗口唤到前台；
- 窗口类按基类名只注册一次并复用，所有窗口共用一个 WndProc 回调按 HWND 分派到对应 `App`；窗口销毁时清理实例映射与字体句柄。执行动作或刷新状态期间统一禁用操作控件，状态刷新完成后恢复；
- 使用教程窗口在独立线程创建（窗口与其消息循环必须同一 OS 线程），关闭时结束对应消息循环；界面同样用 `SetBackdrop` 自绘两列六张圆角卡片、品牌 Logo、标题强调条与步骤圆标，标题/正文全部为 `STATIC` 标签（单行 `ui.StyleLabel` 垂直居中，多行段落 `ui.StyleParagraph` 左对齐自动换行），不再使用多行 `EDIT`。
