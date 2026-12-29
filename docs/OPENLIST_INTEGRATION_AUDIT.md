# OpenList 内核、驱动、官方备份与预编译组件专项审计

- **审计日期**：2026-12-29
- **当前仓库基线**：`main · 844bc6d`（`v0.3.0-device.8`）
- **核查的上游项目与实证时间**：
  - `https://github.com/OpenListTeam/OpenList`（锁定提交 `4df9d8dbb9023b534bb9a8763a6da35a6e0e03a9`；最新稳定 Release `v4.2.10`，2026-11-19）
  - `https://github.com/OpenListTeam/OpenList-Mobile`（锁定提交 `74d1977d2bdcf6d5c6abc03c661486c0bcff1a52`；最新 Release `v4.2.9.26102517`，2026-10-25）
  - `https://github.com/OpenListTeam/OpenList-Desktop`（最新 Release `v0.9.1`，2026-07-26，仓库持续更新至 2026-12-27）
  - `https://github.com/OpenListApp/OpenListApp` 与 `https://github.com/OpenListApp/OpenListLib`（最新带二进制 Release `v2025.07.292` / `v2025.07.19`，2025-07）

---

## 一、上游项目与预编译产物实证核查

> 下列结论全部基于 2026-12-29 通过 GitHub API 对各仓库 Release 资产、Workflows 与源码的直接查证，非猜测推断。

| 上游项目 | 许可证 | 最新 Release 与日期 | 实际提供的预编译产物 | 驱动数量 | 可复用性评估 |
| --- | --- | --- | --- | --- | --- |
| **`OpenListTeam/OpenList`**（官方服务端） | AGPL-3.0 | `v4.2.10`（2026-11-19）<br>（`main` 持续活跃至 2026-12-29） | **完整预编译独立二进制**（54 个资产）：<br>- Windows：`openlist-windows-amd64.zip`、`openlist-windows-arm64.zip`、`openlist-windows-386.zip`<br>- macOS：`openlist-darwin-arm64.tar.gz`、`openlist-darwin-amd64.tar.gz`<br>- Android：`openlist-android-arm64.tar.gz`、`openlist-android-amd64.tar.gz`、`openlist-android-arm.tar.gz`、`openlist-android-386.tar.gz`<br>- Linux / FreeBSD 全架构<br>- **无 iOS 产物** | **87 个驱动包 / 94 个驱动**（`drivers/all.go`） | **Windows 与 macOS 可直接作为未修改官方二进制复用**（支持 `openlist server --data <dir>`、`openlist admin token` 等原生 CLI，且官方 `OpenList-Desktop` 与旧版 `Glass` 均已验证）。Android 二进制存在 W^X 与 16 KB ELF 对齐约束，见下文专节评估。 |
| **`OpenListTeam/OpenList-Mobile`**（官方移动端） | AGPL-3.0 | `v4.2.9.26102517`（2026-10-25） | GitHub Release **仅发布 Android APK**（`arm64-v8a` / `armeabi-v7a` / `x86_64`），**未发布独立的预编译 `.aar` 或 `.xcframework`**。<br>其 `.github/workflows/build_openlist.yaml` 在 CI 中通过 `gomobile bind` 编译 `openlist-android-aar` 与 `openlist-ios-xcframework`（仅作为 50 天过期的 Actions Artifact 供本仓消费）。 | 完整 **87 包 / 94 驱动**（经 `openlistlib/settings.go` → `cmd` → `drivers` 完整导入） | **官方构建流程与 `openlistlib` 封装完整且活跃**，但未在 Release 分发独立内嵌库；且若在 iOS/Android 上把官方 AAR/XCFramework 与本项目 `libdrive` 同时链接，会产生**双 Go Runtime 符号与信号处理冲突**，因此移动端应直接按官方流程将完整未裁剪 OpenList 编译进同一个 Go 桥接库。 |
| **`OpenListTeam/OpenList-Desktop`**（官方 Tauri 桌面端） | GPL-3.0 | `v0.9.1`（2026-07-26，代码活跃至 2026-12-27） | 桌面安装包（`.exe`/`.dmg`/`.deb`/`.rpm`），其 `scripts/prepare.js` 直接拉取官方 `OpenList` 预编译二进制与官方 `rclone` 预编译二进制作为 Tauri sidecar。 | 与官方一致（全部 94 驱动） | **极佳的桌面端架构参照**：证实 Tauri 桌面端完全不需要也不应该从源码自行裁剪编译 OpenList。 |
| **`OpenListApp/OpenListApp` & `OpenListApp/OpenListLib`**（社区 Flutter 客户端及库） | MIT（App） / AGPL-3.0（Lib） | `OpenListApp` `v2025.07.292`（2025-07-29）<br>`OpenListLib` `v2025.07.19`（2025-07-19） | 曾在 Release 发布 `mobile.aar`、`OpenListMobile.xcframework.zip`、`mobile_amd64.dll`、`libmobile_amd64.so`、`libmobile_arm64.so`。 | **仅 69 个驱动包**（停留在 2025-07，基于 Go 1.23.4） | **不建议复用**：`OpenListLib` 已超过 **17 个月未同步上游也未发新版**，缺少 18 个驱动包与大量安全/网盘协议修复；且独立链接同样会与本项目 Go 后端产生双 Go Runtime 冲突。 |

