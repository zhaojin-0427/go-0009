# 药品冷链批次质量证据链服务

## 项目目标

实现一个无前端依赖的 Go HTTP 后端，以 SQLite 持久化药品批次、库位、探头采样、出库复核、运输箱封签、异常留样及哈希审计事件。所有业务写入经过事务、乐观版本和持久化拣货锁保护；启动时校验审计链并按事件序号重放未完成投影。项目规划为约 25 个生产 Go 文件、2350—2700 行有效生产代码，目标约 2500 行，分布在 cmd/server、internal/httpapi、internal/domain、internal/service、internal/store、internal/audit 六个包。仓库包含 go.mod、多阶段 Dockerfile 和基于 TARGETOS/TARGETARCH 的 linux/amd64、linux/arm64 构建支持。

## 端到端业务流程

1. 批次入库：提交药品编码、批号、效期、数量、单位占容和目标库位；服务校验唯一性、温区匹配及剩余容量，在单个事务中建立批次、增加库位占用、写入版本为 1 的状态和审计事件。相同提交键与相同载荷返回原结果，载荷不同则冲突。
2. 温度采样：探头以采样幂等标识提交时间和读数；服务验证探头归属温区、校准有效期及采样时间单调性。有效且超出温区容差的读数会原子创建异常，冻结该温区内可用或拣货中的批次，阻断相关出库并释放对应拣货锁。
3. 效期扫描：维护接口按注入时钟计算批次剩余自然日，在 90、30、7 日阈值产生去重预警；到期批次自动冻结，不能进入拣货。重复扫描不会产生重复预警或额外版本递增。
4. 出库准备：客户端携带全局幂等键、批次期望版本和数量创建出库任务。服务在数据库事务中竞争批次拣货锁、检查可用数量及效期，并暂扣数量；同键同载荷返回已保存响应，同键异载荷返回冲突，并发竞争只允许一个请求成功。
5. 复核与封签：复核人对包含任务版本、排序后批次明细、温控证据截止点和时间戳的规范载荷提交 Ed25519 签名。验证成功后任务及明细不可修改；运输箱以唯一封签号绑定内容摘要和复核摘要，只有完成封签的任务可以最终放行并释放库位占用。
6. 异常留样与恢复：冻结批次登记留样编号、数量、存放位置和交接记录；质量人员签署处置结论后方可解除冻结。每次状态变化同时留下有序恢复记录和哈希链接事件，进程重启后按序补放未应用记录并恢复幂等结果、批次版本、库位占用和仍有效的拣货锁。

## 核心组件与职责

1. HTTP 接入组件：负责路由、JSON 校验、请求标识、幂等键、If-Match 批次版本、稳定错误码和统一响应，不包含业务判断。
2. 批次与库位组件：维护批次状态机、数量、效期、温区归属和容量占用，通过乐观版本及事务防止陈旧更新和容量超配。
3. 温控与效期组件：维护探头校准窗口、温区容差、采样去重、超限判定、分级效期预警及自动冻结。
4. 出库复核与封签组件：维护持久化拣货锁、数量暂扣、复核签名、复核后不可变约束、运输箱内容摘要和封签放行。
5. 异常留样与审计组件：管理异常生命周期、留样交接、处置签名，以及覆盖成功与拒绝操作的追加式哈希审计链。
6. 持久化与恢复组件：封装 SQLite 迁移、事务仓储、事件序号、投影检查点、幂等响应和启动重放；检测到链损坏时拒绝对外提供写服务。

## 领域规则与不变量

