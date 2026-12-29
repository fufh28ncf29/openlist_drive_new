# OpenList 官方完整驱动兼容性矩阵

- **核查日期**：2026-12-29
- **官方基准**：`OpenListTeam/OpenList` 提交 `4df9d8dbb9023b534bb9a8763a6da35a6e0e03a9`（与正式版 `v4.2.10` 的 `drivers/all.go` 完全一致）
- **客户端基准**：`fufh28ncf29/openlist_drive_new` 主分支 `844bc6d`（`v0.3.0-device.8`）
- **比对源码证据**：
  - 官方注册全集：`OpenList/drivers/all.go`（**87 个驱动包**，经逐包扫描 `op.RegisterDriver(...)` 精确注册 **94 个官方驱动**）
  - 当前编译注册：`backend/host/service.go.in` 第 19–38 行（仅引入 **20 个驱动包**，注册 **22 个驱动**）
  - 当前导入白名单：`backend/internal/transport/httpapi/restore.go` 第 16–24 行（硬编码 **21 个驱动名**）
  - 当前前端拦截：`frontend/src/Restore.tsx` 第 90、185 行（把所有非白名单驱动统称「当前内核不支持此驱动」）
  - 当前编辑限制：`backend/internal/transport/httpapi/mounts.go` 第 76–79、110–113、164–250 行（仅限本机 `local` 站点且带 `drive-managed-v1`/`drive-restore-v1` 标记的挂载；远端站点全部禁止存储增删改）

## 一、总体兼容率统计

| 指标 | 数量 | 占比 | 说明 |
| --- | ---: | ---: | --- |
| 官方 `drivers/all.go` 驱动包 | 87 | 100.0% | 零 CGO、仅 `local` 含 `os/exec`、仅 4 个包依赖 `rclone` |
| 官方精确注册驱动总数 | 94 | 100.0% | 含多驱动包：`quark_uc`(2)、`quark_uc_tv`(2)、`s3`(2)、`ilanzou`(2)、`thunder`(2)、`thunder_browser`(2)、`thunderx`(2) |
| 当前客户端已编译注册驱动 | 22 | 23.4% | 仅来自 `service.go.in` 手工导入的 20 个包 |
| 当前客户端允许备份导入 / 新增驱动 | 21 | 22.3% | `Local` 已编译但被安全边界禁止导入；其余 72 个驱动全部被阻断 |
| 当前客户端缺失官方驱动 | 72 | 76.6% | 67 个驱动包未编译且不在白名单中，导入真实官方备份时大面积失败 |

> **关于「支持新增」与「支持编辑」列的诚实口径说明**：
> - 标记为「仅本机」表示仅支持在本机内嵌 `local` 站点通过动态表单新增（**不支持远端 OpenList 站点**），且仅提供静态参数输入框与文字指引，**尚无交互式 OAuth 跳转或二维码扫码授权**。
> - 标记为「仅本机（受限）」表示仅支持编辑本应用创建且处于启用状态的挂载（单改缓存时间或全量重填凭据替换；WebDAV 快捷挂载仅能改密码；无法编辑挂载路径/排序/代理策略，且无法编辑原库中非本应用标记的挂载）。

## 二、全量 94 个官方驱动逐项兼容性矩阵

