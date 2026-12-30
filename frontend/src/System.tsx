import { Profile } from "./Profile";
import { Mounts } from "./Mounts";
import { useState } from "react";
import { Activity, RefreshCw, Download } from "lucide-react";
import { cache as siteCache, write, download, type Site, type Status } from "./api";
import { Modal, IconButton, Empty, bytes, date, Spinner } from "./ui";
import {
  usePages,
  useResource,
  field,
  submit,
  useWork,
  WorkForm,
  refresh,
} from "./workspace";

type Settings = {
  rev: string;
  parallel: number;
  logLevel: string;
  cacheBytes: string;
};
type Log = {
  at: string;
  level: string;
  module: string;
  message: string;
  requestId: string;
  action: string;
  outcome: string;
};
type StatusInfo = Status & {
  version: string;
  tools: {
    name: string;
    available: boolean;
    version?: string;
    reason?: string;
  }[];
};
type Cache = {
  thumbnailBytes: string;
  metadataBytes: string;
  temporaryBytes: string;
};
function Resources({ config, close }: { config: Settings; close: () => void }) {
  const w = useWork();
  return (
    <Modal label="资源与日志" close={close}>
      <WorkForm
        label="保存设置"
        busy={w.busy}
        save={(d) =>
          w.run(async () => {
            await write(
              "/settings",
              {
                parallel: Number(field(d, "parallel")),
                logLevel: field(d, "level"),
                cacheBytes: field(d, "cache"),
              },
              "PATCH",
              config.rev,
            );
            refresh("resource");
            close();
          })
        }
      >
        <label>
          并发数
          <input
            type="number"
            min="1"
            max="128"
            required
            name="parallel"
            defaultValue={config.parallel}
          />
        </label>
        <label>
          缓存预算（字节）
          <input
            inputMode="numeric"
            pattern="[0-9]+"
            name="cache"
            defaultValue={config.cacheBytes}
            required
          />
        </label>
        <label>
          日志级别
          <select name="level" defaultValue={config.logLevel}>
            {["error", "warn", "info", "debug"].map((v) => (
              <option key={v}>{v}</option>
            ))}
          </select>
        </label>
      </WorkForm>
      {w.status}
    </Modal>
  );
}
function AccessForm({ site, work, close }: {
  site: Site; work: ReturnType<typeof useWork>; close: () => void;
}) {
  const [value, setValue] = useState(site.readOnlyPaths ?? "");
  return (
    <WorkForm busy={work.busy} label="保存只读策略" save={() =>
      work.run(async () => {
        const readOnlyPaths = value.split(/\r?\n/).filter(Boolean).join("\n");
        const updated = await write<Site>("/sites/" + site.id, { readOnlyPaths }, "PATCH", site.rev);
        if (updated.readOnlyPaths !== readOnlyPaths) throw Error("只读设置未生效，请刷新站点");
        for (const queryKey of [["sites"], ["resource", "/sites"]]) {
          await siteCache.cancelQueries({ queryKey, exact: true });
          siteCache.setQueryData<Site[]>(queryKey, rows =>
            rows?.map(item => item.id === site.id ? updated : item));
        }
        await siteCache.invalidateQueries({ queryKey: ["sites"], exact: true });
        close();
      })
    }>
      <label>只读目录
        <textarea name="roots" rows={2} value={value} onChange={e => setValue(e.target.value)}
          placeholder="例如 /照片，每行一个绝对路径" />
      </label>
      <small>填 / 保护全站，留空解除。会中止当前站点正在执行的请求。有只读目录时，客户端同时限制后台配置写入。此策略只在本客户端生效。</small>
    </WorkForm>
  );
}

