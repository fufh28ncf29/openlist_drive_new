# OpenList Drive · 本地 API v1

**待确认的目标契约** · [架构、迁移及构建边界](ARCHITECTURE.md)。这是新后端的完整 v1 提案，不声明与未审阅的 Glass 路由逐条兼容。四端使用同一协议，无平台专用业务路由。下列方法及事件为白名单。

## 1. 传输约定

- 宿主私有启动结果 Bootstrap，非 HTTP 接口。baseUrl 形如 http://127.0.0.1:49152/v1，wsUrl 形如 ws://127.0.0.1:49152/v1/events。每次启动生成新 instanceId 和随机令牌。除允许来源的 CORS 预检、WS 握手外均要求 `Authorization: Bearer <token>`，含下载和 Range。只接受绑定的 Host 与端口，校验宿主明确登记的 Origin，无 Origin 的原生客户端仍需鉴权。禁止 URL 令牌、Cookie 鉴权、任意代理及原始日志回传。
- 路径均相对 /v1，花括号为 URL 编码的 ID。GET 输入是查询参数，DELETE 无请求体，其他方法默认 UTF-8 JSON。数组查询重复同名键。PATCH 省略字段保持原值，显式 null 仅用于可空字段。JSON 拒绝未知请求字段，响应可增加字段。默认请求上限 1 MiB，字节流及下方 /profile 系列例外。
- 表内输出 T 表示 HTTP 200 的 Success<T>，标有 201 为创建，202 表示任务已持久化，未保证完成。Bytes 为裸字节流，断点返回 206 和 Content-Range，范围错误 416。OPTIONS 预检成功 204。响应带 X-Request-Id，包含私人数据时 Cache-Control 为 no-store。
- 所有 POST 必传 Idempotency-Key，按实例所属配置、站点、方法和路径隔离，同键同内容 24 小时复用原结果，同键异内容 409。WS 票据每次用新键，已消费不重新签发。资源带 rev 时 PUT/PATCH/DELETE 需 If-Match，首次 PUT 用 If-None-Match: *，过期 412，缺失 428。动作存在 rev 字段时显式传入预期版本。分片以 offset 和哈希代替 If-Match。任务结果以查询为准。
- 页大小 1–200，默认 60。cursor 绑定过滤条件、排序、站点与快照。末页 next=null，快照失效 410 后从第一页重查。路径为站点内绝对路径，禁止越根、NUL 和二次解码。Local 仅引用宿主预先授权根下的相对路径，须校验符号链接与重解析点。秘密字段仅写，任何响应、错误、事件和导出均不得含上游密码、上游令牌或带签名上游地址。
- 错误使用 Failure。400 invalid_request，401 unauthorized，403 forbidden，404 not_found，405 method_not_allowed，409 conflict / stale_plan / duplicate_pending / restart_required，410 cursor_expired / expired，412 revision_mismatch，413 too_large，415 unsupported_media，416 invalid_range，422 validation_failed / capability_unavailable，428 precondition_required，429 rate_limited，500 internal，502 upstream_failed，503 not_ready / offline，504 timeout。仅 retryable=true 可退避重试，先复用原幂等键。批量部分失败查询 Job 和 Result，不能把 202 当作全部成功。

### 结构记法

下方为 JSON 类型简写。str 字符串，bool 布尔，int 安全整数，num 有限数，obj 任意 JSON 对象（只用于指定扩展）。ID、Rev 为非空字符串，U 为非负十进制整数字符串（字节、游标序号等），Time 为含时区的 RFC 3339 字符串，毫秒为 int。? 在键后表示可省略，在类型后表示可为 null。[] 为数组，& 合并字段，/ 分隔引号内枚举值，- 表示无输入。Map<T> 为字符串键对象。默认 ID 仅在当前配置有效，实体外键须验证站点。

```text
Bootstrap = {baseUrl:str,wsUrl:str,instanceId:ID,token:str,apiVersion:"v1"}
Success<T> = {requestId:ID,data:T}
Failure = {requestId:ID,error:Problem}
Problem = {code:str,message:str,retryable:bool,field?:str,retryAfterMs?:int}
Ok = {ok:bool}
PageQ = {cursor?:str,limit?:int}
Page<T> = {items:T[],next:str?,snapshot:ID}
Ref = {id:ID,rev:Rev}
SiteQ = {siteId:ID}
Path = {siteId:ID,path:str}
Local = {rootId:ID,relative:str}
Target = {remote:Path} or {local:Local}
Artifact = {id:ID,name:str,mime:str,size:U,expiresAt:Time}
Ticket = {ticket:str,expiresAt:Time}
```

## 2. 实例、站点与配置

|方法与路径|输入|输出|语义|
|---|---|---|---|
|GET /status|-|Status|启动阶段、工具和可用能力|
|GET /roots|-|Root[]|宿主授权目录，不泄露物理路径|
|POST /events/tickets|-|201 Ticket|一次性，30 秒内消费|
|GET /kernel|-|Kernel|本机内核独立健康状态|
|POST /kernel/actions|KernelAction|202 Job|控制本机内核，拒绝不安全的重复初始化|
|GET /settings|-|Settings|本地设置|
|PATCH /settings|SettingsPatch|Settings|更新资源限制与默认站点|
|POST /config/export|-|202 Job|规划中，导出脱敏配置到临时制品|
|POST /config/import|Import|202 Job|规划中，完整配置预检与导入|
|POST /migration/inspect|Legacy|202 Job|只读识别旧库与归属冲突|
|POST /migration/apply|PlanRef|202 Job|备份、转换与完整性检查|
|GET /sites|-|Site[]|本机、远端 OpenList 与独立 WebDAV|
|POST /sites|SiteInput|201 Site|建立连接配置|
|GET /sites/{siteId}|-|Site|详情|
|PATCH /sites/{siteId}|SitePatch|Site|换地址须重新授权|
|DELETE /sites/{siteId}|-|Ok|仅解绑，无远程删除，有活动任务则冲突|
|POST /sites/{siteId}/login|Login|Account|凭据入安全存储|
|POST /sites/{siteId}/logout|-|Ok|清除会话|
|GET /sites/{siteId}/me|-|Account|当前身份与权限|
|PUT /sites/{siteId}/password|Password|Ok|修改当前账号密码|
|POST /sites/local/restore|BackupMount|201 Storage|仅在本机添加单个已选挂载，重名返回 409|
|GET /sites/{siteId}/drivers|-|Driver[]|驱动参数及代理能力|
|GET /sites/{siteId}/storages|PageQ|Page<Storage>|列举存储（仅本机管理员）|
|POST /sites/{siteId}/storages|StorageInput|201 Storage|新增存储（仅本机管理员）|
|GET /sites/{siteId}/storages/{id}|-|Storage|脱敏详情（仅本机管理员）|
|PUT /sites/{siteId}/storages/{id}|StorageInput|Storage|未提交的秘密保留（仅本机管理员）|
|DELETE /sites/{siteId}/storages/{id}|-|Ok|移除配置，保留远端文件（仅本机管理员）|
|GET /sites/{siteId}/users|PageQ|Page<AdminUser>|列举用户，不含密码（仅管理员）|
|POST /sites/{siteId}/users|UserInput|201 AdminUser|新建普通用户（仅管理员）|
|GET /sites/{siteId}/users/{id}|-|AdminUser|用户详情（仅管理员）|
|PUT /sites/{siteId}/users/{id}|UserInput|AdminUser|更新用户与 16 位权限，需 If-Match（防锁死管理员）|
|DELETE /sites/{siteId}/users/{id}|-|Ok|删除普通用户，需 If-Match（禁止删管理员/访客/当前账号）|
|GET /sites/{siteId}/metas|PageQ|Page<AdminMeta>|列举路径元信息，不回显密码（仅管理员）|
|POST /sites/{siteId}/metas|MetaInput|201 AdminMeta|新建路径元信息（仅管理员）|
|GET /sites/{siteId}/metas/{id}|-|AdminMeta|路径元信息详情（仅管理员）|
|PUT /sites/{siteId}/metas/{id}|MetaInput|AdminMeta|更新路径元信息，需 If-Match（省略密码保持原值）|
|DELETE /sites/{siteId}/metas/{id}|-|Ok|删除路径元信息，需 If-Match（仅管理员）|
|GET /sites/{siteId}/site-settings|-|SiteSettingsSnapshot|站点设置快照，私密项自动脱敏并标明只读原因（仅管理员）|
|PUT /sites/{siteId}/site-settings|{items:SiteSettingUpdate[]}|SiteSettingsSnapshot|保存安全白名单站点设置，需 If-Match（敏感/只读项返回 422）|
|GET /sites/{siteId}/index|-|IndexProgress|查询 OpenList 内置全站索引状态与已索引对象数（仅管理员）|
|POST /sites/{siteId}/index|{action:"build/update/stop/clear",paths?:str[],maxDepth?:int}|IndexProgress|触发 OpenList 内置全站索引重建、增量更新、停止或清空（仅管理员）|
|GET /sites/{siteId}/archive-extensions|-|str[]|查询当前 OpenList 内核支持在线解析的压缩包后缀列表（仅管理员）|