| 官方驱动名称 | 编译注册 | 内核运行时注册 | 允许导入 | 支持新增 | 支持编辑 | 平台限制 | 缺失原因 |
| --- | :---: | :---: | :---: | :---: | :---: | --- | --- |
| `115 Cloud` (`115`) | 是 | 是（仅本机内核） | 是（停用项/自签受限） | 是（仅本机，无交互 OAuth/QR） | 仅本机（受限：仅托管项改缓存或全量重填替换） | 四端纯 Go 无平台限制 | — |
| `115 Open` (`115_open`) | 是 | 是（仅本机内核） | 是（停用项/自签受限） | 是（仅本机，无交互 OAuth/QR） | 仅本机（受限：仅托管项改缓存或全量重填替换） | 四端纯 Go 无平台限制 | — |
| `115 Share` (`115_share`) | 否 | 否（本机未编入；远端视远端版本） | 否 | 否 | 否 | 四端纯 Go 无平台限制；内核特性：只读(NoUpload) | 未在 backend/host/service.go.in 引入，且不在 httpapi/restore.go 白名单中 |
| `123 Open` (`123_open`) | 是 | 是（仅本机内核） | 是（停用项/自签受限） | 是（仅本机，无交互 OAuth/QR） | 仅本机（受限：仅托管项改缓存或全量重填替换） | 四端纯 Go 无平台限制 | — |
| `123Pan` (`123`) | 是 | 是（仅本机内核） | 是（停用项/自签受限） | 是（仅本机，无交互 OAuth/QR） | 仅本机（受限：仅托管项改缓存或全量重填替换） | 四端纯 Go 无平台限制 | — |
| `123PanLink` (`123_link`) | 否 | 否（本机未编入；远端视远端版本） | 否 | 否 | 否 | 四端纯 Go 无平台限制 | 未在 backend/host/service.go.in 引入，且不在 httpapi/restore.go 白名单中 |
| `123PanShare` (`123_share`) | 否 | 否（本机未编入；远端视远端版本） | 否 | 否 | 否 | 四端纯 Go 无平台限制；内核特性：只读(NoUpload) | 未在 backend/host/service.go.in 引入，且不在 httpapi/restore.go 白名单中 |
| `139Yun` (`139`) | 是 | 是（仅本机内核） | 是（停用项/自签受限） | 是（仅本机，无交互 OAuth/QR） | 仅本机（受限：仅托管项改缓存或全量重填替换） | 四端纯 Go 无平台限制 | — |
| `189Cloud` (`189`) | 是 | 是（仅本机内核） | 是（停用项/自签受限） | 是（仅本机，无交互 OAuth/QR） | 仅本机（受限：仅托管项改缓存或全量重填替换） | 四端纯 Go 无平台限制 | — |
| `189CloudPC` (`189pc`) | 否 | 否（本机未编入；远端视远端版本） | 否 | 否 | 否 | 四端纯 Go 无平台限制 | 未在 backend/host/service.go.in 引入，且不在 httpapi/restore.go 白名单中 |
| `189CloudTV` (`189_tv`) | 否 | 否（本机未编入；远端视远端版本） | 否 | 否 | 否 | 四端纯 Go 无平台限制 | 未在 backend/host/service.go.in 引入，且不在 httpapi/restore.go 白名单中 |
| `Alias` (`alias`) | 否 | 否（本机未编入；远端视远端版本） | 否 | 否 | 否 | 四端纯 Go 无平台限制 | 未在 backend/host/service.go.in 引入，且不在 httpapi/restore.go 白名单中 |
| `AliDoc` (`alidoc`) | 否 | 否（本机未编入；远端视远端版本） | 否 | 否 | 否 | 四端纯 Go 无平台限制 | 未在 backend/host/service.go.in 引入，且不在 httpapi/restore.go 白名单中 |
| `AList V3` (`alist_v3`) | 否 | 否（本机未编入；远端视远端版本） | 否 | 否 | 否 | 四端纯 Go 无平台限制 | 未在 backend/host/service.go.in 引入，且不在 httpapi/restore.go 白名单中 |
| `Aliyundrive` (`aliyundrive`) | 是 | 是（仅本机内核） | 是（停用项/自签受限） | 是（仅本机，无交互 OAuth/QR） | 仅本机（受限：仅托管项改缓存或全量重填替换） | 四端纯 Go 无平台限制 | — |
| `AliyundriveOpen` (`aliyundrive_open`) | 是 | 是（仅本机内核） | 是（停用项/自签受限） | 是（仅本机，无交互 OAuth/QR） | 仅本机（受限：仅托管项改缓存或全量重填替换） | 四端纯 Go 无平台限制 | — |
| `AliyundriveShare` (`aliyundrive_share`) | 否 | 否（本机未编入；远端视远端版本） | 否 | 否 | 否 | 四端纯 Go 无平台限制；内核特性：只读(NoUpload) | 未在 backend/host/service.go.in 引入，且不在 httpapi/restore.go 白名单中 |
| `AutoIndex` (`autoindex`) | 否 | 否（本机未编入；远端视远端版本） | 否 | 否 | 否 | 四端纯 Go 无平台限制；内核特性：只读(NoUpload) | 未在 backend/host/service.go.in 引入，且不在 httpapi/restore.go 白名单中 |
| `Azure Blob Storage` (`azure_blob`) | 否 | 否（本机未编入；远端视远端版本） | 否 | 否 | 否 | 四端纯 Go 无平台限制 | 未在 backend/host/service.go.in 引入，且不在 httpapi/restore.go 白名单中 |
| `BaiduNetdisk` (`baidu_netdisk`) | 是 | 是（仅本机内核） | 是（停用项/自签受限） | 是（仅本机，无交互 OAuth/QR） | 仅本机（受限：仅托管项改缓存或全量重填替换） | 四端纯 Go 无平台限制 | — |
| `BaiduPhoto` (`baidu_photo`) | 否 | 否（本机未编入；远端视远端版本） | 否 | 否 | 否 | 四端纯 Go 无平台限制 | 未在 backend/host/service.go.in 引入，且不在 httpapi/restore.go 白名单中 |
| `Bunny Storage` (`bunny_storage`) | 否 | 否（本机未编入；远端视远端版本） | 否 | 否 | 否 | 四端纯 Go 无平台限制 | 未在 backend/host/service.go.in 引入，且不在 httpapi/restore.go 白名单中 |
| `ChaoXingGroupDrive` (`chaoxing`) | 否 | 否（本机未编入；远端视远端版本） | 否 | 否 | 否 | 四端纯 Go 无平台限制；内核特性：OnlyProxy | 未在 backend/host/service.go.in 引入，且不在 httpapi/restore.go 白名单中 |
| `Chunk` (`chunk`) | 否 | 否（本机未编入；远端视远端版本） | 否 | 否 | 否 | 四端纯 Go 无平台限制；内核特性：OnlyProxy | 未在 backend/host/service.go.in 引入，且不在 httpapi/restore.go 白名单中 |
| `cloudflare_imgbed` (`cloudflare_imgbed`) | 否 | 否（本机未编入；远端视远端版本） | 否 | 否 | 否 | 四端纯 Go 无平台限制 | 未在 backend/host/service.go.in 引入，且不在 httpapi/restore.go 白名单中 |
| `Cloudreve` (`cloudreve`) | 否 | 否（本机未编入；远端视远端版本） | 否 | 否 | 否 | 四端纯 Go 无平台限制 | 未在 backend/host/service.go.in 引入，且不在 httpapi/restore.go 白名单中 |
| `Cloudreve V4` (`cloudreve_v4`) | 否 | 否（本机未编入；远端视远端版本） | 否 | 否 | 否 | 四端纯 Go 无平台限制 | 未在 backend/host/service.go.in 引入，且不在 httpapi/restore.go 白名单中 |
| `CNB Releases` (`cnb_releases`) | 否 | 否（本机未编入；远端视远端版本） | 否 | 否 | 否 | 四端纯 Go 无平台限制 | 未在 backend/host/service.go.in 引入，且不在 httpapi/restore.go 白名单中 |
| `Crypt` (`crypt`) | 是 | 是（仅本机内核） | 是（停用项/自签受限） | 是（仅本机，无交互 OAuth/QR） | 仅本机（受限：仅托管项改缓存或全量重填替换） | 依赖 github.com/rclone/rclone（v1.76.1 在当前 iOS 构建已通过 crypt 间接验证，仍需关注后续升级 iOS 兼容）；内核特性：OnlyProxy | 已支持，但仅支持本机托管项且未覆盖 `Alias`/`Chunk`/`Strm` 组合拓扑 |
| `CtFile` (`ctfile`) | 否 | 否（本机未编入；远端视远端版本） | 否 | 否 | 否 | 四端纯 Go 无平台限制 | 未在 backend/host/service.go.in 引入，且不在 httpapi/restore.go 白名单中 |
| `Degoo` (`degoo`) | 否 | 否（本机未编入；远端视远端版本） | 否 | 否 | 否 | 四端纯 Go 无平台限制 | 未在 backend/host/service.go.in 引入，且不在 httpapi/restore.go 白名单中 |
| `Doge` (`s3`) | 是 | 是（仅本机内核） | 是（停用项/自签受限） | 是（仅本机，无交互 OAuth/QR） | 仅本机（受限：仅托管项改缓存或全量重填替换） | 四端纯 Go 无平台限制 | — |
| `Doubao` (`doubao`) | 否 | 否（本机未编入；远端视远端版本） | 否 | 否 | 否 | 四端纯 Go 无平台限制 | 未在 backend/host/service.go.in 引入，且不在 httpapi/restore.go 白名单中 |
| `DoubaoNew` (`doubao_new`) | 否 | 否（本机未编入；远端视远端版本） | 否 | 否 | 否 | 四端纯 Go 无平台限制 | 未在 backend/host/service.go.in 引入，且不在 httpapi/restore.go 白名单中 |
| `DoubaoShare` (`doubao_share`) | 否 | 否（本机未编入；远端视远端版本） | 否 | 否 | 否 | 四端纯 Go 无平台限制；内核特性：只读(NoUpload) | 未在 backend/host/service.go.in 引入，且不在 httpapi/restore.go 白名单中 |
| `Dropbox` (`dropbox`) | 是 | 是（仅本机内核） | 是（停用项/自签受限） | 是（仅本机，无交互 OAuth/QR） | 仅本机（受限：仅托管项改缓存或全量重填替换） | 四端纯 Go 无平台限制 | — |
| `Emby` (`emby`) | 否 | 否（本机未编入；远端视远端版本） | 否 | 否 | 否 | 四端纯 Go 无平台限制；内核特性：只读(NoUpload) | 未在 backend/host/service.go.in 引入，且不在 httpapi/restore.go 白名单中 |
| `FebBox` (`febbox`) | 否 | 否（本机未编入；远端视远端版本） | 否 | 否 | 否 | 四端纯 Go 无平台限制；内核特性：只读(NoUpload) | 未在 backend/host/service.go.in 引入，且不在 httpapi/restore.go 白名单中 |
| `FeijiPan` (`ilanzou`) | 否 | 否（本机未编入；远端视远端版本） | 否 | 否 | 否 | 四端纯 Go 无平台限制 | 未在 backend/host/service.go.in 引入，且不在 httpapi/restore.go 白名单中 |
| `FTP` (`ftp`) | 否 | 否（本机未编入；远端视远端版本） | 否 | 否 | 否 | 四端纯 Go 无平台限制；内核特性：OnlyProxy | 未在 backend/host/service.go.in 引入，且不在 httpapi/restore.go 白名单中 |
| `GitHub API` (`github`) | 否 | 否（本机未编入；远端视远端版本） | 否 | 否 | 否 | 四端纯 Go 无平台限制 | 未在 backend/host/service.go.in 引入，且不在 httpapi/restore.go 白名单中 |
| `GitHub Releases` (`github_releases`) | 否 | 否（本机未编入；远端视远端版本） | 否 | 否 | 否 | 四端纯 Go 无平台限制；内核特性：只读(NoUpload) | 未在 backend/host/service.go.in 引入，且不在 httpapi/restore.go 白名单中 |
| `GoogleDrive` (`google_drive`) | 是 | 是（仅本机内核） | 是（停用项/自签受限） | 是（仅本机，无交互 OAuth/QR） | 仅本机（受限：仅托管项改缓存或全量重填替换） | 四端纯 Go 无平台限制；内核特性：OnlyProxy | — |
| `GooglePhoto` (`google_photo`) | 否 | 否（本机未编入；远端视远端版本） | 否 | 否 | 否 | 四端纯 Go 无平台限制；内核特性：OnlyProxy/NoUpload | 未在 backend/host/service.go.in 引入，且不在 httpapi/restore.go 白名单中 |
| `GuangYaPan` (`guangyapan`) | 否 | 否（本机未编入；远端视远端版本） | 否 | 否 | 否 | 四端纯 Go 无平台限制 | 未在 backend/host/service.go.in 引入，且不在 httpapi/restore.go 白名单中 |
| `HalalCloud` (`halalcloud`) | 否 | 否（本机未编入；远端视远端版本） | 否 | 否 | 否 | 依赖 github.com/rclone/rclone（v1.76.1 在当前 iOS 构建已通过 crypt 间接验证，仍需关注后续升级 iOS 兼容）；内核特性：OnlyProxy | 未在 backend/host/service.go.in 引入，且不在 httpapi/restore.go 白名单中 |
| `HalalCloudOpen` (`halalcloud_open`) | 否 | 否（本机未编入；远端视远端版本） | 否 | 否 | 否 | 依赖 github.com/rclone/rclone（v1.76.1 在当前 iOS 构建已通过 crypt 间接验证，仍需关注后续升级 iOS 兼容） | 未在 backend/host/service.go.in 引入，且不在 httpapi/restore.go 白名单中 |
| `ILanZou` (`ilanzou`) | 否 | 否（本机未编入；远端视远端版本） | 否 | 否 | 否 | 四端纯 Go 无平台限制 | 未在 backend/host/service.go.in 引入，且不在 httpapi/restore.go 白名单中 |
| `IPFS API` (`ipfs_api`) | 否 | 否（本机未编入；远端视远端版本） | 否 | 否 | 否 | 四端纯 Go 无平台限制 | 未在 backend/host/service.go.in 引入，且不在 httpapi/restore.go 白名单中 |
| `KodBox` (`kodbox`) | 否 | 否（本机未编入；远端视远端版本） | 否 | 否 | 否 | 四端纯 Go 无平台限制 | 未在 backend/host/service.go.in 引入，且不在 httpapi/restore.go 白名单中 |
| `Lanzou` (`lanzou`) | 否 | 否（本机未编入；远端视远端版本） | 否 | 否 | 否 | 四端纯 Go 无平台限制 | 未在 backend/host/service.go.in 引入，且不在 httpapi/restore.go 白名单中 |
| `LenovoNasShare` (`lenovonas_share`) | 否 | 否（本机未编入；远端视远端版本） | 否 | 否 | 否 | 四端纯 Go 无平台限制；内核特性：只读(NoUpload) | 未在 backend/host/service.go.in 引入，且不在 httpapi/restore.go 白名单中 |
| `Local` (`local`) | 是 | 是（仅本机内核） | 否 | 否 | 否 | 沙盒路径隔离（仅限宿主授权或应用私有目录；含 macOS/Linux/Windows 条件编译及 os/exec 缩略图）；内核特性：OnlyProxy | 已编译但被 httpapi/restore.go 禁止导入/新增（安全沙盒边界：仅保留客户端托管的 /本机文件） |
| `MediaFire` (`mediafire`) | 否 | 否（本机未编入；远端视远端版本） | 否 | 否 | 否 | 四端纯 Go 无平台限制 | 未在 backend/host/service.go.in 引入，且不在 httpapi/restore.go 白名单中 |
| `MediaTrack` (`mediatrack`) | 否 | 否（本机未编入；远端视远端版本） | 否 | 否 | 否 | 四端纯 Go 无平台限制 | 未在 backend/host/service.go.in 引入，且不在 httpapi/restore.go 白名单中 |
| `Mega_nz` (`mega`) | 否 | 否（本机未编入；远端视远端版本） | 否 | 否 | 否 | 依赖 github.com/rclone/rclone（v1.76.1 在当前 iOS 构建已通过 crypt 间接验证，仍需关注后续升级 iOS 兼容）；内核特性：OnlyProxy | 未在 backend/host/service.go.in 引入，且不在 httpapi/restore.go 白名单中 |
| `Misskey` (`misskey`) | 否 | 否（本机未编入；远端视远端版本） | 否 | 否 | 否 | 四端纯 Go 无平台限制 | 未在 backend/host/service.go.in 引入，且不在 httpapi/restore.go 白名单中 |
| `MoPan` (`mopan`) | 否 | 否（本机未编入；远端视远端版本） | 否 | 否 | 否 | 四端纯 Go 无平台限制 | 未在 backend/host/service.go.in 引入，且不在 httpapi/restore.go 白名单中 |
| `NeteaseMusic` (`netease_music`) | 否 | 否（本机未编入；远端视远端版本） | 否 | 否 | 否 | 四端纯 Go 无平台限制 | 未在 backend/host/service.go.in 引入，且不在 httpapi/restore.go 白名单中 |
| `Onedrive` (`onedrive`) | 是 | 是（仅本机内核） | 是（停用项/自签受限） | 是（仅本机，无交互 OAuth/QR） | 仅本机（受限：仅托管项改缓存或全量重填替换） | 四端纯 Go 无平台限制 | — |
| `Onedrive Sharelink` (`onedrive_sharelink`) | 否 | 否（本机未编入；远端视远端版本） | 否 | 否 | 否 | 四端纯 Go 无平台限制 | 未在 backend/host/service.go.in 引入，且不在 httpapi/restore.go 白名单中 |
| `OnedriveAPP` (`onedrive_app`) | 否 | 否（本机未编入；远端视远端版本） | 否 | 否 | 否 | 四端纯 Go 无平台限制 | 未在 backend/host/service.go.in 引入，且不在 httpapi/restore.go 白名单中 |
| `OpenList` (`openlist`) | 是 | 是（仅本机内核） | 是（HTTPS/自签/停用项受限） | 是（仅本机，无交互 OAuth/QR） | 仅本机（受限：仅托管项改缓存或全量重填替换） | 四端纯 Go 无平台限制 | 已支持，但 `restore.go:52` 与 `Restore.tsx:98` 拒绝局域网 `http://` 与自签证书 |
| `OpenListShare` (`openlist_share`) | 否 | 否（本机未编入；远端视远端版本） | 否 | 否 | 否 | 四端纯 Go 无平台限制；内核特性：只读(NoUpload) | 未在 backend/host/service.go.in 引入，且不在 httpapi/restore.go 白名单中 |
| `PikPak` (`pikpak`) | 是 | 是（仅本机内核） | 是（停用项/自签受限） | 是（仅本机，无交互 OAuth/QR） | 仅本机（受限：仅托管项改缓存或全量重填替换） | 四端纯 Go 无平台限制 | — |
| `PikPakShare` (`pikpak_share`) | 否 | 否（本机未编入；远端视远端版本） | 否 | 否 | 否 | 四端纯 Go 无平台限制；内核特性：只读(NoUpload) | 未在 backend/host/service.go.in 引入，且不在 httpapi/restore.go 白名单中 |
| `ProtonDrive` (`proton_drive`) | 否 | 否（本机未编入；远端视远端版本） | 否 | 否 | 否 | 四端纯 Go 无平台限制；内核特性：OnlyProxy | 未在 backend/host/service.go.in 引入，且不在 httpapi/restore.go 白名单中 |
| `Quark` (`quark_uc`) | 是 | 是（仅本机内核） | 是（停用项/自签受限） | 是（仅本机，无交互 OAuth/QR） | 仅本机（受限：仅托管项改缓存或全量重填替换） | 四端纯 Go 无平台限制；内核特性：OnlyProxy | — |
| `QuarkOpen` (`quark_open`) | 是 | 是（仅本机内核） | 是（停用项/自签受限） | 是（仅本机，无交互 OAuth/QR） | 仅本机（受限：仅托管项改缓存或全量重填替换） | 四端纯 Go 无平台限制；内核特性：OnlyProxy | — |
| `QuarkTV` (`quark_uc_tv`) | 否 | 否（本机未编入；远端视远端版本） | 否 | 否 | 否 | 四端纯 Go 无平台限制；内核特性：只读(NoUpload) | 未在 backend/host/service.go.in 引入，且不在 httpapi/restore.go 白名单中 |
| `S3` (`s3`) | 是 | 是（仅本机内核） | 是（停用项/自签受限） | 是（仅本机，无交互 OAuth/QR） | 仅本机（受限：仅托管项改缓存或全量重填替换） | 四端纯 Go 无平台限制 | — |
| `Seafile` (`seafile`) | 否 | 否（本机未编入；远端视远端版本） | 否 | 否 | 否 | 四端纯 Go 无平台限制 | 未在 backend/host/service.go.in 引入，且不在 httpapi/restore.go 白名单中 |
| `SFTP` (`sftp`) | 否 | 否（本机未编入；远端视远端版本） | 否 | 否 | 否 | 四端纯 Go 无平台限制；内核特性：OnlyProxy | 未在 backend/host/service.go.in 引入，且不在 httpapi/restore.go 白名单中 |
| `SMB` (`smb`) | 否 | 否（本机未编入；远端视远端版本） | 否 | 否 | 否 | 四端纯 Go 无平台限制；内核特性：OnlyProxy | 未在 backend/host/service.go.in 引入，且不在 httpapi/restore.go 白名单中 |
| `Strm` (`strm`) | 否 | 否（本机未编入；远端视远端版本） | 否 | 否 | 否 | 四端纯 Go 无平台限制；内核特性：OnlyProxy/NoUpload | 未在 backend/host/service.go.in 引入，且不在 httpapi/restore.go 白名单中 |
| `Teambition` (`teambition`) | 否 | 否（本机未编入；远端视远端版本） | 否 | 否 | 否 | 四端纯 Go 无平台限制 | 未在 backend/host/service.go.in 引入，且不在 httpapi/restore.go 白名单中 |
| `Teldrive` (`teldrive`) | 否 | 否（本机未编入；远端视远端版本） | 否 | 否 | 否 | 四端纯 Go 无平台限制 | 未在 backend/host/service.go.in 引入，且不在 httpapi/restore.go 白名单中 |
| `Terabox` (`terabox`) | 否 | 否（本机未编入；远端视远端版本） | 否 | 否 | 否 | 四端纯 Go 无平台限制 | 未在 backend/host/service.go.in 引入，且不在 httpapi/restore.go 白名单中 |
| `Thunder` (`thunder`) | 否 | 否（本机未编入；远端视远端版本） | 否 | 否 | 否 | 四端纯 Go 无平台限制 | 未在 backend/host/service.go.in 引入，且不在 httpapi/restore.go 白名单中 |
| `ThunderBrowser` (`thunder_browser`) | 否 | 否（本机未编入；远端视远端版本） | 否 | 否 | 否 | 四端纯 Go 无平台限制 | 未在 backend/host/service.go.in 引入，且不在 httpapi/restore.go 白名单中 |
| `ThunderBrowserExpert` (`thunder_browser`) | 否 | 否（本机未编入；远端视远端版本） | 否 | 否 | 否 | 四端纯 Go 无平台限制 | 未在 backend/host/service.go.in 引入，且不在 httpapi/restore.go 白名单中 |
| `ThunderExpert` (`thunder`) | 否 | 否（本机未编入；远端视远端版本） | 否 | 否 | 否 | 四端纯 Go 无平台限制 | 未在 backend/host/service.go.in 引入，且不在 httpapi/restore.go 白名单中 |
| `ThunderX` (`thunderx`) | 否 | 否（本机未编入；远端视远端版本） | 否 | 否 | 否 | 四端纯 Go 无平台限制 | 未在 backend/host/service.go.in 引入，且不在 httpapi/restore.go 白名单中 |
| `ThunderXExpert` (`thunderx`) | 否 | 否（本机未编入；远端视远端版本） | 否 | 否 | 否 | 四端纯 Go 无平台限制 | 未在 backend/host/service.go.in 引入，且不在 httpapi/restore.go 白名单中 |
| `UC` (`quark_uc`) | 是 | 是（仅本机内核） | 是（停用项/自签受限） | 是（仅本机，无交互 OAuth/QR） | 仅本机（受限：仅托管项改缓存或全量重填替换） | 四端纯 Go 无平台限制；内核特性：OnlyProxy | — |
| `UCTV` (`quark_uc_tv`) | 否 | 否（本机未编入；远端视远端版本） | 否 | 否 | 否 | 四端纯 Go 无平台限制；内核特性：只读(NoUpload) | 未在 backend/host/service.go.in 引入，且不在 httpapi/restore.go 白名单中 |
| `UrlTree` (`url_tree`) | 否 | 否（本机未编入；远端视远端版本） | 否 | 否 | 否 | 四端纯 Go 无平台限制 | 未在 backend/host/service.go.in 引入，且不在 httpapi/restore.go 白名单中 |
| `USS` (`uss`) | 否 | 否（本机未编入；远端视远端版本） | 否 | 否 | 否 | 四端纯 Go 无平台限制 | 未在 backend/host/service.go.in 引入，且不在 httpapi/restore.go 白名单中 |
| `Virtual` (`virtual`) | 否 | 否（本机未编入；远端视远端版本） | 否 | 否 | 否 | 四端纯 Go 无平台限制；内核特性：OnlyProxy | 未在 backend/host/service.go.in 引入，且不在 httpapi/restore.go 白名单中 |
| `WebDav` (`webdav`) | 是 | 是（仅本机内核） | 是（HTTPS/自签/停用项受限） | 是（仅本机，快捷+表单） | 仅本机（受限：快捷仅改密，导入项全量替换/改缓存） | 四端纯 Go 无平台限制 | 已支持，但 `restore.go:52` 与 `Restore.tsx:98` 拒绝局域网 `http://` 与自签证书 |
| `WeiYun` (`weiyun`) | 否 | 否（本机未编入；远端视远端版本） | 否 | 否 | 否 | 四端纯 Go 无平台限制；内核特性：OnlyProxy | 未在 backend/host/service.go.in 引入，且不在 httpapi/restore.go 白名单中 |
| `WoPan` (`wopan`) | 否 | 否（本机未编入；远端视远端版本） | 否 | 否 | 否 | 四端纯 Go 无平台限制 | 未在 backend/host/service.go.in 引入，且不在 httpapi/restore.go 白名单中 |
| `WPS` (`wps`) | 否 | 否（本机未编入；远端视远端版本） | 否 | 否 | 否 | 四端纯 Go 无平台限制 | 未在 backend/host/service.go.in 引入，且不在 httpapi/restore.go 白名单中 |
| `YandexDisk` (`yandex_disk`) | 否 | 否（本机未编入；远端视远端版本） | 否 | 否 | 否 | 四端纯 Go 无平台限制 | 未在 backend/host/service.go.in 引入，且不在 httpapi/restore.go 白名单中 |

