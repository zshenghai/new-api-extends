# 销售定价扩展维护与验证

## 2026-12-18 升级至 v1.0.0-rc.53

上游 `014325359` 经 midcloud 合入 `163ca7a52`，保留原分支至 `8e9bf00b0` 的全部提交。唯一冲突在 `controller/user.go` 的 Register。沿用上游 verifiedEmail 与一次性验证码消费，删除旧的邮箱重复赋值，保留创建用户前读取销售开关及赠送令牌固定默认路由。合并前后相对各自上游标签的 82 个差异文件清单相同。

- 注册验证参考 OWASP ASVS 5.0.0 V6、Authentication 和 Session Management 指南。注册邮箱查询失败、发送失败、验证码重放及销售模式赠送 Key 路由测试通过。未独立审计全站认证或验证多节点重放。
- Go 定向回归覆盖销售历史、重试、空流免扣、订阅封顶、任务结算和退款。根模块构建及三个子模块各自 GOWORK=off go build ./... 通过。前端冻结锁文件安装、类型检查、生产构建及四个功能目录的 437 项测试通过。
- 本机临时夹具 `python sale-native-upgrade.py <rc52> <merged>` 验证 SQLite 3.50.4。`python sale-server-upgrade.py <rc52> <merged>` 和 `python sale-recheck-matrix.py` 验证 PostgreSQL 16.16、MySQL 8.0.46，两条命令追加 `--compat` 验证 PostgreSQL 9.6.24、MySQL 5.7.28。均通过新建库和从官方 rc.52 带数据升级、两次启动、索引约束、旧令牌及任务保留检查。服务器库另验独立日志库及销售规则、路由与重试。未使用生产数据或实测跨版本在途任务最终扣费。

## rc.52 历史基线

2026-12-16。上游 `v1.0.0-rc.52`，Fork 起点 `9d870415a`，扩展整理前 `013c8a52e`。后续新增功能遵循[项目维护约定](extend-maintenance.md)。

## 操作和升级

- 启用前，普通管理员或超级管理员在模型编辑的销售折扣页维护组价，再到用户管理的客户特价页维护例外。`default` 的组价固定为 1，历史 default 组折扣不参与新报价。直接保存折扣即可。启用后可在“实际生效价格历史”查看期初价格和后续实际倍率变化。已有有效规则的模型及之前手动登记的期初核价记录仍纳入期初计算，未登记且无规则的模型不批量生成期初价。
- 在规则版本列表点“撤销预约调价”，确认版本号。请求发送 `action=clear` 和 `cancel_id`，另带最新 `expected_version` 与唯一 `operation_id`。仅同一对象、同一模型的未来版本可撤销。撤销后原预约秒仍被占用，另选生效秒重新预约。普通清除当前折扣不撤销未来预约。
- 全站策略切换预览统计当前管理员能查看的客户数和涨跌条数。策略生效范围是全站，预览受权限和查询时刻限制。启停和策略写入均需二次验证。验证器采用服务器当前 30 秒时间步，绑定与验证共用一次性消费记录，重复提交或跨时间步需使用新码。所有节点应同步时间和认证密钥。
- 先迁移主库并升级全部网关和历史处理实例，核准每位现有客户的组、模型、价格、原路由与 default 可达性，再开始写入扩展标记并启用。不能让旧销售实验版本和新节点混读带标记的规则。回退先停用，等待在途请求与快照任务完成，保留销售表。关闭不会自动恢复外部的客户改组或渠道变更。
- 上线前确认 `default` 组级旧规则没有被当作合同价格使用。新 Key 固定路由，旧 Key 普通编辑保留已有路由和未提交的受限字段。停用时回到上游 Key 更新语义。

## 合并时核对的接入点

最初修改的 55 个上游文件已完整还原 11 个。另新增 2 个认证接点和 AGENTS.md 的项目记忆入口。以 `git diff --diff-filter=M --stat v1.0.0-rc.52 HEAD` 核对 47 个文件，合计新增 793 行、删除 144 行，其中七语言资源新增 392 行、删除 21 行。避免将旧版整个文件替换到新版。