function Sites({ close }: { close: () => void }) {
  const sites = useResource<Site[]>("/sites");
  const w = useWork();
  return (
    <Modal label="管理站点" close={close}>
      <div className="work-stack">
        {sites.data?.map((s) => (
          <div className="work-block" key={s.id}>
            <strong>
              {s.name} · {s.authenticated ? "已登录" : "未登录"}
            </strong>
            {s.kind === "webdav" && <small>独立 WebDAV</small>}
            <AccessForm key={s.rev} site={s} work={w} close={close} />
            {s.kind === "embedded" ? (
              <small>内嵌 OpenList</small>
            ) : (
              <>
                <WorkForm
                  busy={w.busy}
                  label="保存站点"
                  save={(d) =>
                    w.run(async () => {
                      const baseUrl = field(d, "url");
                      if (
                        baseUrl !== s.baseUrl &&
                        !window.confirm("修改地址后需要重新登录，确认继续？")
                      )
                        return;
                      await write(
                        "/sites/" + s.id,
                        { baseUrl, name: field(d, "name") },
                        "PATCH",
                        s.rev,
                      );
                      refresh("sites", "resource");
                      close();
                    })
                  }
                >
                  <label>
                    名称
                    <input name="name" required defaultValue={s.name} />
                  </label>
                  <label>
                    地址
                    <input
                      name="url"
                      type="url"
                      required
                      defaultValue={s.baseUrl}
                    />
                  </label>
                </WorkForm>
                <button
                  className="btn"
                  disabled={w.busy}
                  onClick={() => {
                    if (
                      window.confirm("解绑 " + s.name + "？保留站点上的文件。")
                    )
                      w.run(async () => {
                        await write(
                          "/sites/" + s.id,
                          undefined,
                          "DELETE",
                          s.rev,
                        );
                        refresh("sites", "resource");
                        close();
                      });
                  }}
                >
                  解绑站点
                </button>
              </>
            )}
          </div>
        ))}
        {sites.error && <Empty error={sites.error} />}
        {w.status}
      </div>
    </Modal>
  );
}
function Logs({ audit, close }: { audit: boolean; close: () => void }) {
  const [level, set] = useState("");
  const list = usePages<Log>(
    "/diagnostics/" +
      (audit ? "audit" : "logs" + (level ? "?level=" + level : "")),
  );
  return (
    <Modal
      className="wide"
      label={audit ? "操作审计" : "运行日志"}
      close={close}
    >
      {!audit && (
        <select
          aria-label="日志筛选"
          value={level}
          onChange={(e) => set(e.target.value)}
        >
          <option value="">全部级别</option>
          {["info", "warn", "error"].map((v) => (
            <option key={v}>{v}</option>
          ))}
        </select>
      )}
      <div className="work-stack">
        {list.items.map((v, i) => (
          <div className="work-block" key={i}>
            <small>
              {date(v.at)} · {audit ? v.outcome : v.level}
            </small>
            <strong>{audit ? v.action : v.module}</strong>
            {v.message && <p>{v.message}</p>}
            <small>{v.requestId}</small>
          </div>
        ))}
        {list.footer}
        {list.ready && !list.items.length && "暂无记录"}
      </div>
    </Modal>
  );
}

type DesktopMountInfo = {
  supported: boolean;
  defaultMountPoint: string;
  capabilities: {
    supported: boolean;
    platform: string;
    rcloneAvailable: boolean;
    rcloneVersion?: string;
    finderWebdav: boolean;
    rcloneNfsmount: boolean;
    rcloneFuset: boolean;
    rcloneWinfsp: boolean;
    rcloneLinuxFuse: boolean;
    recommendedEngine?: string;
  };
  hardware: { totalRamBytes: number; cacheFreeBytes: number; cpuCount: number };
  plans: Record<string, { preset: string; summary: string; vfsCacheMode: string; vfsCacheMaxSizeMb: number }>;
  mounts: {
    id: string;
    engine: string;
    preset?: string;
    remotePath: string;
    mountPoint: string;
    sourceUrl?: string;
    status: string;
    summary?: string;
    bwLimit?: string;
  }[];
};

