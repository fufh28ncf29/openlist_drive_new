# OpenList Drive 统一前端

四端共用 React、TypeScript、Tailwind CSS、Motion 和同一组 Go v1 接口。桌面与移动的差异集中在 Tauri v2 启动、生命周期和媒体读取。这里的命令都从 `frontend/` 执行。

## 本地联调

使用 Node 24、Go 1.25 和 npm。安装 FFmpeg 并确保 `ffmpeg` 在 PATH 中，测试中的 WebM 视频和静音 WAV 由它生成。

```sh
npm ci
npm run demo
```

访问 http://127.0.0.1:1430 。示例程序使用临时目录启动真实 Go Sidecar，模拟上游 OpenList。可以试用右键、长按、新建、上传、复制和删除。四个中心分别添加 `/我的照片`、`/旅行影像`、`/音乐收藏`、`/文档资料`。只使用测试数据，结束后临时站点会被移除。示例入口、样本、开发代理均不随正式界面发布。

```sh
npm run build
npx playwright install chromium
npm test
```

`npm run build` 做 TypeScript 检查并生成静态资源。测试会自行占用 1430 端口，先结束 demo。如果已有本机浏览器与 Go 程序，可以设置 `CHROMIUM_PATH` 和 `DRIVE_SIDECAR` 为绝对路径。浏览器测试覆盖 320 至 1920 CSS 像素宽度、键鼠与触控、254 张照片跨页、媒体扫描和播放、诊断下载与文件操作。测试使用浏览器代理，原生 WebView 的协议与解码仍要在目标设备上验证。

## Windows 与 macOS

准备 Tauri v2 对应的系统依赖、宿主 Rust 工具链和 Go，然后运行 `npm run desktop`。该命令生成本地图标，编译带 Rust 目标后缀的 Sidecar 并启动开发窗口。开发服务器固定使用 127.0.0.1:1420。Go 仅监听回环地址，父管道传递启动信息并控制退出。开发配置使用 profile-dev，正式配置使用 profile。

默认启动可连接远端站点的 Go 服务，内嵌 OpenList 为 Stub。真实内核按 [后端说明](../backend/host/README.md) 生成源码树，把 `DRIVE_LINKED_BACKEND` 指向生成目录中的 backend。FFmpeg、FFprobe 和 Rclone 的绝对路径由宿主配置，见[工具说明](../backend/internal/tools/README.md)。

## iOS、LiveContainer 与 Android

共用 `src-tauri/src/host.rs` 的进程内入口。生成移动工程前运行 `npm run icons`。在带目标 SDK 的宿主使用 `npm run tauri ios init` 或 `npm run tauri android init`，按后端说明为目标架构编译 `mobile/cbridge`。iOS 需要 `libdrive.a` 与系统 SQLite，Android 需要 `libdrive.so` 随对应 ABI 安装，Rust 编译时设置 `DRIVE_MOBILE_LIB_DIR` 指向对应库目录。生成工程、移动端密钥存储接线、回环 HTTP/WS 权限和后台恢复仍需原生验证。不要把局域网开发地址加入正式配置。

## 当前范围

- `src/main.tsx` 负责站点、历史、窄屏导航、播放栏与主题。`src/styles.css` 和 `src/layers.css` 定义颜色、间距、断点、弹窗与减少动态效果。
- `src/api.ts` 负责启动、鉴权、事件重连、上传与作业状态。令牌只保存在内存中。`src-tauri/src/media.rs` 只接收文件 ID，带鉴权分段读取音视频。
- `src/FileBrowser.tsx` 负责虚拟列表、可缩放网格、上下文菜单、收藏和批量操作。搜索范围为已索引内容。`src/Media.tsx` 提供图像、实况、音视频、PDF 和文本预览，格式支持取决于平台和已配置工具。
- `src/Center.tsx` 已接入媒体目录、扫描、按日期浏览照片、播放与章节阅读。影院多文件标题目前打开首个文件。高级刮削配置、完整选集、歌词队列、书源管理和相册时间轴定位仍待接入。同步和 NAS 目前只在后端提供能力。