| 文件（前端路径相对 web/src/features） | 保留原因与回归重点 |
|---|---|
| AGENTS.md | 让新工作树自动发现 Fork 维护约定 |
| main.go、model/main.go、router/api-router.go | 主库迁移、运行库绑定、历史处理启动和路由注册。非迁移节点必须等表就绪 |
| controller/token.go、controller/user.go | 服务端强制新 Key 和注册赠送 Key 使用默认路由，绑定更新字段、传递改组操作者 |
| model/user.go、model/subscription.go | 注册、改组、订阅升降级和离场事件与用户写入同事务，保留并发锁 |
| controller/pricing.go | 原可见性过滤完成后附加个人报价，保持共享缓存隔离 |
| controller/secure_verification.go、service/security_verification.go、model/twofa.go、model/twofa_enrollment.go | 登记高影响操作，校验角色、证明上下文和单次使用。认证变更覆盖全站 |
| relay/common/relay_info.go、model/task.go、controller/relay.go | 请求定价快照及跨进程任务持久化 |
| relay/helper/price.go、relay/request_billing.go、relay/relay_task.go、relay/mjproxy_handler.go | 原模型确定后在首次扣费或提交前冻结，涵盖普通、按次、任务和动作模型 |
| service/log_info_generate.go、service/quota.go、service/task_billing.go、service/task_polling.go、service/violation_fee.go | 管理日志、实时预扣、任务差额与失败退款。无快照仍使用上游公式，违规费沿用旧组价 |
| auth/secure-verification/types.ts、usage-logs/lib/format.ts | 强类型证明和审计展示 |
| keys/types.ts、keys/components/api-keys-mutate-drawer.tsx | 路由状态、模型列表、隐藏组选择、批量请求 |
| models/components/drawers/model-mutate-drawer.tsx、models/components/models-primary-buttons.tsx、users/components/data-table-row-actions.tsx | 在原入口挂入销售设置和客户操作，复用原权限和布局 |
| pricing/index.tsx、pricing/types.ts、pricing/hooks/use-pricing-data.ts、pricing/lib/model-helpers.ts | 选择个人视图、类型声明、报价状态与摘要倍率，隔离其他目录调用 |
| pricing/components/{model-card,model-price-cell,model-details,dynamic-pricing-breakdown}.tsx | 个人价、未定价提示、固定价、动态价和各路线详情使用同一销售倍率 |
| web/src/i18n/locales/{en,zh,zh-TW,fr,ja,ru,vi}.json | 七语言平铺键和同步工具排序 |

已还原的注册表包括 `controller/audit.go`、`service/access_token_scope.go` 和 `middleware/access_token_routes.go`。扩展文件在各自包初始化时登记新增键，碰到同名键即终止启动，升级时须检查冲突。其余已还原文件为 `model/token.go`、`web/src/lib/api.ts`、`pricing/api.ts`、`pricing/lib/price.ts` 与四个上游测试文件。新测试保留框架要求的后缀。

## `fork_sale_prices` 逐字段设计（已实现）

库为应用主库。每行是一条不可变的定价事实，或一条可更新的控制／进度记录。下表为本方案的实际物理字段。类型列按 **SQLite / PostgreSQL** 排列。除主键由数据库生成外，所有必填列均由写入方显式提供，无数据库默认值。可空列缺省为 SQL NULL。文本长度按字符校验，倍率和时间均以有符号 64 位整数存储。

