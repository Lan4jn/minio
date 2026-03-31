# MinIO 恢复 `fs` 文件系统模式设计说明

## 1. 背景

自 `RELEASE.2022-10-29T06-21-33Z` 起，MinIO 社区版移除了历史上的 `fs` 文件系统模式，当前代码默认围绕单盘或多盘 `erasure/xl` 后端运行。本项目目标是在当前仓库中重新引入旧版 `fs` 后端，并满足以下要求：

- 恢复旧版 `fs` 后端语义，而不是以单盘 `xl` 伪装成 `fs`。
- 尽量兼容旧的 `format.json`、`fs.json` 以及旧版单盘目录布局。
- 保持 `minio server PATH` 的单盘运行体验。
- 尽量与当前版本的主要功能共存；若确实无法等价支持，需要以明确、稳定、可预期的方式降级。

## 2. 目标与非目标

### 2.1 目标

1. 恢复单路径启动时的 `fs` 模式识别、初始化和运行逻辑。
2. 回植旧版 `fs` 核心对象层实现，包括对象、桶、元数据、列举、分片上传等能力。
3. 兼容旧版 `format-fs` 与 `fs.json` 数据格式，使旧盘可直接挂载启动。
4. 为当前版本 `ObjectLayer` 接口补齐 `fs` 适配，实现编译通过并覆盖主要调用路径。
5. 修复当前代码中对 `erasureServerPools`、`erasureSets` 等具体类型的硬编码假设，使 `fs` 模式下启动、管理面和核心 S3 API 可正常工作。

### 2.2 非目标

1. 不改变多盘、本地 `erasure`、分布式 `erasure` 的现有判定规则。
2. 不把 `fs` 模式扩展到多路径、多节点或 server pool 拓扑中。
3. 不为 `fs` 模式强行实现天然依赖纠删码布局的能力，例如 rebalance、decommission、真正意义上的 heal parity 修复。
4. 不进行与恢复 `fs` 无关的大规模重构。

## 3. 设计原则

### 3.1 旧语义优先

在单盘路径下，优先恢复旧版 `fs` 的行为、目录布局和元数据格式；只有在当前主干接口要求新增字段或行为时，才通过适配层补充。

### 3.2 兼容优先于迁移

优先直接读取旧版 `format.json` / `fs.json`，避免将旧盘强制迁移为 `xl` 或改写为新格式。新增状态若必须持久化，优先放入 `.minio.sys` 下独立辅助文件，而不是破坏旧元数据结构。

### 3.3 影响面收敛

`fs` 模式仅影响单路径启动链路，以及对象层之上的通用逻辑分支；不修改现有 `erasure` 数据路径。

### 3.4 明确降级

对无法在 `fs` 后端等价支持的功能，优先返回稳定结果、显式“不适用”或禁用入口，避免类型断言失败、空指针或隐式数据损坏。

## 4. 总体方案

采用“双层恢复”方案：

1. 回植旧版 `fs` 核心代码，恢复原生 `fs` 对象层语义。
2. 在当前主干上为 `FSObjects` 增加适配层，补齐 `ObjectLayer` 新接口与新增能力。

该方案兼顾“旧语义完整恢复”和“与当前版本主要功能共存”两项目标，避免单盘 `xl` 兼容层偏离旧版行为。

## 5. 启动与模式判定设计

### 5.1 `SetupType` 恢复

恢复 `FSSetupType`，使启动模式枚举重新包含：

- `FSSetupType`
- `ErasureSDSetupType`
- `ErasureSetupType`
- `DistErasureSetupType`

同时恢复相关启动模式字符串、提示信息和测试辅助识别逻辑。

### 5.2 单路径启动判定

对 `minio server PATH` 的单路径场景，`newObjectLayer()` 调整为如下顺序：

1. 若目录中检测到旧版 `format.json` 且 `format=fs`，进入 `NewFSObjectLayer()`。
2. 若检测到旧版 `fs` 目录布局或 `fs.json` 元数据，进入 `NewFSObjectLayer()`。
3. 若检测到当前单盘 `erasure/xl-single` 格式，保留当前单盘 `erasure` 启动逻辑。
4. 若目录为空盘，则默认新建并启动 `fs` 模式，以恢复历史默认行为。
5. 若格式无法识别或存在冲突，返回明确错误，避免误判。

