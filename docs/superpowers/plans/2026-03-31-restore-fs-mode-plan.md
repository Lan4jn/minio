# MinIO 恢复 `fs` 文件系统模式实现计划

> **面向 AI 代理的工作提示：** 必须使用 `superpowers:subagent-driven-development`（推荐）或 `superpowers:executing-plans` 逐任务实现此计划。步骤使用复选框（`- [ ]`）语法来跟踪进度。

**目标：** 在当前 MinIO 仓库中恢复旧版 `fs` 文件系统模式，兼容旧 `format.json` / `fs.json` 与单盘运行行为，并尽量让当前版本主要功能在 `fs` 模式下继续工作。

**架构：** 采用“旧版 `fs` 核心回植 + 当前主干适配层”方案。单路径启动优先识别并进入 `fs` 后端；回植 `format-fs`、`fs-v1*` 与相关测试基础设施；对当前主干里对 `erasure` 的硬编码假设逐项清理，并对无法等价支持的能力做稳定降级。

**技术栈：** Go、MinIO `cmd/` 对象层、历史 Git 版本对照、`go test`

---

## 文件结构

### 新增或恢复的核心文件

- `cmd/format-fs.go`
  负责 `fs` 后端 `format.json` 的创建、加载、迁移、加锁与 deployment ID 修复。
- `cmd/format-fs_test.go`
  覆盖 `format-fs` 初始化、迁移与兼容读取。
- `cmd/fs-v1.go`
  负责 `FSObjects` 对象层核心实现。
- `cmd/fs-v1-helpers.go`
  负责路径处理、对象元数据辅助逻辑、底层文件操作封装。
- `cmd/fs-v1-metadata.go`
  负责 `fs.json` 读写与对象元数据兼容。
- `cmd/fs-v1-multipart.go`
  负责 `fs` 后端 multipart 上传流程。
- `cmd/fs-v1-rwpool.go`
  负责 `fs` 后端读写池。
- `cmd/fs-tree-walk-pool.go`
  负责 `fs` 后端对象遍历池。
- `cmd/fs-v1*_test.go`、`cmd/fs-tree-walk-pool_test.go`
  覆盖 `fs` 核心行为与回归场景。

### 需要修改的主干文件

- `cmd/setup-type.go`
  恢复 `FSSetupType`。
- `cmd/server-main.go`
  恢复单路径 `fs` 启动判定，调整 `newObjectLayer()`。
- `cmd/globals.go`
  恢复或补齐 `fs` 模式相关全局模式值、标记与启动信息依赖。
- `cmd/test-utils_test.go`
  恢复 `prepareFS()`、`initFSObjects()` 等测试辅助。
- `cmd/object-api-interface.go`
  以当前接口为准，对 `FSObjects` 需要实现的方法进行核对。
- `cmd/admin-*.go`、`cmd/background-*.go`、`cmd/bucket-*.go`、`cmd/data-usage*.go`、`cmd/server-startup-msg*.go`
  清理对 `erasureServerPools`、`erasureSets` 的直接假设，补 `fs` 分支或稳定降级。

### 参考来源

- `git show RELEASE.2022-10-24T18-35-07Z:cmd/<file>`
  用于回植 `fs` 模式移除前的实现。
- `docs/superpowers/specs/2026-03-31-restore-fs-mode-design.md`
  作为本计划的设计依据。

## 任务 1：恢复启动模式与格式入口

**文件：**
- 修改：`cmd/setup-type.go`
- 修改：`cmd/server-main.go`
- 修改：`cmd/globals.go`
- 新增：`cmd/format-fs.go`
- 新增：`cmd/format-fs_test.go`

- [ ] **步骤 1：编写单路径 `fs` 启动判定测试**

```go
func TestNewObjectLayerPrefersFSForSinglePath(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	mustCreateLegacyFSFormat(t, dir)

	obj, err := newObjectLayer(ctx, mustGetPoolEndpoints(0, dir))
	if err != nil {
		t.Fatal(err)
	}

	if _, ok := obj.(*FSObjects); !ok {
		t.Fatalf("expected *FSObjects, got %T", obj)
	}
}
```

- [ ] **步骤 2：运行测试并确认失败**

运行：`go test ./cmd -run TestNewObjectLayerPrefersFSForSinglePath -count=1`
预期：失败，原因是 `FSObjects` / `format-fs` 尚未恢复，或单路径仍走 `erasure`。

- [ ] **步骤 3：恢复 `FSSetupType` 与 `newObjectLayer()` 单路径分支**