```text
Status = {instanceId:ID,version:str,apiVersion:"v1",ready:bool,seq:U,kernel:Kernel,capabilities:Map<bool>,tools:Tool[]}
Kernel = {state:"starting/ready/stopping/stopped/failed",stage:str,version?:str,problem?:Problem}
KernelAction = {action:"start/stop/restart"}
Root = {id:ID,label:str,writable:bool}
Settings = {rev:Rev,defaultSiteId:ID?,parallel:int,cacheBytes:U,logLevel:"error/warn/info/debug"}
SettingsPatch = {defaultSiteId?:ID?,parallel?:int,cacheBytes?:U,logLevel?:"error/warn/info/debug"}
Import = {source:Local,mode:"inspect"} or {mode:"apply",plan:PlanRef}
Legacy = {sources:Local[],siteMap:Map<ID>}
PlanRef = {planId:ID,rev:Rev}
Site = Ref & {name:str,kind:"embedded/remote/webdav",readOnlyPaths:str,baseUrl:str?,online:bool,authenticated:bool}
SiteInput = {name:str,kind:"embedded/remote/webdav",readOnlyPaths?:str,baseUrl?:str}
SitePatch = {name?:str,baseUrl?:str,readOnlyPaths?:str}
Login = {username:str,password:str,otp?:str} or {token:str}
Password = {oldPassword:str,newPassword:str}
Account = {id:ID,username:str,role:"admin/guest/general",admin:bool,basePath:str,permissions:str[]}
Driver = {name:str,proxyStream:bool,webdavProxy:bool,fields:Field[],writable?:bool,restorable?:bool,supported?:bool,reasonCode?:str,unsupportedReason?:str,guide?:DriverGuide,common?:DriverField[] or null,additional?:DriverField[] or null}
DriverField = {name:str,type:str,required:bool,default:str,options:str,help?:str}
DriverGuide = {category:str,authMode:str,summary:str,steps:str[]}
Field = {name:str,type:"text/number/bool/secret",required:bool}
StorageInput = {driver:str,mountPath:str,enabled:bool,options:obj,secrets?:Map<str>}
Storage = Ref & {driver:str,mountPath:str,remark?:str,enabled:bool,options:obj,status:str,system?:bool,managed?:bool,imported?:bool}
AdminUser = Ref & {username:str,role:"admin/guest/general",basePath:str,disabled:bool,permission:int,permissions:str[],otp:bool}
UserInput = {username:str,password?:str,basePath:str,disabled:bool,permissions:str[]}
AdminMeta = Ref & {path:str,hasPassword:bool,passwordSub:bool,write:bool,writeSub:bool,hide:str,hideSub:bool,readme:str,readmeSub:bool,header:str,headerSub:bool}
MetaInput = {path:str,password?:str,clearPassword?:bool,passwordSub:bool,write:bool,writeSub:bool,hide:str,hideSub:bool,readme:str,readmeSub:bool,header:str,headerSub:bool}
SiteSetting = {key:str,value:str,type:str,options?:str[],group:str,help?:str,writable:bool,redacted?:bool,readonlyReason?:str}
SiteSettingsSnapshot = {rev:Rev,items:SiteSetting[]}
SiteSettingUpdate = {key:str,value:str}
IndexProgress = {enabled:bool,objCount:int,isDone:bool,lastDoneTime?:str,error?:str}
```

capabilities 固定键包含 localKernel、systemSQLite、range、rclone、ffmpeg、ffprobe、trash、versions、remoteLyrics、bookSources、nas、desktopMounts、cloudFiles。Storage 的 mountPath 仅指 OpenList 内部虚拟目录。options 仅允许驱动声明的非秘密字段。远端连接默认 HTTPS，回环和获明确授权的局域网站点除外。重定向不得将认证头跨源转发。

本机与显式切换后的远端管理员站点均支持驱动查看、存储管理（列表、新建、编辑、启停、移除、`POST /v1/sites/{siteId}/storages/reload` 全部重载）、`GET /v1/sites/{siteId}/offline-tools` 动态离线工具列表、`GET /v1/sites/{siteId}/archive-extensions` 压缩包后缀列表、`GET/POST /v1/sites/{siteId}/index` 内置 Bleve 全站索引控制及官方备份恢复；仅系统托管的 `/本机文件`（`system: true`）受保护不可覆盖或删除。修改和移除需 If-Match，移除只解绑并清理目录索引。上游保存凭据，前端响应不返回密码、任意 addition 或驱动错误文本。loaded 表示驱动已加载，连接在实际打开目录时验证。对非系统挂载均可 PUT `{"enabled":bool}` 切换状态或调整 `cacheMinutes`，仍需 If-Match。

影院刮削 `providers` 现支持 `tmdb`、`bangumi`、`douban`、`imdb`（个人自摄库继续严禁外查；`tmdbApiKey` 仅写不回显并以 `hasTmdbKey` 标识）。音乐歌词 `GET /v1/music/tracks/{id}/lyrics?source=` 现支持 `auto`（仅本地优先）、`sibling`、`embedded`、`lrclib`、`netease`（双语翻译）、`qq`（双语翻译）与 `online`（按序回退）。图书中心支持 `.txt/.md/.epub/.pdf/.mobi/.azw3/.kf8/.fb2/.cbz`，其中 EPUB/MOBI/AZW3/KF8/FB2/CBZ 默认由内嵌 `foliate-js` 原版渲染，并支持 CFI 进度与书签同步。

官方备份 JSON 在前端预览，按选中项逐一 POST，使用独立 Idempotency-Key。BackupMount 为 backend/internal/openlist/restore.go 中定义的字段子集，支持保留 `disabled`、`remark`、`web_proxy`、`webdav_policy`、`down_proxy_url` 及局域网确认标记 `allowLanHttp`。服务端已废除硬编码驱动白名单，实时核验运行中 OpenList 内核已注册驱动（87 包 / 94 驱动）、`Local` 沙盒路径隔离、局域网 HTTP 显式确认与 `Crypt`/`Alias`/`Chunk`/`Strm` 依赖顺序，并严格区分六类结构化错误码：`driver_not_registered`、`platform_sandbox_restricted`、`auth_required`、`invalid_config`、`client_feature_pending`、`data_safety_risk`。DriverField 来自内核 `/api/admin/driver/list` 定义，所有官方及未来新增驱动均动态渲染表单并自动推断 `guide` 授权步骤。

### 2.1 P0 恢复与原生播放接口（已接入）

上述 /migration/inspect 和 /migration/apply 属于规划。Glass 的实际入口为离线转换器和下面的资料预览。详见 [操作步骤](../docs/P0_RECOVERY.md)。

资料接口均为 POST，要求当前登录的 siteId 和本机 API 鉴权，请求上限 17 MiB，禁止记录原始请求。ProfileInput = {siteId, archive, password, preferences?}。preferences 默认为 false，控制是否恢复全局并发数与缓存预算。New 的 archive 为 openlist-drive-sealed-v1，salt、nonce、body 使用标准 Base64，密码按 UTF-8 处理，PBKDF2-HMAC-SHA256 600000 次、16 字节随机盐、32 字节密钥，AES-256-GCM 以格式名作为附加认证数据。glass-profile-v1 明文仅允许 format 和 profile，拒绝凭据挂载与偏好。

| 接口 | 输入 | 成功响应 data 与约束 |
| --- | --- | --- |
| POST /profile/export | {siteId,password,includeMounts?} | {archive,entries,mounts,skipped}。含挂载只限本机，默认关闭。明文负载至多 11 MiB |
| POST /profile/preview | ProfileInput | {source,target,mounts,omitted,preferences,plan}。plan 含 added、conflicts、skipped、counts、reasons?、token。最多 50000 条。含待确认 EPUB CFI 时仅按当前已索引 EPUB 核验章节与 DOM 偏移，未确认仅计入 skipped 与 reasons；同 `(kind, root.path)` 媒体目录计入 conflicts（duplicate_scope）。无写入 |
| POST /profile/restore | ProfileInput 加 token | 事务内重新生成相同计划并核验摘要（含引用的 EPUB 文件版本），返回结构同预览。只插入缺失项，不向其他设备重发。响应丢失时重新预览 |
| POST /profile/undo | {siteId} | true。仅撤销该站点最近一次有变动的资料恢复，检查全部新增记录和曾覆盖的偏好，无法还原时整笔回滚 |
| POST /profile/mounts | {siteId,archive,password} | 数组，每项只有 index、driver、mount_path、source。不会返回 addition |
| POST /profile/mount | 上一行输入加 index | 201 Storage。要求本机内核，解密后重新校验已有路径、驱动和依赖。重试前读取现有挂载 |
| POST /player | {fileId,positionMs} | {id}，取代此前会话，原片地址最长有效 6 小时 |
| GET /player | 无 | {active,id?,issue?}。issue 可能为 expired、changed、save、playback 或空字符串 |
| DELETE /player | 无，If-Match 携带带引号的会话 id | true。当前存在其他会话时返回 412，不撤销新的串流 |

