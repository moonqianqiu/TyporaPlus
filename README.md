# Typora Patcher — typoratool（Typora 激活工具 · Go 版）

<p align="center">
  <img src="typoraGO/assets/typoratool-logo.png" width="96" alt="typoratool"/>
</p>

Windows 平台的 Typora 本地激活工具：**单文件 exe（约 3.5 MB，Go 1.27 实测）、零第三方依赖、不需要 Node.js**。
默认是原生 Win32 图形界面（自绘按钮 + 浅色配色 + Per-Monitor V2 DPI 感知），控制台菜单用 `--cli`。

> 本仓库只保留 **Go 版工具（`typoraGO/`）**、**逆向分析（`docs/REVERSE-1.14.10/`）** 与相关文档；
> 早期 JS 脚本版与免安装绿色版已从仓库移除。

## 做了什么

- **一键激活**：解包 `app.asar`、翻转 Electron 保险丝（`OnlyLoadAppFromAsar`）、向 `launch.dist.js` 注入授权 Hook、写入注册表授权值；机器码与邮箱全自动，零输入。
- **一键回滚**：还原 `app.asar` / `Typora.exe` 备份，清理解包目录与注册表授权值。
- **运行期维持**：注入模板自带自动更新拦截、`2nd` 二次校验定时器屏蔽、`SLicense` / `IDate` 定时恢复、指纹预热与注册表缓存（跨机器可用）。
- **状态检查**：`--status` / 「刷新状态」只读查看安装状态、版本号、保险丝、注入标记与注册表值。
- **适配版本**：Typora 1.13.7 / 1.14.6 / 1.14.10 / 1.14.17 / 1.14.18（Windows x64）；各版本状态与证据等级见 [docs/COMPATIBILITY.md](docs/COMPATIBILITY.md)。

## 快速开始

1. 双击 `typoratool.exe` → UAC 点「是」
2. 窗口里点 **「一键激活」** → 等 10~30 秒 → 看到「激活完成」，Typora 自动打开
3. 机器码、邮箱都不用填；安装目录自动检测（注册表 App Paths → 常见路径）。检测不到（免安装版 / 非常规目录）时点「浏览…」选能直接看到 `Typora.exe` 的那一层，选一次就记住

窗口按钮：**一键激活** / **回滚还原** / **刷新状态** / **使用教程** + 只读运行日志区。重复启动会被单实例锁挡住，只把已有窗口唤到前台。

## 命令行

```
typoratool.exe --status                     只读查看状态
typoratool.exe --activate --yes             直接激活（全自动，零输入）
typoratool.exe --rollback --yes             直接回滚
typoratool.exe --dir "D:\Apps\Typora"       指定安装目录
typoratool.exe --machine <Base64> --email x@y.z   可选：手动指定机器码/邮箱
typoratool.exe --cli                        用控制台菜单（数字选择）
typoratool.exe --no-elevate                 调试用：不自动提权
typoratool.exe --no-color                   控制台模式关闭彩色输出
```

缓存位置与路径规则等细节见 [typoraGO/README.md](typoraGO/README.md)。

## 常见问题

| 情况 | 处理 |
|---|---|
| 激活后仍显示试用 / 每次打开都弹未激活 | 先「回滚还原」→ 再「一键激活」；仍不行看 [docs/TROUBLESHOOTING.md](docs/TROUBLESHOOTING.md) |
| 想升级 Typora | 先「回滚还原」→ 装新版 → 再「一键激活」；新版兼容性先查 [docs/COMPATIBILITY.md](docs/COMPATIBILITY.md) |
| Typora 更新后失效 / 其他运行期异常 | 见 [docs/TROUBLESHOOTING.md](docs/TROUBLESHOOTING.md) |
| 杀毒软件报毒 / 想恢复原版 | 未签名 exe 常见误报，加白名单；恢复原版点「回滚还原」 |

## 仓库结构

```
TyporaPlus/
├── README.md                 本文件
├── AGENT.md                  给 AI 助手的项目导航与边界说明
├── docs/
│   ├── TECHNICAL.md          技术手册：注入原理 / Go 实现 / 维护纪律
│   ├── COMPATIBILITY.md      版本支持矩阵 / 未验证项 / 已知风险
│   ├── RELEASE-CHECK.md      新版安装包兼容性核查手册（工具用法 / 手工步骤 / 实测记录）
│   ├── TROUBLESHOOTING.md    排错与实机验证
│   ├── CHANGELOG.md          更新日志（v1.0.6 起）+ 历史机制改造对照
│   ├── DOC-MAINTENANCE.md    文档整理与维护规范（文档地图 / 单一来源 / 体检清单）
│   └── REVERSE-1.14.10/      Typora 1.14.10 逆向报告 + 复现脚本 + 字符串表
├── tools/
│   └── check-release.ps1     新版安装包核查入口脚本（解包到临时目录 → 调 Go 核查工具 → 出报告）
└── typoraGO/                 Go 版激活工具源码（用法、结构、开发见 typoraGO/README.md）
    ├── assets/               图标、manifest、logo
    ├── tools/
    │   ├── make_icon.py      图标重绘脚本
    │   └── releasecheck/     新版兼容性核查工具（go run ./tools/releasecheck）
    └── src/                  分包的 .go 源码
```

## 文档索引

- [docs/TECHNICAL.md](docs/TECHNICAL.md) —— 当前有效的原理与实现
- [docs/COMPATIBILITY.md](docs/COMPATIBILITY.md) —— 各版本支持状态、未验证项、已知风险
- [docs/RELEASE-CHECK.md](docs/RELEASE-CHECK.md) —— 新版安装包兼容性核查手册与实测记录
- [docs/TROUBLESHOOTING.md](docs/TROUBLESHOOTING.md) —— 日志判据、常见问题、实机验证
- [docs/CHANGELOG.md](docs/CHANGELOG.md) —— 更新日志与历史机制改造对照
- [docs/DOC-MAINTENANCE.md](docs/DOC-MAINTENANCE.md) —— 文档整理与维护规范
- [docs/REVERSE-1.14.10/REVERSE-1.14.10.md](docs/REVERSE-1.14.10/REVERSE-1.14.10.md) —— 1.14.10 授权链路逆向报告
- [typoraGO/README.md](typoraGO/README.md) —— Go 版用法、目录结构、构建、测试、图标
- [AGENT.md](AGENT.md) —— 给 AI 助手的说明

## 免责声明

仅供学习与技术研究，请支持正版 Typora。
