# Typora 新版本兼容性核查手册（RELEASE-CHECK）

这份手册说明怎么在**不修改真实系统**的前提下，用发布核查脚本判断官方新版 Typora 安装包与当前 typoratool 是否兼容；以及脚本失效时怎么按步骤手工复查。版本支持状态、未验证项与已知风险见 [COMPATIBILITY.md](COMPATIBILITY.md)。

相关文件：

| 路径 | 作用 |
|---|---|
| `tools/check-release.ps1` | 入口脚本：核验安装包 → 解包到临时目录 → 调用 Go 核查工具 → 生成报告 → 清理 |
| `typoraGO/tools/releasecheck/main.go` | Go 核查工具：静态检查 + 最小 fixture 的激活/回滚演练 |
| `docs/REVERSE-1.14.10/jsc-strings.txt` | jsc 字符串基线（1.14.10 全量转储 1,859 行，大小写敏感去重后 1,733 条；工具加载时按去重后比较） |
| `docs/REVERSE-1.14.10/recon-license.js` | 深度逆向勘察脚本（可选，手工取证用） |
| `docs/TECHNICAL.md` | 技术手册（当前原理与实现；核查方法见本文件） |

---

## 一、目的与边界

**能证明的**

- 安装包解包后的 `resources/app.asar` 结构、`launch.dist.js` 注入点是否仍命中
- 1.14.18 相对基线的 jsc 字符串差异、授权/更新链路锚点是否还在
- `Typora.exe` 里 Electron 内部 API 字符串（`_invokeHandlers`、`protocol.handle`、`net.fetch` 等）是否存在
- Electron fuses 是否能读、`OnlyLoadAppFromAsar` 当前值
- 在临时副本上 `ApplyPatch` → 全部产物断言 → `RollbackPatch` → 哈希还原；再用 `keepBackup=true` 重复一轮保留 `.bak` 布局并回滚

**不能证明的（工具会在报告里标“未验证项”）**

- 运行期 `%APPDATA%\Typora\typora.log` 是否出现 `[L] pass`
- 约 530 秒的 `2nd` 二次校验拦截是否仍准确
- 自动更新拦截在真实网络请求下是否生效
- 换机器时指纹预热（`__warmRealFp` + `MFp` 缓存）是否生效
- 界面/编辑器功能是否正常

**安全边界（脚本和工具强制遵守）**

- 不运行安装器；解包只读源安装包，输出全部在 `%TEMP%\typoratool-releasecheck\`
- 不修改真实安装目录（`C:\Program Files\Typora`）
- 不启动 Typora，不提权
- Go 工具强制 `patcher.TestMode = true`：`CleanTrialData`、`ApplyPatch` 写注册表、`RollbackPatch` 清注册表三处都会被跳过；且不经过 `main.go` 的 `launchTypora`
- 仓库内不产生编译产物（`go run` 在临时复制的 `typoratool-src` 里执行）

---

## 二、一键用法

前置条件：PowerShell 5.1+ 或 pwsh 7、Go 1.21+、能联网下载 innoextract（或本机已有）。

```powershell
pwsh -File tools/check-release.ps1 -Installer D:\Downloads\typora-setup-x64-1.14.18.exe
# 需要代理下载 innoextract（仅首次需要下载）：
pwsh -File tools/check-release.ps1 -Installer D:\Downloads\typora-setup-x64-1.14.18.exe -Proxy http://127.0.0.1:9909
# 另存报告 / 保留临时目录排查 / 指定已有 innoextract：
pwsh -File tools/check-release.ps1 -Installer <exe> -ReportPath D:\reports\1.14.19.md -Keep -InnoExtract D:\tools\innoextract.exe
```

参数：

| 参数 | 说明 |
|---|---|
| `-Installer`（必填） | 官方 Typora 安装包（Inno Setup 封装） |
| `-Proxy` | 下载 innoextract 时传给 `curl.exe -x` 的代理 |
| `-ReportPath` | 把最终 `report.md` 另存到指定路径（相对路径按当前目录解析）；报告未生成或另存失败时只写警告，不影响最终退出码 |
| `-InnoExtract` | 指定已有 `innoextract.exe`；不传则自动下载 1.9 便携版到 `%TEMP%\typoratool-releasecheck\bin\`（约 1.8 MB，含解压附带的说明文件与 zip，会保留复用） |
| `-Keep` | 保留工作目录 `%TEMP%\typoratool-releasecheck\typora-<版本>\`（解包结果、`typoratool-src`、`fixture-work`、`report.md`）；不加则结束即删 |

输出：终端逐项打印 `[PASS]/[FAIL]/[WARN]`，随后打印完整 Markdown 报告；最后一行 `RESULT: ... (PASS=x FAIL=y WARN=z)`。退出码：0 = 无 FAIL；1 = 有 FAIL；其他 = 环境/参数错误。

临时目录布局（`-Keep` 时可见）：

```
%TEMP%\typoratool-releasecheck\
├── bin\                                   innoextract 缓存（innoextract.exe 及解压附带文件，保留）
└── typora-<版本>\
    ├── extract\app\                      解包出的原始安装目录（只读对照，不被修改）
    ├── typoratool-src\                   typoraGO 的临时副本（go run 在这里执行）
    ├── fixture-work\fixture\             最小 fixture（Typora.exe + resources\app.asar + resources\package.json）
    ├── innoextract.log
    └── report.md
