# P1-03 · Windows 按需文件

2026-12-31 · 起点 `c653a8b` · [项目交接](../PROGRESS.md) · [接口](../backend/API_SPEC.md) · [任务](ROADMAP.md#p1-03)

## 使用方式

1. 在 Windows x64 客户端连接站点，先用两个互不包含的小型测试目录，各放一个同名文本文件。不要将生产目录作为首次测试样例。
2. 在文件管理中右键文件夹，选择「Windows 按需文件」→「连接资源管理器」。任务会枚举目录并建立占位文件。首次打开文件时由当前站点按需提供内容，应用和站点会话需要可用。
3. 从「同步」或同一窗口打开资源管理器。对单个文件可以「固定离线」或「释放空间」。任务受理后等待最终状态。再次进入窗口会重新查询，也可以点「刷新系统状态」。
4. 关闭编辑器后，如果状态为「本机有未同步的修改」，选「上传编辑副本」会在原目录创建带任务编号的新文件。上传前检查同名项，上传后核对远端大小。核对内容后再自行决定如何保留两份文件。若请求超时，先查目标目录，避免重复上传。
5. 「暂停连接」仅断开该根的按需读取，保留注册、本地文件和远端原件。再次连接可补齐新文件。此入口与原有 rclone + WinFsp 盘符独立。

## 实现和数据边界

- [共享页面](../frontend/src/CloudFiles.tsx) 通过 `/v1/cloud-files` 和既有任务接口操作。[Tauri](../frontend/src-tauri/src/cloud_files.rs) 仅允许打开规范化后仍位于当前配置内的 64 位十六进制目录。macOS、iOS、Android 和其他架构不显示此入口。
- [Go 业务层](../backend/internal/transport/httpapi/cloud_files.go) 复用 `drive.db` 的记录存储，按站点保存根、账号、目录、文件 ID 和暂停状态，无新增表或旧库迁移。站点、地址、账号和云端目录决定本机根标识。目录位于当前配置下的 `CloudFiles/<rootId>`。禁止客户端指定磁盘路径、嵌套挂载和未知身份文件接管。
- [Windows 适配](../backend/internal/cloudfiles) 使用系统 Cloud Filter。按需读取验证根、站点会话、路径、文件 ID、版本、长度和修改时间。分块传送，取消请求会中断上游读取。没有可靠长度或修改时间、遇到 Windows 冲突名称、超过 10 万个条目或 64 层时停止补齐，保留已建内容。根在扫描中、失败或中断后显示「目录尚未补齐」，可重新执行补齐，完成后才切换到已连接。
- 应用释放前再次向站点查询，获取独占句柄，复核占位身份、InSync 和 ModifiedDataSize。操作后核实取消固定、OnDiskDataSize 为零，再用新句柄复读。窗口展示占位文件内容的本机字节数，文件系统元数据仍可占用空间。未同步、版本不一致、正在占用或状态不可核实均不能报告释放成功。
- 外部固定变化由目录属性通知触发，合并通知后按当前属性、站点及文件状态复核。成功时发送 `cloud.changed`。通知不等同于成功，窗口还会轮询。文件忙、离线或通知丢失时可能需要关闭占用程序后从应用重试。
- 本轮只支持保留占位身份的原位编辑。编辑另存不会清理本地修改，也不会自动覆盖原件。编辑器用临时文件替换原件、改名、远端删除或变更导致身份不符时，先将编辑内容保存到根外。没有自动双向覆盖、删除或清理注册。依赖上游目录元数据，无法识别保持相同大小和修改时间的内容变化。远端校验到执行之间存在并发窗口。

## 回归与真机验收

在仓库的 `backend` 目录执行下列测试。原生测试在临时目录中注册并清理自己的根，不操作用户的同步目录。

```powershell
$env:DRIVE_REQUIRE_CFAPI = "1"
go test -v -count=1 -timeout 3m ./internal/cloudfiles
go test -v -count=1 -timeout 4m -run TestWindowsCloudDrive ./internal/runtime
```

- `TestCloudFilterRoundTrip` 检查错误身份、固定、释放、使用另一个句柄改变固定属性、重连再打开、修改保护和编辑读取。另一个句柄模拟外部操作，仍需核对实际右键菜单。
- `TestWindowsCloudDrive` 使用真实 Windows 过滤器和临时 HTTP 站点，覆盖两个根独立恢复、文件读取、修改保护、另存副本、旧版本拒绝和远端变更。非 Windows 运行环境另测能力关闭。浏览器用受控响应检查禁用、失败和成功状态。
- [ ] 在 Windows 客户端验证资源管理器入口、状态图标、固定和「释放空间」菜单可用。记录两种入口操作前后的系统属性、占用空间和应用读数，退出重启再查。不要将运行器测试写成物理设备结果。
- [ ] 在真实网盘测试大文件中断、断网后恢复、重启、账号切换、多个目录、编辑器替换保存、并发修改和大量目录通知。失败时保留本机编辑和原件。若需自动化解冲突，先定义可验证的远端版本条件与用户授权。

## 来源和回退

[Glass 的 CloudFiles 目录](https://github.com/fufh28ncf29/OpenListDrive-Glass/tree/5c914e6d1530fe77a739ac232c4418fc31abea41/windows/src/OpenListDrive.CloudFiles)（MIT）中的 `CloudFilesProvider.cs`、`CloudSyncRootManager.cs`、`CfApiNative.cs` 用于核对行为。未引入独立 C# 服务。沿用 [golang.org/x/sys/windows v0.45.0](https://pkg.go.dev/golang.org/x/sys@v0.45.0/windows)（BSD-3-Clause），按 Windows SDK `um/cfapi.h` 的 x64 ABI 调用系统 `CldApi.dll`，不分发 DLL。没有更换 OpenList 内核或新增二进制。

回退前先另存、核验所有修改，确保需要离线使用的文件在根外已完整备份，再逐个暂停连接。退回先前代码或继续使用原盘符。旧客户端不会为这些占位文件提供内容。保留配置、数据库和目录，禁止直接删除未确认的占位文件或把整个目录当作缓存清理。
