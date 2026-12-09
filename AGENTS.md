# power-meter 开发指南

技术术语见 `GLOSSARY.md`，构建与打包见 `README.md`，发版见 `docs/release.md`，PawnIO 许可义务见 `third_party/NOTICE.md`。改动电源采集源前须先读 `docs/research/system-input-power.md`；本机实测与自启安全规范见 `docs/testing/host-acceptance.md`、`protected-autostart.md`、`ui-localization.md`。

不迁移 1.5 及更早的 C# 版本，安装器禁止共存。

- **提权与驱动**：manifest 保持 `asInvoker`。GUI 启动时仅请求一次 UAC 提权，取消则降级普通模式运行；CLI 命令永不请求 UAC。PawnIO/Psys 须由用户自行安装官方驱动并提权启动，程序不得静默安装。
- **架构分层**：显示逻辑归 `meter.Session`（产出 `meter.View`，`internal/gui` 只负责绘制），数据快照仅来自 `power.Compose`，开机自启策略为 `internal/autostart/policy.go` 中的纯函数。新增规则须补 Go 本地测试；`--self-test` 用作发布版 EXE 的冒烟测试。
- **界面与预览**：自绘无框透明窗口（`internal/gui/shape.go`、`theme.go`）。修改界面后先生成预览图（`POWERMETER_PREVIEW_DIR=<dir> go test -run TestPreviews ./internal/gui`）给维护者确认再提交。升级 `mygo` 须单独成一次改动。
- **内存上限（<30 MB）**：托盘常驻与打开窗口时，任务管理器「内存」列都须低于 30 MB；现有做法（CPU 绘制、首次显示才建窗口、隐藏时不渲染、图形无侧边遮罩）见 `internal/gui/heap_test.go` 与 `shape.go` 的注释。
- **字体**：新增界面文案后须运行 `go run ./tools/fonts` 重新裁剪字集到 `internal/fonts/misans/`。无字集时仍可通过编译和常规测试，但 `--self-test` 会失败。设置弹窗须保留使用 MiSans 的声明。
- **检查与发版**：涉及依赖变更时，合入前须推分支并在 GitHub Actions 跑绿 `Windows validation`（`ci.yml`）。发版：`~/workspace/fleet-state/tools/rollout/rollout release power-meter`（升 `minor`/`major` 须维护者确认）。
