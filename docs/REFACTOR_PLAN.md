# OpenList Drive New — 底层架构重构计划、风险与验收标准

- **制定日期**：2026-12-29
- **基线版本**：`main · 844bc6d`（`v0.3.0-device.8`）
- **前置审计文档**：
  - [全项目底层架构审计报告](ARCHITECTURE_AUDIT.md)
  - [OpenList 集成专项审计](OPENLIST_INTEGRATION_AUDIT.md)
  - [第三方组件核查与替代方案](THIRD_PARTY_COMPONENTS.md)
  - [官方完整驱动兼容性矩阵](DRIVER_COMPATIBILITY.md)

> **总原则**：
> 1. **先止血重构底层，再继续推进 P1-03 等后续业务功能**。
> 2. **凡有官方或活跃社区预编译包的组件，一律优先复用预编译包，严禁自行重写或裁剪维护**。
> 3. **敢于删除和替换既有错误代码**（如 20 驱动手工列表、21 驱动恢复白名单、`router.go` 文本篡改、伪 `rclone rcat`、纯文本 EPUB 解析器），每次替换均须配套**数据迁移与一键回退方案**。
> 4. **严禁仅以“编译通过 / 单元测试通过 / 模拟服务通过 / 按钮可点”宣告完成**；每项交付必须按五级证据（源码实现 / 真实内核联调 / 真实驱动加载 / 真实业务操作 / 四端真机验证）如实分栏验收。

---

## 一、P0 阶段：架构止血与核心底座恢复（最高优先级，阻断后续业务）

### P0-R1：恢复 OpenList 官方完整能力（桌面改官方预编译二进制 + 移动端零裁剪全量驱动）

- **目标**：彻底消灭驱动裁剪与上游源码补丁，让四端默认拥有 OpenList 官方全部 **87 个驱动包 / 94 个驱动**、`internal/archive` 压缩包引擎与 `internal/offline_download` 全部离线下载工具。
- **具体改动与删除清单**：
  1. **桌面端（Windows x64/ARM64、macOS arm64/x64）**：
     - 在锁文件（新增 `packaging/openlist-lock.json` 或并入统一组件锁）中锁定官方 `OpenListTeam/OpenList` Release（如 `v4.2.10`）预编译压缩包与 SHA-256。
     - `backend/internal/kernel/` 新增受控子进程托管器：写入回环配置（强制 `127.0.0.1:<随机端口>`、禁用公网监听与不安全默认密码），拉起未修改的官方 `openlist` 二进制，通过 `/api/public/init/setup` 或 `openlist admin token --data <dir>`（标准输出管道，禁止命令行传密码）建立鉴权会话，并支持平滑重启、崩溃退避重拉与独立内核版本升级。
     - 桌面构建不再依赖 `backend/host/link.py` 拼接 OpenList 源码。
  2. **移动端（iOS ARM64、Android ARM64）**：
     - 保留单进程 Go 静态库/共享库架构（避免双 Go Runtime 冲突与 iOS `exec` 禁令）。
     - **彻底删除** `backend/host/service.go.in` 第 19–38 行的 20 个手工驱动 import，改为直接引入官方完整聚合入口：
       - `_ "github.com/OpenListTeam/OpenList/v4/drivers"`
       - `_ "github.com/OpenListTeam/OpenList/v4/internal/archive"`
       - `_ "github.com/OpenListTeam/OpenList/v4/internal/offline_download"`
     - **彻底删除** `backend/host/link.py` 第 42–47 行对 `server/router.go` 的脆弱字符串删除补丁，改为写入最小占位 `public/dist/index.html`（或通过 `conf.Conf.DistDir` 指向只读空壳目录），做到**零修改 OpenList 官方源码**。
     - Android 同步评估官方 `openlist-android-arm64.tar.gz` 的 16 KB ELF 页对齐情况；若单进程全量联编已通过 16 KB 校验且内存更省，则以移动端统一单进程全量联编为主（全 87 包零裁剪）。
  3. **全量驱动防退化门禁**：
     - 在 `.github/workflows/embedded.yml` 与 `backend/internal/runtime/linked_test.go` 中落地 `TestDriverRegistryParity`：自动比对官方 `drivers/all.go` 驱动集合与客户端实际运行内核 `/v1/sites/local/drivers`，**要求 94/94 零缺失**，同时校验 `/api/public/archive_extensions` 与 `/api/public/offline_download_tools` 非空。