```

> 注意：脚本不会安装 Typora，也不要把解包出的 `extract\app\Typora.exe` 直接双击运行。

---

## 三、流程总览

1. 核验安装包：SHA256、`FileVersion`/`ProductVersion`、Authenticode 签名
2. 识别封装：Inno Setup 安装包用 innoextract 解包到临时目录
3. 解析 `resources\app.asar`：文件清单、`launch.dist.js` 注入点、jsc 字符串与锚点、`Typora.exe` API 字符串、fuses
4. 组装最小 fixture，在 `patcher.TestMode = true` 下执行两轮 `ApplyPatch` → 断言 → `RollbackPatch` → 断言（默认 `keepBackup=false` 与 `keepBackup=true`）
5. 生成 Markdown 报告，清理临时目录

---

## 四、分步手工流程（脚本坏了照这个做）

以下命令在仓库根目录 `TyporaPlus\` 的 PowerShell 里执行；设 `$root = "$env:TEMP\manual-check"`。

### 4.1 安装包核验

```powershell
$setup = 'D:\Downloads\typora-setup-x64-1.14.18.exe'
Get-FileHash -LiteralPath $setup -Algorithm SHA256
(Get-Item $setup).VersionInfo | Select-Object FileVersion, ProductVersion
Get-AuthenticodeSignature -LiteralPath $setup | Select-Object Status, @{n='Signer';e={$_.SignerCertificate.Subject}}
```

预期：官方包签名 `Valid`，签署者 `Qiyun (Shanghai) Technology Co., Ltd.`，版本号与文件名一致（1.14.18 的 SHA256 为 `459E34A1240010FB54D05CDC830778CC118C9A685132A13F3369C191BBECDF1E`）。

### 4.2 解包（Inno Setup）

本机 Bandizip 不识别 Inno Setup，需要 innoextract：

- 下载地址：`https://github.com/dscharrer/innoextract/releases/download/1.9/innoextract-1.9-windows.zip`（1.9 支持 Inno Setup 1.2.10–6.0.5）
- 解压得到 `innoextract.exe`（单文件，约 1.2 MB，无需安装）
- 判断封装版本：在安装包里搜 ASCII 字符串 `Inno Setup Setup Data (6.0.0) (u)` 之类

```powershell
$inno = "$env:TEMP\manual-check\bin\innoextract.exe"
& $inno --version
& $inno -e -d "$env:TEMP\manual-check\extract" $setup
Get-ChildItem "$env:TEMP\manual-check\extract"
```

预期：`extract\app\Typora.exe`、`extract\app\resources\app.asar`、`extract\app\version`（Electron 版本号）、`extract\app\resources\package.json`（Typora 版本 / releaseId）。若 `innoextract` 报不支持的版本或解包失败，升级 innoextract 重试；仍不行再考虑 `7z`/其他工具，但不要运行安装器。

### 4.3 解析 `app.asar`

asar 头格式（与 `typoraGO/src/asar/asar.go` 一致）：

```
[0:4]   uint32 LE = 4（size-pickle 的 payload 长度）
[4:8]   uint32 LE = header-pickle 总长度 N
[8:8+N] header pickle：[0:4]=payload 长度 P，JSON 起点 = 8 + N - P；JSON 长度在起点前 4 字节
文件数据区起点 = 8 + N，文件偏移 = 起点 + entry.offset
```

（以 `typoraGO/src/asar/asar.go` 为准；JSON 起点不要硬编码成 8。）

检查点：

- JSON 头里 `files` 至少含 `launch.dist.js`、`atom.compiled.dist.jsc`、`package.json`
- 正常期望 3 个文件；可用 `dd` 或 Python 读取偏移核对头
- 可选用 `docs/REVERSE-1.14.10/recon-license.js`（需要 Node.js）：
  `node docs/REVERSE-1.14.10/recon-license.js "$env:TEMP\manual-check\extract\app" "$env:TEMP\manual-check\strings.txt"`

