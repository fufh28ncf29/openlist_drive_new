# 本机内核

以仓库根目录 .github/workflows/embedded.yml 固定的两个提交分别检出 OpenList 和 OpenList-Mobile。保留上游许可证，分发前核对 AGPL 对应源码要求。

运行 `python3 backend/host/link.py pinned-core pinned-lib /absolute/new-directory`，在输出目录的 backend 运行 `go test -mod=mod -tags openlist_real,openlist_embedded -run '^TestLinkedCore$' ./internal/runtime`。桌面入口用相同参数构建 ./cmd/drive-sidecar。默认未链接构建使用 Stub。

移动端沿用相同生成目录及标签，并加 `nodynamic` 使用内置 HEIC 解码器。iOS 需 Apple SDK、CGO、drive_cgo、sqlite_cgo_compat、libsqlite3 和 -lsqlite3，入口 mobile/cbridge。Android 绑定 mobile 与 mobile/keyvault 后，在 Start 前调用 native/android/DriveKeyVault.java 的 install，传入当前配置的稳定非秘密 ID。平台验证单独编译 CGO 共享库与 gomobile 的 Java 接口，未制作 AAR。无安全密钥时只保留内存会话。单进程只尝试一次内核初始化，失败后重启进程。跨编译不覆盖 LiveContainer 真机环境。