---

## 二、十个核心审计问题的实证回答

### 1. 官方是否已经提供完整可用的预编译内核或内嵌库？
- **完整预编译独立内核**：**是**。`OpenListTeam/OpenList` 在每个正式 Release（最新 `v4.2.10`）中均发布包含全部 87 个驱动包（94 个驱动）、`internal/archive`、`internal/offline_download` 和官方前端资源在内的完整预编译二进制，覆盖 Windows（amd64/arm64/386）、macOS（arm64/amd64）、Linux 全架构及 Android（arm64/amd64/arm/386）。
- **官方独立发布的内嵌库（AAR / XCFramework / 静态库）**：**否**。`OpenListTeam/OpenList-Mobile` 仅在 CI 内部生成临时 Actions Artifact，未在 GitHub Releases 公开发布可直接消费的 `.aar` 或 `.xcframework`；社区 `OpenListApp/OpenListLib` 虽发布过但已停更 17 个月且驱动滞后。

### 2. 哪些平台可以直接使用官方二进制？
- **Windows（x64、ARM64）**：**完全可以直接使用官方预编译二进制**（`openlist-windows-amd64.zip`、`openlist-windows-arm64.zip`）。由 `drive-sidecar` 作为受控子进程拉起，强制绑定 `127.0.0.1:<随机空闲端口>`，不向局域网暴露。
- **macOS（Apple Silicon arm64、Intel x86_64）**：**完全可以直接使用官方预编译二进制**（`openlist-darwin-arm64.tar.gz`、`openlist-darwin-amd64.tar.gz`），通用包通过 `lipo` 合并或按架构目录存放（与当前 `DriveMedia/{arm64,x86_64}` 一致）。
- **Android（ARM64，需权衡）**：官方虽提供 `openlist-android-arm64.tar.gz`，但存在两项硬限制需核验：① Android API 29+ 禁止执行应用数据目录内文件，必须改名为 `jniLibs/arm64-v8a/libopenlist.so` 并开启 `useLegacyPackaging = true` 才能由 `nativeLibraryDir` 执行；② 必须通过 `readelf -lW` 校验其 ELF `LOAD` 段满足 Android 15 的 **16 KB 页对齐**（否则无法通过 `packaging/export.py:67-74` 校验与 Google Play / Android 15 真机要求）；③ 独立子进程在 Android 后台查杀策略下会与主进程生命周期不同步，且占用双份 Go Runtime 内存。因此 Android 端**若实测官方包满足 16 KB 对齐且生命周期可控则可复用，否则更推荐在单 Go 共享库 `libdrive.so` 中完整编译官方未裁剪 OpenList（全 87 包）**。

