# OpenList Drive New · 项目交接

**先读 [项目要求与架构边界](AGENTS.md)，再查 [Glass 功能对照](docs/GLASS_COMPARISON.md) 和 [剩余任务与验收](docs/ROADMAP.md)。** 下一项建议从 [P0-02](docs/ROADMAP.md#p0-02) 的官方备份异常处理开始。设备可用时补 [P0-01](docs/ROADMAP.md#p0-01)。

最近核对的四端测试版为 [v0.3.0-device.6](https://github.com/fufh28ncf29/openlist_drive_new/releases/tag/v0.3.0-device.6)。客户端提交为 `7b8d7d8`，对照基线为 `f4b869f`。接手时先检查最新 main 的增量。

- 已接入｜Go 服务、四端共用界面与四大中心、内嵌 OpenList、内置预览续播与桌面兼容转码、Android Keystore。v0.3.0-device.1 后新增应用内后台、按驱动添加和启停挂载、官方 JSON 存储预览与选择性导入、导入项重新配置。桌面包集成 mpv、FFmpeg、ffprobe，移动端接入 Media3 和 AVPlayer。
- 核心入口｜native/{prepare,mobile,smoke}.py，backend/{host,cmd/drive-sidecar,mobile/cbridge,internal/transport/httpapi}，frontend/{src-tauri/src/lib.rs,src/{main,Video,Mounts,DriverForm,Restore}.tsx}。详见 [使用说明](docs/NATIVE.md)。
- 遗留｜裸 Go 调试构建仍用 Stub。全量配置导入导出、部分字段保留更新、旧库迁移和完整书源规则未完成。移动端仅 ARM64，真机、LiveContainer、跨重启凭据、真实 NAS 和长视频拖动待验。兼容转换输入输出各限 2 GiB。原生播放未回写进度。临时签名 APK 与旧包独立。
