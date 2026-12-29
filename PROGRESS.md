# OpenList Drive New · 项目交接

2026-12-29 · [项目要求](AGENTS.md) · [P0 到 P2 待办与验收](docs/ROADMAP.md) · [Glass 功能对照](docs/GLASS_COMPARISON.md) · [备份、恢复与故障处理](docs/P0_RECOVERY.md)

**P0 六项共享代码与自动化回归已全部完成，整阶段仍待实机验收。** 本轮在 `main` 基线 [59512db](https://github.com/fufh28ncf29/openlist_drive_new/tree/59512db)（PR #1，完成 P0-03 且 4/4 CI 通过）上收口 **P0-05**（跨进程下载断点续传、分片掉电前缀校验、全 7 范围双机离线并发与冲突恢复、待推送 scope 移除保护与前端实时刷新）、**P0-04**（10→40 分钟跨重启续播、换片/退出/到期/版本变更撤销、无 Range 源拒收分段与内置预览回退回归）与 **P0-02**（失败初始化已保存行恢复防重复、单改缓存保凭据回归）。现有四端测试包 [v0.3.0-device.6](https://github.com/fufh28ncf29/openlist_drive_new/releases/tag/v0.3.0-device.6) 来自 `7b8d7d8`，不含近期 P0 改动。本轮未打包、未发布 Release，Android 长期签名继续暂缓。

## 本轮交付

| 编号 | 可以核对的行为 | 下一项验收 |
| --- | --- | --- |
| [P0-01](docs/ROADMAP.md#p0-01) | iOS 新旧沙盒路径预检、坏库保护、启动阶段与 Go 堆采样、登录前诊断导出 | Android、iPhone、iPad、LiveContainer 无外部服务器冷启动和恢复，采集系统峰值 |
| [P0-02](docs/ROADMAP.md#p0-02) | 官方 JSON 导入按源盘依赖排序，检查已加载状态；失败项独立重试；初始化失败读回已存行防重复；单改缓存保留原凭据，配置回退后读回核验 | 真实授权过期、WebDAV 与 Crypt 重启后列目录 |
| [P0-03](docs/ROADMAP.md#p0-03) | New 站点资料加密导出、预览明细（`reasons`）、EPUB 版本绑定、同范围目录去重、事务恢复与一次撤销；Glass 单/多库离线转换兼容 `movie`/`tv`/`video_personal`、`gallery_settings`、`photo_sources`、v1/v2 `book_highlights`、`bookmarks_json`、UUID 大小写、跨库冲突撤回与原子输出；Go 可逆 EPUB CFI 校验映射（未确认绝不猜测写入）及模拟掉电 WAL/截断重启测试 | 隔离目录下用真实旧设备 `metadata.db` / `glass-engine.db` 核对前后数量与路径，以及四端实机导入与阅读验收 |
| [P0-04](docs/ROADMAP.md#p0-04) | mpv、Media3、AVPlayer 进度桥，按播放会话和文件版本保存；已自动化验证 10→40 分钟跨重启续播（偏差 0ms ≤ 3s）、换片/退出/TTL 到期/版本变更撤销、播放异常回退内置预览及无 Range 源拒收分段（416 且不虚标 `Accept-Ranges: bytes`） | 移动端与桌面真机播放 MKV/HEVC/多音轨/字幕、弱网、大于 2 GiB 原片及四端实机续播误差 |
| [P0-05](docs/ROADMAP.md#p0-05) | 空侧与批量删除保护，缺页拒绝；强 ETag 跨进程下载断点续传（`.drive-dl-*.part` + SQLite 前缀 SHA-256 + 未提交尾截断 + 远端变更冲突清理 + 取消自动清理）；分片上传每片摘要持久化与重启/掉电前缀复核；全 7 范围（含可逆 EPUB CFI 书签）双机离线并发 LWW、墓碑删除、未索引阻断恢复、待推送 scope 保护及前端实时刷新 | 同一真实云盘账号两台物理设备的断网、弱网、杀进程与掉电实测 |
| [P0-06](docs/ROADMAP.md#p0-06) | 按行虚拟化、年月输入、双指调大小、分页去重与保留已加载结果。失败扫描保留上次相册 | 实机折叠与旋转、焦点及选区、真实万项库性能 |

## 回归证据

### 本轮 P0 收口本地验证（Linux x64，基于 `59512db` 之上的本轮改动）

- **编译与静态检查**：Go `gofmt -l .` 无未格式化文件，`go mod tidy -diff` 无差异，`go vet ./...` 通过；交叉编译验证 `CGO_ENABLED=0 GOOS=windows GOARCH=amd64 ./cmd/drive-sidecar`、`GOOS=darwin GOARCH=arm64 ./cmd/drive-sidecar`、`go build -tags drive_cgo -buildmode=c-archive ./mobile/cbridge`、`go build -tags openlist_embedded ./mobile` 均通过；前端 `npm run build`（含 `tsc --noEmit` 与 `vite build`）通过。
- **单元、竞态与模拟服务回归**：
  - `python3 -m unittest discover -s packaging -v`：全部通过（含 Python 3.9 语法检查）。
  - `cd backend && go test ./... && go test -race ./... && go test -tags openlist_embedded ./internal/store`：全部包通过（新增 `transfer/resume_test.go` 跨进程下载续传/尾截断/损坏回退/ETag 冲突/弱 ETag 保护/取消清理与上传掉电前缀校验、`openlist/recovery_test.go` 失败初始化读回防重复与单改缓存保凭据、`store/store_test.go` 并发取消请求不毒化单 SQLite 连接、`runtime/sync_test.go` 跨重启下载续传与取消、HTTP 上传掉电恢复与损坏拦截、全 7 范围双机离线并发 LWW/墓碑/未索引游标阻断恢复、`runtime/player_test.go` 10→40 分钟跨重启续播/换片/退出/TTL 到期/播放错误回退/文件变更 410/无 Range 源 416）。
  - `cd frontend && npm test`（Chrome + FFmpeg 样片）：19/19 项 Playwright 回归全部通过（新增 `cross-device metadata sync covers all 7 scopes, guards pending scopes and writes deltas`，覆盖全部 7 范围配置、实时待处理计数更新、待推送期间取消范围被 409 拦截、同步落盘 `drive-meta-*.json`）。
- **真实内核 / 打包 / 实机**：本轮未重新打包或发布 Release；PR 合并后由远端 GitHub Actions 运行 `Backend checks`、`Linked OpenList`、`Media integration`、`Platform adapters`。四端真机与真实旧设备生产库仍标注为 `待实机`。

### 已合并基线 CI 证据（`59512db` PR #1 与 `b2217e7` / `7d32cab`）

- PR #1（`59512db`，P0-03 收口）：[Backend checks](https://github.com/fufh28ncf29/openlist_drive_new/actions/runs/52535060622)、[Linked OpenList](https://github.com/fufh28ncf29/openlist_drive_new/actions/runs/52535060584)、[Media integration](https://github.com/fufh28ncf29/openlist_drive_new/actions/runs/52535060632)、[Platform adapters](https://github.com/fufh28ncf29/openlist_drive_new/actions/runs/52535060626) 4/4 全部通过。
- 早期原生宿主与桌面播放工具基线（`7d32cab`）：[桌面播放工具](https://github.com/fufh28ncf29/openlist_drive_new/actions/runs/52514020656)（覆盖 Windows 与 macOS 样片）、[原生宿主](https://github.com/fufh28ncf29/openlist_drive_new/actions/runs/52514020708)（Windows、macOS、Android JNI、iOS 静态库四项原生宿主检查全部通过；Android Media3 Java 完整应用编译仍需单独验证）。

### 可复现检查

用 [AGENTS.md](AGENTS.md) 中的命令运行完整检查。单独复核本轮 P0-05 / P0-04 / P0-02 时，从仓库根目录执行以下命令。所有测试均使用合成数据和临时目录。

```sh
python3 -m unittest discover -s packaging -v
(cd backend && go test -race ./internal/transfer ./internal/openlist ./internal/jobs ./internal/sync ./internal/transport/httpapi)
(cd backend && go test -race -run 'TestCrossRestartTransferResumeAndCancel|TestUploadPowerLossRecoveryHTTP|TestFullScopeOfflineConcurrentReplication|TestNativePlayer' ./internal/runtime)
(cd frontend && npm run build && npx playwright test -g "cross-device metadata sync covers all 7 scopes")
```

[真实内核工作流](.github/workflows/embedded.yml) 固定上游源码后启动隔离服务。联调用例在 [linked.spec.ts](frontend/tests/linked.spec.ts)，相册布局、Glass CFI 书签恢复和跨设备 7 范围同步在 [drive.spec.ts](frontend/tests/drive.spec.ts)。保留数据、禁用自动删除、回退到上次可用客户端是实测失败时的优先措施。测试前使用独立配置目录，避免不同版本共用正在写入的 SQLite 文件。

## 接手顺序

先核对 main 和本地修改，按 [恢复手册](docs/P0_RECOVERY.md) 建隔离样例。P0 六项的共享代码与自动化回归已全部完成：没有设备时下一步进入 **P1-01**（或按用户指定的 P1 编号）；有设备时优先 **P0-01**，随后验证 **P0-03** 真实旧库及 **P0-02 / P0-04 / P0-05 / P0-06** 实机项。保留上次稳定客户端和原始数据库。需要回退时先撤销未修改的新增资料，挂载单独核对，迁移报告与旧库保存在本机。不要用旧版应用的数据目录做破坏性测试。

架构、第三方复用和交付约束见 [AGENTS.md](AGENTS.md)。运行接口变化见 [API_SPEC.md](backend/API_SPEC.md)，原生联调方式见 [NATIVE.md](docs/NATIVE.md)。