### 3. 哪些平台确实必须从源码编译？
- **iOS / iPadOS（含 LiveContainer）**：**确实必须从源码编译**，原因有三：
  1. iOS 操作系统沙盒严格禁止应用 `fork`/`exec` 启动外部独立可执行进程；
  2. 官方未发布 iOS 预编译 XCFramework，社区 `OpenListApp/OpenListLib` 停更 17 个月且不可用；
  3. 即使有第三方 Go XCFramework，一个 iOS 进程内不能同时静态链接两份 Go Runtime（`libdrive.a` + `Openlistlib.xcframework` 会引发符号冲突与信号抢占），因此必须将完整未裁剪的官方 OpenList 与 `backend/` 业务代码编译进同一份 `libdrive.a` 静态库。
- **但必须强调**：「必须从源码编译」绝不等于「可以裁剪驱动或魔改上游代码」。源码编译必须 100% 复用官方 `drivers/all`、`internal/archive`、`internal/offline_download`！

### 4. 为什么当前项目自行拼装上游源码？
核查 `backend/host/link.py`（第 1–56 行）、`backend/host/README.md` 与 `.github/workflows/embedded.yml` 可还原原因：
- 当初设计意图是让桌面（`drive-sidecar`）与移动端（`libdrive.so`/`libdrive.a`）共用“同一套进程内嵌入 OpenList”的路径，并复用了 `OpenList-Mobile` 里的 `ensureAdmin()` / `AdminToken()` / `ForceDBSync()` 三个辅助函数。
- 因为 OpenList 官方仓库本身没有 `openlistlib` 包，而 `OpenList-Mobile` 仓库本身又不含 OpenList 源码（通过 `init_openlist.sh` 在构建时合并），前序开发写了 `backend/host/link.py` 将两个仓库的指定 commit 拼到一个临时目录里编译。
- **这一决策在桌面端完全是过度设计**：牺牲了官方预编译二进制的开箱完整性、可热重启能力（当前 `service.go.in:50-56` 因进程内全局状态限制，重启内核必须重启整个应用！）和清晰的 AGPL 边界。

### 5. 为什么需要手动维护驱动注册列表？
**结论：完全不需要！纯属 `link.py` 错误裁剪造成的自毁链路。**
实证调用链如下：
1. 官方 `OpenList` 在 `cmd/root.go`（第 8–10 行）中写明了完整注册入口：
   ```go
   _ "github.com/OpenListTeam/OpenList/v4/drivers"
   _ "github.com/OpenListTeam/OpenList/v4/internal/archive"
   _ "github.com/OpenListTeam/OpenList/v4/internal/offline_download"
   ```
2. 官方 `OpenList-Mobile` 之所以能自动拥有全部 87 包 / 94 驱动，是因为其 `openlist-lib/openlistlib/settings.go`（第 4 行）导入了 `"github.com/OpenListTeam/OpenList/v4/cmd"`，从而自动触发 `cmd/root.go` 的全部匿名导入。
3. 而当前项目的 `backend/host/link.py`（第 36–37 行）只复制了 `["admin.go", "server.go", "runtime.go"]`，**唯独跳过了 `settings.go`**！导致 `drivers`、`internal/archive`、`internal/offline_download` 全部脱钩。
4. 随后作者在 `backend/host/service.go.in`（第 19–38 行）里手工补写了 20 行 `_ "github.com/OpenListTeam/OpenList/v4/drivers/..."`，把一个原本零维护成本的一行导入变成了一个残缺的 20 驱动手工清单！

