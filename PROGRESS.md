# OpenList Drive New · 项目交接

2026-12-29 · [项目要求](AGENTS.md) · [P0 到 P2 待办与验收](docs/ROADMAP.md) · [Glass 功能对照](docs/GLASS_COMPARISON.md) · [备份、恢复与故障处理](docs/P0_RECOVERY.md)

**P0 六项与 P1-01（应用内后台扩展）的共享代码与自动化回归已全部完成，真机与生产环境仍待实机验收。** 本轮基于已合并且 CI 全绿的 P0 收口基线 `main` [4e3c047](https://github.com/fufh28ncf29/openlist_drive_new/tree/4e3c047)（PR #2）推进并完成 **P1-01**（管理员权限强校验、本机与远端 OpenList 清晰区分、用户与 16 位权限管理与保存前差异复查、管理员防锁死守卫、路径元信息免密回显管理、站点设置脱敏与安全白名单写入、驱动字段帮助说明与授权向导及未支持驱动明确原因）。现有四端测试包 [v0.3.0-device.6](https://github.com/fufh28ncf29/openlist_drive_new/releases/tag/v0.3.0-device.6) 来自 `7b8d7d8`，不含近期 P0 与 P1-01 改动。本轮未打包、未发布 Release，Android 长期签名继续暂缓。

## 本轮交付

| 编号 | 可以核对的行为 | 下一项验收 |
| --- | --- | --- |
| [P1-01](docs/ROADMAP.md#p1-01) | 服务端实时校验 `/api/me` 角色并拦截非管理员（`403`），前端非管理员展示无权提示且不触发后台请求；侧栏默认管理本机内嵌 `local`，远端站点需显式进入并展示远端警示且禁用本地挂载写入；用户编辑先经「权限变更复查」确认差异，硬防停用/删除管理员或当前账号及缩窄管理员基础路径；元信息不回显密码且支持留空保留/显式清除；站点设置自动脱敏私钥/令牌并仅开放白名单可写项；驱动表单展示字段 `help`、授权步骤向导及未支持驱动原因（含 `Local` 沙盒边界） | 四端实机与生产远端 OpenList 站点核对管理员/普通用户切换、真实多用户权限与站点设置持久化 |
| [P0-01](docs/ROADMAP.md#p0-01) | iOS 新旧沙盒路径预检、坏库保护、启动阶段与 Go 堆采样、登录前诊断导出 | Android、iPhone、iPad、LiveContainer 无外部服务器冷启动和恢复，采集系统峰值 |
| [P0-02](docs/ROADMAP.md#p0-02) | 官方 JSON 导入按源盘依赖排序，检查已加载状态；失败项独立重试；初始化失败读回已存行防重复；单改缓存保留原凭据，配置回退后读回核验 | 真实授权过期、WebDAV 与 Crypt 重启后列目录 |
| [P0-03](docs/ROADMAP.md#p0-03) | New 站点资料加密导出、预览明细（`reasons`）、EPUB 版本绑定、同范围目录去重、事务恢复与一次撤销；Glass 单/多库离线转换兼容多平台表结构与跨库冲突撤回；Go 可逆 EPUB CFI 校验映射与模拟掉电 WAL/截断重启测试 | 隔离目录下用真实旧设备 `metadata.db` / `glass-engine.db` 核对前后数量与路径，以及四端实机导入与阅读验收 |
| [P0-04](docs/ROADMAP.md#p0-04) | mpv、Media3、AVPlayer 进度桥，按播放会话和文件版本保存；已自动化验证 10→40 分钟跨重启续播（偏差 0ms ≤ 3s）、换片/退出/TTL 到期/版本变更撤销、播放异常回退内置预览及无 Range 源拒收分段（416） | 移动端与桌面真机播放 MKV/HEVC/多音轨/字幕、弱网、大于 2 GiB 原片及四端实机续播误差 |
| [P0-05](docs/ROADMAP.md#p0-05) | 空侧与批量删除保护，缺页拒绝；强 ETag 跨进程下载断点续传（前缀 SHA-256 + 尾截断 + 冲突/取消清理）；分片上传每片摘要持久化与掉电前缀复核；全 7 范围双机离线并发 LWW、墓碑删除、未索引阻断恢复、待推送 scope 保护及前端实时刷新 | 同一真实云盘账号两台物理设备的断网、弱网、杀进程与掉电实测 |
| [P0-06](docs/ROADMAP.md#p0-06) | 按行虚拟化、年月输入、双指调大小、分页去重与保留已加载结果。失败扫描保留上次相册 | 实机折叠与旋转、焦点及选区、真实万项库性能 |

## 回归证据

### 本轮 P1-01 本地验证（Linux x64，基于 `4e3c047` 之上的本轮改动）

- **编译与静态检查**：Go `gofmt -l .` 无未格式化文件，`go mod tidy -diff` 无差异，`go vet ./...` 通过；交叉编译验证 `CGO_ENABLED=0 GOOS=windows GOARCH=amd64 ./cmd/drive-sidecar`、`GOOS=darwin GOARCH=arm64 ./cmd/drive-sidecar`、`go build -tags drive_cgo -buildmode=c-archive ./mobile/cbridge`、`go build -tags openlist_embedded ./mobile` 均通过；前端 `npm run build`（含 `tsc --noEmit` 与 `vite build`）通过。
- **单元、竞态与模拟服务回归**：
  - `python3 -m unittest discover -s packaging -v`：全部通过（含 Python 3.9 语法检查）。
  - `cd backend && go test ./... && go test -race ./... && go test -tags openlist_embedded ./internal/store`：全部包通过（新增 `runtime/admin_test.go` 5 组用例：普通用户与访客 `403` 全拦截、用户 CRUD/16 位权限掩码/CAS/管理员防锁死 `409`/零密码审计、元信息密码不回显与留空保留/显式清除、站点设置敏感项脱敏与安全白名单写守卫、远端边界 `403` 与驱动授权向导/未支持原因）。
  - `cd frontend && npm test`（Chrome + FFmpeg 样片）：21/21 项 Playwright 回归全部通过（新增 2 项 P1-01 用例：远端站点区分、驱动向导与未支持原因、管理员防锁死、新建/复查权限变更/删除用户、元信息密码处理、站点设置脱敏写入及 390px 移动端零横向溢出；以及普通用户界面拦截且零后台请求）。
- **真实内嵌内核联调**：已在 `backend/internal/runtime/linked_test.go` 扩展真实 OpenList v4 内核下 `/sites/local/{me,drivers,users,metas,site-settings}` 的联调断言，由 GitHub Actions `Linked OpenList` 工作流验证（不将模拟服务测试充当真实内核结论）。
- **打包 / 实机**：本轮未重新打包或发布 Release；四端真机与生产远端 OpenList 站点仍标注为 `待实机`。

### 已合并基线 CI 证据（`4e3c047` PR #2、`59512db` PR #1 与 `7d32cab`）

- PR #2（`4e3c047`，P0 全量收口）：[Backend checks](https://github.com/fufh28ncf29/openlist_drive_new/actions/runs/52542269257)、[Linked OpenList](https://github.com/fufh28ncf29/openlist_drive_new/actions/runs/52542269163)（含真实内嵌 OpenList `TestLinkedCore`、3/3 `linked.spec.ts`、19/19 `drive.spec.ts`）全部通过。
- PR #1（`59512db`，P0-03 收口）：[Backend checks](https://github.com/fufh28ncf29/openlist_drive_new/actions/runs/52535060622)、[Linked OpenList](https://github.com/fufh28ncf29/openlist_drive_new/actions/runs/52535060584)、[Media integration](https://github.com/fufh28ncf29/openlist_drive_new/actions/runs/52535060632)、[Platform adapters](https://github.com/fufh28ncf29/openlist_drive_new/actions/runs/52535060626) 4/4 全部通过。
- 早期原生宿主与桌面播放工具基线（`7d32cab`）：[桌面播放工具](https://github.com/fufh28ncf29/openlist_drive_new/actions/runs/52514020656)（覆盖 Windows 与 macOS 样片）、[原生宿主](https://github.com/fufh28ncf29/openlist_drive_new/actions/runs/52514020708)（Windows、macOS、Android JNI、iOS 静态库四项原生宿主检查全部通过）。

### 可复现检查

用 [AGENTS.md](AGENTS.md) 中的命令运行完整检查。单独复核本轮 P1-01 时，从仓库根目录执行以下命令。所有测试均使用合成数据和临时目录。

```sh
python3 -m unittest discover -s packaging -v
(cd backend && go test -race -run TestAdmin ./internal/runtime)
(cd frontend && npm run build && npx playwright test -g "OpenList admin console")
```

[真实内核工作流](.github/workflows/embedded.yml) 固定上游源码后启动隔离服务。联调用例在 [linked.spec.ts](frontend/tests/linked.spec.ts)，相册布局、Glass CFI 书签恢复、跨设备 7 范围同步与 P1-01 后台控制台用例在 [drive.spec.ts](frontend/tests/drive.spec.ts)。保留数据、禁用自动删除、回退到上次可用客户端是实测失败时的优先措施。测试前使用独立配置目录，避免不同版本共用正在写入的 SQLite 文件。

## 接手顺序

先核对 main 和本地修改，按 [恢复手册](docs/P0_RECOVERY.md) 建隔离样例。P0 六项与 P1-01 的共享代码与自动化回归已全部完成：没有设备时下一步进入 **P1-02**（独立 WebDAV 站点、远端全局搜索、容量、只读策略、分享与大文档），或按用户指定的 P1 编号推进；有设备时优先 **P0-01**，随后验证 **P0-03** 真实旧库、**P0-02 / P0-04 / P0-05 / P0-06** 及 **P1-01** 实机项。保留上次稳定客户端和原始数据库。需要回退时先撤销未修改的新增资料，挂载单独核对，迁移报告与旧库保存在本机。不要用旧版应用的数据目录做破坏性测试。

架构、第三方复用和交付约束见 [AGENTS.md](AGENTS.md)。运行接口变化见 [API_SPEC.md](backend/API_SPEC.md)，原生联调方式见 [NATIVE.md](docs/NATIVE.md)。