对启用中的导入挂载，PUT /sites/local/storages/{id} 可单独提交 {cacheMinutes}（整数 0 到 525600）。完整更新需重填驱动配置。源盘未加载返回 409 source_unavailable，失败后已核对原配置返回 409 config_restored，回退无法核验返回 502 rollback_unknown。

跨设备增量的 favorites、progress、tags、watched 使用站点绝对路径。highlights 用书签 ID 加冒号再接文件路径，playlists 使用去掉站点前缀的 ID，trackIds 在传输时为路径。接收端按站点索引还原，重建本机 rev。未知路径、序号缺口均不推进本次事务的游标。preferences 仅含 parallel 与 cacheBytes。

### 2.2 P1-01 后台扩展边界（已接入）

- **管理员强校验**：`/sites/{siteId}/{drivers,storages,restore,users,metas,site-settings}` 均在服务端实时核验上游 `/api/me` 身份与 `role == 2 (admin)`；普通用户与访客一律返回 `403 forbidden`。前端同步检查 `me.admin`，非管理员展示明确无权限提示且不触发后台写操作。
- **本机与远端清晰区分**：侧栏「OpenList 后台管理」与「本机存储」默认且仅指向本机内嵌 `local` 站点；远端站点需从「服务与诊断 → 远端站点后台」或目标切换器显式进入并展示醒目的远端标识。`storages` 与 `restore` 严格限定本机 `local`，远端站点调用返回 `403 forbidden`，仅开放只读 `drivers` 授权向导及管理员级的 `users`、`metas`、`site-settings`。
- **防锁死与审计脱敏**：修改用户前需经前端「权限变更复查」确认差异；后端硬拦截停用管理员或当前账号、缩窄管理员 `basePath`（非 `/`）、删除管理员/访客/当前账号（均返回 `409 conflict`）以及重命名访客（`422`）。新建、修改、删除用户/元信息及更新站点设置均写入操作审计，绝不记录密码或私密配置值。
- **元信息与站点设置脱敏**：`AdminMeta` 仅返回 `hasPassword` 布尔值，不回显密码；更新省略 `password` 时保留原密码，传 `clearPassword: true` 显式清除。`SiteSettingsSnapshot` 对上游 `Flag=PRIVATE` 或名称含敏感词（`token`/`secret`/`password`/`key`/`cookie`/`dsn`/`private`/`salt`/`cert`）的配置自动脱敏（`redacted: true`, `value: ""`）；`PUT /site-settings` 仅允许修改 `writableSiteSettings` 白名单内的 `Flag=PUBLIC` 安全项，尝试修改敏感项、只读项或非法枚举/类型值一律返回 `422 validation_failed`。

## 3. 文件、索引、预览与分享

|方法与路径|输入|输出|语义|
|---|---|---|---|
|GET /files|ListQ|Page<File>|按目录分页，返回最后成功快照|
|GET /files/{fileId}|-|File|详情与可执行动作|
|GET /search|SearchQ|Page<File> 或 RemoteHits|默认目录索引，scope=remote 时查询站点服务端|
|GET /search/resolve|Path|File|打开远端结果时重新列出完整父目录，返回真实文件或目录 ID|
|GET /capacity|Path|Capacity 或 null|查询该目录所在挂载，无法确定容量时返回 null|
|POST /index/scans|Scan|202 Job|目录增量或全量扫描|
|GET /index/status|Path|IndexState|目录完整性和最近成功时间|
|POST /directories|Path|201 File|创建目录|
|POST /files/operations|Operation|202 Job|批量重命名、复制、移动、回收或永久删除|
|GET /files/{fileId}/content|ContentQ|Bytes|原图、PDF、视频或音频，支持单段 Range|
|GET /files/{fileId}/thumbnail|ThumbQ|Bytes|缩略图，未生成可提交工具任务|
|GET /files/{fileId}/versions|PageQ|Page<Version>|历史版本|
|POST /files/{fileId}/restore|Restore|202 Job|恢复指定版本|
|GET /trash|SiteQ & PageQ|Page<Trash>|回收站|
|POST /trash/actions|TrashAction|202 Job|恢复或明确清除|
|GET /favorites|SiteQ & PageQ|Page<File>|收藏|
|PUT /favorites/{fileId}|-|Ok|添加收藏|
|DELETE /favorites/{fileId}|-|Ok|取消收藏|
|GET /recent|SiteQ & PageQ|Page<Visit>|最近访问|
|POST /recent|VisitInput|Ok|记录打开|
|DELETE /recent/{fileId}|-|Ok|移除访问记录|
|GET /sites/{siteId}/shares|page 从 1 开始|{items:Share[],more:bool}|每页最多 50 条，只返回当前账号创建的分享|
|POST /sites/{siteId}/shares|ShareInput|201 Share|创建限时分享|
|DELETE /sites/{siteId}/shares/{id}|-|Ok|撤销分享|

```text
ListQ = Path & PageQ & {sort?:"name/size/modified",order?:"asc/desc",foldersFirst?:bool,groupMedia?:bool}
SearchQ = Path & PageQ & {q:str,scope?:"index/remote",kind?:str,tags?:str[]}
RemoteHits = {items:{name:str,path:str,kind:str,size:str|null}[],total:int,next:str|null}
Capacity = {totalBytes:str,usedBytes:str,freeBytes:str}
File = Ref & Path & {name:str,kind:"folder/photo/video/audio/book/document/other",size:U?,modifiedAt:Time?,mime:str?,hasThumb:bool,favorite:bool,actions:str[],poster?:(Ref & {name:str,size:U?})}
Scan = Path & {recursive:bool,mode:"full/incremental"}
IndexState = Path & {snapshot:ID?,complete:bool,updatedAt:Time?,count:U,jobId:ID?}
Operation = {action:"rename/copy/move/trash/delete",items:FileOp[],collision:"fail/keepBoth/replace",confirmPermanent?:bool}
FileOp = {source:Ref,destination?:Path}
ContentQ = {disposition?:"inline/attachment",versionId?:ID}
ThumbQ = {edge:int,format?:"jpeg/webp",load?:"visible/lite"}
Version = {id:ID,createdAt:Time,size:U}
Restore = {versionId:ID,rev:Rev}
Trash = Ref & {original:Path,deletedAt:Time,expiresAt:Time?}
TrashAction = {action:"restore/purge",items:Ref[],confirmPermanent?:bool}
Visit = {file:File,openedAt:Time}
VisitInput = {fileId:ID}
ShareInput = {fileId:ID,rev:str,days:int,password?:str,confirm:true}
Share = {id:str,link:str,expires:Time|null,disabled:bool,count:int}
```

destination 是含新名称的完整目标，仅 rename/copy/move 必填。跨站移动由传输引擎校验复制成功后再删源。delete/purge 要求 confirmPermanent=true，回收能力缺失禁止降级永久删除。Share.link 是用户主动创建的分享地址，不含站点认证信息。缩略图 edge 限 64–2048。流响应提供 Content-Type、Content-Length（已知时）、ETag 和实际可用的 Accept-Ranges。上游不支持跳读则拒绝 Range，不能把完整流标成 206。断开应取消上游读取。

## 4. 持久任务、传输与同步

