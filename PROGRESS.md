## OpenList 管理与迁移

- v0.3.0-device.1 已发布，只有本机 WebDAV 管理。下列改动在该版本之后进入 main。
- 已接入应用内「OpenList 后台管理」、按驱动定义添加存储、启停与移除挂载、官方 JSON 存储预览和选择性导入。见 [使用说明及限制](docs/NATIVE.md#openlist-后台管理)。
- 尚未覆盖完整服务端后台、旧数据库迁移、全量配置导入导出、导入后通用凭据编辑。接口规划不等于已交付功能。

## 工程进度

- 已完成｜2A–2J Go 服务、阶段 3 统一前端和四大中心。阶段 4 真实 OpenList、本机文件与 WebDAV 管理、续播与兼容转码、Android Keystore 接线。
- 核心入口｜native/{prepare,mobile,smoke}.py，backend/{host,cmd/drive-sidecar,mobile/cbridge,internal/transport/httpapi}，frontend/{src-tauri/src/lib.rs,src/{main,Video,Mounts,Restore,DriverForm}.tsx}。详见 docs/NATIVE.md。
- 遗留｜裸 Go 调试构建仍用 Stub。移动端仅 ARM64，真机与 LiveContainer、跨重启凭据、真实 NAS 和长视频拖动待验。兼容转换依赖 FFmpeg，输入输出各限 2 GiB。通用驱动编辑、旧库迁移、完整书源规则未完成。
