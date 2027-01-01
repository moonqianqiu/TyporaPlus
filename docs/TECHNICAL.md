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
校验安装目录 → 清理试用期数据 → 解包 app.asar → resources\app\
  → 备份 app → app.bak\  → app.asar 改名 app.asar.bak
  → 备份 Typora.exe → Typora.exe.bak，翻转 OnlyLoadAppFromAsar 1→0
  → 注入 launch.dist.js（第一个完整 require(...); 之后）
  → 写入注册表授权 SLicense / IDate
  → 启动 Typora
```

半途失败时，已完成的破坏性步骤按逆序撤销（`patcher/patch.go` 的 `undo` 栈），包括解包目录、`app.bak`/`app.asar.bak`/`Typora.exe.bak`、`app.asar`、`Typora.exe` 与已写入的授权注册表值；若回滚步骤自身遇到权限/占用等 I/O 错误，错误会连同原始失败原因一起返回，不会静默吞掉。回滚 `RollbackPatch` 按相反方向还原并删除授权注册表值；`StateUnknown` 时明确报错，不会误报回滚成功。

**激活后安装目录的变更**：

| 文件 | 操作 |
|---|---|
| `Typora.exe` | 修改 Fuses（仅 1 位：`OnlyLoadAppFromAsar`） |
| `Typora.exe.bak` | 新建/刷新（每次激活前从当前原版 exe 重新备份覆盖） |
| `resources/app.asar` | 重命名为 `app.asar.bak` |
| `resources/app/` | 新建（解包目录，含注入后的 `launch.dist.js`） |
| `resources/app.bak/` | 新建（解包目录的原始备份，fs hook 的重定向目标，**不可删除**，删了 Typora 启动即卡死） |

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
| `fs` / `fs.promises` Hook | 把 `resources\app\` 的读取重定向到 `resources\app.bak\`，让 Typora 仍读到原始文件 |
| `crypto.publicDecrypt` / `privateDecrypt` Hook | 不真验签，返回本地构造的授权实体（`deviceId`、`fingerprint`、`email`、`license: "Cracked_By_DreamNya"`、`version`、`date`、`type: "DreamNya"`） |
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
├── ui/            原生 Win32 控件封装：窗口 / DPI / 自绘按钮 / 调色板 / 消息 / 文件夹选择框
├── console/       控制台界面（--cli 用）
├── system/        Windows 系统层：注册表、进程、提权、用户 hive 重定向、系统自检
├── asar/          asar 归档解析与解包（只读）
├── fuses/         Electron 保险丝读写
└── patcher/       补丁核心：实体 / 机器码 / 注入模板 / 激活 / 回滚 / 配置缓存
```

依赖方向单向：`main → ui / console / patcher / system`，`patcher → asar / fuses / system`，无循环依赖、无第三方包（全部 syscall 直调）。

`typoraGO/tools/releasecheck/` 是新版兼容性核查工具（独立 `main` 包，由 `tools/check-release.ps1` 调用），不参与 `typoratool.exe` 构建。

### 2.2 激活与回滚核心

- **机器码**：缓存里的能用就用；没有或解析失败则 `AutoMachineCode` —— `fingerprint` 优先取注册表 `MFp`，取不到用占位符 `auto`（运行时由注入代码覆盖为本机真实值），`deviceId` 用随机 16 位十六进制，`version` 取 Typora 版本号。
- **邮箱**：缓存优先，否则 `AutoEmail()`（`<用户名>@local.device`）。
- 两者都在 `core.go` 的 `resolveActivation` 里解析并写回 `%USERPROFILE%\.typoratool.json`，GUI 与 CLI 共用。
- **状态检查**：`core.go` 的 `inspect` 返回 `statusInfo`（校验结果、状态描述、版本号、各备份/解包目录是否存在、保险丝状态、是否已注入、注册表 `SLicense`/`IDate`），`--status` 与 GUI「刷新状态」共用。

### 2.3 提权与用户注册表重定向

- 非管理员启动时，`system.RelaunchElevated` 用 `ShellExecuteW("runas")` 重启自己，并把原登录用户的 **SID 与配置目录**通过内部参数 `--user-sid` / `--user-profile` 传给提权后的进程。
- 提权后的进程调用 `system.UseUserHive`：把 HKCU 操作重定向到原用户——若 `HKEY_USERS\<SID>` 已挂载（含本机已登录用户），直接指向该键；否则把原用户的 `NTUSER.DAT` 临时挂到 `HKEY_USERS\TyporaTool_HKU_<SID>` 再重定向。无论命令行直接退出（`--status` / `--activate` / `--rollback`）还是控制台 EOF 退出，退出前都会清理重定向状态并卸载本工具临时挂载的配置单元，确保授权值写入**真正运行 Typora 的用户**。
- `RegWriteString` 在键不存在时会自动创建（`RegCreateKeyW`），不再报错误码 2。

### 2.4 图形界面（Win32 自绘）

- 布局：640×600（96 DPI 基准），Per-Monitor V2 DPI 感知（清单 + 运行时 `SetProcessDpiAwarenessContext` 双保险）；
- 所有按钮走 owner-draw 自绘（`ui.StyleOwnerButton`）：强调按钮（一键激活）主色实心 `#2563EB`、次要按钮白底描边 `#CBD5E1`，含按下 / 禁用态配色，圆角 8px；
- 窗口、标签、分组框统一浅色背景 `#F3F4F6`，日志区与教程正文白底 `#FFFFFF`（`WM_CTLCOLORSTATIC` / `WM_CTLCOLOREDIT` / `WM_CTLCOLORBTN`），底部提示文字为次要灰色；
- 单实例锁（命名互斥体 `Local\TyporaTool.SingleInstance`）：重复双击只把已有窗口唤到前台；
- 窗口类按基类名只注册一次并复用，所有窗口共用一个 WndProc 回调按 HWND 分派到对应 `App`；窗口销毁时清理实例映射与字体句柄。执行动作或刷新状态期间统一禁用操作控件，状态刷新完成后恢复；
- 教程窗口在独立线程创建（窗口与其消息循环必须同一 OS 线程），关闭时结束对应消息循环。