|方法与路径|输入|输出|语义|
|---|---|---|---|
|GET /jobs|JobQ|Page<Job>|统一任务列表，含历史|
|GET /jobs/{id}|-|Job|单任务快照|
|GET /jobs/{id}/results|PageQ|Page<Result>|逐项结果和补偿记录|
|POST /jobs/{id}/actions|JobAction|Job|请求暂停、恢复、取消或重试|
|GET /artifacts/{id}|-|Bytes|下载导出物，过期 410|
|DELETE /artifacts/{id}|-|Ok|提前清理|
|POST /folder-downloads|{fileId:ID,rev:Rev}|202 Job|递归下载当前目录，包含空目录、NFO 和封面。目标由宿主决定，客户端不能传入本机路径|
|POST /transfers|Transfer|202 Job|本地与站点间上传、下载或站点间复制|
|POST /uploads|UploadInput|201 Upload|无本机授权路径时创建分片会话|
|GET /uploads/{id}|-|Upload|断点查询|
|PUT /uploads/{id}/chunks/{offset}|Bytes|Upload|顺序传入分片|
|POST /uploads/{id}/complete|Complete|202 Job|校验并提交|
|DELETE /uploads/{id}|-|Ok|放弃会话，清除暂存|
|GET /sync/rules|PageQ|Page<Rule>|文件夹规则|
|POST /sync/rules|RuleInput|201 Rule|添加同步|
|GET /sync/rules/{id}|-|Rule|规则与最近锚点|
|PUT /sync/rules/{id}|RuleInput|Rule|更新策略或停用|
|DELETE /sync/rules/{id}|-|Ok|移除规则，保留文件|
|POST /sync/rules/{id}/runs|Run|202 Job|预演或执行同步|
|GET /sync/conflicts|ConflictQ|Page<Conflict>|查询待决冲突|
|POST /sync/conflicts/{id}/resolve|Resolution|202 Job|复核两侧版本后解决|
|GET /sync/metadata|-|Replica|跨设备元数据同步设置|
|PUT /sync/metadata|ReplicaInput|Replica|设置范围与云端目录|
|GET /sync/peers|-|Peer[]|对端水位|
|POST /sync/metadata/runs|-|202 Job|拉取、去重、回放和提交本地变更|

```text
JobQ = PageQ & {siteId?:ID,kind?:str,state?:State,parentId?:ID}
State = "queued/running/waiting/paused/cancelling/cancelled/succeeded/partial/failed"
Job = Ref & {kind:str,siteId?:ID,parentId?:ID,libraryId?:ID,folder?:str,state:State,phase:str,progress:Progress,createdAt:Time,updatedAt:Time,actions:str[],problem?:Problem,artifact?:Artifact,plan?:PlanRef}
Progress = {done:U,total:U?,unit:"bytes/items/steps",bytesPerSecond?:U}
Result = {itemId:ID,label:str,outcome:"ok/skipped/failed/rolledBack",fileId?:ID,problem?:Problem,before?:str,after?:str}
JobAction = {action:"pause/resume/cancel/retry",rev:Rev}
Transfer = {source:Target,destination:Target,engine:"auto/go/rclone",collision:"fail/keepBoth/replace",checksum?:str}
UploadInput = {destination:Path,size:U,collision:"fail/keepBoth/replace",checksum?:str}
Upload = {id:ID,offset:U,size:U,maxChunkBytes:int,expiresAt:Time}
Complete = {size:U,checksum?:str}
RuleInput = {name:str,local:Local,remote:Path,direction:"both/upload/download",ignore:str[],deletePolicy:"never/trash",conflict:"keepBoth/ask/local/remote",intervalSec:int,enabled:bool}
Rule = Ref & RuleInput & {lastSuccessAt:Time?,anchor:ID?}
Run = {dryRun:bool}
ConflictQ = PageQ & {ruleId?:ID}
Conflict = Ref & {ruleId:ID,relative:str,localRev:Rev?,remoteRev:Rev?,reason:str}
Resolution = {rev:Rev,choice:"local/remote/keepBoth/skip"}
ReplicaInput = {enabled:bool,deviceId:ID,root:Path,scopes:str[]}
Replica = ReplicaInput & {rev:Rev,pending:U,lastSuccessAt:Time?}
Peer = {deviceId:ID,appliedThrough:U,lastSeenAt:Time}
```

迁移、配置导入与影院预览的 Job.plan 提供 planId 和 rev，逐项差异通过 results 获取。计划绑定来源快照和目标配置，30 分钟过期。提交成功后只允许同一幂等键重放。

任务从 queued 进入 running，可 waiting 或 paused 后恢复，取消经 cancelling 到 cancelled。succeeded、failed、partial、cancelled 为终态。retry 创建关联原任务的新任务，仅重做未成功项。actions 表示当前支持的操作。远端到本地的 Go 下载在响应具备强 ETag 与明确长度时，将目标目录 `.drive-dl-*.part` 的已落盘前缀偏移与前缀 SHA-256 持久化到 SQLite，支持暂停恢复及跨进程重启续传；续传前校验前缀哈希并截断未提交尾字节，前缀损坏或缺失时自动回退从 0 重下，远端 ETag/长度/区间失配时清除旧暂存并返回冲突（下次重试从 0 拉取）；任务显式取消时清理对应暂存与断点。分片上传使用 application/octet-stream、Content-Length 和 X-Chunk-SHA256（小写十六进制），offset 是从零起的 U，重复分片内容一致时返回现有进度，间隙或内容冲突返回 409；每片摘要持久化至 SQLite，进程重启后的首次断点查询/续传以及 complete 与上传执行前均复核已确认分片前缀哈希，损坏或短缺返回 409，未提交尾字节在下次追加或上传前截断。完整 checksum 同格式。intervalSec=0 表示手动。跨设备按 (deviceId,seq) 去重，删除保留墓碑至对端确认；本地待推送队列非空时禁止通过 PUT /sync/metadata 切换目录、设备 ID 或移除仍有待推送变更的 scope（返回 409）。回放变更按 scope 发布对应事件（settings.changed、files.changed、media.changed、progress.changed、music.playlist.changed、books.changed、cinema.changed）。scopes 仅接受 favorites、tags、progress、playlists、highlights、watched、preferences。

### 4.1 Windows 按需文件 · P1-03

`capabilities.cloudFiles` 表示 Windows x64 进程能解析所需 Cloud Filter API。具体卷、权限和同步根仍需实际连接验证。其他平台隐藏入口，以下接口返回 422 `capability_unavailable`。

| 请求 | 输入 | 成功结果 |
| --- | --- | --- |
| GET /v1/cloud-files | siteId | 200 当前站点及账号的同步根数组 |
| GET /v1/cloud-files | siteId, fileId | 200 当前资源的 CloudView。根标识和版本字段用于管理所属文件夹，发起单文件操作使用文件列表的 id 和 rev |
| POST /v1/cloud-files | Idempotency-Key 和 JSON `{fileId,rev,action,confirm:true}` | 202 持久 Job。文件夹接受 register、pause，文件接受 pin、release、copy。身份或版本不匹配时拒绝请求或作业失败 |

`CloudView` 返回 state、可选 rootId/fileId/rev/path（云端目录），以及 onDiskBytes、modifiedBytes（非负整数字节数）、pinned、unpinned、inSync。根状态为 connected、incomplete（已连接但枚举尚未完成或失败）、disconnected、paused，另有未托管 unmanaged、子目录 nested、不可核实 unverified。仅 online、partial、local、pinned、dirty 的字节字段来自已核实的系统占位文件，其余状态的零值不能用于判断已释放。

任务类型为 `cloud.<action>`。离线可进入 waiting。job.problem.code 包括 cloud_dirty、cloud_conflict、cloud_permission、cloud_unconfirmed、cloud_failed，以及 cloud_edit_open/upload/verify/refresh（各带 cloud_edit_ 前缀）。仅回传预定义提示。copy 在同一目录上传带任务 ID 的新名称，保留本地修改和原件，不支持重复执行同一作业。超时先核对远端。暂停保留整个根和文件。系统属性变化经核验并执行成功后发布 `cloud.changed`，含 siteId 和 fileId，客户端失效查询并重新读取。客户端窗口激活、重连和任务结束后也需重新查询，禁止将受理或取消固定直接视为释放成功。详见[验收说明](../docs/WINDOWS_CLOUD_FILES.md)。

## 5. 媒体库与时光相册

|方法与路径|输入|输出|语义|
|---|---|---|---|
|GET /libraries|SiteQ|Library[]|各中心扫描范围|
|POST /libraries|LibraryInput|201 Library|添加范围|
|PUT /libraries/{id}|LibraryInput|Library|修改范围|
|DELETE /libraries/{id}|-|Ok|仅解除范围|
|POST /libraries/{id}/scans|LibraryScan|202 Job|复用目录索引和资产识别|
|GET /media/{fileId}|TrackPref|Media|媒体详情、旁车、字幕与推荐轨道|
|PUT /media/{fileId}/tags|Tags|Tags|替换用户标签|
|GET /media/{fileId}/progress|-|Position|读取或返回默认进度|
|PUT /media/{fileId}/progress|PositionInput|Position|跨设备进度|
|GET /media/{fileId}/skip|-|Skip|片头片尾配置|
|PUT /media/{fileId}/skip|SkipInput|Skip|保存跳过区间|
|GET /photos|PhotoQ|Page<Photo>|时间轴、筛选和检索|
|GET /photos/timeline|TimelineQ|Page<Bucket>|按年、月、日定位|
|GET /photos/{id}|-|Photo|实况双文件及 EXIF|
|PATCH /photos/{id}|PhotoPatch|Photo|收藏、隐藏或纠正日期|
|POST /photos/metadata|MetadataRequest|202 Job|补读 EXIF 或导入标签|

