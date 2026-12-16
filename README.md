# 功率计 / Power Meter

轻量的 Windows 11 笔记本功率监视器，每秒更新电池与处理器功率，支持中英双语、便携版与每用户安装。

## 核心特性

- **开箱即用**：免驱免提权读取电池端净功率与 CPU 包功率。
- **平台估算**：装 PawnIO 提权读 Psys，估算整机输入（`≈`）。
- **口径联动**：主读数、托盘图标、均值峰值与 30 分钟走势同口径。
- **轻量常驻**：Miuix 随系统深浅与高 DPI 适配，托盘约 9 MB。
- **自启与更新**：受保护开机自启与双 SHA-256 静默自更新。

## 安装与运行

系统要求：Windows 11（x64），固件需通过 ACPI/WMI 暴露电池速率。

从 [Releases](https://github.com/dzshzx/power-meter/releases/latest) 下载：

- **安装包**：`PowerMeter-vX.Y.Z-windows-setup.exe`（当前用户，免提权）
- **便携版**：`PowerMeter-vX.Y.Z-windows.exe`（单文件直接运行）

均附 `.sha256`，无商业签名（SmartScreen 请核对校验）；双击仅请求一次 UAC。
取消 UAC 降级普通模式；平台功率需自装 [PawnIO](https://pawnio.eu/)。常用 CLI（免 UAC）：

```powershell
PowerMeter.exe --power-probe report.txt 10        # 逐源探测并采样 10 秒
PowerMeter.exe --third-party-notices notices.txt  # 导出第三方许可声明
```

其余开关见[设计说明](docs/design.md#命令行开关)，构建与验证见[构建指南](docs/building.md)。

## 文档索引

- [设计与工作机制](docs/design.md) — 口径、统计、自启、更新与 CLI
- [构建与打包](docs/building.md) — 交叉编译、字体、打包与测试索引
- [功率术语表](GLOSSARY.md) — 功率边界、供电状态与测量类别
- [发布流程](docs/release.md) · [第三方声明](third_party/NOTICE.md)
- [硬件数据源调研](docs/research/system-input-power.md)

## 许可证

代码以 [MIT](LICENSE) 开源；内嵌 `IntelMSR.bin`（LGPL-2.1+，支持同目录覆盖）。
完整声明与源码包见 [NOTICE.md](third_party/NOTICE.md) 或 `--third-party-notices`。
