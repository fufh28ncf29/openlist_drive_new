import { Results } from "./Sync";
import { useState } from "react";
import { useInfiniteQuery } from "@tanstack/react-query";
import {
  Cloud,
  Plus,
  LogOut,
  Download,
  RefreshCw,
  ListChecks,
  HardDrive,
  Archive,
  Sun,
  Moon,
  Monitor,
  FolderSync,
} from "lucide-react";
import {
  write,
  waitJob,
  get,
  url,
  message,
  download,
  cache,
  type Job,
  type Site,
  type Page,
} from "./api";
import { Modal, Spinner, Empty, Action, date } from "./ui";
import type { Theme } from "./main";
import logo from "../logo.svg";
export function Login({
  sites,
  select,
  close,
}: {
  sites: Site[];
  select: (id: string) => void;
  close?: () => void;
}) {
  const [site, pick] = useState<Site>();
  const [adding, add] = useState(!sites.length);
  const [dav, setDAV] = useState(false);
  const isDAV = site ? site.kind === "webdav" : dav;
  const [token, setToken] = useState(false);
  const [busy, lock] = useState(false),
    [err, warn] = useState("");
  async function submit(form: FormData) {
    const read = (key: string) => String(form.get(key) ?? "");
    lock(true);
    warn("");
    try {
      let current = site;
      if (!current) {
        const baseUrl = read("baseUrl").trim();
        const name = read("name").trim() || new URL(baseUrl).hostname;
        current = await write<Site>("/sites", {
          name,
          kind: isDAV ? "webdav" : "remote",
          readOnlyPaths: read("readOnly") ? "/" : "",
          baseUrl,
        });
        pick(current);
        add(false);
      }
      const auth = !isDAV && token
        ? { token: read("token").trim() }
        : {
            username: read("username"),
            password: read("password"),
            otp: read("otp") || undefined,
          };
      await write("/sites/" + current.id + "/login", auth);
      await cache.invalidateQueries({ queryKey: ["sites"] });
      select(current.id);
    } catch (e) {
      warn(message(e));
    } finally {
      lock(false);
    }
  }
  const body =
    adding || site ? (
      <form
        onSubmit={(e) => {
          e.preventDefault();
          void submit(new FormData(e.currentTarget));
        }}
      >
        {adding && (
          <>
            <label>
              站点类型
              <select value={dav ? "webdav" : "remote"} onChange={e => {
                setDAV(e.target.value === "webdav");
                setToken(false);
              }}>
                <option value="remote">OpenList</option>
                <option value="webdav">独立 WebDAV</option>
              </select>
            </label>
            {isDAV && <small>填写完整的 HTTPS WebDAV 目录地址，使用账号和密码或应用专用密码直接连接。</small>}
            <label>
              站点地址
              <input
                name="baseUrl"
                type="url"
                autoCapitalize="none"
                required
                placeholder={isDAV ? "https://drive.example.com/dav/" : "https://drive.example.com"}
              />
            </label>
            <label><input type="checkbox" name="readOnly" /> 以只读方式连接</label>
            <label>
              显示名称
              <input name="name" placeholder="默认使用站点域名" />
            </label>
          </>
        )}
        {!isDAV && <div className="switch login-mode">
          {[false, true].map((v) => (
            <button
              type="button"
              key={String(v)}
              aria-pressed={v === token}
              onClick={() => setToken(v)}
            >
              {v ? "访问令牌" : "账号登录"}
            </button>
          ))}
        </div>}
        {!isDAV && token ? (
          <label>
            访问令牌
            <input required type="password" name="token" autoComplete="off" />
          </label>
        ) : (
          <>
            <label>
              用户名
              <input
                required
                name="username"
                autoComplete="username"
                autoCapitalize="none"
              />
            </label>
            <label>
              密码
              <input
                name="password"
                type="password"
                autoComplete="current-password"
                required
              />
            </label>
            {!isDAV && <label>
              动态验证码
              <input
                name="otp"
                autoComplete="one-time-code"
                inputMode="numeric"
                placeholder="可选"
              />
            </label>}
          </>
        )}
        {err && <p role="alert">{err}</p>}
        <footer>
          {(sites.length > 0 || site) && (
            <button
              className="btn"
              type="button"
              onClick={() => {
                pick(undefined);
                add(false);
                warn("");
                void cache.invalidateQueries({ queryKey: ["sites"] });
              }}
            >
              返回
            </button>
          )}
          <button className="btn primary" disabled={busy}>
            {busy ? <Spinner /> : "连接站点"}
          </button>
        </footer>
      </form>
    ) : (
      <div>
        {sites.map((s) => (
          <button
            className="action"
            key={s.id}
            disabled={s.kind === "embedded" && !s.authenticated}
            onClick={() => {
              if (s.authenticated) select(s.id);
              else { setToken(false); pick(s); }
            }}
          >
            <HardDrive size={19} />
            <span className="truncate">{s.name}</span>
            <small className="ml-auto">
              {s.authenticated
                ? "在线"
                : s.kind === "embedded"
                  ? "未就绪"
                  : "登录"}
            </small>
          </button>
        ))}
        <Action icon={Plus} onClick={() => {setDAV(false); add(true);}}>
          添加 OpenList 站点
        </Action>
        <Action icon={Plus} onClick={() => {setDAV(true); setToken(false); add(true);}}>
          添加 WebDAV 站点
        </Action>
      </div>
    );
  const title = site
    ? "登录 " + site.name
    : adding
      ? (isDAV ? "连接 WebDAV" : "连接 OpenList")
      : "切换站点";
  return close ? (
    <Modal label={title} close={close}>
      {body}
    </Modal>
  ) : (
    <div className="welcome">
      <section>
        <img src={logo} width={54} alt="" />
        <h1>OpenList Drive</h1>
        <p>{title}</p>
        {body}
      </section>
    </div>
  );
}
export function Preferences({
  site,
  theme,
  setTheme,
  close,
  sites,
  logout,
  notify,
}: {
  site: Site;
  theme: Theme;
  setTheme: (t: Theme) => void;
  close: () => void;
  sites: () => void;
  logout: () => void;
  notify: (v: string) => void;
}) {
  const [busy, setBusy] = useState(false),
    [err, warn] = useState("");
  async function run(action: () => Promise<void>) {
    setBusy(true);
    warn("");
    try {
      await action();
    } catch (e) {
      warn(message(e));
    } finally {
      setBusy(false);
    }
  }
  return (
    <Modal close={close} label="设置">
      <p className="label">外观</p>
      <div className="switch themes">
        {(
          [
            ["system", "跟随系统", Monitor],
            ["light", "浅色", Sun],
            ["dark", "深色", Moon],
          ] as const
        ).map(([id, name, Icon]) => (
          <button
            key={id}
            aria-pressed={id === theme}
            onClick={() => setTheme(id)}
          >
            <Icon size={17} />
            {name}
          </button>
        ))}
      </div>
      <fieldset disabled={busy}>
        <p className="label">当前站点</p>
        <Action icon={Cloud} onClick={sites}>
          {site.name} · 切换站点
        </Action>
        <Action
          icon={FolderSync}
          onClick={() =>
            run(async () => {
              await write("/index/scans", {
                siteId: site.id,
                path: "/",
                recursive: true,
                mode: "incremental",
              });
              notify("已开始更新搜索索引");
              close();
            })
          }
        >
          更新搜索索引
        </Action>
        <p className="label">维护</p>
        <Action
          icon={Download}
          onClick={() =>
            run(async () => {
              const job = await waitJob(
                await write<Job>("/diagnostics/export", {
                  includeLogs: true,
                  includeAudit: true,
                }),
              );
              if (job.artifact)
                await download(
                  "/artifacts/" + job.artifact.id,
                  job.artifact.name,
                );
            })
          }
        >
          导出脱敏诊断日志
        </Action>
        <Action
          icon={Archive}
          onClick={() =>
            run(async () => {
              await waitJob(
                await write<Job>("/cache/clear", {
                  kinds: ["thumbnail", "metadata", "temporary"],
                }),
              );
              cache.removeQueries({ queryKey: ["thumb"], type: "inactive" });
              notify("已清除可再生缓存");
              close();
            })
          }
        >
          清理缓存
        </Action>
        {site.id !== "local" && (
          <Action
            icon={LogOut}
            danger
            onClick={() =>
              run(async () => {
                await write("/sites/" + site.id + "/logout");
                logout();
              })
            }
          >
            退出登录
          </Action>
        )}
      </fieldset>
      {busy && <Spinner />}
      {err && <p role="alert">{err}</p>}
    </Modal>
  );
}
const kinds: Record<string, string> = {
  "sync.folder": "文件夹同步",
  "sync.metadata": "跨设备同步",
  "source.import": "导入书源",
  "cinema.apply": "影片整理",
  "cinema.plan": "重命名预览",
  "download.submit": "离线下载",
  "download.action": "下载控制",
  "nas.container": "容器操作",
  "cloud.register": "连接资源管理器",
  "cloud.pause": "暂停按需读取",
  "cloud.pin": "固定离线",
  "cloud.release": "释放空间",
  "cloud.copy": "上传编辑副本",
  "folder.download": "下载文件夹",
  "files.rename": "重命名",
  "files.move": "移动文件",
  "files.copy": "复制文件",
  "files.delete": "删除文件",
  upload: "上传文件",
  "tools.media": "媒体处理",
  "diagnostics.export": "导出诊断",
  "index.scan": "更新索引",
  "library.scan": "扫描相册",
  "cinema.scan": "扫描影视",
  "collection.scan": "扫描媒体库",
  "cache.clear": "清理缓存",
  transfer: "传输文件",
};
const labels: Record<string, string> = {
  running: "处理中",
  succeeded: "已完成",
  failed: "失败",
  partial: "部分成功",
  queued: "排队中",
  waiting: "等待中",
  cancelled: "已取消",
  paused: "已暂停",
  cancelling: "取消中",
  pause: "暂停",
  resume: "继续",
  cancel: "取消",
  retry: "重试",
};
export function Tasks({ notify }: { notify: (s: string) => void }) {
  const [results, detail] = useState("");
  const q = useInfiniteQuery({
    queryKey: ["jobs"],
    initialPageParam: "",
    queryFn: ({ pageParam, signal }) =>
      get<Page<Job>>(url("/jobs", { cursor: pageParam || undefined }), signal),
    getNextPageParam: (p) => p.next ?? undefined,
  });
  const jobs = q.data?.pages.flatMap((p) => p.items) ?? [];
  return (
    <div className="browser">
      <div className="page-title">
        <h1>传输任务</h1>
        {results && <Results id={results} close={() => detail("")} />}
        <button className="btn" onClick={() => q.refetch()}>
          <RefreshCw size={16} />
          刷新
        </button>
      </div>
      <section className="scroll tasks">
        {q.isPending ? (
          <Spinner />
        ) : q.error ? (
          <Empty
            error={q.error}
            retry={() => cache.resetQueries({ queryKey: ["jobs"] })}
          />
        ) : !jobs.length ? (
          <Empty icon={ListChecks}>还没有任务</Empty>
        ) : (
          jobs.map((j) => (
            <div key={j.id} className="task">
              <div className="flex-1">
                <strong>{kinds[j.kind] ?? j.kind}</strong>
                <small>{date(j.createdAt)}</small>
                {j.state === "failed" && j.problem?.code.startsWith("cloud_") && (
                  <small role="alert">{j.problem.message}</small>
                )}
                {j.folder && <small className="break-all select-text">{j.folder}</small>}
                {j.state === "running" && (
                  <progress
                    max={Number(j.progress.total) || 1}
                    value={
                      j.progress.total ? Number(j.progress.done) : undefined
                    }
                  />
                )}
              </div>
              <span>{labels[j.state] ?? j.state}</span>
              {j.actions.map((action) => (
                <button
                  key={action}
                  className="btn"
                  onClick={() =>
                    write("/jobs/" + j.id + "/actions", { action, rev: j.rev })
                      .then(() => q.refetch())
                      .catch((e) => notify(message(e)))
                  }
                >
                  {labels[action] ?? action}
                </button>
              ))}
              <button className="btn" onClick={() => detail(j.id)}>
                明细
              </button>
              {j.artifact && (
                <button
                  className="btn"
                  onClick={() =>
                    download(
                      "/artifacts/" + j.artifact!.id,
                      j.artifact!.name,
                    ).catch((e) => notify(message(e)))
                  }
                >
                  下载
                </button>
              )}
            </div>
          ))
        )}
        {q.hasNextPage && (
          <button className="btn mx-auto" onClick={() => q.fetchNextPage()}>
            加载更多
          </button>
        )}
      </section>
    </div>
  );
}