```text
LibraryInput = {root:Path,kind:"photos/personal/movies/series/anime/music/books",recursive:bool,exclude:str[]}
Library = Ref & LibraryInput & {count:U,lastScanAt:Time?}
LibraryScan = {mode:"full/incremental",refreshMetadata:bool}
TrackPref = {audioLang?:str,subtitleLang?:str}
Media = {file:File,durationMs:int?,width:int?,height:int?,tracks:Track[],sidecars:Sidecar[],tags:Tags}
Track = {id:ID,kind:"audio/subtitle/video",language?:str,codec:str,recommended:bool,fileId?:ID}
Sidecar = {kind:"nfo/poster/thumb/subtitle/lyrics",fileId:ID}
Tags = {values:str[],rev?:Rev}
PositionInput = {positionMs?:int,durationMs?:int,chapterId?:ID,page?:int,offset?:int,cfi?:str,completed:bool}
Position = PositionInput & {rev:Rev,updatedAt:Time?}
SkipInput = {introEndMs:int,creditsStartMs:int?}
Skip = SkipInput & {rev:Rev}
PhotoQ = PageQ & {libraryId:ID,folder?:str,folders?:bool,located?:bool,anniversary?:YYYY-MM-DD,zone?:str,from?:Time,to?:Time,kind?:"still/live/video",favorite?:bool,hidden?:bool,q?:str,tags?:str[]}
TimelineQ = PhotoQ & {group:"year/month/day",timezone:str}
Bucket = {start:Time,end:Time,count:U,firstId:ID}
Photo = Ref & {libraryId:ID,fileName?:str,fileRev?:str,fileSize?:U?,folder?:str,kind:"still/live/video",fileId:ID,motionFileId:ID?,takenAt:Time,width:int?,height:int?,durationMs:int?,favorite:bool,hidden:bool,tags:str[],exif?:Exif}
Exif = {model?:str,lens?:str,iso?:int,orientation?:int,latitude?:num,longitude?:num}
PhotoPatch = {favorite?:bool,hidden?:bool,takenAt?:Time}
MetadataRequest = {photoIds:ID[],mode:"exif"} or {mode:"tags",entries:Map<str[]>}
```

时间范围左闭右开，按 takenAt、id 降序稳定分页，默认排除隐藏项。timeline 的 timezone 使用 IANA 名称。实况静图和动态部分通过对应 fileId 取流。标签导入以照片 ID 为键，默认不上传照片。阅读位置采用章节 ID 与 Unicode 码点偏移，音视频采用毫秒。音轨与字幕推荐可由 TrackPref 覆盖。

## 6. 视界影院

|方法与路径|输入|输出|语义|
|---|---|---|---|
|GET /cinema/titles|TitleQ|Page<Title>|片库检索|
|GET /cinema/titles/{id}|-|Title|详情|
|GET /cinema/titles/{id}/episodes|EpisodeQ|Page<Episode>|季集|
|PATCH /cinema/titles/{id}|TitlePatch|Title|纠错并锁定人工字段|
|GET /cinema/watched/{fileId}|-|Watched|读取单文件已看状态与独立版本|
|PUT /cinema/watched/{fileId}|Watched|Watched|已看标记|
|GET /cinema/settings|SiteQ|CinemaSettings|站点命名与刮削策略|
|PUT /cinema/settings/{siteId}|CinemaInput|CinemaSettings|策略保存|
|POST /cinema/plans|Organize|202 Job|先生成名称映射和旁车冲突预览|
|GET /cinema/plans/{id}|PageQ|Page<Rename>|分页预览|
|POST /cinema/plans/{id}/apply|ApplyPlan|202 Job|使用预演匹配结果，可仅更新资料或跳过冲突组|
|GET /cinema/candidates|CandidateQ|Page<Candidate>|按片名、年份或外部 ID 手动匹配|
|POST /cinema/scrape|Scrape|202 Job|复用已有名称刷新元数据|
|POST /cinema/writeback|Writeback|202 Job|明确写回同目录 NFO、海报|

```text
TitleQ = PageQ & {libraryId:ID,category?:"all/movies/series/anime/personal",q?:str,year?:int,genre?:str,watched?:bool,favorite?:bool,resume?:bool}
Title = Ref & {libraryId:ID,name:str,originalName?:str,year?:int,summary?:str,genres:str[],posterId:ID?,fileIds:ID[],externalIds:Map<str>,locked:str[],watched:bool,resume?:{fileId:ID,positionMs:int,durationMs:int,updatedAt:Time}}
EpisodeQ = PageQ & {season?:int}
Episode = {id:ID,season:int,number:int,title:str,fileId:ID,watched:bool}
TitlePatch = {name?:str,year?:int,summary?:str,genres?:str[],posterId?:ID,locked?:str[]}
Watched = {watched:bool,rev?:Rev}
CinemaInput = {providers:str[],moviePattern:str,episodePattern:str,autoOrganize:bool,autoScrape?:bool,writeback:bool,language:str}
CinemaSettings = CinemaInput & {rev:Rev,siteId:ID}
Organize = {libraryId:ID,fileIds?:ID[]}
Rename = {groupId:ID,basis:str,lookup?:str,source:Ref,from:Path,to:Path,sidecar:bool,conflict?:str}
ApplyPlan = {rev:Rev,scrape:bool,writeback:bool,skipConflicts?:bool,metadataOnly?:bool}
CandidateQ = PageQ & {siteId?:ID,q:str,year?:int,provider?:str,externalId?:str}
Candidate = {provider:str,externalId:str,title:str,year?:int,score:num}
Scrape = {fileIds:ID[],providers:str[],match?:Candidate,overwrite:bool}
Writeback = {fileIds:ID[],kinds:str[],overwrite:bool}
```

默认 autoOrganize、autoScrape 和 writeback 均关闭。autoScrape 单独启用时只更新媒体库，需选定在线来源。预演可向选定来源查询片名和年份。basis 表示文件名、锁定资料、NFO、已存匹配或在线来源，lookup 表示匹配结果。仅预演允许展示无年份的唯一同名候选，后台自动改名仍需确定匹配。应用预演时复核目录快照和命名结果，不再重复搜索。metadataOnly 要求 scrape=true、writeback=false 且不传或关闭 skipConflicts，不改名、不写回。skipConflicts 仅处理无冲突的视频及关联文件组，按 groupId 整组跳过冲突。启用自动整理只处理明确授权范围内无重名、无歧义的计划，执行前复核版本。自摄库（`personal`）严禁在线刮削与自动改名，但允许显式调用 `POST /cinema/writeback` 仅基于本机 `ffprobe`/`ffmpeg`（12% 位置抽帧）补齐同目录本地 NFO 与海报，且遇同目录同名多格式视频自动跳过。影视优先 sibling NFO、poster，在线来源 tmdb、bangumi、douban、imdb 按勾选探测，无结果保留原内容。手选 match 限单项。overwrite 不突破 locked。写回 kinds 只允许 nfo、poster、thumb。

## 7. 音乐与阅读

