# Fork 功能路线

以下 14 项按业务需求编号，阶段表示依赖关系。代码合入、上线和功能启用分别验收。

| 编号 | 需求 | 当前状态或首版范围 |
|---|---|---|
| 1 | [模型销售折扣与客户特价](#销售定价与待验事项) | 已合入。按客户和请求模型报价，默认取最小倍率，可选客户特价优先。模型广场展示个人价格，历史记录实际生效倍率。上线前逐户核价。 |
| 2 | [新 API Key 默认路由](#上线前验收) | 已合入。销售定价启用后，新建及注册赠送 Key 固定走 `default`，保留模型限制和旧 Key 路由。启用前先解决可达性问题。 |
| 3 | 用户与渠道日报 | 现有看板和日志已接入[自然周期筛选](extend-reports.md#现有看板与日志的快捷时间范围)。独立日报待开发。用户查本人净消费、退款、Token 和任务，管理员按用户、模型、Key、渠道查询和导出。 |
| 4 | 调用与重试统计 | 分别统计对客请求与每次实际渠道尝试的成功、失败。先验证数据覆盖。 |
| 5 | 渠道采购折扣 | 按渠道和平台计费模型维护统一及独立倍率，支持预约、追溯纠错和审计。开发分支[待修复与验收](extend-model-ratios.md#10-修复与验收清单)，暂缓合并和上线。 |
| 6 | 成本与利润报表 | 按客户、计费模型、渠道核对实际消费、预计采购成本与毛利，支持按日汇总、选定客户后按令牌分摊、跳转使用日志、后台分段及 CSV。开发分支[待修复与验收](extend-model-ratios.md#10-修复与验收清单)，暂缓合并和上线。 |
| 7 | 渠道退费登记 | 管理员在原消费上分次登记实退金额和日期，冲减退费日成本。 |
| 8 | 厂商预计余额与低余额告警 | 管理员关联渠道、录入和调整余额。按已入账采购成本及渠道退费更新，进入低余额状态时发邮件。 |
| 9 | 渠道错误与恢复告警 | 管理员按渠道选错误和阈值。故障和恢复均发邮件，首版不自动停用渠道。 |
| 10 | 微信、支付宝扫码充值 | 电脑网页展示二维码，复用钱包订单和到账查询。分别核实商户扫码产品及网关兼容性。 |
| 11 | 子代理与客户管理 | 代理只开普通用户、查自己开通的账号、分配获准的分组。禁止代充值、设客户特价、查平台成本及客户消费明细。 |
| 12 | [渠道上游请求 ID 备用响应头](#渠道上游请求-id-备用响应头) | 已实现并通过本地验收。每个渠道可配置一个备用头，标准头优先，沿用日志的查询权限。 |
| 13 | [火山视频素材 ID 双向转换](#火山视频素材-id-双向转换) | 已实现，待上线验证。按本次实际渠道替换请求中的素材 ID，对客错误中还原平台素材 ID。 |
| 14 | [火山视频原始任务 ID 响应头](#火山视频原始任务-id-响应头) | 已实现，待上线验证。创建成功时通过 X-Ark-Upstream-Task-Id 返回火山任务 ID，保留平台响应正文。 |

## 实施次序和边界

1. **日报和采购核算（3–7）**。第 5、6 项按[模型倍率与成本统计一期方案](extend-model-ratios.md)实施，普通退款及渠道退费另期处理。其余日报需求见[日报设计](extend-reports.md)。调用次数与金额独立验收。
2. **余额及监控（8–9）**。厂商由管理员手工关联渠道，地址仅作提示。余额支持增加、减少、覆盖。覆盖后只计后续新入账的成本差额，退费只加回一次。缺初始余额、阈值或完整成本时不发余额告警。余额恢复仅解除状态。告警共用最多 10 个邮件收件人，多节点去重。
3. **扫码充值（10）**。优先核实兼容易支付协议的方案。分渠道验证成功、金额不符、取消、重复通知和漏通知查单，确保只入账一次。充值不计入消费收入。
4. **子代理（11）**。代理可获多个已有分组的分配权，客户同时只属一组。撤销授权不批量改组，调出后未经重新授权不能调回。验证越权、撤权并发和客户路由。

渠道告警依据实际尝试，默认关注上游 401/403、429、5xx 和连接超时。勾选的错误合并计数，排除客户鉴权、余额和参数问题。成功一次重置连续失败计数。恢复需达到配置的连续成功次数，窗口告警还需窗口错误数严格低于阈值。无调用不算恢复。

## 销售定价与待验事项

### 上线前验收

**状态**　销售与默认路由代码已合入，是否启用以现场为准。先在独立 PostgreSQL 测试库复核迁移和配置，再由负责人决定是否上线。旧测试版本中的文件名、缺陷和通过数只代表当时状态。

| 检查项 | 需要的证据 |
|---|---|
| 逐户保价 | 以新生成的受控清单核对客户、在用请求模型、现价、试算、差异原因和处理决定。单列同客户同模型在多个旧组价格不同的情况。确认目标归组、旧 Key 访问权限、`default` 可达性和同渠道其他模型的公开范围。未核准的模型不能批量登记期初。 |
| 选价和历史 | 组价 0.70、个人价 0.82 时，两种策略分别命中 0.70 和 0.82。显式 1 仍是有效候选，清除用 `clear`。核对预约撤销、同秒改组、到期、报价失效、无请求时的调价记录和策略预览的权限范围。只影响后续请求，不追溯改价。 |
| 实际扣退 | 保留 HTTP 重试、模型映射、流式中途改价、同一 WebSocket 多次提交、跨日补退的回归。图片、音频、Realtime、Midjourney 和升级前已受理的任务，逐笔核对冻结价、钱包或订阅、消费日志、补扣及退款。仅看报价无法验收。 |
| 权限和安全 | 验证越权、重复提交、验证凭据的身份和操作绑定。一次性验证码已有回归，实物 Passkey、多节点时钟偏差和重放仍需实测。 |
| 负载与恢复 | 记录关闭状态开销、非迁移节点就绪顺序、数据库异常下的吞吐及 P95/P99。按实际规模测每页处理时间、超时与积压恢复。双网关跨过多个生效点后重放，核对中间价无遗漏、记账无重复。 |

执行前核对[部署条件](extend-deployment.md)。生产变更与实单由负责人操作。每次复验记录提交、环境、命令、实测结果与剩余缺口。实名清单和审批意见单独保管。

### 操作和升级

- 启用前，普通管理员或超级管理员在模型编辑的销售折扣页维护组价，再到用户管理的客户特价页维护例外。`default` 支持按模型设置折扣，无有效规则时为 1。`model/extend-sale-price.go` 对新 `default` 组规则的作用域摘要追加 `v2`，保存时以新作用域、模型和时间生成记录键。报价、版本检查与历史回放沿用同一作用域，旧规则保留且不生效。升级所有节点后再保存新规则，旧节点无法识别新作用域。客户列表按当前有效客户规则筛选，停用时仍显示原路由倍率。启用后可在“实际生效价格历史”查看期初价格和后续实际倍率变化。已有有效规则的模型及之前手动登记的期初核价记录仍纳入期初计算，未登记且无规则的模型不批量生成期初价。
- 在规则版本列表点“撤销预约调价”，确认版本号。请求发送 `action=clear` 和 `cancel_id`，另带最新 `expected_version` 与唯一 `operation_id`。仅同一对象、同一模型的未来版本可撤销。撤销后原预约秒仍被占用，另选生效秒重新预约。普通清除当前折扣不撤销未来预约。
- 全站策略切换预览统计当前管理员能查看的客户数和涨跌条数。策略生效范围是全站，预览受权限和查询时刻限制。启停和策略写入均需二次验证。验证器采用服务器当前 30 秒时间步，绑定与验证共用一次性消费记录，重复提交或跨时间步需使用新码。所有节点应同步时间和认证密钥。
- 先迁移主库并升级全部网关和历史处理实例，核准每位现有客户的组、模型、价格、原路由与 default 可达性，再开始写入扩展标记并启用。不能让旧销售实验版本和新节点混读带标记的规则。回退先停用，等待在途请求与快照任务完成，保留销售表。关闭不会自动恢复外部的客户改组或渠道变更。
- 上线前确认 `default` 组级旧规则没有被当作合同价格使用。新 Key 固定路由，旧 Key 普通编辑保留已有路由和未提交的受限字段。停用时回到上游 Key 更新语义。

### 合并时核对的接入点

用 `git diff --name-status <已合入的官方标签> HEAD` 核对本次差异。表中列出销售扩展的主要接入点，合并时逐项检查，避免用旧文件覆盖新版。

| 文件（前端路径相对 web/src/features） | 保留原因与回归重点 |
|---|---|
| AGENTS.md | 提供 Fork 维护约定的入口 |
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

### `fork_sale_prices` 逐字段设计（已实现）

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

### v1.0.0-rc.53 升级验收记录

上游 `014325359` 经 midcloud 合入 `163ca7a52`，保留原分支至 `8e9bf00b0` 的全部提交。唯一冲突在 `controller/user.go` 的 Register。沿用上游 verifiedEmail 与一次性验证码消费，删除旧的邮箱重复赋值，保留创建用户前读取销售开关及赠送令牌固定默认路由。合并前后相对各自上游标签的 82 个差异文件清单相同。

- 注册验证参考 OWASP ASVS 5.0.0 V6、Authentication 和 Session Management 指南。注册邮箱查询失败、发送失败、验证码重放及销售模式赠送 Key 路由测试通过。未独立审计全站认证或验证多节点重放。
- Go 定向回归覆盖销售历史、重试、空流免扣、订阅封顶、任务结算和退款。根模块构建及三个子模块各自 GOWORK=off go build ./... 通过。前端冻结锁文件安装、类型检查、生产构建及四个功能目录的 437 项测试通过。
- 本机临时夹具 `python sale-native-upgrade.py <rc52> <merged>` 验证 SQLite 3.50.4。`python sale-server-upgrade.py <rc52> <merged>` 和 `python sale-recheck-matrix.py` 验证 PostgreSQL 16.16、MySQL 8.0.46，两条命令追加 `--compat` 验证 PostgreSQL 9.6.24、MySQL 5.7.28。均通过新建库和从官方 rc.52 带数据升级、两次启动、索引约束、旧令牌及任务保留检查。服务器库另验独立日志库及销售规则、路由与重试。未使用生产数据或实测跨版本在途任务最终扣费。

Fork 起点为官方 `v1.0.0-rc.52`（`9d870415a`）。后续变更遵循[项目维护约定](extend-maintenance.md)。

### 销售扩展迁移及回归记录

主库迁移通过 `model/extend-sale-price.go` 的 AutoMigrate 新建销售表，幂等初始化写控制行、历史游标和最小倍率策略。相对前一销售实现没有增加列或改表。认证复用 `auth_flows` 已有的唯一哈希和过期清理机制，与 `two_fas` 状态更新同事务。任务复用原持久化上下文。日志库保留旧记录。

隔离数据库矩阵和夹具见上节。迁移工具未随代码发布。配置测试库前先读[本地基线](extend-maintenance.md#本地基线)。

- `go test ./model ./router ./relay ./relay/helper ./relay/channel/openai ./service -run 'Sale|AccessTokenVerificationScopesAreAllListed|AccessTokenRouteRulesCoverEveryDashboardRoute|SubscriptionGroupTransitions|SecurityProof|Midjourney|TieredSettle|AudioOutput|RecalculateTaskQuota|RefundTaskQuota|ImageRequestReserves|ImageExpressionUses|TaskBilling' -count=1 -timeout 150s -v` 通过 53 个顶层测试。relay/helper 无匹配用例。另用 WSL 运行三个安全注册测试通过，原生 Windows 退出时遇到临时 audit.db 文件锁。
- 参考 OWASP ASVS 5.0.0 V6.5.1、V6.5.5、V6.5.8 和 Authentication、Session Management、MFA、CSRF 指南。覆盖时间步消费、重复验证拒绝、证明身份与操作绑定、角色与访问令牌限制。未完成独立实物 Passkey 和多节点时钟偏差验证，不能宣称完整 ASVS 合规。
- web 目录执行 `bun run i18n:sync`、`bun run typecheck`、改动文件 oxlint、`bun run build` 和 `node node_modules/vitest/vitest.mjs run src/features/pricing src/features/keys src/features/extend-sale-discounts src/features/auth/secure-verification --no-cache`，25 文件 417 项通过。根目录 `go build .` 通过。

定向回归未覆盖全站所有路径。后续按[上线前验收](#上线前验收)逐项补证。

## 后续功能设计

以下记录需求边界与验收状态。新功能默认关闭。采购与成本一期以[专项方案](extend-model-ratios.md)为准，其他日报与后续退费见[报表设计](extend-reports.md#记账口径)。报表、告警不得成为在线请求的同步依赖。

### 火山视频素材 ID 双向转换

已实现，待上线验证。客户继续通过 视频服务 创建和查询视频，使用平台素材 ID 和火山原始任务 ID。C# 负责将素材同步至所有配置的素材库，并负责草稿、任务 ID 的转换。New API 只在火山视频创建时转换素材 ID，沿用现有选渠、折扣、计费、重试和任务查询逻辑。

配置见[火山视频](extend-guide.md#火山视频)。仅处理原生豆包插件的两条视频创建路径。未启用时拒绝带平台素材的请求。媒体位置或引用格式非法返回 400。实际提交前按渠道重新映射，保留原有对客错误包装和脱敏规则，仅对可见消息还原完整 ID。

1. **按本次实际渠道取映射**。未引用平台素材时跳过查询。每次选渠后、构建上游请求前，从原始请求的图片、视频、音频引用字段提取 `asset://` 素材 ID。按本次请求已认证的 Token ID 和实际渠道 ID，向 C# 内部接口一次批量查询去重后的素材及其媒体类型。接口须验证服务身份，身份和渠道均由服务端确定。一个渠道内的所有 Key 必须能使用同一份素材。
   内部接口为 `POST /internal/assets/resolve`，使用独立的 `Authorization: Bearer <服务密钥>` 和 JSON 正文 `{"token_id":1,"channel_id":2,"assets":[{"id":"asset-001","type":"Image"}]}`。类型为 Image、Video 或 Audio。成功返回 `{"mappings":{"asset-001":"asset-aaa"}}`。失败读取 `error.code`，区分 asset_not_found、asset_mapping_not_ready、asset_type_mismatch 和 asset_project_not_supported，其他服务异常按不可用处理。
2. **只替换引用字段**。只要有对应的上游 ID，审核中、通过、失败均照常提交，由上游判断能否使用。保留原始请求，不改提示词、普通 URL、草稿 ID 和扩展字段。原有机制触发重试时，按本次渠道重新查询并从原始引用生成请求，不复用上次的上游 ID。
3. **映射不完整时直接返回**。任一素材缺少上游 ID，返回“素材尚未同步”。不存在、已删除或不属于该 Token，统一返回“素材不存在”。内部服务超时、不可用或响应异常，返回“素材服务暂不可用”。这些情况均不向上游提交、不透传平台 ID、不触发换渠、不计为渠道故障，不产生本次视频消费。
4. **还原对客错误**。使用产生该错误的尝试所对应的映射，将错误信息中的完整上游素材 ID 换回平台素材 ID。保留原有错误码、HTTP 状态和其他内容，不改成功响应或任务 ID。

验收时用两个素材库模拟同一模型跨渠道重试，核对两次出站 ID 和最终错误中的平台 ID。另测无素材零查询、多素材重复引用、部分缺映射、审核中和审核失败仍提交、跨 Token 拒绝、内部接口超时、相似 ID 不误替换，以及原有草稿、任务单查与计费回归。

### 火山视频原始任务 ID 响应头

已实现，待上线验证。火山视频创建成功并保存任务映射后，New API 在返回平台任务 ID 的同时，增加单值响应头 `X-Ark-Upstream-Task-Id`，值取本次成功渠道落库并结算成功后的原始任务 ID，仅接受 `^cgt-[0-9]{14}-[a-z0-9]{5}$`。直连客户可直接读取，浏览器跨域时将该头追加至允许读取的响应头列表。保留现有 JSON、平台 ID 查询方式和请求跟踪头。只信任服务端已保存的映射，禁止透传同名客户或上游头。错误、缺失或非法 ID、其他任务类型不写该头。

验收覆盖直连读取、跨渠道重试后仅返回成功任务 ID、伪造头无效和失败时无头。C# 优先读取唯一合法值，缺失、重复或非法时按原 Token 和平台任务 ID 回查数据库，仍无映射时保留已受理的错误及平台任务 ID，绝不重复创建。C# 单查和草稿继续使用原有映射。

### 厂商余额和渠道监控

在现有控制台提供管理员监控入口。预计余额只用手工起始值和入账流水，不轮询上游或采用渠道余额缓存。按厂商展开渠道，人工调整前显示操作、原值、变动金额和预计新值。监控故障与日报刷新相互独立。以下表拟由运营库管理。

| 对象 | 最小记录与校验 |
|---|---|
| `vendors`、`vendor_channels` | 厂商按稳定 ID 保存名称、备注、阈值、可空余额、入账序号和维护记录。渠道 ID 唯一，按厂商与渠道索引。归属由管理员确认，不能按域名自动合并。尝试受理时冻结归属，历史不随改绑迁移。 |
| `vendor_adjustments` | 记录厂商、增减或覆盖、金额、前后余额、操作人、时间、唯一请求号。同号同内容返回原结果，内容不同则拒绝。首次覆盖确定基准，未初始化显示 `-`。人工调额不改变利润或用户额度。 |
| `vendor_cost_batches`、`purchase_refunds` | 以厂商和批次去重，保存来源、窗口、版本和成本差额。调额、批次与退费共用厂商行锁领取 `posting_seq`，余额与流水同事务写入。重算只入差额，已登记退费不重复冲回。缺厂商时保留能确认的渠道成本，不猜归属。 |
| `alert_rules`、`alert_state` | 渠道配置错误集合、正数窗口与次数、连续失败和恢复次数、版本。按对象与规则类型记录游标、连续计数、激活状态和变迁序号。用有序真实尝试去重，窗口计数有界。余额阈值只存厂商。 |
| `alert_mail`、`alert_events` | 收件地址规范化去重，最多 10 个。状态变更和待发事件一同提交，按对象、规则、变迁序号、收件人唯一。复用现有邮件配置。已成功者不重发，投递不确定时保留状态及错误类别。 |

验收时覆盖不同地址同一厂商、同地址不同厂商、余额覆盖后窗口重算、并发退费、低余额反复跨阈值和多节点投递。若阈值为 3 且同时勾选 429 和 5xx，连续 429、500、429 应触发一次。已有告警后，恢复次数不足或窗口错误仍达阈值时不能发送恢复通知。例如覆盖余额为 600 元时，旧任务已入账 20 元，最终成本 30 元，只再扣 10 元，余额为 590 元。

### 扫码充值

先核验聚合网关对微信 Native 和支付宝当面付或等效扫码产品的支持、商户权限和维护状态。旧调研不能证明产品已开通。首版只在电脑网页展示二维码，沿用钱包订单、查询和人工加款记录。关闭弹窗后仍可查原订单。服务端核验通知签名、订单、商户、金额、币种和状态，到账按订单去重，漏通知由查单补核。浏览器回跳和普通日志都不能直接触发入账。验证本人可见范围和跨账号隔离。

历史调研把 DaxPay 社区版的易支付接单插件列为优先验证的候选。先锁定网关及 SDK 版本，分别核对传统 `/submit.php` 和 RSA 接口的方向、签名与通知应答。Jeepay 和 PayShift 当时未证明可以直接接收本项目的下单请求。重新核查许可证和版本，隔离验证通过后再选型。

### 子代理与客户

复用普通用户身份和已有分组。管理员授权，代理仅能开通普通用户。代理停用、越权或无授权组时拒绝开户。列表、搜索、详情及任何允许的导出和改组都按登录身份复核归属。

- `fork_agents` 以用户 ID 为主键，记录启用状态及创建、更新人和时间。代理资格与分组授权分开。
- `fork_agent_groups` 以代理 ID 和已有组名联合唯一，记录授权人和时间。撤权不改变旧客户或 Key，禁止再分配已撤销的组。
- `fork_agent_customers` 以客户 ID 唯一，按代理与客户索引。开户和归属登记在同一主库事务内完成。复验撤权与开户并发、跨代理访问、旧 Key 权限、新 Key 默认路由及按客户模型核价。

## 渠道上游请求 ID 备用响应头

配置、查询和清空见[使用手册](extend-guide.md#上游请求编号)。`channels.setting` 的 `upstream_request_id_header` 保存一个响应头名，和[发往上游的请求头覆盖](../relay/channel/api_request.go)分别生效。升级回归如下。

| 当前尝试收到的响应 | 写入本次日志的上游 ID |
|---|---|
| 标准头为 `std-1`，备用头为 `alt-1` | `std-1` |
| 标准头缺失或去空白后为空，备用头为 `alt-1` | 已配置该头时取 `alt-1`，否则留空 |
| 无响应、超时未收到头、两个头皆空 | 留空，禁止沿用前一次或使用平台 ID 补位 |
| 先走 A 失败返回 `alt-1`，重试 B 成功返回 `alt-2` | A 的错误日志保留 `alt-1`，B 的消费日志取 `alt-2`。若 B 无 ID 则 B 留空 |

### 接入与覆盖

- **保存和读取**。`ChannelSettings` 在现有 `channels.setting` JSON 中声明可选属性。管理接口通过原入口校验并返回可翻译的错误。渠道表单在现有高级设置中校验、回显、保存和清空，沿用渠道编辑权限和配置刷新机制。读取旧配置时，若备用头字段的 JSON 类型错误，则忽略该字段并保留其他配置。[渠道设置类型](../relaykit/dto/channel_settings.go) · [渠道设置校验](../model/channel.go) · [管理接口](../controller/channel.go) · [渠道表单](../web/src/features/channels/lib/channel-form.ts)
- **安全边界**。接受以 `Request-Id`、`RequestId`、`Trace-Id` 或 `TraceId` 结尾的标识头，可加由字母、数字和短横线组成的供应商前缀，最多 128 个 ASCII 字符。特许 `X-Tt-Logid`，排除携带结构化跟踪上下文的 `X-Amzn-Trace-Id`。凭据、Cookie、令牌和签名相关名称以及含冒号、换行、通配符等字符的输入会被拒绝。收到响应时再次校验配置，只接受去首尾空白后不超过 128 字符的单值。控制字符、逗号拼接、多值和超长值会被丢弃。标准头含非法值时留空。[头名规则](../relaykit/dto/extend-upstream-request-id.go) · [提取逻辑](../service/extend-upstream-request-id.go)
- **按尝试隔离**。普通与任务重试入口每轮清空旧值。通用 HTTP 请求收到响应头后立即提取，可覆盖成功、非 2xx、流式、非流式及使用该链路的任务提交。响应头复制保留独立路径的标准头采集，并跳过通用 HTTP 链路已解析的结果。采集继续使用内部日志上下文，下游按原有规则转发响应头并保留平台请求 ID。[重试入口](../controller/relay.go) · [通用 HTTP 请求](../relay/channel/api_request.go) · [响应头复制](../service/http.go)
- **查询和权限**。消费及错误日志继续使用 `logs.upstream_request_id`，查询、导出过滤和详情沿用原权限。普通用户与另一用户命中同一上游 ID 时只看到本人的记录。以现有历史记录为准，CSV 的 Request ID 列仍显示平台 ID。配置和日志沿用现有列。[日志模型](../model/log.go) · [日志接口](../controller/log.go)
- **覆盖限制**。日志保留已有的记录时点。WebSocket 握手、绕过通用 HTTP 链路的独立适配器及异步补退不在备用头覆盖范围内。

### 本地验证

- 实际网关联调使用合成上游验证 7 项，包括标准头优先、空白标准头回退、流式响应、超长值、重试成功、重试无头和未配置。Chrome 手机视口验证渠道创建时拒绝 `Authorization` 并能保存 `X-Trace-Id`。前端组件测试覆盖更改其他字段后保留已存头名、保存供应商头名、清空时保留代理以及非法输入的字段聚焦。
- Go 定向测试覆盖非法头名、旧配置错误类型、异常响应值，以及任务重试时从含 ID 的上游响应切换到无响应的尝试。
- `go test ./controller -run TestLogExportDatabaseMatrix` 在 SQLite 3.50.4、PostgreSQL 15.19、MySQL 8.0.46 和 ClickHouse 25.8.33.6 上通过同 ID 跨用户查询隔离与导出。三个 Go 子模块分别通过 `GOWORK=off go build ./...`，前端七语言通过 `bun run i18n:sync`。

## 数据库范围

主库已新增 `fork_sale_prices`。代理阶段预留 `fork_agents`、`fork_agent_groups`、`fork_agent_customers` 三个表名。运营数据规划放入独立的 `new_api_ops`，单独迁移。保留现有业务表、日志、钱包与订单。具体实施前记录字段类型、约束、索引、迁移及验收，遵循[维护约定](extend-maintenance.md)。规划不代表已建库或已获生产变更授权。
