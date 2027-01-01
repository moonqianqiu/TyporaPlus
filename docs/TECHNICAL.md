# 技术手册

本文合并了原 `TECHNICAL.md`（注入原理）、`DOC/VERSIONS.md`（版本改造对照）、`DOC/COMPATIBILITY.md`（兼容性核查）与 `DOC/TROUBLESHOOTING.md`（排错手册）四份文档，内容以当前仓库保留的 **Go 版工具 typoratool** 为准。

相关文档：[docs/CHANGELOG.md](CHANGELOG.md)（更新日志）· [typoraGO/README.md](../typoraGO/README.md)（Go 版用法与开发）· [docs/REVERSE-1.14.10/REVERSE-1.14.10.md](REVERSE-1.14.10/REVERSE-1.14.10.md)（授权链路逆向报告）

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

半途失败时，已完成的破坏性步骤按逆序撤销（`patcher/patch.go` 的 `undo` 栈）。回滚 `RollbackPatch` 按相反方向还原并删除授权注册表值。

**激活后安装目录的变更**：

| 文件 | 操作 |
|---|---|
| `Typora.exe` | 修改 Fuses（仅 1 位：`OnlyLoadAppFromAsar`） |
| `Typora.exe.bak` | 新建（原始 exe 备份，已存在时不覆盖） |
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
| 自动更新拦截 `isUpdateUrl()`（v1.0.4） | 拦掉 `typora.io` / `typoraio.cn` 域下 `/releases/`、`downloads.typoraio`、`download.typora`、`typora-update` 的 4 个网络出口（`globalThis.fetch`、`electron.net.request`、`electron.protocol.handle("https")`、`electron.net.fetch`），命中返回 204 |
| `2nd` 定时器屏蔽 `__hookSetTimeout`（v1.0.3） | 拦截启动 120 秒内注册的、延迟落在 520000~545000ms 的第一个定时器（Typora 约 530 秒后的概率性二次校验，约 20% 概率无条件吊销授权），返回永不触发的假 timer；只拦一次 |
| `restoreSLicense` / `refreshIDate`（v1.0.1~v1.0.3） | 每 5 秒检查 `SLicense` 被清空即写回；启动即执行 + 每 30 分钟把 `IDate` 写回当天 |
| 指纹预热 `__warmRealFp` + `MFp` 缓存（v1.0.6） | jsc 加载前每 8ms 轮询 `electron.ipcMain._invokeHandlers["license.machineCode"]`，一注册就取本机真实 fingerprint 写入 `HKCU\Software\Typora\MFp`，之后每次启动同步命中缓存 |
| `__getRealFp()`（v1.0.5） | 懒取兜底：各伪实体实例化后把 `fingerprint` 覆盖为运行时真实值 |

**注入位置**：等价正则 `/require\s*\([^)]*\)\s*;/` 的首个命中 —— `launch.dist.js` 开头的 `require` 后跟逗号不命中，真正命中的是 `require("module");`（1.14.10 上 char 98–115），插入点在其后（char 116），位于 `require("./atom.compiled.dist.jsc")` 之前，Hook 早于业务代码执行。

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

### 2.2 激活与回滚核心

- **机器码**：缓存里的能用就用；没有或解析失败则 `AutoMachineCode` —— `fingerprint` 优先取注册表 `MFp`，取不到用占位符 `auto`（运行时由注入代码覆盖为本机真实值），`deviceId` 用随机 16 位十六进制，`version` 取 Typora 版本号。
- **邮箱**：缓存优先，否则 `AutoEmail()`（`<用户名>@local.device`）。
- 两者都在 `core.go` 的 `resolveActivation` 里解析并写回 `%USERPROFILE%\.typoratool.json`，GUI 与 CLI 共用。
- **状态检查**：`core.go` 的 `inspect` 返回 `statusInfo`（校验结果、状态描述、版本号、各备份/解包目录是否存在、保险丝状态、是否已注入、注册表 `SLicense`/`IDate`），`--status` 与 GUI「刷新状态」共用。

### 2.3 提权与用户注册表重定向（v1.0.7）