| 字段 | SQLite / PostgreSQL | 可空、默认 | 字段含义及约束 |
|---|---|---|---|
| `id` | INTEGER / BIGINT | 否，自动生成 | 主键。SQLite 使用 INTEGER PRIMARY KEY，PG 由 GORM 方言生成主键序列。作为已保存规则的版本标识，业务时序另看生效时间。 |
| `record_kind` | TEXT / VARCHAR(16) | 否，无默认 | 见下表枚举。决定该行必填和禁填字段。 |
| `record_key` | CHAR(64) / CHAR(64) | 否，无默认 | 小写十六进制 SHA-256。按记录种类和稳定业务键生成，唯一。组成值按 JSON 数组编码，命中后复核原字段。 |
| `scope_key` | CHAR(64) / CHAR(64) | 是，NULL | 用户、组、归组或历史范围的 SHA-256 摘要，配合类型和模型定位，命中后核对大小写。 |
| `model_key` | CHAR(64) / CHAR(64) | 是，NULL | 精确请求模型名的摘要，组规则和个人规则必填。 |
| `command_hash` | CHAR(64) / CHAR(64) | 是，NULL | 操作者与命令的摘要，校验相同操作号重试。 |
| `operation_id` | TEXT / VARCHAR(64) | 是，NULL | 管理写命令的一次性操作号。归组及初始化也使用稳定操作号。同号同载荷返回原结果，不同载荷拒绝。 |
| `user_id` | INTEGER / BIGINT | 是，NULL | 客户规则、归组和实价历史填写正数 `users.id`。全站或组规则留空。 |
| `group_name` | TEXT / VARCHAR(64) | 是，NULL | 组规则的目标组。归组事件的变更后组。填写时非空，匹配宿主组名。 |
| `previous_group` | TEXT / VARCHAR(64) | 是，NULL | 归组事件的变更前组。首次登记归属时为空。 |
| `origin_model_name` | TEXT / VARCHAR(255) | 是，NULL | 规则或实价历史所对应的请求模型名，填写时非空。精确匹配。 |
| `action` | TEXT / VARCHAR(16) | 是，NULL | 规则用 set／clear，启停用 enable／disable。 |
| `policy` | TEXT / VARCHAR(16) | 是，NULL | 策略事件用 min_ratio／customer_first。启用前显式初始化 min_ratio。 |
| `ratio_scaled` | INTEGER / BIGINT | 是，NULL | 规则 set 的倍率或实价历史的新倍率。范围 1 至 1000000000000。0.68 存 680000000000。clear 必须留空。 |
| `old_ratio_scaled` | INTEGER / BIGINT | 是，NULL | 实际调价前倍率，同一精度与范围。期初留空。 |
| `effective_at` | INTEGER / BIGINT | 是，NULL | 所有业务事实必填，UTC Unix 秒。预约取约定生效时间，历史取实际生效边界。控制行留空。 |
| `ends_at` | INTEGER / BIGINT | 是，NULL | 仅规则 set 可设到期时间，严格大于 effective_at。有效区间左闭右开。 |
| `created_at` | INTEGER / BIGINT | 否，无默认 | 行登记时刻，服务端 UTC Unix 秒。用于区分自动补记与事先生效。 |
| `operator_id` | INTEGER / BIGINT | 是，NULL | 人工操作填真实操作者 ID。系统触发可空，以来源标识追溯。 |
| `source_id` | INTEGER / BIGINT | 是，NULL | 实价历史引用触发变更的本表事实 ID，期初可引用切换启用事件。 |
| `matched_rule_id` | INTEGER / BIGINT | 是，NULL | 实价历史所采用的客户或分组规则版本，逻辑关联本表 id。采用原价倍率 1 且无匹配规则时留空。 |
| `policy_id` | INTEGER / BIGINT | 是，NULL | 实价历史对应的全站策略版本，逻辑关联 policy 行。用于复核当时的选价依据。 |
| `boundary` | TEXT / VARCHAR(16) | 是，NULL | 实价历史区分 opening（期初）、start（生效）、end（到期）。 |
| `state_version` | INTEGER / BIGINT | 是，NULL | 写控制及进度行的乐观并发版本，初始显式写 0，每次提交加 1。 |
| `cursor_data` | TEXT / TEXT | 是，NULL | 仅进度行使用的 JSON 文本。保存 through（已处理秒）、second（当前处理秒）、user_id（批次末客户）。首次运行为空。经宿主 JSON 包装编解码。 |

**扩展标记（2026-12-16）。** 物理结构不变。规则行中 boundary 为空才参与选价。个人规则 clear 加 opening 表示明确核准的期初模型，业务键由 baseline、客户和模型生成。组或个人规则 clear 加 end 表示撤销 source_id 指向的未来版本，按 cancel 和目标 ID 去重。二者均不清除现价。membership 加 end 表示退出。历史 source_kind 为查询派生字段。写入这些标记前须先升级全部读写节点，早期销售测试版本不能解释标记。

**记录形态与约束。** 以 model/extend-sale-price.go 的结构标签和服务端校验为准。MySQL 5.7 不执行 CHECK，仍须依靠应用校验和唯一索引。

| record_kind | 每行代表什么。专用字段 | record_key 的业务组成（均含种类） |
|---|---|---|
| user_rule / group_rule | 一条规则版本。分别必须有 user_id 或 group_name，二者互斥。必有模型、action、生效时间、操作人、操作号。set 带倍率，clear 不带倍率和截止。 | 客户 ID 或组名＋模型＋生效秒，同对象同模型同秒冲突。 |
| policy / activation | 一次全站策略或启停变更。分别有 policy 或 action。必有生效时间及操作号，人工变更另须操作人。迁移初始化使用稳定操作号，操作人留空。 | 生效秒。每种全站事件同秒仅一条。 |
| membership | 某客户首次归组或发生改组，必有客户、变更后组、生效时间。人工改组记操作人。与原用户改组同事务写入。 | 客户 ID＋稳定来源操作标识（人工操作号或自动改组事件标识，写入 operation_id）。同一客户同秒多次改组可区分。 |
| price_change | 某客户某模型的期初或一次有效调价，必有客户、模型、新倍率、来源 ID、策略版本、边界、生效时间，并保存命中规则版本（如有）。非期初须有旧倍率且新旧不同。 | 来源 ID＋边界＋客户 ID＋请求模型。 |
| write_control / history_cursor | 各一行。前者序列化配置写入，后者保存处理进度。均有 state_version，只有后者可写 cursor_data。 | 固定种类，迁移重复执行复用原行。 |

