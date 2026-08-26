# 射电望远镜瞬态脉冲候选去色散复核服务

## 项目目标

建设一个以 Go HTTP API 为核心并配有真实浏览器操作页的单体服务。射电观测人员导入多波束频率—时间功率矩阵和搜索参数，服务将不可变输入交给有界工作池，依次完成通道质量筛选、稳健归一化、去色散、脉宽匹配、局部峰值提取、多波束干扰判别和候选聚类，生成可复现的候选交接修订。复核人员可对候选提交带证据摘要的保留或剔除判定，后续修订复用搜索结果并保留完整来源链。bbolt 事务持久化输入、任务、搜索产物、判定事件和修订；启动时按运行代次恢复中断任务并可重放历史事件。生产代码预计 25 个 Go 文件、约 2500 行有效代码，控制在 2200—2900 行：cmd/server 2 个，internal/domain 4 个，internal/ingest 3 个，internal/search 6 个，internal/review 3 个，internal/store 4 个，internal/web 3 个。frontend 使用锁定依赖的 TypeScript 构建产物，由 Go 嵌入提供，前端代码不计入 Go 行数。

## 端到端业务流程

1. 观测建档：操作员通过页面或 API 导入观测批次，包含观测时刻、波束、频率通道、采样间隔、功率矩阵、已知掩码和搜索参数。服务完成全量校验与规范化，保存不可变版本、内容摘要和递增版本号；同一幂等键与相同摘要返回原版本，载荷不同则拒绝。
2. 搜索执行：创建任务后，协调器在同一事务中持久化 queued 状态并尝试进入容量受限的 FIFO 队列。工作协程按固定算法版本执行通道筛选、稳健归一化、各色散量试探、盒形脉宽匹配与局部峰值检测，持续提交单调进度，并响应取消和截止时间。
3. 候选归并：搜索器按波束、峰值采样点、色散量和脉宽生成原始命中；聚类器依据固定邻接规则形成连通分量，选择稳定代表点，再按多波束同时出现数量区分脉冲候选与宽带干扰，形成第零版交接结果。
4. 人工复核：复核人员为候选提交 retained 或 discarded 判定、原因码和证据摘要。首次判定或显式指向当前事件的更正会形成新修订；重复事件保持幂等，并发更正通过期望事件号检测冲突。每个修订均可导出稳定排序的候选交接包。
5. 恢复与重放：状态迁移、运行租约、搜索提交和复核判定均追加事件。进程重启后重新入队仍有效的 queued 或 interrupted 任务，终态任务保持不变；重放接口可从输入版本和指定事件序号重建当时状态、候选摘要及交接修订。

## 核心组件与职责

1. C1 HTTP 与前端交付：提供版本导入、任务控制、候选复核、重放和导出 API。浏览器页面可上传观测 JSON、设置搜索参数、创建并轮询任务、取消运行、查看候选表、提交判定、切换历史修订和下载交接包。
2. C2 观测领域与建档：定义批次、波束、频率通道、功率矩阵、掩码和搜索参数，执行尺寸、单位、有限数值、单调频率、时间及资源上限校验；生成规范化表示、内容摘要和不可变版本。
3. C3 并发任务协调器：实现有界 FIFO 队列、固定工作池、任务级 context、截止时间、进度节流、幂等创建和运行代次比较提交。每个任务独占计算缓冲区，迟到协程无法覆盖新代次或终态。
4. C4 确定性去色散搜索器：实现中位数与中位绝对偏差归一化、坏通道筛选、色散延迟表、通道移位求和、盒形脉宽匹配、局部峰值检测、候选聚类和多波束一致性判别，生成稳定科学摘要。
5. C5 候选复核与交接：维护候选判定状态机、证据摘要、显式替代关系和不可变修订；按优先级、到达时刻及候选 ID 生成稳定交接顺序，并保留搜索命中、聚类分量和判定事件来源。
6. C6 事务存储、恢复与事件重放：使用 bbolt 保存版本、任务、运行租约、事件、搜索结果和交接修订。状态与对应事件在同一事务提交，启动恢复器处理未完成租约，重放器隔离重建指定历史序号。

## 领域规则与不变量

