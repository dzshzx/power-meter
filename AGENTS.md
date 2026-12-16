# power-meter

文档：GLOSSARY.md、docs/design.md、docs/building.md、docs/release.md
专题：third_party/NOTICE.md、docs/research/system-input-power.md、docs/testing/

- 平台：仅 windows/amd64，不迁/禁共存 1.5；便携/安装同附可换 IntelMSR.bin/LGPL/源码。
- 提权：asInvoker；GUI 限一次 UAC，CLI 禁 UAC；禁代装 PawnIO。
- 分层：meter.Session→View，gui 只绘；快照仅来自 power.Compose；自启策略纯函数补单测。
- 界面与内存：改外观按 ui-localization.md 预览；mygo 独立升级；工作集 <30 MB（实机测）。
- 字体：改文案跑 `go run ./tools/fonts`，不入库；设置须留 MiSans 声明。
- 验证：`bash scripts/check.sh`；改依赖先过 windows-validation.yml。