### 4.4 注入点检查（`launch.dist.js`）

规则在 `typoraGO/src/patcher/patch.go` 的 `FindFirstRequire`：找第一个「完整语句」`require(...);`（`require` 前不是标识符字符，括号内无 `)`，`)` 之后允许空白再接 `;`），注入代码插在分号之后。历史上命中的是 `Module=require("module");`。

手工预期（1.14.10 / 1.14.18 相同）：

- `launch.dist.js` 大小 1,383 B，SHA256 `3ec9df885d96feaa030b2e34f02007a1b0659971624f043726ce12ce8d97b81b`
- 注入点命中 `require("module");`（`idx=98, end=116`，其中 `idx` 从 `require` 起算）

### 4.5 jsc 字符串与锚点

字符串还原规则：在 `atom.compiled.dist.jsc` 中取长度 ≥ 8 的可打印 ASCII（0x20–0x7E）连续片段，去重。1.14.10 基线文件 `docs/REVERSE-1.14.10/jsc-strings.txt` 共 1,859 行、去重后 1,733 条；1.14.18 为 1,738 条（新增 8、减少 3，均为噪音）。

锚点定义在 `typoraGO/tools/releasecheck/main.go` 的 `anchors` 表（按“字符串集合中包含该子串的条数”统计，区分大小写）：

| 锚点 | 必需 | 含义（对应补丁哪一部分） |
|---|---|---|
| `publicDecrypt` | 是 | RSA 公钥解密主 Hook 点（`crypto.publicDecrypt`） |
| `api/client` | 是 | 在线激活/续期接口路径（网络 Hook 拦截） |
| `license.machineCode` | 是 | 机器码 IPC handler（指纹预热与实时取值） |
| `[L] pass` | 是 | 本地授权校验通过日志锚点 |
| `typora-update` | 是 | 自动更新拦截 URL 特征 |
| `InstallDate` | 是 | 安装日期存取锚点 |
| `installDate` | 是 | 安装日期日志/字段锚点 |
| `privateDecrypt` | 否 | 备用解密 Hook 点（基线也没有，出现 0 条属正常） |
| `renewLicense` | 否 | 授权续期锚点 |
| `onUnfillLicense` | 否 | 清空授权回调锚点 |

### 4.6 `Typora.exe` 的 Electron API 字符串

定义在 `releasecheck/main.go` 的 `exeAPI` 表；用分块扫描（不整文件读入）检查以下 ASCII 串是否存在：

| 字符串 | 用途 |
|---|---|
| `_invokeHandlers` | `ipcMain._invokeHandlers`，`__warmRealFp` / `__getRealFp` 依赖的私有属性 |
| `ipcMain` | Electron ipcMain |
| `protocol.handle` | `electron.protocol.handle("https", ...)` 拦截渲染进程请求 |
| `net.fetch` | `electron.net.fetch` 主进程网络拦截 |

手工可用 Python 分块搜索或 `Select-String`（文件 227 MB，注意内存）：

```powershell
python -c "p=r'$env:TEMP\manual-check\extract\app\Typora.exe'; d=open(p,'rb').read(); print([(n, d.find(n)) for n in [b'_invokeHandlers',b'ipcMain',b'protocol.handle',b'net.fetch']])"
```

### 4.7 Electron fuses

定义在 `typoraGO/src/fuses/fuses.go`：

- 哨兵串 `dL7pKGdnNz796PbbjQWNKmHXBZaB9tsX`（26 字节）
- 缺其后 2 字节：`version`（应为 1）、`wireLen`（保险丝字节数）
- 之后是 `wireLen` 字节的保险丝线：`'0'` 关、`'1'` 开、`'r'` 已移除
- `OnlyLoadAppFromAsar` 是下标 **5**；补丁要求翻转 `'1' → '0'`

1.14.18 实测：1 处哨兵，偏移 188,457,008，`version=1`，`wireLen=9`，`wire="001001011"`，当前值 `'1'`。哨兵数允许 1–2 处；0 处或 >2 处、version 不为 1、wireLen ≤ 5 都算异常。

### 4.8 隔离 fixture 的激活/回滚演练

**不要用 `main.go` 的 `--activate` 或 GUI 做这项测试**：它们会在激活完成后调用 `launchTypora` 启动 Typora。要直接调用 `patcher` 包 API，并设 `patcher.TestMode = true`。

手工搭建最小 fixture（只拷必需文件，约 228 MB）：