### 6. 为什么不能直接使用官方完整驱动注册入口？
**实证结论：没有任何技术障碍阻止使用官方完整驱动注册入口 `_ "github.com/OpenListTeam/OpenList/v4/drivers"`！**
我们已对锁定版本 `4df9d8dbb9023b534bb9a8763a6da35a6e0e03a9` 全部 87 个驱动包执行了源码全量扫描：
- **CGO 依赖**：**0 个**驱动包使用 `import "C"`，全部 87 个包均为纯 Go！
- **平台构建标签（`//go:build`）**：除 `drivers/local`（已包含在当前 20 个包中，且已通过四端编译）外，其余 86 个驱动包的非测试代码均**无任何操作系统构建限制**！
- **`os/exec` 外部命令调用**：仅 `drivers/local` 存在（用于本机视频/PDF 缩略图），其余 86 个驱动包均为纯网络/协议实现。
- **`github.com/rclone/rclone` 依赖**：仅 4 个包使用（`crypt`、`halalcloud`、`halalcloud_open`、`mega`）。当前项目已编译 `crypt` 且 OpenList 锁定版本已升级至 `rclone v1.76.1` 与 `OpenListTeam/times v0.1.0`，已在 `device.yml` 中正常通过 Windows/macOS/Android/iOS 四端编译（若未来升级 `rclone` 偶发 iOS `buildinfo` 编译问题，只需复用官方 `OpenList-Mobile/openlist-lib/scripts/fix_ios_dependencies.sh` 的 5 行标准适配即可）。
- **包体影响评估**：在移动端完整引入 87 个驱动包（相对当前 20 个包）预计仅增加约 8–15 MiB 未压缩二进制体积（压缩后约 3–6 MiB），与“76.6% 官方驱动不可用、导入官方备份大面积失败”的灾难性体验相比微不足道。

### 7. 为什么要额外建立驱动恢复白名单？
核查 `backend/internal/transport/httpapi/restore.go`（第 14–24 行）注释：
```go
// Keep this positive list independent of future upstream driver registration.
// Local filesystem and process-backed drivers must never be restorable.
```
- **初衷是合理的**：防止导入官方备份时把任意宿主机绝对路径通过 `Local` 驱动挂进客户端，突破沙盒隔离（尤其是 iOS/Android 容器沙盒与桌面安全边界）。
- **但实现方式严重错误**：为了禁止 **1 个**本地文件系统驱动（`Local`），作者却把策略写成了**仅放行 21 个硬编码驱动名的正选白名单（Allowlist）**！
- 更糟糕的是，这个白名单被连锁复用到了多处核心逻辑：
  - `backend/internal/transport/httpapi/mounts.go`（第 54–55 行）：用 `restorable(name)` 决定 `supported`，直接把所有未列名的驱动标为不可创建；
  - `backend/internal/transport/httpapi/admin.go`（第 28–30 行，P1-01 延续了该错误）：对所有非白名单驱动返回「暂未纳入本应用安全白名单」；
  - `frontend/src/Restore.tsx`（第 90、185 行）：把非 `restorable` 的驱动一律向用户撒谎式提示为「当前内核不支持此驱动」。
- **正确做法**：彻底废弃驱动正选白名单，改为**极小化安全拒绝集（Denylist）+ 参数安全策略**：
  - 仅禁止从备份恢复/后台随意新建 `Local` 驱动到任意宿主机路径（本机目录须由操作系统文件选择器显式授权，应用私有目录由 `/本机文件` 托管）；
  - 其余全部由当前运行内核 `/api/admin/driver/list` 动态声明的驱动（如 `Alias`、`SMB`、`FTP`、`SFTP`、`AList V3`、`189CloudPC`、`QuarkTV`、`115 Share`、`GooglePhoto` 等）全部允许动态渲染表单、新增、编辑与备份恢复！

### 8. 当前修改了哪些 OpenList 官方代码？哪些修改真正必要？
经核查 `backend/host/link.py`、`backend/host/service.go.in` 与 `backend/host/adapter.go.in`，当前对上游代码的修改与侵入共 4 处：

