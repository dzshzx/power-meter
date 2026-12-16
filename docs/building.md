# 构建、打包与仓库结构

Power Meter 使用 Go 与 [mygo](https://github.com/egoist/mygo) 原生界面编写，仅支持 `windows/amd64`，可在 Linux 或 Windows 上交叉编译。正式发布与 Windows CI 验证均在 Linux 上构建产物并交给 Windows 测试。

## 前置依赖

- **Go 与 mygo**：版本固定在 `go.mod`（含 `tool` 指令），禁止在 `go.mod` 添加 `toolchain` 行；升级 `mygo` 须单独成一次改动。
- **HarfBuzz `hb-subset`**（Ubuntu 为 `libharfbuzz-bin`）：用于裁剪 MiSans 字体子集。
- **NSIS `makensis`**：仅生成安装包时需要（只编译便携 EXE 可跳过）。

## MiSans 字体获取与裁剪

MiSans 许可协议禁止单独分发完整字体文件，因此字体不入库。构建正式版或带界面文字的产物前须运行：

```sh
go run ./tools/fonts
```

该工具按固定流程生成内嵌字体：

1. 通过 HTTP Range 从小米官方 `MiSans.zip` 仅拉取 `Regular`、`Medium`、`Semibold` 三个字重，按固定 SHA-256 校验后缓存到用户缓存目录（已有且一致时不再下载）。
2. 扫描 `internal/` 与 `cmd/` 非测试 Go 源码字面量、`locales/` 翻译文件，以及 ASCII、Latin-1、常用标点、中日韩符号与全角字符，写入 `internal/fonts/characters.txt`。
3. 调用 `hb-subset` 裁剪后写入 `internal/fonts/misans/`（已由 `.gitignore` 忽略），构建时嵌入 EXE；界面之外的字符（如系统原生报错）自动回退到系统字体。

增改界面文案后须重新运行 `go run ./tools/fonts`，否则 `go test ./tools/fonts` 会报出缺失字符；设置弹窗须保留使用 MiSans 字体的声明。未拉取字体仍可离线编译和通过常规测试（此时窗口回退系统字体，保证检查只依赖代码且不联网），但 `--self-test` 会失败，不可用于发布。

## 构建与打包

```sh
go run ./tools/fonts                                         # 拉取并裁剪 MiSans（发布构建必跑）
go tool mygo build -platform windows/amd64                   # EXE 与安装包，输出到 dist/windows-amd64/
go tool mygo build -platform windows/amd64 -skip-installer   # 仅构建便携 EXE
```

- 打包配置见 `mygo.json`（本地构建固定使用占位版本 `0.0.0`），应用图标源文件为 `installer/icon.png`，NSIS 安装步骤见 `installer/installer.nsh`。
- 产物为单文件 EXE，内置字体、图标、`IntelMSR.bin`、第三方声明及清单（DPI awareness 与 `asInvoker`），无需旁置 DLL 或配置文件。
- 便携 EXE 与每用户安装包须保持同等能力与合规附件（可替换的 `IntelMSR.bin`、LGPL 许可文本与对应源码包）。
- `dist/` 为本地构建输出目录，不纳入版本控制。正式发版流程与逐字节复现见 [docs/release.md](release.md)。

## 检查与验证

- **Linux 合入检查**：`bash scripts/check.sh`（校验 `go.mod` 工具链与当前 Go 版本一致、`gofmt`、`go vet`、`staticcheck`、`go test` 及 shell 脚本语法；`vet` 与 `staticcheck` 分别覆盖 `linux` 与 `windows/amd64`）。
- **依赖与外观变更**：涉依赖变更须推分支并在 GitHub Actions 跑绿 `Windows validation`（`windows-validation.yml`，见 [docs/testing/manual-ci.md](testing/manual-ci.md)）；改外观须按 [docs/testing/ui-localization.md](testing/ui-localization.md) 生成受影响预览并交维护者确认。
- **实机与自启安全验收**：[docs/testing/host-acceptance.md](testing/host-acceptance.md)、[docs/testing/protected-autostart.md](testing/protected-autostart.md)。
