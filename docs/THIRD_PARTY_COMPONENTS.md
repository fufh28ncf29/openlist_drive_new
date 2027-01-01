# 第三方组件专项核查与替代方案

## 四中心增量复用记录 · 2027-01-02

| 来源与许可 | 使用范围 | 修改与回退 |
| --- | --- | --- |
| [tidwall/gjson v1.20.1](https://github.com/tidwall/gjson/blob/v1.20.1/gjson.go)、[match v1.1.1](https://github.com/tidwall/match/tree/v1.1.1)、[pretty v1.2.0](https://github.com/tidwall/pretty/tree/v1.2.0)，均为 MIT | [rules.go](../backend/internal/media/books/rules.go) 直接调用 GJSON 校验、路径取值和数组迭代。match 与 pretty 是传递依赖，go.sum 锁定摘要。 | 未改上游。项目限制可传入的路径语法，独立处理 Go 正则清理。先撤回预检页面，再撤回 Go 提交，保留旧 CSS 与同源检查。 |
| [Aminark/legado-ios d5d876d](https://github.com/Aminark/legado-ios/tree/d5d876d91aa058e99134e1ee2f5884db732ea51d/Sources/LegadoCore)，GPL-3.0 | 对照 Import/BookSourceImporter.swift、RuleEngine/RuleExpression.swift、JSONPathEvaluator.swift、RegexEvaluator.swift 的预检、路径和替换语义。 | 额外核对 [HTMLRuleEvaluator.swift](https://github.com/Aminark/legado-ios/blob/d5d876d91aa058e99134e1ee2f5884db732ea51d/Sources/LegadoCore/RuleEngine/HTMLRuleEvaluator.swift) 与 Tests/LegadoCoreTests/Fixtures/synthetic-html-rules.json。使用 [goquery v1.10.3](https://github.com/PuerkitoBio/goquery/tree/v1.10.3) 与 [Cascadia v1.3.3](https://github.com/andybalholm/cascadia/tree/v1.3.3) 的选择、过滤及切片功能（均 MIT，未改上游）。撤销 HTML 规则适配提交即可回退。同时对照 [SearchViewModel.swift](https://github.com/Aminark/legado-ios/blob/d5d876d91aa058e99134e1ee2f5884db732ea51d/App/Features/Search/SearchViewModel.swift) 与 BookshelfReadViewModel.swift 的搜索取消、逐源显示和进度保留。仅参考行为，未复制 Swift 源码，也未打包其脚本引擎。只支持 [API 规范](../backend/API_SPEC.md) 中列明的子集。 |
| [React Virtuoso 4.18.28](https://github.com/petyosi/react-virtuoso/tree/react-virtuoso%404.18.28/packages/react-virtuoso)，MIT | [搜书结果](../frontend/src/centers/BookSearch.tsx)、[文本目录](../frontend/src/Books.tsx)、[书源预检](../frontend/src/centers/SourceImport.tsx) 与 [播放队列](../frontend/src/Music.tsx) 直接使用原包，按可见范围渲染。 | 保留原依赖和单音频会话。还原相关视图即可回退。 |
| [Glass 5c914e6](https://github.com/fufh28ncf29/OpenListDrive-Glass/tree/5c914e6d1530fe77a739ac232c4418fc31abea41/windows/src/OpenListDrive.App/Views)，MIT | 对照 PhotosPage、MusicPage、CinemaPage 和 BooksPage 的 XAML 事件处理。 | 参考可见项加载与播放交互。沿用 React、TanStack Virtual 和同一套 Go 服务，无第二套原生界面。 |

## PR #17 直接复用的依赖

| 依赖与许可 | 使用位置 | 边界 |
| --- | --- | --- |
| [React Virtuoso 4.18.28](https://github.com/petyosi/react-virtuoso/tree/react-virtuoso%404.18.28/packages/react-virtuoso) · MIT | [MusicCenterView.tsx](../frontend/src/centers/MusicCenterView.tsx) 用 Virtuoso 对接外部滚动容器，固定行高并按可见范围触发下一页 | 直接使用 npm 发行包，锁定完整性摘要。音频仍复用共享 HTMLAudioElement。全屏界面、播放队列和歌词交互由项目维护 |
| [moistari/rls v0.5.13](https://github.com/moistari/rls/blob/v0.5.13/rls.go) · MIT | [model.go](../backend/internal/media/cinema/model.go) 调用 ParseString 识别发行标签、片名、年份和季集 | Go 模块依赖，保留 [go-parse-torrent-name](https://github.com/middelink/go-parse-torrent-name/blob/3ff4efacd4c4/parser.go) 的 MIT 兼容逻辑与中文季集处理。在线匹配和文件写入仍由本项目负责 |

两项依赖均未修改上游。对照了 Glass 的 [MusicPage](https://github.com/fufh28ncf29/OpenListDrive-Glass/blob/5c914e6d1530fe77a739ac232c4418fc31abea41/windows/src/OpenListDrive.App/Views/MusicPage.xaml.cs)、[CinemaPage](https://github.com/fufh28ncf29/OpenListDrive-Glass/blob/5c914e6d1530fe77a739ac232c4418fc31abea41/windows/src/OpenListDrive.App/Views/CinemaPage.xaml.cs) 和 [scraper](https://github.com/fufh28ncf29/OpenListDrive-Glass/blob/5c914e6d1530fe77a739ac232c4418fc31abea41/engine-go/internal/scraper/scraper.go)。本次仅参考其行为，沿用仓库已有资料源适配器。回退时同时撤销 PR #17 的源码与依赖锁文件。

## 历史核查

- **审计日期**：2026-12-29
- **审计基线**：`fufh28ncf29/openlist_drive_new` 主分支 `844bc6d`（`v0.3.0-device.8`）
- **核心选型铁律（社区/官方已有成熟预编译包的绝不自行重写）**：
  1. 官方完整预编译组件
  2. 官方 SDK、动态库、静态库
  3. 成熟且维护活跃的社区预编译组件（须有可复核 Release、SHA-256 校验与清晰许可证）
  4. 官方原版完整源码与官方构建流程（零驱动裁剪、零脆弱补丁）
  5. 必要的最小范围原生适配层
  6. 确实没有成熟实现时才自行开发

---

## 一、全项目第三方组件与功能模块对照总表

| 组件 | 当前实现 | 官方现有方案 | 是否存在预编译包 | 是否重复造轮子 | 功能差距 | 推荐处理方式 | 优先级 |
| --- | --- | --- | --- | --- | --- | --- | --- |
| **OpenList（桌面：Windows / macOS）** | `backend/host/link.py` + `service.go.in` 自行拼装并裁剪源码（仅 20/87 驱动包），丢弃 `archive` 与 `offline_download`，文本篡改 `server/router.go` | `OpenListTeam/OpenList` 官方 Release（最新 `v4.2.10`）；官方 `OpenList-Desktop` 直接打包为 sidecar | **是**（Windows x64/ARM64、macOS arm64/x64 完整官方预编译二进制） | **是**（严重裁剪重写启动封装） | 缺失 72 个驱动、压缩包引擎、11 种离线下载工具、无法独立热重启与升级 | **直接替换为官方完整预编译 `openlist` 二进制**，由 `drive-sidecar` 以受控子进程托管于 `127.0.0.1` 随机端口，附 SHA-256 锁定 | **P0** |
| **OpenList（移动端：Android / iOS）** | 同上裁剪版源码联编入 `libdrive.so` / `libdrive.a` | `OpenListTeam/OpenList` 完整源码 + `OpenListTeam/OpenList-Mobile` 构建流程（`OpenListApp/OpenListLib` 已停更 17 个月不可用；官方 Android 独立 CLI 存在 W^X 与 16 KB 对齐待核验限制） | **部分**（Android 有独立 CLI 二进制但非 JNI 库；iOS **无**官方预编译库且禁止子进程） | **是**（跳过官方 `drivers/all` 手写 20 驱动列表） | 缺失 72 个驱动、压缩包引擎、离线下载工具；脆弱字符串修改 `router.go` | **零裁剪导入完整官方 `drivers`、`internal/archive`、`internal/offline_download`**，使用占位 `public/dist/index.html` 或 `DistDir` 彻底消除上游源码补丁 | **P0** |
| **FFmpeg / ffprobe（桌面）** | `packaging/media-lock.json` 打包社区 `eugeneware/ffmpeg-static@b6.1.1`（仅 Win x64、macOS arm64/x64）；`backend/internal/tools/tools.go:196,262` 仅软编 `libx264` 且窄格式白名单 | `BtbN/FFmpeg-Builds`（2026-12-29 每日构建含 Win64/WinARM64/Linux64/ARM64，含 n8.1 稳定支线）；macOS 有 `mpvkit/MPVKit` `FFmpeg-all.zip` | **是**（Windows x64/ARM64、macOS arm64/x64 均有活跃预编译包） | **否**（未自编，但选型偏旧且功能受人为限制） | 缺少 Windows ARM64；FFmpeg 6.1.1 版本偏旧；`tools.go:196` 白名单误拦 `.ts`/`.flv`/`.wmv`/`.rmvb`；转码未利用硬件加速 | **升级桌面预编译源至 `BtbN/FFmpeg-Builds`（含 WinARM64）与 macOS 新版静态/框架构建**；放宽合理封装支持并评估按硬件探测启用 VideoToolbox/MediaFoundation/NVENC | **P0** |
| **FFmpeg / ffprobe（移动端：Android / iOS）** | **完全缺失**（`device.yml` 仅桌面拉取 `DriveMedia`，移动端 `capabilities.ffmpeg/ffprobe` 恒为 `false`） | `arthenica/ffmpeg-kit` 已于 2025/2026 正式归档（`archived: true`）；Apple 端有活跃 `mpvkit/MPVKit` `v1.1.1`（2026-12-14）预编译 `Libav*.xcframework`（含 GPL/LGPL）；Android 端可由 `mpv-android-lib` / `jellyfin-androidx-media` 补齐解码，探测/缩略图辅以系统 `MediaMetadataRetriever` | **是**（iOS：`MPVKit` `Libav*.xcframework`；Android：`mpv-android-lib` 内嵌 libav + 系统框架） | **否**（纯属功能缺失，但在文档中易误导） | 移动端完全无法生成视频缩略图、无法探测多音轨/字幕、无法解析 MOV 实况 `content.identifier` | **iOS 复用 `MPVKit` 预编译 FFmpeg/libmpv XCFramework；Android 复用 `mpv-android-lib` + 原生 `MediaMetadataRetriever` 补齐探测与缩略图** | **P0** |
| **mpv / libmpv（桌面）** | `packaging/media-lock.json` 打包官方 `mpv-player/mpv@v0.42.0` 独立应用（缺 Win ARM64）；`httpapi/player.go:125-132` 独立弹外置窗口 + `position.lua` 轮询文件 | `mpv-player/mpv` 官方 `v0.42.0`（2026-11-05）同时发布 `mpv` 可执行包与 **Windows x64/ARM64 `libmpv` 预编译开发包**；macOS 有 `mpvkit/MPVKit` `Libmpv.xcframework` | **是**（官方 Windows x64/ARM64 `libmpv` + macOS `MPVKit` `Libmpv.xcframework`） | **否**（已复用 mpv，但集成形态割裂） | 独立弹窗脱离 React UI，无法在统一界面中做选集/片头跳过/音轨字幕切换，且缺 Windows ARM64 | **短期补齐 Win ARM64 并接入 mpv JSON IPC 双向控制；中期评估基于官方 `libmpv` 预编译库统一嵌入式渲染** | **P0** |
| **移动端原生视频播放器（Android / iOS）** | Android 仅裸 `androidx.media3:media3-exoplayer:1.5.1`（`NativePlayer.java`）；iOS 仅系统 `AVPlayerViewController`（`player_ios.m`） | Android：`abdallahmehiz/mpv-android` 预编译 `mpv-android-lib-v0.2.1.aar`（2026-11-14）或 `jellyfin/jellyfin-androidx-media` `v1.9.0+1`（Media3 FFmpeg 解码器）或 `libvlc-all`；iOS：`mpvkit/MPVKit` `v1.1.1` `Libmpv.xcframework`（2026-12-14）或 `MobileVLCKit` | **是**（Android AAR / Maven 与 iOS XCFramework 均已存在且 2026 年活跃维护） | **部分**（手写极简播放壳导致格式兼容性严重退化） | iOS `AVPlayer` **完全不能播 MKV/FLV/AVI/DTS/ASS**；Android 裸 `Media3` 缺 AC-3/EAC-3/DTS/TrueHD/ASS，缺音轨字幕切换与倍速面板，不如旧版 Glass | **iOS 接入 `mpvkit/MPVKit` 预编译 `Libmpv.xcframework`（保留 `AVPlayer` 备选）；Android 接入 `mpv-android-lib` AAR（或 `Media3 + jellyfin-androidx-media` 双引擎）** | **P0** |
| **rclone** | **未打包**；`backend/internal/tools/tools.go:152-176` 仅通过 `rclone rcat` 把 Go 字节流写本地临时文件（实质假集成） | `rclone/rclone` 官方 Release `v1.76.1`（2026-12-09，MIT），提供 Win x64/ARM64、macOS arm64/x64、Linux 全架构预编译包；`OpenList-Desktop` 与 `Glass` 均直接随包集成 | **是**（官方全桌面架构预编译包，MIT 许可） | **是**（放弃 rclone，另行手写 `transfer/` 与 `sync/`） | 无真正多线程并发续传、无全局限速、无 VFS 缓存挂载（macOS Finder/虚拟盘依赖） | **桌面端直接打包官方 `rclone v1.76.1` 预编译二进制**，删除无意义的 `rclone rcat` 代码，通过 localhost RC API 接管大文件并发传输、限速与 VFS 挂载 | **P1** |
| **独立 WebDAV 客户端** | `backend/internal/openlist/webdav.go`（256 行手写 RFC 4918 XML 与 HTTP 逻辑） | OpenList 内置 `WebDav` 驱动（已支持完整 WebDAV）；Go 社区成熟库 `studio-b12/gowebdav` / `emersion/go-webdav`；或 `rclone` | **是**（Go 成熟开源模块 / 内置 OpenList 驱动） | **是**（重复实现 WebDAV 协议解析） | 仅支持 Basic 认证，缺 Digest、非标 XML 命名空间兼容、分块写入等边界处理 | **保留必要只读网关策略，底层协议评估收敛至成熟 WebDAV 库（`emersion/go-webdav`）或统一通过本机 OpenList 托管挂载** | **P2** |
| **电子书阅读器（EPUB / MOBI / AZW3）** | `backend/internal/media/books/book.go` 手写 `zip+goquery` 纯文本剥离 + `cfi.go` 28 KB 自研偏移映射 + `Books.tsx` 纯文本渲染 | `johnfactotum/foliate-js`（MIT，2026-05 活跃维护），支持 EPUB/MOBI/AZW3/FB2/CBZ 原生排版、CFI、目录、全文搜索、多色高亮；旧版 Glass 已四端验证 | **是**（标准 ESM 前端包，零编译直接引入 React） | **是**（高成本重造极简纯文本阅读器） | 丢失 EPUB 全部插图、CSS 排版、目录树、双栏、全文搜索；MOBI/AZW3 仅显示列表却完全无法打开 | **直接引入 `foliate-js` 替换自研纯文本阅读器**，大幅精简自研 `book.go` / `cfi.go`，一步恢复旧版 Glass 完整阅读体验并原生支持标准 EPUB CFI | **P1** |
| **PDF 阅读器** | `frontend/src/PDF.tsx` 使用 `pdfjs-dist@5.7.284` + `PDFDataRangeTransport` 256 KiB 分段按需读取 | Mozilla `pdfjs-dist`（Apache-2.0，行业事实标准） | **是**（NPM 官方预构建 ESM + Worker） | **否**（正确复用） | 仅做了单页 Canvas 翻页，缺少文本层选择、目录大纲（Outline）、全文搜索、缩放与高分扫描件内存压测 | **继续保留 `pdfjs-dist`**，补齐官方文本层、目录导航、缩放与搜索控件 | **P2** |
| **HEIC / Live Photo** | `backend/internal/tools/images.go` 使用 `gen2brain/heic`（WASM/purego）+ `rwcarlsen/goexif`；实况配对依赖 `ffprobe` 读取 MOV `content.identifier` | Go 端 `gen2brain/heic` + `evanoberholster/imagemeta`（更现代 EXIF/HEIC/MP4 元数据解析，比已停止维护的 `rwcarlsen/goexif` 更全）；苹果/安卓端系统原生解码（`ImageIO` / `ImageDecoder`） | **是**（Go 库 + 系统原生框架） | **否**（已复用开源库，但 `goexif` 陈旧且移动端缺 `ffprobe`） | `rwcarlsen/goexif` 2019 年停更（缺 GPS/现代相机字段且曾有 panic）；移动端缺 `ffprobe` 导致 Live Photo 无法按 `content.identifier` 精确配对 | **替换停更的 `rwcarlsen/goexif` 为维护活跃的元数据解析库（或通过移动端原生/FFmpeg 补齐 MOV `content.identifier` 读取）** | **P1** |
| **文件传输与双向同步** | `backend/internal/transfer/*.go` 与 `backend/internal/sync/*.go` 全量手写单文件续传、分片上传、全量遍历对比同步 | 桌面：`rclone`（官方预编译，含 `copy`/`bisync`/限速/重试/校验）；文件监听：`fsnotify/fsnotify`（Go 标准生态） | **是**（`rclone v1.76.1` + `fsnotify`） | **部分**（移动端进程内纯 Go 传输合理；桌面大文件/递归/限速/同步完全在重复造 `rclone` 轮子） | 无递归目录队列、无变化监听（FSEvents/ReadDirectoryChanges）、无真实限速、全量扫描大目录耗时长 | **桌面传输与挂载优先委托 `rclone`；保留 Go 跨设备元数据同步（`replica.go`）与移动端进程内断点引擎，引入 `fsnotify` 做目录监听** | **P1** |
| **Windows Cloud Files API（CFAPI）** | **未实现**（列在 P1-03） | Windows 原生 `cldapi.dll`（Rust `windows-rs` 绑定）；旧版 Glass 已有 `OpenListDrive.CloudFiles` 实现；备选 `rclone mount` + 官方签名 `WinFsp` | **是**（系统原生 API + 可选 `WinFsp` 安装器 + 官方 `rclone`） | **否**（尚未开发） | 尚无 Windows 资源管理器虚拟盘/按需占位体验 | **优先以 `rclone mount` + `WinFsp` 作为快速可靠桌面挂载通道，再按 P1-03 规划基于 Rust `windows-rs` 对接原生 CFAPI 并修复旧版释放空间同步问题** | **P1** |
| **macOS Finder 集成** | **未实现**（列在 P1-04） | `rclone mount` / `rclone serve webdav` + macOS 原生 `mount_webdav`（免付费 Apple File Provider 证书）；旧版 Glass `WebDAVMountManager.swift` 已验证 | **是**（官方 `rclone` + OpenList 内置 `/dav` + macOS 原生 WebDAV） | **否**（尚未开发） | macOS Finder 中尚无对应卷挂载入口 | **直接复用本机 OpenList 原生 `/dav` 或官方 `rclone` 绑定 `127.0.0.1` 挂载到 Finder，绝不自写内核文件驱动** | **P1** |
| **群晖 DSM / Docker / File Station / Synology Photos** | `backend/internal/nas/dsm.go` 手写简版 DSM Auth v6 + 存储/容器启停 | 旧版 Glass 已合法复用 `yuangy1995/dsm-native-client`（`LanStash`，Apache-2.0，支持 QuickConnect、Auth v7 + SynoToken、容器日志/镜像/网络、File Station、Synology Photos 双空间） | **有成熟开源源码参考**（Apache-2.0） | **是**（丢弃已有成熟适配重新写了极简子集） | 缺少 QuickConnect、容器日志/镜像/网络、File Station 及全部 Synology Photos 功能 | **按许可证要求参考/移植 `LanStash` 协议层到 Go `internal/nas/`（注意遵守其 Apache-2.0 条款，不触碰受限条款）** | **P1** |
| **远程下载（qBittorrent / aria2 / OpenList 离线）** | `backend/internal/nas/download.go` + `openlist/offline.go:22`（硬编码 `tool: "aria2"`） | OpenList v4 内置 11 种离线下载工具（`/api/public/offline_download_tools`）+ qBittorrent WebAPI v2 | **是**（OpenList 内核内置） | **部分**（因未导入 `internal/offline_download` 导致本机不可用，且写死 aria2） | 丢失本机离线下载及 Transmission/115/123/PikPak/迅雷等全部官方离线渠道 | **恢复 OpenList `internal/offline_download` 并动态读取 `/api/public/offline_download_tools`，取消 `aria2` 硬编码** | **P1** |
| **影院刮削与媒体库** | `backend/internal/media/cinema/providers.go` 手写豆瓣/IMDb 网页建议接口爬虫；禁止自摄视频补全 | TMDB v3 API、Bangumi API（旧版 Glass 已落地）；**同时 OpenList v4 本身已内置媒体库刮削（TMDB/豆瓣/Google Books）与 `/@emby` 端点** | **是**（官方开放 API + OpenList 内核自带） | **部分**（脆弱网页爬虫替代官方 API；未评估与 OpenList 原生媒体库互通） | 豆瓣/IMDb 建议接口易触发 403/429，无 TMDB/Bangumi、无分季选集完整元数据、自摄缺项不能补齐 | **补齐 TMDB + Bangumi 官方 API 接入与自摄本地 NFO/封面补齐，并评估与 OpenList 原生媒体库数据互通** | **P1** |
| **音乐中心与歌词** | WebView `<audio>` 播放 + `backend/internal/media/music/music.go` 仅查 LRCLIB + `dhowden/tag` | 原生后台音频会话（Windows SMTC / macOS+iOS `MPNowPlayingInfoCenter` / Android Media3 `MediaSessionService`）+ 多源歌词（本地 LRC / LRCLIB / 网易云 / QQ） | **是**（各平台原生媒体会话 SDK + `dhowden/tag`） | **否**（基础功能缺口而非造轮子） | 无后台播放、无锁屏/耳机线控、无跨分页连续播放、仅单歌词源 | **在原生宿主层补齐四端媒体会话与音频焦点，在 Go 层补齐跨页队列与可选多源歌词** | **P1** |
| **书源引擎（Legado）** | CSS、基础 JSON 路径、受限正则清理 | 使用 GJSON 与 Go regexp | 无完整 Swift 运行时 | 部分 | 不支持 XPath、脚本、登录头与复杂过滤 | 预检逐条报告不支持的字段，后续以授权样本增加覆盖 | P1-08 |
| **数据库与本地索引** | `backend/internal/store/store.go` + `migrations/003.sql`（单一 `records` KV 表 + `modernc.org/sqlite` / iOS CGO `libsqlite3`） | 结构化 SQLite 关系表 + SQLite **FTS5** 全文检索 + Keyset 游标分页（旧版 Glass `glass-engine.db` 已验证）；OpenList 内核自带 **Bleve** 全站索引 | **是**（SQLite 原生 FTS5 + OpenList 内置索引） | **是**（用 KV 全表扫自实现内存过滤） | 万项相册/影视/音乐全量 JSON 反序列化内存高、延迟大；未开放本机 OpenList 索引构建 | **将高频媒体表（photos/media/progress/bookmarks/jobs）迁出 `records` KV 桶改为结构化索引表 + FTS5，并暴露 OpenList 索引管理入口** | **P1** |

---

## 二、重点组件深度实证核查

### 1. FFmpeg / ffprobe 专项核查
- **当前集成实况**：
  - 来源：`packaging/media-lock.json`（第 14–37 行），来自 `eugeneware/ffmpeg-static` tag `b6.1.1`（底层为 FFmpeg 6.1.1）。
  - 分发范围：`packaging/media_bundle.py`（第 67–76 行）与 `.github/workflows/device.yml`（第 138 行）仅在 `matrix.host == 'desktop'` 打包 Windows x64、macOS arm64、macOS x64。
  - **四端能力实况对比**：
    - **Windows x64**：有静态 `ffmpeg.exe` / `ffprobe.exe`（6.1.1）；但 `tools.go:196` 写死窄 `-format_whitelist` 拒绝了 `.ts`/`.m2ts`/`.flv`/`.wmv`/`.rmvb`，且 `tools.go:267` 固定纯软件 `-c:v libx264 -threads 2`，**未使用任何硬件加速（NVENC/QSV/AMF/MediaFoundation）**。
    - **Windows ARM64**：**无预编译包**（当前甚至未发布 Win ARM64 安装包）。
    - **macOS arm64 / x64**：有静态 `ffmpeg` / `ffprobe`（6.1.1），同样仅软编 `libx264`，未使用 Apple `VideoToolbox` 硬件加速。
    - **Android ARM64 / iOS ARM64**：**完全没有 FFmpeg 与 ffprobe**！`capabilities.ffmpeg == false`、`capabilities.ffprobe == false`，导致移动端无法做视频抽帧缩略图、多音轨/字幕轨道探测、以及 Live Photo MOV 的 `com.apple.quicktime.content.identifier` 识别。此前 `GLASS_COMPARISON.md` 虽备注“移动包不含桌面工具链”，但 `PROGRESS.md` 将 P0-06（相册/实况）与 P0-04（解码工具）标为已收口，掩盖了移动端视频缩略图与实况元数据缺失的事实。
- **成熟社区预编译包核实（2026-12-29 实查）**：
  - **Windows x64 + ARM64 & Linux**：`BtbN/FFmpeg-Builds`（2026-12-29 持续每日构建，提供 `ffmpeg-n8.1-latest-win64-{gpl,lgpl}-8.1.zip` 与 `ffmpeg-n8.1-latest-winarm64-{gpl,lgpl}-8.1.zip` 等完整静态/共享预编译包，含硬件加速编解码器）。
  - **macOS & iOS**：`mpvkit/MPVKit` `v1.1.1`（2026-12-14 发布，提供 `FFmpeg-all.zip` / `FFmpeg-GPL-all.zip` 及拆分的 `Libavcodec`/`Libavformat`/`Libavfilter`/`Libavutil`/`Libswresample`/`Libswscale` XCFramework + SHA-256 校验文件，同时提供 **LGPL 与 GPL** 两个版本）。
  - **重要避坑核实**：`arthenica/ffmpeg-kit` 已在 GitHub 正式归档（`archived: true`），官方预编译产物已退役，**严禁新建对 `arthenica/ffmpeg-kit` 的依赖**。

### 2. mpv / libmpv 与四端播放器专项核查
- **当前集成实况**：
  - 桌面端：`packaging/media-lock.json` 打包了官方 `mpv-player/mpv@v0.42.0`（2026-11-05，GPL-2.0+/LGPL-2.1+）的 `mpv-v0.42.0-x86_64-w64-mingw32-full.zip`、`mpv-v0.42.0-macos-15-arm.zip`、`mpv-v0.42.0-macos-15-intel.zip`。启动链路见 `backend/internal/transport/httpapi/player.go:125-132` 与 `player_progress.go:113-172`：拉起独立 `mpv` 外部进程弹窗，用嵌入的 `position.lua` 写本地文件回传播放秒数。
  - **Android**：`native/mobile.py:44-45` + `native/player/NativePlayer.java` 仅集成裸 `androidx.media3:media3-exoplayer:1.5.1` + `media3-ui:1.5.1`，**没有 FFmpeg 解码器扩展、没有 `libmpv`、没有 `libvlc`**。
  - **iOS**：`backend/mobile/cbridge/player_ios.m` 仅调用系统 `AVPlayerViewController`。
- **格式兼容性真实差距**：

| 格式 / 特性 | 桌面 `mpv v0.42.0` | Android 裸 `Media3 1.5.1` | iOS 裸 `AVPlayer` | 推荐升级后四端表现（`mpv`/`libmpv` 统一内核） |
| --- | --- | --- | --- | --- |
| MP4 / H.264 / HEVC | 支持（硬件加速） | 支持（视硬件） | 支持（硬件加速） | 四端硬件加速支持 |
| **MKV / WebM 容器** | 完整支持 | 基础支持（复杂轨道受限） | **完全不支持（直接失败）** | 四端完整支持 |
| **FLV / AVI / RMVB / MPEG-TS** | 完整支持 | 部分/不支持 | **不支持** | 四端完整支持 |
| **AC-3 / EAC-3 / DTS / TrueHD / FLAC 音轨** | 完整支持 | **缺 DTS/TrueHD，AC-3 视设备** | **缺 DTS/TrueHD/部分 AC-3** | 四端软硬解完整支持 |
| **外挂/内嵌 ASS/SSA/PGS 特效字幕** | 完整支持（libass） | **不支持 ASS 样式与 PGS** | **不支持 ASS/PGS** | 四端 `libass` 原生特效渲染 |
| 与共享 React UI 联动（选集/片头跳过/音轨菜单） | **割裂（外部独立窗口）** | 极简原生弹窗（仅关闭按钮） | 系统原生全屏页 | 桌面通过 mpv JSON IPC 或 `libmpv` 渲染联动；移动端原生播放页接收统一播放列表与轨道指令 |

- **已核实的成熟四端 `libmpv` 预编译组件**：
  - **Windows（x64 + ARM64）**：`mpv-player/mpv` 官方 Release `v0.42.0` 直接提供 `libmpv-v0.42.0-{x86_64,aarch64}-w64-mingw32-{gpl,lgpl}.zip`（另可核对 `shinchiro/mpv-winbuild-cmake` 2026-12-10 构建）。
  - **macOS & iOS**：`mpvkit/MPVKit` `v1.1.1`（2026-12-14）直接提供 `Libmpv.xcframework.zip`（LGPL）与 `Libmpv-GPL.xcframework.zip`（GPL）+ 官方 checksum，原生支持 Metal / VideoToolbox 硬件解码。
  - **Android（ARM64 等全 ABI）**：
    - 方案 A（推荐统一体验）：`abdallahmehiz/mpv-android` `v0.2.1`（2026-11-14）发布预编译 `mpv-android-lib-v0.2.1.aar`（或 `media-kit/libmpv-android-video-build` `v1.1.11`，2026-01-27，按 ABI 提供 `full-arm64-v8a.jar`），一次解决全部容器、音频与 `libass` 字幕，并核验 16 KB ELF 页对齐。
    - 方案 B（轻量兼容补充）：保留 `Media3` 基础上通过 Gradle 直接引入 `jellyfin/jellyfin-androidx-media`（最新 `v1.9.0+1`，GPL-3.0）的预编译 `media3-ffmpeg-decoder` 扩展，显著补强音频/容器软解。
  - **桌面与共享 UI 整合路径**：在 Tauri v2 架构下，可参考活跃开源项目 `frameplayer/frame-player`（Tauri 2 + `libmpv`）和 `FNOSP/AniBox`（Tauri 2 + 内置 `mpv`），先通过 mpv 官方 JSON IPC 管道实现共享 React UI 对音轨/字幕/选集/片头跳过的实时双向控制（改动最小、稳定性最高），再视窗口嵌入需求渐进迁移到 `libmpv` 同窗渲染。

### 3. rclone 专项核查
- **当前集成实况**：
  - 打包清单 `packaging/media-lock.json` **不包含 `rclone`**，四个平台正式测试包默认全部 `rclone: unavailable`。
  - 代码中仅有 `backend/internal/tools/tools.go:152-176` 的 `Receive(...)` 与 `backend/internal/transfer/transfer.go:158-166` 调用 `rclone rcat --config /dev/null <local_temp_file>`，仅把内存流落盘成临时文件，**既没有直连远端也没有发挥 rclone 任何传输/缓存/挂载价值**。
- **官方预编译包实况（2026-12-29 实查）**：
  - `rclone/rclone` `v1.76.1`（2026-12-09，MIT 许可）官方直接提供：
    - `rclone-v1.76.1-windows-amd64.zip`、`rclone-v1.76.1-windows-arm64.zip`
    - `rclone-v1.76.1-osx-arm64.zip`、`rclone-v1.76.1-osx-amd64.zip`
    - `rclone-v1.76.1-linux-amd64.zip`、`rclone-v1.76.1-linux-arm64.zip`
  - 与本项目内置 OpenList 锁定版本中的 `go.mod` `rclone v1.76.1` 完全一致，且与旧版 Glass 与官方 `OpenList-Desktop` 方案完全一致。
- **推荐职责边界**：
  - 桌面端直接随包分发官方未修改 `rclone v1.76.1`（SHA-256 校验），由 Go 后端通过受鉴权的 `127.0.0.1` RC HTTP 接口驱动其执行：① 面向 macOS Finder / Windows WinFsp 的本地 WebDAV VFS 挂载（对接本机 OpenList `/dav`）；② 大文件与嵌套目录的并发队列传输、全局限速与校验；
  - 彻底删除 `tools.go:152-176` 的伪 `rclone rcat` 逻辑；
  - 移动端不强制运行外部 `rclone` 进程，继续使用轻量 Go 断点传输引擎（并复用 OpenList 内置驱动）。

---

## 三、许可证与合规分发边界

引入或替换预编译包前，必须逐项落实开源合规要求（参见 `AGENTS.md`）：

| 组件 | 许可证 | 分发合规要求 |
| --- | --- | --- |
| `OpenList`（官方二进制 / 移动端联编） | **AGPL-3.0** | 桌面以独立未修改子进程运行边界最清晰；移动端与 Go 联编必须公开对应源码与构建脚本、保留 AGPL-3.0 声明及上游版本哈希 |
| `rclone` | **MIT** | 保留版权与 MIT 许可声明，无传染性，商业与个人分发无阻 |
| `mpv` / `libmpv` / `MPVKit` / `FFmpeg` | **GPL-3.0 / GPL-2.0+** 或 **LGPL-2.1+** | 若选用 GPL 构建（含 `libx264` 等），随包附带对应源码下载链接、版本哈希与 GPL 许可全文（类似当前 `DriveMedia/NOTICE.txt`）；若需更宽松动态链接合规，iOS/Windows 均可选用 `MPVKit` / 官方 `libmpv` 的 **LGPL** 预编译变体 |
| `jellyfin-androidx-media` | **GPL-3.0** | 随 Android APK 分发须保留 GPL-3.0 声明与对应构建源码链接 |
| `foliate-js` | **MIT** | 保留 MIT 许可文本即可，无传染性 |
| `pdfjs-dist` | **Apache-2.0** | 保留 Apache-2.0 许可与 NOTICE |
| `LanStash`（参考复用 DSM/Photos 协议时） | **Apache-2.0**（含特殊附加说明） | 仅基于 Apache-2.0 授权并按规范保留版权与 `LICENSE`，须核实其双许可条款适用范围，或仅以群晖公开 DSM API 规范重写洁净 Go 实现 |
