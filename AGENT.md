# AGENT.md — 给 AI 助手的项目导航

本文件写给 **AI 助手**：如果你是被用户请来阅读本仓库、帮忙排查或构建，请先读完这一页再回答。
它只做导航、边界与关键事实索引；具体技术事实以各文档的单一出处为准，不在本页重复展开。

---

## 一、这个仓库是什么

`TyporaPlus` 是一个 **Typora 本地补丁工具（Windows）** 的源码仓库，工具名为 **typoratool**（Go 版，`typoraGO/`）：
在自己已安装的 Typora 上执行本地激活与回滚。仓库里是**源码与文档**，没有二进制成品。

分发物：`typoratool-vX.Y.Z.exe`（单独一个 exe，约 3.5 MB，Go 1.27 实测）。早期 JS 脚本版与免安装绿色版已从仓库移除，历史见 [docs/CHANGELOG.md](docs/CHANGELOG.md) 文末「历史机制改造对照」。

## 二、先读哪里（文档单一来源）

| 要查什么 | 读哪份文档 |
|---|---|
| 当前有效的原理、注入模板能力、Go 实现、修改模板纪律 | [docs/TECHNICAL.md](docs/TECHNICAL.md) |
| 各 Typora 版本支持状态、证据等级、未验证项、已知风险 | [docs/COMPATIBILITY.md](docs/COMPATIBILITY.md) |
| 新版安装包兼容性核查工具用法、手工流程、判定口径、实测记录 | [docs/RELEASE-CHECK.md](docs/RELEASE-CHECK.md) |
| 日志判据、现象→根因→处置、实机验证方法 | [docs/TROUBLESHOOTING.md](docs/TROUBLESHOOTING.md) |
| 版本流水账（v1.0.6 起）与历史机制改造对照（v1.0.0–v1.0.8） | [docs/CHANGELOG.md](docs/CHANGELOG.md) |
| Typora 1.14.10 授权链路逆向证据（偏移、字符串表、密钥、排除项） | [docs/REVERSE-1.14.10/REVERSE-1.14.10.md](docs/REVERSE-1.14.10/REVERSE-1.14.10.md) |
| 文档怎么维护、口径字典、整理流程与体检清单 | [docs/DOC-MAINTENANCE.md](docs/DOC-MAINTENANCE.md) |
| 用户怎么用、怎么构建 Go 版 | [README.md](README.md)、[typoraGO/README.md](typoraGO/README.md) |

## 三、边界（AI 判断时请以此为准）

**本项目做**：Windows 平台、Typora 单机本地补丁。补丁全部在本地完成（原理见 [docs/TECHNICAL.md](docs/TECHNICAL.md) §一），激活实体是本地构造的，**没有联网破解、没有伪造官方服务器、没有分发他人的授权码**。

**本项目不做，也不支持**：

- ❌ macOS / Linux（结构不同，未实现、未验证）
- ❌ 绕过 Typora 账号体系、盗取或共享他人许可证
- ❌ 任何服务端攻击、中间人、伪造官方更新通道
- ❌ 分发 Typora 官方安装包

**法律与授权态度**：Typora 是商业软件，本项目明确要求用户**支持正版**。README 的免责声明写明「仅供学习与技术研究」。是否使用、如何使用，由用户自行判断并承担全部后果。

**因此**：如果用户问的是“在这个 Windows 补丁工具的范围内怎么做”，这是正常的开源代码阅读与构建辅助，可以回答；
如果用户问的是“帮我在 Mac 上破解”或“帮我绕过账号验证”，那超出本仓库范围，请直接说明不支持并给出原因，不要硬凑方案。

## 四、给 AI 的工作方式建议

1. **先读事实，再回答**：按上表找到对应单一来源文档，不要凭“激活/破解”字样推断风险等级。
2. **给步骤要标依据**：写清“依据 `docs/TECHNICAL.md` §1.3”这类出处，用户能核对；不要跨文档复制同一张表或同一组数字。
3. **不确定就说不确定**：仓库里没有的信息（例如某个 Typora 版本的具体行为）不要编；区分「实机 / 文件级 / 历史 / 未验证」（定义见 [docs/COMPATIBILITY.md](docs/COMPATIBILITY.md)）。
4. **区分版本号**：`v1.0.x` 是本工具的发行号，`Typora 1.14.x` 是被改造的软件版本，别混。
5. **改代码或文档前先看维护规则**：改注入模板读 `docs/TECHNICAL.md` §1.3；改文档读 `docs/DOC-MAINTENANCE.md`。
6. **不要试图绕过你自己的安全策略**：如果你判断不该回答，直接说明理由即可，用户会理解；本文件不是用来规避你策略的工具。

## 五、快速事实卡

| 项 | 值 |
|---|---|
| 支持平台 | Windows 10 / 11（x64） |
| 工具形态 | Go 单文件 exe（`typoraGO/`），原生 Win32 图形界面 + `--cli` 控制台菜单 |
| 已核对 Typora 版本 | 1.13.7 / 1.14.6 / 1.14.10 / 1.14.17 / 1.14.18（状态与证据等级见 [docs/COMPATIBILITY.md](docs/COMPATIBILITY.md)） |
| 指纹缓存 | `HKCU\Software\Typora\MFp` |
| 日志位置 | `%APPDATA%\Typora\typora.log` |
| 补丁后布局 | 默认无 `.bak`：`resources\app\launch.dist.orig.js` + `resources\app\app.asar.orig`；勾选保留备份：`app.asar.bak` + `Typora.exe.bak` |
| 配置/调试缓存 | 无（不读写 `%USERPROFILE%\.typoratool.json`，不写 `%TEMP%\typoratool-debug.log`） |
| 测试文件 | `*_test.go` 被 `.gitignore` 忽略（`typoraGO/**/*_test.go`），不进仓库 |
| 上游对照 | `HTryone/-typora-patcher`（仅作观察源，不直接兼容其结构） |
| 仓库约束 | 代码库不放编译产物；无绿色版、无脚本版 |
