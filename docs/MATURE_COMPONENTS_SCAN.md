# 成熟开源项目与自有仓库可直接吸纳组件扫描报告

- **扫描日期**：2026-12-30
- **适用范围**：`fufh28ncf29/openlist_drive_new`（四端统一：React + TypeScript + Tauri v2 + Go）
- **核心策略**：**个人自用场景下不因许可证（AGPL / GPL / LGPL / MITNC 等）自我设限**，凡代码可得、架构契合、社区已有成熟实现或预编译包的，一律优先直接吸纳与复用，杜绝重复造轮子；同时完整记录上游仓库、版本/提交与改动边界，保障可追溯与可回退。

> **选型优先级**：① 正在运行的 `OpenList v4.2.10` 内核已自带能力直接暴露 → ② 自有仓库（`OpenListDrive-Glass` / `dsm-native-client`）已验证的 Go / JS / 协议代码直接移植 → ③ 官方或活跃社区预编译包（Maven AAR / XCFramework / Release 二进制）直接接入 → ④ 成熟开源库 / Tauri v2 插件直接引入 → ⑤ 仅写最小胶水适配层。

---

## 一、自有同源仓库可直接吸纳资产清单

以下资产来自本人名下已开源/已验证仓库，业务模型与本仓库高度同构，可直接移植或原样复用：

