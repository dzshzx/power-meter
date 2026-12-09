# 手动 Windows CI

`Windows validation` 工作流（`.github/workflows/ci.yml`）的构建、测试步骤与 `gate` 开关都写在工作流文件里。

## 本地运行

EXE 和安装包可在 Linux 上交叉编译，复制到 Windows 主机即可跑冒烟测试。真实开机自启测试会注册计划任务并写入 `Program Files`，只在一次性环境或 CI runner 上跑。

Windows 主机上的 SSH 会话运行在 session 0，没有交互桌面，无法显示窗口。如需在本机跑界面检查，请通过一次性交互计划任务执行（例如 dotfiles 中的 `win-elevated run --run-level Limited`），或直接触发 `Windows validation` 工作流（其 runner 具备交互桌面会话）。

## 任务分支流程

手动 CI 针对已推送的任务分支运行，因此请先整理好提交再推送。CI 跑绿后，在 `worktree` 中运行 `wt land`：对已推送的分支，`wt land` 会将最新的 `origin/master` 合并进来而不改写已推送的提交，随后运行仓内合入前检查 `bash scripts/check.sh`，通过后快进推送到 `origin/master`。Windows 侧的验证即刚才通过的那次手动 CI。若合入前检查期间 `origin/master` 前进，`wt land` 会自动重跑。
