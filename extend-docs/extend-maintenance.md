# New API 扩展维护与验收

## 扩展目录与交付规则

以本仓为长期入口。共同记忆只放稳定约束和索引。遵守适用的 `AGENTS.md` 和强制阅读要求。专题文档统一放在 `extend-docs/`，按任务读相关章节和目录说明。文中未特别标明的文件路径均相对仓库根目录。

| 任务 | 文件落点与按需阅读入口 |
|---|---|
| 需求、使用、交接 | 待办和状态写[路线图](extend-roadmap.md)，已交付功能写[使用手册](extend-guide.md)，开发环境与验收看[本地基线](#本地基线)。同一事实只维护一处，其他位置用链接。 |
| 宿主、管理台、脚本 | 按现有层次放置，如 `model/extend-sale-price.go`、`web/src/features/extend-sale-discounts/`、`bin/extend-build.sh`。按需看[代码约定](#fork-代码约定)、[前端规则](../web/AGENTS.md)、[构建与升级](../bin/README.md)。 |
| 任务插件 | 内置件在 `plugins/tasks/`。自定义件在 `extend-plugin/<key>/`，先看 `extend-plugin/README.md`，再看目标插件说明。公开、派工或对外交付前核对[插件公开与脱敏](#插件公开与脱敏)。实现、修改或评审前读[插件契约](../pluginkit/v1.md)。 |
| 定价、对账、报表 | 触及计费先完整读[计费规则](../.agents/rules/billing.md)。按需看[销售定价](extend-roadmap.md#销售定价与待验事项)或[日报设计](extend-reports.md)。本地导出先读 `extend-tools/cost/README.md`。 |
| 查单、运维、部署 | 先定对象、时段与证据来源。涉及节点或发布时看[部署检查单](extend-deployment.md)。用当次只读证据确认生效状态。 |
| Orca 助手 | [选角色和派活](extend-orca.md)、[选择执行方式](extend-orca.md#选择执行方式)、[任务分级与验证](extend-orca-flow.md)、[GPT 审批](extend-orca.md#gpt-审批)、[额度不足](extend-orca.md#额度不足或调用失败)。 |

**命名与边界**

新增独立扩展用 `extend-<主题>`，主题用小写英文和短横线。测试跟随所属功能，保留 `_test.go`、`.test.tsx` 等约定。插件子目录沿用注册 key 和固定入口 `plugin.js`。优先配置和已有扩展点。既有源码、接口和路径不因整理改名。独立服务与素材工具留在各自项目。

**交付与权限**

规划或复核只交付所求结果，不顺带改源码、改名或迁移。开发前核对分支和未提交工作，按范围本地实现、测试或导出。提交、合并、推送分别依用户授权。生产只读，变更与实单由用户执行。收尾分清已验证、待验和回退条件。

**文件与临时输出**

- 新增专题沿用 `extend-docs/extend-<主题>.md`。独立工具用 `extend-tools/<用途>/`，使用说明放所在目录的 `README.md`。插件规范见 `extend-plugin/README.md`。
- 五个中转 Bot 及其执行会话按[Orca 临时文件](#orca-临时文件)处理。其他任务沿用项目根目录 `.local-tests/<用途>/<任务>/`。不覆盖原件，不散放到桌面、项目根目录或源码旁。
- `.private-planning/` 仅供私有资料使用。它与 `.local-tests/` 均由 Git 和 Docker 忽略。审核期的 `extend-plugin/` 和 `extend-tools/` 也保持隔离。凭据、真实账本、客户明细、生产配置和代号对照表不入库，不写入 Bot 记忆。候选源码和合成示例脱敏、复测并经审核后再按授权纳入 Git。

### Orca 临时文件

1. **按会话隔离。** 一次性脚本、SQL、脱敏样本、日志、截图、账单草稿及可定向输出的测试中间产物，优先使用当前工具进程的 `ORCA_CHAT_SCRATCH_DIR`。在 PowerShell 读 `$env:ORCA_CHAT_SCRATCH_DIR`。先确认是 Orca 分给本聊天的可写目录，再按任务建唯一子目录，按需分层。禁止根据会话 ID 猜路径、借用他人目录或全局改写 `TEMP`、`TMP`。需要指定输出时仅对本次命令生效。禁止落盘凭据和无关明细。
2. **留存分开。** 正式客户账单默认写入主项目 `.local-tests/cost/customer-bills/`。用户明确要求留存的其他成果放指定目录，未指定时用主项目 `.local-tests/retained/<任务>/`。不要放在临时工作树里。若事后要求留存，先复制到不重名的位置、核验内容并回报路径，再提示可删聊天。正式源码、插件、项目文档、既有资产、用户原件、工作树及未提交改动均不属于会话临时文件。
3. **例外须说明。** 目录缺失、不可写或工具要求项目内路径时，先考虑内存处理。确需落盘且已有权限时，在主项目 `.local-tests/orca-temp/<唯一编号>/` 独立存放。用不含业务信息的编号，随目录记录所属聊天或派工 ID 和本次相对文件清单。工具固定位置的输出也须报告实际路径。标明“不会随聊天自动删除”。不能确认归属、无权写入或不满足数据隔离要求时停止相关写入。
4. **派工与收尾。** 首次派工和续派都写明执行者使用自己的会话目录，回传本次相对路径、例外文件和留存结果。终端或只读任务按实际权限处理，不为清理另开会话。收尾时按[会话收尾与验收](extend-orca.md#会话收尾与验收)列清单。关联会话及例外文件须经用户确认后才处理。处理前核实真实路径、归属、占用及复用状态，跳过在用、共享、链接、越界或归属不明的项。禁止整目录清空 `.local-tests`、按时间或后缀扫删、回溯删除历史文件。

## 插件公开与脱敏

适用于拟进入公开主仓的自定义插件、委派任务和对外材料。先核对披露范围，再准备内容。规则缺失或当前分支尚未同步时，回主目录核对。无法确认时暂停相关交付。

- 仅使用模型官网或原厂公开文档可核实的模型名、公开 ID、参数、协议和计量单位。示例用合成数据与占位符。不得披露或暗示供应商名称、代号、地址、专属别名、渠道或客户关系、凭据、价格（含官方标价）、折扣或利润。涉及私下查价或核算，须由用户明确要求，结果仅私下提供，禁止写入插件、公共资料和记忆。历史问题只报告脱敏定位、影响与待用户处理项，不自行改动。
- 公开候选以模型或协议命名，与本机原版分开。核对项目主目录和当前工作树，忽略目录缺失时仍要查原版。地址由渠道配置，商业定价和私有映射留在受控配置中。保留计量语义、单位与“单价”标签。发现旧注册 key、路由、映射、计量或回滚依赖时先停下报告，不批量改名、删字段、改绑定或覆盖原版。
- 首次暂存或提交前，逐项检查路径、源码、元数据、注释、说明、测试与夹具、旧版、差异、校验清单、分支和提交说明。逐文件列出公开依据与脱敏结果。仅对获明确授权、脱敏并通过离线回归的文件逐项暂存，复查暂存差异及拟推送的全部提交。来源不明、有残留或可能破坏兼容时停止。禁止强制添加、整体解除忽略或先提交后清理。

## 分支与版本

本 Fork 只长期保留 `midcloud`，它也是 GitHub 默认分支。功能、修复和版本升级都从 `origin/midcloud` 开始，完成后合回这里。官方基线用 `upstream` 的发行标签标识。无需维护第二条镜像分支。保留完整提交历史，方便核对上游版本、回退和安全删除临时分支。

以当前 `origin/midcloud` 和已合入的官方标签为准。历史合并与已删除的临时分支可从 Git 提交记录追溯。

| 场景 | 分支 | 结束条件 |
|---|---|---|
| 日常开发 | `feat/<功能>`、`fix/<问题>`、`chore/<维护项>` | 变更验证通过，远端主线已包含全部提交 |
| 上游升级 | `upgrade/<官方标签>` | 保留标签祖先关系，冲突解决、升级验证通过，远端主线已包含该版本 |
| 未完成或验证失败 | 保留原临时分支 | 记录阻塞原因，修复后复测。不要清理未合入的工作 |

### 识别线上版本

生产候选版按 [MidCloud 构建说明](../bin/README.md#构建-midcloud-版本)生成。管理员点开站点版本即可核对本站批次、官方基线、Git 提交和完整版本号。运行版本取自当前响应节点的 `/api/status`，滚动升级时逐节点核对。

沿用官方浏览器端更新检查，管理员页面在线且可见时约每小时检查一次，也可手动刷新。发现更高版本时，可查看[官方发布记录](https://github.com/QuantumNous/new-api/releases)和两个官方标签之间的差异。差异不包含本站定制。提醒只反映当前运行版本和官方发布的差距，不能据此判断 `midcloud` 是否已合并或是否还有本站版本待部署。确认后手动发起升级，合并、发布、部署各自独立。

### 开始开发

开始前检查本地改动，再逐条执行。以下为 Git Bash 示例，命令失败就停下排查。确认当前分支没有待处理的合并、变基或用户改动。默认只在本地建临时分支，需要协作时再推同名分支。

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

给 Codex 的指令示例为「升级到官方最新 rc 或正式版，解决冲突，验证后合入并推送 midcloud，清理临时分支」。指定版本时带完整标签。按[脚本说明](../bin/README.md)准备升级。普通 `git fetch` 只更新引用。仓库没有定时合并任务。

1. 核对上次已合入的官方标签、目标标签、发行说明和两侧改动。用 `git diff --name-status <旧标签> origin/midcloud` 盘点 Fork，另查两标签间变动。已包含目标时停止，避免重复合并。
2. 脚本自动合并无冲突部分。冲突时由 Codex 对照共同祖先、当前扩展和上游逐块处理。用 `git diff --name-only --diff-filter=U` 查未解决文件。保留上游安全修复、业务校验和 Fork 接入点，不整文件选一侧。遇到无法从代码判定的业务取舍先问用户。
3. 逐个暂存已解决文件，检查 `git diff --cached --check`，有合并现场时用 `git merge --continue`。放弃未完成的合并可用 `git merge --abort`。语言资源按键核对并执行前端同步。自动合并的计费和路由也需要复验。
4. 确认 `git merge-base --is-ancestor <目标标签> HEAD` 成功，核对 `git diff --name-status <目标标签> HEAD` 与原接入清单。更新受影响的维护记录，然后按下节收尾。

### 管理台路由保护验收

新增、改名、迁移或删除管理台页面路由，调整宿主保留路径或插件保留键，以及每次上游升级时，均须执行以下检查。仅改前端路由也适用。

1. 核对实际 URL 的首段（包括 `web/src/routes/_authenticated/` 下的页面），确保 [宿主保留路径](../pkg/jsplugin/host.go) 的 `reservedRouteNamespaces` 覆盖该入口，[插件保留键](../pluginkit/host.go) 的 `newAPIReservedKeys` 同步包含不带前导斜杠的名称并保持排序。改名或删除时先核对旧路径、重定向及共用前缀，仍在使用的入口必须保留保护。
2. 在包含前端源码的仓库根目录，按[本地基线](#本地基线)隔离环境后运行两项测试。记录命令和两个测试各自的结果。任一失败、跳过或未执行均不得通过验收或合并发布。

```powershell
go test ./pkg/jsplugin ./router -run '^(TestReservedRouteNamespacesCoverConsolePages|TestNewAPIReservedKeysMatchHostRoutes)$' -count=1 -v
```

### 验证、合并和清理

用户授权完成并推送时，Codex 负责执行到远端核验和清理。只要求分析、预演或本地修改时按指定范围停止。合入代码不包含打标签、发布镜像、部署或启用功能。

1. 在临时分支提交本次改动。执行 `git fetch --no-tags origin`。若 `git merge-base --is-ancestor origin/midcloud HEAD` 失败，先在临时分支合入最新主线，解决冲突后重新验证。记录验证过的提交号。
2. 按改动范围执行 [AGENTS.md](../AGENTS.md) 和[本地基线](#本地基线)中的测试。管理台路由、插件保留项变更及上游升级须完成[管理台路由保护验收](#管理台路由保护验收)。升级至少验证前后端构建、相关回归及受影响的独立模块。涉及数据库或计费时执行对应矩阵，记录版本、命令、结果和缺口。仅改文档和脚本时检查链接、脚本语法和隔离演练。推送主线前检查适用的 CI 触发条件，不能将 PR 专用检查视为已执行。
3. 核对未提交改动。下例在已验证的临时分支上执行。核对分支名和提交号，确保本地主线没有额外提交。主线只快进到已测提交，远端并发更新导致推送被拒时保留分支，重新同步、合并和验证，禁止强推主线。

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

- 开始前识别已合入的上游版本、Fork 起点和本地改动。
- 优先复用已有扩展点。能独立实现的内容放到新增的 `extend-` 文件，保留工具要求的文件后缀。已有侵入式修改先逐块对照，优先还原上游文件，再将功能接回并修复。保护其他本地改动及现有客户数据。
- 必须修改原文件时，只保留清晰的接入点、必要声明、资源和事务边界。在修复记录中说明文件、原因、保留行为及验证。单行为宜的接入无需绕道隐式注册或引入额外框架。
- 不复制整份上游文件，不通过构建替换源码，不为改名迁移持久化数据，不以减少文件数为由损失安全校验、兼容性或测试覆盖。新增测试优先独立，避免复制上游夹具。
- 合并前后用 `git diff --name-status <上游标签> HEAD` 核对原文件差异，检查新增文件、必要接点和关闭扩展后的原行为。回归升级前数据及在途请求。更新修复记录，区分实测结果与待验项。
- 本地快速验证用 SQLite。数据库改动按 AGENTS.md 在隔离的 SQLite、MySQL 和 PostgreSQL 上实测，不能连接生产库。新增或变更表必须记录字段、类型、约束、索引和迁移。

销售定价的接入清单、表结构和升级验证见[销售定价与待验事项](extend-roadmap.md#销售定价与待验事项)。

### 火山视频接入复核

升级时核对 `setting/system_setting/extend-ark.go` 的 `ark_video.{resolve,url,secret,task_header}` 注册、Root 选项过滤与节点重载。确认豆包内置件和同名安装件仍使用 `createTask`、`requestBody.vendorBody.content`、成功回包 `id` 及平台 ID 渲染。保留任务适配器校验阶段的逐次映射、非 2xx 消息还原、控制器本地错误短路和持久化结算后写头。复核请求头覆盖后清理、浏览器预检及原有 CORS 可读头。独立运行 `go test ./controller ./router -run TestArkVideo -count=1`，前端运行 `bun run test src/features/system-settings/integrations/__tests__/extend-ark-video.test.tsx`。

仅开放内部解析路径给 New API 主机，按服务端实际观察到的容器出口地址设置来源白名单，不信任客户转发头。同机迁移先验证专用容器网络或宿主私网地址再撤旧来源，容器的回环指向自身。先验证关停状态、无素材创建与原 Token 回查，再单开任务头，最后验证跨库重试和解析失败退款后启用素材转换。各节点同步完成前避免混用新旧配置。详见[火山视频](extend-guide.md#火山视频)。

## 本地基线

在仓库根目录运行 `git status -sb` 和 `git log -1 --oneline`。确认 `origin` 指向本 Fork，`upstream` 指向官方仓库。用 `git merge-base --is-ancestor <官方标签> HEAD` 核对目标版本是否已经合入。退出码为 0 代表该提交已包含在本地历史中。历史验收结果只适用于当时的代码和环境。

此前验证使用 Go 1.26.12、Bun 1.4.4。升级后以 [go.mod](../go.mod) 和 [web/package.json](../web/package.json) 为准。先构建前端，根程序需要嵌入 `web/dist`。在无生产连接配置的独立终端中逐条执行，任一步失败先排查。

```powershell
Set-Location web
bun install --frozen-lockfile
bun run typecheck
bun run build
Set-Location ..
go build .
go test ./model ./router ./controller ./relay ./service -run 'Sale|ClickHouse|RegistrationEmail|SubscriptionSettle|SubscriptionDelta|WaiveEmptyStream|RefundTaskQuota|RecalculateTaskQuota' -count=1 -timeout 180s
```

用 [SQLite 启动脚本](../bin/extend-test-sqlite-run.ps1) 在本机检查界面。脚本复用临时目录中的数据库和已有前端产物。修改界面后先重新构建。销售测试的 `TEST_SALES_MODEL_DISPOSABLE_DSN` 和 `TEST_SALES_DISPOSABLE_DSN` 只能指向各自全新的可丢弃测试库，默认留空使用 SQLite。真实数据库验证要求见 [AGENTS.md](../AGENTS.md)。

自定义插件按本地 `extend-plugin/README.md` 核对文件校验和及离线回归。报表脚本按 `extend-tools/cost/README.md` 使用合成数据核对。以上为本地审核材料，不随常规 Git 推送。缺少原始样本时将历史复验标为待验。生产部署前另按[升级检查单](extend-deployment.md)逐项核实。
