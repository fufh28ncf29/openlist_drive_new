# OpenList Drive New · 项目交接

2026-12-29 · [项目要求](AGENTS.md) · [P0 到 P2 待办与验收](docs/ROADMAP.md) · [Glass 功能对照](docs/GLASS_COMPARISON.md) · [备份、恢复与故障处理](docs/P0_RECOVERY.md)

**P0 六项均已有代码，整阶段仍待验收。** 本轮客户端代码基线 [b2217e7](https://github.com/fufh28ncf29/openlist_drive_new/tree/b2217e7c62d9a5886b840cde7190df41abc2a120)，可查看 [相对上轮交接的差异](https://github.com/fufh28ncf29/openlist_drive_new/compare/e16d9aa...b2217e7)。现有四端测试包 [v0.3.0-device.6](https://github.com/fufh28ncf29/openlist_drive_new/releases/tag/v0.3.0-device.6) 来自 `7b8d7d8`，没有本轮改动。未重新打包，Android 长期签名继续暂缓。

## 本轮交付

| 编号 | 可以核对的行为 | 下一项验收 |
| --- | --- | --- |
| [P0-01](docs/ROADMAP.md#p0-01) | iOS 新旧沙盒路径预检、坏库保护、启动阶段与 Go 堆采样、登录前诊断导出 | Android、iPhone、iPad、LiveContainer 无外部服务器冷启动和恢复，采集系统峰值 |
| [P0-02](docs/ROADMAP.md#p0-02) | 官方 JSON 导入按源盘依赖排序，检查已加载状态。失败项独立重试。缓存可单改，配置回退后读回核验 | 真实授权过期、WebDAV 与 Crypt 重启后列目录 |
| [P0-03](docs/ROADMAP.md#p0-03) | New 站点资料加密导出、预览、事务恢复与一次撤销。可选挂载凭据独立导入。Glass 离线转换和逐条报告 | 旧书签 CFI、真实库变体、掉电后重开和数量核对 |
| [P0-04](docs/ROADMAP.md#p0-04) | mpv、Media3、AVPlayer 进度桥，按播放会话和文件版本保存，旧流撤销与到期提示 | 移动端实际应用编译与播放、弱网、大于 2 GiB 原片及四端续播误差 |
| [P0-05](docs/ROADMAP.md#p0-05) | 空侧与批量删除保护，缺页拒绝，上传前缀校验，强 ETag 断流续读。个人资料按站点路径映射 | 下载进程重启恢复、离线并发和双机回放 |
| [P0-06](docs/ROADMAP.md#p0-06) | 按行虚拟化、年月输入、双指调大小、分页去重与保留已加载结果。失败扫描保留上次相册 | 实机折叠与旋转、焦点及选区、真实万项库性能 |

## 回归证据

- [后端](https://github.com/fufh28ncf29/openlist_drive_new/actions/runs/52517699557) · `b2217e7`。Go 格式、单元与竞态、静态检查和入口验证均通过。覆盖回退结果不可信、目录第 32 页超时或重页、扫描失败后重试、两套配置互传和撤销冲突。
- [真实内核与浏览器](https://github.com/fufh28ncf29/openlist_drive_new/actions/runs/52517699565) · `b2217e7`。TestLinkedCore、TypeScript、3 项联调、17 项浏览器回归通过。加密挂载导出后移除再导入，预览检查不返回 addition。测试使用合成备份和隔离站点。
- [媒体集成](https://github.com/fufh28ncf29/openlist_drive_new/actions/runs/52517699832) · `b2217e7`。[桌面播放工具](https://github.com/fufh28ncf29/openlist_drive_new/actions/runs/52514020656) · `7d32cab`，覆盖 Windows 与 macOS 样片。[平台适配](https://github.com/fufh28ncf29/openlist_drive_new/actions/runs/52515517100) · `29f0b23`。
- [原生宿主](https://github.com/fufh28ncf29/openlist_drive_new/actions/runs/52514020708) · `7d32cab`。Windows、macOS、Android 和 iOS 四项原生宿主检查全部通过。该任务验证对应提交的桥接与宿主，不覆盖最新代码的四端安装。Android 原生检查覆盖 JNI 符号，Media3 Java 的完整应用编译需单独验证。
- 本地 Python 3.9.6 运行 `python3 -m unittest discover -s packaging`，7 项通过。含新旧数据库快照与 WAL 样例，以及按块计算 SHA-256 的兼容修正。没有改动签名策略。

### 可复现检查

用 [AGENTS.md](AGENTS.md) 中的命令运行完整检查。单独排查时，从仓库根目录执行以下命令。所有测试均使用合成数据和临时目录。

```sh
(cd backend && go test -race ./internal/openlist ./internal/transfer ./internal/store ./internal/sync ./internal/transport/httpapi)
(cd backend && go test -race -run 'TestAlbumTimeoutKeepsLastSnapshot|TestTwoDeviceReplication|TestSyncPreviewConflictAndDeletion' ./internal/runtime)
python3 -m unittest discover -s packaging
```

[真实内核工作流](.github/workflows/embedded.yml) 固定上游源码后启动隔离服务。联调用例在 [linked.spec.ts](frontend/tests/linked.spec.ts)，相册布局和分页在 [drive.spec.ts](frontend/tests/drive.spec.ts)。保留数据、禁用自动删除、回退到上次可用客户端是实测失败时的优先措施。测试前使用独立配置目录，避免不同版本共用正在写入的 SQLite 文件。

## 接手顺序

先核对 main 和本地修改，按 [恢复手册](docs/P0_RECOVERY.md) 建隔离样例。没有设备时先继续 P0-03 的旧书签映射与中断恢复。有设备时优先 P0-01，随后验证播放与相册。保留上次稳定客户端和原始数据库。需要回退时先撤销未修改的新增资料，挂载单独核对，迁移报告与旧库保存在本机。不要用旧版应用的数据目录做破坏性测试。

架构、第三方复用和交付约束见 [AGENTS.md](AGENTS.md)。运行接口变化见 [API_SPEC.md](backend/API_SPEC.md)，原生联调方式见 [NATIVE.md](docs/NATIVE.md)。