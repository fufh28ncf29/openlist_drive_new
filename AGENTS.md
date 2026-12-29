# OpenList Drive New 项目要求与 AI 接手指南

适用于本仓库全部目录。这里写长期约束，阶段进度见 [PROGRESS.md](PROGRESS.md)，具体工作见 [待办与验收](docs/ROADMAP.md)，旧版能力见 [Glass 对照表](docs/GLASS_COMPARISON.md)。

## 一、产品与架构

**Windows、macOS、iOS/iPadOS、Android 维护一套产品代码。技术栈固定为 React + TypeScript + Tailwind CSS + Motion + Tauri v2 + Go。前后端分离。**

1. 在 `openlist_drive_new` 最新 `main` 上继续开发。`OpenListDrive-Glass` 用于核对行为与复用成熟实现，旧版的 KMP、四套原生主界面和多份业务数据库不作为本仓库的目标架构。
2. 一套 React 页面、组件、交互状态和 API 类型，一套 Go 业务规则、持久化与接口契约。新增功能默认覆盖四端。允许平台构建配置、权限、生命周期、播放器和系统集成适配不同。
3. 四端均保留独立运行本机 OpenList 的能力，手机无需常开电脑、NAS 或外部服务端。远程站点可并存。内核失败时保留诊断与连接远端的入口，不以移除移动内核解决启动问题。
4. 后台管理、文件、同步、传输、时光相册、视界影院、音乐、阅读和 NAS 都在应用中操作。不得把主界面或管理流程替换为外部浏览器中的 OpenList 网页。

## 二、代码归属

| 层 | 唯一职责与入口 | 边界 |
| --- | --- | --- |
| React + TypeScript | [main.tsx](frontend/src/main.tsx) 组织导航与状态，[api.ts](frontend/src/api.ts) 负责客户端请求，[workspace.tsx](frontend/src/workspace.tsx) 复用分页、表单与任务交互 | 展示、输入、预览、键鼠和触控。前端校验只提供即时反馈，写入和权限由 Go 最终判定 |
| Tailwind CSS + Motion | [样式入口](frontend/src/styles.css)、[图层](frontend/src/layers.css)、[工作区](frontend/src/workspace.css)、[Vite 配置](frontend/vite.config.ts) | 沿用设计变量和现有 CSS，动效遵守减少动态效果偏好。按容器宽度、安全区与输入方式响应，避免按设备型号复制页面 |
| Tauri v2 / Rust | [lib.rs](frontend/src-tauri/src/lib.rs)、[host.rs](frontend/src-tauri/src/host.rs)、[media.rs](frontend/src-tauri/src/media.rs) | 启动、退出、挂起、恢复、系统授权和媒体读取。禁止在 Rust 再做一套网盘、同步或媒体库业务 |
| Go | [runtime](backend/internal/runtime)、[httpapi](backend/internal/transport/httpapi)、[store](backend/internal/store)、[jobs](backend/internal/jobs) | 统一处理身份与凭据、驱动校验、文件索引、任务、同步、媒体和 NAS 协议。第三方 API、数据库及长期调度不分散到四端 |
| 平台适配 | [native](native)、[移动桥](backend/mobile/cbridge)、[打包脚本](packaging) | 用系统 SDK 完成基础设施差异。原生播放器负责解码和系统控制，共享层定义播放语义与进度。生成工程的修改写回生成脚本 |

桌面由 Tauri 拉起 Go `drive-sidecar`，移动端把同一个 Go Runtime 链成 Android `libdrive.so` 或 iOS `libdrive.a`。两种入口共用本机回环 HTTP `/v1` 与 WebSocket 事件。内嵌 OpenList 由 [host/link.py](backend/host/link.py) 链入，沿用固定上游版本。普通未链接 Go 构建的 Stub 仅用于开发。

**判断代码放在哪里**　例如新增「释放空间」时，共享页面展示操作与失败原因，Go 判定本地修改是否已提交，Windows 适配层调用 CFAPI 并上报状态。其他平台根据真实能力决定入口，不复制同步引擎。

## 三、接口、数据与安全

