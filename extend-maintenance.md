# Fork 项目记忆

本约定适用于所有后续新功能、补充需求和修复。目标是升级官方版本时尽量直接合并，减少长期维护和复验成本。

## 分支与版本

本 Fork 只长期保留 `midcloud`，它也是 GitHub 默认分支。功能、修复和版本升级都从 `origin/midcloud` 开始，完成后合回这里。官方基线用 `upstream` 的发行标签标识。无需维护第二条镜像分支。保留完整提交历史，方便核对上游版本、回退和安全删除临时分支。

2026-12-20 整理时，官方 `v1.0.0-rc.53`（`014325359`）经 `848015d65` 合入，`163ca7a52` 解决注册冲突，`dbfedf872` 包含销售扩展和验证记录，`3209ffa6c` 补充交接文档。已删除旧 `main`（`81c1fd20e`）、`feat/model-sale-discounts`（`dbfedf872`）和仅本地的 `upgrade/rc53`（`163ca7a52`）。三者均无独有提交。需要查历史时直接用提交号。

| 场景 | 分支 | 结束条件 |
|---|---|---|
| 日常开发 | `feat/<功能>`、`fix/<问题>`、`chore/<维护项>` | 变更验证通过，远端主线已包含全部提交 |
| 上游升级 | `upgrade/<官方标签>` | 保留标签祖先关系，冲突解决、升级验证通过，远端主线已包含该版本 |
| 未完成或验证失败 | 保留原临时分支 | 记录阻塞原因，修复后复测。不要清理未合入的工作 |

### 识别线上版本