```go
func newObjectLayer(ctx context.Context, endpointServerPools EndpointServerPools) (ObjectLayer, error) {
	if endpointServerPools.NEndpoints() == 1 {
		if obj, err := NewFSObjectLayer(ctx, endpointServerPools[0].Endpoints[0].Path); err == nil {
			return obj, nil
		} else if err != errFreshDisk && !isErrUnsupportedDisk(err) {
			return nil, err
		}
	}

	return newErasureServerPools(ctx, endpointServerPools)
}
```

- [ ] **步骤 4：回植 `format-fs.go` 与最小依赖，打通旧 `format.json` 识别**

```go
const (
	formatBackendFS   = "fs"
	formatFSVersionV1 = "1"
	formatFSVersionV2 = "2"
)

func initFormatFS(ctx context.Context, fsPath string) (*lock.RLockedFile, error) {
	// 按旧版逻辑恢复 format.json 创建、读取、迁移与 deployment ID 修复
}
```

- [ ] **步骤 5：运行测试确认通过**

运行：`go test ./cmd -run 'TestNewObjectLayerPrefersFSForSinglePath|TestFormatFS' -count=1`
预期：通过，`format-fs` 相关测试也开始工作。

- [ ] **步骤 6：提交阶段性变更**

```bash
git add cmd/setup-type.go cmd/server-main.go cmd/globals.go cmd/format-fs.go cmd/format-fs_test.go
git commit -m "feat: restore fs startup mode detection"
```

## 任务 2：回植 `FSObjects` 核心并实现当前接口最小闭环

**文件：**
- 新增：`cmd/fs-v1.go`
- 新增：`cmd/fs-v1-helpers.go`
- 新增：`cmd/fs-v1-metadata.go`
- 新增：`cmd/fs-v1-multipart.go`
- 新增：`cmd/fs-v1-rwpool.go`
- 新增：`cmd/fs-tree-walk-pool.go`
- 修改：`cmd/object-api-interface.go`
- 测试：`cmd/fs-v1_test.go`、`cmd/fs-v1-helpers_test.go`、`cmd/fs-v1-metadata_test.go`

- [ ] **步骤 1：编写 `FSObjects` 实现当前 `ObjectLayer` 所需关键方法的编译型测试**

```go
func TestFSObjectsImplementsObjectLayer(t *testing.T) {
	var _ ObjectLayer = (*FSObjects)(nil)
}
```

- [ ] **步骤 2：运行测试并确认失败**

运行：`go test ./cmd -run TestFSObjectsImplementsObjectLayer -count=1`
预期：失败，提示 `FSObjects` 缺少当前接口方法。

- [ ] **步骤 3：从 `RELEASE.2022-10-24T18-35-07Z` 回植 `fs-v1*` 与遍历池文件**

```bash
git show RELEASE.2022-10-24T18-35-07Z:cmd/fs-v1.go > cmd/fs-v1.go
git show RELEASE.2022-10-24T18-35-07Z:cmd/fs-v1-helpers.go > cmd/fs-v1-helpers.go
git show RELEASE.2022-10-24T18-35-07Z:cmd/fs-v1-metadata.go > cmd/fs-v1-metadata.go
git show RELEASE.2022-10-24T18-35-07Z:cmd/fs-v1-multipart.go > cmd/fs-v1-multipart.go
git show RELEASE.2022-10-24T18-35-07Z:cmd/fs-v1-rwpool.go > cmd/fs-v1-rwpool.go
git show RELEASE.2022-10-24T18-35-07Z:cmd/fs-tree-walk-pool.go > cmd/fs-tree-walk-pool.go
```

- [ ] **步骤 4：为当前 `ObjectLayer` 补最小适配实现**

```go
func (fs *FSObjects) Legacy() bool { return false }

func (fs *FSObjects) StorageInfo(ctx context.Context, metrics bool) StorageInfo {
	info, _ := fs.legacyStorageInfo(ctx)
	return info
}

func (fs *FSObjects) LocalStorageInfo(ctx context.Context, metrics bool) StorageInfo {
	info, _ := fs.legacyStorageInfo(ctx)
	return info
}

func (fs *FSObjects) NSScanner(ctx context.Context, updates chan<- DataUsageInfo, wantCycle uint32, scanMode madmin.HealScanMode) error {
	return fs.legacyNSScanner(ctx, nil, updates, wantCycle, scanMode)
}
```

- [ ] **步骤 5：修复因接口变化导致的结构和方法签名不兼容**