- 非管理员启动时，`system.RelaunchElevated` 用 `ShellExecuteW("runas")` 重启自己，并把原登录用户的 **SID 与配置目录**通过内部参数 `--user-sid` / `--user-profile` 传给提权后的进程。
- 提权后的进程调用 `system.UseUserHive`：若 `HKCU\Software\Typora` 相关注册表操作落在内置 Administrator 的 hive 上，则把原用户的 `NTUSER.DAT` 临时挂到 `HKEY_USERS\TyporaTool_HKU_<SID>` 并重定向 HKCU 读写，确保授权值写入**真正运行 Typora 的用户**；进程退出时卸载临时配置单元。
- `RegWriteString` 在键不存在时会自动创建（`RegCreateKeyW`），不再报错误码 2。

### 2.4 图形界面（Win32 自绘）

- 布局：640×600（96 DPI 基准），Per-Monitor V2 DPI 感知（清单 + 运行时 `SetProcessDpiAwarenessContext` 双保险）；
- 所有按钮走 owner-draw 自绘（`ui.StyleOwnerButton`）：强调按钮（一键激活）主色实心 `#2563EB`、次要按钮白底描边 `#CBD5E1`，含按下 / 禁用态配色，圆角 8px；
- 窗口、标签、分组框统一浅色背景 `#F3F4F6`，日志区与教程正文白底 `#FFFFFF`（`WM_CTLCOLORSTATIC` / `WM_CTLCOLOREDIT` / `WM_CTLCOLORBTN`），底部提示文字为次要灰色；
- 单实例锁（命名互斥体 `Local\TyporaTool.SingleInstance`）：重复双击只把已有窗口唤到前台；
- 教程窗口在独立线程创建（窗口与其消息循环必须同一 OS 线程）。

---

## 三、版本兼容性核查

本文记录**各 Typora 版本的适配结论，以及核查证据本身**。

### 3.1 已验证版本

| Typora | Electron | 结论 |
|---|---|---|
| 1.13.7 | — | ✅ 长期验证稳定 |
| 1.14.6 | — | ✅ 已验证 |
| 1.14.10 | 42.2.0 | ✅ 已验证（需 v1.0.4 及以上注入模板；v1.0.6 起为完整逆向基线） |
| 1.14.17 | — | ⚠️ 曾作为历史发行内置版本；Mermaid 渲染存在异常（issue #6 用户反馈，未复现） |
| 1.14.18 | — | ✅ 已验证（官方更新说明：`Fix mermaid rendering.`） |

> ⚠️ 激活前请关掉 Typora 的「自动检查更新」。官方安装包会覆盖安装目录，把 fuses 复原、注入代码换掉。v1.0.4 起注入模板自带更新拦截，但老版本包没有。

### 3.2 1.14.10 核查详情

核查对象：本机 Typora 安装目录（releaseId `49b5981e`，内置 Electron **42.2.0**，`resources/package.json` 记录的 `version` 为 `1.14.10`）。下文路径一律以 `<Typora 安装目录>` 为根。

#### 3.2.1 安装目录与 asar 结构

```
Typora/
├─ Typora.exe                 227,371,136 字节
├─ Typora.exe.bak             打补丁前的原始 exe
└─ resources/
   ├─ app.asar                390,779 字节  ← 注入目标（补丁后改名为 app.asar.bak）
   ├─ lib.asar                8,342,504 字节  渲染层库（MathJax4 / codemirror / jimp / diagram / pdf）
   ├─ node_modules.asar       9,970,596 字节  native-reg / electron-fetch / node-machine-id / fs-extra 等 22 个包
   ├─ page-dist/ · assets/ · style/ · html/ · locales/ · packages/ · appsrc/ · updater/
   └─ window.html · conf.default.json
```

**关键点**：主进程代码全在 `app.asar` 里，`lib.asar` 与 `node_modules.asar` **不需要改动**，所以只注入 `app.asar` 就能覆盖授权逻辑。

`app.asar` 内部只有 3 个文件（直接解析 asar 头得到，未解包）：

