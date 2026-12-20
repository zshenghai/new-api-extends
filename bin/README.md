# 上游版本升级

在 Windows Git Bash 的仓库根目录执行。也可以直接告诉 Codex「升级到官方 v1.0.0-rc.53，完成验证并推送主线」。完整流程见[分支与版本](../extend-maintenance.md#分支与版本)。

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
- 有冲突时运行 `git status`。由 Codex 在当前升级分支继续处理，不能重复运行脚本覆盖现场。无论是否冲突，都要按[验证、合并和清理](../extend-maintenance.md#验证合并和清理)完成测试、更新主线、核验远端及删除临时分支。只运行脚本会停在准备阶段。

脚本维护后执行 `bash -n bin/upgrade-upstream.sh` 和 `bash bin/extend-upgrade-test.sh`。演练使用临时本地仓库，覆盖主线同步、标签选取、重复升级、拒绝脏工作区和未推送提交、隔离合并及冲突保留。预期拒绝和冲突会打印错误，以演练最终退出码判断结果。
