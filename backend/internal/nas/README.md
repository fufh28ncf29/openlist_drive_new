# NAS 接入与验证

四端都通过同一套本地 HTTP 和 WebSocket 接口使用这些适配器。字段见 [API_SPEC.md](../../API_SPEC.md) 第 8 节。

- 用 `POST /nas/devices` 登记服务。服务与端点 ID 在配置内唯一，数值较小的 priority 优先。建议用 HTTPS。HTTP 只接受回环地址、明确标记为 lan 的私网 IP 或标记为 tailscale 的相应 IP。
- `probe` 先无凭据探测首选地址。当前进程中如要切换端点，Tailscale 须匹配 Self.ID，其他服务须匹配受信任 TLS 公钥、路径与非空的 X-Drive-Service-ID 响应头。反向代理可配置该头。无身份证据时只尝试首选地址。重启、改配置或切换地址后重新登录。
- DSM 用账号和密码登录，返回 otpRequired 时带 otp 和新的幂等键重试。容器停止、重启需要 confirmImpact。提交及执行时都核对版本。Tailscale 读取可经 HTTP 访问的 LocalAPI status，需宿主提供受控的 LocalAPI 入口。
- 本机 OpenList 用 siteId，NAS OpenList 或 qBittorrent 用 serviceId。OpenList 使用站点绝对路径，qBittorrent 按站点和最长目录前缀映射到 containerPath。远端 URL 在任务中加密，没有宿主密钥时未执行的链接随进程退出失效。
- Job 成功表示提交或控制请求已获上游确认。GET /downloads 查询远端实际进度，后台每 15 秒轮询并发布 download.changed。多链接批次在内部保留全部远端 ID，remoteId 展示排序后的第一个。OpenList 反映 offline_download 阶段，不能据此认定后续转存已经完成。
- qBittorrent 支持暂停、恢复、校验和移除，默认保留文件。OpenList v4 只开放移除任务记录，不把取消或重试当作暂停、恢复。任务丢失、批次不完整和超时标记为 unknown，禁止自动重发写请求。
- 诊断只导出任务状态摘要和操作记录。下载需 Bearer 鉴权，ZIP 有效期 24 小时。临时缓存只清除超过一天且符合工作文件命名的文件，上传分片和原件不参与清理。

在 backend 目录运行 `go test -race ./internal/nas ./internal/runtime`。测试使用本地模拟服务，不登录私人设备。
