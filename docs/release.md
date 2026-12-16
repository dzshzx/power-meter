# 发布

> 本页说明怎样发版、版本号从哪里来、出错后怎么办，以及公开产物复查；项目概览见仓根 `README.md`，构建与打包见 `docs/building.md`。

日常改动完成相应本地验证后合入并快进同步 `master`。

## 发版

发版只走 `.github/workflows/release.yml`：维护者在 `master` 头提交上派发它：

```sh
gh workflow run release.yml --ref master -f bump=patch
```

输入有三个：

- `bump`：`patch`（默认）、`minor` 或 `major`。默认 patch；minor（有用户能感知的新能力）与
  major（含 0.x→1.0）须先经维护者确认。内部重构、目录搬迁、删兼容层不算破坏性变更。
- `dry_run`：默认 `false`。设为 `true` 时可在任意分支运行，完整构建和核对，但不打 tag、不发布；
  运行摘要列出将要发布的版本、源提交和各发布文件的 SHA-256。
- `gate`：默认 `false`，不跑检查，直接构建、发布：每个提交合入时已过 `wt land` 的检查，手动触发的
  `Windows validation` 也跑全套。设为 `true`（`-f gate=true`）时先跑检查，没过就不发布。

工作流依次：

1. `tools/release next-version`：非 dry_run 时要求运行在 `master`。先判断这个提交是否已发过版：
   提交上有纯 `vX.Y.Z` tag、且同名 Release 已发布，才算发过版，非 dry_run 直接失败并说明「这个
   提交已发过版」。提交上只有 tag、同名 Release 没有发布时，视为上次发版没做完，沿用这个版本继续
   发布，不再升档。否则算出新版本号（见下节）。这一步在检查之前。
2. 调用 `Windows validation` 工作流（`.github/workflows/windows-validation.yml`，做法见 `docs/testing/manual-ci.md`）：
   在 Linux 上构建 EXE 与安装包，在 Windows 上对这两个文件跑冒烟测试和安装测试；`gate=true` 时还跑检查
   （`scripts/check.sh` 与 Windows 上的 Go 测试），没打开时传 `skip_gate` 跳过这两样。发版时它在构建命令上
   通过 `mygo build -version` 传入新版本号，不修改仓里的 `mygo.json`。
3. `tools/release package` 生成便携 EXE、当前用户安装包、第三方声明与对应源码包，每个发布文件旁各带
   一个 `.sha256` 校验文件，全部放在一个只放发布文件的目录里，并核对 EXE 的文件版本是新版本、
   每个校验文件都对、源码包是 `third_party/NOTICE.md` 固定的那一份。
4. `tools/release publish` 写运行摘要；非 dry_run 时依次：删掉同名的旧草稿 Release，建含全部
   发布文件的草稿，经 GitHub API 在该提交上打附注 tag `vX.Y.Z`（tag 已指向本提交就跳过，指向别的提交
   就失败），最后发布草稿；Release 说明写明 `source_commit`。
5. `tools/release manifest` 生成并校验应用内自更新所需的 `update.json`（含版本号、UTC 发布时间、
   更新说明、安装版与便携版的字节大小与 SHA-256、并发实测通过 SHA-256 的可用反代与 GitHub 官方兜底地址）；
   非 dry_run 时经 GitHub API 原子写入独立的 `update-manifest` 分支，不触碰 `master`。

## 版本号

- 基线是仓里所有纯 `vX.Y.Z` tag（三段数字，无前后缀）中按语义化版本比较最高的那个，按 `bump` 升一档。
  版本因此只升不降。
- 仓里 `mygo.json` 的 `version` 固定为开发占位值 `0.0.0`，本地构建的 EXE 与安装包显示的就是这个
  占位版本。Release 工作流构建时通过 `mygo build -version X.Y.Z` 覆写，不改写 `mygo.json`。
- EXE 的文件版本是 `X.Y.Z.0`，安装包登记的 `DisplayVersion` 是 `X.Y.Z`，都由 `mygo build` 按传入
  版本号（或 `mygo.json`）写入。安装包按固定的标识 `io.github.dzshzx.powermeter` 覆盖原安装，不比较版本号；
  本地占位版本不会进入正式包。1.5 及更早的版本（C# 程序，Inno Setup 安装）不能就地升级：
  安装包发现它就停下，请用户先卸载。
- 没有另外的构建号。

## 出错后怎么办

- 任何一步失败，恢复办法都是修好后用同一条触发命令重跑。打 tag 之前失败时，重跑按同一个 `bump`
  算出同一个版本，并替换上次留下的草稿；打 tag 之后失败时，重跑认出这个提交上的 tag，沿用该版本
  继续发布。不需要手工删 tag、删草稿或发布草稿。
- 已发布的 tag 不移动、不删除、不复用；发布后才发现问题时向前修，修代码后发下一个 patch。

## 公开产物复查

Release 完成后，在 Windows 交互桌面上从本仓库 checkout 复查公开产物：

```sh
go run ./tools/release verify -version X.Y.Z -out <空目录>
```

它下载该版本全部发布文件，核对每个文件的 `.sha256` 校验文件、EXE 文件版本、`asInvoker`、冒烟测试、导出的
第三方声明与发布的一致及对应源码包，并在输出目录写出 `verification.json` 与窗口截图。

公开的 EXE 在 Linux 上可逐字节复现：在不带 tag 的克隆里检出 Release 说明写的 `source_commit`，取字体、
带 `-version` 构建，得到的 `PowerMeter.exe` 与发布文件的 SHA-256 相同（v1.6.0 实测）。tag 会改变嵌入的模块版本，
所以克隆时不带 tag；字体由 HarfBuzz 的 `hb-subset` 裁剪，它的版本也要与发版构建相同（Release 工作流的
日志里 `hb-subset --version` 一行）；安装包内含打包时间，不能逐字节复现。

```sh
git clone --no-tags https://github.com/dzshzx/power-meter.git && cd power-meter
git checkout <source_commit>
go run ./tools/fonts
go tool mygo build -platform windows/amd64 -skip-installer -version X.Y.Z
sha256sum dist/windows-amd64/PowerMeter.exe
```

发布产物只存在于 GitHub Release，不直接提交到仓库。
