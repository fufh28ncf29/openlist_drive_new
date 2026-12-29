# OpenList Drive New — 全项目底层架构审计报告

- **审计日期**：2026-12-29
- **审计基线**：`fufh28ncf29/openlist_drive_new` 主分支最新提交 `844bc6d`（对应预发布 `v0.3.0-device.8`）
- **对照基线**：
  - 官方 `OpenListTeam/OpenList`：锁定提交 `4df9d8dbb9023b534bb9a8763a6da35a6e0e03a9`（与最新正式版 `v4.2.10` 驱动注册集合完全一致）
  - 官方 `OpenListTeam/OpenList-Mobile`：最新 Release `v4.2.9.26102517` 及 `openlist-lib/`
  - 旧版项目 `fufh28ncf29/OpenListDrive-Glass`：主分支 `5c914e6`（`FEATURE_MATRIX.md`、`THIRD_PARTY_NOTICES.md`、`mobile/core.sh`）
- **关联文档**：
  - [OpenList 内核、驱动与预编译专项审计](OPENLIST_INTEGRATION_AUDIT.md)
  - [第三方组件核查与替代方案](THIRD_PARTY_COMPONENTS.md)
  - [官方完整驱动兼容性矩阵](DRIVER_COMPATIBILITY.md)
  - [重构计划、风险与验收标准](REFACTOR_PLAN.md)

---

## 一、核心结论摘要

本次独立审计对最新 `main`（`844bc6d`）及 `v0.3.0-device.8` 进行了源码级与上游产物级核查，**完全证实并进一步扩大了此前发现的严重结构性缺陷**：

1. **OpenList 集成存在根本性裁剪与错误白名单设计**：
   - 官方 `OpenList` 在 `drivers/all.go` 中注册了 **87 个驱动包、94 个官方驱动**，并在 `cmd/root.go` 一并注册了 `internal/archive`（在线压缩包读取/解压）和 `internal/offline_download`（11 种离线下载工具）。
   - 当前项目在 `backend/host/link.py`（第 36–37 行）跳过 `OpenList-Mobile` 的 `settings.go`，断开了官方 `cmd` → `drivers/all` 注册链；在 `backend/host/service.go.in`（第 19–38 行）仅手工引入 **20 个驱动包（22 个驱动）**，**直接丢弃了 67 个驱动包（72 个官方驱动，缺失率 76.6%）**，同时连带丢失了本机内核的全部压缩包引擎与离线下载工具注册表。
   - `backend/internal/transport/httpapi/restore.go`（第 16–24 行）又叠加了一道 **21 个驱动名的硬编码正选白名单**；`frontend/src/Restore.tsx`（第 90、185 行）把所有不在白名单内的驱动统统报错为笼统的「当前内核不支持此驱动」。
   - 更关键的是，**桌面端（Windows / macOS）本已有官方完整预编译 `openlist` 二进制**（`OpenListTeam/OpenList` Releases，官方 `OpenList-Desktop` 与旧版 `OpenListDrive-Glass` 桌面端均直接复用），当前项目却舍近求远自行拼装并裁剪上游源码。
