# OpenList Drive New · 项目交接

2026-12-29 · [项目要求](AGENTS.md) · [P0 到 P2 待办与验收](docs/ROADMAP.md) · [Glass 功能对照](docs/GLASS_COMPARISON.md) · [备份、恢复与故障处理](docs/P0_RECOVERY.md)

**P0 六项均已有代码，整阶段仍待实机验收。** 本轮在 `main` 基线 [fb23dd7](https://github.com/fufh28ncf29/openlist_drive_new/tree/fb23dd7) 上继续推进 **P0-03**（旧书签可逆 CFI 映射、真实旧库字段变体、跨库重复范围与冲突核对、模拟掉电 WAL 重启与浏览器回归）。现有四端测试包 [v0.3.0-device.6](https://github.com/fufh28ncf29/openlist_drive_new/releases/tag/v0.3.0-device.6) 来自 `7b8d7d8`，不含近期 P0 改动。本轮未打包、未发布 Release，Android 长期签名继续暂缓。

## 本轮交付

| 编号 | 可以核对的行为 | 下一项验收 |
| --- | --- | --- |
| [P0-01](docs/ROADMAP.md#p0-01) | iOS 新旧沙盒路径预检、坏库保护、启动阶段与 Go 堆采样、登录前诊断导出 | Android、iPhone、iPad、LiveContainer 无外部服务器冷启动和恢复，采集系统峰值 |
| [P0-02](docs/ROADMAP.md#p0-02) | 官方 JSON 导入按源盘依赖排序，检查已加载状态。失败项独立重试。缓存可单改，配置回退后读回核验 | 真实授权过期、WebDAV 与 Crypt 重启后列目录 |
| [P0-03](docs/ROADMAP.md#p0-03) | New 站点资料加密导出、预览明细（`reasons`）、EPUB 版本绑定、同范围目录去重、事务恢复与一次撤销；Glass 单/多库离线转换兼容 `movie`/`tv`/`video_personal`、`gallery_settings`、`photo_sources`、v1/v2 `book_highlights`、`bookmarks_json`、UUID 大小写、跨库冲突撤回与原子输出；Go 可逆 EPUB CFI 校验映射（未确认绝不猜测写入）及模拟掉电 WAL/截断重启测试 | 隔离目录下用真实旧设备 `metadata.db` / `glass-engine.db` 核对前后数量与路径，以及四端实机导入与阅读验收 |
| [P0-04](docs/ROADMAP.md#p0-04) | mpv、Media3、AVPlayer 进度桥，按播放会话和文件版本保存，旧流撤销与到期提示 | 移动端实际应用编译与播放、弱网、大于 2 GiB 原片及四端续播误差 |
| [P0-05](docs/ROADMAP.md#p0-05) | 空侧与批量删除保护，缺页拒绝，上传前缀校验，强 ETag 断流续读。个人资料按站点路径映射 | 跨进程下载重启恢复、掉电分片校验、离线全范围并发与双机回放 |
| [P0-06](docs/ROADMAP.md#p0-06) | 按行虚拟化、年月输入、双指调大小、分页去重与保留已加载结果。失败扫描保留上次相册 | 实机折叠与旋转、焦点及选区、真实万项库性能 |

## 回归证据

### 本轮 P0-03 本地验证（Linux x64，基于 `fb23dd7` 之上的本轮改动）

- **编译与静态检查**：Go `gofmt -l .` 无未格式化文件，`go mod tidy -diff` 无差异，`go vet ./...` 通过；交叉编译验证 `CGO_ENABLED=0 GOOS=windows GOARCH=amd64 ./cmd/drive-sidecar`、`GOOS=darwin GOARCH=arm64 ./cmd/drive-sidecar`、`go build -tags drive_cgo -buildmode=c-archive ./mobile/cbridge`、`go build -tags openlist_embedded ./mobile` 均通过；前端 `npm ci && npm run build`（含 `tsc --noEmit` 与 `vite build`）通过。
- **单元、竞态与模拟服务回归**：
  - `python3 -m unittest discover -s packaging -v`：11 项全部通过（覆盖 WAL 截断尾恢复、热回滚日志拒绝、EPUB CFI 语法校验、Glass v1/v2/Windows/macOS 字段变体、`gallery_settings`、UUID 大小写、跨库去重与冲突撤回、原子写入及权限校验）。
  - `cd backend && go test ./... && go test -race ./... && go test -tags openlist_embedded ./internal/store`：全部包通过（新增 `books/cfi_test.go` 双向往返与 16 类非法/未确认 CFI 拒绝、`store/profile_test.go` 重复范围/未确认 CFI 存储层拦截/模拟掉电 WAL 无 `-shm` 与截断尾重启、`runtime/profile_test.go` 真实 EPUB 核验、文件变更致令牌失效、Python 转换器输出直通导入及重启恢复）。
  - `cd frontend && npm test`（Chrome + FFmpeg 样片）：18/18 项 Playwright 回归全部通过（新增 `Glass EPUB CFI bookmarks, duplicate scope check, reader restore and atomic undo`，验证 EPUB 上传扫描、预览明细 `CFI 未确认章节`/`文件未索引`/`重复媒体目录`、恢复后自动打开第二章与旧书签展示、以及原子撤销）。
- **真实内核 / 打包 / 实机**：本轮未重新打包、未运行远端 CI 真实内核工作流（`embedded.yml`、`native.yml`）与四端实机验收；以下保留上轮 `b2217e7` / `7d32cab` 历史 CI 证据作基线参考。

### 上轮基线 CI 证据（`b2217e7` / `7d32cab`）

- [后端](https://github.com/fufh28ncf29/openlist_drive_new/actions/runs/52517699557) · `b2217e7`。Go 格式、单元与竞态、静态检查和入口验证均通过。
- [真实内核与浏览器](https://github.com/fufh28ncf29/openlist_drive_new/actions/runs/52517699565) · `b2217e7`。TestLinkedCore、TypeScript、3 项联调、17 项浏览器回归通过。
- [媒体集成](https://github.com/fufh28ncf29/openlist_drive_new/actions/runs/52517699832) · `b2217e7`。[桌面播放工具](https://github.com/fufh28ncf29/openlist_drive_new/actions/runs/52514020656) · `7d32cab`，覆盖 Windows 与 macOS 样片。[平台适配](https://github.com/fufh28ncf29/openlist_drive_new/actions/runs/52515517100) · `29f0b23`。
- [原生宿主](https://github.com/fufh28ncf29/openlist_drive_new/actions/runs/52514020708) · `7d32cab`。Windows、macOS、Android 和 iOS 四项原生宿主检查全部通过。Android 原生检查覆盖 JNI 符号，Media3 Java 的完整应用编译需单独验证。

### 可复现检查

用 [AGENTS.md](AGENTS.md) 中的命令运行完整检查。单独复核 P0-03 时，从仓库根目录执行以下命令。所有测试均使用合成数据和临时目录。

```sh
python3 -m unittest discover -s packaging -v
(cd backend && go test -race ./internal/media/books ./internal/store ./internal/transport/httpapi)
(cd backend && go test -race -run 'TestProfileGlass|TestGlassConverter|TestAlbumTimeoutKeepsLastSnapshot|TestTwoDeviceReplication|TestSyncPreviewConflictAndDeletion' ./internal/runtime)
(cd frontend && npm run build && npx playwright test -g "Glass EPUB CFI bookmarks")
```

[真实内核工作流](.github/workflows/embedded.yml) 固定上游源码后启动隔离服务。联调用例在 [linked.spec.ts](frontend/tests/linked.spec.ts)，相册布局和 Glass CFI 书签恢复在 [drive.spec.ts](frontend/tests/drive.spec.ts)。保留数据、禁用自动删除、回退到上次可用客户端是实测失败时的优先措施。测试前使用独立配置目录，避免不同版本共用正在写入的 SQLite 文件。

## 接手顺序

先核对 main 和本地修改，按 [恢复手册](docs/P0_RECOVERY.md) 建隔离样例。没有设备时下一步继续 **P0-05** 的跨进程下载续传、分片校验与双机全范围离线冲突恢复。有设备时优先 **P0-01**，随后验证 **P0-03** 真实旧库及播放、相册。保留上次稳定客户端和原始数据库。需要回退时先撤销未修改的新增资料，挂载单独核对，迁移报告与旧库保存在本机。不要用旧版应用的数据目录做破坏性测试。

架构、第三方复用和交付约束见 [AGENTS.md](AGENTS.md)。运行接口变化见 [API_SPEC.md](backend/API_SPEC.md)，原生联调方式见 [NATIVE.md](docs/NATIVE.md)。