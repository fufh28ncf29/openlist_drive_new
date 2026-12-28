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
- `src/Center.tsx` 和 `src/LibraryTools.tsx` 负责媒体目录、搜索、月份定位、照片多选、收藏与隐藏。月份按系统时区请求 Go 时间桶，原图和实况复用文件预览。
- `src/Cinema.tsx` 提供选集、已看标记、手动纠错、命名策略、改名计划预览及刮削。只有影视目录可用整理功能。个人视频仅重读本地资料。自动改名会改变站点文件，默认关闭。
- `src/Music.tsx` 使用 Go 的逻辑队列和会话事件控制播放。点曲目从当前已加载列表的所选位置开始。可管理歌单、循环和随机播放，优先查询本地歌词，选择 LRCLIB 才联网。
- `src/Books.tsx` 使用章节与段落位置手动保存进度，可创建备注书签。书源面板支持手选 JSON 文件、测试、检索与订阅。内联请求整体限制 1 MiB，只支持后端声明式规则子集。不要导入含凭据的配置。
- `src/Sync.tsx` 提供规则、预演、执行、冲突、跨设备数据及单文件传输。新建 Tauri 配置会启用 `privateWorkspace`，在当前应用配置下创建独立的 workspace 子目录。旧配置保持原样，可按需在 runtime.json 中加入 `"privateWorkspace":true` 后重启。其他本地目录需宿主显式注册 roots 与 rootPaths。
- `src/Nas.tsx` 包含服务地址、备用路由、DSM 验证码、卷与硬盘、容器、Tailscale 节点、qBittorrent 路径映射与离线任务。NAS 登录会话不跨进程重启。OpenList 离线任务仅支持移除，qBittorrent 另有暂停、恢复与校验。页面移除任务不请求删除数据。
- `src/System.tsx` 和 `src/Panels.tsx` 展示工具可用性、根目录索引状态、资源设置、任务明细、运行日志、审计与诊断导出。受限于现有 Go 路由，尚未接入驱动与存储增删、旧库迁移或内核重启。

## 验证范围

浏览器联调默认使用合成媒体和临时 OpenList 上游。测试不会向真实下载站点发送任务，也不会操作真实 NAS。DSM、容器、Tailscale 和远程下载的协议覆盖见后端 runtime 中的 nas_test.go 与 nas_offline_test.go。在线刮削、第三方书源、在线歌词和四端 WebView 仍需真实服务或设备验证。
