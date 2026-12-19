# 换机交接

## 从哪里接手

2026-12-20 交接基线为 `midcloud` 的 `dbfedf872`。该提交已包含官方 `v1.0.0-rc.53`（`014325359`）及销售定价分支的全部改动。后续开发从远端最新 `midcloud` 开始，保留后续提交。无需再合并 `upgrade/rc53`，也不要用较旧的 `main` 覆盖当前分支。

| 要做的事 | 先读 |
|---|---|
| 维护 Fork、合并上游 | [维护约定](extend-maintenance.md)、[升级脚本说明](bin/README.md) |
| 检查已实现的销售定价、迁移或回归 | [销售定价维护记录](extend-sales.md) |
| 继续开发 | [12 项需求和顺序](extend-roadmap.md)、[日报口径与验收](extend-reports.md) |
| 评估上线 | [双实例滚动更新和已知风险](extend-deployment.md) |

## 新电脑首次准备

先配置个人 GitHub 访问权限。以下命令用于全新克隆。已有仓库先检查工作区和远端，已有 `upstream` 时跳过添加。

```powershell
git clone --branch midcloud git@github.com:zshenghai/new-api-extends.git
Set-Location new-api-extends
git remote add upstream https://github.com/QuantumNous/new-api.git
git fetch upstream tag v1.0.0-rc.53
git status -sb
git log -1 --oneline
git merge-base --is-ancestor dbfedf872 HEAD
```

最后一条退出码为 0 表示包含交接基线。官方标签及个人远端配置不会随分支推送自动复制。升级脚本默认会推送，使用 `--no-push` 时仍会执行本地合并。只读预演可在抓取目标标签后使用 `git merge-tree --write-tree --name-only midcloud <目标标签>`。

基线使用 Go 1.26.12、Bun 1.4.4。升级后以 [go.mod](go.mod) 和 [web/package.json](web/package.json) 为准。先构建前端，根程序需要嵌入 `web/dist`。在无生产连接配置的独立终端中逐条执行，任一步失败先排查。

```powershell
Set-Location web
bun install --frozen-lockfile
bun run typecheck
bun run build
Set-Location ..
go build .
go test ./model ./router ./controller ./relay ./service -run 'Sale|ClickHouse|RegistrationEmail|SubscriptionSettle|SubscriptionDelta|WaiveEmptyStream|RefundTaskQuota|RecalculateTaskQuota' -count=1 -timeout 180s
```

用 [SQLite 启动脚本](bin/extend-test-sqlite-run.ps1) 在本机检查界面。脚本复用临时目录中的数据库和已有前端产物。修改界面后先重新构建。销售测试的 `TEST_SALES_MODEL_DISPOSABLE_DSN` 和 `TEST_SALES_DISPOSABLE_DSN` 只能指向各自全新的可丢弃测试库，默认留空使用 SQLite。真实数据库验证要求见 [AGENTS.md](AGENTS.md)。

## 下一步

销售定价和新 Key 默认路由已经合入。上次核查时生产仍运行官方 rc.52，销售扩展尚未上线。先做日报的消费、退款、任务计数和用户隔离，再接采购成本与毛利。新功能建议从最新 `midcloud` 单独建分支。计费相关工作开始前完整阅读 [计费规则](.agents/rules/billing.md)，前端工作另读 [前端约定](web/AGENTS.md)。

## 需要另行保管的资料

以下材料不随 Git 克隆。没有原始资料时用合成数据开发，并把依赖真实样本的验收标为待验。真实资料仅通过受控的加密渠道交接。

| 原位置 | 用途和迁移注意事项 |
|---|---|
| 仓库根目录 `.private-planning/` | 需求列表、完整分析报告、销售实施方案、验收及扩展化记录、迁移预览。根目录忽略规则已纳入版本控制。不要强制暂存，也无需复制 Office 临时文件。 |
| 原机独立目录 `new-api-test/` | 日报原型和验收样本。按[原型依赖](extend-reports.md#离线原型与复核)保持相对路径。含多用户信息的预览不可公开。 |
| Windows 临时目录 | `sale-native-upgrade.py`、`sale-server-upgrade.py`、`sale-recheck-matrix.py`、`build-sale-preview.py`。迁移前检查硬编码路径、测试凭据、目标库及清理逻辑。 |
| 原机 WSL 的 `~/rc53-sim-dbfedf872/` | `sim.py` 验证批量写入完成后停机，`immediate.py` 复现立即停机风险。需重新准备隔离数据库、缓存、日志库和两版程序。 |

不要把服务器登录资料、私钥、连接串、客户明细或生产环境文件写入 Git。个人 Codex 配置和全局技能由新机自行配置。仓库内的项目约定和项目技能随 Git 提供。
