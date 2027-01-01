# 排错与实机验证

本文只负责**运行期问题排查**与**实机验证方法**。原理与实现见 [TECHNICAL.md](TECHNICAL.md)，版本状态 / 未验证项 / 风险见 [COMPATIBILITY.md](COMPATIBILITY.md)，新版安装包的静态核查见 [RELEASE-CHECK.md](RELEASE-CHECK.md)。

---

## 一、日志在哪、怎么看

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
若它出现在 `no info` **之后**，说明本机指纹没赶上那次校验 —— 这是 v1.0.5 及更早版本「换电脑必回试用」的根因（机器码是异步查的、校验是同步取指纹的）。v1.0.6 起带 `__warmRealFp` 预热的注入模板已修掉；确认办法：`resources\app\launch.dist.js` 里搜得到 `__warmRealFp`。

---

## 二、常见现象 → 根因 → 处置

| 现象 | 根因 | 处置 |
|---|---|---|
| 第一天正常，第二天弹「试用期剩余 X 天」；安装目录里 `resources\app.asar` **又出现了** | Typora 静默自动更新，把打补丁的 exe 与 app 整个换回官方版 | 用带更新拦截的版本重新「一键激活」；升级请先回滚 → 装新版 → 再激活 |
| 运行中（约 8 分 50 秒）弹「试用 0 天」，重启又正常 | `2nd` 二次校验抽到「无条件吊销」分支 | 用拦截了该定时器的版本重新激活 |
| 换一台电脑就未激活（本机怎么试都正常） | 构建机指纹与目标机不同，且指纹没赶上校验（旧版） | 用带预热逻辑的版本（v1.0.6+）重新激活；按 §四 模拟换机自测 |
| Typora 启动立即退出 / 日志出现 `ERROR Integrity check failed` | 窄 fs 重定向缺失，或 `resources\app\launch.dist.orig.js` 被删/改 | 回滚后重新激活，不要删除 `app\launch.dist.orig.js` 与 `app\app.asar.orig` |
| Typora 启动后读到的是原版行为（补丁没生效） | `resources\app.asar` 仍在原位置，Electron 优先加载了原归档 | 回滚后重新激活；确认 `resources\app.asar` 不存在（默认模式在 `app\app.asar.orig`，保留备份模式在 `app.asar.bak`） |
| `typoratool.exe` 被杀软删了/报毒 | 未签名的自制程序常被误报 | 加白名单 |
| 激活报「打开注册表键失败…错误码 2」 | v1.0.6 及更早 Go 版只打开注册表键、不创建 | 用 v1.0.7+（`RegWriteString` 缺键自动创建） |
| UAC 提权后 Typora 仍显示未激活（用内置 Administrator 确认提权） | 提权后 HKCU 指向 Administrator，授权写给了错误用户 | 用 v1.0.7+（原用户 SID/配置目录重定向回原用户 Hive） |
| 键入路径时多了引号 / 选到了 `Typora.exe` 或子目录 | 直接粘贴带引号路径或选深一层 | 工具会自动纠正（引号剔除、最多向上三层）；仍不行请选含 `Typora.exe` 的那层 |

---

## 三、怎么确认补丁真的生效了

1. 打开 `resources\app\launch.dist.js`，开头应能看到 `/** Hook破解开始 */` 与 `__warmRealFp`（指纹预热逻辑）；
2. 「关于 Typora」里的版本号不应该比你装的版本更高（变高了 = 被自动更新洗过）；
3. 启动后看日志：出现 `[L] pass` 即为通过。

---

## 四、模拟「换一台电脑」自测（开发者）

要**人为把指纹改坏**才能验证自适配逻辑：

1. 打开 `resources\app\launch.dist.js`，把 5 处 `"fingerprint":"..."` 的值临时改成任意假值（如 `AAAAAAAAAA`），`"deviceId"` 也可以一起改假；
2. 删掉注册表缓存：`HKCU\Software\Typora` 下的 `MFp` 值（有就删）——它是指纹缓存；
3. 用**全新配置目录**启动，避免旧 profile 干扰：

```bat
Typora.exe --user-data-dir=D:\tmp\fresh-profile
```

4. 看新建的 `typora.log`：出现 `[L] pass`（且 `[machineCode] <真指纹>` 排在许可校验之前）就说明自适配没问题；
5. 测完把指纹改回真值（或「回滚还原」→「一键激活」重新注入）。

---

## 五、实机验证清单（1.14.10 已逐项走过）

激活后按顺序确认：

1. **落盘（默认不保留 `.bak`）**：`resources/` 下出现 `app/`（含 `launch.dist.js`、`launch.dist.orig.js`、`app.asar.orig`），原 `resources/app.asar` 不在原位，且没有 `app.bak/`、`Typora.exe.bak`、`app.asar.bak`。若勾选「保留回滚备份」，则改为 `resources/app.asar.bak` 与 `Typora.exe.bak` 存在，`resources/app/` 内没有 `app.asar.orig`。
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
6. **回滚**：点「回滚还原」→ `app.asar` 恢复（默认模式从 `app\app.asar.orig` 移回，保留备份模式从 `app.asar.bak` 移回）、`app/` 消失、默认模式保险丝恢复为 `'1'`、注册表授权值 `SLicense` / `IDate` 被清（`MFp` 指纹缓存保留）、Typora 回官方原版。

> 1.14.18 的实机记录只覆盖单次启动 `[L] pass`（见 [CHANGELOG.md](CHANGELOG.md) `1.0.8` 节）；上述完整清单在 1.14.18 上的复核情况未单独记录。