### 5.3 多路径与分布式边界

仅单路径允许 `fs`。多路径、本地多盘和分布式参数继续按现有 `erasure` 逻辑处理，不引入 `fs` 分支。

## 6. 磁盘格式与目录兼容设计

### 6.1 回植 `format-fs`

恢复旧版 `format-fs` 相关能力：

- `formatBackendFS`
- `formatFSVersionV1/V2`
- `createFormatFS()`
- `initFormatFS()`
- `formatFSMigrate()`
- `formatFSFixDeploymentID()`

保留旧版 `format.json` 的读锁、写锁和迁移模型，确保旧盘并发访问行为与历史一致。

### 6.2 旧元数据兼容

回植并接入旧版：

- `fs-v1-metadata.go`
- `fs-v1-multipart.go`
- `fs-v1-helpers.go`
- `fs-v1-rwpool.go`
- `fs-tree-walk-pool.go`

核心要求：

1. 直接兼容旧版 `fs.json` 结构和对象目录布局。
2. 直接兼容 `.minio.sys/multipart` 的旧布局。
3. 读取旧元数据时，若缺失当前主干所需的新增字段，则在内存中补默认值。
4. 非必要不重写旧 `fs.json` 文件，避免破坏旧工具或旧版本回滚兼容。

### 6.3 新增附加状态存储

若当前版本某些能力需要额外持久化信息，而旧 `fs.json` 不具备对应字段，则采用以下优先级：

1. 运行时推导，不落盘。
2. 存放在 `.minio.sys` 下独立辅助文件。
3. 仅在确认不会破坏旧兼容时，才考虑扩展旧元数据。

## 7. 对象层适配设计

### 7.1 回植旧版 `FSObjects`

恢复旧版 `FSObjects` 及其桶、对象、分片上传、遍历、元数据更新等核心逻辑，使其成为 `fs` 模式的真实对象层实现。

### 7.2 面向当前 `ObjectLayer` 的适配

由于当前 `ObjectLayer` 较 2022 年之前新增了大量接口字段和行为，`FSObjects` 需要补齐以下适配方向：

1. 适配新的 `ObjectOptions` 字段。
2. 适配新的 `WalkOptions`、`FastGetObjInfo`、校验和选项等能力。
3. 对新增方法补最小正确实现，保持 API 语义完整。
4. 对旧实现无法理解但可安全忽略的参数，显式忽略并保持结果正确。

### 7.3 功能兼容策略

按能力分类处理：

#### A. 必须完整可用

- 基础桶操作
- `GetObject` / `PutObject` / `CopyObject` / `DeleteObject`
- `ListObjects` / `ListObjectsV2`
- Multipart 上传全链路
- 系统桶读写
- IAM、桶元数据、策略、通知所依赖的对象层调用

#### B. 尽量兼容

- 版本化
- 对象锁
- 生命周期相关元数据流转
- 标签、校验和、属性查询
- 后台扫描与用量统计

这些能力优先保证接口可工作，再逐步补齐与旧 `fs` 语义的差异。

#### C. 明确降级或返回“不适用”

- Rebalance
- Decommission
- 纠删码修复语义下的 heal
- 依赖多盘池信息的管理操作

`fs` 模式下这些能力不得出现类型断言失败，必须返回稳定结果或明确提示后端不支持。

## 8. 主干代码适配点

当前主干中大量逻辑默认假设后端是 `erasureServerPools` 或 `erasureSets`。需要系统清理以下几类代码：

### 8.1 启动与后台任务

- 后台 heal
- 新盘监控
- scanner
- metrics 初始化
- 启动信息输出

### 8.2 管理接口

- admin handlers 中对 `*erasureServerPools` 的直接类型断言
- pool / set / disk 维度统计
- heal、server info、storage info 输出

### 8.3 对象与桶元数据子系统

- bucket metadata system
- IAM object store
- replication / batch / lifecycle 中的后端能力判断