| 文件 | 大小 | offset | SHA256（头里记录 = 实算） |
|---|---|---|---|
| `atom.compiled.dist.jsc` | 388,344 | 0 | `93c3569e…8f692` |
| `launch.dist.js` | 1,383 | 388,344 | `3ec9df88…d97b81b` |
| `package.json` | 252 | 389,727 | `e8300ff6…5ce30` |

头部 16 字节 = `4 / 792 / 788 / 781`，数据区起点 = `8 + 792 = 800`；三个文件合计 `389,979`，`800 + 389,979 = 390,779`，与文件实际大小**完全一致**；三个文件的 SHA256 也与头里 `integrity.hash` 逐一对上 —— 说明这份 `.bak` 是未被改动过的官方原件。

> 为什么能改：`launch.dist.js` 是纯 JS 文本，可直接改写；`atom.compiled.dist.jsc` 是 V8 字节码，改不动也**不需要**改 —— 授权校验调用的是 `crypto` / `fs` / `net` 这些 Node API，在更早的层面劫持即可。

#### 3.2.2 注入点

脚本用正则 `/require\s*\([^)]*\)\s*;/`（Go 侧等价实现 `FindFirstRequire`）定位插入位置。`launch.dist.js` 是压缩过的单行代码：

```js
"use strict";const fs=require("fs"),path=require("path"),vm=require("vm"),v8=require("v8"),Module=require("module");v8.setFlagsFromString("--no-lazy"),…
```

前 4 个 `require()` 后面跟的是 `,` 而不是 `;`，因此正则**首个命中**是 `require("module");`，落在第 **98** 个字符处，插入点在其后 = 第 **116** 个字符（实测该位置之前全是 ASCII，字节偏移与字符偏移一致）。

| 检查项 | 结果 |
|---|---|
| 首个命中 | `require("module");`（char 98–115） |
| 插入点 | 116（在完整 `const` 语句之后，语法合法） |
| 注入块单独 + 拼接后解析 | `new vm.Script()` 均通过 |
| 与入口文件顶层标识符冲突 | 无（v1.0.5 注入 43 个顶层名 / v1.0.6 注入 51 个，与 `fs,path,vm,v8,Module` 无重名；`fs` 复用外层作用域） |
| Hook 早于业务代码 | 注入点 116 < `require("./atom.compiled.dist.jsc")` 位置（v1.0.5 在 15806，v1.0.6 在 17918） |

实测文件尺寸（1.14.10，原文件 1,383 字节）：

| 注入块版本 | 注入后 | 增量 |
|---|---|---|
| v1.0.5（无 `__warmRealFp`） | 17,403 字节 | +16,020 |
| v1.0.6（含 `__warmRealFp`） | 19,914 字节 | +18,531 |

#### 3.2.3 Electron Fuses

在 `Typora.exe` 中定位哨兵 `dL7pKGdnNz796PbbjQWNKmHXBZaB9tsX`，**全文件仅 1 处**（偏移 188,457,008）。其后为：

| 偏移 | 值 | 含义 |
|---|---|---|
| +32 | `01` | fuse_version = V1 |
| +33 | `09` | fuse_wire_length = 9 |
| +34…+42 | `30 30 31 30 30 31 30 31 31` | 9 个开关（ASCII `'0'`/`'1'`），即 `001001011` |

逐位解读（顺序取自 `@electron/fuses` 的 `FuseV1Options`）：

| # | fuse | 原始 | 打补丁后 | 说明 |
|---|---|---|---|---|
| 0 | `RunAsNode` | 0 | 0 | |
| 1 | `EnableCookieEncryption` | 0 | 0 | |
| 2 | `EnableNodeOptionsEnvironmentVariable` | 1 | 1 | |
| 3 | `EnableNodeCliInspectArguments` | 0 | 0 | |
| 4 | `EnableEmbeddedAsarIntegrityValidation` | **0** | **0** | **未开启** —— 不会触发 asar 完整性校验 |
| 5 | `OnlyLoadAppFromAsar` | **1** | **0** | **唯一被改写的一位** |
| 6 | `LoadBrowserProcessSpecificV8Snapshot` | 0 | 0 | |
| 7 | `GrantFileProtocolExtraPrivileges` | 1 | 1 | |
| 8 | `WasmTrapHandlers` | 1 | 1 | |