2. **多处核心能力存在“假集成 / 重复造轮子 / 严重降级”**：
   - **`rclone` 为实质假集成**：`packaging/media-lock.json` 未打包 `rclone`，`backend/internal/tools/tools.go`（第 152–176 行）仅在管理员手动设置环境变量 `DRIVE_RCLONE` 时，调用 `rclone rcat` 把 Go 已拉取的字节流写入本地临时文件，完全未复用 `rclone` 的传输、续传、限速、VFS 挂载与双向同步能力，却在 `backend/internal/transfer/` 与 `backend/internal/sync/` 从零手写传输与同步引擎。
   - **移动端完全没有 FFmpeg / ffprobe，且播放器格式兼容性严重退化**：桌面端打包了较旧的 `eugeneware/ffmpeg-static@b6.1.1`（缺少 Windows ARM64、无硬件加速转码、且 `tools.go:196` 用窄白名单屏蔽了 TS/FLV/WMV 等常见封装）；**Android 与 iOS 安装包中完全没有 FFmpeg 与 ffprobe**，导致移动端视频缩略图、多音轨/字幕探测、Live Photo 实况关联（`com.apple.quicktime.content.identifier`）全部失效。同时 iOS 仅用系统 `AVPlayer`（`backend/mobile/cbridge/player_ios.m`），原生不支持 MKV/FLV/AVI/DTS/ASS；Android 仅用裸 `Media3 1.5.1`（`native/player/NativePlayer.java`），缺少 FFmpeg 软解扩展（AC-3/EAC-3/DTS/TrueHD/ASS 均缺失），较旧版 Glass（Android `LibVLC` + iOS `MobileVLCKit`）明显倒退。
   - **电子书阅读器手写纯文本解析，丢弃了旧版 Glass 的 `foliate-js`**：`backend/internal/media/books/book.go`（第 128–219 行）将 EPUB 剥离为纯文本字符串，彻底丢失版式、插图、CSS、原生目录树，且 `.mobi`/`.azw3` 仅能被识别却完全不可读；而旧版 Glass 已四端共享开源 MIT 项目 `johnfactotum/foliate-js`。
   - **数据库退化为单一无索引 KV 桶全表扫描**：`backend/internal/store/migrations/003.sql` 将相册、影院、音乐、图书、书签、同步规则、冲突、任务、NAS 全部塞入 `records(bucket, id, body BLOB)`，每次读取需全表拉出反序列化，丢失了旧版 Glass 的结构化表与 Keyset 游标分页。
   - **其余重复造轮子与能力倒退**：手写 RFC 4918 WebDAV 客户端子集（`backend/internal/openlist/webdav.go`）、简版群晖 DSM 客户端（丢失 Glass 已整合的 `LanStash` QuickConnect / Container 日志镜像网络 / File Station / Synology Photos）、缺失 Windows CFAPI / macOS Finder 系统挂载、影院丢弃 TMDB/Bangumi 改用易失效的豆瓣/IMDb 网页接口且禁止自摄补全、音乐缺后台音频会话/锁屏控制与多源歌词。
3. **测试体系存在“绿色幻觉”**：
   - `TestLinkedCore` 与 `linked.spec.ts` 仅验证了 `Local` + `WebDav` + `Crypt` + `Quark` 4 个样例，从未核对过完整 94 个官方驱动列表，也未用覆盖非白名单驱动的官方备份 JSON 做批量导入验收，导致“驱动缺失 76.6% 但 CI 全绿并打出了 `v0.3.0-device.8`”的严重事故。

---

## 二、当前整体技术栈与边界评估

当前项目坚持的总体路线是正确的，**不需要推翻总体技术选型，但必须纠偏底层组件集成方式**：

| 层级 | 当前技术选型 | 评估结论 |
| --- | --- | --- |
| 共享 UI 层 | React 19 + TypeScript + Tailwind CSS v4 + Motion + Tauri v2 | **保留**。四端共享一套 UI 与路由结构是正确的方向；但阅读器（应嵌入 `foliate-js`）与播放器控制层（桌面应评估 `libmpv` 内嵌或双向 IPC，移动端应替换为 `libmpv` / `Media3+FFmpeg`）需停止手写简陋替代品。 |
| 共享业务后端 | Go（桌面 `drive-sidecar` 进程；移动端 `libdrive.so` / `libdrive.a` CGO 桥接） | **保留架构，重构集成与存储**。Go 作为四端统一业务与本地安全网关合理，但不应自行裁剪 OpenList 源码、不应把所有业务塞进单 KV 表、不应重复造 `rclone` 已成熟的同步/传输/挂载轮子。 |
| 本地 OpenList 内核 | 当前四端全部靠 `backend/host/link.py` 拼装裁剪版源码 | **必须立即重构**。桌面端（Windows/macOS）应优先直接使用官方完整预编译 `openlist` 二进制；移动端（iOS 及需进程内运行的场景）必须零裁剪导入完整官方 `drivers/all` + `internal/archive` + `internal/offline_download`，彻底废弃手工驱动列表与 `router.go` 文本补丁。 |
| 媒体工具与播放器 | 桌面外置 `mpv` + 旧版 `ffmpeg-static 6.1.1`；移动端零 FFmpeg + 裸 `Media3`/`AVPlayer` | **必须升级替换**。按社区预编译包优先原则升级为完整四端方案（详见 `docs/THIRD_PARTY_COMPONENTS.md`）。 |
| 原生宿主适配层 | Rust (`frontend/src-tauri/src/`) + Android Java (`native/`) + iOS Obj-C (`backend/mobile/cbridge/`) | **保留定位，补齐原生播放/音频会话/系统文件挂载适配**。严禁在非宿主层重复实现系统能力。 |

