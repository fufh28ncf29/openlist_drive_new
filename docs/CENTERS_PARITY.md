# 四个中心的操作对照与验收

2027-01-02　[device.18](https://github.com/fufh28ncf29/openlist_drive_new/releases/tag/v0.3.0-device.18) 的四端包均由 `f728a20` 构建，包含 PR #15 至 #17 的改动。[发布任务](https://github.com/fufh28ncf29/openlist_drive_new/actions/runs/53163300017) 已核对安装包和校验文件。表中“有入口”描述代码可达性，自动化与真机证据另列。

对照 [Glass 源码](https://github.com/fufh28ncf29/OpenListDrive-Glass/blob/5c914e6d1530fe77a739ac232c4418fc31abea41/LICENSE) 的 Windows 页面、事件处理与 [共享阅读器](https://github.com/fufh28ncf29/OpenListDrive-Glass/blob/5c914e6d1530fe77a739ac232c4418fc31abea41/shared/book-reader/glass-reader.html)。界面和命令在共用的 React 页面实现，业务逻辑在 Go。沿用项目已引入的 [foliate-js 副本](../frontend/public/book-reader/NOTICE.txt)，来自 Glass 的 `shared/book-reader/`，MIT，原引擎文件未改动。OpenList、FFmpeg、mpv 沿用项目既有集成。新增代码未引入第二套数据库或另一份平台专属媒体库。

## 操作入口

| Glass 页面 | New 可执行的操作 | 仍需注意 |
| --- | --- | --- |
| 所有中心 | [添加目录、浏览云端、上级、选择此目录、管理、移除、重新扫描、取消、搜索、临时全盘索引](../frontend/src/centers/SourceTools.tsx) | 全盘来自文件管理已索引内容。移除库仅移除该库及其关联记录，保留云端原件。分组或范围变化时重新查询。 |
| [时光相册](https://github.com/fufh28ncf29/OpenListDrive-Glass/blob/5c914e6d1530fe77a739ac232c4418fc31abea41/windows/src/OpenListDrive.App/Views/PhotosPage.xaml) | [目录库与群晖来源、文件夹与全部照片、日/月/年、拖动时间轴、跳到年月、回忆与月份精选、密度及双指缩放](../frontend/src/centers/PhotoCenterView.tsx) | 当年照片不计入往年今日。默认用已有拍摄时间，缺失时暂用修改时间。群晖来源走 DSM 接口，独立于 OpenList 目录扫描。 |
| [相册操作](https://github.com/fufh28ncf29/OpenListDrive-Glass/blob/5c914e6d1530fe77a739ac232c4418fc31abea41/windows/src/OpenListDrive.App/Views/PhotosPage.xaml.cs) | [按名称、相机或目录搜索，照片、视频、收藏、实况、位置及隐藏筛选，多选、收藏、隐藏、读取 EXIF](../frontend/src/LibraryTools.tsx)。[前后切换、播放、放大、缩小、适应、重置、旋转、下载原件、EXIF、坐标和地图](../frontend/src/Media.tsx) | 地图需明确确认后才将坐标交给 OpenStreetMap。日期标题可批选已加载项，每次最多 1000 项，不为全选拉取后续页。缺 EXIF 需先按需读取。不同系统的外链、实况和 HEIC 解码需逐端验证。 |
| [音乐](https://github.com/fufh28ncf29/OpenListDrive-Glass/blob/5c914e6d1530fe77a739ac232c4418fc31abea41/windows/src/OpenListDrive.App/Views/MusicPage.xaml) | [歌曲、专辑、歌手、文件夹、分组曲目、沉浸歌词、队列、歌单](../frontend/src/centers/MusicCenterView.tsx)。[上/下一首、暂停、定位、随机、顺序、列表循环、单曲循环、歌词源、逐行定位和 250 ms 偏移](../frontend/src/Music.tsx) | 全屏入口覆盖当前曲目、迷你播放器标题和封面及队列当前项。分组先查完整库再分页。按组播放与全部歌曲均从所选曲目向后续载。队列剩余 5 首时按原游标请求下一页，队列页支持定位当前项和失败重试。手动更换队尾会停止原查询的续载。封面优先同名图片及 cover、folder、front 等邻图，再按需读内嵌封面。没有封面资源时显示占位。 |
| [图书](https://github.com/fufh28ncf29/OpenListDrive-Glass/blob/5c914e6d1530fe77a739ac232c4418fc31abea41/windows/src/OpenListDrive.App/Views/BooksPage.xaml) | [全部、电子书、PDF、漫画、文本、书名及作者、书源](../frontend/src/centers/BooksCenterView.tsx)。[文本和在线书的分页、滚动、章节、沉浸、滑动、点击两侧、方向键、书签、进度、章内检索](../frontend/src/Books.tsx) | PDF 沿用专用阅读器。CBR 可归类，当前引擎只直接解码 CBZ 漫画。文本没有跨章全文搜索。[书源导入](../frontend/src/centers/SourceImport.tsx) 支持文件、粘贴、重复与兼容预检，规则兼容不代表网站可访问。 |
| [原版排版](https://github.com/fufh28ncf29/OpenListDrive-Glass/blob/5c914e6d1530fe77a739ac232c4418fc31abea41/shared/book-reader/glass-reader.html) | [目录、全文搜索、沉浸、单栏、双栏、滚动、字体、字号、行距、主题、选区批注、书签、进度](../frontend/src/FoliateReader.tsx)。[本地朗读、复制和导出 Markdown](../frontend/src/ReaderTools.tsx) | 朗读要求设备提供本地语音，笔记导出范围为已加载项。嵌入式 WebView 的文件保存、语音和选区事件需实测。 |
| [影院](https://github.com/fufh28ncf29/OpenListDrive-Glass/blob/5c914e6d1530fe77a739ac232c4418fc31abea41/windows/src/OpenListDrive.App/Views/CinemaPage.xaml) | [全部已选目录、电影、剧集、动漫、个人视频、片名及原文件名、精选、立即播放、详情、选集、继续观看、未看、已看、收藏筛选](../frontend/src/centers/CinemaCenterView.tsx) | 跨目录浏览时回到具体目录执行扫描与写回。继续观看只显示未完成且未标为已看的记录。精选优先最近续看，详情默认上次文件。按季与集名查询仅筛选已加载项，筛选不会切换当前操作文件。 |
| [影片管理](https://github.com/fufh28ncf29/OpenListDrive-Glass/blob/5c914e6d1530fe77a739ac232c4418fc31abea41/windows/src/OpenListDrive.App/Views/CinemaPage.xaml.cs) | [命名与刮削、TMDB/Bangumi 等来源设置、手动匹配片名/年份/外部 ID、编辑锁定、标记已看、补齐 NFO 和海报](../frontend/src/Cinema.tsx) | 命名预演显示来源与冲突，可单独补资料或整组跳过。个人视频不开放在线匹配，已有海报无需探测视频。写回需明确点击。手动候选依赖在线服务，未验证真实密钥。 |

## 阅读中心 · P1-08 追加

- [搜书](../frontend/src/centers/BookSearch.tsx) 默认勾选已加载、已启用且规则兼容的前 8 个来源。展开书源列表调整范围。只有点击搜索才会发送关键词，同时最多请求 4 个来源，支持停止、失败重试、相关度或来源数排序。按规范化的书名和作者合并，未提供作者时同名结果仍可展开逐个试读。
- 选中结果，可在来源之间切换，点击试读首章才会请求目录和首章。试读最多显示 1800 个字符，预览不写入书架或阅读进度。订阅与检索是独立操作。已有目录缺项、出现重复 ID 时，更新任务保留原目录。
- [书架](../frontend/src/centers/BooksCenterView.tsx) 提供列表和网格。在读按保存时间倒序，追更只列订阅，显示上次同步的章节信息。打开订阅书籍的目录后手动检查更新。更换试读来源不会迁移已订阅书籍的进度。
- [文本与在线阅读](../frontend/src/Books.tsx) 支持目录按标题筛选、倒序、跳转和加载更多。翻页、滚动或换章后停留 1.6 秒自动保存，隐藏及退出时尝试提交，仍使用版本条件。保留手动保存和关闭自动保存的选项。已有原版 EPUB 定位时避免用文本偏移覆盖。设备进程突然终止仍可能来不及保存。
- [书源规则样例](../backend/internal/media/books/rules_test.go) 覆盖级联 class、id、tag、结果排除、负下标倒序、节点自身文本、相对地址和带括号标题的清理。正文提取返回净化后的文本。仅支持声明式子集，缺少搜索部分的规则片段不能直接作为完整书源导入。
- 浏览器样例使用两份模拟结果和试读响应。另有同一目录中的 TXT 跳章、自动保存和重开场景。尚无真实书源可用率统计，未覆盖离线整本阅读、正文失败自动换源与系统级后台朗读。

## 四中心回归 · 2027-01-02

| 场景 | 如何检查 | 证据边界 |
| --- | --- | --- |
| 书源导入 | 空书架打开书源管理，粘贴含兼容、重复、脚本的 3 项数组。确认只预选兼容的新地址。修改文本后旧报告失效。 | [Go 规则样例](../backend/internal/media/books/rules_test.go) 直接解析 HTML 和 JSON 响应，检查搜索、目录、清理、站外链接与资源限制。[路由测试](../backend/internal/runtime/collection_test.go) 确认预检不写入。未调用第三方书站。 |
| 跨页续播 | 同一文件夹放两首合成静音音频，组内请求限制为每页 1 首。点播放全部，不滚动，等待追加，打开队列定位首曲。 | 覆盖队列追加与单音频元素。手动换队尾会结束原游标，尚未验证系统后台续播、过期游标恢复与万首长听。 |
| 剧集筛选 | 合成两季三集，在第 2 季输入集名。当前文件和匹配结果分开显示。 | 仅验证已加载集的筛选、选择状态与 390 px 布局。真实影片继续播放依赖平台解码、进度与文件可用性。 |
| 相册选择 | 254 张模拟照片加载第二页、滚回首屏，检查首次缩略图请求未重复，按日期选择并取消，再收藏单张。 | 同组只选择已加载项。屏幕滚动、网络用量与真实 NAS 验收仍按下文实测。 |

## 音乐及影院回归 · PR #17

| 场景 | 自动化覆盖 | 尚未验证 |
| --- | --- | --- |
| 长曲库 | [浏览器测试](../frontend/tests/drive.spec.ts) 通过接口样本构造 100 + 45 条，核对第 18、77、98、145 首。切至 390 px 后查看第 104 首和首行，同时检查渲染的行数低于 55 | 用户设备上第 17 首以后的空白未在旧版真机复现。样本没有 145 个真实音频文件 |
| 沉浸播放 | 以静音 WAV 暂停在第 3 秒，点击当前行、标题、封面和队列当前项，检查单音频元素、位置与窄屏溢出 | 各平台系统媒体会话、锁屏和蓝牙 |
| 影片命名 | [目录测试](../backend/internal/runtime/cinema_test.go) 验证锁定值和 NFO 命名，保留字幕后缀。目标字幕重名时整组跳过，其他组照常处理。仅更新资料不会改名 | 真实站点权限、限速和重命名失败的补偿结果 |
| 匹配决策 | [模拟 TMDB](../backend/internal/transport/httpapi/cinema_resolve_test.go) 区分电影、剧集，隔离缺年份候选，检查简介、海报地址与外部 ID | 真实密钥、提供方响应和地区差异 |

## 数据、流量和界面

- [文件目录表](../backend/internal/store/catalog.go) 与 [扩展记录](../backend/internal/store/records.go) 都在同一个 `drive.db`。文件 ID、版本、目录索引为共享基础。相册、书签、影片和播放进度仍有各自的扩展记录。按站点与库隔离，缩略图 JPEG 是能清理的缓存文件。
- [目录扫描](../backend/internal/index/index.go) 逐页发布，完整枚举成功后才清理过期记录。[相册增量扫描](../backend/internal/transport/httpapi/photo_scan.go) 不逐张下载原图。首批照片不等到固定数量。选择照片读 EXIF，或在“管理目录”明确启动完整元数据任务。音乐标签、EPUB 资料与电影侧车仍需独立读取。
- [预览请求](../backend/internal/transport/httpapi/preview.go) 随可见范围发起和取消，缓存键含身份、版本和像素边长。动态生成最多两项，定期检查磁盘用量，超过 256 MiB 时清到约 224 MiB。普通模式可能按需读取可见原图。管理目录里的“相册省流浏览”限制单次照片预览读取为 128 KiB，关闭自动视频截帧，代价是部分文件没有小图。
- [相册查询](../backend/internal/transport/httpapi/photo_window.go) 复用一个已排序快照。同一相册切换筛选时直接使用内存中的有序记录。扫描中将已提交的增量按 ID 合并，首读、换库、扫描收尾和手动更改后重新读取。缩小网格可复用同一身份和版本下较大的 JPEG，命中缓存的请求不用排队等待远端读取。重排时用文件对应的相册条目 ID 找回滚动位置。内存命中的缩略图跳过冷请求延时。
- 联网补词默认关闭。歌词面板明确确认后，优先本地歌词，无结果再向 LRCLIB、网易云或 QQ 音乐发送歌曲查询信息。未用真实曲库向外部服务发请求。
- 四端复用一套页面。主操作保留添加目录，低频操作归入来源管理。触控按钮增大，焦点环和减少动态效果生效。是否比 Glass 更顺手需保留同设备对照，不能用构建成功代替。

## 可重复验收

在 backend 运行 `DRIVE_LARGE_ALBUM=1 go test -v -run 'TestLargeAlbumBeforeLastPage|TestVisiblePreviewUsesProviderAndDisk|TestLitePreviewNeverRetriesFullOriginal' ./internal/runtime`。在 frontend 按 [联调工作流](../.github/workflows/embedded.yml) 安装依赖，执行 `npm run typecheck` 和 `npm test`。浏览器样本由 [fixture.mjs](../frontend/dev/fixture.mjs) 提供。

### device.16 发布验证

- [Go 性能回归](https://github.com/fufh28ncf29/openlist_drive_new/actions/runs/53150808162) 连续阻塞第 2、3 页。约 313 ms 时已可查到首批 1,000 条，第二批合并并返回首屏用时约 3 ms，已可查 2,000 条。两万项枚举读取原图 0 次，热查询返回 2,000 条约 35 ms。
- [浏览器和内核联调](https://github.com/fufh28ncf29/openlist_drive_new/actions/runs/53150808175) 使用 254 张样本，添加到首张可见图片解码约 819 ms，滚回顶部重新解码约 185 ms。样本不包含真实 NAS、弱网或手机帧率。
- [四端打包任务](https://github.com/fufh28ncf29/openlist_drive_new/actions/runs/53150808196) 完成，安装包、来源和校验文件共 12 项。Windows 启动回归和修复见 [PR #16](https://github.com/fufh28ncf29/openlist_drive_new/pull/16)。

### [PR #15](https://github.com/fufh28ncf29/openlist_drive_new/pull/15) 的自动化结果

测试提交 [f9b687c](https://github.com/fufh28ncf29/openlist_drive_new/commit/f9b687c37c5ee322de9b94edd3f02db1b937338f)，以下时间是一次 CI 样本，不代表 NAS 网速或四端设备承诺。

| 测量 | 观测值 | 边界 |
| --- | --- | --- |
| [后端模拟站点](https://github.com/fufh28ncf29/openlist_drive_new/actions/runs/52992794173) | 故意卡住第 2 页，约 330 ms 时已可查询 1,000 项，首屏取 100 条 | 从发起扫描算起，测的是接口，不含图像解码 |
| 增量枚举与热查询 | 共 20,000 条，原图读取 0 次。热查询 20 页共 2,000 条约 38 ms | 只统计枚举，浏览所需的预览请求另计。连续分页复用排序快照 |
| [Chromium 实际解码](https://github.com/fufh28ncf29/openlist_drive_new/actions/runs/52992794191) | 测试目录 254 张，从点击添加到首个可见图解码 840 ms。滚回顶部到缓存图解码 201 ms | 本地模拟文件，含浏览器自动化等待。不是两万张真实照片滑动帧率 |
| 端到端回归 | 官方 OpenList 主机 3 项、隔离样本 32 项通过 | 包括海报不探测视频、真实多页 TXT 重开非首页、列表与播放条封面、模拟在线歌词随时间切换、来源及分组入口、390 px 横向溢出检查 |
| [平台适配](https://github.com/fufh28ncf29/openlist_drive_new/actions/runs/52992794199) 与 [媒体集成](https://github.com/fufh28ncf29/openlist_drive_new/actions/runs/52992794172) | Windows、macOS Intel、Ubuntu 的适配检查和媒体工作流通过 | 无四端签名、构建、安装或真实账号测试 |

本轮曾复现目录收尾长事务超时、封面层截获队列按钮、已有海报仍请求缩略图、模式切换后读书进度回首页。对应测试和修复已合入主分支。

## 实机验收和回退

1. 低带宽 NAS 放入至少两万张混合媒体，记录首个可用目录、首张解码、持续快滑和回滚的请求字节、缓存命中率与掉帧。用空缓存和热缓存各跑一遍。普通与省流模式分别测量。
2. 依次阻塞相册第 2 页和第 3 页，添加另外三个中心并播放、阅读，取消相册后重启。确认已发现的内容仍可用，原文件无变化。覆盖同站点重叠目录、多站点、断网和登出。
3. 用设备上的真实文件核对封面变更、时间偏移、歌词服务失败、CBZ 和 EPUB 批注、离线语音、后台锁屏、播放器及触控手势。保留四端截图和测量记录。
4. 保留旧客户端与数据备份。回退本组提交即可撤销页面和路由，未新增数据库迁移。清理预览缓存不需要删除 drive.db，已写回云端的操作需按原文件备份恢复。