| 来源仓库与路径 | 核心能力 | 原语言 / 形态 | 在本仓库的落地点与改造量 | 推进波次 |
| --- | --- | --- | --- | :---: |
| [`OpenListDrive-Glass/shared/book-reader/`](https://github.com/fufh28ncf29/OpenListDrive-Glass/tree/main/shared/book-reader) | 基于 `johnfactotum/foliate-js` 的完整四端电子书阅读引擎：`epub.js`、`mobi.js`（含 AZW3/KF8）、`fb2.js`、`comic-book.js`（CBZ）、`paginator.js`、`overlayer.js`、`search.js`、`tts.js`、`quote-image.js`、`vendor/{fflate,zip}.js` | 纯标准浏览器 ESM（零编译） | 直接放入 `frontend/public/book-reader/`，接入 [`Books.tsx`](../frontend/src/Books.tsx) 原版排版阅读（双栏、多主题、目录、全文搜索、标准 CFI 书签、插图与 CSS） | **Wave 1（本轮落地）** |
| [`OpenListDrive-Glass/engine-go/internal/lyrics/lyrics.go`](https://github.com/fufh28ncf29/OpenListDrive-Glass/blob/main/engine-go/internal/lyrics/lyrics.go)（265 行） | 多源同步双语歌词聚合器（借鉴 BetterLyrics GPL-3.0 & SPlayer AGPL-3.0）：同目录 `.lrc` → LRCLIB → **网易云音乐（原文+中文翻译同步对齐）** | **纯 Go（零额外依赖）** | 直接并入 [`backend/internal/media/music/`](../backend/internal/media/music/)，补齐多源开关与双语翻译行合并 | **Wave 1（本轮落地）** |
| [`OpenListDrive-Glass/engine-go/internal/scraper/scraper.go`](https://github.com/fufh28ncf29/OpenListDrive-Glass/blob/main/engine-go/internal/scraper/scraper.go)（525 行） | 影视/动漫统一刮削器：**TMDB v3 API + Bangumi 官方 API**、文件名清洗（`S01E02`/年份/4K/REMUX）、NFO 读写、严格遵守个人自摄视频零外查规则 | **纯 Go（标准库）** | 直接并入 [`backend/internal/media/cinema/providers.go`](../backend/internal/media/cinema/providers.go) 与前端影院设置，补齐 TMDB 与 Bangumi 候选/详情 | **Wave 1（本轮落地）** |
| [`OpenListDrive-Glass/windows/src/OpenListDrive.SDK/LanStash/`](https://github.com/fufh28ncf29/OpenListDrive-Glass/tree/main/windows/src/OpenListDrive.SDK/LanStash) + [`fufh28ncf29/dsm-native-client`](https://github.com/fufh28ncf29/dsm-native-client) | 群晖全生态协议实测实现：QuickConnect 全球/中国控制服解析与 `pingpong.cgi` `ezid` 核验、DSM Auth v7 + SynoToken、Container Manager（真实容器 `stdout`/`stderr` 日志、镜像、网络、Compose 项目）、File Station、**Synology Photos（个人+共享双空间、相册、人物、地点、主题、缩略图代理）** | C# / Swift / Kotlin 协议代码 | 已完整移植进 [`backend/internal/nas/`](../backend/internal/nas/) 单一 Go 实现，并在 [`Nas.tsx`](../frontend/src/Nas.tsx)、[`SynologyPhotos.tsx`](../frontend/src/SynologyPhotos.tsx) 与 [`Center.tsx`](../frontend/src/Center.tsx) 统一复用（覆盖 P1-09 与 P1-10） | **Wave 2（已落地）** |
| [`OpenListDrive-Glass/Sources/OpenListService/WebDAVMountManager.swift`](https://github.com/fufh28ncf29/OpenListDrive-Glass/blob/main/Sources/OpenListService/WebDAVMountManager.swift) + [`RcloneMountManager.swift`](https://github.com/fufh28ncf29/OpenListDrive-Glass/blob/main/Sources/OpenListService/RcloneMountManager.swift) + [`RcloneAutoTuner.cs`](https://github.com/fufh28ncf29/OpenListDrive-Glass/blob/main/windows/src/OpenListDrive.VirtualDisk/RcloneAutoTuner.cs) | macOS 免付费证书原生 Finder WebDAV 挂载（`osascript mount volume` / `diskutil unmount`）、硬件自适应 `rclone` VFS 缓存/并发调参器（按内存与磁盘余量自动分层）、Windows `rclone mount`（WinFsp）进程托管 | Swift / C# | 已移植 `RcloneAutoTuner` 与桌面挂卸载管理至 [`backend/internal/tools/rclone_mount.go`](../backend/internal/tools/rclone_mount.go)、[`desktop_mounts.go`](../backend/internal/transport/httpapi/desktop_mounts.go) 与 [`System.tsx`](../frontend/src/System.tsx)（承接 P1-04 与 P1-R1） | **Wave 2（已落地）** |
| [`OpenListDrive-Glass/windows/src/OpenListDrive.CloudFiles/`](https://github.com/fufh28ncf29/OpenListDrive-Glass/tree/main/windows/src/OpenListDrive.CloudFiles) | Windows CFAPI 完整状态机：`CfRegisterSyncRoot`、占位创建、按需水合、释放空间与脏状态保护 | C# P/Invoke | 对照移植至 Rust `windows-rs`（`Win32_Storage_CloudFilters`）+ Go 权威状态判定，修复旧版释放后不同步问题（P1-03） | **Wave 3** |
| [`OpenListDrive-Glass/shared/sqlite-schema-v1.sql`](https://github.com/fufh28ncf29/OpenListDrive-Glass/blob/main/shared/sqlite-schema-v1.sql) | 媒体/相册/书签/进度结构化 SQLite 关系表与索引定义 | SQL | 结合 SQLite FTS5 作为 `backend/internal/store/migrations/004.sql` 迁移基线（P1-R3） | **Wave 3** |
| [`OpenListDrive-Glass/shared/cinema/`](https://github.com/fufh28ncf29/OpenListDrive-Glass/tree/main/shared/cinema) | `uosc.conf`、`thumbfast.conf`、`mpv.conf` 与现代 OSD 配置；`personal.mjs`（本地 `ffprobe` + `ffmpeg` 12% 抽帧生成个人视频 NFO/海报） | Lua / JSON / Conf / MJS | `mpv` 配置已于 Wave 2 随包部署；`personal.mjs`、`shared/media-sidecars.json` 与 `shared/ignore-rules.json` 已于本轮移植至 [`sidecars.go`](../backend/internal/store/sidecars.go)、[`photos.go`](../backend/internal/media/photos/photos.go)、[`model.go`](../backend/internal/media/cinema/model.go) 与 [`cinema_apply.go`](../backend/internal/transport/httpapi/cinema_apply.go) | **已落地** |

---

## 二、当前已运行 `OpenList v4.2.10` 内核内置但尚未暴露的能力

本仓库在 P0-R1 已完整接入官方 `OpenList v4.2.10`（94 驱动 + `internal/archive` + `internal/offline_download`），以下上游原生路由**零新增体积、零重复造轮子**，可直接通过 Go 代理暴露给四端 UI：

| OpenList v4.2.10 原生路由 | 能力说明 | 对应本仓库缺口 | 推进波次 |
| --- | --- | --- | :---: |
| `POST /api/admin/index/{build,update,stop,clear}` + `GET /api/admin/index/progress` | OpenList 内置 Bleve 全站索引构建、增量更新、暂停、清空与实时进度 | 已于 Wave 1 暴露控制接口与管理面板 | **Wave 1（已落地）** |
| `GET /api/public/archive_extensions` + `/ad/*`、`/ap/*`、`/ae/*` | 在线浏览与提取 ZIP/RAR/7Z/TAR 等压缩包内部文件（`internal/archive` 已全量编译） | Wave 1 已接后缀探测，Wave 3 补在线解压/浏览入口 | **Wave 1 已探测 / Wave 3 补浏览** |
| `/api/task/*`（`copy`/`upload`/`offline_download`/`decompress`） | OpenList 服务端原生异步任务队列进度、重试与取消 | 离线下载提交后缺服务端实时进度与失败详情 | **Wave 3** |
| `/api/admin/media/*`、`/api/fs/media/*`、`/@emby/*` | OpenList v4 原生媒体库扫描、刮削（TMDB/豆瓣/Google Books）与 Emby 兼容协议 | 可作为影院/音乐中心的零配置可选数据源或外部播放器 Emby 入口 | **Wave 3（按需对接）** |

---

## 三、外部成熟开源项目与预编译包全领域扫描矩阵

全部项目均已核对最新可用形态与架构兼容条件（不再因 GPL/AGPL/LGPL 排斥成熟组件）：

| 领域 | 成熟开源项目 | 核实版本 / 产物形态 | 许可（仅记录备查） | 可直接吸纳内容 | 可替代 / 补齐的当前代码 | 接入可行性与注意事项 | 推进波次 |
| --- | --- | --- | --- | --- | --- | --- | :---: |
| **Android 音视频软解** | [`jellyfin/jellyfin-androidx-media`](https://github.com/jellyfin/jellyfin-androidx-media) | Maven Central `org.jellyfin.media3:media3-ffmpeg-decoder:1.6.1+2`（2.9 MB AAR，**已实测 `minCompileSdk=35` 且 `arm64-v8a/libffmpegJNI.so` 三段 LOAD 全为 `0x4000` 16 KB 对齐**） | GPL-3.0 | 补齐 Android Media3 的 FFmpeg 软解扩展（AC-3、EAC-3、DTS、TrueHD、MLP、FLAC、ALAC、Opus、Vorbis、AAC、MP3 等） | [`native/mobile.py`](../native/mobile.py) + [`NativePlayer.java`](../native/player/NativePlayer.java) 仅裸 Media3，遇到 DTS/AC-3/TrueHD 无声或报错 | **两行代码零风险直连**，完美匹配当前 Media3 `1.6.1` 与 SDK 35 | **Wave 1（已落地）** |
| **Android 全能播放器（进阶）** | [`abdallahmehiz/mpv-android`](https://github.com/abdallahmehiz/mpv-android) / [`media-kit/libmpv-android-video-build`](https://github.com/media-kit/libmpv-android-video-build) | `mpv-android-lib-v0.2.1.aar`（2026-11，16 KB 对齐，需 `compileSdk 36`） | GPL-3.0 / MIT | 完整 `libmpv` + `libass` 特效字幕 + 全容器硬件/软解 | Android ASS/PGS 特效字幕与 RMVB/复杂 MKV 兼容 | 需同步升级 Android Gradle `compileSdk` 至 36 + Kotlin 协程依赖，作为 Media3+FFmpeg 之后的进阶选项 | **Wave 3** |
| **iOS/macOS 全能播放器与 FFmpeg** | [`mpvkit/MPVKit`](https://github.com/mpvkit/MPVKit) | `v1.1.1`（2026-12-14）：`Libmpv-GPL.xcframework.zip`（20.4 MB）+ `FFmpeg-GPL-all.zip`（95.2 MB）+ 官方 checksum | GPL-3.0 / LGPL-2.1 | iOS/macOS `libmpv`（Metal + VideoToolbox + `libass`）与移动端 `libavformat`/`libavcodec`（视频抽帧与实况 MOV 元数据） | 当前 iOS 使用 `AVPlayer` + `MobileVLCKit 3.7.3`（已可用但偏大且缺移动端 FFmpeg 探测） | iOS 需做 `arm64` 瘦身并保持延迟 `dlopen` 兼容 LiveContainer；先保留当前已通过实包校验的 `MobileVLCKit`，Wave 3 评估切或双选 `Libmpv-GPL` | **Wave 3** |
| **桌面 FFmpeg（含硬编探测）** | [`FFmpeg-Builds/FFmpeg-Builds`](https://github.com/FFmpeg-Builds/FFmpeg-Builds)（原 BtbN） | 不可变版本 `autobuild-2026-12-29-12-42`：`ffmpeg-n8.1.4-54-gc9f829d653-win64-gpl-shared-8.1.zip`（已锁 SHA-256） | GPL-3.0 | 现代 FFmpeg 8.1.4 GPL 动态库版（无 DLL 冲突、省 ~130 MB），支持 NVENC / QSV / AMF / MediaFoundation 与 macOS VideoToolbox 硬件 H.264 编码自动探测（失败回退 `libx264`） | 已替换 [`media-lock.json`](../packaging/media-lock.json) 中 Windows 旧版 `b6.1.1`，并在 [`tools.go`](../backend/internal/tools/tools.go) 增加 `HWEncoders()` 与 `Compatible()` 硬编优先策略 | 已随 Wave 2 落地并进入 `Verify packaged media tools` 双端校验 | **Wave 2（已落地）** |
| **桌面 mpv 现代界面与预览** | [`tomasklaen/uosc`](https://github.com/tomasklaen/uosc) + [`po5/thumbfast`](https://github.com/po5/thumbfast) | `uosc 5.13.0` + `thumbfast@330d25ff`（已锁 SHA-256） | LGPL-3.0 / MPL-2.0 | 现代化中文 mpv 控制条（音轨/字幕/章节/倍速）+ 进度条悬停缩略图预览（自动剔除非当前平台 `ziggy-*` 并对 macOS `ziggy-darwin` 签名） | 已接入 [`media_bundle.py`](../packaging/media_bundle.py)、[`host.rs`](../frontend/src-tauri/src/host.rs) 与 [`player.go`](../backend/internal/transport/httpapi/player.go) | 保持 `--script=<temp>/position.lua` 与回传进度兼容 | **Wave 2（已落地）** |
| **电子书渲染引擎** | [`johnfactotum/foliate-js`](https://github.com/johnfactotum/foliate-js) | 成熟 ESM 源码（Glass `shared/book-reader/` 已预置验证版） | MIT | 原生渲染 EPUB / MOBI / AZW3 / KF8 / FB2 / CBZ、CSS 与插图、分页/滚动/双栏、TOC、全文检索、多色高亮、标准 CFI、TTS | [`Books.tsx`](../frontend/src/Books.tsx) 已接入 [`FoliateReader.tsx`](../frontend/src/FoliateReader.tsx) | 保留 TXT/MD 轻量模式与纯文本一键切换 | **Wave 1（已落地）** |
| **桌面 Tauri v2 挂载与托盘参考** | [`OpenListTeam/OpenList-Desktop`](https://github.com/OpenListTeam/OpenList-Desktop) | Tauri v2 + Rust 源码（`rclone_core.rs`、`rclone_mount.rs`、`tray.rs`、`macos_dock.rs`、`updater.rs`、`firewall.rs`） | AGPL-3.0 | 同栈 Tauri v2 的 Rclone 进程托管、多卷挂载配置、系统托盘/macOS Dock 隐藏、崩溃恢复与更新器 | Wave 2 已在 Go 侧落地桌面挂载与 RC 管理，Wave 3 补齐托盘/自启/更新器（P2-01） | 架构完全同源 | **Wave 2 挂载已落地 / Wave 3 托盘** |
| **rclone 挂载与并发传输** | [`rclone/rclone`](https://github.com/rclone/rclone) | `v1.76.1`（桌面包已随附！） | MIT | `rclone mount` / `nfsmount` + 本地回环 `--rc` + `RCLONE_CONFIG_OPENLIST_*` 进程内混淆密码（零明文命令行）+ 硬件自适应 VFS 调参 | 已落地至 [`rclone_mount.go`](../backend/internal/tools/rclone_mount.go) 与 `/v1/desktop/mounts*` | 桌面零新增包体，移动端自动隐藏 | **Wave 2（已落地）** |
| **Windows 虚拟盘 / CFAPI** | [`winfsp/winfsp`](https://github.com/winfsp/winfsp) + [`microsoft/windows-rs`](https://github.com/microsoft/windows-rs) | WinFsp（与 `rclone mount` 原生直连）；`windows` crate `Win32_Storage_CloudFilters` | GPL-3.0 / MIT | 路径 A：检测到 WinFsp 时用 `rclone mount` 挂载盘符；路径 B：Rust `windows-rs` + Glass `CloudFilesProvider` 实现原生资源管理器 CFAPI 占位与释放空间 | 路径 A 已于 Wave 2 落地，路径 B 原生 CFAPI（P1-03）留待 Wave 3 | WinFsp 未安装时 UI 清晰提示安装与回退 | **Wave 2 盘符已落地 → Wave 3 CFAPI** |
| **EXIF / HEIC / RAW 元数据** | [`evanoberholster/imagemeta`](https://github.com/evanoberholster/imagemeta) | `v1.0.0`（纯 Go，兼容 Go 1.25） | MIT | JPEG / HEIC / AVIF / TIFF / RAW 的 EXIF + GPS（经纬度）+ 厂商/焦距/光圈/快门 + 拍摄时间解析 | 已替换 [`images.go`](../backend/internal/tools/images.go) 中停更的 `rwcarlsen/goexif`（保留 `heic.DecodeExif` 回退） | 补齐 GPS 与镜头参数，为 P2-02 地图/回忆打底 | **Wave 2（已落地）** |
| **本地目录变更监听** | [`fsnotify/fsnotify`](https://github.com/fsnotify/fsnotify) | `v1.10.1`（FSEvents / ReadDirectoryChangesW / inotify） | BSD-3-Clause | 递归监听已授权本地同步目录、防抖触发增量同步、自动跳过 `.drive-trash` 与 `.drive-*.part` | 已落地至 [`backend/internal/sync/watcher.go`](../backend/internal/sync/watcher.go) 并接入同步规则生命周期 | 显著降低大目录双向同步 CPU 与 IO（P1-05） | **Wave 2（已落地）** |
| **跨平台 OS 媒体控制与锁屏** | [`souvlaki`](https://github.com/Sinono3/souvlaki)（Rust）+ Android `media3-session` + iOS `MPRemoteCommandCenter` | Rust crate（Windows SMTC + macOS `MPNowPlayingInfoCenter` + Linux MPRIS）+ 移动系统 SDK | MIT / Apache-2.0 | 桌面与移动锁屏封面、上一曲/下一曲/播放暂停、耳机线控与音频焦点 | P1-07 音乐中心缺失后台与锁屏控制 | Rust 宿主统一暴露 Tauri 命令给前端音乐播放器调用 | **Wave 3** |
| **Tauri v2 官方桌面插件集** | [`tauri-apps/plugins-workspace`](https://github.com/tauri-apps/plugins-workspace) | `tauri-plugin-autostart`、`tauri-plugin-notification`、`tauri-plugin-single-instance`、`tauri-plugin-updater` + 内置 `TrayIconBuilder` | MIT / Apache-2.0 | 开机自启、系统通知、单实例防双开、托盘常驻、应用内更新 | P2-01 桌面维护与常驻完全空白 | Tauri v2 官方第一方插件，稳定零坑 | **Wave 3** |
| **WebDAV / qBittorrent 成熟客户端** | [`emersion/go-webdav`](https://github.com/emersion/go-webdav) & [`autobrr/go-qbittorrent`](https://github.com/autobrr/go-qbittorrent) | 成熟 Go 模块 | MIT | 规范 RFC 4918 WebDAV 客户端（含 Digest/兼容命名空间）与完整 qBittorrent WebAPI v2 客户端 | 可逐步替代手写 [`webdav.go`](../backend/internal/openlist/webdav.go) 与 [`download.go`](../backend/internal/nas/download.go) 的子集实现 | 降低边缘 NAS/WebDAV 协议兼容性 bug | **Wave 3** |
| **PDF 文本层与大纲** | [`mozilla/pdf.js`](https://github.com/mozilla/pdf.js)（本仓库已装 `pdfjs-dist@5.7.284`） | NPM 官方预构建 | Apache-2.0 | 复用已安装的 `TextLayer`、`getOutline()` 目录抽屉与 50%–250% 缩放控件，零新增依赖 | 已落地至 [`PDF.tsx`](../frontend/src/PDF.tsx) 与 [`layers.css`](../frontend/src/layers.css) | 保持大文档分段加载单实例不重拉 | **Wave 2（已落地）** |
| **书源规则与相册增强参考** | [`gedoor/legado`](https://github.com/gedoor/legado) / [`immich-app/immich`](https://github.com/immich-app/immich) | 成熟参考源码 | GPL-3.0 / AGPL-3.0 | Legado 声明式 `##正则##替换` / JSONPath / XPath / `@header` 规则语法；Immich「那年今日」回忆、EXIF 地图聚合与时间轴分段逻辑 | [`source.go`](../backend/internal/media/books/source.go) 与 [`Center.tsx`](../frontend/src/Center.tsx) | 保持安全边界（不执行未知不可信 JS），大幅提升合法书源兼容率与相册体验 | **Wave 3/4** |

---

## 四、分波次推进实施计划

### Wave 1（已落地 — PR #8 `577e700`）
1. **Android 播放器软解补强（`jellyfin/jellyfin-androidx-media` `1.6.1+2`）**：接入已验 16 KB 对齐的 `org.jellyfin.media3:media3-ffmpeg-decoder:1.6.1+2` 并启用 `DefaultRenderersFactory` 的 `EXTENSION_RENDERER_MODE_ON` 与 `setEnableDecoderFallback(true)`，立即解锁 Android AC-3 / EAC-3 / DTS / TrueHD / MLP / FLAC / ALAC 等主流音轨解码，同时在 [`mobile_check.py`](../packaging/mobile_check.py) 与 [`export.py`](../packaging/export.py) 强校 `libffmpegJNI.so` 的 16 KB ELF 页对齐。
2. **四端电子书引擎升级（吸纳 Glass `shared/book-reader` / `foliate-js`）**：将完整 `foliate-js`（16 个标准 ESM 模块）放入 `frontend/public/book-reader/`，新建 [`FoliateReader.tsx`](../frontend/src/FoliateReader.tsx) 接入 [`Books.tsx`](../frontend/src/Books.tsx)，立即支持 **EPUB 原版图文排版 + MOBI / AZW3 / KF8 / FB2 / CBZ 阅读 + 4 套主题/单双栏/滚动/目录/全文搜索/多色 CFI 批注书签**，同时保留纯文本一键回退与 TXT/MD 轻量阅读。
3. **影院与音乐中心直吸 Glass Go 核心**：
   - 移植 [`OpenListDrive-Glass/engine-go/internal/scraper/scraper.go`](https://github.com/fufh28ncf29/OpenListDrive-Glass/blob/main/engine-go/internal/scraper/scraper.go) 的 **TMDB v3 + Bangumi 官方 API** 到 [`backend/internal/media/cinema/providers.go`](../backend/internal/media/cinema/providers.go)（含可选脱敏 TMDB Key 与免 Key 番剧搜索，严守个人自摄视频零外查）。
   - 移植 [`OpenListDrive-Glass/engine-go/internal/lyrics/lyrics.go`](https://github.com/fufh28ncf29/OpenListDrive-Glass/blob/main/engine-go/internal/lyrics/lyrics.go) 的 **网易云音乐 + QQ 音乐 + LRCLIB 同步双语歌词源** 到 [`backend/internal/media/music/music.go`](../backend/internal/media/music/music.go)（默认保持本地优先 `auto` 不外查，按需开启多源与双语译文行合并）。
4. **直接暴露 `OpenList v4.2.10` 内置索引与压缩包能力**：新增 `GET/POST /v1/sites/:id/index`（支持 `build`/`update`/`stop`/`clear` 与进度查询，兼容默认关闭态 `404` 降级）与 `GET /v1/sites/:id/archive-extensions`，并在安全白名单开放 `search_index` / `auto_update_index`，在 [`AdminPanels.tsx`](../frontend/src/AdminPanels.tsx) 展示全站搜索索引与压缩包能力卡片。

### Wave 2（已落地 — PR #9 `abcadad` · 已随 [v0.3.0-device.10](https://github.com/fufh28ncf29/openlist_drive_new/releases/tag/v0.3.0-device.10) 四端发布）
1. **桌面挂载与 `rclone` 真正启用（P1-R1 / P1-04）**：移植 Glass `RcloneAutoTuner` + `WebDAVMountManager` 至 [`backend/internal/tools/rclone_mount.go`](../backend/internal/tools/rclone_mount.go) 与 [`hw_{unix,windows,other}.go`](../backend/internal/tools/hw_unix.go)，内置 AES-256-CTR 进程内密码混淆、macOS Finder WebDAV（免证书）/ `rclone nfsmount` / FUSE-T、Windows WinFsp `rclone mount`、Linux FUSE 探测与回环 `--rc` 托管，开放 `/v1/desktop/mounts*` 接口与桌面专属 UI（[`System.tsx`](../frontend/src/System.tsx)）。
2. **群晖全套生态迁移（P1-09 / P1-10）**：移植 `dsm-native-client` / Glass `LanStash` 的 QuickConnect 全球/中国控制服解析与 `pingpong.cgi` `ezid` 核验（[`quickconnect.go`](../backend/internal/nas/quickconnect.go)）、DSM Auth v7 + `X-SYNO-TOKEN` + `SYNO.API.Info` 能力发现（[`dsm.go`](../backend/internal/nas/dsm.go)）、Container Manager 真实 `stdout`/`stderr` 日志 + 镜像 + 网络 + Compose 项目、File Station 及 **Synology Photos** 个人/共享双空间/相册/人物/地点/主题/缩略图代理（[`dsm_extended.go`](../backend/internal/nas/dsm_extended.go)、[`SynologyPhotos.tsx`](../frontend/src/SynologyPhotos.tsx)、[`Nas.tsx`](../frontend/src/Nas.tsx) 并统一接入 [`Center.tsx`](../frontend/src/Center.tsx) 时光相册）。
3. **现代媒体工具、EXIF 与实时目录监听**：Windows FFmpeg 升级为不可变 `FFmpeg-Builds` `n8.1.4` GPL 动态库版并增加硬件 H.264 编码探测（`h264_videotoolbox`/`nvenc`/`qsv`/`amf`/`mf` 自动回退 `libx264`）；桌面 `mpv` 随包内置 `uosc 5.13.0` + `thumbfast 330d25ff` + Glass 配置；EXIF 引擎替换为 `evanoberholster/imagemeta@v1.0.0`（支持 GPS/镜头/HEIC）；本地目录同步接入 `fsnotify/fsnotify@v1.10.1` 递归防抖监听（[`watcher.go`](../backend/internal/sync/watcher.go)）；PDF 阅读器补齐目录抽屉、可选中 `TextLayer` 与 50%–250% 缩放（[`PDF.tsx`](../frontend/src/PDF.tsx)）。

### Wave 3（深层原生集成与性能架构升级）
1. **Windows 原生 CFAPI（P1-03）**：基于 Rust `windows-rs` + Glass `CloudFilesProvider` 状态机实现资源管理器占位、按需水合与释放空间一致性校验。
2. **SQLite 结构化表 + FTS5（P1-R3）**：参照 Glass `sqlite-schema-v1.sql` 将高频相册/媒体/进度/书签迁出 `records` KV 桶并启用 FTS5。
3. **四端后台音频会话与桌面常驻（P1-07 / P2-01）**：接入 `souvlaki` + Android `media3-session` + iOS `MPRemoteCommandCenter` + Tauri v2 托盘/自启/通知/单实例/更新器。
4. **移动端进阶播放与抽帧**：评估 iOS `MPVKit` `Libmpv-GPL` + FFmpeg 抽帧与 Android SDK 36 + `mpv-android-lib`。

### Wave 4（增强与收口）
1. Legado 安全声明式正则/JSONPath/XPath 书源增强、相册「那年今日」与地图/EXIF 详情（P2-02）、四端性能基准与包体治理（P2-03）。
