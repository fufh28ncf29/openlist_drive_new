# OpenList Drive New · 项目交接

2027-01-02 · [项目要求](AGENTS.md) · [四大中心 UI 对比与重构](docs/CENTERS_UI_AUDIT.md) · [成熟项目吸纳清单](docs/MATURE_COMPONENTS_SCAN.md) · [专项审计](docs/ARCHITECTURE_AUDIT.md) · [重构计划](docs/REFACTOR_PLAN.md) · [P0 到 P2 待办与验收](docs/ROADMAP.md) · [Glass 功能对照](docs/GLASS_COMPARISON.md) · [备份、恢复与故障处理](docs/P0_RECOVERY.md)

## 2027-01-02 · 阅读中心续作（P1-08）

[PR #18](https://github.com/fufh28ncf29/openlist_drive_new/pull/18) 共用 React 和 Go 实现，未合并、未发版。以下新增内容取代首轮对应描述。

- 搜书可选择启用的源，并发上限 4，逐源显示结果，按书名与作者分组。可停止、重试，换源比较首章、目录数量和末章后再入架。试读通过已保存的搜索结果标识取文，不接受客户端传入任意网址。
- 书架增加在读、追更、列表和封面视图。展示上次读到的章节和最近一次获取的末章。在线书目录可手动检查更新，目录缺旧章时保留原目录。文本阅读支持目录搜索和倒序、行距与首行缩进，翻页与滚动保存进度。
- 参照 Legado-iOS 样例增加 class、id、tag 链式选择，索引与倒序范围、ownText 和正文标题清理。解析依赖见[复用清单](docs/THIRD_PARTY_COMPONENTS.md)。未移植 Swift 阅读器，尚无 JS、XPath、登录、已入架跨源迁移、批量自动追更或整书离线缓存。
- [0bdcf56 前端联调](https://github.com/fufh28ncf29/openlist_drive_new/actions/runs/53199728089) 通过官方主机 3 项和隔离浏览器 40 项，含模拟多源试读、目录跳转与恢复。后续 HTML 选择器改动用 TestLegadoSelectorsAndChapterTitle 覆盖。尚未验证真实外部书站或 iOS 实机。回退按提交逆序撤销，先停用依赖新增规则的书源，无需迁移数据库。

## 2027-01-02 · 四中心开发分支

基于 `main b7720b7`。[四中心对照](docs/CENTERS_PARITY.md) · [复用清单](docs/THIRD_PARTY_COMPONENTS.md) · [任务状态](docs/ROADMAP.md)。本次未打包，device.18 不含本次改动。

- 阅读（P1-08）支持空书架打开书源管理、文件或粘贴、本机预检、重复提示和勾选导入。新增 GJSON 基础路径及 Go 正则清理。参考 Legado-iOS 规则语义，未引入 Swift 运行时。旧版停用的书源不会自动启用，需要用原 JSON 重新检查。脚本、XPath、登录头及复杂 JSONPath 暂不支持。
- 音乐（P1-07）从曲库或分组续载后续页，队列可定位当前项和重试。影院（P1-06）精选优先继续观看，选集支持按季、集名和季集编号过滤。相册可按日期批选已加载项，保存时间粒度，滚动期间推迟冷缩略图请求。
- 后端 [7790059](https://github.com/fufh28ncf29/openlist_drive_new/commit/7790059797d86aa87902c3f396b560cbb03ea6d9) 的 [单元、竞态与入口](https://github.com/fufh28ncf29/openlist_drive_new/actions/runs/53196843297)、[媒体](https://github.com/fufh28ncf29/openlist_drive_new/actions/runs/53196843208)、[平台适配](https://github.com/fufh28ncf29/openlist_drive_new/actions/runs/53196843276) 通过。后续仅修改共享前端、样本和文档。
- 首轮新用例位于临时 WebDAV 测试之后，3 项在准备站点时超时。将其移到建库后并增加空书架用例。[69f9c09 联调](https://github.com/fufh28ncf29/openlist_drive_new/actions/runs/53198041008) 通过 TypeScript、Windows 官方内核、官方主机 3 项和隔离浏览器 38 项。254 张合成照片首次解码 653 ms，回到热缓存 86 ms，仅为该次运行数据。
- 真实书源、万张云相册流量、四端 WebView 与锁屏续播待验。回退时先撤销页面提交，再撤销后端。没有数据库迁移，回退前停用仅新版本可解析的书源。已有订阅和新加入的书源数据不会随代码回退自动恢复。

## 2027-01-02 · [四端测试版 device.18](https://github.com/fufh28ncf29/openlist_drive_new/releases/tag/v0.3.0-device.18)

[Windows x64](https://github.com/fufh28ncf29/openlist_drive_new/releases/download/v0.3.0-device.18/OpenListDrive-Windows-x64-setup.exe) · [macOS 通用版](https://github.com/fufh28ncf29/openlist_drive_new/releases/download/v0.3.0-device.18/OpenListDrive-macOS-universal.dmg) · [Android 临时签名](https://github.com/fufh28ncf29/openlist_drive_new/releases/download/v0.3.0-device.18/OpenListDrive-Android-arm64-temporary.apk) · [iOS 未签名](https://github.com/fufh28ncf29/openlist_drive_new/releases/download/v0.3.0-device.18/OpenListDrive-iOS-arm64-unsigned.ipa)

[发布任务](https://github.com/fufh28ncf29/openlist_drive_new/actions/runs/53163300017) 全部成功，四端同源于 [f728a20](https://github.com/fufh28ncf29/openlist_drive_new/commit/f728a20a146955d83b624c004e434a2845aa2dbc)。安装包、源码提交和 SHA-256 文件共 12 项，均已核对。包含 PR #17 的音乐及影院改进和之前的 Windows 启动修复。Android 临时签名可能无法覆盖安装，请先备份。iOS 需自行签名或使用 LiveContainer。尚未完成四端真机验收。

## [PR #17](https://github.com/fufh28ncf29/openlist_drive_new/pull/17) · 音乐中心与视界影院

已合入 [主线 9a13f9f](https://github.com/fufh28ncf29/openlist_drive_new/commit/9a13f9f47f505c9b82ef9f908260c3944c8981f2)。已随 device.18 发布四端安装包。编号相同的 device.17 只包含之前的 Windows 启动修复。

- 音乐中心使用 React Virtuoso 管理长列表。点击正在播放的曲目、底栏标题或封面、队列当前项都可打开同一个全屏播放器。收起或切换队列时保留播放会话、歌词时间与暂停位置。
- 影院命名优先采用手动锁定资料和本地 NFO。接入 rls 解析发行名。预演展示命名依据、缺少年份的候选和冲突原因。可只更新媒体库，或明确跳过冲突组。个人视频保持本地处理。默认不开启联网查询和写回。
- [分支浏览器与内核回归](https://github.com/fufh28ncf29/openlist_drive_new/actions/runs/53160233458) 包含 3 项官方内核浏览器测试与 34 项隔离样本。[后端及竞态](https://github.com/fufh28ncf29/openlist_drive_new/actions/runs/53160233510)、[平台适配](https://github.com/fufh28ncf29/openlist_drive_new/actions/runs/53160233482) 和 [媒体工具](https://github.com/fufh28ncf29/openlist_drive_new/actions/runs/53160233435) 通过。[主线复测](https://github.com/fufh28ncf29/openlist_drive_new/actions/runs/53160823832) 同样通过。分支 `669a473` 与合并提交的 Git 文件树相同。
- [复用清单](docs/THIRD_PARTY_COMPONENTS.md) 和 [测试边界](docs/CENTERS_PARITY.md) 已更新。四端真实曲库、云盘及真实影视站点仍待验收。回退代码可撤销上述合并提交，已确认的远端改名需根据任务记录另行恢复。

## 2027-01-01 历史测试包

[Windows x64 修复版](https://github.com/fufh28ncf29/openlist_drive_new/releases/download/v0.3.0-device.17/OpenListDrive-Windows-x64-setup.exe) · [macOS 通用版](https://github.com/fufh28ncf29/openlist_drive_new/releases/download/v0.3.0-device.16/OpenListDrive-macOS-universal.dmg) · [iOS 未签名](https://github.com/fufh28ncf29/openlist_drive_new/releases/download/v0.3.0-device.16/OpenListDrive-iOS-arm64-unsigned.ipa) · [Android 临时签名](https://github.com/fufh28ncf29/openlist_drive_new/releases/download/v0.3.0-device.16/OpenListDrive-Android-arm64-temporary.apk)

- [device.17](https://github.com/fufh28ncf29/openlist_drive_new/releases/tag/v0.3.0-device.17) 仅更新 Windows，源码 `fd2bcb6`。[打包发布](https://github.com/fufh28ncf29/openlist_drive_new/actions/runs/53155599045)、[后端及竞态](https://github.com/fufh28ncf29/openlist_drive_new/actions/runs/53155599003)、[官方内核与浏览器联调](https://github.com/fufh28ncf29/openlist_drive_new/actions/runs/53155599072) 通过。Windows 安装包未做发行签名。
- [device.16](https://github.com/fufh28ncf29/openlist_drive_new/releases/tag/v0.3.0-device.16) 是四端共同基线，源码 `e06252b`。四端发布任务全部完成，包含四中心与相册性能改进。两版均已核对发布标签、各安装包来源和 SHA-256 记录。真机安装及实际用户配置仍待验证。

## 2027-01-01 · [PR #16](https://github.com/fufh28ncf29/openlist_drive_new/pull/16) Windows 启动修复

- 原诊断显示 Windows 自内核初始化至失败间隔约 25.52 秒，没有具体失败阶段或版本号。[旧代码回归](https://github.com/fufh28ncf29/openlist_drive_new/actions/runs/53154773313/job/164601808196) 用官方预编译 OpenList v4.2.10 复现了两种同类失败，子路径 25.72 秒，延迟监听 25.27 秒。两者均为合成配置，无法据此确定用户机器的唯一诱因。
- 固定回环地址并读取站点路径，拒绝跟随重定向。令牌初始化和服务就绪各允许 90 秒，响应成功立即继续。错误按阶段显示，保留诊断和远端连接。配置不清空，未增加数据库或迁移。Windows CI 保留慢启动、子路径及重启后访问原文件的测试。
- [Windows 主线复测](https://github.com/fufh28ncf29/openlist_drive_new/actions/runs/53155599072/job/164604355981) 子路径 909 ms 认证成功，27 秒延迟监听 28.496 秒认证成功。另验证官方 94 驱动、还原挂载及加入站点路径后重启访问原文件。
- 回退可使用 device.16 及其原配置备份，旧版有上述限制。启动异常排查见 [恢复说明](docs/P0_RECOVERY.md)。

## 2027-01-01 发布前性能优化

- 相册扫描过程中保留有序快照，仅合并已提交的增量。同库筛选不再反复读取全部记录。测试先后阻塞第 2、3 页，检查已查数量 1,000 和 2,000、搜索、游标和可见记录。
- 预览命中磁盘直接返回，缩小已有 JPEG 不再重复下载。前端共用可见性观察器并复用未变化条目的日期和预览信息。继续沿用临时 Android 签名和未签名 IPA。无数据库迁移。

## [PR #15](https://github.com/fufh28ncf29/openlist_drive_new/pull/15) 四中心改进分支

[功能对照、证据及剩余项](docs/CENTERS_PARITY.md) · [变更明细](https://github.com/fufh28ncf29/openlist_drive_new/compare/d7421df...feat/glass-centers-streaming)

本轮基于 `d7421df`。通过共享文件索引分批交付相册，默认扫描不逐张读取元数据，增加按需预览和省流开关。音乐分组、书架格式筛选和影片跨库分类改为分页前查询。补齐封面、联网补词、沉浸翻页和继续观看等操作。旧版的“已验”只涵盖当时的脚本，不代表四端已与 Glass 等效。

[后端 2 万项模拟测试](https://github.com/fufh28ncf29/openlist_drive_new/actions/runs/52992794173) 与 [OpenList 联调及 32 项浏览器样本](https://github.com/fufh28ncf29/openlist_drive_new/actions/runs/52992794191) 已通过，提交 `f9b687c`。详细数字与限制见[验收记录](docs/CENTERS_PARITY.md)。合并提交 `e06252b` 已完成[四端打包](https://github.com/fufh28ncf29/openlist_drive_new/actions/runs/53150808196)。

**PR #14 历史测试包**　[v0.3.0-device.15](https://github.com/fufh28ncf29/openlist_drive_new/releases/tag/v0.3.0-device.15) · [发布任务](https://github.com/fufh28ncf29/openlist_drive_new/actions/runs/52931470290) · [Android](https://github.com/fufh28ncf29/openlist_drive_new/releases/download/v0.3.0-device.15/OpenListDrive-Android-arm64-temporary.apk) · [iOS](https://github.com/fufh28ncf29/openlist_drive_new/releases/download/v0.3.0-device.15/OpenListDrive-iOS-arm64-unsigned.ipa) · [macOS](https://github.com/fufh28ncf29/openlist_drive_new/releases/download/v0.3.0-device.15/OpenListDrive-macOS-universal.dmg) · [Windows](https://github.com/fufh28ncf29/openlist_drive_new/releases/download/v0.3.0-device.15/OpenListDrive-Windows-x64-setup.exe)

PR #14 合并至 `d55da74`，四端均从 `d1f22a8` 构建。[主线原生检查](https://github.com/fufh28ncf29/openlist_drive_new/actions/runs/52931389378)、[后端](https://github.com/fufh28ncf29/openlist_drive_new/actions/runs/52931389390)、[平台适配](https://github.com/fufh28ncf29/openlist_drive_new/actions/runs/52931389429) 和 [OpenList 联调](https://github.com/fufh28ncf29/openlist_drive_new/actions/runs/52931389337) 均通过。四份安装包各附 SHA-256 和 SOURCE 文件，发布作业逐端核对通过。Android 临时签名不保证覆盖安装，iOS 为未签名 IPA。Windows 按需文件的实机菜单和真实站点仍待验收。

**已完成专项架构审计（[PR #6](https://github.com/fufh28ncf29/openlist_drive_new/pull/6)）、P0-R1 / P0-R2 底层重构与 iOS LiveContainer 深度优化（[PR #7](https://github.com/fufh28ncf29/openlist_drive_new/pull/7)）、成熟组件吸纳 Wave 1（[PR #8](https://github.com/fufh28ncf29/openlist_drive_new/pull/8)）、Wave 2（[PR #9](https://github.com/fufh28ncf29/openlist_drive_new/pull/9)）、四中心拆队与基础侧车（[PR #10](https://github.com/fufh28ncf29/openlist_drive_new/pull/10)）、流式扫描/群晖密码钥匙串/Glass 侧车与大目录性能升级（[PR #11](https://github.com/fufh28ncf29/openlist_drive_new/pull/11) + [PR #12](https://github.com/fufh28ncf29/openlist_drive_new/pull/12)），以及对照 `OpenListDrive-Glass` 与 `apple-design` / `ui-ux-pro-max` 双设计技能完成的四大媒体中心四端共用 UI 重构与成熟开源 UI 组件深度融入（[PR #13](https://github.com/fufh28ncf29/openlist_drive_new/pull/13)，详见 [CENTERS_UI_AUDIT.md](docs/CENTERS_UI_AUDIT.md)），并已同源发布四端测试版 [v0.3.0-device.14](https://github.com/fufh28ncf29/openlist_drive_new/releases/tag/v0.3.0-device.14)（`bff93fd`）。** 四端物理真机、真实云盘账号授权与生产群晖/远端站点仍待实机验收。

## [PR #14](https://github.com/fufh28ncf29/openlist_drive_new/pull/14) · P1-03 Windows 按需文件（部分完成）

基于 Antigravity 完成 PR #13 后的 `main@c653a8b`。已合并并随 device.15 发布。

- 从文件夹菜单连接资源管理器，在同步页管理多个目录。Go 持久化配置、恢复连接并通过系统 CFAPI 提供按需读取、固定、释放和编辑另存。保留已有 WinFsp 盘符，其他平台不显示 Windows 入口。无表结构变更。
- 释放前核对站点、账号、占位身份、远端版本及本机修改。释放后重新读取实际本机字节数，外部固定变化触发核验。版本冲突保留本地文件，补齐中断单独显示。编辑仅经确认上传新副本，原件和本地修改均保留。
- [操作、来源、测试样例、限制和回退](docs/WINDOWS_CLOUD_FILES.md) · [接口](backend/API_SPEC.md) · [任务](docs/ROADMAP.md#p1-03)。物理 Windows 资源管理器菜单、真实网盘、离线与替换式保存仍待验证。回退先另存修改并暂停目录，保留根与数据库。
- `995a2c9` · [Windows / macOS Intel / Linux 适配检查](https://github.com/fufh28ncf29/openlist_drive_new/actions/runs/52927729702) 通过。Windows 运行器的 `TestCloudFilterRoundTrip`、`TestWindowsCloudDrive` 均实际执行，含独立句柄触发外部释放并从 HTTP 查得仅联机、重启复读、双根隔离、修改保护、上传副本和远端冲突。使用临时目录和模拟站点。
- `995a2c9` · [后端](https://github.com/fufh28ncf29/openlist_drive_new/actions/runs/52927729774) 通过单测、竞态检查、vet 和入口验证。[Linked OpenList](https://github.com/fufh28ncf29/openlist_drive_new/actions/runs/52927729962) 通过内嵌与官方预编译内核检查、3 条真实内核浏览器流程及 32 条隔离样例。Windows 界面状态测试使用受控响应。
- `1fd7e78` · [四端原生宿主](https://github.com/fufh28ncf29/openlist_drive_new/actions/runs/52925912251) 通过 Windows、macOS、Android、iOS 构建或链接检查。Windows Tauri 目录标识限制单测通过。此项对应原生桥接提交，后续 Go 和共享页面变更由上面的检查覆盖。原生检查不含实机验收。

## [PR #13](https://github.com/fufh28ncf29/openlist_drive_new/pull/13) · 四大媒体中心四端共用 UI 重构与成熟开源 UI 组件融入（合并提交 `36a06ad`）

基于 `apple-design-skill` 与 `ui-ux-pro-max` 对照 ChatGPT 最新 `main` 与旧版 `OpenListDrive-Glass` 四大中心在性能、美观度与交互上的全面审计（完整对比与取舍矩阵见 [CENTERS_UI_AUDIT.md](docs/CENTERS_UI_AUDIT.md)），取其精华去其糟粕，重构为统一、高性能的四端共用 React UI（零后端破坏、零数据库迁移）：

- **直接融入成熟开源 UI 组件（拒绝重复造轮子）**：新增锁定精确版本的 `sonner@2.0.8`（MIT，堆叠通知）、`cmdk@1.1.1`（MIT，Raycast/Linear 风格 `Cmd/Ctrl+J` 全局快捷命令面板，保留 `Cmd/Ctrl+K` 给文件搜索）、`@radix-ui/react-slider@1.7.3`（MIT，四端一致无障碍媒体进度与密度滑块）、`@radix-ui/react-tabs@1.2.8`（MIT，WAI-ARIA 标签页），并将 `@tanstack/react-virtual@3.15.4` 与 `motion@15.0.3` 扩展至全部四大媒体中心与分段胶囊过渡（[`DesignPrimitives.tsx`](frontend/src/components/DesignPrimitives.tsx)、[`centers.css`](frontend/src/centers.css)）。
- **时光相册（[`PhotoCenterView.tsx`](frontend/src/centers/PhotoCenterView.tsx)）**：保留 New 的 `@tanstack/react-virtual` 等高行虚拟化、后端游标分页、`ResizeObserver` 滚动锚点与双指缩放，吸纳 Glass / Immich 的「按日 / 按月 / 按年」多粒度分段器、月份足迹芯片条、右侧悬浮年月快拉条（Date Scrubber Rail）、Radix 密度滑块与 Shimmer 淡入过渡，并保留 OpenList 目录库与群晖 Photos 统一切换。
- **视界影院（[`CinemaCenterView.tsx`](frontend/src/centers/CinemaCenterView.tsx) + [`Cinema.tsx`](frontend/src/Cinema.tsx)）**：吸纳 Glass / Apple TV / Infuse 的巨幅 Hero Spotlight 精选横幅与待看精选横滑货架，将原全量 DOM 海报网格重构为 **`@tanstack/react-virtual` 60fps 虚拟化 2:3 海报墙**，并将影片详情升级为双栏海报详情页与可视化选集网格（同时保留 `<select aria-label="选集">`）。
- **音乐中心（[`MusicCenterView.tsx`](frontend/src/centers/MusicCenterView.tsx) + [`Music.tsx`](frontend/src/Music.tsx)）**：采用 `@radix-ui/react-tabs` 提供「全部歌曲 / 沉浸歌词 / 专辑 / 歌手」四视图，曲目列表全量虚拟化并配动态 EQ 播放指示，沉浸歌词舞台支持封面光晕与双语滚屏点击跳转；彻底替换裸露的原生 `<audio controls>`，改为单一 `<audio>` 共享驱动的 Apple Music 悬浮迷你条 + Radix 进度滑块，杜绝多音频重叠。
- **图书中心（[`BooksCenterView.tsx`](frontend/src/centers/BooksCenterView.tsx) + [`Books.tsx`](frontend/src/Books.tsx)）**：新增格式分类快速筛选分段器与 **`@tanstack/react-virtual` 虚拟化精装书架**，为无封面图书生成 6 套 WCAG AAA 精装布面书脊（实测对比度 9.81:1–12.34:1），并为轻量文本阅读器新增持久化「纸白 / 羊皮纸（11.37:1）/ 深墨（14.11:1）」三色纸张主题。
- **Apple HIG 视觉合规与自动化 CI 证据**：16/16 新增语义色与书脊/纸张配色经 `apple-design-skill/scripts/contrast.mjs` 实测达标（5.02:1–14.11:1），仅导航/悬浮层使用 Liquid Glass 而内容层保持纯色高对比，完整支持 `prefers-reduced-transparency` / `prefers-contrast: more` / `prefers-reduced-motion`，全仓 `frontend/src/` Emoji 图标为 **0**；[Linked OpenList](https://github.com/fufh28ncf29/openlist_drive_new/actions/runs/52891153967)（`e06e909`，3m55s）全部通过（真实官方 OpenList 94/94 驱动 + `tsc --noEmit` + 3/3 真实内核 Playwright + **31/31** 模拟 Playwright 含 `390×844` 移动端零溢出），本地 `go test ./...` 与打包测试 11/11 全通过。

## [PR #11](https://github.com/fufh28ncf29/openlist_drive_new/pull/11) & [PR #12](https://github.com/fufh28ncf29/openlist_drive_new/pull/12) · 体验重构、大目录性能、群晖密码直连与 Glass 侧车完整移植

基于 ChatGPT 的 [PR #10](https://github.com/fufh28ncf29/openlist_drive_new/pull/10)（`b0f7dd1`）推进，分别以 `143d256`（PR #11）与 `5a9d889`（PR #12）合入 `main`，覆盖四端共用 Go 内核与 React UI：

- **四大中心流式边扫边显与实时进度**：[`photo_scan.go`](backend/internal/transport/httpapi/photo_scan.go)、[`cinema_jobs.go`](backend/internal/transport/httpapi/cinema_jobs.go)、[`cinema_catalog.go`](backend/internal/transport/httpapi/cinema_catalog.go) 与 [`collections.go`](backend/internal/transport/httpapi/collections.go) 升级为目录回调流式入库 + 4 并发元数据/标签读取（音乐标签改用 HTTP `Range` 512 KiB 前缀读取）+ 1.2s / 批次增量提交并保持失败快照安全；[`photos.go`](backend/internal/media/photos/photos.go) 内置 Glass `ignore-rules.json` 与群晖 `@eaDir` / `#recycle` / `._*` 默认跳过；[`Center.tsx`](frontend/src/Center.tsx) 展示实时阶段、进度条、百分比、已展示数量与取消扫描按钮，边扫边看已入库内容。
- **群晖 / NAS 密码直输、钥匙串持久化与自动重连**：[`Nas.tsx`](frontend/src/Nas.tsx) 在「连接 NAS / 编辑设备」弹窗内直接提供账号、密码（含明暗切换）、动态验证码 OTP、记住凭据与局域网/Tailscale 自签 HTTPS 证书开关，保存即自动登录并展示在线/登录状态徽标，未登录切换管理页签时提供一键登录引导；[`nas/device.go`](backend/internal/nas/device.go)、[`nas/client.go`](backend/internal/nas/client.go)、[`httpapi/nas.go`](backend/internal/transport/httpapi/nas.go)、[`httpapi/credentials.go`](backend/internal/transport/httpapi/credentials.go) 与 [`httpapi/downloads.go`](backend/internal/transport/httpapi/downloads.go) 接入本机系统钥匙串 `nas-vault` 加密存储、重启与按需自动重连、退出/解绑即清，以及首次多端点/QuickConnect 回退与局域网自签 TLS 校验边界。
- **Glass NFO / 海报 / 缩略图完整隐藏与个人视频本地补齐**：[`store/sidecars.go`](backend/internal/store/sidecars.go) 完整移植 Glass `media-sidecars.json` 与 Emby/Jellyfin/Kodi/群晖规则（含无直接视频的剧集根目录 `tvshow.nfo`/`movie.nfo`/`season.nfo`、`-thumbnail`/`_thumb`/`-fanart`/`-backdrop`/`-landscape`/`-banner`/`-clearlogo`/`season*-poster`/`.vsmeta`/`.bif`），同时自动为子文件夹挂载封面海报并保持实况照片安全；移植 Glass `personal.mjs` 至 [`media/cinema/model.go`](backend/internal/media/cinema/model.go)、[`cinema_jobs.go`](backend/internal/transport/httpapi/cinema_jobs.go)、[`cinema_apply.go`](backend/internal/transport/httpapi/cinema_apply.go)、[`Cinema.tsx`](frontend/src/Cinema.tsx) 与 [`Center.tsx`](frontend/src/Center.tsx)，在严守个人视频零外查与零自动改名的前提下支持本机 `ffprobe`/`ffmpeg` 12% 位置抽帧补齐同目录 NFO 与海报（遇同目录同名多格式自动跳过）。
- **大目录加载性能与稳定性**：新增 SQLite 迁移 [`004.sql`](backend/internal/store/migrations/004.sql)（4 条复合覆盖索引 + `directories.complete` + WAL/16 MiB 缓存调优），[`openlist/client.go`](backend/internal/openlist/client.go) 与 [`webdav.go`](backend/internal/openlist/webdav.go) 将大目录超时与响应上限提升至 120s / 64 MiB 并按 `per_page=1000` 流式拉页；[`index/index.go`](backend/internal/index/index.go) 与 [`httpapi/browse.go`](backend/internal/transport/httpapi/browse.go) 新增目录级单飞去重、非空子目录重启 SWR 缓存直出（PR #12 修正空目录重启保持同步刷新并补 [`TestRefreshBrowseStaleEmptyDirSyncAndNonEmptySWR`](backend/internal/index/index_test.go)）与超大未缓存目录（≥500 项）首千项即显后台续拉；[`Media.tsx`](frontend/src/Media.tsx) 限制缩略图最大 6 并发且切页即取消；[`FileBrowser.tsx`](frontend/src/FileBrowser.tsx) 在后台续拉期间展示加载提示条。
- **视觉与交互升级**：严格对照 `apple-design-skill` 与 `ui-ux-pro-max-skill` 升级 [`styles.css`](frontend/src/styles.css)、[`layers.css`](frontend/src/layers.css) 与 [`workspace.css`](frontend/src/workspace.css)，采用 WCAG ≥4.5:1 语义色板（实测主色对比度 4.55:1–7.58:1），仅在顶栏/底栏/菜单/进度浮层使用 Liquid Glass 材质并提供 `prefers-reduced-transparency`、`prefers-contrast: more` 与 `prefers-reduced-motion` 无障碍回退，清理全部 emoji 图标。
- **自动化 CI 与本地验证**：PR #11 全部检查通过——[Linked OpenList](https://github.com/fufh28ncf29/openlist_drive_new/actions/runs/52826678848)（真实 OpenList 94/94 驱动 + 3/3 真实内核 Playwright + **30/30** 模拟 Playwright）、[Backend checks](https://github.com/fufh28ncf29/openlist_drive_new/actions/runs/52826678771)（全包 `-race` 含 5 组新增回归用例）、[Platform adapters](https://github.com/fufh28ncf29/openlist_drive_new/actions/runs/52826678611)（macOS/Ubuntu/Windows 三端）、[Media integration](https://github.com/fufh28ncf29/openlist_drive_new/actions/runs/52826678590)（真实 `ffmpeg`/`ffprobe`/`rclone` 集成）；PR #12 [Backend checks](https://github.com/fufh28ncf29/openlist_drive_new/actions/runs/52832062390) 通过；四端正式构建与打包验证见下方 `v0.3.0-device.13` 发布记录。

## [PR #10](https://github.com/fufh28ncf29/openlist_drive_new/pull/10) · 四中心、文件管理与播放

基于 Antigravity 的 `370370b` 继续。保留 Wave 1、Wave 2 和完整内核。四端共用前端及业务接口。

- 文件页对照 Glass `5c914e6` 的 `MediaSidecarMatcher.swift` 行为，在 Go 目录查询分页前匹配 NFO、显式 poster、带 NFO 的同名图片、cover 与 thumb。单视频目录支持通用海报。仅参考配对规则，未复制 Swift 代码或引入二进制。预览读取海报，不触发视频抽帧。排序菜单可显示配套文件，原始文件始终可下载。
- 文件夹菜单加入递归下载，桌面保存至 `~/Downloads/OpenList Drive`，移动端保存至 `/本机文件/下载`。每次新下载生成独立子目录。进度及保存位置见传输任务，取消保留已完成文件。移动端需保留内置本机存储映射。
- 资料库表单在提交扫描任务后释放。相册、影院、音乐和阅读独立执行，同类扫描仍按顺序。播放预览保留原有进度和解码路径，倍速为单行选择器，移动端保留 44 像素触控区。桌面、移动端和页面图标统一来自 `frontend/logo.svg`。
- 回归覆盖 `TestCentersDoNotWaitForEachOther`、`TestGroupingAcrossPagesKeepsRawFiles`、`TestDownloadFolder` 与 `frontend/tests/drive.spec.ts`。本地完成 TypeScript 语法、Python 语法、SVG 与 Tauri JSON 解析。[Go 单元、竞态、入口验证](https://github.com/fufh28ncf29/openlist_drive_new/actions/runs/52789804921)、[媒体工具集成](https://github.com/fufh28ncf29/openlist_drive_new/actions/runs/52786379145)、[四端原生工程](https://github.com/fufh28ncf29/openlist_drive_new/actions/runs/52787901372) 均通过。[浏览器回归](https://github.com/fufh28ncf29/openlist_drive_new/actions/runs/52794081593) 通过真实 OpenList 3 项与模拟站点 29 项，含 390 像素宽播放器、下载入队、无视频抽帧的配套海报与原始文件开关。验证按各工作流触发提交记录，实机项目见[回归清单](docs/ROADMAP.md)。回退可关闭配套文件合并，或撤销 PR。无数据库迁移。

## 各阶段实现和待验项

| 编号 | 可以核对的行为 | 下一项验收 |
| --- | --- | --- |
| **成熟组件吸纳 Wave 2** | 1) **桌面虚拟盘与 Finder 挂载**：移植 Glass `RcloneAutoTuner` + `WebDAVMountManager` 至 [`rclone_mount.go`](backend/internal/tools/rclone_mount.go) / [`hw_*.go`](backend/internal/tools/hw_unix.go) / [`desktop_mounts.go`](backend/internal/transport/httpapi/desktop_mounts.go)，支持进程内 AES-256-CTR 密码混淆、macOS 免证书 Finder WebDAV、`rclone nfsmount`/FUSE-T、Windows WinFsp `rclone mount` 与回环 `--rc` 托管，桌面 UI 落地于 [`System.tsx`](frontend/src/System.tsx)（移动端隐藏）；2) **群晖全套生态与 Synology Photos**：移植 QuickConnect 全球/中国解析与 `pingpong.cgi` `ezid` 核验（[`quickconnect.go`](backend/internal/nas/quickconnect.go)）、DSM Auth v7 + `X-SYNO-TOKEN` + `SYNO.API.Info`（[`dsm.go`](backend/internal/nas/dsm.go)）、容器真实 `stdout`/`stderr` 日志 + 镜像 + 网络 + Compose 项目 + File Station + **Synology Photos** 个人/共享双空间/相册/人物/地点/主题/缩略图代理（[`dsm_extended.go`](backend/internal/nas/dsm_extended.go)、[`SynologyPhotos.tsx`](frontend/src/SynologyPhotos.tsx)、[`Nas.tsx`](frontend/src/Nas.tsx)），并统一接入 [`Center.tsx`](frontend/src/Center.tsx) 时光相册数据源切换；3) **现代媒体工具、EXIF 与实时监听**：Windows FFmpeg 升级为不可变 `FFmpeg-Builds` `n8.1.4` GPL 动态库版并新增 H.264 硬件编码自动探测（[`tools.go`](backend/internal/tools/tools.go)）；桌面 `mpv` 随包配齐 `uosc 5.13.0` + `thumbfast` + Glass 配置（[`media_bundle.py`](packaging/media_bundle.py)、[`host.rs`](frontend/src-tauri/src/host.rs)、[`player.go`](backend/internal/transport/httpapi/player.go)）；EXIF 升级为 `evanoberholster/imagemeta@v1.0.0`（含 GPS/镜头/HEIC）；本地同步接入 `fsnotify@v1.10.1` 递归防抖监听（[`watcher.go`](backend/internal/sync/watcher.go)）；PDF 补齐目录抽屉、可选中 `TextLayer` 与 50%–250% 缩放（[`PDF.tsx`](frontend/src/PDF.tsx)） | macOS 真机复核 Finder WebDAV 与 `rclone nfsmount`；Windows 真机复核 WinFsp 盘符、`uosc`/`thumbfast` 与 FFmpeg 硬编；真实群晖 DSM 7 实测 QuickConnect、容器日志与 Synology Photos 双空间 |
| **成熟组件吸纳 Wave 1** | 1) Android 集成 [`org.jellyfin.media3:media3-ffmpeg-decoder:1.6.1+2`](native/mobile.py)（GPL-3.0，16 KB 对齐）并在 [`NativePlayer.java`](native/player/NativePlayer.java) 开启 `EXTENSION_RENDERER_MODE_ON` + 回退解锁 AC-3/EAC-3/DTS/TrueHD/FLAC/ALAC，[`mobile_check.py`](packaging/mobile_check.py)/[`export.py`](packaging/export.py) 强校 `libffmpegJNI.so` 页对齐；2) 直接吸纳 Glass `shared/book-reader`（`foliate-js` 16 模块）落地 [`FoliateReader.tsx`](frontend/src/FoliateReader.tsx)，支持 EPUB/MOBI/AZW3/KF8/FB2/CBZ 原版排版、4 主题、单双栏/滚动、目录、全文搜索与多色 CFI 批注书签；3) 移植 Glass Go 网易云/QQ/LRCLIB 双语歌词（[`music.go`](backend/internal/media/music/music.go)）与 TMDB v3/Bangumi 刮削器（[`providers.go`](backend/internal/media/cinema/providers.go)）；4) 暴露 `OpenList v4.2.10` 内置 Bleve 索引控制（`GET/POST /v1/sites/:id/index`）、压缩包引擎后缀（`GET /v1/sites/:id/archive-extensions`）及安全站点项 `search_index`/`auto_update_index` | Android 真机实测 DTS/AC-3/TrueHD 音轨软解；四端真机验证 MOBI/AZW3/FB2/CBZ/EPUB 翻页与批注 |
| **P0-R1 / P0-R2**（全量官方驱动与重构） | 桌面端由 [process.go](backend/internal/kernel/process.go) 托管官方预编译 `OpenList v4.2.10` 并打包官方 `rclone v1.76.1`；移动端 [service.go.in](backend/host/service.go.in) 零裁剪全量导入 87 包 / 94 驱动 + `archive` + `offline_download`，[link.py](backend/host/link.py) 零修改 `server/router.go`；彻底废除 21 驱动白名单，落地六类结构化原因码、停用项按需导入、局域网 HTTP / 自签显式确认、`Crypt`/`Alias`/`Chunk`/`Strm` 通用依赖排序、全非系统存储编辑/重载（`load_all`）、远端管理员存储管理与动态离线工具（`/api/public/offline_download_tools`） | 四端真机与真实多网盘官方备份导入实测、交互式 OAuth/扫码与移动端 FFmpeg 抽帧补齐 |
| [P1-02](docs/ROADMAP.md#p1-02) | 文件搜索可切换目录索引与站点全局。搜索结果只带账号内路径，打开时刷新父目录再取真实 ID。文件页按需读取当前挂载容量。大 PDF 通过分段请求打开，翻页复用 PDF.js 文档，并支持目录抽屉、可选中 `TextLayer` 与 50%–250% 缩放 | 独立 WebDAV 可直连，Go 可限制整站或目录写入，远端 OpenList 支持限时分享和撤销。仍需验证真实索引、权限、配额、外部访问及复杂 PDF 峰值内存 |
| [P1-01](docs/ROADMAP.md#p1-01) | 服务端实时校验 `/api/me` 角色并拦截非管理员（`403`）；本机与显式切换后的远端均支持完整存储管理（含 94 驱动搜索筛选、全部重载）、用户与 16 位权限复查防锁死、路径元信息不回显密码、站点设置脱敏白名单（含 `search_index`/`auto_update_index`）、OpenList Bleve 索引控制与压缩包后缀探测、动态推断全部 94 驱动授权向导 | 四端实机与生产远端 OpenList 站点核对管理员/普通用户切换、真实多用户权限与站点设置持久化 |
| [P0-01](docs/ROADMAP.md#p0-01) | **iOS LiveContainer 延迟加载优化（参考 Glass）**：[prepare.py](native/prepare.py) / [build.rs](frontend/src-tauri/build.rs) / [host.rs](frontend/src-tauri/src/host.rs) / [export.py](packaging/export.py) 将 Go + 全量 OpenList 隔离进 `Frameworks/DriveEngine.framework`（启动前设置 `GODEBUG=asyncpreemptoff=1`、`@loader_path/Frameworks` RPATH、无签名残留、CI 模拟改包名深度重签校验），[guard.go](backend/internal/kernel/ios/guard.go) 兼容改包名重签容器迁移 | Android、iPhone、iPad、LiveContainer 无外部服务器冷启动和恢复，采集系统峰值 |
| [P0-02](docs/ROADMAP.md#p0-02) | 已由 P0-R1/P0-R2 根治 76.6% 驱动缺失问题；全量 94/94 驱动对比与多类型合成备份回归已在真实官方二进制与真实内嵌内核双路径通过 | 真实多网盘授权、WebDAV/SMB/Alias/Crypt 重启后列目录 |
| [P0-03](docs/ROADMAP.md#p0-03) | New 站点资料加密导出（支持全部非系统驱动）、预览明细（`reasons`）、EPUB 版本绑定、同范围目录去重、事务恢复与一次撤销；Glass 单/多库离线转换兼容多平台表结构与跨库冲突撤回 | 隔离目录下用真实旧设备 `metadata.db` / `glass-engine.db` 核对前后数量与路径，以及四端实机导入与阅读验收 |
| [P0-04](docs/ROADMAP.md#p0-04) | 桌面 `mpv v0.42.0`（+ `uosc 5.13.0` / `thumbfast`）+ Windows FFmpeg `n8.1.4` GPL（+ H.264 硬件编码自动探测）；iOS `AVPlayer` + 按需加载官方 `MobileVLCKit 3.7.3`；Android Media3 1.6.1 + Jellyfin FFmpeg 软解扩展 `1.6.1+2`（16 KB 对齐）；已自动化验证 10→40 分钟跨重启续播 | 移动端与桌面真机播放 MKV/HEVC/多音轨/字幕、弱网、大于 2 GiB 原片及四端实机续播误差 |
| [P0-05](docs/ROADMAP.md#p0-05) | 空侧与批量删除保护，缺页拒绝；强 ETag 跨进程下载断点续传；分片上传每片摘要持久化与掉电前缀复核；全 7 范围双机离线并发 LWW；已接入 `fsnotify v1.10.1` 递归防抖目录监听与桌面 `rclone` / Finder 挂载 | 同一真实云盘账号两台物理设备的断网、弱网、杀进程与掉电实测 |
| [P0-06](docs/ROADMAP.md#p0-06) | 按行虚拟化、年月输入、双指调大小、分页去重与保留已加载结果；EXIF 升级 `imagemeta v1.0.0`（GPS/镜头/HEIC）；时光相册顶栏已统一支持 `OpenList 目录库` ↔ `群晖 Photos` 切换 | 实机折叠与旋转、焦点及选区、真实万项库性能，以及移动端视频缩略图/实况元数据补齐 |

## 回归证据

### 成熟组件吸纳 Wave 2 CI 证据（[PR #9](https://github.com/fufh28ncf29/openlist_drive_new/pull/9)，合并提交 `abcadad`）

- [Verify packaged media tools](https://github.com/fufh28ncf29/openlist_drive_new/actions/runs/52750229549)（`1b4925f`）：Windows（`FFmpeg-Builds` `n8.1.4` GPL 动态库版 + `mpv v0.42.0` + `uosc 5.13.0` + `thumbfast` + `rclone v1.76.1`）与 macOS（双架构 `lipo` + `ziggy-darwin` 签名 + `probe_stream.py`）双端一次通过。
- [Linked OpenList](https://github.com/fufh28ncf29/openlist_drive_new/actions/runs/52750229586)（`1b4925f`）：通过 94/94 驱动双路径内核、3/3 真实内核 Playwright 与 **28/28** 全量模拟 Playwright（新增 Wave 2 全链路测试：PDF `TextLayer` + 125% 缩放、桌面挂载与 `RcloneAutoTuner` 对话框、模拟群晖 DSM 7 登录 + 容器日志 + 镜像/网络/项目 + File Station + 群晖 Photos 个人/共享双空间及「时光相册」顶栏切换）。
- [Native host checks](https://github.com/fufh28ncf29/openlist_drive_new/actions/runs/52750229607)（`1b4925f`）：四端一次性全绿（Android 3m47s、Windows 6m23s、macOS 14m2s、iOS 22m59s）。
- [Backend checks](https://github.com/fufh28ncf29/openlist_drive_new/actions/runs/52750229534)（全包 `-race` 含 `rclone_mount_test.go`、`dsm_extended_test.go`、`watcher_test.go`、`TestRealHEIC`）、[Platform adapters](https://github.com/fufh28ncf29/openlist_drive_new/actions/runs/52750229551) 与 [Media integration](https://github.com/fufh28ncf29/openlist_drive_new/actions/runs/52750229426) 6/6 全部通过。

### 成熟项目扫描与 Wave 1 组件吸纳 CI 证据（[PR #8](https://github.com/fufh28ncf29/openlist_drive_new/pull/8)，合并提交 `577e700`）

- [Linked OpenList](https://github.com/fufh28ncf29/openlist_drive_new/actions/runs/52739451596)（`55de7b1`）：通过 94/94 驱动嵌入式 `TestLinkedCore`、官方预编译 `OpenList v4.2.10` 二进制 `TestOfficialBinaryKernel`（含 `archive-extensions` ≥10 种格式与 `/sites/local/index` 默认关闭 404 降级）、3/3 真实内核 Playwright 与 27/27 全量模拟 Playwright（含 `foliate-js` 标准 EPUB 3 `data-ready="true"` 加载、Glass CFI 书签恢复、纯文本一键切换及 Bleve 索引与压缩包能力面板）。
- [Native host checks](https://github.com/fufh28ncf29/openlist_drive_new/actions/runs/52736784626)（`2ef3d62`）：四端全绿（Windows 7m58s、macOS 11m36s、Android 4m44s 真实 Gradle 集成 `org.jellyfin.media3:media3-ffmpeg-decoder:1.6.1+2` 并强检 `libffmpegJNI.so` 16 KB ELF 页对齐、iOS 25m22s LiveContainer `DriveEngine.framework` 符号门禁与 Rust `dlopen` 链接）。
- [Backend checks](https://github.com/fufh28ncf29/openlist_drive_new/actions/runs/52736784635)（`go vet` / `go test -race` 含 `TestMultiSourceBilingualLyrics` 与 `TestBangumiAndTMDBAdapters`）、[Platform adapters](https://github.com/fufh28ncf29/openlist_drive_new/actions/runs/52736784551)（Linux/Windows/macOS）与 [Media integration](https://github.com/fufh28ncf29/openlist_drive_new/actions/runs/52736784522) 全部通过。

### P0-R1 / P0-R2 与 iOS LiveContainer 优化 CI 证据（[PR #7](https://github.com/fufh28ncf29/openlist_drive_new/pull/7)，合并提交 `5e4dd90`）

- [Backend checks](https://github.com/fufh28ncf29/openlist_drive_new/actions/runs/52607531687)：通过依赖、格式、全量单测与竞态测试、`go vet` 与多平台入口编译。
- [Linked OpenList](https://github.com/fufh28ncf29/openlist_drive_new/actions/runs/52607531688)：通过 94/94 驱动完整嵌入式 `TestLinkedCore`、官方预编译 `OpenList v4.2.10` 二进制 `TestOfficialBinaryKernel`、3/3 真实内核 Playwright 与 27/27 模拟 Playwright 回归。
- [Native host checks](https://github.com/fufh28ncf29/openlist_drive_new/actions/runs/52608381720)：四端全绿（Windows / macOS 官方 94 驱动 `smoke.py` + 生产 WebView；Android 16 KB ELF + JNI；iOS `DriveEngine.framework` 延迟动态框架符号门禁 + Rust `dlopen` 链接）。
- [Platform adapters](https://github.com/fufh28ncf29/openlist_drive_new/actions/runs/52607531680)（Windows + macOS/iOS cgo Obj-C `player_ios.m` + Android NDK）、[Verify packaged media tools](https://github.com/fufh28ncf29/openlist_drive_new/actions/runs/52598287785)（Windows & macOS `rclone v1.76.1` + `mpv` + `ffmpeg`）与 [Media integration](https://github.com/fufh28ncf29/openlist_drive_new/actions/runs/52598287726) 全部通过。

### 四端发布记录

- **[v0.3.0-device.14](https://github.com/fufh28ncf29/openlist_drive_new/releases/tag/v0.3.0-device.14)**（[发布任务 52900470722](https://github.com/fufh28ncf29/openlist_drive_new/actions/runs/52900470722)，同源提交 `bff93fd`）：包含 **PR #13 四大媒体中心四端共用 UI 重构（Apple HIG + UI/UX Pro Max，融入 `sonner`/`cmdk`/`@radix-ui/react-slider`/`@radix-ui/react-tabs` 与全中心 `@tanstack/react-virtual`）+ PR #10–#12 + Wave 1–Wave 2 全部能力**，四端一次全绿（Android `7m52s`、Windows `12m59s`、macOS `27m13s`、iOS `36m53s`）并上传共 12 份附件（四份 `SOURCE-*.txt` 均核验为 `bff93fd4b25a6337a2daa8475227ce373b8bd517`）：`OpenListDrive-Windows-x64-setup.exe`（180.2 MiB，SHA256 `b67228cd…934a878`）、`OpenListDrive-macOS-universal.dmg`（435.6 MiB，SHA256 `88ca24d4…11f070ec`）、`OpenListDrive-Android-arm64-temporary.apk`（158.7 MiB，SHA256 `a2f420fe…8dcaaf72`）、`OpenListDrive-iOS-arm64-unsigned.ipa`（52.1 MiB，LiveContainer 优化，SHA256 `2ea5890e…840bc8d8`）及各自 `SHA256SUMS-*.txt` 与 `SOURCE-*.txt`。
- **[v0.3.0-device.13](https://github.com/fufh28ncf29/openlist_drive_new/releases/tag/v0.3.0-device.13)**（[发布任务 52832682870](https://github.com/fufh28ncf29/openlist_drive_new/actions/runs/52832682870)，同源提交 `76b49b0`）：包含 **PR #11 + PR #12 全部能力**（四大中心边扫边显流式入库与实时进度取消、群晖/NAS 账号密码与 OTP 直输+钥匙串持久化自动重连、Glass `media-sidecars.json` 与 `personal.mjs` 完整移植、大目录 SQLite 覆盖索引/120s-64 MiB/单飞/SWR/首千项即显与缩略图并发限流、Apple HIG 视觉升级），四端全部通过并上传共 12 份附件（四份 `SOURCE-*.txt` 均核验为 `76b49b0bde5e228cf97b959f65f6e82a79fbd5c4`）：`OpenListDrive-Windows-x64-setup.exe`（180.1 MiB，SHA256 `1363c3ac…79272ec`）、`OpenListDrive-macOS-universal.dmg`（435.5 MiB，SHA256 `1a7b5afb…4988e43`）、`OpenListDrive-Android-arm64-temporary.apk`（158.6 MiB，SHA256 `09419451…8cf2030`）、`OpenListDrive-iOS-arm64-unsigned.ipa`（52.1 MiB，LiveContainer 优化，SHA256 `27a19dc5…3b115f8`）及各自 `SHA256SUMS-*.txt` 与 `SOURCE-*.txt`。注：首次尝试 `v0.3.0-device.12` 在 `native/smoke.py` 暴露出空目录重启误走 SWR 问题，已通过 PR #12 修复并清理残缺标签后重新四端同源发布。
- **[v0.3.0-device.10](https://github.com/fufh28ncf29/openlist_drive_new/releases/tag/v0.3.0-device.10)**（[发布任务 52754115035](https://github.com/fufh28ncf29/openlist_drive_new/actions/runs/52754115035)，同源提交 `f01c472`）：包含 **Wave 1 + Wave 2 全部成熟组件吸纳**，四端一次全绿并上传共 12 个附件（四份 `SOURCE-*.txt` 均核验为 `f01c472f337d9a8f01be733128362375734aa238`）：`OpenListDrive-Windows-x64-setup.exe`（180.03 MiB，含 FFmpeg 8.1.4 GPL 动态库 + `uosc`/`thumbfast`）、`OpenListDrive-macOS-universal.dmg`（435.20 MiB，含 `uosc`/`ziggy-darwin` 严格签名）、`OpenListDrive-Android-arm64-temporary.apk`（159.37 MiB，含 Jellyfin `media3-ffmpeg-decoder:1.6.1+2` 16 KB 对齐）、`OpenListDrive-iOS-arm64-unsigned.ipa`（52.08 MiB，LiveContainer 延迟 `DriveEngine.framework` + `MobileVLCKit 3.7.3`）及各自 `SHA256SUMS-*.txt` 与 `SOURCE-*.txt`。
- **[v0.3.0-device.9](https://github.com/fufh28ncf29/openlist_drive_new/releases/tag/v0.3.0-device.9)**（[发布任务 52614090186](https://github.com/fufh28ncf29/openlist_drive_new/actions/runs/52614090186)，同源提交 `635ea2a`）：P0-R1 / P0-R2 与 iOS LiveContainer 优化基线版本（12 个附件）。
- [device.7 的发布任务](https://github.com/fufh28ncf29/openlist_drive_new/actions/runs/52575102650) 在 Windows 的迁移工具测试失败，勿把其他平台单独上传的附件当作成套版本。修复后四端重新从同一提交构建。
- Glass 迁移工具对重定向输出明确使用 UTF-8。自动化用 ASCII 默认编码模拟受限终端。Windows 检查输出目录的受保护 DACL 和两个文件的授权主体，Unix 仍检查 0700 / 0600。本地 macOS 隔离目录通过 11 项打包与迁移测试。

### P1-02 独立站点、只读保护和分享

- [Go 检查](https://github.com/fufh28ncf29/openlist_drive_new/actions/runs/52573448007) 在 `2665c50` 通过依赖、格式、单测、竞态、vet 和入口编译。新增 TestStandaloneDAV、TestWebDAVSiteLifecycle 及 TestRemoteBrowseAndRecovery 分享和保护用例。
- [真实内核和浏览器](https://github.com/fufh28ncf29/openlist_drive_new/actions/runs/52574391236) 在 `b9165f7` 通过 TestLinkedCore、TypeScript 检查、3 项真实内核浏览器用例和 27 项模拟场景。新增模拟站点覆盖独立 DAV 登录浏览、分享创建与撤销、目录保护及解除。首次回归发现解除保护后按钮仍禁用，已同步设置与文件页的站点缓存，并校验保存响应和界面状态。
- 切换站点 → 添加 WebDAV 站点。输入完整的 HTTPS 目录地址和账号密码。Go 标准库 net/http 与 encoding/xml 实现 RFC 4918 的目录、内容与文件操作子集和 RFC 4331 配额。复用现有目录缓存、单段 Range、凭据库及任务系统，不经过本机 OpenList。仅回环地址允许 HTTP，不跟随重定向。系统凭据库不可用时仅保持当前会话。单个目录响应上限 16 MiB 和 10 万项，读取失败不替换旧快照。
- 服务与诊断 → 管理站点 → 只读目录。每行填写一个路径，`/` 保护全部。策略作用于当前客户端的当前站点，含上传、文件操作、离线下载目标、同步和分享创建。改策略会取消原会话，已到达上游的请求可能已经生效，先刷新核对。受保护时禁止后台配置写入。服务端仍须配置账号权限。
- 远端 OpenList 在文件菜单选择「分享链接」，支持 1 至 30 天、可选提取码和目录分享。从「排序与显示 → 我的分享」管理本人链接。撤销会删除分享，不删除文件。参考固定 [OpenList 的 sharing.go](https://github.com/OpenListTeam/OpenList/blob/4df9d8dbb9023b534bb9a8763a6da35a6e0e03a9/server/handles/sharing.go) 与 [官方链接模板](https://github.com/OpenListTeam/OpenList/blob/4df9d8dbb9023b534bb9a8763a6da35a6e0e03a9/internal/bootstrap/data/setting.go)，仅调用 AGPL-3.0 上游接口。独立 DAV 和本机内核不生成外链。
- 回退前先撤销不再需要的分享、暂停写入任务并解绑独立 DAV。新策略使用现有 records 表，未变更表结构。旧版不会执行此策略，回退前请先在服务器收紧权限，旧库保留副本。

### P1-02 搜索、容量与 PDF

- [后端检查](https://github.com/fufh28ncf29/openlist_drive_new/actions/runs/52569507739) 在 `d014f41` 通过依赖、格式、Go 单元与竞态测试、`go vet` 和 Linux、Windows x64、macOS arm64 的 sidecar 编译。
- [内核与浏览器](https://github.com/fufh28ncf29/openlist_drive_new/actions/runs/52570282319) 在 `55dc94c` 通过 TestLinkedCore、TypeScript 类型检查、3 项链接真实内核的浏览器测试和 24 项模拟环境测试。新增的搜索、容量和大 PDF 场景使用模拟站点。该提交相对 `d014f41` 只调整了样本与测试日志。
- [首次大文档回归](https://github.com/fufh28ncf29/openlist_drive_new/actions/runs/52569507749) 在两个对象之间填充 140 MiB 空白，首屏 15 秒超时。改用有明确长度的独立 PDF 数据流后，超时和请求上限不变，打开、下一页、上一页共 3 个请求，读取 524,831 字节。此结果不代表所有文档的流量。大量空白、损坏的交叉引用表以及大图可能导致额外读取或超时。
- 在 `backend` 运行 `go test -run TestRemoteBrowseAndRecovery ./internal/runtime`。模拟带 `/private` 基础路径的账号，检查越界路径、分页失效、结果删除、登出与容量返回值。远端检索不写入目录快照，打开时才按现有逻辑更新父目录。
- 在 `frontend` 按下方浏览器步骤运行 `npm test`。切换搜索范围，翻到第二页并打开尚未浏览的文件，检查窄屏和容量对话框。约 140 MiB 的稀疏两页样本验证前后翻页、首段只取一次、每次至多 256 KiB。另测忽略 Range 时停止预览。样本只验证请求行为，PDF.js 仍可能分配较大内存。未实测高分辨率扫描件或四端内存峰值。
- 依赖沿用 [OpenList 固定提交](https://github.com/OpenListTeam/OpenList/tree/4df9d8dbb9023b534bb9a8763a6da35a6e0e03a9) 的 `server/handles/search.go` 和 `fsread.go`（AGPL-3.0，仅调用接口），以及 [PDF.js 5.7.284](https://github.com/mozilla/pdf.js/blob/v5.7.284/src/display/api.js)（Apache-2.0，使用 `PDFDataRangeTransport`）。未引入新二进制或变更数据库结构。
- 站点搜索不可用时切回目录索引，分段不支持时下载原件。回退整个增量可恢复本轮前的代码，保留原有数据库。此阶段的分段读取测试使用模拟站点。

### P1-01 本地验证（Linux x64，基于 `4e3c047` 之上的本轮改动）

- **编译与静态检查**：Go `gofmt -l .` 无未格式化文件，`go mod tidy -diff` 无差异，`go vet ./...` 通过；交叉编译验证 `CGO_ENABLED=0 GOOS=windows GOARCH=amd64 ./cmd/drive-sidecar`、`GOOS=darwin GOARCH=arm64 ./cmd/drive-sidecar`、`go build -tags drive_cgo -buildmode=c-archive ./mobile/cbridge`、`go build -tags openlist_embedded ./mobile` 均通过；前端 `npm run build`（含 `tsc --noEmit` 与 `vite build`）通过。
- **单元、竞态与模拟服务回归**：
  - `python3 -m unittest discover -s packaging -v`：全部通过（含 Python 3.9 语法检查）。
  - `cd backend && go test ./... && go test -race ./... && go test -tags openlist_embedded ./internal/store`：全部包通过（新增 `runtime/admin_test.go` 5 组用例：普通用户与访客 `403` 全拦截、用户 CRUD/16 位权限掩码/CAS/管理员防锁死 `409`/零密码审计、元信息密码不回显与留空保留/显式清除、站点设置敏感项脱敏与安全白名单写守卫、远端边界 `403` 与驱动授权向导/未支持原因）。
  - `cd frontend && npm test`（Chrome + FFmpeg 样片）：21/21 项 Playwright 回归全部通过（新增 2 项 P1-01 用例：远端站点区分、驱动向导与未支持原因、管理员防锁死、新建/复查权限变更/删除用户、元信息密码处理、站点设置脱敏写入及 390px 移动端零横向溢出；以及普通用户界面拦截且零后台请求）。
- **真实内嵌内核联调**：已在 `backend/internal/runtime/linked_test.go` 扩展真实 OpenList v4 内核下 `/sites/local/{me,drivers,users,metas,site-settings}` 的联调断言，由 GitHub Actions `Linked OpenList` 工作流验证（不将模拟服务测试充当真实内核结论）。
- **打包 / 实机**：本轮未重新打包或发布 Release；四端真机与生产远端 OpenList 站点仍标注为 `待实机`。

### 已合并基线 CI 证据（`4e3c047` PR #2、`59512db` PR #1 与 `7d32cab`）

- PR #2（`4e3c047`，P0 全量收口）：[Backend checks](https://github.com/fufh28ncf29/openlist_drive_new/actions/runs/52542269257)、[Linked OpenList](https://github.com/fufh28ncf29/openlist_drive_new/actions/runs/52542269163)（含真实内嵌 OpenList `TestLinkedCore`、3/3 `linked.spec.ts`、19/19 `drive.spec.ts`）全部通过。
- PR #1（`59512db`，P0-03 收口）：[Backend checks](https://github.com/fufh28ncf29/openlist_drive_new/actions/runs/52535060622)、[Linked OpenList](https://github.com/fufh28ncf29/openlist_drive_new/actions/runs/52535060584)、[Media integration](https://github.com/fufh28ncf29/openlist_drive_new/actions/runs/52535060632)、[Platform adapters](https://github.com/fufh28ncf29/openlist_drive_new/actions/runs/52535060626) 4/4 全部通过。
- 早期原生宿主与桌面播放工具基线（`7d32cab`）：[桌面播放工具](https://github.com/fufh28ncf29/openlist_drive_new/actions/runs/52514020656)（覆盖 Windows 与 macOS 样片）、[原生宿主](https://github.com/fufh28ncf29/openlist_drive_new/actions/runs/52514020708)（Windows、macOS、Android JNI、iOS 静态库四项原生宿主检查全部通过）。

### 可复现检查

用 [AGENTS.md](AGENTS.md) 中的命令运行完整检查。单独复核 P1-01 时，从仓库根目录执行以下命令。所有测试均使用合成数据和临时目录。

```sh
python3 -m unittest discover -s packaging -v
(cd backend && go test -race -run TestAdmin ./internal/runtime)
(cd frontend && npm run build && npx playwright test -g "OpenList admin console")
```

[真实内核工作流](.github/workflows/embedded.yml) 固定上游源码后启动隔离服务。联调用例在 [linked.spec.ts](frontend/tests/linked.spec.ts)，相册布局、Glass CFI 书签恢复、跨设备 7 范围同步与 P1-01 后台控制台用例在 [drive.spec.ts](frontend/tests/drive.spec.ts)。保留数据、禁用自动删除、回退到上次可用客户端是实测失败时的优先措施。测试前使用独立配置目录，避免不同版本共用正在写入的 SQLite 文件。

## 接手顺序

先核对 main 和本地修改，按 [恢复手册](docs/P0_RECOVERY.md) 建隔离样例。继续 **P1-03**，先读[按需文件验收说明](docs/WINDOWS_CLOUD_FILES.md)。无设备时优先完善替换式保存、通知丢失和远端版本冲突处理。实机补验 P1-02 时按上方场景记录。设备验收优先 **P0-01**，随后验证 **P0-03** 真实旧库、**P0-02 / P0-04 / P0-05 / P0-06** 及 **P1-01** 实机项。保留上次稳定客户端和原始数据库。需要回退时先撤销未修改的新增资料，挂载单独核对，迁移报告与旧库保存在本机。不要用旧版应用的数据目录做破坏性测试。

架构、第三方复用和交付约束见 [AGENTS.md](AGENTS.md)。运行接口变化见 [API_SPEC.md](backend/API_SPEC.md)，原生联调方式见 [NATIVE.md](docs/NATIVE.md)。