```
%TEMP%\manual-check\fixture\
├── Typora.exe                  ← 从 extract\app 原样复制
└── resources\
    ├── app.asar                ← 从 extract\app\resources 原样复制
    └── package.json            ← 从 extract\app\resources 原样复制（读版本号用）
```

手工验证程序骨架（放在临时目录的 module 里，`replace typoratool => <仓库>\typoraGO`；完整断言实现见 `typoraGO/tools/releasecheck/main.go`）：

```go
patcher.TestMode = true
fixtureDir := filepath.Join(os.TempDir(), "manual-check", "fixture")
p := patcher.NewPaths(fixtureDir)
mi := patcher.MachineInfo{L: "testdevice000001", I: "fp-auto-test", V: "1.14.18"} // V 填 package.json 里的版本
err := patcher.ApplyPatch(p, mi, "tester@local.device", false, func(s string) { log.Println(s) })
// 断言：状态/解包目录/默认不保留 .bak 的布局（app\app.asar.orig、launch.dist.orig.js）/exe 改动/fuse='0'/launch.dist.js 注入标记、实体 JSON、前缀与尾部
err = patcher.RollbackPatch(p, func(s string) { log.Println(s) })
// 断言：状态回到官方原版；exe、app.asar 的 SHA256 与原件一致；无残留
```

激活后应满足的断言（与工具报告一一对应，默认 `keepBackup=false`）：