| 修改/侵入点 | 所在位置 | 实际做法 | 是否真正必要 | 更优替代方案 |
| --- | --- | --- | --- | --- |
| 1. 暴力删除 `server/router.go` 中的 `static.Static(...)` | `backend/host/link.py:42-47` | 用字符串精确匹配删除 `static.Static(g, ...)` 调用 | **不必要且极其脆弱**（上游改一个换行就会构建崩盘）。仅因未提供 `public/dist/index.html` 会触发 `server/static/static.go:76` `Fatalf` | 桌面用官方预编译二进制（自带官方前端 dist）；移动端从源码构建时，在 `public/dist/index.html` 放最小占位 HTML 或配置 `conf.Conf.DistDir`，**零修改上游源码** |
| 2. 跳过 `OpenList-Mobile` 的 `settings.go` | `backend/host/link.py:36-37` | 只复制 `admin.go`、`server.go`、`runtime.go` | **严重有害**（直接导致丢掉全部 87 个驱动包、压缩包引擎与离线下载工具） | 保留或直接显式导入 `_ "github.com/OpenListTeam/OpenList/v4/drivers"`、`internal/archive`、`internal/offline_download` |
| 3. 自行编写 `service.go.in` 替代官方启动流程 | `backend/host/service.go.in:124-178` | 绕过 `bootstrap.Start()`，自行拼装 `gin.New()` + `server.Init(routes)` + 仅 20 个驱动 | 仅“监听 `127.0.0.1:0` 随机回环端口 + 内部 Token 鉴权 + 维护 `/本机文件` 沙盒路径（含 iOS 容器换址同步）”在移动端有价值；**裁剪驱动与跳过 `archive`/`offline_download` 完全有害** | 桌面直接拉起官方二进制（配置 `127.0.0.1:<port>`）；移动端保留薄封装但导入官方全部模块 |
| 4. 覆盖 `go.mod` replace 指令 | `backend/host/link.py:50-55` | 复制上游 `go.mod` 的 `replace` 到 `backend/go.mod` | 仅在单进程联编（移动端）时为 Go modules 机制所需 | 桌面改用官方二进制后，桌面构建彻底脱离上游 `go.mod` 耦合 |

### 9. 当前实现与官方完整 OpenList 在功能上有哪些差异？

| 功能维度 | 官方完整 OpenList (`v4.2.10` / `4df9d8d`) | 当前 New 项目实际能力 | 真实差距 |
| --- | --- | --- | --- |
| **存储驱动数量** | **87 个包 / 94 个驱动** | 仅 **20 个包 / 22 个驱动**（仅 21 个允许导入） | **缺失 72 个官方驱动（76.6%）**，包括高频的 `Alias`、`SMB`、`FTP`、`SFTP`、`189CloudPC`、`189CloudTV`、`QuarkTV`、`UCTV`、`115 Share`、`123PanShare`、`AliyundriveShare`、`BaiduPhoto`、`GooglePhoto`、`AList V3`、`Cloudreve`、`Emby`、`Thunder` 系列、`Terabox`、`WeiYun`、`WoPan`、`WPS`、`UrlTree`、`Virtual` 等 |
| **在线压缩包读取与解压** | `internal/archive`（zip/rar/7z/tar/iso9660）及 `/api/fs/archive/*` | 本机内核**完全未导入 `internal/archive`**，客户端也未接入 | 本机内核无法在线浏览或解压压缩包 |
| **离线下载工具** | `internal/offline_download` 11 种工具（aria2/qB/Transmission/115/123/PikPak/Thunder/HTTP 等） | 本机内核**未导入 `internal/offline_download`**；客户端 `offline.go:22` 硬编码写死 `"tool": "aria2"` | 本机内核离线下载完全失效；远端站点无法使用 qB/115/PikPak/迅雷等官方工具 |
| **官方 JSON 备份导入** | 支持全部驱动、停用项、用户、元信息、全局设置、分享、局域网地址 | `Restore.tsx` + `restore.go` 仅支持 21 个驱动、跳过停用项、拒绝局域网 `http://` 与自签证书、仅解析 `Crypt` 依赖（遗漏 `Alias`/`Chunk`/`Strm`）、强制覆盖原 `remark` 与 `webdav_policy`、完全跳过用户/元信息/设置/分享 | 真实官方备份导入大面积失败或配置失真 |
| **存储管理范围** | 支持任意已存在存储的增/删/改/启停/批量重载（`load_all`） | 仅允许操作本机站点且带有 `drive-managed-v1`/`drive-restore-v1` 标记的存储；远端站点 `storages` 全部 `403`；编辑强制重填全部凭据且不能改挂载路径/排序/代理策略 | 无法管理远端站点挂载，也无法修改既有挂载的非凭据参数 |
| **驱动授权流程** | 支持 OAuth 跳转/令牌刷新页（OpenList-APIPages）、二维码扫码登录（115/夸克/天翼/阿里/百度等）、Cookie/Token | 仅渲染静态文本输入框和静态文字向导，无交互式 OAuth 授权与二维码扫码引导 | 用户不得不离开客户端去外部寻找获取令牌/Cookie 的工具 |
| **站点设置与系统管理** | 全量分组设置、重置令牌、搜索索引构建与进度、定时任务、WebDAV/S3 服务端开关、Emby/Subsonic 媒体服务 | P1-01 仅开放 17 项基础设置白名单；未暴露搜索索引构建（`/api/admin/index/*`）、存储 `load_all`、离线下载工具配置 | 无法在应用内开启/重建 OpenList 全站搜索索引或配置离线下载器 |
| **内核重启与升级** | 独立进程可随时重启、热升级二进制版本 | `service.go.in:50-56` 单进程只能初始化一次，重启需杀掉整个 App；升级内核必须重新编译发布整个客户端 | 维护成本高，内核更新被客户端发版绑死 |