两个关键结论：

1. **`EnableEmbeddedAsarIntegrityValidation = 0`** —— 这是新版 Electron 最容易踩的坑：一旦开启，解包 asar 后 Electron 会在 `Archive::Init()` 校验头哈希，失败即 `LOG(FATAL)` 直接终止进程。1.14.10 未开启，所以「解包 + 改目录」这条路可用。
2. **`OnlyLoadAppFromAsar = 1`** —— 必须翻转。翻转后 `app.asar`（已被改名）读不到 `package.json`，Electron 自动回退到 `resources/app/` 目录。

实测逐位比对：原始 exe（`Typora.exe.bak`）wire = `001001011`，打补丁后（`Typora.exe`）= `001000011`，**只有第 5 位变了**，其余 8 位一致。

> `@electron/fuses` 是纯 ESM 包（`"type": "module"`），`require()` 需要 Node ≥ 22.12。本机 Node v24.14.0 实测正常。

#### 3.2.4 授权链路（在 jsc 常量池里的位置）

从 `atom.compiled.dist.jsc`（388,344 字节）里按字节偏移扫到的可打印字符串，确认 1.14.10 中授权相关调用链依然存在：

| 偏移 | 字符串 | 作用 |
|---|---|---|
| 86,881 | `native-reg` | 注册表存取模块 |
| 86,905 | `Software\Typora` | 授权键 |
| 87,138 | `[WindowsLicenseLocalStore] ` | 读写 SLicense / IDate 的日志前缀 |
| 89,618 | **`publicDecrypt`** | **RSA 公钥解密 —— Hook 点** |
| 89,679 | `jsDecrypt` | 纯 JS 解密兜底 |
| 93,078 | `base64` | SLicense 字段解码 |
| 93,109 / 93,185 | `pure = ` / `pure js failed ` | 原生解密失败时回退纯 JS |
| 94,242 | `fingerprint` | 设备指纹 |
| 95,248 | `IDate` | 安装日期（试用天数来源） |
| 96,866 | `MachineGuid` | `machineId` 由 `HKLM\…\Cryptography\MachineGuid` 派生 |
| 97,594 | **`2nd `** | **二次校验日志前缀** |
| 98,691 | `equals` | 紧邻 `2nd`，即二次校验的比较逻辑 |
| 99,564 | `[watch L] hasL: ` | license 状态监听 |
| 103,878 / 103,929 | `renew` / `[renewLicense] license renewed in 12h` | 本地续订 |
| 104,684 | `[renewL]: unfill due to renew fail` | 续订失败 → 吊销 |
| 107,673 / 107,766 | `trailRemains is ` / `[L] installDate is ` | 试用剩余天数 |
| 108,382 | `[L] pass~` | 校验通过标记 |
| 121,040 / 121,257 | `license.machineCode` / `[machineCode] ` | 机器码入口 |
| 117,994 / 118,055 | **`api/client/activate`** / `[License] response code is ` | **激活接口 —— Hook 点** |
| 122,888 | `api/client/deactivate` | 注销接口 |
| 130,246 | `onUnfillLicense` | 吊销回调 |
| 293,589 / 329,179 | `checkForUpdates` / `typora-update` | 自动更新入口 |
| 335,010 / 338,108 | `electron-fetch` / `node-machine-id` | 网络与设备指纹依赖 |

结论：注入模板的三类 Hook（`crypto.publicDecrypt`、`net.*` / `protocol.handle` 上的 `api/client/*`、`setTimeout` 屏蔽 `2nd`）在 1.14.10 上都有对应的真实调用点。

> 口径说明：上面是**字符串存在性**证据，能证明「1.14.10 里确实有这些授权环节」，不能单独证明「某个具体函数在第几行被调用」—— 字节码里属性访问是 `net` + `fetch` 两段字符串，不会以 `net.fetch` 连写出现。要证明调用点得用 DevTools 断点或 hook 打日志，见 §3.6。

