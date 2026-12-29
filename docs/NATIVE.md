# 原生工程与实机测试

Windows、macOS、iOS 和 Android 共用 frontend 的 React 页面与 backend 的 Go 接口。桌面由父进程持有 Sidecar 输入管道，移动端在进程内调用同一服务。原生工程只做启动、生命周期、密钥和媒体桥接。

## 准备

以下命令从仓库根目录执行。需要 Python 3.12+、Go 1.27.4、Node 24 和 Rust 稳定版。先在 frontend 运行 `npm ci` 和 `npm run icons`。OpenList 和 OpenList-Mobile 只在构建阶段下载。脚本在临时目录解包前比对 SHA-256。也可在 prepare.py 命令后附加 `--sources pinned-core pinned-lib`，指定两个固定提交的干净检出目录，版本见 backend/host/link.py。链接失败会停止。

| 宿主 | 准备命令 | 底层产物 |
| --- | --- | --- |
| Windows / macOS | `python native/prepare.py desktop` | 带 Rust 目标后缀的 drive-sidecar |
| Android ARM64 | `python native/prepare.py android`，再运行 `python native/mobile.py android` | aarch64-linux-android/libdrive.so |
| iPhone / iPad ARM64 | `python native/prepare.py ios`，再运行 `python native/mobile.py ios` | aarch64-apple-ios/libdrive.a |

二进制位于 frontend/src-tauri/binaries。安卓需要 ANDROID_HOME、NDK_HOME、JDK、API 26 以上设备，开发工具链用 Android NDK r28 或更高版本。iOS 需要 macOS、Xcode、XcodeGen、CocoaPods 和 iOS 15 以上设备。先用 `rustup target add` 安装对应目标。移动工程按锁定的 CLI 版本首次生成在 frontend/src-tauri/gen。重新运行 mobile.py 会更新受管配置和安卓库。移动端目前仅配置 ARM64 真机目标。

- 桌面可用 `python native/smoke.py` 检查父管道、内核鉴权、目录及重启。`npm run desktop` 在 frontend 内执行，显式设置 DRIVE_STUB=1 才会以远端调试模式启动。
- Android 的应用网络策略仅为回环和 Tauri 内部域名放行明文连接。AndroidVault 在 Activity 的 super.onCreate 之前安装，JNI 和 gomobile 两种宿主共用同一密钥实现。Activity 重建沿用同一进程中的提供者。开发设备连接固定的本地调试服务器时可用 `adb reverse tcp:1420 tcp:1420`。
- iOS 使用系统 SQLite，通过 sqlite_omit_load_extension 排除 Apple 系统库未导出的动态扩展函数，加载前检查目录及原有配置路径，保留 LiveContainer 的启动守卫。Keychain 或 Android Keystore 无法使用时，远端 OpenList 登录会话只保存在内存中。WebDAV 挂载凭据由内嵌 OpenList 独立保存。
- 首次启动空库时创建“本机文件”，仅指向应用私有的 OpenList/Files。用于同步的 workspace 与此目录分离。驱动注册清单见 backend/host/service.go.in。
- 浏览器测试在 frontend 运行 `npm test`。设置 DRIVE_REAL_HOST=1、DRIVE_SIDECAR 为已链接的桌面进程绝对路径后，会切换到真实内核测试，使用临时配置与本机占位地址。媒体测试可另指定 DRIVE_FFMPEG、DRIVE_FFPROBE。

## OpenList 后台管理

以下功能在 v0.3.0-device.1 之后加入源码。桌面侧栏选择「OpenList 后台管理」，手机从「管理」进入。也可从本机站点的「服务与诊断 → 本机存储」进入。同一页面始终管理设备内嵌的 OpenList，不写入正在浏览的远端站点。未启动本机内核时入口不可用。

1. 选择「导入备份」，打开官方「备份与恢复」导出的 JSON。若导出时启用加密，输入当时设置的密码。仅在应用内读取文件，原文件和备份密码不会发给 Go 服务。
2. 预览并勾选可信挂载。检查驱动与路径。默认跳过 Local、已停用项、不支持的驱动和重名路径。WebDAV 与 OpenList 驱动要求 HTTPS。Crypt 依赖源目录，务必同时选中源挂载或确保它已存在。
3. 确认后逐项创建，再加载 Crypt。驱动可能直接连接其配置的服务，凭据会保存到本机 OpenList。检查结果并打开目录验证授权。单项出错不会撤销其他成功项，重试时已写入的路径会跳过。加载失败但配置已保存时，已启用且有驱动表单的挂载可选择「重新配置」，完整重填参数，路径和驱动保持不变。单改缓存时保留凭据。完整替换失败时会读回核验回退结果，提示无法确认时请先检查挂载。
4. 无备份时选择「添加存储」。表单来自内核驱动定义，凭据由用户填写。此入口不包含第三方扫码或 OAuth 授权向导。