1. 批次状态依次为 RECEIVED、STORED、PICKING、REVIEWED、SEALED、RELEASED；FROZEN 可从 RECEIVED、STORED 或 PICKING 进入。冻结会保存来源状态，但解除后最多回到 STORED，必须重新取得拣货锁并重新复核。
2. 同一药品编码与批号只能存在一个批次。批次数量、库位、效期或状态的修改必须携带当前版本；版本不符返回 STALE_BATCH_VERSION，且不产生业务状态变化。
3. 库位只接纳匹配温区的批次。占用量等于有效批次数量乘以单位占容，任一事务提交后的占用量必须处于 0 到容量上限之间；最终放行才扣除实际数量并释放占用。
4. 探头在 sampled_at 时刻必须处于校准有效期内，且采样时间不得早于该探头最后一次有效采样。相同采样标识和相同载荷返回原记录，不同载荷返回 SAMPLE_KEY_REUSED。
5. 温区边界为闭区间，等于上下限的读数合格；越界读数创建一次异常并冻结受影响批次。失效探头的读数只保存为被拒绝审计证据，不参与温区合格判断。
6. 效期按 UTC 日期计算剩余自然日；剩余日数小于等于 90、30、7 时分别产生一次预警，剩余日数小于等于 0 时冻结批次并禁止新建拣货。
7. 拣货锁以批次为粒度，包含所有者令牌、取得时间和到期时间。取得锁和暂扣数量必须在同一写事务中完成；只有锁所有者可以提交、取消或续期，过期锁在下一次事务或恢复重放时释放。
8. 出库幂等键全局唯一，并绑定规范化请求摘要和完整响应。相同摘要永久返回首次响应；摘要不同返回 IDEMPOTENCY_MISMATCH，重启后规则不变。
9. 复核签名覆盖任务标识、当前版本、按批次标识排序的明细、数量、温控证据截止序号、复核人和时间戳。复核后禁止增删明细、改变数量、替换批次或移动库位。
10. 封签号全局唯一，一个运输箱只能绑定一个已复核任务。封签保存内容摘要；放行时重新计算摘要，不一致、封签重复或任务被冻结均拒绝操作。
11. 异常解除必须具备正数量留样、完整交接记录和获配置公钥认可的处置签名。异常关闭和批次解冻在同一事务完成，缺少任一证据均保持冻结。
12. 审计事件使用连续序号、前一事件哈希、规范 JSON 载荷和当前哈希组成不可变链。启动时必须从创世事件开始验证；缺号、载荷篡改或哈希不匹配使服务进入只读故障状态。

## 数据模型与持久化

1. Batch：id、drug_code、lot_number、expiry_date、quantity、reserved_quantity、unit_capacity、location_id、status、status_before_freeze、version、created_at、updated_at。
2. StorageLocation：id、zone_id、capacity_units、occupied_units、version；数据库约束保证占用非负且不超过容量。
3. TemperatureZone：id、name、min_celsius、max_celsius；Probe：id、zone_id、calibrated_from、calibrated_until、last_valid_sample_at、version。
4. TemperatureSample：id、probe_id、sample_key、sampled_at、value_milli_celsius、decision、request_hash；温度以整数千分之一摄氏度保存，避免浮点边界差异。
5. ExpiryAlert：id、batch_id、threshold_days、observed_date、event_seq，具有 batch_id 与 threshold_days 唯一约束。
6. Dispatch：id、idempotency_key、request_hash、status、version、reviewer_id、reviewed_at、review_payload_hash、signature、sealed_at、response_json；DispatchLine 保存 batch_id、batch_version、quantity 和证据截止序号。
7. PickLock：batch_id、dispatch_id、owner_token、acquired_at、expires_at；batch_id 唯一约束提供跨进程互斥。
8. TransportBox：id、dispatch_id、seal_number、contents_hash、review_hash、sealed_at；seal_number 和 dispatch_id 均唯一。
9. ColdChainException：id、zone_id、sample_id、status、reason、opened_at、resolved_at、disposition、signature；ExceptionBatch 关联所有被冻结批次。
10. RetainedSample：id、exception_id、batch_id、sample_code、quantity、storage_location、custodian、collected_at；CustodyTransfer 记录有序交接人、接收人和时间。
11. AuditEvent：seq、event_type、entity_type、entity_id、actor、payload_json、previous_hash、event_hash、created_at；RecoveryCheckpoint 保存最后成功应用的序号。
12. IdempotencyRecord：key、operation、request_hash、http_status、response_json、created_at；所有时间使用 RFC3339 UTC，测试通过可替换 Clock 固定。

## 公开接口