---

## 三、重复造轮子与过度裁剪清单（按源码实证）

| 序号 | 问题领域 | 实际源码路径 | 具体表现 | 应复用的成熟/官方方案 |
| --- | --- | --- | --- | --- |
| 1 | OpenList 源码裁剪拼装 | `backend/host/link.py`、`backend/host/service.go.in` | 手写 20 个驱动包 import，丢弃 67 个驱动包（72 个驱动）、全部 `internal/archive` 与 `internal/offline_download`，并暴力文本替换 `server/router.go` | 桌面用官方 `OpenList` 预编译二进制；移动端用完整官方 `drivers` + `archive` + `offline_download`（零裁剪） |
| 2 | 驱动硬编码恢复白名单 | `backend/internal/transport/httpapi/restore.go:16-24`、`frontend/src/Restore.tsx:82-107,184-186` | 独立于内核硬编码 21 个驱动名白名单，把其余 72 个官方驱动、停用项、局域网地址拦死并笼统提示「当前内核不支持此驱动」 | 以运行时内核 `/api/admin/driver/list` 动态为准，仅对 `Local` 沙盒路径、敏感凭据与危险协议做分层策略校验 |
| 3 | `rclone` 假集成 + 手写传输/同步 | `backend/internal/tools/tools.go:152-176`、`backend/internal/transfer/*.go`、`backend/internal/sync/*.go` | 未打包 `rclone`，且仅用 `rclone rcat` 当本地文件写入器；另行手写单文件下载续传、分片上传和全量对比双向同步 | 桌面打包官方预编译 `rclone v1.76.1`（MIT），用于大文件并发传输、限速、VFS 缓存与 Finder/虚拟盘挂载 |
| 4 | 移动端缺失 FFmpeg 且桌面包过旧/缺架构 | `packaging/media-lock.json`、`backend/internal/tools/tools.go:195-280` | 桌面用 `eugeneware/ffmpeg-static@b6.1.1`（缺 Windows ARM64，纯软件 `libx264`，窄格式白名单拒收 TS/FLV/WMV）；Android/iOS 完全没有 FFmpeg/ffprobe | 桌面改用 `BtbN/FFmpeg-Builds`（含 Win64 + WinARM64）+ macOS `MPVKit` FFmpeg 包；iOS 接入 `MPVKit` `Libav*.xcframework`；Android 结合 `mpv-android-lib` / `MediaMetadataRetriever` |
| 5 | 播放器割裂与移动端格式残缺 | `backend/internal/transport/httpapi/player.go:120-132`、`native/player/NativePlayer.java`、`backend/mobile/cbridge/player_ios.m` | 桌面独立弹出外置 `mpv` 窗口脱离共享 UI；iOS 裸 `AVPlayer` 不能播 MKV/FLV/DTS/ASS；Android 裸 `Media3 1.5.1` 无 FFmpeg 解码器与特效字幕 | iOS 接入 `mpvkit/MPVKit` `Libmpv.xcframework`（预编译）；Android 接入 `abdallahmehiz/mpv-android` 预编译 AAR 或 `jellyfin-androidx-media` FFmpeg 解码扩展；桌面评估官方 `libmpv` 或 mpv IPC 深度集成 |
| 6 | 手写纯文本 EPUB 阅读器 | `backend/internal/media/books/book.go:128-219`、`frontend/src/Books.tsx` | 用 `archive/zip` + `goquery` 把 EPUB 剥成纯文本，丢弃插图/CSS/排版，MOBI/AZW3 完全不可读，却花大量代码维护自研 CFI 文本偏移映射 | 直接引入 `johnfactotum/foliate-js`（MIT，旧版 Glass 已验证四端共享） |
| 7 | 手写 WebDAV 客户端子集 | `backend/internal/openlist/webdav.go` | 从零写 RFC 4918 XML 解析与请求（256 行），不支持 Digest 认证、chunked 流、部分非标服务器（如群晖/坚果云/Nextcloud 细节兼容） | 评估复用于 OpenList 内置 `WebDav` 驱动或成熟 Go WebDAV 库（如 `studio-b12/gowebdav` / `rclone`） |
| 8 | 业务数据全塞单 KV 表 | `backend/internal/store/migrations/003.sql`、`backend/internal/store/store.go` | 所有媒体库、照片、影院、书签、任务、同步冲突全部序列化塞进 `records(bucket, id, body)`，无二级索引与 SQL 分页 | 拆分为结构化 SQLite 表 + 索引 + SQLite FTS5，复用旧版 Glass `glass-engine.db` 成熟设计 |
| 9 | 简化版群晖 DSM 与离线下载硬编码 | `backend/internal/nas/dsm.go`、`backend/internal/openlist/offline.go:22` | 仅实现基础 DSM 存储/容器启停，丢弃 QuickConnect/日志/镜像/网络/File Station/Synology Photos；离线下载硬编码 `"tool": "aria2"` | 按旧版 Glass 复用 `LanStash`（Apache-2.0）能力边界并动态枚举 OpenList 离线下载工具 |
| 10 | 影院刮削与音乐播放能力残缺 | `backend/internal/media/cinema/providers.go`、`backend/internal/media/music/music.go`、`frontend/src/Music.tsx` | 影院仅爬豆瓣/IMDb 公开建议接口（易 403/429，无 TMDB/Bangumi）；音乐仅浏览器 `<audio>` + 仅 LRCLIB，无后台音频会话/锁屏控制/跨页连播 | 补齐 TMDB/Bangumi 官方 API、原生音频会话桥与多源歌词，同时评估直接复用 OpenList v4 内置媒体库/Emby/Subsonic 能力 |