- **数据迁移与回退方案**：
  - OpenList SQLite 数据目录（`<dataDir>/OpenList/data.db`）结构与官方完全一致，升级前自动拷贝 `data.db` 时间戳冷备（仅在冷启动未打开 DB 时备份）。
  - 桌面端从进程内联编切换为官方子进程后，复用同一 `<dataDir>/OpenList` 目录与 `/本机文件` 挂载，不丢失既有存储配置；回退旧版本时直接还原冷备 `data.db` 即可。
- **风险与对策**：
  - *风险 1（iOS 编译兼容性）*：全 87 包引入 `halalcloud`/`mega` 等依赖 `rclone` 的包可能在未来升级 `rclone` 时触及 iOS 兼容问题。*对策*：在 CI 中实跑真实 iOS arm64 编译门禁，必要时复用官方 `OpenList-Mobile/openlist-lib/scripts/fix_ios_dependencies.sh` 最小适配。
  - *风险 2（桌面 AGPL 合规与杀软误报）*：独立未修改官方 `openlist` 二进制实际让 AGPL-3.0 边界更清晰；打包时随包附官方 Release 来源、版本哈希与 AGPL-3.0 声明。
  - *风险 3（包体增加）*：全 87 驱动包预计使移动端安装包增加约 3–6 MiB，桌面端官方二进制约 25–35 MiB，属于完整功能必需成本，可在构建检查中记录包体趋势。
- **验收标准**：
  - 真实内核联调：`TestDriverRegistryParity` 在桌面官方二进制与移动端联编内核上均达到 **94/94 驱动注册一致**；
  - 真实驱动加载：在隔离环境下加载 `Alias`、`SMB`、`FTP`、`SFTP`、`189CloudPC`、`QuarkTV`、`WebDav`、`Crypt` 等原缺失驱动不再报驱动不存在；
  - 四端真机：在 Windows、macOS、Android、iOS 上独立冷启动并正常列出 `/本机文件` 及恢复的外部存储（待真机实测后方勾选结项）。

---

### P0-R2：重构官方备份导入、动态驱动表单与全场景后台管理

- **目标**：废除 21 驱动正选白名单，全面恢复官方 JSON 备份导入与完整存储/后台管理体验，消灭误导性的「当前内核不支持此驱动」提示。
- **具体改动与删除清单**：
  1. **删除白名单，改用能力驱动 + 极小化安全拒绝集**：
     - 删除 `backend/internal/transport/httpapi/restore.go` 第 16–24 行的 `restorable()` 21 驱动白名单。
     - 仅保留明确安全护栏：`Local` 驱动禁止从外部备份自动写入任意绝对路径（返回 `platform_sandbox_restricted`）；路径不得覆盖客户端托管的 `/本机文件`（返回 `data_safety_risk`）。
     - 其余全部驱动均直接校验当前运行内核 `/api/admin/driver/list` 是否存在及其动态字段定义。
  2. **升级官方备份导入（`Restore.tsx` + `httpapi/restore.go` + `openlist/restore.go`）**：
     - 落地六类结构化原因码（`driver_not_registered`、`platform_sandbox_restricted`、`auth_required`、`invalid_config`、`client_feature_pending`、`data_safety_risk`），前端清晰分色展示，严禁混为一谈。
     - 支持 `disabled: true` 挂载项（默认取消勾选、允许按需勾选并以停用状态导入）。
     - 支持局域网地址（`RFC1918`/`127.0.0.1`/`.local`）的 `http://` 及自签证书选项，在预览界面以显式安全警告勾选框确认放行，避免误杀 NAS 用户备份。
     - 依赖排序从单一 `Crypt` 扩展为通用 DAG：覆盖 `Crypt`（`remote_path`）、`Alias`（多行 `paths`）、`Chunk`（`remote_path`）、`Strm`（源路径），准确检测环依赖与缺失源挂载。
     - 保留原备份 `remark`、`webdav_policy`、`down_proxy_url` 等合法字段，不再用固定 `drive-restore-v1` 覆写用户备注（改用独立元记录或直接放开管理员对全部非 `/本机文件` 存储的管理权）。
  3. **放开完整存储管理与动态表单（`Mounts.tsx` + `DriverForm.tsx` + `httpapi/mounts.go`）**：
     - 取消 `!current.Managed -> 403` 的人为限制（仅锁定系统托管的 `/本机文件` 不可误删）；允许管理员编辑任意挂载的非凭据属性（缓存时间、排序、代理策略、挂载路径）及选择性更新凭据，支持一键 `load_all` 重载。
     - 远端 OpenList 站点在用户显式进入「远端站点后台」且具备管理员身份时，开放完整的存储查看/新增/编辑/启停/移除能力（同时继续确保远端站点绝不成为默认管理目标）。
     - `DriverForm.tsx` 基于内核返回的 `common` + `additional` 全量字段动态渲染，未命中中文译名时自动展示原字段名 + 上游 `help`，并依据字段特征动态生成授权向导与官方授权文档入口。
     - 取消 `backend/internal/openlist/offline.go:22` 的 `"tool": "aria2"` 硬编码，动态拉取 `/api/public/offline_download_tools` 供用户选择；在后台开放 OpenList 搜索索引构建与进度控制（`/api/admin/index/*`）。
