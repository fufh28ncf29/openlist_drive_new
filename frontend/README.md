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

桌面默认链接固定版本的 OpenList，需 Python 3.12+ 和 Go 1.27.4。只调试远程站点时可显式设置 `DRIVE_STUB=1`。真实内核初始化空库时创建独立的“本机文件”目录。FFmpeg、FFprobe 和 Rclone 的绝对路径由宿主配置，见[工具说明](../backend/internal/tools/README.md)。

## iOS、LiveContainer 与 Android

四端入口和验证步骤见[原生工程](../docs/NATIVE.md)。移动端复用 `src-tauri/src/host.rs` 的进程内桥接，自动从 `binaries/<Rust target>/` 链接，也可指定 `DRIVE_MOBILE_LIB_DIR`。移动工程由锁定的 Tauri CLI 和仓库中的配置重建。

## 当前范围

- `src/main.tsx` 负责站点、历史、窄屏导航、播放栏与主题。`src/styles.css` 和 `src/layers.css` 定义颜色、间距、断点、弹窗与减少动态效果。
- `src/api.ts` 负责启动、鉴权、事件重连、上传与作业状态。令牌只保存在内存中。`src-tauri/src/media.rs` 只接收文件 ID，带鉴权分段读取音视频。
- `src/FileBrowser.tsx` 负责虚拟列表、可缩放网格、上下文菜单、收藏和批量操作。搜索范围为已索引内容。`src/Media.tsx` 提供图像、实况、音视频、PDF 和文本预览，`src/Video.tsx` 负责播放、续播、跳转超时恢复和倍速。原片使用系统解码。配置含 libx264 的 FFmpeg 后可主动生成兼容副本。
- `src/Center.tsx` 和 `src/LibraryTools.tsx` 负责媒体目录、搜索、月份定位、照片多选、收藏与隐藏。月份按系统时区请求 Go 时间桶，原图和实况复用文件预览。
- `src/Cinema.tsx` 提供按季、集名或 S2E3 筛选已加载剧集、已看标记、手动纠错、命名策略、改名计划预览及刮削。只有影视目录可用整理功能。个人视频仅重读本地资料。自动改名会改变站点文件，默认关闭。
- `src/Music.tsx` 使用 Go 的逻辑队列和会话事件控制播放。从所选位置播放。距队尾 5 首时，按原曲库、搜索条件和分组继续分页，队列页可定位当前曲目、重试失败的续载。队尾被手动改变后停止原查询的续载。可管理歌单、循环和随机播放，联网补词需主动开启。
- `src/Books.tsx` 支持文本阅读位置自动及手动保存、段距与缩进、目录搜索和书签。`src/centers/BookSearch.tsx` 并发搜书并逐源展示结果，用户可先试读再订阅。订阅的目录更新入口位于书内的「目录」。空书架也能打开书源管理。选择文件或粘贴 JSON，先预检后勾选导入。首页测试、检索不要求目录，加入书架需要已添加的图书目录。内联请求整体限制 1 MiB，每批至多 500 个书源。只支持[声明式规则子集](../backend/API_SPEC.md)，请勿导入含凭据的配置。
- `src/Sync.tsx` 提供规则、预演、执行、冲突、跨设备数据及单文件传输。新建 Tauri 配置会启用 `privateWorkspace`，在当前应用配置下创建独立的 workspace 子目录。旧配置保持原样，可按需在 runtime.json 中加入 `"privateWorkspace":true` 后重启。其他本地目录需宿主显式注册 roots 与 rootPaths。
- `src/Nas.tsx` 包含服务地址、备用路由、DSM 验证码、卷与硬盘、容器、Tailscale 节点、qBittorrent 路径映射与离线任务。NAS 登录会话不跨进程重启。OpenList 离线任务仅支持移除，qBittorrent 另有暂停、恢复与校验。页面移除任务不请求删除数据。
- `src/System.tsx` 和 `src/Panels.tsx` 展示工具可用性、根目录索引状态、资源设置、任务明细、运行日志、审计与诊断导出。`src/Mounts.tsx` 在本机站点提供驱动列表和 HTTPS WebDAV 配置。密码由内嵌 OpenList 保存，建议使用独立应用密码。尚未接入通用驱动编辑、旧库迁移或内核热重启。

## 验证范围

浏览器联调默认使用合成媒体和临时 OpenList 上游。测试不会向真实下载站点发送任务，也不会操作真实 NAS。DSM、容器、Tailscale 和远程下载的协议覆盖见后端 runtime 中的 nas_test.go 与 nas_offline_test.go。在线刮削、第三方书源、在线歌词和四端 WebView 仍需真实服务或设备验证。
