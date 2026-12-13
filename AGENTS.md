# power-meter 开发指南

技术术语见 `GLOSSARY.md`，构建与打包见 `README.md`，发版见 `docs/release.md`，PawnIO 许可义务见 `third_party/NOTICE.md`。改动电源采集源前须先读 `docs/research/system-input-power.md`；本机实测与自启安全规范见 `docs/testing/host-acceptance.md`、`protected-autostart.md`、`ui-localization.md`。

应用采用 Go + mygo 原生界面（`go tool mygo`，版本固定在 `go.mod`），仅支持 `windows/amd64`，在 Linux 上交叉构建。不迁移 1.5 及更早的 C# 版本，安装器禁止共存。

- **提权与驱动**：manifest 保持 `asInvoker`。GUI 启动时仅请求一次 UAC 提权，取消则降级普通模式运行；CLI 命令永不请求 UAC。PawnIO/Psys 须由用户自行安装官方驱动并提权启动，程序不得静默安装。
- **架构分层**：显示逻辑归 `meter.Session`（产出 `meter.View`，`internal/gui` 只负责绘制），数据快照仅来自 `power.Compose`，开机自启策略为 `internal/autostart/policy.go` 中的纯函数。新增规则须补 Go 本地测试；`--self-test` 用作发布版 EXE 的冒烟测试。
- **界面与预览**：自绘无框透明窗口（`internal/gui/shape.go`、`theme.go`）。改动外观时按 `docs/testing/ui-localization.md` 生成受影响场景的预览，查看整图并给维护者确认。升级 `mygo` 须单独成一次改动。
- **内存上限（<30 MB）**：无论托盘常驻还是打开窗口，任务管理器「内存」列须低于 30 MB：走 CPU 绘制并经 `winapp.BlendPixels` 处理透明通道，首次显示时再创建窗口，隐藏时不请求帧渲染，图形不带侧边遮罩。`TestWindowHeap` 只检查绘制引起的 Go 堆增量，进程专用工作集按 `docs/testing/host-acceptance.md` 实测。
- **字体**：MiSans 不入库；新增界面文案后须运行 `go run ./tools/fonts` 重新裁剪字集到 `internal/fonts/misans/`。无字集时仍可通过编译和常规测试，但 `--self-test` 会失败。设置弹窗须保留使用 MiSans 的声明。
- **发布物**：便携 EXE 与每用户安装器同等对待，须保留可替换的 `IntelMSR.bin`、LGPL 许可与对应源码包，且每个发布文件附带 `.sha256` 文件。`dist/` 为生成目录，不入库。
- **检查与发版**：合入前检查 `bash scripts/check.sh`。涉及依赖变更时，合入前须推分支并在 GitHub Actions 跑绿 `Windows validation`（`windows-validation.yml`）。发版：`gh workflow run release.yml --ref master -f bump=patch`（升 `minor`/`major` 须维护者确认）。
