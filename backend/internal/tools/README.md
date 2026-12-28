# 媒体工具

启动进程前由可信宿主指定绝对路径 DRIVE_FFMPEG、DRIVE_FFPROBE、DRIVE_RCLONE。GET /v1/tools 只返回能力、版本和不可用原因。禁止前端提供命令或可执行路径。无子进程能力的宿主仍可使用 Go 图片解码和缩略图。

POST /v1/tools/media 提交 probe、frame、thumbnail。图片上限 40 MiB，显式视频任务使用私有临时目录，上限 2 GiB。缩略图以 fileId、rev、edge 区分，输出 JPEG。成功后可下载 Job.artifact，24 小时过期。Rclone 引擎仅用于将授权输入流 rcat 到临时文件，随后统一校验和提交目标。使用它会增加本地临时空间占用。

媒体进度和标签当前写入本机 SQLite；多设备同步仍需接入同步层。

用户主动选择 compatible 后才会把视频暂存并转成 H.264/AAC MP4，最多 1080p。输入和输出各限 2 GiB，转换最长 45 分钟，须配置含 libx264 的 FFmpeg。副本通过受鉴权的 /artifacts/{id} 分段读取，24 小时后过期。处理期间需要额外磁盘空间，不会覆盖源文件。