### 10. 如何确保以后官方新增驱动时，客户端无需逐个手动适配？
通过**四层解耦机制**根治：
1. **内核层零手工清单**：
   - 桌面端直接使用官方预编译 `OpenList` 二进制；升级版本只需更新锁文件版本号与 SHA-256。
   - 移动端从源码联编时直接导入官方聚合入口 `_ "github.com/OpenListTeam/OpenList/v4/drivers"`（以及 `internal/archive`、`internal/offline_download`），**永久禁止**手写单驱动 import 列表。
2. **后端策略层去驱动名硬编码**：
   - 删除 `restorable()` 21 驱动正选白名单；改为从当前运行的 OpenList 内核动态拉取 `/api/admin/driver/list`（含 `common` + `additional` 完整动态 Schema）。
   - 安全护栏仅针对**风险类别**而非具体网盘名：① `Local` 驱动受宿主机沙盒路径守卫约束（禁止备份自动注入任意绝对路径）；② 依赖型驱动（`Crypt`、`Alias`、`Chunk`、`Strm`）按 `remote_path`/`paths` 通用拓扑排序；③ TLS/HTTP 局域网地址采用“默认校验 HTTPS + 显式风险确认放行局域网 HTTP/自签证书”。
3. **前端表单完全动态渲染**：
   - `DriverForm.tsx` 基于 `/api/admin/driver/list` 返回的 `common` 与 `additional` 动态渲染全部字段类型（`string`/`text`/`number`/`bool`/`select`/`password`），未收录中文译名的字段平滑回退原字段名 + 上游 `help` 文案；授权向导未命中定制模板时，自动依据字段名推断（含 `refresh_token`/`client_id` 展示 OAuth 引导，含 `cookie` 展示 Cookie 引导，含 `access_key` 展示密钥引导）并附官方驱动文档链接。
4. **CI 自动化防退化门禁**：
   - 新增「官方驱动全量枚举对比测试」：在 CI 中直接解析官方 `OpenList/drivers/all.go` 全部驱动集合，与客户端实跑内核返回的 `/api/admin/driver/names` 做集合相等断言（零缺失！），再跑覆盖全类型驱动的脱敏合成备份批量导入测试。

---

## 三、明确区分六类失败原因（禁止笼统提示）