|方法与路径|输入|输出|语义|
|---|---|---|---|
|GET /music/tracks|TrackQ|Page<Song>|按目录、歌手和专辑检索|
|GET /music/tracks/{id}/lyrics|LyricsQ|Lyrics|同名 LRC、内嵌或指定在线源|
|PUT /music/tracks/{id}/lyrics|LyricsInput|Lyrics|校正文本与偏移|
|GET /music/playlists|SiteQ & PageQ|Page<Playlist>|歌单|
|POST /music/playlists|PlaylistInput|201 Playlist|创建歌单|
|GET /music/playlists/{id}|-|Playlist|读取顺序|
|PUT /music/playlists/{id}|PlaylistInput|Playlist|重排、增删或改名|
|DELETE /music/playlists/{id}|-|Ok|移除歌单|
|GET /music/queue|-|Queue|当前逻辑队列|
|POST /music/queue/actions|QueueAction|Queue|修改队列和循环策略|
|POST /music/queue/events|PlaybackEvent|Queue|消费宿主反馈并过滤旧事件|
|GET /books|BookQ|Page<Book>|本地书架|
|GET /books/{id}|-|Book|格式与元数据|
|GET /books/{id}/progress|-|Position|阅读位置|
|PUT /books/{id}/progress|PositionInput|Position|保存章节或页码位置|
|GET /books/{id}/chapters|PageQ|Page<Chapter>|可解析章节|
|GET /books/{id}/chapters/{chapterId}|-|ChapterText|纯文本内容|
|GET /books/{id}/highlights|PageQ|Page<Highlight>|书签、划线、笔记|
|POST /books/{id}/highlights|HighlightInput|201 Highlight|新增批注|
|PUT /books/{id}/highlights/{markId}|HighlightInput|Highlight|修改批注|
|DELETE /books/{id}/highlights/{markId}|-|Ok|删除批注|
|GET /book-sources|PageQ|Page<BookSource>|书源库|
|POST /book-sources/preview|{content:JSON}|200 SourcePreview[]|按输入顺序返回兼容性、启用状态和同地址重复提示。只在本机解析，不访问书源，不创建任务或写库|
|POST /book-sources/import|SourceImport|202 Job|导入书源 JSON 并报告不支持的规则|
|PUT /book-sources/{id}|SourceInput|BookSource|更改源配置|
|DELETE /book-sources/{id}|-|Ok|移除书源|
|POST /book-sources/{id}/test|-|SourceCheck|验证可用性|
|GET /book-sources/{id}/search|SourceQ|Page<RemoteBook>|书源检索|
|POST /book-sources/{id}/sample|{key:ID}|200 {chapter:str,latest:str,count:int,excerpt:str}|按本源已检索的键读取目录和首章，返回最多 1800 个 Unicode 字符，不订阅或写入进度|
|POST /book-sources/{id}/subscribe|Subscription|202 Job|加入书架、更新章节。更新时若缺原章节或存在重复章节 ID，作业冲突，保留原目录|

```text
TrackQ = PageQ & {libraryId:ID,q?:str,artist?:str,album?:str,folderId?:ID,group?:"albums/artists/folders",groupKey?:str}
Song = {id:ID,fileId:ID,title:str,artist:str,album?:str,folder?:str,folderId?:ID,fileRev?:str,durationMs:int?,coverId:ID?}
LyricsQ = {source?:"auto/sibling/embedded/lrclib"}
LyricsInput = {lrc:str,offsetMs:int}
Lyrics = {rev:Rev,source:str,offsetMs:int,lines:Line[]}
Line = {startMs:int?,text:str,translation?:str}
PlaylistInput = {siteId:ID,name:str,trackIds:ID[]}
Playlist = Ref & PlaylistInput
Queue = {rev:Rev,entries:Entry[],currentId:ID?,repeat:"off/one/all",shuffle:bool,playing:bool,sessionId:ID?}
Entry = {id:ID,trackId:ID}
QueueAction = {rev:Rev,action:"replace/append/appendFolder/select/remove/next/previous/mode/clear",trackIds?:ID[],folderId?:ID,entryId?:ID,repeat?:"off/one/all",shuffle?:bool}
PlaybackEvent = {sessionId:ID,entryId:ID,seq:U,state:"playing/paused/ended/error",positionMs:int}
BookQ = PageQ & {libraryId:ID,q?:str,author?:str,category?:"ebook/pdf/comic/text/reading/online"}
Book = Ref & {title:str,author?:str,format:str,fileId?:ID,sourceId?:ID,coverId?:ID,reading?:{chapterId?:ID,page?:int,updatedAt:str,completed:bool},latestChapter?:str,chapterCount?:int}
Chapter = {id:ID,title:str,ordinal:int}
ChapterText = {chapterId:ID,text:str}
HighlightInput = {chapterId?:ID,page?:int,start:int,end:int,quote?:str,note?:str,color?:str,cfi?:str}
Highlight = Ref & HighlightInput
SourcePreview = {name:str,baseUrl:str,enabled:bool,unsupported:str[],duplicate:bool}
SourceImport = {source:Local,replace:bool} or {content:JSON,replace:bool} (JSON object or array, 1 MiB request limit)
SourceInput = {name:str,baseUrl:str,enabled:bool,rules:Map<str>}
BookSource = Ref & SourceInput & {unsupported:str[]}
SourceCheck = {available:bool,unsupported:str[],problem?:Problem}
SourceQ = PageQ & {q:str}
RemoteBook = {key:ID,title:str,author?:str}
Subscription = {key:ID,libraryId:ID}
```

独立 WebDAV 使用 `kind=webdav`，HTTPS 目录地址和 Basic 账号密码。仅数字回环地址可用 HTTP。服务端必须支持 PROPFIND。WebDAV 不提供 OpenList 后台、全站检索和分享接口。未返回 DAV 配额时容量为 null。

`readOnlyPaths` 是以换行符分隔的账号内绝对目录，可填 `/` 保护全部，空串解除。本机只接受此字段的 PATCH。提交当前 If-Match，变更后旧会话请求会被取消。保护包括受限路径、移动或删除其祖先目录、后台任务最终写入及分享创建。配置保护后禁止通过客户端修改后台配置，仍允许撤销自己的分享。策略限当前客户端，不能替代网盘权限。

远端 OpenList 分享要求文件当前版本和显式确认，1–30 天过期。非空提取码至少 4 字节、最多 64 字节。服务端不回传提取码，写请求超时先查询列表。管理员翻页时，过滤其他账号后可能出现空页，按 more 决定是否继续。

远端搜索要求去除两端空白后关键词为 1–512 字节，path 为账号内搜索根，站点全局使用 `/`。limit 默认 60，范围 1–200。下一页原样传回 next 作为 cursor，账号、路径、查询、分页大小或结果总数改变时游标会失效（410）。同总数的重排仍可能跨页重复或遗漏。远端不支持 kind 或 tags 过滤，传入返回 422。服务端未提供搜索接口（404）同样返回 422。命中项没有文件 ID，只有打开时才调用 resolve。容量为十进制字节串，不能合并为整站配额。

PDF 阅读沿用文件内容单段 Range。大于 4 MiB 的文档要求 206 和匹配的 Content-Range，每次至多 256 KiB，响应长度或版本标识不一致即停止。超过 512 MiB 或分段不可用时提示下载原件。

replace/append 传 trackIds，appendFolder 传 folderId，select/remove 传 entryId，mode 至少传一个模式字段。切曲生成新 sessionId，旧会话和重复序号忽略。Go 只维护逻辑状态。文件书籍原文经文件内容接口获取，PDF 可直接 inline。线上书籍进度和批注使用 bookId，文件书籍 bookId 与 fileId 一致，两种进度路由共用同一记录。书源仅接受声明式安全子集，禁用脚本、文件访问与未授权内网地址，逐跳检查目标。仅使用经授权的书源内容。

书架列表按库批读进度，reading 在分页前筛出未读完的进度并按时间倒序，online 仅列出订阅。最新章节与数量来自上次保存的目录，打开书架不访问书站。试读仅接受同书源同版本的搜索结果键，不接收外部 URL。

书源预检和导入共用 Go 校验。最多 500 条，重复地址包括已保存项和本批前面的项，正式导入仍按 replace 和当前库判定。支持 CSS 和常见的 class.、id.、tag. 级联选择器、数字下标、闭区间及排除下标。正文 @html 按纯文本净化，replaceRegex 仅支持 ## 清理和按字面转义的 {{book.durChapterTitle}}。支持 @json: 或 $ 开头的简单 JSON 子路径、非负数组下标和列表末尾 [*]。搜索与目录各自的字段和列表必须同类型。标量支持 ##正则 或 ##正则##替换（Go regexp，$1 至 $9），最多 10000 次匹配。列表不做正则替换。正文上限 2 MiB，其他字段 4096 字节。忽略未展示的封面和简介等辅助字段。脚本、登录头、跨站链接、递归或过滤表达式不执行。预检不验证网站在线状态。

## 8. NAS、远程下载、工具与诊断