---

## 四、此前标记为“已完成/已验”但实际未达交付标准的功能核查

> 依据审计原则：**编译通过、单元测试通过、模拟服务测试通过、页面存在、按钮可点击均不等于功能交付完成。** 以下逐项对最新 `PROGRESS.md` 与 `docs/ROADMAP.md` 中已宣称收口的项目进行独立复核：

| 任务编号 | 此前文档宣称状态 | 实际源码与证据核查结果 | 真实缺口与误判原因 |
| --- | --- | --- | --- |
| **P0-02（官方备份、后台与挂载）** | `PROGRESS.md` / `GLASS_COMPARISON.md` 标为「共享代码与自动化已收口 / 官方 JSON 导入已验」 | **未达标（严重缺陷）** | 1. 仅编译 20/87 个驱动包（22/94 个驱动），导入真实官方备份大面积报「当前内核不支持此驱动」；<br>2. `restore.go` 额外硬编码 21 驱动白名单，且只处理 `Crypt` 依赖，忽略 `Alias`/`Chunk`/`Strm` 依赖；<br>3. `Restore.tsx` 强制跳过 `disabled: true` 项、拒绝局域网 `http://` WebDAV/OpenList、覆盖原有 `remark`/`webdav_policy`；<br>4. 自动化测试仅测了 1 个 WebDAV + 1 个 Crypt 合成样例，未覆盖完整 94 驱动。 |
| **P0-03（配置恢复与 Glass 迁移）** | 标为「共享代码与自动化已收口」 | **部分达标（架构受累于自研纯文本阅读器）** | 离线转换器与加密导出架构清晰，但 EPUB CFI 核验绑定于自研纯文本解析器 `books/book.go`；若替换为 `foliate-js`，现有文本偏移映射需转为直接保留并透传标准 EPUB CFI。此外无真实旧设备库与四端真机实测。 |
| **P0-04（原生播放器、长视频与异常恢复）** | 标为「共享代码与自动化已收口 / 解码工具已验」 | **移动端远未达标** | 1. iOS 仅封装 `AVPlayerViewController`（`player_ios.m`），**无法播放 MKV、FLV、AVI、WEBM、DTS、ASS 字幕**，无法满足真实网盘影视播放；<br>2. Android 仅用裸 `Media3 1.5.1`（`NativePlayer.java`），无 FFmpeg 音频/字幕解码器、无音轨/字幕/倍速控制；<br>3. 桌面端 `mpv` 为独立弹出窗口，无法与共享 UI 联动，且无 Windows ARM64 包；<br>4. 自动化测试仅用 `NativeLaunch` Go 函数 mock 与 9 秒小样片，未测四端真机 2 GiB+ MKV/HEVC。 |
| **P0-05（同步、断点传输与跨设备一致性）** | 标为「共享代码与自动化已收口」 | **基础路径可用，但未复用 rclone 且缺少生产级传输能力** | 1. 仅支持单文件传输与手动规则全量对比，无递归目录队列、无变化监听、无真正限速；<br>2. `rclone` 路径仅为 `rclone rcat` 假集成且未打包；<br>3. 仅在模拟 HTTP 服务端验证，无双真机真实网盘断网/弱网/大文件实测。 |
| **P0-06（大目录、时光相册与折叠屏）** | 标为「共享代码与自动化已收口」 | **移动端缩略图/实况核心能力缺失** | 1. 移动端无 `ffprobe`/`ffmpeg`，导致视频缩略图与 Live Photo `content.identifier` 探测在 Android/iOS 上全部不可用；<br>2. 照片数据全存在 `records` KV 桶中，万项库全量反序列化内存峰值未在真机验证；<br>3. 仅在浏览器用合成数据验证了前端行布局，无真机万项混排/内存/掉帧证据。 |
| **P1-01（应用内后台扩展）** | 标为「共享代码与自动化已收口，待实机」（含本审计者此前参与的 PR #3） | **存在根本前提缺陷（未达完整官方后台兼容）** | 1. **延续了 `service.go.in` 20 包裁剪与 `restore.go` 21 驱动白名单**，仅在表面添加了 `unsupportedReason` 文案，没有从底层恢复完整 94 驱动；<br>2. 远端 OpenList 站点仍禁止查看/管理存储（`mounts.go:76` 403），非本应用创建的本机挂载禁止编辑/删除（`mounts.go:110` 403）；<br>3. 驱动表单仅提供静态文字指引，缺乏真实 OAuth 回调与二维码扫码授权流程；<br>4. 站点设置白名单仅开放 17 项，离线下载工具配置、存储 `load_all`、索引管理等官方后台高频项缺失。 |
| **P1-02（独立 WebDAV、搜索、容量、只读、分享、大 PDF）** | PR #4/#5 标为「共享代码与自动化已收口」并发布了 `v0.3.0-device.8` | **部分可用但存在多处真实环境缺口** | 1. 独立 WebDAV 为手写 256 行子集，未覆盖 Digest Auth、非标 XML 命名空间或重定向场景；<br>2. 远程搜索完全依赖上游 OpenList 开启索引，本机内核未开放搜索索引构建/管理入口；<br>3. 分享管理仅限制为本人创建且强制 1–30 天，未复用官方全部管理项（启用/停用、无期限、自定义 ID）；<br>4. 大 PDF 虽已正确用 `PDFDataRangeTransport` 分段读取，但缺少目录（Outline）、全文搜索、缩放、文字选择与真实高分扫描件内存压测。 |