#### 3.2.5 机器码字段

**本机 1.14.10 实测**（`%APPDATA%\Typora\typora.log` 里 `[machineCode]` 那行 base64 解码，值已脱敏）：

```json
{"v":"win|1.14.10","i":"<10 位指纹>","l":"<计算机名> | <用户名> | Windows"}
```

即 1.14.10 的 `license.machineCode` 返回的仍是 **`{v, i, l}`**，`i` 就是指纹；`l` 是 deviceId，**本地校验不比对**（分离变量实验证实）。注入代码固定读 `mc.l` / `mc.i` / `mc.v` 在这个版本上**取得到值**，不会变成 `undefined`。

> 对照：有复刻者（`shadowyy/-typora-patcher` 的 `985f0d0`）记录 1.14.10 的机器码是 `{v,l,f,u}`（`f`=指纹、`u`=设备 uuid），并据此做了字段回退。他引用的样本是**激活请求体**（另一条链路），不是 `license.machineCode` 的返回值。本机复测不支持那个前提，因此**没有**把字段回退当作「1.14.10 修复」写进代码。若将来某版真的换了字段名，症状与处置见 §4。

#### 3.2.6 试用天数来源

日志顺序：

```
[WindowsLicenseLocalStore] IDate : 10/24/2026
[L] installDate is 10/24/2026, trail remains: 15 days
```

剩余天数取自注册表 `IDate`，不是 `profile.data` 里的 `_iD`。所以「启动即刷新 + 定时把 `IDate` 写回当天」的做法有效，清理 `profile.data` 不影响天数显示。

### 3.3 1.14.18 升级核查摘要（v1.0.8）

核查对象：官网 Windows x64 安装包 `typora-setup-x64-1.14.18.exe`（`downloads.typora.io` / `downloads.typoraio.cn` 同版本）。

| 项 | 结果 |
|---|---|
| 安装包 SHA256 | `459E34A1240010FB54D05CDC830778CC118C9A685132A13F3369C191BBECDF1E` |
| 安装包签名 | Authenticode `Valid`；签署者 Qiyun (Shanghai) Technology Co., Ltd.；`FileVersion` / `ProductVersion` = `1.14.18` |
| 版本标识 | 安装包内 `resources/package.json`：`version` = `1.14.18`，`releaseId` = `1df8b0e1` |
| 官方更新说明 | 1.14.18 只有一条：`Fix mermaid rendering.`（https://typora.io/releases/windows） |
| 补丁兼容 | 在隔离目录用 typoratool v1.0.7 打补丁后实际启动：`typora.log` 记录 `[L] pass`，随后 `typora version: 1.14.18` |
| 相对 1.14.17 的文件变化 | `Typora.exe`、`resources\appsrc\window\frame.js`、`resources\window.html`、`resources\package.json` 及若干 Chromium / 原生 DLL 有变化；`lib.asar`、`node_modules.asar` 哈希一致 |
| Mermaid 实测 | 含 `graph TD` 流程图与 `sequenceDiagram` 时序图的 Markdown 在 1.14.18 打开渲染正常；注意 1.14.17 对这两张基础图也能显示，issue #6 未附具体失败图表，未能复现其异常 |

> 本次只做升级兼容验证（能打补丁、能通过本地授权校验、基础 Mermaid 图能渲染），没有重做 1.14.10 那样的完整逆向；Electron 具体版本未核对，表中留 `—`。

### 3.4 尚未验证的项（**如实记录，别当已验证**）