文件上限 16 MiB、1000 个挂载，单项 addition 上限 512 KiB。此功能只迁移存储，不迁移服务器账户、全局设置、元信息、分享、代理地址或旧版应用数据库，也不开放管理员令牌或原版网页后台。

## New 资料与 Glass 迁移

在「服务与诊断 → 资料备份与恢复」导出或预览。New 加密文件在本机 Go 服务解密。若含挂载，用「本机存储 → 导入备份」单独恢复，预览不返回密码。站点需先登录，Glass 旧库需先离线转换。见 [操作与回退](P0_RECOVERY.md)。

## 原生播放

在视频预览工具栏点击「原生播放」，从当前进度打开原片。关闭预览或结束串流会撤销播放地址。新源码由 mpv、Media3、AVPlayer 回传进度，Go 检查会话与文件版本再保存。移动端续播偏差待实测。单次串流最长六小时。播放器只接收本机单文件地址，不接收站点登录令牌。

- Windows 和 macOS 实机包附带 mpv、FFmpeg 和 ffprobe，版本与 SHA-256 见 packaging/media-lock.json。兼容转换的输入和输出各限 2 GiB，直接播放原片不受此限制。
- Android 使用 Media3，iOS 使用 AVPlayer。手机支持的封装与解码取决于平台和硬件。
- 通过 release.yml 发布的各平台附件按构建完成顺序上传至同一预发布版本。临时签名 APK 使用单独的应用 ID 和私有数据目录，不会自动读取旧安装的数据。

## 实机测试包

在 [Device builds](https://github.com/fufh28ncf29/openlist_drive_new/actions/workflows/device.yml) 选择 Run workflow，选择 main 和目标平台。默认 all。只有勾选 `export` 才会生成安装包。普通推送只运行相应的验证任务。每个平台的 Actions 附件保留 14 天，包含安装文件、`SOURCE.txt` 和 `SHA256SUMS.txt`，不发 Release。

| 平台 | 测试产物 | 安装前提 |
| --- | --- | --- |
| Windows x64 | NSIS 安装程序 EXE | 无发行签名，程序依赖 WebView2 |
| macOS 通用版或 Apple Silicon | DMG | 应用与 Sidecar 使用本地临时签名，未经公证，系统可能阻止首次打开 |
| Android ARM64 | 已签名 APK | 需要配置下述密钥或明确允许一次性签名 |
| iOS / iPadOS ARM64 | 未签名 IPA | 需通过兼容的侧载或容器工具完成签名与安装，未验证 LiveContainer 运行 |

Android 持续覆盖安装须保持应用 ID 和签名一致。仓库 Actions Secrets 使用 `ANDROID_KEYSTORE_BASE64`、`ANDROID_KEYSTORE_PASSWORD`、`ANDROID_KEY_ALIAS`，私钥密码不同时另配 `ANDROID_KEY_PASSWORD`。版本号取 1000000 加工作流运行编号，更新时重新发起运行。Gradle 不接收签名密码。签名步骤临时还原密钥，附件仅上传安装文件及校验信息。

没有长期签名时默认拒绝输出 APK。仅在所有签名配置均为空且明确勾选 `temporary_android_key` 时生成一次性密钥，文件名带 temporary。该密钥不保留，后续版本不能覆盖安装，卸载可能丢失本地数据。部分配置缺失会直接报错。

## 验证边界

- `native.yml` 检查真实内核、桌面进程重启与 Rust 测试，并用 `native/check_desktop.py` 在临时配置启动正式版 WebView。仅当“本机文件”实际渲染并回传标记后通过。移动端检查 Go、Rust 和对应系统依赖。
- `device.yml` 在移动端用生产前端资源编译。Android 检查 Kotlin、Java 和 ARM64 原生库合并。iOS 检查 Xcode 工程并链接应用入口。本地生成工程后，在已设置相同环境变量的情况下运行 `python packaging/mobile_check.py android` 或 `python packaging/mobile_check.py ios`。iOS 重新生成工程后需要重新执行该步骤以补齐链接参数。
- 导出时额外检查 Windows 安装程序解压后的应用启动、macOS 已签名应用启动、磁盘映像完整性、Android 签名、16 KiB 内存页和 ZIP 对齐、iOS 包标识与回环访问配置。执行 `python -m unittest discover -s packaging` 可独立检查导出约束。
- 真机验收先检查冷启动能否看到“本机文件”，再验证前后台切换、结束后重启、凭据读取、真实 WebDAV、长视频连续拖动、硬件解码和 LiveContainer 容器迁移。不要将编译通过视为真机已通过。