---

## 五、对照旧版 `OpenListDrive-Glass` 的功能流失清单

对照 `fufh28ncf29/OpenListDrive-Glass`（`5c914e6`），新项目在迁移到统一技术栈的过程中**实际丢失了以下旧版已具备的能力**：

1. **官方完整 OpenList 桌面二进制与全部 87 包 / 94 驱动**：Glass 桌面直接随包分发官方未修改 `OpenList v4.2.10`（Win64/WinARM64/macOS arm64），移动端 `mobile/core.sh` 基于完整官方源码 + 官方 `OpenList-Frontend` dist 构建全量驱动；New 仅剩 20 个驱动包。
2. **官方完整 `rclone v1.76.1` 二进制与虚拟盘挂载能力**：Glass 桌面直接集成官方预编译 `rclone`（Win64/WinARM64/macOS arm64），支撑 Finder/虚拟盘挂载；New 丢弃打包并退化为无效的 `rclone rcat`。
3. **系统级文件管理器集成**：Glass 具备 Windows CFAPI（占位符/按需下载/释放）与 macOS WebDAV/rclone Finder 挂载；New 目前完全空白（列在 P1-03 / P1-04）。
4. **移动端高兼容视频播放**：Glass 集成 Android `LibVLC` + iOS `MobileVLCKit` 兼容通道；New 退化为裸 `Media3` 与裸 `AVPlayer`，iOS 无法播 MKV/DTS/ASS。
5. **现代多格式电子书阅读器**：Glass 四端共享基于 `foliate-js` 的 `glass-reader.html`（完整 EPUB 排版/目录/全文搜索/5 主题/双栏/多色笔记/TTS）；New 退化为纯文本剥离渲染。
6. **群晖全套生态能力**：Glass 整合了 `LanStash` 的 QuickConnect 解析、DSM Auth v7 + SynoToken、Docker 日志/镜像/网络/Project、File Station、以及 Synology Photos 个人+共享双空间（人物/地点/主题）；New 仅留基础磁盘与容器启停。
7. **媒体中心深度能力**：Glass 具备 TMDB + Bangumi 刮削与自摄视频本地 NFO/海报补全、Android Media3 前台音乐服务与 SMTC/MPNowPlaying 锁屏控制、多源双语歌词（LRCLIB/网易云/QQ）、时光相册「那年今日」与 GPS 地图。
8. **结构化 SQLite 引擎**：Glass `engine-go` 采用结构化关系表 + 逐版本迁移前自动备份 + `after_path` Keyset 游标分页；New 退化为单 KV 表全表扫。

