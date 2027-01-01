# typoratool — TyporaPlus

Windows 平台的 Typora 本地补丁工具（TyporaPlus 的 Go 实现）：**单文件 exe、零第三方依赖、不装 Node 也能跑**。
默认是**图形界面**（原生 Win32，纯 syscall 实现，按钮为 owner-draw 自绘）；控制台菜单用 `--cli`。

## 使用（真·一键）

双击 `typoratool.exe` → UAC 点「是」→ 窗口里点 **「一键激活」**，结束。**机器码、邮箱全都不用填。**

- **机器码自动生成**——本地校验只比对 fingerprint，而 fingerprint 在运行时由注入代码取本机真实值
  （优先用注册表里缓存的上次指纹，首次激活用占位符），deviceId 不参与比对；
- **邮箱自动生成**（`<用户名>@local.device`，仅写进激活实体用于界面展示）；
- 安装目录自动检测（注册表 App Paths → 常见路径）；
- **默认不保留 `.bak` 备份**：补丁期间在系统临时目录创建临时备份，成功后自动清理；勾选「保留回滚备份」才在安装目录生成 `Typora.exe.bak` / `app.asar.bak`；两种模式都可以「回滚还原」；
- 激活完成后自动启动 Typora。

窗口四个按钮：`一键激活` / `回滚还原` / `刷新状态` / `使用教程`，以及复选框 `保留回滚备份（生成 Typora.exe.bak / app.asar.bak）`（默认不勾）。教程窗口里写了机器码怎么找、邮箱怎么写、常见问题。
另外：**重复启动会被挡住**（单实例锁，第二次双击只会把已有窗口唤到前台）。

界面：640×600 浅色窗口；「一键激活」为蓝色实心强调按钮，其余为白底描边按钮；日志区白底；底部提示为次要灰色。

## 教程：机器码怎么找？邮箱怎么写？路径怎么选？

**机器码**是 Typora 按你电脑硬件生成的一段编号，官方用它签发许可证。
位置：Typora → 菜单「帮助」→「我的许可证」→ 点「离线激活」，能看到一串 Base64 样子的长字符（可能带 `+ / =`）。

> 本工具**不需要**你手动粘贴它——它会自动生成并让注入代码在运行时校准到本机真实指纹。
> 只有想指定某个特定机器码时才需要手动填（见下面命令行参数）。

**邮箱**随便写：它只是激活实体里的一个显示字段，Typora 不会真发邮件。工具默认生成 `<用户名>@local.device`。

**安装路径**要选「装了 Typora 的那个根文件夹」——里面能直接看到 `Typora.exe` 的那一层：

| 你选的 | 结果 |
|---|---|
| `D:\Apps\Typora` | ✅ 正解 |
| `D:\Apps\Typora\Typora.exe` | ⚠️ 选到文件了 → 自动纠正成上一层 |
| `D:\Apps\Typora\resources` | ⚠️ 选深一层 → 自动纠正 |
| `D:\Apps\Typora\resources\app` | ⚠️ 更深 → 也会自动纠正（最多往上找三层） |

一般不用管：工具按 ① 注册表 `App Paths`（HKLM 再 HKCU）→ ② 常见安装位置
的顺序自动检测。**官方安装包装的 Typora，装在哪个盘都能自动找到**；免安装版 / 装在非常规
目录时自动检测不到，点界面上的「浏览…」选择本次使用的目录即可（不写配置/缓存，下次不记住）。

**常见问题**：先看根 [README.md](../README.md) 的常见问题速查；运行期现象排查、日志判据与实机验证见 [docs/TROUBLESHOOTING.md](../docs/TROUBLESHOOTING.md)，版本兼容性见 [docs/COMPATIBILITY.md](../docs/COMPATIBILITY.md)，原理与实现见 [docs/TECHNICAL.md](../docs/TECHNICAL.md)。

## 命令行（可脚本化，零输入）

```
typoratool.exe --status                     只读查看状态
typoratool.exe --activate --yes             直接激活（全自动，零输入）
typoratool.exe --rollback --yes             直接回滚
typoratool.exe --dir "D:\Apps\Typora"       指定安装目录
typoratool.exe --machine <Base64> --email x@y.z   可选：手动指定（仅本次生效）
typoratool.exe --keep-backup                保留 Typora.exe.bak / app.asar.bak
typoratool.exe --cli                        用控制台菜单（数字选择）
typoratool.exe --no-elevate                 调试用：不自动提权
typoratool.exe --no-color                   控制台模式关闭彩色输出
```

不读写任何持久化配置/缓存（不再使用 `%USERPROFILE%\.typoratool.json`），也不写调试日志；安装目录、机器码、邮箱仅在本次进程内存有效。默认不在安装目录保留 `.bak`：原归档移到 `resources\app\app.asar.orig` 供回滚，`Typora.exe` 只使用补丁期间临时备份并在成功后清理；加 `--keep-backup` 才会保留 `Typora.exe.bak` 与 `resources\app.asar.bak`。

