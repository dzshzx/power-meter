# 发布

> 本页说明怎样发版、版本号从哪里来、出错后怎么办，以及公开产物复查；项目概览与构建见仓根 `README.md`。

日常改动完成相应本地验证后合入并快进同步 `master`。

## 发版

发版只走 `.github/workflows/release.yml`：维护者用私有的 rollout 工具在 `master` 头提交上派发它并等运行结束，
等价于：

```sh
gh workflow run release.yml --ref master -f bump=patch
```

输入 `bump` 默认 `patch`；`minor`（有用户能感知的新能力）与 `major`（含 0.x→1.0）须先经维护者确认。
内部重构、目录搬迁、删兼容层不算破坏性变更。`dry_run`、`gate` 与各步做法见 `.github/workflows/release.yml`
与 `tools/release` 各子命令的注释。

## 版本号

- 安装包按固定标识覆盖原安装，不比较版本号。1.5 及更早的版本（C# 程序，Inno Setup 安装）不能就地升级：
  安装包发现它就停下，请用户先卸载。
- 没有另外的构建号。

## 出错后怎么办

- 已发布的 tag 不移动、不删除、不复用；发布后才发现问题时向前修，修代码后发下一个 patch。

## 公开产物复查

Release 完成后，在 Windows 交互桌面上从本仓库 checkout 复查公开产物：

```sh
go run ./tools/release verify -version X.Y.Z -out <空目录>
```

检查项见 `tools/release/verify.go` 中 `runVerify` 的注释。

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
