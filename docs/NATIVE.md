# 阶段 4 原生工程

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
- 内嵌内核目前注册 Local、WebDav、Crypt。首次启动空库时创建“本机文件”，仅指向本应用的 OpenList/Files。用于同步的 workspace 与此目录分离。服务与诊断中的“本机存储”可添加 HTTPS WebDAV、替换密码或移除本应用创建的 WebDAV 挂载。
- 浏览器测试在 frontend 运行 `npm test`。设置 DRIVE_REAL_HOST=1、DRIVE_SIDECAR 为已链接的桌面进程绝对路径后，会切换到真实内核测试，使用临时配置与本机占位地址。媒体测试可另指定 DRIVE_FFMPEG、DRIVE_FFPROBE。

## 验证边界

.github/workflows/native.yml 在目标系统编译 Go，检查桌面重启与 Rust 测试，生成移动工程并链接 Rust 库。不会签名、制作安装包或发布。还需真机验证系统权限、后台恢复、长时拖动、硬件解码、Keychain 和 Keystore 的跨重启读取，以及 LiveContainer 容器迁移。