function DesktopMounts({ site, close }: { site: string; close: () => void }) {
  const info = useResource<DesktopMountInfo>("/desktop/mounts");
  const w = useWork();
  const [preset, setPreset] = useState<"streaming" | "light" | "high_throughput">("streaming");
  const [engine, setEngine] = useState("");
  const data = info.data;
  const caps = data?.capabilities;
  const activeEngine = engine || caps?.recommendedEngine || (caps?.finderWebdav ? "finder_webdav" : "rclone_mount");
  const plan = data?.plans?.[preset];
  const canMount = Boolean(
    caps &&
      (caps.finderWebdav ||
        caps.rcloneNfsmount ||
        caps.rcloneWinfsp ||
        caps.rcloneFuset ||
        caps.rcloneLinuxFuse),
  );

  return (
    <Modal label="桌面虚拟盘与 Finder 挂载" className="wide" close={close}>
      <div className="work-stack">
        {info.error ? (
          <Empty error={info.error} />
        ) : !data ? (
          <Spinner />
        ) : (
          <>
            <section className="work-block">
              <strong>本机挂载引擎探测（{caps?.platform}）</strong>
              <small>
                rclone：{caps?.rcloneAvailable ? caps.rcloneVersion || "已就绪" : "未配置"}
                {caps?.platform === "darwin" &&
                  ` · Finder WebDAV：${caps.finderWebdav ? "可用（免证书）" : "不可用"} · rclone NFS：${caps.rcloneNfsmount ? "可用" : "需 rclone"} · FUSE-T：${caps.rcloneFuset ? "已安装" : "未安装"}`}
                {caps?.platform === "windows" &&
                  ` · WinFsp：${caps.rcloneWinfsp ? "已安装" : "未安装（请安装 WinFsp 以启用 rclone 盘符挂载）"}`}
                {caps?.platform === "linux" &&
                  ` · /dev/fuse：${caps.rcloneLinuxFuse ? "可用" : "不可用"}`}
              </small>
              {plan && <small>自动调优（Glass RcloneAutoTuner）：{plan.summary}</small>}
              <small>
                仅监听本机回环（127.0.0.1），WebDAV 凭据经混淆环境变量传入，绝不暴露至局域网或进程命令行。
              </small>
            </section>

            <section className="work-block">
              <strong>新建系统盘挂载</strong>
              <WorkForm
                busy={w.busy || !canMount}
                label={canMount ? "挂载到系统文件管理器" : "当前环境缺少可用挂载驱动"}
                save={(d) =>
                  w.run(async () => {
                    await write("/desktop/mounts", {
                      siteId: site,
                      engine: activeEngine,
                      preset,
                      remotePath: field(d, "remotePath") || "/",
                      mountPoint: field(d, "mountPoint") || data.defaultMountPoint,
                      username: field(d, "username") || undefined,
                      password: String(d.get("password") || "") || undefined,
                      bwLimit: field(d, "bwLimit") || undefined,
                      readOnly: d.get("readOnly") === "on",
                    });
                    await info.refetch();
                  }, "已发起系统挂载")
                }
              >
                <label>
                  挂载引擎
                  <select
                    aria-label="挂载引擎"
                    value={activeEngine}
                    onChange={(e) => setEngine(e.target.value)}
                  >
                    {caps?.finderWebdav && (
                      <option value="finder_webdav">macOS Finder 原生 WebDAV（免证书/免 FUSE）</option>
                    )}
                    {caps?.rcloneNfsmount && (
                      <option value="rclone_nfsmount">rclone NFS 挂载（macOS 内置，推荐）</option>
                    )}
                    <option value="rclone_mount">rclone mount（WinFsp / FUSE-T / Linux FUSE）</option>
                  </select>
                </label>
                {activeEngine !== "finder_webdav" && (
                  <label>
                    VFS 缓存档位
                    <select
                      aria-label="VFS 缓存档位"
                      value={preset}
                      onChange={(e) => setPreset(e.target.value as typeof preset)}
                    >
                      <option value="streaming">影音流畅（推荐，自动递增分块）</option>
                      <option value="light">轻量省空间（仅写缓存）</option>
                      <option value="high_throughput">高速大文件（大缓存多线程）</option>
                    </select>
                  </label>
                )}
                <label>
                  远端挂载路径
                  <input name="remotePath" defaultValue="/" placeholder="/" required />
                </label>
                <label>
                  本机挂载点 / 盘符
                  <input
                    name="mountPoint"
                    defaultValue={data.defaultMountPoint}
                    placeholder={caps?.platform === "windows" ? "O:" : "/Volumes/OpenListDrive"}
                    required
                  />
                </label>
                <label>
                  WebDAV 账号（独立 DAV 留空自动复用）
                  <input name="username" placeholder="admin" autoComplete="off" />
                </label>
                <label>
                  WebDAV 密码（可选）
                  <input name="password" type="password" autoComplete="off" />
                </label>
                {activeEngine !== "finder_webdav" && (
                  <label>
                    带宽上限（可选，如 20M 或 10M:2M）
                    <input name="bwLimit" placeholder="留空不限速" />
                  </label>
                )}
                <label className="work-row">
                  <input type="checkbox" name="readOnly" />
                  <span>以只读模式挂载</span>
                </label>
              </WorkForm>
            </section>

            <section className="work-block">
              <strong>当前已挂载卷（{data.mounts.length}）</strong>
              {data.mounts.length === 0 ? (
                <small>暂无活动系统挂载卷。</small>
              ) : (
                data.mounts.map((m) => (
                  <div className="work-row" key={m.id}>
                    <div className="flex-1 min-w-0">
                      <strong>
                        {m.mountPoint} · {m.engine}
                      </strong>
                      <small className="block truncate">
                        {m.remotePath}
                        {m.summary ? ` · ${m.summary}` : ""}
                        {m.bwLimit ? ` · 限速 ${m.bwLimit}` : ""}
                      </small>
                    </div>
                    <button
                      className="btn"
                      disabled={w.busy}
                      onClick={() =>
                        w.run(async () => {
                          await write("/desktop/mounts/" + encodeURIComponent(m.id), undefined, "DELETE");
                          await info.refetch();
                        }, "已卸载")
                      }
                    >
                      卸载
                    </button>
                  </div>
                ))
              )}
            </section>
            {w.status}
          </>
        )}
      </div>
    </Modal>
  );
}
export function System({ site, dav }: { site: string; dav: boolean }) {
  const health = useResource<StatusInfo>("/status"),
    config = useResource<Settings>("/settings"),
    cache = useResource<Cache>("/cache"),
    index = useResource<{
      count: string;
      updatedAt: string | null;
      complete: boolean;
    }>("/index/status?path=%2F&siteId=" + site);
  const [mode, show] = useState("");
  const w = useWork(),
    close = () => show("");
  const v = health.data;
  return (
    <div className="browser system-page">
      <div className="page-title">
        <h1>服务与诊断</h1>
        <IconButton
          label="刷新状态"
          icon={RefreshCw}
          onClick={() => refresh("resource")}
        />
      </div>
      <div className="scroll">
        <div className="work-stack">
          {health.error ? (
            <Empty error={health.error} />
          ) : v ? (
            <section className="work-block">
              <div className="work-row">
                <Activity size={19} className="accent" />
                <strong>本地服务 {v.version}</strong>
                <span>{v.ready ? "运行中" : "已暂停"}</span>
              </div>
              <div className="work-row">
                <strong>内嵌 OpenList</strong>
                <small>
                  {v.capabilities.localKernel
                    ? [v.kernel.state, v.kernel.stage].filter(Boolean).join(" · ")
                    : "未链接 · 远端站点模式"}
                </small>
              </div>
              {!v.capabilities.persistentCredentials && <p role="status">安全存储不可用，远程站点会话仅本次有效。</p>}
              {v.tools?.map((t) => (
                <div className="work-row" key={t.name}>
                  <strong>{t.name}</strong>
                  <small>
                    {t.available
                      ? t.version
                          ?.replace(/^.*?version\s+/i, "")
                          .split(/\s/)[0] || "可用"
                      : "未配置"}
                  </small>
                </div>
              ))}
              <div className="work-actions">
                <button className="btn" onClick={() => show("sites")}>
                  管理站点
                </button>
                <button className="btn" onClick={() => show("profile")}>资料备份与恢复</button>
                {v.capabilities.desktopMounts && (
                  <button className="btn" onClick={() => show("desktop-mounts")}>
                    系统盘挂载
                  </button>
                )}
                {dav ? <small>独立 WebDAV 站点使用目录索引，不提供 OpenList 后台或分享链接。</small> : site === "local" ? (
                  <button className="btn" onClick={() => show("mounts")}>
                    本机存储
                  </button>
                ) : (
                  <button className="btn" onClick={() => show("mounts")}>
                    远端站点后台
                  </button>
                )}
                <button
                  className="btn"
                  disabled={!config.data}
                  onClick={() => show("resources")}
                >
                  资源与日志
                </button>
              </div>
            </section>
          ) : (
            <Spinner />
          )}
          <section className="work-block">
            <h2>索引与缓存</h2>
            {index.data && (
              <small>
                根目录 {index.data.count} 项 ·{" "}
                {index.data.complete ? "已索引" : "待扫描"}
                {" · "}
                {date(index.data.updatedAt)}
              </small>
            )}
            {cache.data && (
              <div className="work-row">
                <small>缩略图 {bytes(cache.data.thumbnailBytes)}</small>
                <small>元数据 {bytes(cache.data.metadataBytes)}</small>
                <small>临时文件 {bytes(cache.data.temporaryBytes)}</small>
              </div>
            )}
            <div className="work-actions">
              <button
                className="btn"
                disabled={w.busy}
                onClick={() =>
                  w.run(async () => {
                    await write("/index/scans", {
                      siteId: site,
                      path: "/",
                      recursive: true,
                      mode: "incremental",
                    });
                    refresh("jobs");
                  }, "索引任务已提交")
                }
              >
                更新搜索索引
              </button>
              <button
                className="btn"
                disabled={w.busy}
                onClick={() => {
                  if (window.confirm("清理缩略图、元数据缓存和闲置临时文件？"))
                    w.run(async () => {
                      await submit("/cache/clear", {
                        kinds: ["thumbnail", "metadata", "temporary"],
                      });
                      await cache.refetch();
                    }, "缓存已清理");
                }}
              >
                清除缓存
              </button>
            </div>
          </section>
          <section className="work-block">
            <h2>诊断记录</h2>
            <div className="work-actions">
              <button className="btn" onClick={() => show("logs")}>
                运行日志
              </button>
              <button className="btn" onClick={() => show("audit")}>
                操作审计
              </button>
              <button
                disabled={w.busy}
                className="btn primary"
                onClick={() =>
                  w.run(async () => {
                    const job = await submit("/diagnostics/export", {
                      includeLogs: true,
                      includeAudit: true,
                    });
                    if (job.artifact)
                      await download(
                        "/artifacts/" + job.artifact.id,
                        job.artifact.name,
                      );
                  })
                }
              >
                <Download size={16} />
                导出脱敏诊断日志
              </button>
            </div>
          </section>
          {w.status}
          {(config.error || cache.error || index.error) && (
            <Empty error={config.error || cache.error || index.error} />
          )}
        </div>
      </div>
      {mode === "profile" && <Profile key={site} site={site} close={close} />}
      {mode === "desktop-mounts" && <DesktopMounts site={site} close={close} />}
      {mode === "sites" && <Sites close={close} />}
      {mode === "mounts" && <Mounts siteId={site} close={close} />}
      {config.data && mode === "resources" && (
        <Resources config={config.data} close={close} />
      )}
      {(mode === "audit" || mode === "logs") && (
        <Logs audit={mode === "audit"} close={close} />
      )}
    </div>
  );
}