- **数据迁移与回退方案**：
  - 兼容读取此前以 `drive-managed-v1` / `drive-restore-v1` 写入的存量挂载，无需迁移表结构；导入任何备份前保留已有挂载不自动覆盖。
- **验收标准**：
  - 通过脱敏合成全类型官方备份批量导入回归（含明文与 CryptoJS AES 加密、覆盖 20+ 种含原缺失驱动、`Alias`/`Crypt` 嵌套依赖、局域网 HTTP 确认、停用项与全部 6 类错误码断言）；
  - 真实业务操作：用真实脱敏后的多网盘官方备份文件在隔离实例导入并实测列目录与打开文件。

---

### P0-R3：补齐四端统一高兼容播放器与媒体工具链（社区预编译包方案）

- **目标**：终结“iOS 播不了 MKV/DTS/ASS、Android 缺软解与字幕、移动端零 FFmpeg 导致缩略图与实况探测失效、桌面缺 Windows ARM64 与硬件加速”的现状。
- **具体改动与替换清单**：
  1. **iOS / iPadOS（含 LiveContainer）**：
     - 引入 `mpvkit/MPVKit`（最新 `v1.1.1`，优先选用 LGPL 或按 GPL 合规附源码链接的预编译 `Libmpv.xcframework` + `Libav*.xcframework` + SHA-256 校验），替换单一的 `AVPlayerViewController`（`player_ios.m`）为支持 `libmpv` 渲染 + `AVPlayer` 备选的双通道原生播放视图，支持 MKV/HEVC/FLV/DTS/ASS/音轨字幕切换/倍速/手势与进度回写。
     - 利用 `Libavformat` / 系统 `AVAssetImageGenerator` 补齐移动端视频缩略图与 MOV `com.apple.quicktime.content.identifier`（Live Photo）探测。
  2. **Android ARM64**：
     - 接入成熟社区预编译 `abdallahmehiz/mpv-android`（`mpv-android-lib-v0.2.1.aar`）或 `media-kit/libmpv-android-video-build`（验证 16 KB ELF 页对齐！）作为主兼容播放引擎（或 `Media3 + jellyfin/jellyfin-androidx-media` `media3-ffmpeg-decoder` 作为零自编双引擎），补齐 MKV/AC-3/EAC-3/DTS/TrueHD/ASS 字幕、音轨字幕切换、倍速、AudioFocus 与锁屏控制。
     - 利用系统 `MediaMetadataRetriever` / `mpv` 内置 `libav` 补齐 Android 视频缩略图与轨道探测。
  3. **桌面端（Windows x64/ARM64、macOS arm64/x64）**：
     - 将 `packaging/media-lock.json` 中偏旧的 `eugeneware/ffmpeg-static@b6.1.1` 升级为 `BtbN/FFmpeg-Builds`（覆盖 `win64` + `winarm64` n8.1 稳定支线）与 macOS 新版预编译构建（如 `MPVKit` `FFmpeg-all.zip`）。
     - 补齐 `mpv-player/mpv@v0.42.0` 的 `aarch64-w64-mingw32` Windows ARM64 预编译包。
     - 清理 `backend/internal/tools/tools.go:196` 过窄的 `-format_whitelist`（放行 `mpegts`、`flv`、`asf`、`rm`、`ogg`、`heif` 等合法格式），探测并优先使用硬件加速编码器（`h264_videotoolbox` / `h264_mf` / `h264_nvenc`），失败再回退 `libx264`。
     - 桌面 `mpv` 接入 JSON IPC 命名管道/Unix Socket，允许共享 React UI 实时切换音轨/字幕/倍速/选集与片头片尾跳过；中期评估基于官方预编译 `libmpv` 实现同窗内嵌渲染。