1. POST /v1/batches：批次入库；要求 Idempotency-Key，返回批次版本和最新库位占用。
2. PATCH /v1/batches/{id}/location：移动尚未复核的批次；要求 If-Match，在一个事务中释放原库位并占用新库位。
3. POST /v1/probes/{id}/samples：提交探头采样；返回 ACCEPTED、OUT_OF_RANGE 或 CALIBRATION_EXPIRED 及关联异常标识。
4. POST /v1/maintenance/expiry-scan：按服务时钟执行预警扫描，返回新建预警与被冻结批次；接口本身可安全重复调用。
5. POST /v1/dispatches：创建出库任务并竞争拣货锁；要求 Idempotency-Key、期望批次版本和锁所有者令牌。
6. PATCH /v1/dispatches/{id}/lines 与 POST /v1/dispatches/{id}/cancel：仅允许锁所有者在复核前调整或取消，并要求任务版本。
7. POST /v1/dispatches/{id}/review：提交复核人、签署时间和 Ed25519 签名；返回规范载荷摘要及不可变任务版本。
8. POST /v1/dispatches/{id}/seal 与 POST /v1/dispatches/{id}/release：依次绑定运输箱封签并最终放行。
9. POST /v1/exceptions/{id}/retained-samples、POST /v1/exceptions/{id}/transfers、POST /v1/exceptions/{id}/resolve：登记留样、交接和签署处置。
10. GET /v1/batches/{id}、GET /v1/locations/{id}、GET /v1/exceptions/{id}、GET /v1/audit?after_seq=N：提供批次状态、容量、异常证据及稳定序号审计查询。
11. GET /health/live 始终反映进程存活；GET /health/ready 仅在迁移、审计链验证和恢复重放全部成功后返回就绪。
12. 错误响应固定包含 code、message、request_id、current_version 和可选 details；校验失败使用 400，不存在使用 404，版本、锁及幂等冲突使用 409，质量规则拒绝使用 422，持久化或恢复不可用使用 503。

## 失败边界

1. 所有会同时改变多个聚合的操作使用 SQLite 写事务；批次状态、库位占用、锁、幂等记录、恢复事件和审计事件任一写入失败都会整体回滚。
2. 数据库 busy 或暂时不可写时进行次数受限、带确定性退避策略的重试；耗尽后返回 DB_UNAVAILABLE，不在内存中伪造成功结果。
3. 客户端超时后重试可凭幂等键获取已提交响应；若首次事务未提交，则重试按新请求执行，不会留下半成品任务或孤立锁。
4. 并发写入通过数据库唯一约束、条件版本更新和事务锁共同裁决；约束冲突被转换为稳定业务错误，不把底层 SQL 文本暴露给调用方。
5. 签名解析、公钥缺失、内容摘要不一致和陈旧版本均在状态变化前失败；拒绝尝试单独追加审计记录，审计记录失败不会改变业务对象。
6. 启动重放严格按事件序号进行且操作可重复；已应用事件通过检查点跳过，未应用事件补齐投影。无法识别的事件版本或哈希链损坏会阻止 ready 状态和全部写接口。
7. 过期拣货锁只依据注入时钟判断。恢复过程先重建任务和锁，再清理已过期锁，避免重启窗口中同时授予两个所有者。
8. HTTP 服务设置请求体大小、读写超时和优雅关闭；关闭期间停止接收新写请求，等待在途事务完成后关闭数据库。

## 验收标准

1. 仓库可通过 go test ./... 和 go build ./cmd/server；生产代码包含至少 20 个 Go 文件和 4 个有实际职责的包，有效生产代码保持在 2000—3000 行且目标约 2500 行。
2. 并发提交两个会使同一库位超容的批次时最多一个成功，提交后占用量始终等于有效批次数量乘单位占容之和。
3. 过期探头采样被拒绝；有效边界读数被接受；有效越界读数创建异常、冻结受影响批次并阻止其继续出库。
4. 携带陈旧批次版本的移动或出库请求返回明确冲突；复核成功后的明细、数量和库位修改全部被拒绝，原数据与版本保持不变。
5. 相同出库幂等键与相同载荷在并发调用及进程重启后返回相同状态码和响应体；同键异载荷稳定返回冲突。
6. 两个任务并发竞争同一批次时恰有一个取得持久化拣货锁；锁过期、取消或异常冻结后按规则释放，暂扣数量不泄漏。
7. 只有签名有效、内容摘要一致且封签号唯一的已复核任务可以放行；异常解除必须完成留样、交接和签署处置。
8. 模拟检查点落后后重启可按序恢复批次状态、库位占用、锁和幂等响应；篡改任一审计事件后服务保持未就绪并拒绝写请求。

