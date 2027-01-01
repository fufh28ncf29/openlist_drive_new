# P0 恢复与故障检查

本文适用于 2026-12-29 这一轮 main 源码。早期 device.6 安装包没有新增的资料恢复入口。先保留 Glass 应用、原库和原始备份，确认新客户端能打开文件后再处理旧环境。

## 按手里的文件选择入口

| 文件 | 入口 | 实际写入 |
| --- | --- | --- |
| OpenList 官方后台 JSON | OpenList 后台管理 → 导入备份 | 仅勾选且通过校验的本机存储。原有同路径配置优先 |
| New 加密 JSON | 服务与诊断 → 资料备份与恢复 | 当前已登录站点的收藏、媒体范围、进度、媒体标签、已看、文件书签和歌单。资源偏好可单独勾选 |
| New 加密 JSON 内的挂载 | 本机存储 → 导入备份 | 另行预览、确认，按依赖顺序写入本机 OpenList |
| Glass SQLite | 在离线副本上运行下方转换器，然后将 `glass-profile.json` 送入「资料备份与恢复」 | 只增补可对应的个人资料。`report.json` 是本地核对清单 |

### 在新设备恢复

1. 先启动本机内核或登录目标站点。账号、登录会话、管理员、监听地址和本机根目录都由新设备管理。备份中的站点名称仅帮助识别来源。路径相同不保证文件内容相同，确认来源与目标账号相符后再操作。
2. 先恢复必要挂载。若 Crypt 提示等待源盘，检查源盘是否已授权、启用并加载。可点击「核对并仅重试失败项」。如果已保存但未加载，进入已有挂载处理授权。修改缓存时无需重填凭据，替换连接配置仍需重新输入。
3. 在「服务与诊断」更新搜索索引。预览个人资料时核对新增、重复、未识别和未索引数量。媒体目录仅恢复定义，需重新扫描。缺少关联的歌曲会使整张歌单跳过，补全索引后可重试。离线书源、相册独立编辑、任务、同步规则和原文件不随资料迁移。
4. 恢复只向本机资料库新增缺失项。只有显式选择才覆盖全局并发和缓存预算。预览结果失效时重新预览。可撤销本站最近一次有写入的资料恢复。若对应记录已被修改、删除或重新扫描导致版本变化，整次撤销会被拒绝，保留后续工作。撤销不移除挂载。后续同步产生的远端变化需单独核对。

### 从 New 导出

设置至少 10 个字符的独立密码。默认不包含挂载凭据。额外勾选时仅导出受客户端管理、已启用且在允许列表中的本机挂载，校验失败会中止导出。完成后核对文件是否实际保存，妥善保管密码。导入文件最大 16 MiB，New 加密前载荷最大 11 MiB，个人资料一次最多 50,000 条。大批量受数据库事务时限影响，尚未实测上述上限。

## Glass 转换

在旧设备上完全退出 Glass。对每份数据库分别操作，保留同名 `-wal`。先取得旧库里准确的 `site_id`，不同账号分目录输出。下面的站点名和路径仅为示例。

```sh
python3 packaging/glass_profile.py /backup/metadata.db --site old-site-id --out ./glass-metadata
python3 packaging/glass_profile.py /backup/glass-engine.db --site old-site-id --out ./glass-engine
# 同时核对两份库中的跨库重复范围与键冲突：
python3 packaging/glass_profile.py /backup/metadata.db /backup/glass-engine.db --site old-site-id --out ./glass-merged
```

工具将文件复制到临时目录，在副本上只读查询，核对源文件前后摘要和 SQLite 完整性。WAL 模式缺日志时默认拒绝，含未提交热回滚日志（`-journal`）也会拒绝；仅在已确认所有事务都写回主库的情况下使用 `--checkpointed`。数据库正在变化、损坏或来源不确定时停止，勿将原库覆盖到 New 的 `drive.db`。输出文件使用临时文件 `fsync` 后原子替换写入 `0700` 私有目录。