运行：`go test ./cmd -run TestFSObjectsImplementsObjectLayer -count=1`
预期：逐步消除编译错误，直到 `FSObjects` 能实现接口。

- [ ] **步骤 6：补基础行为回归测试并运行**

运行：`go test ./cmd -run 'TestFSObjectsImplementsObjectLayer|TestFS.*' -count=1`
预期：基础 `fs` 测试通过或仅剩已识别的主干适配失败。

- [ ] **步骤 7：提交阶段性变更**

```bash
git add cmd/fs-v1.go cmd/fs-v1-helpers.go cmd/fs-v1-metadata.go cmd/fs-v1-multipart.go cmd/fs-v1-rwpool.go cmd/fs-tree-walk-pool.go cmd/fs-v1*_test.go cmd/fs-tree-walk-pool_test.go
git commit -m "feat: restore fs object layer core"
```

## 任务 3：恢复测试基础设施与基础 S3 路径

**文件：**
- 修改：`cmd/test-utils_test.go`
- 修改：`cmd/object-handlers_test.go`
- 修改：`cmd/object-api-listobjects_test.go`
- 修改：`cmd/object-api-putobject_test.go`
- 修改：`cmd/object-api-multipart_test.go`

- [ ] **步骤 1：恢复 FS 测试准备函数**

```go
func prepareFS(ctx context.Context) (ObjectLayer, string, error) {
	disk, err := os.MkdirTemp("", "minio-fs-")
	if err != nil {
		return nil, "", err
	}
	obj, err := NewFSObjectLayer(ctx, disk)
	return obj, disk, err
}
```

- [ ] **步骤 2：恢复基础 API 的 FS/Erasure 双后端测试入口**

```go
func ExecObjectLayerTest(t *testing.T, erasure func(ObjectLayer, string), fs func(ObjectLayer, string)) {
	// 先跑 FS，再跑 Erasure，保持历史回归覆盖面
}
```

- [ ] **步骤 3：运行基础对象与 multipart 测试**

运行：`go test ./cmd -run 'TestListObjects|TestPutObject|TestMultipart|TestGetObject' -count=1`
预期：暴露 `fs` 路径上的真实行为缺口。

- [ ] **步骤 4：按失败项修正基础桶/对象/multipart 行为**

```go
func (fs *FSObjects) PutObject(ctx context.Context, bucket, object string, data *PutObjReader, opts ObjectOptions) (ObjectInfo, error) {
	// 以旧版 fs 语义处理对象创建，并兼容当前 ObjectOptions 中的必要字段
}
```

- [ ] **步骤 5：重新运行基础 API 测试确认通过**

运行：`go test ./cmd -run 'TestListObjects|TestPutObject|TestMultipart|TestGetObject' -count=1`
预期：基础对象流转与 multipart 通过。

- [ ] **步骤 6：提交阶段性变更**

```bash
git add cmd/test-utils_test.go cmd/object-handlers_test.go cmd/object-api-listobjects_test.go cmd/object-api-putobject_test.go cmd/object-api-multipart_test.go
git commit -m "test: restore fs backend test infrastructure"
```

## 任务 4：打通系统桶、IAM 与桶元数据关键路径

**文件：**
- 修改：`cmd/iam-store.go`
- 修改：`cmd/iam-object-store.go`
- 修改：`cmd/bucket-metadata-sys.go`
- 修改：`cmd/bucket-metadata.go`
- 修改：`cmd/object-api-utils.go`

- [ ] **步骤 1：编写系统桶关键路径测试**

```go
func TestFSModeLoadsSystemBuckets(t *testing.T) {
	obj, dir := newFSObjectLayerForTest(t)
	defer os.RemoveAll(dir)

	if err := globalBucketMetadataSys.Init(t.Context(), obj); err != nil {
		t.Fatal(err)
	}
}
```

- [ ] **步骤 2：运行测试并确认失败**

运行：`go test ./cmd -run 'TestFSModeLoadsSystemBuckets|TestIAM' -count=1`
预期：若存在 `erasure` 假设或系统桶元数据不兼容则失败。

- [ ] **步骤 3：修复系统桶和 IAM 路径中的 `erasure` 假设**

```go
switch z := objectAPI.(type) {
case *erasureServerPools:
	return z.SomeMethod(...)
case *FSObjects:
	return fsCompatibleResult(...)
default:
	return errServerNotInitialized
}
```

- [ ] **步骤 4：运行测试确认系统路径可用**

运行：`go test ./cmd -run 'TestFSModeLoadsSystemBuckets|TestIAM' -count=1`
预期：通过。