| 项 | 为什么没验证 | 怎么补 |
|---|---|---|
| `2nd` 是否仍固定在约 530 秒触发 | 本机日志里 `2nd` 出现 **0 次**；最长的单次会话只持续 **191 秒**，从没跑过 530 秒 | 打补丁后开一次 Typora，**挂着别关 ≥ 10 分钟**，看日志有没有 `2nd` 行 |
| 520,000–545,000ms 这个拦截区间是否仍准确 | 同上，没跑过那么久，无从判断区间对不对 | 同上；若区间外出现 `2nd`，说明延迟变了，要按实际值调 `__hookSetTimeout` |
| 自动更新拦截是否真的生效 | 补丁是 10-23 14:01 打上的；日志里 `checkForUpdates` 共 3 次，全在打补丁之前（10-23 11:08 / 11:10 / 12:46）。补丁后仅有的两次会话分别只持续 6 秒和 9 秒，而实测更新检查在启动后 13.9–29.3 秒才发生 | 打补丁后开一次 Typora，**保持 ≥ 60 秒**，日志里不应出现 `checkForUpdates https://typoraio.cn/releases/...` |
| 换机器自适配（`__warmRealFp`） | 本机就是构建机，烘焙指纹本来就等于本机指纹，**本机怎么测都通过**，测不出竞态 | 按 §4.4「模拟换一台电脑」把指纹改假 + 删 `MFp` + 全新 profile 再测 |
| macOS | 无机器 | — |

> 一个**反面**证据，别误读：v1.0.5 注入（无预热）在 10-24 20:58 那次日志顺序是
> `handle license.machineCode`(261ms) → `[L] pass`(262ms) → `[machineCode]`(319ms)，
> 也就是**通过发生在机器码取回来之前**。这恰好印证 v1.0.5 的缺陷：它用的是注入时烘焙的指纹，本机通过只因为**本机就是构建机**。v1.0.6 的 `__warmRealFp` 预热就是为了修这个。

### 3.5 已知风险

| 风险 | 说明 | 应对 |
|---|---|---|
| `2nd` 拦截可能误杀正常定时器 | 拦截条件是「启动 120 秒内注册的、延迟落在 520–545 秒区间的第一个定时器」，如果 Typora 自己也有这个量级的正常定时器（字典下载、自动保存之类），会被一起废掉 | 观察启动后 10 分钟内的字典/自动保存是否正常；异常就收窄区间 |
| `2nd` 延迟若变化，拦截会空转 | 区间是按历史样本定的；Typora 改了延迟就拦不到 | 见 §3.4 |
| 自动更新覆盖补丁 | 官方安装包会把 exe 与 `app.asar` 换回去，fuses 复原、注入缺席，下次启动验签失败即吊销 | 激活前关掉自动检查更新；v1.0.4+ 另有网络层拦截 |
| 机器码字段再变 | 新版可能调整机器码 JSON 结构（1.14.10 本机仍是 `{v,i,l}`） | 看日志 `[machineCode]` 解出来的字段；字段名变了要同步改解析 |
| 验签改纯在线强校验 | 离线优先的设计与之矛盾，概率低 | 兜底：回滚后换官方安装包并保留旧版母本；或购买正版（$14.99 买断 1.x） |

### 3.6 核查方法（可复现）

所有结论都来自**只读**手段，没有修改真实安装。下次 Typora 升级，照这五步重跑一遍即可。可执行脚本见 [docs/REVERSE-1.14.10/](REVERSE-1.14.10/REVERSE-1.14.10.md) 的「复现方式」。

> 新版本安装包的**自动化核查**（一条命令出报告：`tools/check-release.ps1` + `typoraGO/tools/releasecheck`）以及手工排查步骤、判定阈值、维护指南和实测记录，见 [docs/RELEASE-CHECK.md](RELEASE-CHECK.md)。

**1. asar 结构与文件内容** —— 直接解析头，不解包：

```
前 4 字节 uint32 = 4
接着 3 个 uint32  →  [pickle 头长度][header 长度][JSON 字符串长度]
之后 8 + 第二个 uint32 = 数据区起点
每个节点的 offset 相对数据区起点
```

用头的 `integrity.hash`（SHA256）与实际算出来的逐文件比对，一致才说明是官方原件。

**2. 字节码字符串** —— 在内存里扫 `atom.compiled.dist.jsc` 的可打印 ASCII 片段，按偏移排序，即可还原模块的调用链与日志文案（即 §3.2.4 那张表）。