## 确定性测试场景

1. publictests/batch_location_test.go：批次正常入库并增加占用；重复入库返回原结果；同键异载荷冲突；两个并发入库竞争最后容量时只有一个成功。
2. publictests/batch_location_test.go：陈旧版本移动失败且两个库位占用不变；温区不匹配的移动被拒绝。
3. publictests/temperature_test.go：上下温度边界均合格；低于下限的有效采样冻结批次；高于上限的有效采样冻结多个受影响批次。
4. publictests/temperature_test.go：校准过期探头不触发冻结；重复采样键同载荷返回原记录；重复采样键异载荷冲突。
5. publictests/expiry_test.go：固定日期下生成 90、30、7 日预警；重复扫描不重复建档；到期日批次被冻结且不能取得拣货锁。
6. publictests/dispatch_concurrency_test.go：使用通道屏障同时提交两个竞争请求，断言恰有一个成功且 reserved_quantity 正确，不使用 sleep。
7. publictests/dispatch_concurrency_test.go：相同幂等键的并发请求得到完全相同响应；同键不同批次明细返回 IDEMPOTENCY_MISMATCH。
8. publictests/review_seal_test.go：有效 Ed25519 固定测试密钥完成复核；篡改数量后签名验证失败；复核后修改明细返回 IMMUTABLE_AFTER_REVIEW。
9. publictests/review_seal_test.go：重复封签号失败；内容摘要不一致不能放行；完整复核和封签后放行并正确释放库位容量。
10. publictests/exception_test.go：越界异常释放关联拣货锁；没有留样不能解除；缺少交接不能解除；完整证据和有效处置签名解除后批次回到 STORED。
11. publictests/recovery_test.go：关闭并重新打开临时 SQLite 文件后批次、占用、锁及幂等响应保持一致；人为制造落后检查点后重放只应用缺失事件一次。
12. publictests/recovery_test.go：篡改审计载荷导致 ready 返回失败且写接口返回 503；未篡改的完整哈希链可从任意 after_seq 稳定分页。
13. 全部公开测试使用临时数据库、固定 UTC Clock、固定标识生成器和预生成签名密钥；并发断言使用屏障与 WaitGroup，确保结果不依赖机器速度。
14. 公开测试至少分布在 7 个测试文件并覆盖不少于 24 个独立测试用例，同时执行 go test -race ./... 验证共享状态没有数据竞争。

## 组件追踪关系

1. HTTP 接入组件对应 internal/httpapi 的 router.go、middleware.go、errors.go、batch_handlers.go、probe_handlers.go、dispatch_handlers.go，覆盖全部接口错误契约和请求幂等输入。
2. 批次与库位组件对应 internal/domain 的 batch.go、location.go、state.go、errors.go，以及 internal/service 的 batch_service.go，主要由 batch_location_test.go 验证。
3. 温控与效期组件对应 internal/service 的 temperature_service.go、expiry_service.go 及相关仓储方法，主要由 temperature_test.go 和 expiry_test.go 验证。
4. 出库复核与封签组件对应 internal/service 的 dispatch_service.go、review_service.go、seal_service.go，主要由 dispatch_concurrency_test.go 和 review_seal_test.go 验证。
5. 异常留样与审计组件对应 internal/service 的 exception_service.go 以及 internal/audit 的 canonical.go、chain.go、verify.go，主要由 exception_test.go 与 recovery_test.go 验证。
6. 持久化与恢复组件对应 internal/store 的 sqlite.go、migrations.go、transactions.go、repositories.go、replay.go；cmd/server/main.go 与 config.go 负责启动顺序和就绪状态。以上合计约 25 个生产 Go 文件，六个包均由主流程调用。

## 独特性

项目以药品冷链质量证据为状态驱动力，将探头校准、温区越界、批次冻结、留样交接、密码学复核、运输箱封签和可验证恢复日志串成一条强一致监管链；核心难点是物理容量、质量判定和并发状态转换之间的原子协调。
