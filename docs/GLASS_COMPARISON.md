# OpenList Drive New 与 Glass 功能对照

**2026-12-30 代码快照** · [项目要求](../AGENTS.md) · [成熟项目吸纳清单](MATURE_COMPONENTS_SCAN.md) · [按编号接手任务](ROADMAP.md) · [当前进度](../PROGRESS.md)

[PR #11](https://github.com/fufh28ncf29/openlist_drive_new/pull/11) + [PR #12](https://github.com/fufh28ncf29/openlist_drive_new/pull/12) 接续 [PR #10](https://github.com/fufh28ncf29/openlist_drive_new/pull/10) 与 Wave 1 / Wave 2：四大中心全部改为边扫边显流式入库并带实时进度与取消；群晖/NAS 管理补齐添加/编辑弹窗账号密码与 OTP 直输、本机系统钥匙串加密持久保存与重启自动重连；完整移植 Glass `media-sidecars.json`（含剧集根 NFO、缩略图/粉丝图隐藏与子目录封面）与 `personal.mjs` 个人视频本地 12% 抽帧补齐 NFO/海报；大目录补齐 SQLite 覆盖索引、120s/64 MiB 放宽、单飞/SWR/首千项即显与缩略图并发限流；界面按 Apple Design HIG 与 UI/UX Pro Max 升级。以上均已通过自动化验收与四端同源打包，物理设备实测另验。

New 已将四端的页面、接口和主要业务集中到 React 与 Go。现已先后完成 Wave 1、Wave 2、PR #10 及 PR #11/#12 的全部核心能力移植与体验重构。**若日常依赖 Windows 原生资源管理器 CFAPI 占位符、跨页后台锁屏音乐或桌面托盘常驻，先保留旧版和旧数据。**

| 核对对象 | 基线 | 证据范围 |
| --- | --- | --- |
| New 源码 | `main`（含 PR #8–#12） | P0 共享代码、P0-R1/R2 完整 94 驱动、P1-01/P1-02、Wave 1 + Wave 2、PR #10 及 PR #11/#12 流式扫描、NAS 密码/钥匙串、Glass 侧车与大目录性能全部验证，详见 [当前进度](../PROGRESS.md) |
| New 实机包 | [v0.3.0-device.13](https://github.com/fufh28ncf29/openlist_drive_new/releases/tag/v0.3.0-device.13) · `76b49b0` | 四端同源 12 份附件完整发布（Windows 180.1 MiB / macOS 435.5 MiB / Android 158.6 MiB / iOS 52.1 MiB），包含全部 Wave 1 + Wave 2 + PR #10–#12 能力 |
| Glass 源码 | [main · 5c914e6](https://github.com/fufh28ncf29/OpenListDrive-Glass/tree/5c914e6d1530fe77a739ac232c4418fc31abea41) | 对照 [原功能矩阵](https://github.com/fufh28ncf29/OpenListDrive-Glass/blob/5c914e6d1530fe77a739ac232c4418fc31abea41/docs/FEATURE_MATRIX.md)、[统一架构计划](https://github.com/fufh28ncf29/OpenListDrive-Glass/blob/5c914e6d1530fe77a739ac232c4418fc31abea41/docs/UNIFIED_ARCHITECTURE_PLAN.md) 和具体平台实现。未重做旧版真机验收 |

**读表方法**　“已验”仅指表内写明的自动化场景。“已接入”表示存在调用链，实机表现仍需验证。“部分”表示列出的功能已存在，差距见同一行。“待补”表示没有找到对应产品路径。Glass 栏中的 Windows 或 macOS 特性不外推到其他端。任务编号对应 [ROADMAP.md](ROADMAP.md)，不把两个项目的规划算作完成量。

## 1. 架构、后台与迁移

| 能力 | Glass 已有基础 | New 当前行为与边界 | 后续 |
| --- | --- | --- | --- |
| 四端维护 | WinUI 3、SwiftUI、Compose 等客户端，加 KMP、Go 和共享阅读模块，处在迁移期 | **已接入**。四端共享 [React 页面](../frontend/src) 和 [Go 服务](../backend/internal)，Rust 与少量平台代码负责宿主差异 | 保持 |
| 本机服务与站点 | 桌面管理 OpenList 进程，移动端内嵌；桌面还支持独立 WebDAV 站点 | **已验**。桌面端直接托管官方未修改预编译 `OpenList v4.2.10`（AGPL-3.0）与 `rclone v1.76.1`（MIT）；移动端采用零裁剪全量官方 OpenList 联编（iOS 为 LiveContainer 专用延迟加载 `DriveEngine.framework`，Android 为 16 KB 对齐 `libdrive.so`）。可连接远端 OpenList 与独立 [WebDAV](../backend/internal/openlist/webdav.go) | [P0-01](ROADMAP.md#p0-01)、[P1-02](ROADMAP.md#p1-02) |
| 内核与凭据 | 桌面有进程监控、更新与备份路径，移动端有容器适配 | **部分**。桌面子进程可独立重启与升级；iOS 效仿 Glass 将 Go 运行时隔离进延迟 `dlopen` 的 `DriveEngine.framework`，并在加载前设置 `GODEBUG=asyncpreemptoff=1`，支持改包名重签后的容器路径迁移。四端物理真机与 LiveContainer 实机仍待验 | [P0-01](ROADMAP.md#p0-01)、[P2-01](ROADMAP.md#p2-01) |
| 应用内后台 | [macOS 管理页](https://github.com/fufh28ncf29/OpenListDrive-Glass/blob/5c914e6d1530fe77a739ac232c4418fc31abea41/Sources/OpenListDriveApp/Views/NativeAdminView.swift) 有存储、用户、元信息与设置；[Windows 管理页](https://github.com/fufh28ncf29/OpenListDrive-Glass/blob/5c914e6d1530fe77a739ac232c4418fc31abea41/windows/src/OpenListDrive.App/Views/NativeAdminPage.xaml.cs) 也有多类管理入口 | **已验（待实机）**。[后台控制台](../frontend/src/Mounts.tsx) 与 [扩展面板](../frontend/src/AdminPanels.tsx) 覆盖本机及显式切换后的远端存储管理（含全部重载 `load_all`、全非系统存储编辑）、用户与 16 位权限、路径元信息与站点设置脱敏；普通用户与访客经 `403` 双拦截。生产远端站点与四端真机待实测 | [P0-02](ROADMAP.md#p0-02)、[P1-01](ROADMAP.md#p1-01) |
| 官方 JSON 导入 | Glass 桌面有数据库备份与管理操作。数据库备份、官方 JSON、客户端资料是三类数据 | **已验（待真机实测）**。[恢复页](../frontend/src/Restore.tsx) 与 [restore.go](../backend/internal/transport/httpapi/restore.go) 已彻底废除 21 驱动硬编码白名单，支持内核全部 93 个非 `Local` 官方驱动、六类结构化原因码、停用项按需导入、局域网 HTTP / 自签显式确认以及 `Crypt`/`Alias`/`Chunk`/`Strm` 通用依赖排序，保留原备注与代理策略 | [P0-02](ROADMAP.md#p0-02)、[P0-03](ROADMAP.md#p0-03) |
| 驱动覆盖 | 旧桌面可向完整服务读取动态 Schema，驱动数量随内核变化 | **已验（94/94 驱动全量对齐，真实云盘授权待实测）**。桌面直接使用官方 `OpenList v4.2.10` 二进制，移动端零裁剪导入 `drivers`、`internal/archive`、`internal/offline_download`（零篡改 `router.go`），CI 强制校验 94/94 官方驱动零缺失。[表单页](../frontend/src/DriverForm.tsx) 支持全部驱动搜索筛选、动态渲染与自动推断授权向导；仅 `Local` 保留平台沙盒边界。交互式 OAuth/扫码仍在 P1-R4 规划 | [P0-02](ROADMAP.md#p0-02)、[REFACTOR_PLAN.md](REFACTOR_PLAN.md) |
| 资料迁移 | Glass 有 `metadata.db`、`glass-engine.db` 与旧库导入逻辑 | **部分**。[离线转换器](../packaging/glass_profile.py) 支持单库/多库只读快照与 WAL 核验，兼容 `movie`/`tv`/`video_personal`、Windows `gallery_settings`、macOS `photo_sources`、v1/v2 `book_highlights`、`bookmarks_json` 及 UUID 大小写变体。合法 `.epub` CFI 经 [Go 核验](../backend/internal/media/books/cfi.go) 双向映射章节偏移并保留 `cfi`，未确认项与跨库冲突只进报告。尚无一键迁移，真实旧设备库待实测 | [P0-03](ROADMAP.md#p0-03) |
| 本机配置导出与恢复 | [桌面协调器](https://github.com/fufh28ncf29/OpenListDrive-Glass/blob/5c914e6d1530fe77a739ac232c4418fc31abea41/Sources/OpenListDriveApp/State/AppCoordinator.swift) 有备份管理路径 | **部分**。[资料恢复](P0_RECOVERY.md) 支持站点级加密备份、可选挂载（覆盖全部非系统驱动）、预览未写入明细（`reasons`）、同 `(kind, root.path)` 目录去重、EPUB 版本绑定与事务撤销。账号需先登录，挂载导入独立确认。诊断 ZIP 只用于排障 | [P0-03](ROADMAP.md#p0-03) |

### 当前版本导入路径

桌面侧栏或手机「管理」→「OpenList 后台管理」→「导入备份」→「预览备份」→ 勾选 →「确认导入」。支持官方后台导出的明文与 CryptoJS AES 加密 JSON（上限 16 MiB、1000 项，单项 `addition` 上限 512 KiB）。仅拦截系统托管 `/本机文件` 冲突、`Local` 任意宿主机路径（`platform_sandbox_restricted`）与内核未注册驱动（`driver_not_registered`）；原备份中停用挂载可按需勾选并以停用状态导入；局域网 NAS 的 `http://` 或自签证书挂载经界面显式风险确认后可导入（公网仍严格要求 HTTPS）。依赖项支持 `Crypt`、`Alias`、`Chunk`、`Strm` 拓扑排序。

看到“配置已保存”仍需确认驱动已加载并能列目录。原服务器用户、站点设置、元信息、分享和 Glass 阅读记录不会随本次导入自动覆盖。自动化验证采用脱敏合成样例，真实各网盘账号与四端真机仍待实测。

## 2. 文件、系统集成、同步与传输

| 能力 | Glass 已有基础 | New 当前行为与边界 | 后续 |
| --- | --- | --- | --- |
| 文件浏览与操作 | 各平台独立目录缓存、浏览、预览和操作菜单 | **已验**。[文件页](../frontend/src/FileBrowser.tsx) 有列表、网格、排序、键鼠与长按菜单、多选、上传、新建、改名、复制、移动、删除和收藏。覆盖 254 项追加与返回定位等场景 | [P1-02](ROADMAP.md#p1-02) |
| 搜索、容量、分享 | 桌面有本地与服务端搜索、分享、容量及只读保护等路径，受驱动支持限制 | **部分**。[文件搜索](../frontend/src/Discovery.tsx) 默认使用目录索引，可切换到当前账号可见的站点全局搜索，依赖服务端索引。打开命中项时重新核对父目录。容量按当前挂载查询，未知时不估算。支持 Go 站点及路径保护。远端 OpenList 可[创建与撤销限时分享](../frontend/src/Shares.tsx)。独立 DAV 和仅本机可见的内核不提供分享。不同挂载可能指向同一网盘，未相加为全站总量。普通删除明确为永久删除 | [P1-02](ROADMAP.md#p1-02) |
| 图片、PDF、文本 | macOS 有 Quick Look，Windows 有画廊和系统打开路径 | **已验（Wave 2 补齐 PDF 目录/文本层/缩放）**。[预览](../frontend/src/Media.tsx) 支持适应窗口、缩放、旋转、翻页和 PDF.js 内联阅读。文本预览限 4 MiB。[PDF](../frontend/src/PDF.tsx) 在 4 MiB 以内整份打开，更大文件至 512 MiB 走单段 Range，翻页复用文档，现已支持可折叠目录抽屉、`TextLayer` 文本选中与 50%–250% 缩放。系统 Quick Look、复杂扫描件及低内存真机仍待验 | [P1-02](ROADMAP.md#p1-02) |
| Windows 资源管理器 / 盘符 | [CFAPI](https://github.com/fufh28ncf29/OpenListDrive-Glass/blob/5c914e6d1530fe77a739ac232c4418fc31abea41/windows/src/OpenListDrive.CloudFiles/CloudFilesProvider.cs) 有占位、下载与释放代码，另有虚拟盘和右键入口 | **部分（Wave 2 已落地 `rclone mount` + WinFsp 盘符，CFAPI 待补）**。桌面端 [rclone_mount.go](../backend/internal/tools/rclone_mount.go) + [System.tsx](../frontend/src/System.tsx) 已移植 Glass `RcloneAutoTuner` 并支持 WinFsp 盘符挂载（三档预设、进程内密码混淆、回环 RC）；原生资源管理器 CFAPI 占位与释放空间仍在 P1-03 规划 | [P1-03](ROADMAP.md#p1-03) |
| macOS Finder | [WebDAV 挂载](https://github.com/fufh28ncf29/OpenListDrive-Glass/blob/5c914e6d1530fe77a739ac232c4418fc31abea41/Sources/OpenListService/WebDAVMountManager.swift)、rclone、FSEvents；[旧版限制](https://github.com/fufh28ncf29/OpenListDrive-Glass/blob/5c914e6d1530fe77a739ac232c4418fc31abea41/docs/KNOWN_LIMITATIONS.md) 已明确移除 File Provider 扩展 | **已接入（Wave 2 已落地，待真机实测）**。[rclone_mount.go](../backend/internal/tools/rclone_mount.go) 与 [desktop_mounts.go](../backend/internal/transport/httpapi/desktop_mounts.go) 已移植 Glass 免证书 Finder WebDAV 挂卸载、`/sbin/mount` 发现、`rclone nfsmount`（Finder 安全 1 MiB 块/零预读）及 FUSE-T 探测，移动端自动隐藏 | [P1-04](ROADMAP.md#p1-04) |
| 上传下载 | [桌面传输引擎](https://github.com/fufh28ncf29/OpenListDrive-Glass/blob/5c914e6d1530fe77a739ac232c4418fc31abea41/Sources/OpenListSyncEngine/TransferEngine.swift) 有递归队列、限速、历史和批量控制 | **部分**。有分块上传、直接下载、[单文件传输](../backend/internal/transfer)、持久任务和按任务显示的控制。分片上传记录每片摘要并在重启/完成前复核前缀，拒绝损坏或缺失前缀；Go 远端到本地下载支持强 ETag 跨进程断点续传、前缀哈希核验、远端变更冲突清理与取消自动清理。已接入[递归下载](../backend/internal/transport/httpapi/folder_download.go)，保留目录、空文件夹及配套文件。批量操作、限速和 ETA 待补 | [P0-05](ROADMAP.md#p0-05)、[P1-05](ROADMAP.md#p1-05) |
| 文件夹同步 | 有本机任意目录监听、方向、过滤、增量与冲突处理 | **部分（Wave 2 已接入 `fsnotify` 实时监听）**。[同步中心](../frontend/src/Sync.tsx) 与 [watcher.go](../backend/internal/sync/watcher.go) 支持双向、仅上传、仅下载、忽略、定时、`fsnotify v1.10.1` 递归防抖变更监听（跳过 `.drive-trash` / `.drive-*.part`）、预演与冲突。大规模真实挂载待验 | [P0-05](ROADMAP.md#p0-05)、[P1-05](ROADMAP.md#p1-05) |
| 跨设备数据 | [CloudRunner](https://github.com/fufh28ncf29/OpenListDrive-Glass/blob/5c914e6d1530fe77a739ac232c4418fc31abea41/engine-go/internal/syncmeta/cloud_runner.go) 使用 Glass 增量格式 | **部分**。[New 同步](../backend/internal/sync/replica.go) 使用 `drive-meta-设备-序号.json`，有范围选择和手动触发。全部 7 个范围（收藏、偏好、进度、媒体标签、含可逆 EPUB CFI 的文件书签、已看与歌单）已通过双机离线并发 LWW、墓碑删除、未索引阻断恢复及浏览器 7 范围面板回归，待推送期间禁止移除对应范围。真实双设备外网实测待验，不能直接混用 Glass 日志 | [P0-05](ROADMAP.md#p0-05) |
| 历史版本与回收站 | 旧版也受 OpenList 与网盘接口限制 | **待补**。当前 [状态接口](../backend/internal/transport/httpapi/server.go) 的 `trash`、`versions` 为 false。同步删除策略不等于网盘全局回收站 | [P1-02](ROADMAP.md#p1-02)、[P0-05](ROADMAP.md#p0-05) |

## 3. 四个中心与播放

| 能力 | Glass 已有基础 | New 当前行为与边界 | 后续 |
| --- | --- | --- | --- |
| 目录库、索引 | 旧原生库与 Go 引擎并行过渡 | **已验（已补大目录性能与流式边扫边显）**。SQLite `004.sql` 覆盖索引 + `RefreshBrowse` 单飞/SWR/大目录首千项即显 + 120 秒/64 MiB 上游大目录放宽 + 前端缩略图 6 并发限流；四大中心均已实现 4 并发元数据读取、批次流式提交（边扫边展示）、实时扫描进度条与取消，以及默认跳过群晖 `@eaDir` / `#recycle` / `._*`（Glass `ignore-rules.json`）。超大万项真实挂载仍待真机实测 | [P0-06](ROADMAP.md#p0-06) |
| 时光相册 | [Windows 时间轴](https://github.com/fufh28ncf29/OpenListDrive-Glass/blob/5c914e6d1530fe77a739ac232c4418fc31abea41/windows/src/OpenListDrive.App/Views/PhotosPage.xaml.cs) 有等高行、回忆与照片详情，其他端实现有差异 | **部分（已统一接入群晖 Photos、`imagemeta` EXIF 与流式扫描）**。支持 OpenList 目录库与在线群晖 Photos 统一切换；横竖图弹性布局、按月定位、搜索、收藏、隐藏、多选和滑动预览；EXIF 引擎为 `evanoberholster/imagemeta v1.0.0`（含 GPS 经纬度与镜头参数）。快速年月拖动、回忆和地图仍缺 | [P0-06](ROADMAP.md#p0-06)、[P1-10](ROADMAP.md#p1-10)、[P2-02](ROADMAP.md#p2-02) |
| HEIC 与实况 | 有原生解码、同名照片与动态资源预览 | **已接入**。HEIC 走 `gen2brain/heic` + `imagemeta` 预览与 EXIF，实况通过 `motionFileId` 关联视频，原始文件分别保留。错配、跨页与不同设备编码仍需样片验证 | [P0-06](ROADMAP.md#p0-06) |
| 视频与续播 | Windows 有 mpv，移动端有 [Android LibVLC](https://github.com/fufh28ncf29/OpenListDrive-Glass/blob/5c914e6d1530fe77a739ac232c4418fc31abea41/mobile/android/src/main/java/io/openlistdrive/mobile/CompatiblePlayer.kt) 和 [iOS MobileVLCKit](https://github.com/fufh28ncf29/OpenListDrive-Glass/blob/5c914e6d1530fe77a739ac232c4418fc31abea41/mobile/ios/CompatibleVideo.swift) 兼容路径 | **部分（Wave 2 桌面 mpv 已配齐 `uosc 5.13.0` + `thumbfast`）**。[预览](../frontend/src/Video.tsx) 有倍速、跳转、重试及续播。[原生播放](../backend/internal/transport/httpapi/player.go) 可从当前位置启动：桌面 mpv v0.42.0（随包集成 Glass `uosc` 中文现代控制条与 `thumbfast` 缩略图预览）、Android Media3 1.6.1 + Jellyfin FFmpeg 软解扩展 `1.6.1+2`（16 KB 对齐）、iOS `AVPlayer` + 按需 `MobileVLCKit 3.7.3`；已自动化验证 10→40 分钟跨重启续播。四端真机与 >2 GiB 原片实测待验 | [P0-04](ROADMAP.md#p0-04) |
| 解码工具 | 各平台播放器、探测及转码能力不同 | **已验（桌面）/ 部分（移动）**。桌面 [打包脚本](../packaging/media_bundle.py) 随包提供官方 `OpenList v4.2.10`、官方 `rclone v1.76.1`、`mpv v0.42.0`（+ `uosc 5.13.0` / `thumbfast`）、Windows 不可变 `FFmpeg-Builds` `n8.1.4` GPL 动态库版与 macOS `FFmpeg 6.1.1`，并支持硬件 H.264 编码探测（`videotoolbox`/`nvenc`/`qsv`/`amf`/`mf` 自动回退 `libx264`）。iOS 随附 `MobileVLCKit 3.7.3`；Android 随包集成 `media3-ffmpeg-decoder:1.6.1+2`；移动端仍缺独立 `ffprobe`/`ffmpeg` 抽帧 | [P0-04](ROADMAP.md#p0-04)、[MATURE_COMPONENTS_SCAN.md](MATURE_COMPONENTS_SCAN.md) |
| 自摄视频与侧车隐藏 | [Glass 规则](https://github.com/fufh28ncf29/OpenListDrive-Glass/blob/5c914e6d1530fe77a739ac232c4418fc31abea41/docs/CINEMA.md) 按缺失项补 NFO、封面，可按设置写回 | **已验（已完整移植 Glass `media-sidecars.json` 与 `personal.mjs`，待真机复核）**。文件页[分页前侧车配对](../backend/internal/store/sidecars.go)完整隐藏 NFO（含剧集根 `tvshow.nfo`/`movie.nfo`/`season.nfo`）、`-poster`/`_poster`/`-thumbnail`/`_thumb`/`-fanart`/`-backdrop`/`-landscape`/`-banner`/`-clearlogo`/`season*-poster`/`.vsmeta`/`.bif` 并自动为子文件夹挂载封面海报；个人视频保持零外查与零自动改名，但已开放本地 `ffprobe` + `ffmpeg` 12% 位置抽帧补齐 NFO 与海报（`POST /cinema/writeback`，同目录同名多格式自动跳过），支持单条与批量一键补齐 | [P1-06](ROADMAP.md#p1-06) |
| 电影、剧集与动漫 | [Windows 影院](https://github.com/fufh28ncf29/OpenListDrive-Glass/blob/5c914e6d1530fe77a739ac232c4418fc31abea41/windows/src/OpenListDrive.App/Views/CinemaPage.xaml.cs) 有 TMDB、Bangumi、指定 ID 与选集 | **已接入（Wave 1 已补齐 TMDB v3 + Bangumi）**。[New 影院](../frontend/src/Cinema.tsx) 与 [`providers.go`](../backend/internal/media/cinema/providers.go) 已移植 Glass 的 **TMDB v3 API**（可选脱敏 API Key，保存后隐藏回显）与 **Bangumi 官方 API**（免 Key 番剧搜索与详情），与豆瓣、IMDb 并列支持选集、已看、资料纠错、锁定、命名计划及确认写回 | [P1-06](ROADMAP.md#p1-06) |
| 音乐与歌词 | 有平台音频会话、后台控制及多源歌词，平台深度不同 | **部分（Wave 1 已补齐网易云/QQ/LRCLIB 双语歌词）**。[音乐页](../frontend/src/Music.tsx) 与 [`music.go`](../backend/internal/media/music/music.go) 支持迷你条、队列、歌单、循环、随机、同目录 LRC、内嵌歌词，以及按需启用的多源双语同步歌词（`online` 自动聚合 / `lrclib` / 网易云 `netease` / QQ 音乐 `qq`，含时间戳原文与翻译对齐，默认 `auto` 不外查）。跨页连续播放与锁屏/耳机控制待补 | [P1-07](ROADMAP.md#p1-07) |
| 图书与书源 | [共享阅读器](https://github.com/fufh28ncf29/OpenListDrive-Glass/blob/5c914e6d1530fe77a739ac232c4418fc31abea41/shared/book-reader/glass-reader.html) 有排版、笔记、搜索、导出和朗读 | **已接入（Wave 1 已直接吸纳 Glass `foliate-js`）**。已将 Glass `shared/book-reader`（16 个 ESM 模块）落地至 [`frontend/public/book-reader/`](../frontend/public/book-reader/) 并通过 [`FoliateReader.tsx`](../frontend/src/FoliateReader.tsx) 接入 [`Books.tsx`](../frontend/src/Books.tsx)，支持 **EPUB / MOBI / AZW3 / KF8 / FB2 / CBZ** 原版图文排版、4 套主题、单栏/双栏/滚动、目录、全文搜索、多色 CFI 批注书签，以及 EPUB 一键切换纯文本与 TXT/MD 轻量模式。[书源](../backend/internal/media/books/source.go) 仍待扩展完整 Legado 规则与 TTS 朗读 | [P1-08](ROADMAP.md#p1-08) |

## 4. NAS、维护与平台

| 能力 | Glass 已有基础 | New 当前行为与边界 | 后续 |
| --- | --- | --- | --- |
| DSM 与容器 | [Windows 设备页](https://github.com/fufh28ncf29/OpenListDrive-Glass/blob/5c914e6d1530fe77a739ac232c4418fc31abea41/windows/src/OpenListDrive.App/Views/DevicesPage.xaml.cs) 与 [iOS NAS 页](https://github.com/fufh28ncf29/OpenListDrive-Glass/blob/5c914e6d1530fe77a739ac232c4418fc31abea41/mobile/ios/NasDevicesView.swift) 包含 QuickConnect、Docker、文件及照片相关操作 | **已验（已补全账号密码直输、钥匙串持久化与自动重连，待真实群晖实测）**。[NAS 页](../frontend/src/Nas.tsx) 与 [internal/nas](../backend/internal/nas/) 支持添加/编辑设备时直接输入账号、密码、OTP 与局域网自签 HTTPS 开关并自动登录，经本机安全钥匙串加密持久保存凭据且重启自动重连，修复首次多端点/QuickConnect 自动回退，完整覆盖 DSM Auth v7 + `X-SYNO-TOKEN`、卷和硬盘、容器启停与真实 `stdout`/`stderr` 日志、镜像/网络/Compose 项目、File Station 及 Tailscale 节点 | [P1-09](ROADMAP.md#p1-09) |
| Synology Photos | 旧版有群晖照片来源，Windows 有分类及时间轴 | **已验（Wave 2 已完整移植，待真实群晖实测）**。[dsm_extended.go](../backend/internal/nas/dsm_extended.go)、[SynologyPhotos.tsx](../frontend/src/SynologyPhotos.tsx) 与 [Center.tsx](../frontend/src/Center.tsx) 已支持个人空间（`SYNO.Foto`）与共享空间（`SYNO.FotoTeam`）能力探测、时间线、相册、人物、地点、主题、搜索与认证缩略图代理，并直接接入时光相册顶栏数据源切换 | [P1-10](ROADMAP.md#p1-10) |
| 远程下载 | 支持 NAS 上 OpenList/aria2 与 qBittorrent | **已接入**。本机站点、NAS 服务和 qBittorrent 路径映射已分开；OpenList 离线下载工具已改为动态探测（`/api/public/offline_download_tools`），不再写死 `aria2`。真实 NAS 待验 | [P1-09](ROADMAP.md#p1-09) |
| 服务、日志和系统入口 | 桌面有托盘或菜单栏、登录启动、通知和更新路径 | **部分**。[服务与诊断](../frontend/src/System.tsx) 有状态、资源设置、系统盘挂载、审计、日志、清缓存和脱敏导出。系统常驻、更新回退和异常恢复仍有差距 | [P2-01](ROADMAP.md#p2-01) |
| 包与设备 | Glass 有不同架构及 LiveContainer 专项构建路径 | **已验（待真机实测）**。New 发布 Windows x64 EXE、macOS Intel/Apple Silicon 通用 DMG、Android ARM64 16 KB 对齐临时签名 APK、iOS ARM64 LiveContainer 优化未签名 IPA（采用延迟加载 `DriveEngine.framework` + `GODEBUG=asyncpreemptoff=1` + `@loader_path/Frameworks` + `MobileVLCKit.framework`，已通过 CI 模拟改包名深度重签校验）。四端物理真机仍待实测 | [P0-01](ROADMAP.md#p0-01)、[P2-03](ROADMAP.md#p2-03)、[D-01](ROADMAP.md#d-01) |

## 5. 验证记录

P0 至本轮 P1-02 的代码基线、工作流和未验项见 [项目交接](../PROGRESS.md)。以下为改动前的历史记录。

- [真实内核与浏览器](https://github.com/fufh28ncf29/openlist_drive_new/actions/runs/52463895917) 通过内核集成测试和 2 + 16 项浏览器用例。查看 [真实内核用例](../frontend/tests/linked.spec.ts) 与 [界面用例](../frontend/tests/drive.spec.ts)，其中网盘和备份使用测试样例。
- [桌面播放器](https://github.com/fufh28ncf29/openlist_drive_new/actions/runs/52463895980) 验证本地解码与串流交接。[平台适配](https://github.com/fufh28ncf29/openlist_drive_new/actions/runs/52464607950)、[四端原生检查](https://github.com/fufh28ncf29/openlist_drive_new/actions/runs/52464607959)、[四端发布](https://github.com/fufh28ncf29/openlist_drive_new/actions/runs/52462435247) 均已通过。检查修复晚于安装包，未更改客户端实现。
- 尚无本轮设备证据证明 LiveContainer 冷启动、真实网盘令牌刷新、真实群晖、超大库、弱网长视频或跨版本数据恢复已通过。接手时按场景补证据，勿用成功构建代替真机结论。
