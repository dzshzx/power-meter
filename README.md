# 功率计 / Power Meter

轻量的 Windows 11 笔记本功率监视器，直接读取电池与处理器能量传感器，每秒更新各口径读数。内置简体中文与英文界面（默认跟随系统），提供免安装便携版与每用户安装包。

## 核心特性

- **开箱读取基础口径**：实时显示电池端净功率（含电压、估算电流与电量）及 CPU 包功率，无需驱动或管理员权限。
- **可选平台与整机估算**：安装 [PawnIO](https://pawnio.eu/) 驱动并以管理员运行后，可读取平台功率（Intel Psys）并估算整机输入功率（`≈`）。
- **多视图同步联动**：支持在「整机功率」与「电池端净功率」间切换，主读数、托盘图标、10 分钟加权均值、5 分钟峰值与 30 分钟走势图保持同一口径。
- **低占用托盘监测**：最小化后在托盘后台运行，文字图标按状态着色（充电绿、放电琥珀、其余灰，`≥ 99.5 W` 显示 `99+`），悬停展示精确读数；托盘常驻约 9 MB、开窗约 20 MB。
- **外观与高 DPI 适配**：Miuix 卡片风格随系统切换浅/深色，内嵌 MiSans 字体，适配 100%–300% Per-Monitor V2 缩放。
- **受保护开机自启**：以管理员勾选后，通过任务计划程序在登录时静默进入托盘，仅运行受权限保护的副本。
- **应用内自更新**：启动后静默检查或手动检查，支持多源清单与镜像兜底、双重 SHA-256 校验，以及安装版/便携版静默升级。

## 安装与运行

系统要求：Windows 11（x64），且笔记本固件通过 ACPI/WMI 暴露电池充放电速率（仅报状态的机型会显示 `N/A`）。

从 [Releases](https://github.com/dzshzx/power-meter/releases/latest) 下载：

- **安装包**：`PowerMeter-vX.Y.Z-windows-setup.exe`（安装到当前用户，无需管理员权限）
- **便携版**：`PowerMeter-vX.Y.Z-windows.exe`（单文件直接运行）

发布文件均附 `.sha256` 校验和；程序未使用商业代码签名，首次运行触发 SmartScreen 时请核对仓库来源与 SHA-256。

双击打开窗口时会请求一次 UAC 提权以读取平台功率与整机估算；取消提权仍可按普通模式读取电池与 CPU 包功率。平台功率需自行安装官方 [PawnIO](https://pawnio.eu/) 驱动（程序内嵌 `IntelMSR.bin` 模块，详情见 [设计说明](docs/design.md#功率口径与传感器探测)）。

## 用法与命令行

日常直接启动即可：单击托盘图标恢复窗口，右键菜单或设置弹层可切换口径、开关开机自启、切换语言或检查更新。

常用命令行工具（诊断与导出命令不弹出 UAC；探测 PawnIO 请从管理员终端运行）：

```powershell
PowerMeter.exe --power-probe report.txt 10        # 逐源探测并采样 10 秒
PowerMeter.exe --third-party-notices notices.txt  # 导出内嵌的第三方许可声明
```

<details>
<summary>其余命令行开关（自启维护、自检与预览）</summary>

| 开关                                                      | 作用                                              |
| --------------------------------------------------------- | ------------------------------------------------- |
| `--no-elevate`                                            | 直接打开窗口，继承当前权限，不主动请求 UAC        |
| `--autostart`                                             | 登录自启入口，直接进入托盘（由计划任务提供权限）  |
| `--sync-autostart`                                        | 安装升级时刷新受保护自启副本                      |
| `--remove-autostart`                                      | 卸载或清理时移除自启任务与受保护副本              |
| `--self-test <report.txt>`                                | 发布物冒烟自检                                    |
| `--screenshot <out.png> [DPI]`                            | 渲染主窗口截图预览                                |
| `--tray-preview <out.png> <瓦数> <charging\|discharging>` | 渲染托盘文字图标预览                              |

未知、缺失或非法参数以退出码 `2` 退出；各开关退出码与细节见 [设计说明](docs/design.md#命令行开关)。

</details>

## 文档索引

- [设计与工作机制](docs/design.md) — 功率口径计算、显示统计、自更新、受保护自启、设置与完整 CLI 说明
- [构建与打包](docs/building.md) — 交叉编译、MiSans 字体裁剪、NSIS 打包、检查脚本与项目结构
- [功率术语表](GLOSSARY.md) — 功率边界、八种供电状态与测量类别定义
- [发布流程](docs/release.md) — Release 工作流、版本号规则与产物复查
- 专项与测试：[硬件数据源调研](docs/research/system-input-power.md) · [手动 CI](docs/testing/manual-ci.md) · [实机验收](docs/testing/host-acceptance.md) · [自启安全](docs/testing/protected-autostart.md) · [界面与预览](docs/testing/ui-localization.md)

## 许可证

本项目代码以 [MIT 许可证](LICENSE) 发布。内嵌 PawnIO `IntelMSR.bin`（LGPL-2.1-or-later，支持同目录同名文件覆盖）及 mygo、Lucide、MiSans、Go 组件许可详见 [third_party/NOTICE.md](third_party/NOTICE.md)，Release 与 `--third-party-notices` 均包含完整声明与对应源码包。