## 目录结构（按职责分包）

```
typoraGO/
├── build.bat            双击编译（产物 typoratool.exe，GUI 子系统、不弹 CMD 窗口）
├── go.mod               module typoratool（go 1.21，无任何第三方依赖）
├── typoratool.exe       构建产物（不入库，已 gitignore）
├── assets/
│   ├── typoratool.ico            程序图标（9 个尺寸，从 Typora 原版 T 图标重绘）
│   └── typoratool.exe.manifest   只声明 DPI 感知 + asInvoker
├── tools/
│   ├── make_icon.py     重新生成图标（需 Pillow；源图取 Typora 的 icon_512x512@2x.png）
│   └── releasecheck/    新版本安装包兼容性核查（go run ./tools/releasecheck，由 tools/check-release.ps1 调用）
└── src/
    ├── main.go          入口：命令行参数、提权、单实例锁、控制台菜单
    ├── core.go          控制台/图形界面共用：机器码与邮箱解析、状态检查
    ├── gui.go           图形界面（业务层）：布局、消息路由、动作、教程窗口
    ├── rsrc.syso        图标 + 清单编译成的资源对象（由 build.bat 自动生成/复用）
    ├── ui/              原生 Win32 控件封装（窗口/DPI 缩放/自绘按钮/复选框/调色板/消息/文件夹选择框）
    ├── console/         控制台界面（--cli 用）
    ├── system/          Windows 系统层：注册表、进程、提权、用户 Hive 重定向
    ├── asar/            asar 归档解析与解包（只读）
    ├── fuses/           Electron 保险丝读写（关闭/恢复 OnlyLoadAppFromAsar）
    └── patcher/         补丁核心：实体/机器码/注入模板/补丁/回滚
```

依赖方向单向：`main → ui / console / patcher / system / asar / fuses`，`patcher → asar / fuses / system`，无循环依赖。

## 图标

沿用 Typora 原来的「白色圆角卡片 + 黑色 T」，但**按尺寸重绘**（原图直接缩放时小尺寸会糊）：

| 尺寸 | 处理 |
|---|---|
| 16 / 20 / 24 px | 去掉背景灰线、T 放大到 62%、不加描边（保证任务栏/标题栏能认出是 T） |
| 32 / 40 / 48 px | T 占 57%、灰线极淡、细描边 |
| 64 px 以上 | T 占 55%、还原原图的 5 条灰线 |

所有尺寸统一在**右下角加绿色对勾徽章**（`#16A34A` 绿圆 + 白勾 + 白描边圈）——
这是和原版 Typora 区分的关键标记：任务栏里一眼能认出这是激活过的那个，不会跟官方版混淆。

重绘脚本 `tools/make_icon.py`，源图是 Typora 自带的 `resources\assets\icon\icon_512x512@2x.png`（1024×1024）。
窗口图标不是靠资源 ID 取的，而是运行时用 `ExtractIconExW` 按索引从 exe 里取（免得依赖资源 ID 编号）。

## 开发

```
go install github.com/akavel/rsrc@latest      # 一次性：图标/清单嵌入工具（已装则在 %USERPROFILE%\go\bin）
go test ./src/...                             # 本地测试（*_test.go 不进仓库，见下）
build.bat 或 bash build.bat                    # 编译（缺 src\rsrc.syso 会自动生成）
go build -o typoratool.exe ./src              # 手动编译（需 src\rsrc.syso 已存在，否则没图标）
python tools/make_icon.py <源图> assets/typoratool.ico    # 重新生成图标（需 Pillow）
```

- `src/rsrc.syso`：图标 + 清单的资源对象，Go 构建时自动链入（同目录有 .go 就会被识别）
- 测试文件（`*_test.go`）按约定被 `.gitignore` 忽略、不进仓库；本地测试覆盖 asar 往返/真实归档解包、
  保险丝翻转、机器码解码与自动生成、路径容错、注入点定位、代码生成、假安装端到端（激活→校验→回滚→校验）等
- 环境变量 `TYPORATOOL_TEST=1`：仅跳过 typoratool 自身的真实注册表写入与 `%APPDATA%\Typora` 清理，并跳过自动启动 Typora（自测用；注入后的 Typora/hook 运行期仍会读写 `HKCU\Software\Typora`）
- 不设 `TYPORATOOL_DEBUG`：工具不写 `%TEMP%\typoratool-debug.log` 等调试日志
- 注入模板 `src/patcher/hook.go` 是补丁行为本体，改动后必须实机验证 `[L] pass`（见 [docs/TECHNICAL.md](../docs/TECHNICAL.md) §1.3 与 [docs/TROUBLESHOOTING.md](../docs/TROUBLESHOOTING.md)）
- 新版本兼容性核查工具用法见 [docs/RELEASE-CHECK.md](../docs/RELEASE-CHECK.md)

## 免责声明

仅供学习与技术研究，请支持正版 Typora。