**3. Fuses** —— 在 exe 里找哨兵 `dL7pKGdnNz796PbbjQWNKmHXBZaB9tsX`，按 `哨兵 + fuse_version + fuse_wire_length + wire` 解码；或用 `@electron/fuses` 的 `getCurrentFuseWire()` 直接读出人类可读结果。

**4. 注入可行性** —— 用 `new vm.Script()` 只做**解析**校验，不落盘；再比对注入块的顶层标识符与原文件有无重名。

**5. 实机判据** —— 一切以 `%APPDATA%\Typora\typora.log` 为准，别看「感觉正常」。关键顺序：`[machineCode]` 必须在许可校验**之前**（见 §3.4 的反面例子）。

---

## 四、排错

### 4.1 日志在哪、怎么看

```
%APPDATA%\Typora\typora.log        ← 当前日志
%APPDATA%\Typora\typora-old.log    ← 滚动后的旧日志
```

**一句话判据**：

- 搜到 **`[L] pass`** → 授权有效；
- 搜到 **`no info`** 紧跟 **`onUnfillLicense`** → 本地校验没过，回试用倒计时。

**许可相关关键行（按出现顺序读）**：

| 日志行 | 含义 |
|---|---|
| `[WindowsLicenseLocalStore] SLicense : <值>` | 从注册表读到的授权串（空 = 被清过） |
| `handle license.machineCode` | 开始取本机机器码 |
| `[machineCode] <base64>` | 取到了，括号里那串 base64 解出来就是 `{"v":...,"i":指纹,"l":设备}` |
| `pure = undefined` | 本地纯 JS 验签没过（**正常现象**，这条路本来就不走通） |
| `renew` → `[renewLicense] license renewed in 12h` → `[L] pass` | 走续订路径，**通过** |
| `no info` → `onUnfillLicense` | 没拿到有效授权信息 → 回试用 |
| `trailRemains is N` / `[L] installDate is <日期>, trail remains: N days` | 试用剩余天数（按 `IDate` 算） |
| `2nd 0.xxxx` | 启动约 8 分 50 秒时的概率性二次校验（约 20% 概率无条件吊销） |

**时间顺序很关键**：`[machineCode] <值>` 必须出现在 `SLicense` / `pure` **之前**。
若它出现在 `no info` **之后**，说明本机指纹没赶上那次校验 —— 这是 v1.0.5 及更早「换电脑必回试用」的根因（机器码是异步查的、校验是同步取指纹的）。带 `__warmRealFp` 预热的最新注入模板已修掉；确认办法：`resources\app\launch.dist.js` 里搜得到 `__warmRealFp`。

### 4.2 常见现象 → 根因 → 处置