**键、索引与关联。** 主键为 `id`。唯一索引 `uq_fsp_record`（record_key）约束业务唯一性。`uq_fsp_operation`（operation_id）约束命令重放，允许多个 NULL。按此识别一次写请求的源操作。批量或跨客户的派生行用来源事件及自身业务键去重，不重复占用源操作号。实际普通索引如下。

| 索引 | 列顺序 | 用途 |
|---|---|---|
| ix_fsp_user | record_kind, user_id, effective_at, id | 历史分页和归组重放。 |
| ix_fsp_scope | record_kind, scope_key, effective_at, id | 按范围定位规则和归组。 |
| ix_fsp_rule | record_kind, scope_key, model_key, effective_at | 查找特定组或个人的模型版本。 |
| ix_fsp_start / ix_fsp_end | 分别为 (record_kind, effective_at, id) 和 (record_kind, ends_at, id) | 扫描已提交生效及到期事实，停机后从持久游标继续。 |


客户 ID、操作者 ID、组名和模型名沿用宿主的稳定标识，采用逻辑关联。客户注销或模型下架仍保留历史。source_id 写入时必须能定位同库已保存的来源行，历史与来源不级联删除。所有涉及分组、模型与业务摘要的比较保持一致的大小写语义。

## 迁移及回归记录

主库迁移通过 `model/extend-sale-price.go` 的 AutoMigrate 新建销售表，幂等初始化写控制行、历史游标和最小倍率策略。相对前一销售实现没有增加列或改表。认证复用 `auth_flows` 已有的唯一哈希和过期清理机制，与 `two_fas` 状态更新同事务。任务复用原持久化上下文。日志库保留旧记录。

- 原生 SQLite 3.50.4、PostgreSQL 16.16 / 9.6.24、MySQL 8.0.46 / 5.7.28 分别验证新建及从 rc.52 带数据升级，各启动两次，检查索引、约束和旧 Key、任务，服务器数据库另查独立日志库。五种环境均通过。后四种为本机 WSL 测试实例，未使用 Docker 或生产库。
- 本机迁移工具为临时验收夹具，未随代码发布。`python sale-native-upgrade.py <rc52> <current>`、`python sale-server-upgrade.py <rc52> <current>`、`python sale-recheck-matrix.py`，后两项另加 `--compat`。只可使用全新的隔离库。模型和路由测试分别读取 TEST_SALES_MODEL_DISPOSABLE_DSN 和 TEST_SALES_DISPOSABLE_DSN，未配置则使用临时 SQLite。
- `go test ./model ./router ./relay ./relay/helper ./relay/channel/openai ./service -run 'Sale|AccessTokenVerificationScopesAreAllListed|AccessTokenRouteRulesCoverEveryDashboardRoute|SubscriptionGroupTransitions|SecurityProof|Midjourney|TieredSettle|AudioOutput|RecalculateTaskQuota|RefundTaskQuota|ImageRequestReserves|ImageExpressionUses|TaskBilling' -count=1 -timeout 150s -v` 通过 53 个顶层测试。relay/helper 无匹配用例。另用 WSL 运行三个安全注册测试通过，原生 Windows 退出时遇到临时 audit.db 文件锁。
- 参考 OWASP ASVS 5.0.0 V6.5.1、V6.5.5、V6.5.8 和 Authentication、Session Management、MFA、CSRF 指南。覆盖时间步消费、重复验证拒绝、证明身份与操作绑定、角色与访问令牌限制。未完成独立实物 Passkey 和多节点时钟偏差验证，不能宣称完整 ASVS 合规。
- web 目录执行 `bun run i18n:sync`、`bun run typecheck`、改动文件 oxlint、`bun run build` 和 `node node_modules/vitest/vitest.mjs run src/features/pricing src/features/keys src/features/extend-sale-discounts src/features/auth/secure-verification --no-cache`，25 文件 417 项通过。根目录 `go build .` 通过。

上线仍需线上独立 PostgreSQL 验收、合同与路由核准、实际规模性能测量和双网关停机重放。图片、音频、Realtime、Midjourney 及跨版本旧任务仍需逐笔核对最终金额。定向回归未覆盖全站所有路径。
