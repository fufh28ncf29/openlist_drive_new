# OpenList Drive · Go 后端架构

**阶段 1 / 待确认** · [接口契约](API_SPEC.md) · [Glass 基线 0e8eb23](https://github.com/fufh28ncf29/OpenListDrive-Glass/tree/0e8eb23b52b2b2799902b077e7a5ee1cc6cdbfa6)

新仓库只维护一个 Go module。桌面独立进程与移动进程内库共用同一个 Runtime、应用服务、SQLite 迁移及 HTTP/WS 路由。TypeScript 调用同一份契约。Tauri 和移动宿主只传启动信息、授权目录句柄及生命周期通知。无 Kotlin Multiplatform、端侧业务 SDK、UI、虚拟盘挂载或音视频渲染。旧仓库保留供对照。

## 1. 现状与归并

以下以限定源码为依据。数据库有表只能证明已有存储设计，不能证明每端都有完整功能。未读取界面、遍历旧路由或核验运行包。v1 是目标清单，新增的安全、任务和迁移约定均待实现。

|核对位置|旧职责或分歧|新唯一归属|
|---|---|---|
|shared-core 的 OpenListPath、DriverCapabilityMatrix、IgnoreRuleMatcher、ConflictResolver|路径规范、NTFS 名称、流代理、忽略规则、冲突副本|files 管路径与驱动能力，sync 只处理规则和三方差异|
|OpenListClient.swift / .cs|登录、用户、列表、查找、写入、存储管理重复。Swift 另有复制任务查询，C# 有存储更新|openlist 内部一个客户端，统一分页、代理、鉴权及远端任务轮询|
|两端 OpenListProcessManager|均启动 server --data … --log-std，管理初始管理员、端口和停止|kernel 进程内链接固定版本内核，消除额外 openlist 子进程和命令行密码|
|mobile/ios/Core/drive_boot.go|容器换址、启动期 log.Fatal、受限内存|kernel/ios 保留守卫，移动业务仍调用 Runtime|
|shared/sqlite-schema-v1.sql、MetadataDatabase.swift / .cs|重复目录与同步记录。Swift 有 photo_sources / photo_assets，Windows 有 gallery_settings / gallery_metadata、library_scopes、media_enrichment、asset_tags、playback_progress|store 统一迁移，index 管文件身份，photos 仅扩展资产关系|
|engine-go/internal/db 的 store、driver_*、local_writer、native_import、app_store 等|glass-engine.db 与 metadata.db 分开，已有 WAL、跨设备变更和部分原生快照导入。ImportNativeSnapshot 仅接收设备、范围及影院设置|沿用 Go 存储语义，补齐旧表转换，停用旧写入器|
|MediaSidecarMatcher、CentersEngine、TrackSelector、LrcParser、MediaQueueEngine|照片配对、NFO、书籍分类、歌词、音轨字幕、队列和滞后事件过滤|单一 media 规则层，四个领域共用 index|
|RcloneAutoTuner、RcloneMountManager.swift、RcloneMountProcess.cs、MediaSidecarGeneratorService.swift 中的工具调用|旧挂载参数和缓存调优、视频抽帧探测及旁车上传|tools 只管可用性、资源、子进程和退出码。只迁移适用的传输调优，丢弃 mount/VFS 参数|
|NasModels、NasProtocols、EndpointRouter、SecureCredentialVault|端点选择、退避、容器路径、OTP、删除语义、下载去重与凭据抽象|nas、transfer、secrets。端侧密钥库只作秘密存取适配|

KMP 的 NativeExports 字符串桥由版本化 JSON 取代。布局和视觉令牌不迁进 Go。纯 Go 指业务代码与服务边界，iOS 系统 SQLite 和移动导出仍需要 CGO。

## 2. 计划目录

```text
backend/
  ARCHITECTURE.md
  API_SPEC.md
  go.mod
  cmd/drive-sidecar/       桌面 main，父进程管道与退出
  mobile/                  gomobile 绑定，CGO 导出薄桥
  internal/
    runtime/               组装、实例锁、健康与优雅停止
    transport/httpapi/     路由、鉴权、DTO 与范围请求
    transport/events/      WS、游标与重放
    kernel/                OpenList 嵌入、启动保护、版本适配
      ios/                 容器预检和 Apple 启动守卫
    openlist/              本机和远程站点客户端、驱动能力
    secrets/               凭据引用与宿主安全存储
    store/                 database/sql、驱动选择、事务与旧库导入
      migrations/          内嵌 SQL，按版本顺序执行
    files/                 文件操作、分享、历史、回收
    index/                 目录快照、分页、检索、增量扫描
    jobs/                  持久任务、幂等、取消与恢复
    sync/                  目录同步、冲突、跨设备元数据
    transfer/              上传、下载、续传、离线下载
    media/                 旁车、元数据、轨道选择与进度
      photos/              时间轴、实况配对、标签
      cinema/              命名计划、匹配、刮削与写回
      music/               队列、歌单、歌词
      books/               目录、书源、书签与批注
    nas/                   DSM、容器、qBittorrent、Tailscale
    tools/                 Rclone、FFmpeg、ffprobe 调度
    diagnostics/           脱敏日志、诊断导出与缓存统计
  testdata/                合成旧库、协议样本和冲突用例
```

入口 → Runtime → HTTP/WS → 领域服务 → 存储和外部适配器。领域包不依赖 HTTP、移动绑定或 Tauri。按用例定义小接口，禁止通过回调再走一套原生业务。异步操作归 jobs，WebSocket 仅传已提交的状态。

## 3. 两种交付，一个服务

|目标|启动与退出|SQLite|
|---|---|---|
|macOS / Windows|每个 OS/架构一份单文件 sidecar，内嵌迁移和 OpenList。继承管道回传连接参数，父管道关闭或收到退出信号时排空任务|目标使用 modernc.org/sqlite，内核适配与应用共用已注册驱动，分别打开库|
|iOS / LiveContainer|gomobile / CGO 进程内串行 Start，返回连接参数。Suspend 保存检查点，Resume 重校验，Stop 释放引用|沿用 openlist_embedded 和系统 sqlite3，不重复链接 SQLite|
|Android|gomobile AAR 进程内使用同一 Start / Suspend / Resume / Stop|复用内核已注册 sqlite 驱动，缺失时明确报错|

- 单实例锁绑定数据目录。先预检、打开应用库和回环监听，再异步启动内核。HTTP 就绪与内核就绪分开。内核失败仍可查看诊断和使用远端站点。内核内部端口与统一 API 隔离，只绑定回环，绝不向调用方转发管理员口令。
- iOS 先 SetConfigData，再串行 DriveInit。保留 drivePrepare 的绝对路径、写探测和原子替换。仅修复生成的 data.db、temp、bleve、log/log.log 旧沙盒路径。目标旧库缺失或配置坏时停止初始化并保留原件。沿用 GOMAXPROCS(2) 和 128 MiB 软限制，二者作用于整个 Go 运行时。
- driveGuard 仅处理启动协程内同步退出，保留固定阶段标签、回调解绑、失败恢复退出钩子。不能捕获别的协程或原生崩溃。内核全局状态不支持安全重入时要求宿主重启，禁止在同一进程重复 Init。
- 业务 API 仅监听 127.0.0.1 随机端口。启动密钥只经宿主私有通道交付，校验 Host、Origin 和令牌，禁止通配跨域及带令牌 URL。宿主登记受权根目录，API 不接受任意本机路径。移动端不承诺进程被挂起后继续运行。
- 单文件指 Go 服务自身。Rclone、FFmpeg、ffprobe 为可选外部工具，固定可信路径和参数模板，不拼 shell，不提供命令执行接口。限制并发、输出体积、临时空间和超时。取消时回收进程树。移动端不可启动时走 Go 传输、现有旁车和内置可读元数据，缺少能力返回明确错误。无挂载或播放器调用。

## 4. 单一索引与迁移

1. 每个本地配置目录一份 drive.db，站点按 siteId 隔离。OpenList 自有 data.db 仅由内核管理。缩略图与下载临时文件落盘，库内只留引用和校验信息。单写队列、短事务、WAL、外键和有限忙重试。禁止跨网络调用持有事务。
2. files 以不可变 fileId 作关联键，站点内规范路径唯一，保留原始名称及大小写语义。旧 ComputeStableFileID 含路径和大小等可变值，只用作迁移别名。应用内改名保留 ID，外部变化缺乏可靠身份时不按相同大小合并。目录、相册、媒体范围、收藏、进度均复用该键。
3. 先只读探测旧库及版本，用 SQLite 一致快照备份含 WAL 的数据。映射 metadata.db、glass-engine.db 的旧路径及账号到明确站点。来源不明或同键冲突列入报告，禁止猜测归属。按来源指纹、表和旧主键记录导入进度。导入暂存库，校验计数、外键和完整性后关闭连接、完成检查点并切换。失败继续用原库对应的旧版本，重试不重复。凭据另行授权，挂载表不迁移。
4. 目录按扫描代次写暂存集，所有页成功后发布新快照。中断、旧任务迟到、远端超时均不得删掉上次成功数据。相册按站点、同目录、同名主干跨页配对 HEIC/JPEG + MOV，有双方内容标识则必须匹配，歧义保留独立资产。配对只折叠相册显示，文件索引保留两项。时间轴按拍摄时间和 ID 稳定翻页，缺失时用修改时间。
5. 目录同步使用上次成功锚点比较两侧，支持忽略规则、单向和双向。两侧均改变默认保留副本，删除须有完整快照与明确策略。传输在临时文件完成长度和可用哈希验证后提交，续传先验版本与 Range。离线提交超时先对账，避免重复下发。跨设备元数据沿用 LocalWriter 的事务 outbox，回放和导入不再发布。跨设备不共享本机路径、令牌或 SQLite 文件。
6. 自摄内容默认只读同名 NFO、海报和本地探测。影视整理先解析并预览重命名，确认后连同旁车改名，再刮削并按授权写回。失败有逐项结果和补偿记录，不假定云端有跨文件事务。豆瓣、IMDb 等免密钥来源为可选适配，限流或不可用时保留已有数据。

## 5. 确认后验收顺序

先验证内核在两种入口下的链接、SQLite 注册与守卫，再按存储与事件 → 文件 → 任务与同步 → 媒体和 NAS 递增实现。每批使用 go test ./...，支持的平台补 go test -race ./...。按接口表核对路由、鉴权、JSON 和推送，使用临时 SQLite、假站点和工具替身覆盖断网、重复请求、进程中断、跨页配对、迁移回滚和重放。另需真实桌面与移动宿主验证，不以 Go 单测替代。此阶段不生成代码或安装包。