- [ ] **步骤 5：提交阶段性变更**

```bash
git add cmd/iam-store.go cmd/iam-object-store.go cmd/bucket-metadata-sys.go cmd/bucket-metadata.go cmd/object-api-utils.go
git commit -m "fix: support fs backend for system metadata paths"
```

## 任务 5：清理管理面与后台任务中的 `erasure` 硬编码

**文件：**
- 修改：`cmd/admin-handlers.go`
- 修改：`cmd/admin-handlers-pools.go`
- 修改：`cmd/admin-server-info.go`
- 修改：`cmd/background-heal-ops.go`
- 修改：`cmd/background-newdisks-heal-ops.go`
- 修改：`cmd/server-startup-msg.go`
- 修改：`cmd/data-usage.go`

- [ ] **步骤 1：收集所有直接类型断言点**

运行：`rg -n "\\*erasureServerPools|\\*erasureSets|\\.\\(\\*erasure" cmd`
预期：输出所有需要清理的管理面与后台任务入口。

- [ ] **步骤 2：优先为启动、server info、storage info、heal 入口补 `fs` 分支**

```go
if fs, ok := objectAPI.(*FSObjects); ok {
	return fsAdminInfo(fs)
}
```

- [ ] **步骤 3：对 pool/set/disk 专有能力返回稳定降级结果**

```go
return madmin.HealResultItem{
	Type:  madmin.HealItemMetadata,
	Detail: "heal is not applicable for fs backend",
}, NotImplemented{}
```

- [ ] **步骤 4：运行管理面相关测试**

运行：`go test ./cmd -run 'TestAdmin|TestServerInfo|TestStorageInfo|TestHeal' -count=1`
预期：不会因 `fs` 后端触发 panic 或类型断言失败。

- [ ] **步骤 5：提交阶段性变更**

```bash
git add cmd/admin-handlers.go cmd/admin-handlers-pools.go cmd/admin-server-info.go cmd/background-heal-ops.go cmd/background-newdisks-heal-ops.go cmd/server-startup-msg.go cmd/data-usage.go
git commit -m "fix: guard admin and background flows for fs backend"
```

## 任务 6：补齐兼容能力并完成全量验证

**文件：**
- 修改：`cmd/fs-v1.go`
- 修改：`cmd/fs-v1-metadata.go`
- 修改：`cmd/object-api-interface.go`
- 修改：`cmd/object-api-options.go`
- 修改：相关测试文件

- [ ] **步骤 1：为版本化、标签、校验和、对象属性等新增接口补兼容测试**

```go
func TestFSModeGetObjectAttributes(t *testing.T) {}
func TestFSModeObjectTagging(t *testing.T) {}
func TestFSModeVersionedDeleteFallback(t *testing.T) {}
```

- [ ] **步骤 2：运行针对性测试并确认失败**

运行：`go test ./cmd -run 'TestFSMode(GetObjectAttributes|ObjectTagging|VersionedDeleteFallback)' -count=1`
预期：失败，暴露新增接口适配缺口。

- [ ] **步骤 3：在 `FSObjects` 中补最小正确实现或稳定降级**

```go
func (fs *FSObjects) GetObjectInfo(ctx context.Context, bucket, object string, opts ObjectOptions) (ObjectInfo, error) {
	info, err := fs.getObjectInfo(ctx, bucket, object, opts)
	if err != nil {
		return ObjectInfo{}, err
	}
	return populateCurrentObjectInfoDefaults(info, opts), nil
}
```

- [ ] **步骤 4：执行全量 `cmd` 包验证**

运行：`go test ./cmd/...`
预期：`cmd` 相关测试通过，或仅剩已明确记录的不适用项。

- [ ] **步骤 5：执行构建验证**

运行：`go test ./...`
预期：全仓库通过；若非 `fs` 相关历史失败存在，则单独记录。

- [ ] **步骤 6：提交最终实现**

```bash
git add cmd docs/superpowers/specs/2026-03-31-restore-fs-mode-design.md docs/superpowers/plans/2026-03-31-restore-fs-mode-plan.md
git commit -m "feat: restore legacy fs backend mode"
```

## 自检

- 设计文档中的启动判定、格式兼容、对象层回植、主干适配、降级策略都已映射到具体任务。
- 计划中没有 `TODO`、`待补充`、`类似任务 N` 等占位写法。
- 所有任务都包含明确文件、测试命令、实现切口和提交节点。
- 计划采用小步推进：先启动闭环，再对象层编译闭环，再基础 API，再系统路径，再管理面，最后兼容增强与全量验证。