1. 观测批次必须包含 1—8 个波束、16—512 个共享频率通道和每波束 128—8192 个采样点，总功率单元不超过 400 万。采样间隔、频率和功率必须有限；频率以 MHz 表示且严格单调，所有波束矩阵尺寸一致，掩码索引不得越界。
2. 搜索参数必须给出 dm_min、dm_max、dm_step、信噪比阈值、脉宽列表、最大坏通道比例和多波束重合阈值。色散试探数不超过 4096；脉宽为 1—256 个采样点内不重复的二次幂；规范化时脉宽和波束 ID 升序排列。
3. 每个通道使用未掩码样本的中位数和中位绝对偏差进行归一化；样本不足、尺度为零或异常占比超过阈值的通道标为无效。单个坏通道不会中止任务，但任一波束有效通道数低于配置下限时，该波束不参与候选生成。
4. 相对最高频率通道的延迟毫秒数按 4.148808×10^6×DM×(f_MHz^-2−f_ref_MHz^-2) 计算，再使用固定的四舍五入规则转换为整数采样偏移。每次求和只使用所有有效通道均有数据的交集区间，禁止循环填充边界。
5. 每个色散量和脉宽组合只保留超过阈值且严格大于左邻、非小于右邻的局部峰值。命中按波束、采样点、色散索引和脉宽排序后聚类；分量代表取最高信噪比，平分时依次选择更早采样点、更低色散量、更窄脉宽和更小波束 ID。
6. 不同波束中时间距离不超过较宽脉冲半宽且色散索引距离不超过 1 的代表点视为重合。重合波束数达到阈值时自动标记 broadband_interference，否则标记 pulse_candidate；候选 ID 由输入摘要、算法版本及代表点键生成。
7. 相同输入内容、搜索参数和算法版本必须产生相同命中、聚类、候选 ID、顺序和科学摘要；摘要不包含任务 ID、处理时间、进度或工作协程数。浮点归并按稳定索引顺序并使用补偿求和。
8. 复核事件 ID 在任务内唯一；同 ID 同载荷返回原修订，同 ID 异载荷返回冲突。候选从 unreviewed 转为 retained 或 discarded；更正事件必须引用当前生效事件，成功后替代其判定但不删除历史。终态任务不可逆，取消或超时后不得提交搜索产物。

## 数据模型与持久化

1. ObservationVersion：version_id、family_id、version_no、canonical_payload、content_hash、observed_at、sample_interval_us、frequencies_mhz、beam_ids、power_matrices、input_masks、search_parameters、created_at。
2. SearchTask：task_id、version_id、idempotency_key、request_hash、state、completed_units、total_units、run_generation、deadline_at、current_revision、failure_code、created_at、updated_at。
3. SearchArtifact：task_id、run_generation、algorithm_version、delay_table_digest、channel_quality、raw_hits、clusters、candidates、scientific_digest；仅由当前运行代次一次性提交。
4. Candidate：candidate_id、representative_hit、member_hit_ids、beam_ids、arrival_sample、dm_value、width_samples、snr、automatic_class、priority_key、lineage_digest。
5. ReviewEvent：event_id、task_id、candidate_id、verdict、reason_code、evidence_digest、supersedes_event_id、payload_hash、received_sequence、created_revision、occurred_at。
6. HandoffRevision：revision_no、artifact_digest、effective_review_event_ids、ordered_candidates、retained_count、discarded_count、unreviewed_count、handoff_digest、created_at。
7. OperationEvent：全局递增 sequence、task_id、event_type、from_state、to_state、run_generation、revision_no、payload_digest、business_payload、occurred_at；重放不读取当前时间。

## 公开接口

1. POST /api/v1/observations：导入完整观测批次，返回版本 ID、版本号、规范化摘要和搜索规模；字段错误返回 422 及稳定排序的路径错误。
2. POST /api/v1/search-tasks：引用 version_id 创建任务，使用 Idempotency-Key；成功返回 202、任务 ID 和状态地址，队列无容量返回 429 且不保留伪排队任务。
3. GET /api/v1/search-tasks/{id} 返回状态、单调进度、期限、运行代次、当前修订和失败代码；POST /api/v1/search-tasks/{id}/cancel 原子取消当前代次。
4. GET /api/v1/search-tasks/{id}/candidates?revision=N 返回稳定排序的候选、聚类来源和生效判定；POST /api/v1/search-tasks/{id}/reviews 提交首次判定或带 supersedes_event_id 的更正。
5. GET /api/v1/search-tasks/{id}/events 按接收序号返回操作事件；POST /api/v1/search-tasks/{id}/replay?through_sequence=N 隔离重建历史状态并比较已存摘要，不覆盖现有记录。
6. GET /api/v1/search-tasks/{id}/export?kind=candidates|handoff|events&revision=N 下载结构固定的 JSON 文件，数组顺序适合字节级比较。
7. GET / 提供构建后的操作页；frontend/package.json 固定依赖和脚本，package-lock.json 锁定依赖树，npm ci && npm run build 生成由 Go embed 打包的资源。

## 失败边界

1. 请求边界：未知字段、非有限数值、矩阵尺寸不一致、频率非单调或搜索规模越限均在写入前拒绝；版本与摘要映射在单事务中提交。
2. 搜索边界：坏通道按波束隔离并记录原因；所有波束均无足够有效通道、延迟表越界、内部结果非有限或产物编码失败时任务进入 failed，且不发布部分候选。
3. 并发边界：取消和超时先持久化终态并递增 run_generation，再关闭 context；进度及产物提交比较状态和代次，阻止迟到写入。工作池、队列和任务缓冲均有配置上限。
4. 复核边界：未知候选、无效原因码、重复载荷冲突或替代目标已过期只影响本次事件请求；期望事件比较、生效判定、修订和操作事件在同一事务完成。
5. 存储边界：大矩阵和搜索产物在事务外完成编码与摘要校验，随后原子写入；读取摘要不一致时返回 storage_corrupt，不根据损坏产物继续生成交接修订。
6. 重启边界：queued 任务重新排队；running 任务先记录 interrupted，未过期者提升运行代次后重排，已过期者转 timed_out；completed、cancelled、timed_out 和 failed 保持终态。