生产候选版按 [MidCloud 构建说明](bin/README.md#构建-midcloud-版本)生成。管理员点开站点版本即可核对本站批次、官方基线、Git 提交和完整版本号。运行版本取自当前响应节点的 `/api/status`，滚动升级时逐节点核对。

沿用官方浏览器端更新检查，管理员页面在线且可见时约每小时检查一次，也可手动刷新。发现更高版本时，可查看[官方发布记录](https://github.com/QuantumNous/new-api/releases)和两个官方标签之间的差异。差异不包含本站定制。提醒只反映当前运行版本和官方发布的差距，不能据此判断 `midcloud` 是否已合并或是否还有本站版本待部署。确认后手动发起升级，合并、发布、部署各自独立。

### 开始开发

在干净工作区逐条执行。以下为 Git Bash 示例，命令失败就停下排查。确认当前分支没有待处理的合并、变基或用户改动。默认只在本地建临时分支，需要协作或跨机器交接时再推同名分支。

```bash
git status -sb
git fetch --no-tags --prune origin
git switch midcloud
git merge --ff-only origin/midcloud
git rev-list --left-right --count midcloud...origin/midcloud
git switch -c feat/daily-reports
```

计数必须为 `0 0` 才能建分支。若有未推送提交，先确认归属，禁止强制覆盖。开发期间上游有更新时，先独立完成主线升级，再将最新 `origin/midcloud` 合入仍在开发的分支，重新验证。

### 手动发起上游升级

给 Codex 的指令示例为「升级到官方最新 rc 或正式版，解决冲突，验证后合入并推送 midcloud，清理临时分支」。指定版本时带完整标签。按[脚本说明](bin/README.md)准备升级。普通 `git fetch` 只更新引用。仓库没有定时合并任务。

1. 核对上次已合入的官方标签、目标标签、发行说明和两侧改动。用 `git diff --name-status <旧标签> origin/midcloud` 盘点 Fork，另查两标签间变动。已包含目标时停止，避免重复合并。
2. 脚本自动合并无冲突部分。冲突时由 Codex 对照共同祖先、当前扩展和上游逐块处理。用 `git diff --name-only --diff-filter=U` 查未解决文件。保留上游安全修复、业务校验和 Fork 接入点，不整文件选一侧。遇到无法从代码判定的业务取舍先问用户。
3. 逐个暂存已解决文件，检查 `git diff --cached --check`，有合并现场时用 `git merge --continue`。放弃未完成的合并可用 `git merge --abort`。语言资源按键核对并执行前端同步。rc.53 的冲突发生在注册逻辑，其他自动合并的计费和路由也需要复验。
4. 确认 `git merge-base --is-ancestor <目标标签> HEAD` 成功，核对 `git diff --name-status <目标标签> HEAD` 与原接入清单。更新受影响的维护记录，然后按下节收尾。

### 验证、合并和清理

用户授权完成并推送时，Codex 负责执行到远端核验和清理。只要求分析、预演或本地修改时按指定范围停止。合入代码不包含打标签、发布镜像、部署或启用功能。

1. 在临时分支提交本次改动。执行 `git fetch --no-tags origin`。若 `git merge-base --is-ancestor origin/midcloud HEAD` 失败，先在临时分支合入最新主线，解决冲突后重新验证。记录验证过的提交号。
2. 按改动范围执行 [AGENTS.md](AGENTS.md) 和[交接检查](extend-handover.md)中的测试。升级至少验证前后端构建、相关回归及受影响的独立模块。涉及数据库或计费时执行对应矩阵，记录版本、命令、结果和缺口。仅改文档和脚本时检查链接、脚本语法和隔离演练。直接推送主线不会触发当前 PR 专用 CI。
3. 保持工作区干净。下例在已验证的临时分支上执行。核对分支名和提交号，确保本地主线没有额外提交。主线只快进到已测提交，远端并发更新导致推送被拒时保留分支，重新同步、合并和验证，禁止强推主线。

```bash
topic=$(git branch --show-current) &&
[[ "$topic" =~ ^(feat|fix|chore|upgrade)/ ]] &&
tested=$(git rev-parse HEAD) &&
git switch midcloud &&
git merge --ff-only "$tested" &&
test "$(git rev-parse HEAD)" = "$tested" &&
git push --no-follow-tags origin refs/heads/midcloud:refs/heads/midcloud &&
git fetch --no-tags origin &&
git merge-base --is-ancestor "$tested" origin/midcloud
```

4. 上面全部成功后，核对 `git worktree list`、开放 PR、`git branch -vv` 和 `git ls-remote --heads origin "refs/heads/$topic"`。只清理本次任务的临时分支。若远端临时分支存在，核对其提交已包含在 `origin/midcloud` 中且无人继续使用。仅在此前提下执行以下带旧值保护的删除，远端已变化时停止。仅本地分支跳过此命令。

```bash
[[ "$topic" =~ ^(feat|fix|chore|upgrade)/ ]] &&
remote_tip=$(git rev-parse "refs/remotes/origin/$topic") &&
git merge-base --is-ancestor "$remote_tip" origin/midcloud &&
git push --no-follow-tags --force-with-lease="refs/heads/$topic:$remote_tip" origin ":refs/heads/$topic"
```

5. 确认远端删除成功或原本不存在，再执行 `git branch -d "$topic"`。若 Git 拒绝，先查原因。最后用 `git status -sb`、`git branch -vv`、`git ls-remote --symref origin HEAD 'refs/heads/*'` 核对。不要用批量删除、`-D`、`push --mirror` 或 `push --tags` 清场。

## Fork 代码约定

- 开始前识别上游版本、Fork 起点及本地改动。首次盘点为 `v1.0.0-rc.52`。升级后以实际合入的版本为准。
- 优先复用已有扩展点。能独立实现的内容放到新增的 `extend-` 文件，保留工具要求的文件后缀。已有侵入式修改先逐块对照，优先还原上游文件，再将功能接回并修复。保护其他本地改动及现有客户数据。
- 必须修改原文件时，只保留清晰的接入点、必要声明、资源和事务边界。在修复记录中说明文件、原因、保留行为及验证。单行为宜的接入无需绕道隐式注册或引入额外框架。
- 不复制整份上游文件，不通过构建替换源码，不为改名迁移持久化数据，不以减少文件数为由损失安全校验、兼容性或测试覆盖。新增测试优先独立，避免复制上游夹具。
- 合并前后用 `git diff --name-status <上游标签> HEAD` 核对原文件差异，检查新增文件、必要接点和关闭扩展后的原行为。回归升级前数据及在途请求。更新修复记录，区分实测结果与待验项。
- 本地开发测试使用 SQLite，线上测试使用独立 PostgreSQL，均不用 Docker。数据库改动另按 AGENTS.md 验证真实 MySQL。新增或变更表必须记录字段、类型、约束、索引和迁移。

销售定价的接入清单、表结构和升级验证见[销售定价维护记录](extend-sales.md)。