现有 `frontend/src/Restore.tsx`（第 90 行）将多种不同原因混为一谈，统统提示为「当前内核不支持此驱动」。重构后前后端必须通过结构化错误码 `reasonCode` 严格区分以下 6 类状态：

| 分类编码 | 含义 | 前端应展示的清晰提示 | 示例场景 |
| --- | --- | --- | --- |
| `driver_not_registered` | 运行中的 OpenList 内核确实未注册该驱动 | 「当前 OpenList 内核版本未包含驱动 `<name>`（可能来自旧版或第三方魔改备份）」 | 备份含已废弃驱动名或未知第三方插件驱动 |
| `platform_sandbox_restricted` | 内核已注册，但当前平台沙盒/安全边界限制直接恢复 | 「驱动 `<name>` 已内置，但出于本机目录沙盒安全隔离，禁止自动导入任意绝对路径，请通过系统目录授权重新配置」 | 官方备份中的 `Local` 挂载（指向原电脑 `D:\Media` 等路径） |
| `auth_required` | 驱动已注册且配置已保存，但缺少有效授权或令牌已过期 | 「驱动已保存，但授权缺失或已失效，请补充 OAuth 令牌 / Cookie / 密码后重试加载」 | 备份中脱敏后的凭据或过期 Cookie |
| `invalid_config` | 参数格式或必填字段不正确（如非法 URL、依赖循环、缺必填项） | 「配置参数校验失败：<具体字段与原因>（如局域网 HTTP 需手动确认、缺少必填项 `remote_path`）」 | `Crypt` 源目录循环、缺少 `bucket`、未确认的自签证书 |
| `client_feature_pending` | 内核已注册，但客户端尚未提供交互式辅助流程（如扫码登录） | 「内核已支持该驱动，但应用内暂未内置扫码/OAuth 自动授权，请按向导手动填入令牌或 Cookie」 | 需要交互式二维码登录的新网盘驱动 |
| `data_safety_risk` | 恢复操作存在明确的数据覆盖或冲突风险 | 「为避免覆盖现有数据已暂停：<具体风险，如挂载路径已存在 / 与 `/本机文件` 冲突 / 源挂载未就绪>」 | 路径重复、覆盖已有挂载、目标为保留目录 |

---

## 四、关于官方备份完整兼容性的核查结论

针对官方 OpenList 后台导出的 JSON 备份（含明文与 CryptoJS AES 加密备份）：
1. **加密备份解密**：`Restore.tsx:60-72` 已按官方 CryptoJS Base64+AES 规则解密并校验 `encrypted === "encrypted"`，可继续保留（并补充向后兼容校验，避免官方后续调整加密格式时报错模糊）。
2. **停用挂载项**：原备份中 `disabled: true` 的挂载不应硬性丢弃，应默认“未勾选但允许用户按需勾选导入（保持停用状态写入）”。
3. **局域网与自签证书挂载**：大量 NAS 用户在 OpenList 中挂载局域网 `http://192.168.x.x` WebDAV / SMB / FTP / SFTP / OpenList；当前 `restore.go:52` 与 `Restore.tsx:98` 一刀切拒绝所有非 HTTPS 与 `tls_insecure_skip_verify`，必须改为**识别局域网地址并给出明确安全提示，允许用户显式勾选确认后导入**，同时严格禁止外网明文凭据无提示导入。
4. **多类型依赖排序**：除 `Crypt`（`remote_path`）外，`Alias`（多行 `paths`）、`Chunk`（`remote_path`）、`Strm`（源路径）均可能依赖其他挂载，必须统一纳入有向无环图（DAG）拓扑排序。
5. **非存储备份段（`users` / `metas` / `settings` / `shares`）**：继续默认跳过以防破坏本机认证与安全配置，但 P1-01 已具备用户/元信息/站点设置接口，后续可提供**显式可选的只读预览与受控导入**（如导入路径元信息 README/隐藏规则，同时始终排除私钥与管理员覆盖）。