|方法与路径|输入|输出|语义|
|---|---|---|---|
|GET /nas/devices|-|Device[]|设备及服务|
|POST /nas/devices|DeviceInput|201 Device|注册设备|
|GET /nas/devices/{id}|-|Device|当前路由|
|PUT /nas/devices/{id}|DeviceInput|Device|端点及路径映射|
|DELETE /nas/devices/{id}|-|Ok|解绑设备并清除关联凭据|
|POST /nas/quickconnect/resolve|{id:str,scheme?:str}|QuickConnectResult|通过全球/中国控制服与 `pingpong.cgi` `ezid` 核验解析 QuickConnect ID|
|POST /nas/services/{id}/probe|-|Route|探测、选择路由|
|POST /nas/services/{id}/login|Login|Auth|含 DSM Auth v7、SynoToken、`SYNO.API.Info` 能力发现与二次验证|
|POST /nas/services/{id}/logout|-|Ok|撤销会话|
|GET /nas/services/{id}/storage|-|Health|DSM 卷与硬盘|
|GET /nas/services/{id}/containers|PageQ|Page<Container>|容器列表|
|GET /nas/services/{id}/containers/logs|?name=&limit=|DockerLog[]|容器 `stdout`/`stderr` 或 DSM Docker 事件日志|
|POST /nas/services/{id}/containers/{containerId}/actions|ContainerAction|202 Job|启动、停止、重启|
|GET /nas/services/{id}/images|-|DockerImage[]|DSM Container Manager 镜像列表|
|GET /nas/services/{id}/networks|-|DockerNetwork[]|DSM Docker 网络列表|
|GET /nas/services/{id}/projects|-|DockerProject[]|DSM Compose 项目列表|
|GET /nas/services/{id}/files|?path=&offset=&limit=|FileStationPage|DSM File Station 共享目录与文件浏览|
|GET /nas/services/{id}/photos/capabilities|-|PhotosCaps|检测群晖 Photos 个人空间（`SYNO.Foto`）与共享空间（`SYNO.FotoTeam`）可用性|
|GET /nas/services/{id}/photos/items|?space=&offset=&limit=&q=&albumId=&personId=&geocodingId=&tagId=|PhotosItem[]|群晖 Photos 时间线/相册/人物/地点/主题/关键词检索|
|GET /nas/services/{id}/photos/albums|?space=&offset=&limit=|PhotosAlbum[]|群晖 Photos 相册列表|
|GET /nas/services/{id}/photos/people|?space=&offset=&limit=|PhotosFacet[]|群晖 Photos 人物分类|
|GET /nas/services/{id}/photos/places|?space=&offset=&limit=|PhotosFacet[]|群晖 Photos 地点分类|
|GET /nas/services/{id}/photos/themes|?space=&offset=&limit=|PhotosFacet[]|群晖 Photos 主题分类|
|GET /nas/services/{id}/photos/thumbnail|?space=&id=&cacheKey=&size=|Bytes|带 DSM 会话认证代理群晖 Photos 缩略图|
|GET /nas/services/{id}/peers|PageQ|Page<Node>|Tailscale 节点与在线状态|
|GET /downloads|DownloadQ|Page<Download>|远端离线任务与本地任务关联|
|POST /downloads|DownloadInput|202 Job|本机或 NAS OpenList/aria2、qBittorrent|
|GET /downloads/{id}|-|Download|对账结果|
|POST /downloads/{id}/actions|DownloadAction|202 Job|控制远程任务|
|GET /desktop/mounts|-|DesktopMountsInfo|桌面挂载能力探测、硬件信息、三档 VFS 计划及当前活动挂载（移动端返回 `supported:false`）|
|POST /desktop/mounts/plan|{engine?:str,preset?:str}|VFSPlan|基于 Glass `RcloneAutoTuner` 计算硬件自适应 VFS 缓存计划|
|POST /desktop/mounts|DesktopMountInput|201 ActiveMount|启动 macOS Finder WebDAV / `rclone nfsmount` / Windows WinFsp `rclone mount` / Linux FUSE（回环 RC + 混淆密码环境变量）|
|DELETE /desktop/mounts/{id}|-|Ok|卸载并清理桌面虚拟盘或 Finder 挂载卷|
|GET /tools|-|Tool[]|版本与能力（含 FFmpeg 可用硬件 H.264 编码器列表）|
|POST /tools/rclone/plan|Tune|Tuning|传输调优参数计算|
|POST /tools/media|ToolRequest|202 Job|探测、抽帧、生成缩略图或兼容播放副本（优先硬件 H.264 编码，失败自动回退 `libx264`）|
|GET /cache|-|Cache|各类缓存占用|
|POST /cache/clear|Clear|202 Job|仅清理可再生数据|
|GET /diagnostics/logs|LogQ|Page<Log>|已脱敏运行记录|
|GET /diagnostics/audit|PageQ|Page<Audit>|操作审计|
|POST /diagnostics/export|Export|202 Job|脱敏诊断包，由 artifact.id 直接下载|

```text
DeviceInput = {name:str,services:Service[],mappings:Mapping[]}
Device = Ref & DeviceInput & {routes:Route[]}
Service = {id:ID,kind:"openlist/dsm/qbittorrent/tailscale",endpoints:Endpoint[],insecureTls?:bool}
Endpoint = {id:ID,kind:"lan/tailscale/wan",url:str,priority:int}
Mapping = {containerPath:str,sharePath:str,remote:Path}
Route = {serviceId:ID,endpointId:ID?,online:bool,latencyMs?:int,retryAt?:Time,authenticated?:bool,username?:str,hasSavedCreds?:bool}
Auth = {state:"authenticated/otpRequired/expired",expiresAt?:Time}
Health = {volumes:Volume[],disks:Disk[]}
Volume = {id:ID,name:str,total:U,free:U,status:str}
Disk = {id:ID,model:str,status:str,temperatureC?:num}
Container = Ref & {name:str,image:str,state:str}
ContainerAction = {action:"start/stop/restart",rev:Rev,confirmImpact?:bool}
QuickConnectResult = {id:str,serverId:str,chosenUrl:str,candidates:{url:str,kind:str,latencyMs:int,verified:bool}[]}
DockerLog = {created:str,stream:str,text:str}
DockerImage = {id:str,repository:str,tags:str[],size:int}
DockerNetwork = {id:str,name:str,driver:str,subnet:str}
DockerProject = {id:str,name:str,state:str,path:str}
FileStationPage = {path:str,total:int,items:{name:str,path:str,isDir:bool,size:int,owner?:str}[]}
PhotosCaps = {personalAvailable:bool,sharedAvailable:bool,sharedDisabledByServer:bool}
PhotosItem = {id:int,filename:str,filesize:int,time:int,type:str,cacheKey:str,space:"personal/shared"}
PhotosAlbum = {id:int,name:str,itemCount:int,space:"personal/shared"}
PhotosFacet = {id:int,name:str,itemCount:int}
DesktopMountInput = {siteId:ID,engine?:"finder_webdav/rclone_nfsmount/rclone_mount",preset?:"streaming/light/high_throughput",remotePath?:str,mountPoint?:str,username?:str,password?:str,bwLimit?:str,readOnly?:bool}
ActiveMount = {id:str,siteId:ID,engine:str,preset?:str,remotePath:str,mountPoint:str,sourceUrl?:str,status:str,summary?:str,bwLimit?:str}
VFSPlan = {preset:str,vfsCacheMode:str,vfsCacheMaxSizeMb:int,bufferSizeMb:int,readChunkSizeMb:int,readAheadMb:int,summary:str}
Node = {id:ID,name:str,online:bool,addresses:str[],lastSeenAt?:Time}
DownloadQ = PageQ & {serviceId?:ID,siteId?:ID,state?:str}
DownloadInput = {engine:"openlist_aria2/qbittorrent",serviceId?:ID,siteId?:ID,urls:str[],destination:Path,deletePolicy?:"delete_never/delete_on_upload_succeed/delete_on_upload_failed/delete_always"}
Download = Ref & {jobId:ID,remoteId:ID?,engine:str,state:str,progress:Progress,destination:Path}
DownloadAction = {rev:Rev,action:"pause/resume/remove/recheck",deleteData?:bool,confirmPermanent?:bool}
Tool = {name:"ffmpeg/ffprobe/rclone",available:bool,version?:str,reason?:str,hwEncoders?:str[]}
Tune = {memoryBytes:U,cpuCount:int,bandwidthBytesPerSec?:U}
Tuning = {transfers:int,checkers:int,bufferBytes:U}
ToolRequest = {fileId:ID,action:"probe/frame/thumbnail/compatible",atMs?:int,edge?:int}
Cache = {thumbnailBytes:U,metadataBytes:U,temporaryBytes:U}
Clear = {kinds:str[]}
LogQ = PageQ & {level?:str,since?:Time,jobId?:ID}
Log = {at:Time,level:str,module:str,message:str,requestId?:ID}
Audit = {at:Time,action:str,resourceId?:ID,outcome:str,requestId:ID}
Export = {since?:Time,includeLogs:bool,includeAudit:bool}
```

