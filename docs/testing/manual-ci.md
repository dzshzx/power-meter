# 手动 Windows CI

Windows 专属检查仅在 Windows 环境下运行，包括 Windows 平台 Go 测试、真实开机自启测试、构建产物的冒烟测试以及安装器实测。`Windows validation` 工作流（`.github/workflows/windows-validation.yml`）可手动触发，也可由 Release 工作流传入版本号调用；它会像本地构建一样，在装有 NSIS 和 HarfBuzz `hb-subset` 的 Linux 环境中先构建 EXE 与安装包：

```sh
go run ./tools/fonts
go tool mygo build -platform windows/amd64
```

随后把这份精确产物交给一次性托管 Windows runner（具备管理员权限，跑完即销毁）执行：

```sh
POWERMETER_LIVE=1 go test -count=1 ./...
go run ./tools/release smoke -exe dist/windows-amd64/PowerMeter.exe -work "$RUNNER_TEMP/smoke"
go run ./tools/release install-test -version 0.0.0 -build dist/windows-amd64
```

Release 工作流仅在开启 `gate` 参数时才运行 Windows Go 测试和 Linux 侧检查任务（见 `docs/release.md`）；冒烟测试与安装器实测则每次发版都会对即将发布的产物执行。

冒烟测试需要空的输出目录，只有冒烟测试失败时工作流才上传诊断文件。传感器测试接受没有电池或驱动的主机，但不可用的读数必须说明原因。

## 本地运行

EXE 和安装包可在 Linux 上交叉编译（生成安装包需安装 `makensis`，若只需 EXE 可加 `-skip-installer`），复制到 Windows 主机即可跑冒烟测试。真实开机自启测试会注册计划任务并写入 `Program Files` 目录，因此只能在一次性环境或 CI runner 上运行。如果目标机已安装 Power Meter（含 1.5 及更早版本），`install-test` 会直接拒绝运行。

Windows 主机上的 SSH 会话运行在 session 0，没有交互桌面，无法显示窗口。如需在本机跑界面检查，请通过一次性交互计划任务执行（例如 dotfiles 中的 `win-elevated run --run-level Limited`），或直接触发 `Windows validation` 工作流（其 runner 具备交互桌面会话）。

## 任务分支流程

手动 CI 针对已推送的任务分支运行，因此请先整理好提交再推送。CI 跑绿后，在 `worktree` 中运行 `wt land`：对已推送的分支，`wt land` 会将最新的 `origin/master` 合并进来而不改写已推送的提交，随后运行仓内合入前检查 `bash scripts/check.sh`，通过后快进推送到 `origin/master`。Windows 侧的验证即刚才通过的那次手动 CI。若合入前检查期间 `origin/master` 前进，`wt land` 会自动重跑。