- **数据迁移与回退方案**：
  - 播放进度表结构保持不变；保留 WebView `<video>` 与系统原生播放器（`AVPlayer` / `Media3`）作为设置中可切换的回退引擎，一旦某设备硬件解码异常可一键切回。
- **风险与对策**：
  - *风险 1（Android 16 KB 页对齐）*：引入任何第三方 Android `.so`/`.aar` 必须在 CI 中经过 `packaging/export.py:validate_android_lib` 强制校验（`min(LOAD align) >= 16384`），不达标则换包或从其官方脚本加 `-Wl,-z,max-page-size=16384` 构建。
  - *风险 2（许可证合规）*：若采用 GPL 预编译包，在 `DriveMedia/NOTICE.txt` 与移动端「关于/开源许可」页面完整公示对应源码 URL、版本哈希与 GPL/LGPL 全文。
- **验收标准**：
  - 四端真机实测 MKV（HEVC 10-bit + 多音轨 AC-3/DTS + 内嵌/外挂 ASS 字幕）与 >2 GiB 原片，10 分钟跳至 40 分钟重开偏差 ≤ 3 秒；
  - Android / iOS 真机实测时光相册视频缩略图生成与 Live Photo 实况关联正常。

---

## 二、P1 阶段：替换重复造轮子模块，追齐 Glass 核心体验

### P1-R1：接入官方预编译 `rclone v1.76.1`，废除假集成并支撑桌面挂载（前置支撑 P1-03 / P1-04 / P1-05）

- **目标**：停止在桌面端用 Go 重复造传输队列、限速和虚拟盘挂载轮子。
- **改动清单**：
  - 在桌面打包锁文件中引入官方 `rclone/rclone@v1.76.1`（MIT，含 Win x64/ARM64、macOS arm64/x64 + SHA-256），由 `host.rs` 自动注入 `DRIVE_RCLONE`。
  - **删除** `backend/internal/tools/tools.go:152-176` 与 `transfer/transfer.go:158-166` 中无效的 `rclone rcat` 代码。
  - Go 后端通过带随机 Basic Auth 的 `127.0.0.1` `rclone rcd`（RC HTTP API）对接本机 OpenList `/dav`，承接：
    1. **macOS Finder 挂载（P1-04）**：`rclone mount` / `mount_webdav` 挂载多卷并严格仅监听 `127.0.0.1`；
    2. **Windows 虚拟盘与大文件传输（P1-03 / P1-05）**：结合可选 `WinFsp` 或原生 CFAPI（Rust `windows-rs`）实现系统文件管理器集成，并将桌面递归目录队列、并发数与带宽限速交由 `rclone` 执行；
  - 保留 Go 轻量断点传输与 `sync/replica.go` 跨设备 7 范围元数据同步用于移动端与无 rclone 环境。
- **回退与验收**：支持在设置中将传输引擎切换回纯 Go 引擎；验收需覆盖嵌套千文件目录递归上传/下载、限速生效、断网续传、Finder 拖入修改与 Windows 磁盘释放一致性。

### P1-R2：用 `foliate-js`（MIT）替换自研纯文本 EPUB 阅读器（替代原 P1-08 阅读器底层）

