# OpenList Drive New 待办与阶段交接

2027-01-02 · [先读项目要求](../AGENTS.md) · [成熟项目吸纳清单](MATURE_COMPONENTS_SCAN.md) · [专项审计报告](ARCHITECTURE_AUDIT.md) · [重构计划](REFACTOR_PLAN.md) · [逐项对照 Glass](GLASS_COMPARISON.md) · [现有构建与进度](../PROGRESS.md)

已完成全项目底层架构与开源组件复用专项审计（[PR #6](https://github.com/fufh28ncf29/openlist_drive_new/pull/6)）、**P0-R1 / P0-R2 底层重构与 iOS LiveContainer 深度优化**（[PR #7](https://github.com/fufh28ncf29/openlist_drive_new/pull/7)）、**成熟组件吸纳 Wave 1**（[PR #8](https://github.com/fufh28ncf29/openlist_drive_new/pull/8)）、**Wave 2**（[PR #9](https://github.com/fufh28ncf29/openlist_drive_new/pull/9)）、四中心拆队与基础侧车（[PR #10](https://github.com/fufh28ncf29/openlist_drive_new/pull/10)）以及本轮**四大中心流式扫描与实时进度、群晖账号密码直输与钥匙串持久化、Glass 侧车全量隐藏与个人视频本地 NFO/海报补齐、大目录性能优化与 Apple HIG 视觉升级**（[PR #11](https://github.com/fufh28ncf29/openlist_drive_new/pull/11) + [PR #12](https://github.com/fufh28ncf29/openlist_drive_new/pull/12)），并已同源打包发布四端实机测试版 [v0.3.0-device.13](https://github.com/fufh28ncf29/openlist_drive_new/releases/tag/v0.3.0-device.13)（`76b49b0`）。下方勾选仅表示共享代码与自动化验证，四端真机、真实授权或真实旧库/生产站点验收均保持待实机状态。长期签名继续暂缓。

**最新衔接**　[四端 device.18](https://github.com/fufh28ncf29/openlist_drive_new/releases/tag/v0.3.0-device.18) 已发布，包含前期 Windows 启动修复、相册改进及 PR #17 的长歌单、沉浸播放和影院整理更新。下一步核对真实 Windows 旧配置、真实 NAS 大库滚动与带宽、P1-03 实机验证及冲突处理。见[复现步骤及风险](WINDOWS_CLOUD_FILES.md)与[回归证据](CENTERS_PARITY.md)。

### 四中心对齐与流量回归

- [x] [PR #17](https://github.com/fufh28ncf29/openlist_drive_new/pull/17) 引入 React Virtuoso 与 rls，补充全屏音乐入口和影院资料优先的整理预演。已随 device.18 发布。
- [ ] 在实际设备上连续滑过数百首并跳回首行，切换横竖屏。核对真实片库在已有 NFO、无年份、同名不同年、季集混排和字幕冲突场景下的预演结果。

- [x] [相册阻塞第二页场景](../backend/internal/runtime/album_stream_test.go) 检查首批可见、目录分组、往年今日、增量枚举原件请求数、缓存重启和拒绝 Range 时的省流行为。
- [ ] [四中心操作清单](CENTERS_PARITY.md) 对照真实 NAS、群晖、四个设备 WebView 和旧版 Glass 完成同样本对比。不要把浏览器结果标成真机结果。
- [ ] 补齐 RAR 格式 CBR 解码、纯文本跨章查找、手机系统级后台音频和缺失的实机导出验证。核对章节重新排版、旧库增量迁移、多站点相册交替滚动。

### PR #11 / #12 实机回归清单

- [ ] **四大中心流式边扫边显**：向相册 / 音乐 / 电子书 / 影院添加含数千条目的真实目录，确认扫描启动后 2 秒内开始流式展示首批条目、顶部进度条显示阶段与计数，点击「取消扫描」后立即中止且保留已扫描内容；确认 `@eaDir` / `#recycle` 不会混入媒体库。
- [ ] **群晖 / NAS 登录与自动重连**：在「连接 NAS」弹窗中直接输入账号、密码（可选 OTP 与局域网自签证书）并勾选「记住凭据」，保存后确认直连在线且可直接查看卷与硬盘 / 容器 / File Station / 群晖 Photos；重启应用确认自动免密重连，退出登录确认钥匙串清除。
- [ ] **Glass 侧车隐藏与个人视频补齐**：在含 `tvshow.nfo` / `movie.nfo` / `-poster` / `-fanart` / `-thumbnail` / `.vsmeta` 的真实目录确认默认全部隐藏且子目录封面正常展示；在个人视频库单条与批量点击「补齐 NFO 与海报」，确认本机 12% 位置抽帧落盘且零外网请求。
- [ ] **大文件夹加载性能**：打开含 1,000+ 条目的远程网盘/群晖目录，确认首次加载首千项先出、顶部提示后台加载中，二次打开与重启后 SWR 秒开；验证重启后向空目录新增文件能立即同步可见。

### PR #10 回归清单

- [ ] 启动慢速相册扫描后，分别添加视频、音乐和图书目录并打开内容。单独暂停相册，确认其他任务继续。覆盖同站点相同目录与跨站点场景。
- [ ] 检查多页目录的 `旅行.mp4`、`旅行.nfo`、`旅行-poster.jpg`。视频应只请求海报，独立照片继续可见。打开排序菜单显示全部配套文件。关闭网络仍可读取本机海报。
- [ ] 右键或长按文件夹，下载含空子目录、视频与配套文件的目录。在任务中心核对保存位置与数量。验证断网重试、空间不足、同名和只读路径。
- [ ] 四端确认启动器和任务栏图标，窄屏单行切速、快进快退、兼容播放、原生切换和全屏。iOS 复核 LiveContainer，Android 复核桌面自适应图标。

| 阶段 | 交付目标 | 完成判据 |
| --- | --- | --- |
| P0　可靠性与数据安全 | 手机独立启动、完整官方 94 驱动、配置可恢复、原生播放可续播、同步不误删、相册不截断 | 分项通过五级验收（源码/单测/真实内核 94 驱动/真实业务/四端真机）。设备缺席的项目保持“待实机” |
| P1　替换自研轮子与补齐 Glass | 官方 rclone 挂载、`foliate-js` 阅读器、SQLite 结构化+FTS5、后台/系统文件管理器/四个中心/群晖 | 优先复用官方与活跃社区预编译包，平台专属能力分别标记，其他端不展示无效入口 |
| P2　维护和扩展 | 统一组件锁与合规清单、常驻与更新、照片增强、构建与性能 | 提供可复测的数据、权限边界和回退路径 |
| D　明确暂缓 | Android 长期签名等外部条件 | 仅在用户调整优先级时恢复，不阻塞其他任务 |

工作状态使用「待开发 / 部分实现 / 待实机 / 已验收 / 暂缓」。只有满足对应验收条件并附证据才勾选。已有功能以对照表和审计文档为准，每次只领一个编号或其中一个可独立验收的步骤。代码路径以仓库根目录为基准。表内采用的缩写见 P1 说明。

## P0　先保护已有客户端与用户数据

<a name="p0-01"></a>

### P0-01　移动端独立运行、iOS LiveContainer 与启动恢复

- [x] **iOS LiveContainer 延迟加载框架（参考 Glass）**：[prepare.py](../native/prepare.py)、[build.rs](../frontend/src-tauri/build.rs)、[host.rs](../frontend/src-tauri/src/host.rs) 与 [export.py](../packaging/export.py) 将 Go + 全量 94 驱动 OpenList 独立封装进 `Frameworks/DriveEngine.framework`，主程序不静态链接 Go 运行时、保留 `@loader_path/Frameworks` RPATH，并在 `dlopen` 前设置 `GODEBUG=asyncpreemptoff=1`；同时嵌入官方 `MobileVLCKit 3.7.3`（LGPL-2.1+）并在 CI 通过模拟改包名深度重签校验。
- [x] [iOS 目录预检](../backend/internal/kernel/ios/guard.go) 兼容 Tauri 正式、开发及 LiveContainer 改包名重签后的 OpenList 数据目录迁移，拒绝空库和异常链接。完整本机 94 驱动内核继续保留。
- [x] [Runtime](../backend/internal/runtime/runtime.go) 记录 API、内核状态、挂起和恢复阶段及 Go 堆采样，最多保留 32 条。启动失败时可在登录页导出诊断或连接远端。接口自身尚未启动时仍需系统日志。
- [ ] **待实机**。分别记录 Android ARM64、iPhone、iPad、LiveContainer 的首次启动、二次冷启动、切后台和杀进程恢复。核对私有根目录与挂载可读、凭据失效提示、系统峰值内存、容器换址与旧版数据隔离。独立运行时断开电脑与 NAS。

<a name="p0-02"></a>

### P0-02　官方完整 94 驱动、备份导入与后台重构（P0-R1 / P0-R2）

- [x] **恢复官方完整 87 驱动包 / 94 驱动、压缩包引擎与离线下载工具**：桌面端由 [process.go](../backend/internal/kernel/process.go) 直接托管官方未修改预编译 `OpenList v4.2.10`（AGPL-3.0）；移动端由 [service.go.in](../backend/host/service.go.in) 零裁剪导入 `drivers`、`internal/archive`、`internal/offline_download`，[link.py](../backend/host/link.py) 零修改上游 `server/router.go`；[official_binary_test.go](../backend/internal/runtime/official_binary_test.go) 与 [linked_test.go](../backend/internal/runtime/linked_test.go) 强制校验 94/94 驱动零缺失。
- [x] [导入页](../frontend/src/Restore.tsx) 与 [restore.go](../backend/internal/transport/httpapi/restore.go) 彻底废除 21 驱动硬编码白名单，落地六类结构化原因码、停用项按需导入、局域网 HTTP / 自签显式确认、保留原备注与代理策略，以及 `Crypt`/`Alias`/`Chunk`/`Strm` 通用 DAG 依赖排序；[Mounts.tsx](../frontend/src/Mounts.tsx) 放开非系统存储完整编辑、全部重载（`load_all`）与显式远端存储管理。
- [ ] **待真实授权验证**。在隔离环境下使用真实脱敏多网盘官方备份（含 115/夸克/天翼/阿里/百度/SMB/Alias/Crypt/WebDAV 等）核对错误密码零写入、连续导入不重复、失效授权修复、重启后仍能打开目录，覆盖手机窄屏与桌面。测试只能使用隔离数据。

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
| <a name="p1-01"></a>[ ] P1-01 待实机 | 后台扩展。依赖 P0-02。用户与权限（含变更复查与防锁死）、路径元信息、站点设置脱敏与安全白名单（含 `search_index`/`auto_update_index`）、OpenList 内置 Bleve 全站索引构建/进度与压缩包引擎查询、驱动字段帮助与授权向导、未支持驱动原因与本机/远端区分（共享代码与 Go `-race` / Playwright / 真实官方内核联调已就绪；四端实机与生产远端 OpenList 待验） | `Mounts.tsx`、`AdminPanels.tsx`、`DriverForm.tsx`、`System.tsx`、`internal/openlist/admin.go`、`httpapi/admin.go`、`httpapi/sites.go`、`httpapi/mounts.go` | 普通用户与访客 403 拦截且前端无写入口；本机与远端清晰区分且远端不成为默认目标；权限修改经复查确认且硬防锁死管理员；未支持驱动展示原因；站点敏感项脱敏；索引与压缩包接口兼容开启/关闭两态 |
| <a name="p1-02"></a>[ ] P1-02 代码与自动化已完成，待实机 | 独立 WebDAV、站点搜索、容量、站点及路径只读、限时分享与撤销、PDF 分段预览（Wave 2 已补齐 PDF 目录抽屉、可选中 `TextLayer` 与 50%–250% 缩放） | `Discovery.tsx`、`PDF.tsx`、`Shares.tsx`、`internal/openlist/webdav.go`、`httpapi/shares.go` | 真机核对 DAV 兼容性、跨挂载复制、只读目录上传及断线任务、普通账号权限与外部收件人撤销后访问。验证大 PDF 峰值内存和退出回收。无回收站时不承诺恢复 |
| <a name="p1-03"></a>[ ] P1-03 部分完成 | Windows x64 CFAPI。依赖 P0-05。原 WinFsp 盘符保留 | [Windows 适配](../backend/internal/cloudfiles)、[Go 任务](../backend/internal/transport/httpapi/cloud_files.go)、[共享 UI](../frontend/src/CloudFiles.tsx) 和 Tauri 目录入口 | 已接入多根、按需读取、固定、释放后复读、暂停和编辑另存。实机右键与重启、异常中断、远端并发修改及替换式保存仍按[清单](WINDOWS_CLOUD_FILES.md)验收 |
| <a name="p1-04"></a>[ ] P1-04 代码与自动化已完成，待实机 | macOS Finder 与桌面虚拟盘挂载（Wave 2 已落地）。移植 Glass `RcloneAutoTuner` 与 `WebDAVMountManager`，支持 macOS 免证书 Finder WebDAV、`rclone nfsmount`/FUSE-T、Windows WinFsp `rclone mount` 与 Linux FUSE，进程内 AES 混淆密码、仅监听回环 RC | `System.tsx`、`internal/tools/rclone_mount.go`、`internal/tools/hw_*.go`、`httpapi/desktop_mounts.go` | 实机核对 macOS 多卷挂载/卸载、Finder 拖入与外部编辑、Windows WinFsp 盘符挂载及缺驱动回退提示 |
| <a name="p1-05"></a>[ ] P1-05 部分（Wave 2 已接入 `fsnotify` 实时监听） | 任意授权目录、已接入 `fsnotify v1.10.1` 递归防抖目录监听（自动跳过 `.drive-trash` / `.drive-*.part`）；已接入文件管理器的文件夹递归下载；仍待补齐批量控制、限速与 ETA | `Sync.tsx`、`Panels.tsx`、`internal/sync/watcher.go`、`internal/jobs`、`internal/transfer`、宿主目录授权 | 嵌套目录实时触发与暂停续传、断电重试、重名和磁盘不足不丢原件。验证 Windows 大小写冲突、macOS 权限撤销及移动端挂起 |
| <a name="p1-06"></a>[ ] P1-06 代码与自动化已完成，待实机 | 完整移植 Glass `media-sidecars.json` 与 `personal.mjs`：文件页隐藏 NFO/剧集根 `tvshow.nfo`/`-thumbnail`/`_thumb`/`-fanart`/`.vsmeta` 并挂载子文件夹封面海报；个人视频零外查且支持本机 `ffprobe`/`ffmpeg` 12% 抽帧补齐同目录 NFO 与海报（同目录同名多格式自动跳过）；影视库支持 TMDB v3 + Bangumi + 豆瓣 + IMDb 与确认写回 | `Cinema.tsx`、`Center.tsx`、`internal/store/sidecars.go`、`internal/media/cinema`、`httpapi/cinema_*.go` | 分别测试 NFO 和海报齐全、各缺一个、全缺四种情况。已有文件不覆盖，自摄零外查，显式授权才补写。影视纠错只改目标影片，冲突可回退 |
| <a name="p1-07"></a>[ ] P1-07 部分（Wave 1 已补齐网易云/QQ/LRCLIB 双语歌词） | 已移植 Glass 多源同步双语歌词（本地优先 `auto` + 按需 `online`/`lrclib`/`netease`/`qq` 与译文对齐）；歌曲、专辑、歌手和文件夹按原查询游标跨页续播，队列通过 Virtuoso 定位和按需渲染。仍待验证后台音频会话与锁屏、耳机控制 | `Center.tsx`、`Music.tsx`、`internal/media/music`、平台媒体会话 | 从分页末曲播放能自动取下一页，切页面和锁屏不重播。来电暂停恢复、拔耳机、歌单重启可复测。无同意不联网查词，来源失败保留本地 LRC |
| <a name="p1-08"></a>[ ] P1-08 部分（Wave 1 已吸纳 Glass `foliate-js` 阅读器） | 已直接吸纳 Glass `shared/book-reader`（`foliate-js` 16 模块）落地 `FoliateReader.tsx`，支持 EPUB/MOBI/AZW3/KF8/FB2/CBZ 原版排版、4 主题、单双栏/滚动、TOC、全文搜索与多色 CFI 批注书签（保留纯文本切换）；新增 Legado 文件与粘贴预检、按项导入、简单 JSON 路径、HTML 级联与下标、章节标题净化及正则清理。支持逐源搜书、结果合并与试读、已订阅目录检查更新、在读与追更书架、文本进度自动保存。本地朗读与 Markdown 导出仍待真机验证。自动换源与进度映射、全书离线缓存、XPath、复杂 JSONPath 与在线跨章检索待扩展 | `FoliateReader.tsx`、`Books.tsx`、`frontend/public/book-reader/`、`internal/media/books`、`httpapi/sources.go` | 用固定合法测试源跑导入、搜索、书架、目录、正文和更新。逐类报告支持率与失败规则；不直接执行陌生脚本。重开保留进度、批注及导出结果 |
| <a name="p1-09"></a>[ ] P1-09 代码与自动化已完成，待实机 | 群晖 DSM 完整生态与认证持久化：添加/编辑 NAS 直接支持账号/密码/OTP/记住凭据（本机安全钥匙串加密持久保存并重启自动重连）/局域网自签 HTTPS 开关、首次多端点/QuickConnect 回退、DSM Auth v7 + `X-SYNO-TOKEN`、容器真实 `stdout`/`stderr` 日志、镜像、网络、Compose 项目、File Station、Tailscale 与下载双通道 | [NAS 约定](../backend/internal/nas/README.md)、`internal/nas/{device,client,quickconnect,dsm,dsm_extended}.go`、`Nas.tsx`、`httpapi/{nas,credentials,downloads}.go` | 真实群晖 DSM 7 实测账号密码直连、重启自动重连、QuickConnect 解析、OTP、容器日志/启停、镜像/网络/项目、File Station 与下载双通道不串任务 |
| <a name="p1-10"></a>[ ] P1-10 代码与自动化已完成，待实机 | Synology Photos（Wave 2 已落地）：个人空间（`SYNO.Foto`）与共享空间（`SYNO.FotoTeam`）能力检测、时间线分页、相册、人物、地点、主题、搜索与认证缩略图代理，已在 NAS 管理页与时光相册统一切换展示 | `internal/nas/dsm_extended.go`、`httpapi/nas.go`、`SynologyPhotos.tsx`、`Nas.tsx`、`Center.tsx` | 真实群晖 Photos 实测个人/共享双空间权限、缩略图缓存、相册/人物/地点/主题分页及与 OpenList 目录库清晰区分 |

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
继续 P1-03。先读 docs/WINDOWS_CLOUD_FILES.md。无真机时先覆盖编辑器替换保存、远端版本变更、离线恢复及目录通知溢出。保护本地修改，禁止静默覆盖或按缺失项删除。
先读取 AGENTS.md、PROGRESS.md、docs/GLASS_COMPARISON.md 和 docs/ROADMAP.md。
核对最新 main 与本地未提交修改，确认已有测试和当前缺口。
对照 backend/API_SPEC.md、backend/internal/cloudfiles/、backend/internal/transport/httpapi/cloud_files.go 及 frontend/src/CloudFiles.tsx 实现本轮功能。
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
