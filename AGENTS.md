# power-meter 开发指南

路由：`GLOSSARY.md`（术语）· `docs/design.md`（工作机制）· `docs/building.md`（构建与结构）· `docs/release.md`（发版）· `third_party/NOTICE.md`（合规）。改采集源前先读 `docs/research/system-input-power.md`；实机、自启安全、界面预览与 Windows CI 见 `docs/testing/host-acceptance.md`、`protected-autostart.md`、`ui-localization.md`、`manual-ci.md`。

- **平台与兼容**：仅支持 `windows/amd64`（Linux 交叉构建）；不迁移 1.5 及更早 C# 版本，安装器禁止共存。
- **提权与驱动**：manifest 保持 `asInvoker`；GUI 启动仅请求一次 UAC，取消则降级普通模式；CLI 命令永不请求 UAC。禁止静默安装 PawnIO 驱动。
- **架构分层**：显示逻辑归 `meter.Session`（产出 `meter.View`，`internal/gui` 只绘制），快照仅来自 `power.Compose`，自启策略为 `internal/autostart/policy.go` 纯函数；新增规则须补 Go 单测。
- **界面与预览**：自绘无框透明窗口（`internal/gui/shape.go`、`theme.go`）；改外观按 `docs/testing/ui-localization.md` 生成受影响预览并交维护者确认。升级 `mygo` 须单独成一次改动。
- **内存上限（<30 MB）**：托盘常驻与开窗专用工作集须低于 30 MB：走 CPU 绘制与 `winapp.BlendPixels`，首次显示再建窗，隐藏不渲染，图形禁侧边遮罩（`TestWindowHeap` 仅测 Go 堆增量，实机专用工作集按 `docs/testing/host-acceptance.md` 实测）。
- **字体**：新增界面文案后须运行 `go run ./tools/fonts` 重裁字集（不入库；无字集可编过但 `--self-test` 失败）；设置弹窗须保留 MiSans 声明。
- **发布物**：便携 EXE 与每用户安装器须保持同等能力与合规附件（可替换 `IntelMSR.bin`、LGPL 许可与源码包）。
- **验证**：合入前运行 `bash scripts/check.sh`；涉依赖变更推分支在 GitHub Actions 跑绿 `Windows validation`（`windows-validation.yml`）。