- **目标**：删除脆弱的自研纯文本 EPUB 剥离器，四端恢复完整排版、插图、目录、批注以及 MOBI/AZW3/CBZ 真实阅读能力。
- **改动清单**：
  - 前端直接引入 `johnfactotum/foliate-js`（MIT，参考旧版 Glass `shared/book-reader/glass-reader.html`），通过本地鉴权流接口读取书籍原件。
  - 简化 `backend/internal/media/books/book.go`（仅保留书籍元数据/封面提取与 TXT 分章），将 `cfi.go` 收口为标准 EPUB CFI 格式校验与 Glass 迁移兼容层，不再强行把复杂 XHTML 压扁为纯文本偏移。
  - 补齐多主题排版、双栏、全文搜索、多色高亮批注、Markdown 导出与系统 TTS 朗读。
- **数据迁移与回退**：已有书签和进度记录中的 `cfi` 字段直接透传给 `foliate-js`；对无 `cfi` 的旧 TXT/纯文本书签按章节号 + 文本引用平滑回退定位。
- **验收标准**：四端加载含插图/CSS 的真实 EPUB、MOBI、AZW3、GB18030 TXT，验证原版排版渲染、CFI 书签跨设备定位、全文搜索与导出。

### P1-R3：SQLite 结构化表迁移与 FTS5 索引升级

- **目标**：消除 `records(bucket, id, body BLOB)` 单 KV 桶全表反序列化瓶颈，支撑万项相册与大型媒体库在移动端流畅运行。
- **改动清单**：
  - 新增 `migrations/004.sql`：将 `photos`、`media_items`、`progress`、`highlights`、`jobs`、`sync_conflicts` 迁出 `records` 表，建立结构化关系表、复合索引（如 `(library_id, hidden, taken_at DESC, id)`）与 `FTS5` 虚拟全文索引表。
  - 迁移前自动热备原 `drive.db`（`VACUUM INTO` 或关闭后拷贝冷备），迁移全程单事务原子执行，失败自动回滚并保留旧库。
  - 接入 `fsnotify/fsnotify` 替代纯手工全量目录对比，提升本地同步触发效率。
- **验收标准**：使用 10,000+ 照片与 5,000+ 媒体文件合成数据集，对比重构前后查询耗时与移动端 Go 堆峰值内存，验证迁移可回退且零数据丢失。

### P1-R4：补齐业务中心与群晖生态缺失能力（对齐旧版 Glass）

- **驱动授权交互升级**：针对主流网盘（夸克/115/天翼/阿里/百度/OneDrive/GoogleDrive）接入应用内 OAuth 授权流与二维码扫码引导（基于上游 OpenList 或 OpenList-APIPages 协议），降低手动抓 Cookie 门槛。
- **影视与音乐中心（原 P1-06 / P1-07）**：
  - 影院补齐 TMDB + Bangumi 官方 API 接入与自摄视频本地 NFO/封面缺项补齐（零外网查询），并评估与 OpenList v4 内置媒体库数据的可选互通；
  - 音乐中心在原生宿主层补齐四端后台音频会话与锁屏/线控（Windows SMTC、macOS/iOS `MPNowPlayingInfoCenter`、Android Media3 `MediaSessionService`），补齐跨页连续播放与多源双语歌词。
- **群晖全套生态（原 P1-09 / P1-10）**：按 Apache-2.0 合规要求将旧版 Glass 已验证的 DSM 协议能力（QuickConnect、Auth v7 + SynoToken、容器日志/镜像/网络、File Station、Synology Photos 个人+共享双空间）统一迁入 Go `internal/nas/`，供四端共享 UI 复用。
- **HEIC / EXIF 库升级**：用维护活跃的 Go EXIF/HEIF 元数据库替换 2019 年停更的 `rwcarlsen/goexif`，完整支持 GPS 与现代机型拍摄时间。

---

## 三、P2 阶段：长期维护、工程治理与五级验收体系

### P2-R1：预编译组件统一锁定、自动巡检与合规清单
- 建立统一的 `packaging/components-lock.json` 管理 OpenList、rclone、FFmpeg/ffprobe、mpv/libmpv、MPVKit、mpv-android-lib 等所有预编译包的版本、URL、SHA-256、架构与许可证。
- CI 自动校验：① 所有下载包 SHA-256；② Android 全部 `.so` 满足 16 KB ELF 页对齐；③ macOS 通用包 `lipo -verify_arch` 与签名校验；④ 自动生成 `THIRD_PARTY_NOTICES.txt` 随四端安装包分发。
- 视需求补齐 Windows ARM64 构建与 PDF.js 目录/全文搜索/文本层选择、受控 Legado 书源声明式正则增强。

