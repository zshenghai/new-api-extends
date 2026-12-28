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

## 联合发布 Linux amd64 与 Docker 镜像

在 [MidCloud Linux amd64 and Docker release](../.github/workflows/extend-linux-release.yml) 通过专用 Git 标签自动发布，保留手动入口。公开仓库的 Release、镜像和构建产物均按公开材料审查，先完成[脱敏检查](../extend-docs/extend-maintenance.md#插件公开与脱敏)。原有多平台、Docker、Electron 工作流另有标签触发器。不要批量推标签或使用个人 GitHub 令牌替换工作流内置令牌。

### 首次配置

1. Docker Hub → Account settings → Personal access tokens，创建专用、有期限的 Read & Write 令牌。使用仅能写入目标仓库的账号，勿授予 Delete。Docker Hub 标签保护可选。工作流会在推送前检查版本是否已占用。未启用保护时，请避免其他发布者同时写入同一标签。
2. GitHub Fork → Settings → Environments → New environment，创建 `midcloud-docker`。Deployment branches and tags 选择 Selected branches and tags，保留 **Branch** `midcloud`，另加 **Tag** `midcloud-*`，建议启用审核。标签规则只匹配名称，不能保证标签来自可信分支。请用 GitHub 标签规则集限制 `midcloud-*` 的创建、更新和删除权限，仅允许可信发布者创建。能推标签的人可以选择运行哪个提交中的工作流。环境审批仍须由有权限的审核者完成。若标签规则集也限制内置令牌创建标签，请在手动发布前核实权限，避免镜像已推送但 Release 无法创建。用 Add environment secret 添加 `DOCKERHUB_USERNAME`（登录名）和 `DOCKERHUB_TOKEN`（上述令牌）。旧工作流引用同名变量，避免把这两个值设为仓库级或组织级密钥。不要把令牌写入命令、源码、手动输入或日志。
3. 构建任务仅需读取代码。Docker 任务只在推送步骤注入上述值，固定目标见工作流 `IMAGE`。发布任务仅用内置 `GITHUB_TOKEN` 写 Release，仓库策略需允许该任务的 `contents: write`。

### 触发与核验

验收通过并合入 `midcloud` 后，助手先向主人说明拟发布的源码提交并询问是否发布。提交、合并和推送分支的授权不含发布。确认前只能预览，不能推标签或手动触发。主人明确同意本次发布后，助手用同一完整 SHA 执行第二条命令。

```bash
bash bin/extend-release-tag.sh '<已验收的完整源码 SHA>'
bash bin/extend-release-tag.sh '<已验收的完整源码 SHA>' --push
```

脚本按提交的北京时间日期，取远端当日最大批次加一，跳过 Docker Hub 已占用的候选版本。仅向指定 Fork 推送一个轻量标签 `midcloud-YYYYMMDD.BATCH-SHA9`，不改本地标签。推送失败或并发冲突时先核对远端和运行记录，勿自动再推。标签已创建但运行失败时，按下方失败处理规则核实能否重试。禁止移动、删除或重推旧标签。

**旧提交限制**。GitHub 使用被标记提交中的工作流。缺少本脚本或工作流与当前主线不同的旧提交只能从主线手动发布，直接打标签可能触发旧镜像的 `latest` 或多平台发布。标签入口仅接受新建标签并核对日期、批次、短 SHA、主线归属和远端指向。普通分支推送不发版。

**手动入口**。在 Actions 选上述工作流 → Run workflow，分支选 `midcloud`，`source` 填已审查且已合入主线的完整 40 位小写提交号，`batch` 填未占用的正整数批次。也可在 Bash 替换以下占位符后执行。

```bash
gh workflow run extend-linux-release.yml --repo '<GitHub组织或账号>/<仓库>' --ref midcloud -f source='<源码提交号>' -f batch='<批次>'
```

两种构建均使用该源码及批次，分别嵌入前端，校验程序版本后仅推送版本镜像。远端摘要核对成功后，标签入口复用已推标签创建 Release，手动入口创建对应标签及 Release，仅附程序与 SHA-256 文件。不会更新 `latest`。核对三个任务均成功、标签指向、Release 说明中的镜像摘要与 Hub 一致，再按[部署检查单](../extend-docs/extend-deployment.md)下载和更新。

若推送前失败，修正后重跑并确认版本仍空闲。若只有 Release 任务失败，在一天内检查 Git 标签、草稿及资产，确认无草稿或已发布资产、标签状态符合入口预期（标签入口仍指向原提交，手动入口尚无标签）且镜像摘要未变，再选 Re-run failed jobs，仅重跑发布任务。若镜像已推但摘要核验失败、出现残留标签或草稿、产物过期，保留现场并核查，经主人再次确认后另选新批次完整发布。不要覆盖原版本。