### 8.4 测试基础设施

- 恢复 `prepareFS()`、`initFSObjects()` 等测试辅助
- 恢复历史上 FS/Erasure 双后端共用的 API 测试入口

## 9. 分阶段实施计划

### 阶段 1：最小编译闭环

1. 恢复 `FSSetupType` 与单路径 `fs` 判定。
2. 回植 `format-fs` 与 `fs-v1*` 基础文件。
3. 让 `FSObjects` 重新实现当前 `ObjectLayer` 接口并通过编译。

交付标准：

- `go test` 至少能完成相关包编译。
- 单路径空目录可进入 `fs` 初始化流程。
- 旧 `format=fs` 盘可被识别。

### 阶段 2：核心 S3 路径恢复

1. 打通桶、对象、列举、multipart 主流程。
2. 修复系统桶、IAM、桶元数据路径。
3. 恢复基础 API 与历史 FS 测试。

交付标准：

- 基础 S3 API 在 `fs` 模式下可运行。
- 旧版 `fs` 盘可正常读写对象与 multipart。

### 阶段 3：管理面与后台任务适配

1. 修复 admin、metrics、scanner、startup message 等逻辑。
2. 清理 `erasure` 硬编码假设。
3. 对不适用能力提供稳定降级行为。

交付标准：

- 服务在 `fs` 模式下可稳定启动并进入可管理状态。
- 管理接口不会因类型断言而崩溃。

### 阶段 4：兼容增强与回归

1. 补齐版本化、对象锁、标签、校验和等兼容细节。
2. 增加新老格式混合场景测试。
3. 完成文档与行为说明。

交付标准：

- 主要功能在 `fs` 模式下具备可预期行为。
- 明确列出支持、降级、不支持项。

## 10. 风险与应对

### 10.1 接口演进风险

风险：当前 `ObjectLayer` 与旧版 `FSObjects` 差异较大，直接回植后会有大量编译与行为缺口。

应对：先以“编译闭环”作为第一阶段目标，再逐步补齐运行时行为。

### 10.2 类型断言风险

风险：主干中大量 `objectAPI.(*erasureServerPools)` 假设会在 `fs` 模式下直接失败。

应对：系统检索并逐项改造成能力判断或 `switch` 分支。

### 10.3 元数据兼容风险

风险：当前新增功能需要的信息在旧 `fs.json` 中不存在。

应对：优先运行时补齐，必要时新增独立辅助元数据，不直接破坏旧格式。

### 10.4 行为差异风险

风险：某些当前主干功能天然面向纠删码后端，无法在 `fs` 中等价复现。

应对：定义清晰的降级策略，并在接口与日志中明确反馈。

## 11. 验收标准

满足以下条件时，认为恢复工作达到目标：

1. `minio server PATH` 在空目录上默认以 `fs` 模式启动。
2. 旧版 `fs` 数据目录可直接被当前构建识别并启动。
3. 基础 S3 API 与 multipart 在 `fs` 模式下可用。
4. IAM、桶策略、桶元数据等系统关键路径可用。
5. 管理面、metrics、scanner 等不会因后端为 `fs` 而发生崩溃。
6. 不适用能力能稳定降级，并有明确行为。

## 12. 待实现清单摘要

1. 回植 `cmd/format-fs.go` 与相关测试。
2. 回植 `cmd/fs-v1*.go`、`cmd/fs-tree-walk-pool.go` 与相关测试。
3. 恢复 `cmd/setup-type.go` 中的 `FSSetupType`。
4. 修改 `cmd/server-main.go` 中单路径 `newObjectLayer()` 判定。
5. 恢复测试基础设施中的 FS 后端准备逻辑。
6. 系统清理 `cmd/` 下所有对 `erasure` 后端的直接假设。

## 13. 结论

本次恢复采用“旧版 `fs` 核心回植 + 当前主干适配层”的方案。该方案不是最省改动的路径，但最符合目标：既保留旧版 `fs` 的格式与运行语义，又让当前版本能够在单盘 `fs` 模式下以稳定、可维护的方式继续工作。
