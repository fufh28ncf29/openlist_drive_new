# OpenList Drive New 待办与阶段交接

2026-12-30 · [先读项目要求](../AGENTS.md) · [逐项对照 Glass](GLASS_COMPARISON.md) · [现有构建与进度](../PROGRESS.md)

P0 六项与 **P1-01（应用内后台扩展）** 的共享代码与自动化回归均已收口，剩余项均为真机、真实授权或真实旧库/生产站点验收。下方勾选表示该步有实现与对应证据，整项验收仍以最后一行的条件为准。先读 [验证记录](../PROGRESS.md) 和 [恢复手册](P0_RECOVERY.md)。有设备时优先按 P0-01 → P0-03 → P0-02 → P0-04 → P0-05 → P0-06 → P1-01 完成实机验收；无设备时继续 [P1-02](#p1-02) 的独立 WebDAV、只读与分享。长期签名继续暂缓。

| 阶段 | 交付目标 | 完成判据 |
| --- | --- | --- |
| P0　可靠性与数据安全 | 手机独立启动、配置可恢复、原生播放可续播、同步不误删、相册不截断 | 分项通过对应的失败场景与回归测试。设备缺席的项目保持“待实机” |
| P1　补齐 Glass 常用路径 | 后台、系统文件管理器、传输、四个中心、群晖 | 按任务逐条对照旧版行为。平台专属能力分别标记，其他端不展示无效入口 |
| P2　维护和扩展 | 常驻与更新、照片增强、构建与性能 | 提供可复测的数据、权限边界和回退路径 |
| D　明确暂缓 | Android 长期签名等外部条件 | 仅在用户调整优先级时恢复，不阻塞其他任务 |

工作状态使用「待开发 / 部分实现 / 待实机 / 已验收 / 暂缓」。只有满足对应验收条件并附证据才勾选。已有功能以对照表为准，每次只领一个编号或其中一个可独立验收的步骤。代码路径以仓库根目录为基准。表内采用的缩写见 P1 说明。

## P0　先保护已有客户端与用户数据

<a name="p0-01"></a>

### P0-01　移动端独立运行与启动恢复

- [x] [iOS 目录预检](../backend/internal/kernel/ios/guard.go) 识别 Tauri 正式和开发配置的 OpenList 数据目录，拒绝空库和异常链接。完整本机内核继续保留。
- [x] [Runtime](../backend/internal/runtime/runtime.go) 记录 API、内核状态、挂起和恢复阶段及 Go 堆采样，最多保留 32 条。启动失败时可在登录页导出诊断或连接远端。接口自身尚未启动时仍需系统日志。
- [ ] **待实机**。分别记录 Android ARM64、iPhone、iPad、LiveContainer 的首次启动、二次冷启动、切后台和杀进程恢复。核对私有根目录与挂载可读、凭据失效提示、系统峰值内存、容器换址与旧版数据隔离。独立运行时断开电脑与 NAS。

<a name="p0-02"></a>

### P0-02　官方备份、后台与挂载修复

- [x] [导入页](../frontend/src/Restore.tsx) 识别缺失源盘、循环及多层依赖，区分重复、跳过、已加载、已保存未加载和待重试。Go 按最长匹配挂载检查源盘。重试只核对失败项。官方用户、元信息、全局设置和分享只做跳过提示。
- [x] [配置更新](../backend/internal/openlist/restore.go) 单改缓存保留原凭据，改连接重填授权。新建或更新失败后在独立时限内读回旧值与加载状态，区分已保存未加载、回退成功和无法确认，防止失败后重复建盘。参见 [故障样例](../backend/internal/openlist/recovery_test.go) 和 [真实内核联调](../frontend/tests/linked.spec.ts)。
- [ ] **待真实授权验证**。WebDAV 与 Crypt 组合需在真实授权环境下核对错误密码零写入、连续导入不重复、失效授权修复、重启后仍能打开目录，覆盖手机窄屏与桌面。测试只能使用隔离数据。

<a name="p0-03"></a>

### P0-03　配置备份、恢复与 Glass 数据迁移

- [x] [New 资料备份](../frontend/src/Profile.tsx) 按当前站点加密导出，挂载凭据单独选择。恢复预览绑定目标站点、计划与引用的 EPUB 文件版本，展示未写入明细（`reasons`）。已有数据与同 `(kind, root.path)` 媒体目录优先，写入与最近一次撤销记录同事务，后续修改触发整笔撤销保护。挂载独立确认和恢复。
- [x] [Glass 离线转换](../packaging/glass_profile.py) 只读处理单库或多库快照与 WAL 副本，拒绝热回滚日志并支持原子输出，兼容 `movie`/`tv`/`video_personal`、Windows `gallery_settings`、macOS `photo_sources`、v1/v2 `book_highlights`、`bookmarks_json` 及 UUID 大小写变体。跨库同键同值去重，同键值冲突或有效/已删除冲突自动撤回并列入 `conflicts`。参见 [数据映射与限制](P0_RECOVERY.md)。
- [x] [可逆 EPUB CFI 映射](../backend/internal/media/books/cfi.go) 与 [导入核验](../backend/internal/transport/httpapi/profile.go) 按当前站点已索引真实 EPUB 校验 OPF `<spine>` 与 XHTML DOM，支持 `CFI ↔ (chapterId, start, end)` 往返并保留原始 `cfi`；未索引、非 EPUB、不可读或章节/偏移无法确认的记录绝不猜测写入。已补 [存储掉电 WAL 与重启测试](../backend/internal/store/profile_test.go)、[端到端转换导入回归](../backend/internal/runtime/profile_test.go) 与 [浏览器书签恢复回归](../frontend/tests/drive.spec.ts)。
- [ ] **待实机与真实旧库验收**。当前仅覆盖合成 Glass 库、模拟掉电 WAL 截断及隔离站点；仍需在隔离目录中用真实旧设备 `metadata.db` / `glass-engine.db` 核对迁移前后数量和路径，保留旧客户端，并在四端实机确认导入导出与阅读续读。官方账户与全局认证设置维持跳过策略。

<a name="p0-04"></a>

### P0-04　原生播放器进度、长视频与异常恢复

- [x] [会话控制](../backend/internal/transport/httpapi/player.go) 和 [进度回写](../backend/internal/transport/httpapi/player_progress.go) 核对当前会话和文件版本。mpv 使用单向私有进度文件，Media3 和 AVPlayer 走原生事件。预览恢复时重读进度，六小时到期明确提示。桌面样片验证见 [播放器检查](https://github.com/fufh28ncf29/openlist_drive_new/actions/runs/52514020656)。
- [x] [播放器生命周期与回退回归](../backend/internal/runtime/player_test.go) 覆盖 10 分钟跳至 40 分钟并跨重启续播（偏差 0ms ≤ 3s）、换片撤销旧流并忽略迟到进度、退出登录立即拒绝旧流、会话 TTL 到期报 `expired`、播放错误报 `playback` 并保持内置预览可用、文件变更返回 `410`，以及无 Range 源拒收分段（`416` 且不虚标 `Accept-Ranges: bytes`）而顺序流正常返回 `200`。
- [ ] **待实机**。四端分别用真实硬件测 MKV、多音轨、字幕、HEVC、超过 2 GiB 原片、弱网、横屏与前后台切换，并复核实机 10 分钟跳至 40 分钟重开偏差不超过 3 秒。

<a name="p0-05"></a>

### P0-05　同步、断点传输与跨设备一致性

- [x] [同步计划](../backend/internal/sync/run.go) 在空侧或批量移除时先生成待确认冲突。使用目标端私有 .drive-trash，检查大小写和 Unicode 规范化碰撞。目录重页、缺页与超时返回错误。
- [x] [跨进程下载续传与分片掉电校验](../backend/internal/transfer/resume.go) 在强 ETag + 明确长度下持久化 `.drive-dl-*.part` 偏移与前缀 SHA-256，支持暂停恢复与跨进程重启续读，自动截断未提交尾字节，前缀损坏自动从 0 重下，远端 ETag/区间失配清除旧暂存并返回冲突，显式取消自动清理暂存；[分片上传](../backend/internal/transfer/upload.go) 持久化每片 SHA-256，重启或掉电后首次查询、续传、完成与执行前均复核已确认前缀，拒绝损坏或短缺分片。参见 [传输断点测试](../backend/internal/transfer/resume_test.go) 与 [跨重启传输回归](../backend/internal/runtime/sync_test.go)。
- [x] [全范围离线并发与冲突恢复](../backend/internal/sync/replica.go) 与 [接口守护](../backend/internal/transport/httpapi/sync.go) 支持全部 7 个 scope（收藏、偏好、标签、进度、歌单、已看、含可逆 EPUB CFI 的书签）双机不同文件 ID 映射、离线并发 LWW 收敛、墓碑删除传播、未索引路径阻止游标推进并在刷新索引后恢复、待推送期间禁止移除对应 scope（409），以及各中心与跨设备面板的实时事件刷新。参见 [双机全范围离线回归](../backend/internal/runtime/sync_test.go) 与 [浏览器 7 范围同步用例](../frontend/tests/drive.spec.ts)。媒体标签不含相册资产的独立标注。
- [ ] **待实机**。使用同一真实云盘账号在两台物理设备上复测断网、弱网、杀进程与掉电后的大文件断点续传及全范围离线并发同步恢复。

<a name="p0-06"></a>

### P0-06　大目录、时光相册与折叠屏回归

- [x] [相册布局](../frontend/src/Center.tsx) 按日期与比例分行，按可见行渲染，接近末尾预取、追加去重、保留已加载页。可输入年月和双指调整缩略图。覆盖 101 页 10,001 项布局、跨页 HEIC + MOV、同名歧义和浏览器滚动回顶。
- [x] [扫描](../backend/internal/transport/httpapi/photo_scan.go) 避免重复遍历并标记失败目录，目录访问失败时保留上次相册结果。见 [超时与重试测试](../backend/internal/runtime/media_photos_test.go)。
- [ ] **待实机**。按 [相册约定](PHOTO_UX.md) 测量万项混排的首屏、内存峰值、掉帧和缓存。验证离屏取消、返回焦点和多选、iPad 搜索、折叠屏内外屏、Android 横屏、Windows 图片适配和实况样片。移动相册保持只查看。

## P1　补齐常用功能

表内每行是独立交付单元。表内 `.tsx` 文件在 `frontend/src/`，`internal/` 在 `backend/`，`httpapi/` 在 `backend/internal/transport/`。先验证前置能力，按用户当次指定的任务开展。系统集成先做只读路径，再开放写入。

| 状态与编号 | 任务与依赖 | 改动入口 | 最小验收 |
| --- | --- | --- | --- |
| <a name="p1-01"></a>[ ] P1-01 待实机 | 后台扩展。依赖 P0-02。用户与权限（含变更复查与防锁死）、路径元信息、站点设置脱敏与安全白名单、驱动字段帮助与授权向导、未支持驱动原因与本机/远端区分（共享代码与 Go `-race` / Playwright / 真实内嵌内核联调已就绪；四端实机与生产远端 OpenList 待验） | `Mounts.tsx`、`AdminPanels.tsx`、`DriverForm.tsx`、`System.tsx`、`internal/openlist/admin.go`、`httpapi/admin.go`、`httpapi/sites.go`、`httpapi/mounts.go` | 普通用户与访客 403 拦截且前端无写入口；本机与远端清晰区分且远端不成为默认目标；权限修改经复查确认且硬防锁死管理员；未支持驱动展示原因；站点敏感项脱敏 |
| <a name="p1-02"></a>[ ] P1-02 部分 | 已接入目录索引与站点全局切换、按挂载查询容量、PDF 分段预览。剩余独立 WebDAV 站点、Go 只读限制、创建与撤销分享、四端大文档实测 | `Discovery.tsx`、`PDF.tsx`、`internal/index/remote.go`、`httpapi/browse.go` | 普通账号只能看到授权路径，失效结果可刷新。无配额返回时显示未知。只读时禁止所有写入口。分享可撤销或明确限制。无回收站时不承诺恢复。大 PDF 在低内存真机可翻页，退出后释放资源 |
| <a name="p1-03"></a>[ ] P1-03 待开发 | Windows CFAPI。依赖 P0-05。优先复现旧版下载后释放空间不同步 | `frontend/src-tauri/src/` 增加 Windows 适配，Go 管理任务和状态；参考 Glass `OpenListDrive.CloudFiles` | 注册根、多挂载、占位、按需读取、固定离线、释放和外部编辑回传。释放后核对磁盘占用、系统状态与应用状态，脏文件拒绝释放，重启后仍一致 |
| <a name="p1-04"></a>[ ] P1-04 待开发 | macOS Finder。依赖 P0-05。优先无付费签名的 WebDAV 或经检测可用的 rclone 路径 | Tauri macOS 适配、`internal/tools`、`internal/sync`；参考 Glass `WebDAVMountManager.swift` | 多卷挂载和卸载、Finder 拖入、外部编辑、离线恢复可复测。缺工具或权限能回退，默认不对局域网开放 |
| <a name="p1-05"></a>[ ] P1-05 部分 | 任意授权目录、变化监听、递归上传下载、限速、批量控制、速度与 ETA。依赖 P0-05 | `Sync.tsx`、`Panels.tsx`、`internal/jobs`、`internal/transfer`、宿主目录授权 | 嵌套目录暂停续传、断电重试、重名和磁盘不足不丢原件。验证 Windows 大小写冲突、macOS 权限撤销及移动端挂起 |
| <a name="p1-06"></a>[ ] P1-06 部分 | 自摄缺项补齐优先。影视库再做 TMDB/Bangumi 可选来源、候选与单片匹配 | `Cinema.tsx`、`internal/media/cinema`、`httpapi/cinema_*.go` | 分别测试 NFO 和海报齐全、各缺一个、全缺四种情况。已有文件不覆盖，自摄零外查，显式授权才补写。影视纠错只改目标影片，冲突可回退 |
| <a name="p1-07"></a>[ ] P1-07 部分 | 从目录开始跨页连续播放，后台音频会话、锁屏和耳机控制，再扩展歌手专辑与多源歌词 | `Center.tsx`、`Music.tsx`、`internal/media/music`、平台媒体会话 | 从分页末曲播放能自动取下一页，切页面和锁屏不重播。来电暂停恢复、拔耳机、歌单重启可复测。无同意不联网查词，来源失败保留本地 LRC |
| <a name="p1-08"></a>[ ] P1-08 部分 | 扩展 Legado 兼容与阅读器。优先规则诊断、正文和目录，再做排版、全文搜索、多色批注、导出、双栏与朗读 | `Books.tsx`、`internal/media/books`、`httpapi/sources.go`，参考 Glass 共享阅读器 | 用固定合法测试源跑导入、搜索、书架、目录、正文和更新。逐类报告支持率与失败规则；不直接执行陌生脚本。重开保留进度、批注及导出结果 |
| <a name="p1-09"></a>[ ] P1-09 部分 | DSM、QuickConnect、容器日志/镜像/网络、File Station、Tailscale 与下载双通道 | [NAS 约定](../backend/internal/nas/README.md)、`Nas.tsx`、`httpapi/downloads.go` | OTP、路由身份校验、容器操作确认、路径映射可测。本机和 NAS 同时连接不串任务；qB 移除保留数据；提交超时先查状态；OpenList 转存结果独立验收 |
| <a name="p1-10"></a>[ ] P1-10 待开发 | Synology Photos。依赖 P0-06 和 P1-09 的只读会话 | Go NAS 适配、统一照片索引、`Center.tsx` 与 `Media.tsx` | 个人与共享空间、相册、人物、地点、主题分页可查。两来源标识明确，缺权限时不越权，重复照片可追溯，不另建整套相册页面 |

## P2　维护、性能与可选扩展

- [ ] <a name="p2-01"></a>**P2-01 服务与桌面维护**　先补崩溃诊断与受限重启策略，再接菜单栏、托盘、启动项、通知和应用更新。入口为 Tauri 宿主、`internal/runtime` 和 `System.tsx`。验收区分关闭窗口与退出，异常重试有上限，升级失败能恢复资料和可用版本。嵌入内核升级随实际打包边界处理。
- [ ] <a name="p2-02"></a>**P2-02 照片增强**　依赖 P0-06。加入那年今日、EXIF 详情、地图与重复项辅助检查。外部 AI 标签作为独立可选项，默认关闭。验收包含关闭时零上传、选择范围、取消、清除索引与权限撤回，禁止自动删原片。
- [ ] <a name="p2-03"></a>**P2-03 构建与性能**　依赖 P0-01。记录四端冷启动、空闲与峰值内存、包体、扫描和播放指标，对照同设备同数据集复测。复核 Windows ARM64 需求与第三方二进制架构；检查缓存命中、工具摘要、许可清单与安装后启动，避免把交叉编译写成原生验证。

## 暂缓与排除项

- <a name="d-01"></a>**D-01**　按用户决定暂缓 Android 长期签名。临时包用独立 ID，不覆盖旧数据，不要求用户卸载旧版。将来需单独规划数据迁移和稳定更新通道。
- <a name="d-02"></a>**D-02**　依赖付费 Apple 证书的 File Provider 扩展不作为当前交付条件。优先 P1-04。移动端不做删掉本机 OpenList 的精简版。
- <a name="d-03"></a>**D-03**　不为追齐 Glass 而重建四套客户端，不默认接入外部 AI，不开启相机胶卷自动上传，不把内核管理端口公开到局域网。

## 可直接交给下一位 AI 的任务单

```text
仓库为 fufh28ncf29/openlist_drive_new。P0 六项与 P1-01 共享代码与自动化回归已全部收口，剩余项均为真机、真实授权或生产站点验收。
无设备时继续 P1-02。先分离独立 WebDAV 站点与 OpenList 内的 WebDAV 挂载，再覆盖只读站点的文件操作、上传、同步及后台任务，最后对支持的驱动实现分享与撤销。
先读取 AGENTS.md、PROGRESS.md、docs/GLASS_COMPARISON.md 和 docs/ROADMAP.md。
核对最新 main 与本地未提交修改，确认已有测试和当前缺口。
对照 backend/API_SPEC.md、backend/internal/files/、backend/internal/transport/httpapi/browse.go 及 frontend/src/FileBrowser.tsx、Media.tsx 实现本轮功能。
补 Go -race 和 Playwright 回归，按四端说明影响、证据与未验项，更新任务状态与文档。
本轮只交付该任务的代码、测试与文档。未经另行明确要求不打包、不发 Release。
```

### 每轮完成后填写

```text
任务编号 / 起始提交 / 交付提交或 PR
改动文件与接口 / 数据迁移和兼容性 / 第三方来源及许可
复现数据与步骤 / 预期 / 实测 / 自动化运行链接
Windows、macOS、iOS（含 LiveContainer）、Android 各自证据与未验项
失败与回退办法 / 剩余阻塞 / 下一步编号
```