---

## 六、坚持的架构底线与纠偏原则

后续全部重构必须严格遵守以下不可妥协的架构红线：

1. **既定技术栈不变**：`React + TypeScript + Tailwind CSS + Motion + Tauri v2 + Go`，四端共用一套前端与一套业务逻辑，平台差异严格收口在宿主原生适配层。
2. **四端完整独立运行**：Windows、macOS、Android、iOS（含 LiveContainer）均保留独立运行完整本机 OpenList 服务端的能力，不依赖额外 NAS/服务器，不做 Lite 精简版，不把后台管理粗暴外跳至外部浏览器。
3. **开源组件复用铁律（社区有预编译包绝不自行重写）**：
   - 第一优先级：官方完整预编译组件（如桌面 `OpenList`、`rclone`、`mpv`/`libmpv`）。
   - 第二优先级：官方 SDK / 动态库 / 静态库。
   - 第三优先级：活跃且可校验的社区预编译组件（如 Apple `MPVKit` XCFramework、Android `mpv-android-lib` AAR / `jellyfin-androidx-media`、`BtbN/FFmpeg-Builds`、`foliate-js`）。
   - 第四优先级：官方原版完整源码与官方构建流程（如 iOS 必须单进程联编的完整 OpenList 内核，**零驱动裁剪、零源码篡改**）。
   - 仅当不存在成熟实现时才自行编写，且允许果断删除、替换此前错误设计与冗余自研代码。
4. **诚实验收分级**：任何功能必须分别记录「源码实现」「真实内核联调」「真实驱动加载」「真实业务操作」「四端真机实测」五类证据，禁止以 Mock/编译通过宣称完成。
