# Bug Reproduction

## 包的性质

当前 test_model_fix 保存的是被测模型修复后的结果源码，不是初始含 Bug 源码。要复现原始缺陷，必须检出下面固定的 parent SHA；不要在当前修复结果源码上期待重新出现修复前失败。生成系统使用的可信验证补丁和完整验证日志仅在本地留存，不提交到结果分支。

## 问题现象

报关申报撞上舱单版本冲突时返回成功，帮我修一下。

现象：

1. 报关行读到舱单版本 v1 后开始申报，期间航线运营把一笔订舱改港了，舱单版本被推进。报关行按 v1 提交申报，接口返回成功、error 是 nil，还把舱单对象一并返回。
2. 但系统其实已经按失败恢复流程处理了：舱单回滚到最近一次已确认快照、状态变成 frozen，航次的装船也被冻结（ManifestFrozen=true），并且给航线运营和报关行都发了 manifest_conflict 通知。也就是说「返回成功」跟实际状态完全相反。
3. 报关行侧因为拿到 nil 错误，以为申报已受理，就不再走双方确认解冻流程；后面所有操作（再申报、重新准备舱单）全被冻结挡住，报错内容却跟这次申报无关，现场很难对上。
4. 调用方本来是用哨兵错误判断「版本冲突、需要走双确认恢复」的，现在这条分支永远进不去。
5. 按当前版本号正常申报是好的（锁定截关时间、舱单变 confirmed、航次不冻结）；申报不存在的航次返回 not found 也是好的。

复现：准备舱单并按当前版本申报一次，然后申请并应用一笔改港把舱单版本推进，再用旧版本号申报一次，看返回的 error 和航次冻结状态。

期望行为：
- 按过期版本号申报必须返回失败，并且这个失败能被调用方用「版本冲突」哨兵错误识别出来（errors.Is 可匹配），不需要比错误字符串；
- 失败时仍要把回滚后的舱单一并返回，舱单状态为 frozen、版本回到已确认快照的版本，航次装船处于冻结；
- 冻结之后继续申报、重新准备舱单都要继续失败，直到航线运营与报关行双方确认后解冻；
- 按当前版本号申报成功、申报未知航次返回 not found 这两条行为保持不变。

仓库里已有的测试能覆盖到这个行为。修完请保证 go test -timeout=120s -count=1 ./... 全绿。

## 含 Bug 版本

- 仓库：11DingKing/go-a1047b-t012-03
- 仓库地址：https://github.com/11DingKing/go-a1047b-t012-03.git
- parent SHA：4ecc155bd0e2ee7789c32ea588ea3085e3c64906

## 复现步骤

```bash
git clone -- https://github.com/11DingKing/go-a1047b-t012-03.git bug-repro
cd bug-repro
git checkout --detach 4ecc155bd0e2ee7789c32ea588ea3085e3c64906
go test -timeout=120s ./internal/service/ -run "^TestDeclareCustoms" -count=1 -v
```

## 双架构完整错误信息

### linux/amd64

- 容器内复现预期退出码：1
- 容器内复现实际退出码：1

stdout：

```text
$ go test -timeout=120s ./internal/service/ -run "^TestDeclareCustoms" -count=1 -v
=== RUN   TestDeclareCustomsReportsVersionConflict
    declare_conflict_test.go:52: declaring against a stale version must fail, got manifest &{VoyageID:V1 Version:1 Status:frozen Entries:[{BookingID:BKG-1 ForwarderID:F1 CargoCategory:power_battery TEU:1}] Cutoff:2026-03-25 08:00:00 +0000 UTC RouteOpsConfirmed:false CustomsConfirmed:false LastConfirmedSnapshot:0x12fd409e0460} with nil error
--- FAIL: TestDeclareCustomsReportsVersionConflict (0.00s)
=== RUN   TestDeclareCustomsAfterConflictKeepsReportingFrozen
    declare_conflict_test.go:83: first stale declaration must fail
--- FAIL: TestDeclareCustomsAfterConflictKeepsReportingFrozen (0.00s)
=== RUN   TestDeclareCustomsSucceedsOnCurrentVersion
--- PASS: TestDeclareCustomsSucceedsOnCurrentVersion (0.00s)
=== RUN   TestDeclareCustomsOnUnknownVoyageIsNotFound
--- PASS: TestDeclareCustomsOnUnknownVoyageIsNotFound (0.00s)
FAIL
FAIL	arcticexpress/internal/service	0.029s
FAIL

```

stderr：

```text
(empty)
```

### linux/arm64

- 容器内复现预期退出码：1
- 容器内复现实际退出码：1

stdout：

```text
$ go test -timeout=120s ./internal/service/ -run "^TestDeclareCustoms" -count=1 -v
=== RUN   TestDeclareCustomsReportsVersionConflict
    declare_conflict_test.go:52: declaring against a stale version must fail, got manifest &{VoyageID:V1 Version:1 Status:frozen Entries:[{BookingID:BKG-1 ForwarderID:F1 CargoCategory:power_battery TEU:1}] Cutoff:2026-03-25 08:00:00 +0000 UTC RouteOpsConfirmed:false CustomsConfirmed:false LastConfirmedSnapshot:0x7f9a9b55c4d0} with nil error
--- FAIL: TestDeclareCustomsReportsVersionConflict (0.00s)
=== RUN   TestDeclareCustomsAfterConflictKeepsReportingFrozen
    declare_conflict_test.go:83: first stale declaration must fail
--- FAIL: TestDeclareCustomsAfterConflictKeepsReportingFrozen (0.00s)
=== RUN   TestDeclareCustomsSucceedsOnCurrentVersion
--- PASS: TestDeclareCustomsSucceedsOnCurrentVersion (0.00s)
=== RUN   TestDeclareCustomsOnUnknownVoyageIsNotFound
--- PASS: TestDeclareCustomsOnUnknownVoyageIsNotFound (0.00s)
FAIL
FAIL	arcticexpress/internal/service	0.001s
FAIL

```

stderr：

```text
(empty)
```

## 通过条件

通过标准（bugfix）：
1. 定向复现命令在修复后全部通过：
   go test -timeout=120s ./internal/service/ -run "^TestDeclareCustoms" -count=1 -v
2. 全量回归通过：go test -timeout=120s -count=1 ./...（本仓库全量可跑，未做范围收敛）
3. go build ./... 与 go vet ./... 均为 exit 0
4. linux/amd64 与 linux/arm64 两个架构下上述命令均通过
5. 断言的是公开行为：过期版本申报返回非 nil 错误且 errors.Is 可匹配到版本冲突哨兵（断言错误链与 sentinel，不断言错误文本），同时返回回滚后的舱单（状态 frozen、版本回退）与航次冻结标志；覆盖「冻结后继续申报/重新准备继续失败、双确认后解冻」「按当前版本申报成功」「未知航次 not found」三条对照
6. 不得通过修改或跳过测试、放宽断言使结果变绿