| 现象 | 根因 | 处置 |
|---|---|---|
| 第一天正常，第二天弹「试用期剩余 X 天」；安装目录里 `resources\app.asar` **又出现了** | Typora 静默自动更新，把打补丁的 exe 与 app 整个换回官方版 | 用拦截了自动更新的版本重新「一键激活」；升级请先回滚 → 装新版 → 再激活 |
| 运行中（约 8 分 50 秒）弹「试用 0 天」，重启又正常 | `2nd` 二次校验抽到「无条件吊销」分支 | 用拦截了该定时器的版本重新激活 |
| 换一台电脑就未激活（本机怎么试都正常） | 构建机指纹与目标机不同，且指纹没赶上校验（旧版） | 用带预热逻辑的最新版重新激活（v1.0.6+） |
| Typora 启动直接卡死（转圈不动） | `resources\app.bak\` 被删了（fs hook 读的就是它） | 回滚后重新激活，别删 `app.bak\` |
| `typoratool.exe` 被杀软删了/报毒 | 未签名的自制程序常被误报 | 加白名单 |
| 激活报「打开注册表键失败…错误码 2」 | v1.0.6 及更早 Go 版只打开注册表键、不创建 | 用 v1.0.7+（`RegWriteString` 缺键自动创建） |
| UAC 提权后 Typora 仍显示未激活（用内置 Administrator 确认提权） | 提权后 HKCU 指向 Administrator，授权写给了错误用户 | 用 v1.0.7+（原用户 SID/配置目录重定向回原用户 Hive） |
| 键入路径时多了引号 / 选到了 `Typora.exe` 或子目录 | 直接粘贴带引号路径或选深一层 | 工具会自动纠正（引号剔除、最多向上三层）；仍不行请选含 `Typora.exe` 的那层 |

### 4.3 怎么确认补丁真的生效了

1. 打开 `resources\app\launch.dist.js`，开头应能看到 `/** Hook破解开始 */` 与 `__warmRealFp`（后者是最新指纹预热逻辑）；
2. 「关于 Typora」里的版本号不应该比你装的版本更高（变高了 = 被自动更新洗过）；
3. 启动后看日志：出现 `[L] pass` 即为通过。

### 4.4 模拟「换一台电脑」自测（开发者）

要**人为把指纹改坏**才能验证自适配逻辑：

1. 打开 `resources\app\launch.dist.js`，把 5 处 `"fingerprint":"..."` 的值临时改成任意假值（如 `AAAAAAAAAA`），`"deviceId"` 也可以一起改假；
2. 删掉注册表缓存：`HKCU\Software\Typora` 下的 `MFp` 值（有就删）——它是指纹缓存；
3. 用**全新配置目录**启动，避免旧 profile 干扰：

```bat
Typora.exe --user-data-dir=D:\tmp\fresh-profile
```

4. 看新建的 `typora.log`：出现 `[L] pass`（且 `[machineCode] <真指纹>` 排在许可校验之前）就说明自适配没问题；
5. 测完把指纹改回真值（或「回滚还原」→「一键激活」重新注入）。

### 4.5 实测验证清单（1.14.10 已逐项走过）

激活后按顺序确认：

1. **落盘**：`resources/` 下出现 `app/`、`app.bak/`，原 `app.asar` 变成 `app.asar.bak`；`Typora.exe.bak` 存在。
2. **注册表**：`reg query HKCU\Software\Typora` 应有

   | 值 | 期望 |
   |---|---|
   | `SLicense` | `RHJlYW1OeWE=#0#1/1/2059` |
   | `IDate` | 当天日期（`MM/DD/YYYY`） |
   | `MFp` | 本机真实指纹（v1.0.6 起才有，是指纹缓存） |

3. **日志判据**：`%APPDATA%\Typora\typora.log` 里出现
   `[WindowsLicenseLocalStore] SLicense : RHJlYW1OeWE=#0#1/1/2059`（而非空值）、`renew`、`[L] pass`。
4. **静默期**：启动后静置 **12 分钟**（覆盖约 530 秒的 `2nd` 窗口），日志不应新增 `onUnfillLicense` / `2nd`，也不弹「试用 0 天」。
5. **重启**：再启动一次，重复第 3 步。
6. **回滚**：点「回滚还原」→ `app.asar` 恢复、`app/` 消失、注册表两项被清、Typora 回官方原版。

---

## 五、版本改造对照

一表看清：**哪个版本改了哪块、改动落在哪个文件、从哪一版起对外生效**。

> 这里有两个版本号，别混：
> - **发行版本（v1.0.x）** = 本工具（注入模板 + 工具）的版本号
> - **Typora 原生版本（1.14.x）** = 被改造的软件版本

### 5.1 版本基线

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

### 5.2 改造总表（每行一项能力）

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
| **绿色版内置 Typora 升级到 1.14.18** | **v1.0.8** | 已随精简移除（兼容核查见 §3.3） | 1.14.17 Mermaid 渲染异常；官方 1.14.18 更新说明：Fix mermaid rendering |

### 5.3 怎么用这张表

- **想知道某功能哪版加的** → 查 §5.2「首次生效版本」
- **想改某块逻辑** → 查「落在哪」，再去对应文件；改注入模板务必读 §1.3 的纪律与 §4.1 的判据表
- **回退到某版行为** → 以 §5.1 的日期为基线查 git 历史（标签 `v1.0.x`），注意 v1.0.5 的已知缺陷