- 改接口时同步维护 [API_SPEC.md](backend/API_SPEC.md)、Go 路由、TS 类型、调用方与契约测试。该文档包含早期设计目标，先用路由和真实请求核对。新增能力要区分未配置、暂不可用、权限不足和执行失败。
- 按现有接口使用游标、版本条件、幂等键、结构化错误和作业事件。重连需重新查询权威状态。请求已受理、远端任务完成、数据已落盘分别呈现。超时的写请求先对账。
- 每个配置一份应用 `drive.db`，站点隔离，目录与四个中心复用文件身份和索引。OpenList 自有 `data.db` 由内核管理。中心可有扩展表，不再各自扫描并持有完整目录库。数据库迁移要有快照、幂等重试、校验和回退。
- Go 仅监听本机随机端口。保留 Host、Origin 和鉴权校验。启动信息走私有通道，WebView 不接收内核管理员口令。原生播放只发限时、可撤销的单文件地址。不得把令牌、备份原文、用户私有路径或签名链接写入日志、截图、仓库和 CI。
- 本地文件访问限已授权根目录。同步先预演，写回、覆盖、删除要有明确策略与用户授权。扫描失败、分页未读完或设备离线均不得推断源文件已删除。禁止根据占位符或缓存状态删除远端原件。
- 后台 JSON 先在本地预览和选择，Go 对每项重新校验。改地址或身份不得把旧凭据发送给新服务。系统安全存储不可用时明确提示会话限制，禁止回退到明文保存。

## 四、产品行为底线

- **文件与相册**　返回原目录保留滚动位置，追加分页顺序稳定。图片先适应窗口，PDF 能直接阅读。移动相册用于查看已有云端照片，不自动上传相机胶卷。保留 HEIC、实况配对、横竖图混排、滑动与月份定位。细节见 [PHOTO_UX.md](docs/PHOTO_UX.md)。
- **个人视频**　优先使用同目录同名 NFO 与海报，不默认联网刮削。缺资料时优先本机探测或截帧，上传伴生文件须独立授权。影视库才允许按用户策略查询外部来源、预览改名并确认写回。
- **媒体与隐私**　优先复用现成解码器、解析器和系统媒体会话。网络歌词、外部 AI 和在线匹配须有明确开关及发送范围，私人内容默认不上传。联网能力失败不清空本地资料。
- **NAS 与离线下载**　保留本机 OpenList、NAS 上的 OpenList/aria2 与 qBittorrent 三种目标。明确标识实际执行端和路径映射，移除任务默认保留数据。
- **复用**　先查本仓库、Glass 及成熟上游，记录上游地址、提交或版本、原路径、许可证、修改点、回退方式。区分直接移植、依赖调用和仅参考行为。不要自行重写 OpenList、FFmpeg 或 mpv。引入二进制时固定来源、摘要和架构，核实分发要求。

## 五、接手与交付

1. 读取本文件、[当前进度](PROGRESS.md)、任务编号及对应比较行。核对最新主线、当前分支与本地未提交修改。先追踪一个用户动作从页面到 Go、存储或系统桥接的完整路径。
2. 只推进本次指定阶段。把复现样例、依赖、数据风险和验收条件写清楚。允许替换重复实现，保留已有可用路径、用户数据和未提交工作。
3. 每次提交说明变更、可复现实验、覆盖平台、未验证项与回退办法。更新任务状态及证据。后续开发须遵循用户本轮授权范围，**仅在用户明确要求打包或发布时生成安装包或发布 Release**。
4. 当前 Android 采用独立应用 ID 的临时签名测试包，版本间不保证覆盖安装。长期签名暂缓。macOS 保持无需付费开发者账号的可用路径，iOS 保留未签名 IPA 和 LiveContainer 验证目标。不要把签名接入作为客户端开发前置条件。

### 常用验证

从仓库根目录按变更范围执行。Go 常规检查与真实内核联调分开，版本和依赖以对应工作流为准。

```sh
(cd backend && go test ./... && go vet ./...)
(cd backend && go test -race ./...)
(cd frontend && npm ci && npm run build)
(cd frontend && npx playwright install chromium && npm test)
python3 -m unittest discover -s packaging
```

浏览器样片测试需要 FFmpeg。真实内核参考 [embedded.yml](.github/workflows/embedded.yml) 和 [链接说明](backend/host/README.md)，跨端参考 [native.yml](.github/workflows/native.yml)、[platforms.yml](.github/workflows/platforms.yml) 与 [原生工程说明](docs/NATIVE.md)。普通测试不触发设备发布。编译、模拟服务、真实内核、打包、实机五类证据分开记录，缺设备时保留待验项。