| # | 断言 |
|---|---|
| 1 | `ApplyPatch` 无错误；状态 = 已打补丁（`StatePatched`） |
| 2 | `resources\app.asar` 消失、`resources\app\app.asar.orig` 存在且哈希 = 原件；不生成 `app.asar.bak` / `Typora.exe.bak` |
| 3 | `resources\app\` 解包出 `launch.dist.js`、`launch.dist.orig.js`、`package.json` 等 |
| 4 | `resources\app\launch.dist.orig.js` 哈希 = 原件 |
| 5 | 不生成旧 `resources\app.bak\`；当前 `Typora.exe` 哈希已变化（fuse 翻转） |
| 6 | `OnlyLoadAppFromAsar` 读出来是 `'0'` |
| 7 | `resources\app\launch.dist.js` 含注入标记 `Hook破解开始` |
| 8 | 注入内容含实体 JSON 字段：`deviceId` / `fingerprint` / `email` / `version` |
| 9 | 注入点 = 原 `FindFirstRequire` 注入点之后，注入前缀与原 loader 逐字节一致 |
| 10 | 原 loader 尾部（注入点之后直到结尾）完整保留 |
| 11 | `RollbackPatch` 后状态 = 官方原版（`StateClean`） |
| 12 | 回滚后 `Typora.exe`、`resources\app.asar` 的 SHA256 与原件一致 |
| 13 | 无残留 `app\`、`app.bak\`、`Typora.exe.bak`、`app.asar.bak`、`app\app.asar.orig` |

随后工具再以 `keepBackup=true` 执行一轮：断言生成 `Typora.exe.bak` / `app.asar.bak`（哈希 = 原件，不生成 `app\app.asar.orig`）、回滚后状态 = 官方原版、`Typora.exe` 与 `app.asar` 哈希还原且无上述残留。

---

## 五、判定口径

| 现象 | 报告结果 | 含义 / 要改哪里 |
|---|---|---|
| 全部 PASS | 文件级兼容 | 可进入真机验证（隔离目录打补丁后真实启动，看 `typora.log` 的 `[L] pass`） |
| `launch.dist.js` 哈希变了但注入点仍命中 | PASS + WARN | 通常可打补丁；核对 `patcher.FindFirstRequire` 命中片段是否是加载器初始化逻辑 |
| 注入点未命中（`FindFirstRequire` 返回 -1） | FAIL | 加载器结构变了，要更新 `typoraGO/src/patcher/patch.go` 的 `FindFirstRequire`（`InjectHook` 会在找不到时前置注入，需重新评估安全性） |
| 必需锚点缺失 | FAIL | 按锚点表对应到 `hook.go`：`publicDecrypt` → `crypto` Hook；`api/client` → 网络 Hook；`license.machineCode` → 指纹预热；`typora-update` → 更新拦截；`InstallDate`/`installDate` → 日期恢复逻辑 |
| 锚点数量与基线不同 | WARN | 逻辑可能增删，人工复核对应 Hook |
| `exe` 缺少 Electron API 字符串 | FAIL | 对应 Hook 有风险：`_invokeHandlers` → `__warmRealFp`/`__getRealFp`；`protocol.handle` → 渲染层 https 拦截；`net.fetch` → 主进程网络 Hook；需查 Electron 升级说明或换方案 |
| fuses 读不到 / version≠1 / wireLen≤5 | FAIL | 检查 `typoraGO/src/fuses/fuses.go` 的哨兵与下标；Electron fuse 布局可能变了 |
| fixture 断言失败 | FAIL | 按断言条目定位是 `patcher/patch.go` 的解包/备份/注入/回滚哪一步变了；保留 `-Keep` 现场排查 |

报告里的 `WARN` 不导致退出码非 0；`FAIL` 会导致退出码 1。

---

## 六、脚本维护指南

| 想改什么 | 改哪里 |
|---|---|
| 增删 jsc 锚点 | `typoraGO/tools/releasecheck/main.go` 的 `anchors` 表（同步本手册 4.5 节） |
| 增删 Electron API 字符串 | 同文件 `exeAPI` 表（同步 4.6 节） |
| 换基线字符串文件 | 替换 `docs/REVERSE-1.14.10/jsc-strings.txt` 或传 `-baseline`；同步更新 [DOC-MAINTENANCE.md](DOC-MAINTENANCE.md) 与 4.5 节的口径说明 |
| 1.14.10 加载器哈希常量 | `baselineLauncherSHA`（只影响“与基线一致/不同”这条提示） |
| 最小 fixture 组成 | 同文件 `fixtureOK` 那段的三项复制列表；以及断言表 |
| 解包 / 下载 / 报告路径逻辑 | `tools/check-release.ps1` 的「1. innoextract」「2. 解包」「3. 运行 Go 核查工具」「4. 报告与清理」四段 |
| 产物清理策略 | 同上第 4 段；`-keep`（Go 工具）与 `-Keep`（脚本）语义 |

改动后的自测：用 `D:\WindLight\Downloads\typora-setup-x64-1.14.18.exe` 重跑一遍 `check-release.ps1`，确认 `RESULT: ... FAIL=0`、退出码 0、仓库 `git status` 只出现预期改动。

---

## 七、故障排查

| 现象 | 原因 / 处理 |
|---|---|
| `innoextract` 下载失败 | 用 `-Proxy` 指定代理；或手动下载 `innoextract-1.9-windows.zip` 解压后用 `-InnoExtract` 指向 exe |
| `innoextract` 报不支持的安装包版本 | 新版 Typora 可能换了 Inno Setup 大版本；到 innoextract 项目取新版替换 `%TEMP%\typoratool-releasecheck\bin\innoextract.exe`，或换其他纯解包工具（不要运行安装器） |
| `解包后未找到 app\Typora.exe` | 安装包目录布局变了；保留 `-Keep` 查看 `extract\` 下实际结构，同步修改脚本里的 `$appDir` / Go 工具的必需文件判断 |
| `app.asar` 解析失败 | 用 4.3 节格式手工核对文件头；若格式变化，更新 `typoraGO/src/asar/asar.go` 与 Go 工具 |
| `go: command not found` | 安装 Go 1.21+ 并加入 PATH |
| 在仓库目录里直接跑 `go build/vet` 偶发卡住（本机遇到过） | 脚本已固定把 `typoraGO` 复制到临时目录 `typoratool-src` 再 `go run`，避开该问题；手工调试也照此复制 |
| 磁盘占用较大 | 解包约 390 MB + fixture（Typora.exe 227 MB 被复制一份）约 230 MB + `typoratool-src` 少量；结束默认自动删，`-Keep` 时需手工删 `%TEMP%\typoratool-releasecheck\typora-<版本>\` |
| 杀软拦截 `Typora.exe` 复制或 `innoextract.exe` | 加白名单；`innoextract` 是开源解包工具，可从官方 GitHub Release 下载核对 |
| 报告里出现 WARN | 按第五节表人工核对；不影响退出码 |

---

## 八、实测记录

| 版本 | 安装包 SHA256（前 16 位） | Electron | launch.dist.js SHA256（前 16 位） | 结果 | 备注 |
|---|---|---|---|---|---|
| 1.14.18 | `459E34A1240010FB` | 42.2.0 | `3ec9df885d96feaa` | 文件级兼容：40 项全部 PASS，0 FAIL / 0 WARN | 2027-01-01 用 `check-release.ps1` 实测；launch.dist.js 与 1.14.10 逐字节一致；`jsc` 388,392 B（1.14.10 为 388,344 B，去重后 1,738 vs 1,733）；fuses 1 处哨兵，`OnlyLoadAppFromAsar='1'`；运行期 `[L] pass` 记录另见 `docs/CHANGELOG.md` `1.0.8` 节 |
