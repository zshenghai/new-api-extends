# 上游版本升级

在 Windows Git Bash 的仓库根目录执行。也可以直接告诉 Codex「升级到官方 v1.0.0-rc.53，完成验证并推送主线」。完整流程见[分支与版本](../extend-docs/extend-maintenance.md#分支与版本)。

```bash
git status -sb
git switch midcloud
git remote -v
# 以下两个命令任选一个
bash bin/upgrade-upstream.sh v1.0.0-rc.53
bash bin/upgrade-upstream.sh
```

- 确认 `origin` 指向本 Fork、`upstream` 指向 `QuantumNous/new-api`。名称可通过 `ORIGIN_REMOTE` 和 `UPSTREAM_REMOTE` 指定。主线固定为 `midcloud`。旧参数 `--no-push` 仍可用，脚本本身始终不推送。
- 先检查干净工作区和当前分支。选版并取回标签后，将本地主线快进到远端已发布的提交。主线分叉或含未推送提交时停止。
- 未指定版本时，只从官方远端挑选版本号最高的 `vX.Y.Z` 或 `vX.Y.Z-rc.N`，同版本正式版优先。忽略 alpha、模块标签和本地独有标签。只抓取选中的标签，遇到本地同名不同提交时停止核查。
- 已合入时留在主线。存在新版本时创建 `upgrade/<完整标签>` 并合并。分支重名时保留原分支，先检查上次进度。脚本不会重置现有分支。
- 有冲突时运行 `git status`。由 Codex 在当前升级分支继续处理，不能重复运行脚本覆盖现场。无论是否冲突，都要按[验证、合并和清理](../extend-docs/extend-maintenance.md#验证合并和清理)完成测试、更新主线、核验远端及删除临时分支。只运行脚本会停在准备阶段。

脚本维护后执行 `bash -n bin/upgrade-upstream.sh` 和 `bash bin/extend-upgrade-test.sh`。演练使用临时本地仓库，覆盖主线同步、标签选取、重复升级、拒绝脏工作区和未推送提交、隔离合并及冲突保留。预期拒绝和冲突会打印错误，以演练最终退出码判断结果。

## 构建 MidCloud 版本

在仓库根目录用 Git Bash 或 Linux Bash 执行。保留完整历史和官方 `upstream` 远端，构建时需能读取官方标签。两个节点使用同一提交和批次。以下以第 1 批为例。

```bash
bash bin/extend-build.sh version 1
bash bin/extend-build.sh native 1
bash bin/extend-build.sh docker 1
```

- `version` 预览当前提交的程序版本。脚本从官方正式版和 RC 标签中选取已合入的最高版本，忽略本地自建标签和未合入的新版。缺少基线或无法读取上游时停止。按[本地基线](../extend-docs/extend-maintenance.md#本地基线)核对远端。
- 例如 `v1.0.0-rc.53+midcloud.20261220.1.df9012287` 表示基于官方 rc.53、提交日期为北京时间 2026-12-20、第 1 批、提交号为 `df9012287`。批次默认 1，同日再次发行时手动递增。重建同一版时沿用原批次。保留 `+` 分隔符，官方比较器会忽略后面的构建信息。
- `native` 在干净工作区用 Bun 和 Go 生成 `build/new-api-midcloud-20261220.1-df9012287`，默认 Linux amd64。运行程序加 `--version` 可核验。服务环境变量 `VERSION` 会覆盖内置版本，部署前检查是否残留旧值。
- `docker` 使用 Git 2.38+ 的归档功能和原 Dockerfile 构建本地镜像，如 `new-api:midcloud-20261220.1-df9012287`。仅归档中注入 `VERSION`，仓库文件保持不变。上述命令均不打 Git 标签、不推送、不部署。直接使用原始构建命令或上游工作流不会自动附加 MidCloud 标识。