转换依据为 [Glass Go 表定义](https://github.com/fufh28ncf29/OpenListDrive-Glass/blob/5c914e6d1530fe77a739ac232c4418fc31abea41/engine-go/internal/db/store.go)、[Windows/macOS 共享表定义](https://github.com/fufh28ncf29/OpenListDrive-Glass/blob/5c914e6d1530fe77a739ac232c4418fc31abea41/shared/sqlite-schema-v1.sql) 与平台库实现。这是独立的离线格式适配器，没有引入 Glass 的数据库实现或后台服务。RFC 4122 UUID 形式的 `site_id` 按大小写无关匹配（兼容 macOS 大写与 Windows 小写 UUID），其他自定义站点 ID 严格区分大小写。

| 原表 | 转换与核对规则 |
| --- | --- |
| favorites | 保留路径，跳过删除标记（兼容无 `deleted` 列的旧库） |
| library_scopes、photo_sources、gallery_settings | 兼容 Glass 字段变体（`movie→movies`、`tv→series`、`video_personal→personal`、Windows `gallery_settings` 与 macOS `photo_sources`），默认递归、无排除规则。按 `(kind, root.path)` 生成稳定键并在跨表、跨库及导入目标站点时自动拦截重复范围（`duplicate_scope`） |
| playback_progress | 音视频秒转毫秒；有独立 `watched` 列才按其取值恢复已看；`kind='book'` 的 `0..1` 小数进度不转为毫秒。`.epub` 合法 CFI 进入待核验队列（`pending_cfi_resolution`），`.pdf` 明确正整数页码转为 `page`，`bookmarks_json` 逐条校验，其余不明位置或书签保留在报告 |
| music_playlists | 只处理由站点绝对路径组成的列表。以站点、表和旧主键生成稳定的新键 |
| book_highlights、asset_tags | `.epub` 合法 CFI 进入 `pending_cfi_resolution`，导入预览时由 Go 读取当前站点已索引的真实 EPUB（校验 OPF `<spine>` 与 XHTML DOM），确认后写入章节偏移并保留可逆 `cfi`；未索引、非 EPUB、不可读或无法确认的 CFI 绝不猜测写入，在预览 `reasons` 与报告中明确列出。`asset_tags` 描述性元数据不作为用户标签，仅写入报告 |

`report.json` 记录源快照指纹、表名、旧主键、转换状态与跨库冲突（`conflicts`）。多库联合转换时，同键同值自动去重（`duplicate_scope` / `duplicate_identical`），同键值不一致或“有效/已删除”冲突会撤回写入并列入 `conflicts`。两个输出都是**明文私密文件**，可能含私人路径与歌单，仅保存在本机受保护目录，不上传仓库或诊断工单。真实旧设备生产库仍需在隔离目录中核对前后数量与路径。

## 出现故障时

- 本机启动失败时，在登录页导出启动诊断或先连接远端。Go 接口必须已经启动。内核前置检查失败时保留原数据库。记录设备、容器、冷启动次数、是否从后台恢复和最后一个阶段。诊断里的 Go 堆采样不能代表进程的内存峰值。
- 远端到本地下载若响应提供强 ETag 与总长，会在目标目录写入 `.drive-dl-*.part` 并在 SQLite 持久化已 `fsync` 的偏移与前缀 SHA-256，进程重启或网络中断后通过任务「重试」可从断点续读；未提交尾字节会自动截断，前缀损坏自动从 0 重下，远端文件变更导致 ETag 或区间失配时清除旧暂存并报冲突（再次重试拉取新版）；显式取消任务会清理暂存与断点。分片上传同样持久化每片 SHA-256，重启或掉电后首次查询、续传和完成前均复核已确认前缀，前缀损坏或短缺会返回 409，绝不补零拼接。
- 跨设备同步需选择同一远端目录、不同设备 ID、对应账号和相同同步范围。先在两端建立索引。本地仍有待处理队列时，需先同步完成再切换目录、设备 ID 或取消对应范围勾选。遇到缺序号或文件未关联时游标不会前移，补齐对象和索引后重试即可恢复。仅同步后续变更。同步目录包含路径及个人资料明文，仅使用私有目录，不混用旧版 Glass 日志。
- 同步预演不写文件。启用删除传播后，删除目标是目标端规则目录里的 `.drive-trash/<随机目录>/`。一侧没有文件或一轮预计移除至少 10 项时，进入逐项确认。发现大小写或 Unicode 规范化冲突时先解决命名歧义。该目录没有自动清理或网盘全局回收站功能。
- 原生串流过期、换片、退出登录或文件版本变化后旧地址立即失效；无 Range 源请求分段返回 416，顺序流正常返回 200；播放异常可回退内置预览。桌面走 mpv 私有单向进度文件，移动端走 Media3 / AVPlayer 事件。回放进度由当前文件版本和播放会话约束，原生播放期间本地频繁保存，跨设备增量按首个有效样本、间隔至少一分钟及有效结束样本发送。

## Windows 本机内核启动

完全退出旧版后覆盖安装。保留原配置和数据目录。不要删除 `data.db`、`drive.db` 或通过重装清空数据来处理启动超时。等待时可先连接远端。

| 导出诊断中的阶段 | 检查项目 |
| --- | --- |
| `admin_token_timeout` / `admin_token_failed` | 同一配置是否被另一个 OpenList 进程占用，目录是否可写 |
| `server_timeout` | 本机回环是否可用，延迟启动和初始化是否超过 90 秒 |
| `site_path_invalid` | `site_url` 的路径是否对应官方 API 路由 |
| `admin_auth_failed` / `local_auth_failed` | 区分官方内核拒绝认证和客户端建立会话失败 |
| `storage_failed` / `process_exit` | 分别检查本机文件目录权限和官方进程意外退出 |

请只提供脱敏诊断。不要上传数据库、含密钥的配置或管理令牌。旧版的 `initialization_failed` 无法单独判断具体原因。