## 验收标准

1. A1：相同观测版本在单工作协程和四工作协程配置下得到字节级一致的候选、聚类、排序及科学摘要。生产 Go 代码不少于 20 个文件、约 2200—2900 有效行并分布在至少 4 个实质包。
2. A2：两个任务并发运行时，进度、计算缓冲、取消信号和产物互不污染；队列、工作协程及观测规模均有硬上限，不产生无界 goroutine。
3. A3：已取消或超时任务的进度停止且无法提交搜索产物；服务重启后仅恢复符合期限规则的未完成任务，终态保持不变。
4. A4：合成色散脉冲在预期采样点和色散量附近形成候选，宽带同步脉冲按多波束规则归类；边界偏移、平分峰值和聚类代表选择完全确定。
5. A5：首次复核、幂等重试、载荷冲突、并发更正和有效替代均符合状态规则；每个历史修订保留正确的生效事件集合与来源摘要。
6. A6：重开数据库后，逐个事件序号重放可恢复相同任务状态、运行代次、候选摘要、当前修订及交接摘要；事务失败不产生半提交记录。
7. A7：仓库提供至少 5 个公开测试文件和 15 个独立测试，全部使用固定输入、可控时钟和同步屏障，不依赖外部网络、真实时间或非固定随机源。
8. A8：前端可通过 npm ci && npm run build 确定构建，并实际完成导入、创建、轮询、取消、候选复核、历史修订查看和三类导出；纯 Go 后端与多阶段 Docker 构建可生成 linux/amd64 和 linux/arm64 镜像。

## 确定性测试场景

1. internal/domain/observation_test.go：合法多波束矩阵规范化后产生稳定摘要，乱序波束与脉宽列表得到相同结果。
2. internal/domain/observation_test.go：非有限功率、频率重复、矩阵尺寸不一致和总单元超限一次返回稳定字段错误集合。
3. internal/search/dedispersion_test.go：注入固定色散脉冲后，最高候选落在预期采样点、色散试探和脉宽容差内。
4. internal/search/dedispersion_test.go：整数延迟的正负边界、有效交集区间和缺失通道不会发生循环填充。
5. internal/search/dedispersion_test.go：单协程与四协程执行的命中列表和科学摘要完全一致。
6. internal/search/candidate_test.go：左严格右非严格的峰值规则在平台峰中只选择稳定采样点。
7. internal/search/candidate_test.go：相邻命中形成固定连通分量，并按信噪比、时间、色散量、脉宽及波束决胜。
8. internal/search/candidate_test.go：跨越重合阈值的宽带事件标为干扰，低于阈值的合成脉冲保留候选类别。
9. internal/app/workflow_test.go：相同幂等键与载荷返回同一任务，不同载荷冲突，队列满时不写入任务。
10. internal/app/workflow_test.go：使用同步屏障在提交前取消，验证旧运行代次无法写入产物或继续增长进度。
11. internal/app/workflow_test.go：可控时钟触发超时，数据库重开后只重排仍有效的 queued 和 interrupted 任务。
12. internal/review/revision_test.go：首次保留判定生成新修订，相同事件重试返回原修订，异载荷返回冲突。
13. internal/review/revision_test.go：两个更正引用同一当前事件时仅一个成功，成功替代保留全部历史来源。
14. internal/store/replay_test.go：多次状态迁移和复核后，逐序号重放恢复对应状态、代次、修订和摘要。
15. internal/store/replay_test.go：注入写事务失败时，不出现只有生效判定而缺少修订或事件的记录。
16. internal/web/api_test.go：使用 httptest 完成观测导入、任务创建、轮询、复核、重放及三类 JSON 导出，并验证稳定状态码和响应结构。

## 组件追踪关系

1. C1 对应 A7、A8，由 internal/web/api_test.go 和锁定依赖的前端构建检查验证完整操作链。
2. C2 对应 A1、A4，由 internal/domain/observation_test.go 验证输入约束、规范化和内容摘要。
3. C3 对应 A2、A3，由 internal/app/workflow_test.go 验证有界并发、幂等、取消、超时、代次隔离和恢复。
4. C4 对应 A1、A4，由 internal/search/dedispersion_test.go 与 candidate_test.go 验证数值规则、确定性、聚类和多波束判别。
5. C5 对应 A5，由 internal/review/revision_test.go 验证判定状态、幂等事件、并发更正、历史修订和来源链。
6. C6 对应 A3、A6，由 internal/store/replay_test.go 验证事务原子性、数据库重开、租约恢复和逐序号重放。

## 独特性

项目围绕射电观测批次的稳健归一化、色散延迟对齐、多脉宽峰值搜索、多波束一致性判别和候选证据修订形成单一闭环；确定候选 ID、可重复科学摘要、显式判定替代链及逐事件历史重建共同保证不同计算并发和进程重启下的复核结果一致。