### P2-R2：建立五级诚实验收门禁（终结“测试全绿但功能不可用”）

所有 P0/P1/P2 重构任务必须逐项填报下表，**缺任意前置级别不得勾选完成**：

| 验收级别 | 验证内容 | 自动化/人工方式 | 能否单独证明交付完成 |
| --- | --- | --- | :---: |
| **L1 · 源码与静态编译** | `gofmt`、`go vet`、`tsc --noEmit`、四端交叉编译、16 KB 页对齐检查 | CI 每次 PR 必跑 | 否 |
| **L2 · 单元与模拟服务** | Go `-race`、Python 单测、Playwright 模拟站点测试 | CI 每次 PR 必跑 | 否 |
| **L3 · 真实内核联调** | 真实官方 OpenList 二进制/全量联编内核 + `TestDriverRegistryParity`（94/94 驱动零缺失）+ 全类型合成备份批量导入 | CI `Linked OpenList` 必跑 | 否 |
| **L4 · 真实驱动与真实业务操作** | 隔离测试账号下真实加载多网盘/WebDAV/SMB/Alias/Crypt 挂载、真实 MKV/HEVC/ASS 播放、真实 EPUB/MOBI 阅读、真实大文件续传 | 隔离环境实测留痕 | 仅证明单端可用 |
| **L5 · 四端真机实测** | Windows、macOS、iOS（含 LiveContainer）、Android 真机冷启动、杀进程恢复、内存峰值、弱网长视频与系统挂载 | 四端真机逐一记录设备型号/系统版本/结果 | **最终结项唯一依据** |

---

## 四、推荐执行顺序与里程碑

1. **第一轮 PR（立刻执行）**：完成 **P0-R1**（桌面官方预编译 OpenList 二进制 + 移动端零裁剪全 87 包/94 驱动 + 消除 `router.go` 补丁 + CI 94 驱动全量枚举对比门禁）。
2. **第二轮 PR**：完成 **P0-R2**（废除 21 驱动恢复白名单、落地 6 类结构化错误原因、支持局域网地址/停用项/多依赖拓扑/全量存储编辑与远端存储管理、开放 OpenList 全部离线下载工具与索引入口）。
3. **第三轮 PR**：完成 **P0-R3**（四端 FFmpeg/mpv/libmpv 社区预编译包升级：iOS `MPVKit`、Android `mpv-android-lib` / `jellyfin-androidx-media`、桌面 `BtbN/FFmpeg-Builds` + Win ARM64 + mpv IPC）。
4. **第四轮起**：依次推进 **P1-R1**（官方 `rclone` 集成与 Finder/Windows 挂载）→ **P1-R2**（`foliate-js` 阅读器）→ **P1-R3**（SQLite 结构化表 + FTS5）→ **P1-R4**（交互授权、TMDB/Bangumi、后台音频、群晖全功能）→ **P2**。
5. **暂停新业务开发门禁**：在 **P0-R1 与 P0-R2** 合入 `main` 并通过 L3 真实内核 94 驱动全量验收前，暂停推进 P1-03 等新业务需求及任何新 `device` 打包发布。

## Wave 2 后续调整（PR #10）

四中心共用任务引擎和 SQLite，扫描按相册、影院、音乐、阅读分开排队，每类最多一个执行中任务。普通文件操作保持独立有序。取消按任务 ID 传递，同目录并发刷新遇到版本冲突时再读取一次。文件页按目录快照缓存配套文件索引，普通目录无需构造视频列表。影院只为每个含视频的目录建立一次名称索引。文件夹下载沿用 Go 流式传输与本机路径约束，后续的 rclone 批量并发、限速和 ETA 仍在 P1-05 范围。

本轮没有更换 OpenList、播放器内核、驱动注册或长期签名方式。回退可单独关闭文件页配对，或撤销 PR 后重建。无需迁移数据库，已下载文件由用户保留。