## 三、全量驱动防退化自动化测试设计（CI 强制门禁）

为杜绝今后再次出现“驱动大面积缺失但测试全绿”的事故，重构阶段必须落地以下两项自动化门禁测试：

1. **官方驱动全量枚举对比测试（`TestDriverRegistryParity`）**：
   - 在真实内核联调工作流（`.github/workflows/embedded.yml`）中直接读取锁定版本 `OpenList/drivers/all.go`，解析或通过独立 Go 子程序输出官方内核 `op.GetDriverNames()` 精确集合（94 项）。
   - 启动客户端实际构建出的本机内核（桌面官方二进制 / 移动端全量联编内核），请求 `GET /v1/sites/local/drivers`，断言：
     - 客户端返回的驱动名称集合与官方 `op.GetDriverNames()` **100% 完全一致（差集为空）**；
     - 除明确受沙盒保护的 `Local` 外，其余全部 93 个驱动的 `supported` 与 `restorable` 均由内核动态表单真实决定，不允许出现任何未解释的白名单拦截；
     - 检查 `GET /api/public/archive_extensions` 与 `GET /api/public/offline_download_tools` 非空，防止再次漏导入 `internal/archive` 与 `internal/offline_download`。
2. **脱敏合成全类型官方备份批量导入回归（`TestOfficialBackupFullMatrix`）**：
   - 构造纯合成、无真实凭据的官方 OpenList JSON 备份（含明文与 CryptoJS AES 加密两份），至少覆盖：
     - 常见公有云盘与不同版本变体（`Quark`、`QuarkTV`、`115 Cloud`、`115 Open`、`115 Share`、`123Pan`、`123 Open`、`123PanShare`、`189Cloud`、`189CloudPC`、`189CloudTV`、`AliyundriveOpen`、`AliyundriveShare`、`BaiduNetdisk`、`BaiduPhoto`、`GoogleDrive`、`GooglePhoto`、`Onedrive`、`PikPak`）；
     - 协议与虚拟聚合驱动（`WebDav` 含局域网 HTTP 风险确认、`SMB`、`FTP`、`SFTP`、`S3`、`AList V3`、`OpenList`、`Alias`、`Virtual`、`UrlTree`、`Chunk`、`Strm`）；
     - 复杂依赖链（`WebDav → Crypt`、`多挂载 → Alias`、`循环依赖`、`缺失源挂载`）；
     - 边界与错误原因区分验证（`Local` → `platform_sandbox_restricted`；未知驱动 `NonExistentV9` → `driver_not_registered`；停用项 `disabled: true` → 默认未选但可导入；路径重复 → `data_safety_risk`；缺必填项 → `invalid_config`）。
   - 严禁将任何真实网盘 Cookie、Refresh Token、密码或真实用户备份上传到仓库或 CI 日志。