服务和端点 ID 由调用方生成并校验唯一。首次探测按优先级依次尝试多端点，已建立会话后的路由切换须验证同一服务身份。`Service.insecureTls=true` 仅对私有局域网、回环或 Tailscale 端点生效，公网严格校验 TLS。`POST /nas/services/{id}/login` 支持可选 `remember:bool`（默认 false），设为 true 时凭据经本机系统钥匙串加密存入 `nas-vault` 并在重启后自动重连；退出或解绑设备自动清除。DSM 请求 OTP 后重新提交带 otp 的 Login。可能中断当前连接的容器动作需 confirmImpact=true。离线提交 serviceId 与 siteId 二选一，qBittorrent 必须使用 serviceId。远端删除默认保留文件，deleteData=true 还需 confirmPermanent=true。远端任务消失先对账，不能推定成功。Clear.kinds 限 thumbnail、metadata、temporary，禁止删除进行中任务文件、原件和业务记录。探测结果、导出包和抽帧通过 Job.artifact 获取。桌面挂载仅在桌面端开放，WebDAV 密码在进程内以 AES-256-CTR 混淆并通过环境变量传递给 `rclone`，不得出现在进程命令行中；本地同步规则对已授权目录启用 `fsnotify` 递归防抖监听（自动跳过 `.drive-trash` 与 `.drive-*.part`）。

## 9. WebSocket · GET /events（101 Upgrade）

1. 使用 POST /events/tickets 取得票据，连接 Bootstrap.wsUrl。5 秒内发送唯一 Hello，未认证前不发送业务数据。票据绑定实例、来源和配置，消费后失效。认证失败关闭 4401，版本不兼容 4406，非法帧 4400。
2. 首次连接省略 after，服务发 Ready 并从该水位之后推送。调用方先缓冲事件，查询所需 REST 快照，再按 rev 去重或按 ID 重查。重连提交上次已处理的 seq 和 instanceId，在同一实例按序重放至 Ready.head，再无缝转入实时。协议不支持通过 WS 修改业务。
3. 每实例全局有序，seq 从 1 递增。至少一次交付，以 (instanceId,seq) 去重。保留最近 10 分钟内最多 4096 条。越界、断号、重启或消费者落后时发 Reset 并关闭 4410。重新取票、无游标连接并重查快照。控制帧不占 seq。20 秒 ping，10 秒无 pong 断开。每连接队列上限 256，无法发送 Reset 时直接关闭，客户端照常重连。
4. 事务提交后才发布。高频进度在分配序号前每任务每 250 ms 至多一次，终态必发 job.changed。事件是快照或失效提示，删除后只发标识，不复用 ID。

```text
Hello = {type:"hello",ticket:str,instanceId:ID,after?:U}
Ready = {type:"ready",instanceId:ID,head:U}
Reset = {type:"reset",reason:"expired/restart/overflow/gap",head:U}
Event<T> = {type:str,instanceId:ID,seq:U,at:Time,requestId?:ID,data:T}
Change = {id:ID,op:"upsert/delete",rev:Rev,siteId?:ID}
Invalidation = {siteId:ID,libraryId?:ID,fileIds?:ID[],snapshot?:ID}
JobProgress = Ref & {phase:str,progress:Progress}
```

|事件 type|data 类型|消费方式|
|---|---|---|
|kernel.changed|Kernel|启动阶段、失败与恢复|
|capabilities.changed|Status|工具或能力变化|
|settings.changed|Change|重新加载配置|
|site.changed|Change|连接、登录、存储或解绑|
|index.changed|IndexState|目录快照发布|
|files.changed|Invalidation|文件操作、分享、回收、收藏及最近记录|
|job.changed|Job|创建、状态变化、结果就绪|
|job.progress|JobProgress|按任务 ID 更新进度|
|sync.rule.changed|Change|同步策略变化|
|sync.conflict.changed|Change|发现或处理冲突|
|sync.metadata.changed|Replica|跨设备同步水位|
|library.changed|Change|范围变更|
|photos.changed|Invalidation|资产、配对或分组变化|
|media.changed|Invalidation|旁车、标签、轨道或歌词变化|
|progress.changed|Change|按文件或书籍 ID 重读进度|
|cinema.changed|Invalidation|命名、刮削、已看与设置变化|
|music.queue.changed|Queue|队列或当前会话变化|
|music.playlist.changed|Change|歌单变更|
|books.changed|Change|书架、章节或批注变化|
|bookSource.changed|Change|书源变化|
|nas.device.changed|Change|设备与容器变化|
|nas.route.changed|Route|路由与健康状态|
|download.changed|Download|远程任务对账|
|desktop.mounts.changed|{id:str,action:str}|桌面虚拟盘或 Finder 挂载增删变更|

## 10. 可对照的 JSON 样例

POST /libraries/lib1/scans，携带新 Idempotency-Key。

```json
{"mode":"incremental","refreshMetadata":false}
```

HTTP 202。随后可 GET /jobs/j1 或监听事件。

```json
{"requestId":"r1","data":{"id":"j1","rev":"1","kind":"library.scan","siteId":"s1","state":"queued","phase":"enumerate","progress":{"done":"0","total":null,"unit":"items"},"createdAt":"2026-12-27T10:00:00Z","updatedAt":"2026-12-27T10:00:00Z","actions":["cancel"]}}
```

WS 首帧与服务端应答分别如下。

```json
{"type":"hello","ticket":"example-only","instanceId":"i1","after":"40"}
```

```json
{"type":"ready","instanceId":"i1","head":"41"}
```

```json
{"type":"job.progress","instanceId":"i1","seq":"41","at":"2026-12-27T10:00:03Z","requestId":"r1","data":{"id":"j1","rev":"3","phase":"pair","progress":{"done":"120","total":"200","unit":"items"}}}
```

GET /photos?libraryId=lib1 的末页，配对后保留两个文件引用。

```json
{"requestId":"r2","data":{"items":[{"id":"p1","rev":"1","libraryId":"lib1","kind":"live","fileId":"heic1","motionFileId":"mov1","takenAt":"2026-12-26T08:10:00+08:00","width":4032,"height":3024,"durationMs":3000,"favorite":false,"hidden":false,"tags":[]}],"next":null,"snapshot":"snap8"}}
```

HTTP 409 计划过期，不自动覆盖目标。

```json
{"requestId":"r3","error":{"code":"stale_plan","message":"源文件已变化，请重新生成改名计划。","retryable":false}}
```

## 文件配对和后台任务补充（PR #10）

- `GET /files?groupMedia=true` 按同一目录快照配对，再排序分页。命中的视频返回 `poster`，图片读取使用海报自己的 `id` 与 `rev`。切换展示模式后必须重置游标。未传参数或传 `false` 返回原始目录，搜索、同步、相册和下载也保留原始文件。
- `POST /folder-downloads` 要求与其他写请求相同的幂等键。返回 `kind=folder.download` 和只读展示字段 `folder`。枚举阶段总数未知，下载阶段按文件数计。单任务最多十万项，拒绝非法路径和大小写冲突，不覆盖已存在的不同大小文件。暂停、取消、重试走通用任务接口，取消保留已写入的文件。
- `library.scan`、`cinema.scan` 和两类 `collection.scan` 各有独立执行队列，返回 `libraryId`。提交后即可关闭表单，不需要轮询至成功才能继续添加。调用方按库展示状态，收到资料库变化后刷新内容。单独的文件操作队列仍按顺序运行。

### 四中心分批可见与预览

- 文件管理与中心共享 drive.db。GET /search 的 kind=reading 包含 book 以及 PDF、TXT、MD 文档，仅查已索引目录。已授权的已索引图书文件可用原 ID 临时阅读，不需要创建额外书库。
- 相册 incremental 扫描使用目录时间作为缺少 EXIF 时的时间，分批提交已发现文件。需要精确拍摄时间时使用选中项元数据任务或显式 full。GET /photos 返回 total 整数，变更后游标失效返回 410。folders=true 返回 Page<{path,count,coverId}>，folder 为精确父目录。anniversary 传本地日期，zone 传 IANA 时区，返回以往年份同月同日，排除缺失时间。
- GET /files/{fileId}/thumbnail 的 load=visible 对照片和音频返回 JPEG，找不到可用图时返回 404。优先缓存、站点提供的同源缩略图或内嵌预览，照片缺图时可能按需读取原件，超过 40 MiB 的原件不作完整解码。生成上限为同时两项。照片 load=lite 只读取最多 128 KiB，站点忽略 Range 时放弃原件回退，已有磁盘缓存仍可使用。磁盘缓存按站点身份、文件版本及尺寸隔离。
- GET /music/tracks 带 group 时先按全库搜索结果分组再分页，返回 Page<{id,name,count,cover:Song}>。带同一 group 和 groupKey=id 时返回组内 Page<Song>。GET /books 的 category 在分页前应用。GET /cinema/titles 的 category 可聚合同站点已添加的片库，省略时只查 libraryId，q 同时查原文件名。resume=true 只保留有未结束进度的条目。
