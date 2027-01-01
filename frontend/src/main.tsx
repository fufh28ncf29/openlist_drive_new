import { Mounts } from "./Mounts";
import { Activity } from "lucide-react";

import { CloudDownload, HardDrive } from "lucide-react";
import { Sync } from "./Sync";
import { FolderSync } from "lucide-react";
import { usePlayer, QueueBar } from "./Music";
import { createRoot } from "react-dom/client";
import { lazy, Suspense, useEffect, useRef, useState } from "react";
import { useQuery, QueryClientProvider } from "@tanstack/react-query";
import { MotionConfig } from "motion/react";
import { Toaster, toast as sonnerToast } from "sonner";
import { CommandPalette } from "./components/DesignPrimitives";
import {
  Files,
  Star,
  ArrowDownUp,
  Settings,
  Clapperboard,
  Images,
  Music2,
  BookOpen,
  ChevronLeft,
  ChevronRight,
  Cloud,
  Search,
  Plus,
  PanelLeft,
  ChevronsUpDown,
  X,
  Grid2x2,
  Settings2,
  Server,
  House,
  Command as CommandIcon,
} from "lucide-react";
import { submit, useWork } from "./workspace";
import { cache, download, get, initialize, subscribe, type Site } from "./api";
import {
  Action,
  Empty,
  IconButton,
  Spinner,
  Modal,
  useNarrow,
  usePreference,
} from "./ui";
import { FileBrowser, type Place, type Clipboard } from "./FileBrowser";
import { Login, Preferences, Tasks } from "./Panels";
import { AudioBar, Preview, type Picture } from "./Media";

import logo from "../logo.svg";
import "./styles.css";
import "./layers.css";
import "./workspace.css";
import "./centers.css";
const System = lazy(() =>
  import("./System").then((m) => ({ default: m.System })),
);
const Center = lazy(() =>
  import("./Center").then((m) => ({ default: m.Center })),
);
const Nas = lazy(() => import("./Nas").then((m) => ({ default: m.Nas })));
const Downloads = lazy(() =>
  import("./Nas").then((m) => ({ default: m.Downloads })),
);
const management = [
  ["sync", "同步中心", FolderSync],
  ["nas", "NAS 管理", HardDrive],
  ["downloads", "离线下载", CloudDownload],
  ["system", "服务与诊断", Activity],
] as const;
const navs = [
  ["files", "全部文件", Files],
  ["favorites", "我的收藏", Star],
  ["tasks", "传输任务", ArrowDownUp],
] as const;
const centers = [
  ["photos", "时光相册", Images],
  ["movies", "视界影院", Clapperboard],
  ["music", "音乐中心", Music2],
  ["books", "图书中心", BookOpen],
] as const;
const home = (): Place => ({ path: "/", view: "files", search: "", scroll: 0 });
export type Theme = "system" | "light" | "dark";
export type Open = (files: Picture[], i: number) => void;
function Drive({
  site,
  switchSite,
  theme,
  setTheme,
  online,
}: {
  site: Site;
  switchSite: (id: string) => void;
  theme: Theme;
  setTheme: (v: Theme) => void;
  online: boolean;
}) {
  const [hist, setHistory] = useState({ places: [home()], at: 0 }),
    { places, at } = hist,
    place = places[at];
  const [compact, collapse] = usePreference("drive.rail", false);
  const [dialog, layer] = useState(""),
    [search, type] = useState(""),
    [searching, showSearch] = useState(false);
  const [preview, view] = useState<{ files: Picture[]; index: number }>(),
    [audio, play] = useState<Picture>();
  const [clipboard, clip] = useState<Clipboard | null>(null);
  const [transfer, progress] = useState<{
    name: string;
    n: number;
    abort: AbortController;
  }>();
  const ref = useRef<HTMLInputElement>(null);
  const narrow = useNarrow();
  const notify = (s: string) => {
    sonnerToast(s, { duration: 3200 });
  };
  const sites = useQuery({
    queryKey: ["sites"],
    queryFn: () => get<Site[]>("/sites"),
  });
  const player = usePlayer(notify, () => play(undefined));
  const open: Open = (files, index) => {
    if (
      ["audio", "video"].includes(files[index]?.kind) ||
      files[index]?.motionFileId
    )
      player.stop();
    if (files[index]?.kind === "audio") play(files[index]);
    else {
      if (files[index]?.kind === "video" || files[index]?.motionFileId)
        play(undefined);
      view({ files, index });
    }
  };
  function navigate(next: Partial<Place>) {
    layer("");
    showSearch(false);
    type(next.search ?? "");
    setHistory((h) => ({
      places: [...h.places.slice(0, h.at + 1), { ...home(), ...next }],
      at: h.at + 1,
    }));
  }
  function go(n: number) {
    if (!places[at + n]) return;
    showSearch(false);
    type(places[at + n].search);
    setHistory({ places, at: at + n });
  }
  const focus = () => {
    showSearch(true);
    requestAnimationFrame(() => ref.current?.focus());
  };
  useEffect(() => {
    const key = (e: KeyboardEvent) => {
      if (document.querySelector("dialog[open]")) return;
      if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === "k") {
        e.preventDefault();
        focus();
      }
      if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === "j") {
        e.preventDefault();
        layer((cur) => (cur === "command" ? "" : "command"));
      }
      if (e.key === "Escape" && (searching || place.search)) {
        showSearch(false);
        type("");
        if (place.search) go(-1);
        ref.current?.blur();
      }
      if (e.altKey && e.key === "ArrowLeft") {
        e.preventDefault();
        go(-1);
      }
      if (e.altKey && e.key === "ArrowRight") {
        e.preventDefault();
        go(1);
      }
    };
    window.addEventListener("keydown", key);
    return () => window.removeEventListener("keydown", key);
  });
  const close = () => layer("");
  const nav = ([id, label, Icon]:
    | (typeof navs)[number]
    | (typeof centers)[number]
    | (typeof management)[number]) => (
    <button
      key={id}
      className={"nav-item " + id}
      title={label}
      aria-label={label}
      aria-current={place.view === id ? "page" : undefined}
      onClick={() => navigate({ view: id })}
    >
      <Icon size={19} />
      <span>{label}</span>
    </button>
  );
  const hasKernel = sites.data?.some((s) => s.id === "local" && s.authenticated) || site.id === "local";
  const manage = management.find((v) => v[0] === place.view);
  const selected = centers.find((v) => v[0] === place.view);
  const parts = place.path.split("/").filter(Boolean);
  return (
    <div
      className={
        "app " + (compact ? "compact " : "") + (searching ? "searching" : "")
      }
    >
      <aside>
        <div className="brand">
          <img src={logo} alt="" width="34" />
          <span>
            OpenList <b>Drive</b>
          </span>
        </div>
        <button
          className="account"
          onClick={() => layer("sites")}
          title="切换站点"
        >
          <div className="server">
            <Server size={20} />
            <i className={online ? "online" : ""} />
          </div>
          <div className="min-w-0 flex-1 text-left">
            <strong className="truncate block">{site.name}</strong>
            <small>{online ? "已连接" : "正在重连"}</small>
          </div>
          <ChevronsUpDown size={15} />
        </button>
        <nav>
          <p className="label">浏览</p>
          {navs.map(nav)}
          <p className="label">媒体中心</p>
          {centers.map(nav)}
          <p className="label">管理</p>
          {hasKernel && (
            <button className="nav-item" title="OpenList 后台管理" aria-label="OpenList 后台管理" onClick={() => layer("openlist")}>
              <Server size={19} />
              <span>OpenList 后台管理</span>
            </button>
          )}
          {management.map(nav)}
        </nav>
        <div className="side-bottom">
          <button
            className="nav-item"
            title="添加站点"
            onClick={() => layer("add")}
          >
            <Plus size={19} />
            <span>添加站点</span>
          </button>
          <button
            className="nav-item"
            title="设置"
            onClick={() => layer("settings")}
          >
            <Settings size={19} />
            <span>设置</span>
          </button>
        </div>
      </aside>
      <main>
        <header className="top">
          <div className="nav-tools">
            {!narrow && (
              <IconButton
                icon={PanelLeft}
                className="rail-toggle"
                label="切换侧栏"
                onClick={() => collapse(!compact)}
              />
            )}
            <IconButton
              icon={ChevronLeft}
              label="后退"
              disabled={at === 0}
              onClick={() => go(-1)}
            />
            {!narrow && (
              <IconButton
                icon={ChevronRight}
                label="前进"
                disabled={at === places.length - 1}
                onClick={() => go(1)}
              />
            )}
          </div>
          <div className="crumbs">
            <button onClick={() => navigate({})} title="回到根目录">
              <House size={16} />
              <span>{site.name}</span>
            </button>
            {parts.map((part, i) => (
              <div className="crumb" key={i}>
                <ChevronRight size={14} />
                <button
                  onClick={() =>
                    navigate({ path: "/" + parts.slice(0, i + 1).join("/") })
                  }
                >
                  {part}
                </button>
              </div>
            ))}
            {!parts.length && (
              <>
                <ChevronRight size={14} />
                <strong className="truncate">
                  {place.search
                    ? "搜索"
                    : place.view === "files"
                      ? "根目录"
                      : (manage?.[1] ??
                        selected?.[1] ??
                        (place.view === "tasks" ? "传输任务" : "我的收藏"))}
                </strong>
              </>
            )}
          </div>
          <form
            className="search"
            onSubmit={(e) => {
              e.preventDefault();
              if (search.trim())
                navigate({ path: place.path, search: search.trim(), scope: place.scope });
            }}
          >
            <Search size={17} />
            <input
              ref={ref}
              aria-label="搜索文件"
              placeholder="搜索文件"
              value={search}
              onChange={(e) => type(e.target.value)}
            />
            {search ? (
              <IconButton
                label="清空搜索"
                icon={X}
                onClick={() => {
                  type("");
                  if (place.search) go(-1);
                }}
              />
            ) : (
              <kbd>{navigator.platform.includes("Mac") ? "⌘" : "Ctrl"} K</kbd>
            )}
          </form>
          {narrow && (
            <IconButton
              label={searching ? "取消搜索" : "打开搜索"}
              icon={searching ? X : Search}
              onClick={searching ? () => showSearch(false) : focus}
            />
          )}
          {!narrow && (
            <IconButton
              icon={CommandIcon}
              label="快捷命令"
              onClick={() => layer("command")}
            />
          )}
          <IconButton
            icon={Settings2}
            label="偏好设置"
            onClick={() => layer("settings")}
          />
        </header>
        <Suspense
          fallback={
            <div className="empty">
              <Spinner />
            </div>
          }
        >
          {place.view === "system" ? (
            <System site={site.id} dav={site.kind === "webdav"} />
          ) : place.view === "nas" ? (
            <Nas site={site.id} />
          ) : place.view === "downloads" ? (
            <Downloads site={site.id} />
          ) : place.view === "sync" ? (
            <Sync site={site.id} notify={notify} />
          ) : place.view === "tasks" ? (
            <Tasks notify={notify} />
          ) : selected ? (
            <Center
              player={player}
              key={selected[0]}
              site={site.id}
              kind={selected[0]}
              title={selected[1]}
              open={open}
              notify={notify}
            />
          ) : (
            <FileBrowser
              key={at + place.view + place.path + place.search}
              {...{ place, navigate, open, notify, clipboard, clip, progress }}
              uploading={!!transfer}
              policy={site}
              site={site.id}
            />
          )}
        </Suspense>
        <div className="dock">
          {transfer && (
            <div className="upload-bar">
              <span className="truncate">{transfer.name}</span>
              <progress value={transfer.n} />
              <span>{Math.round(transfer.n * 100)}%</span>
              {transfer.n < 1 && (
                <IconButton
                  label="取消上传"
                  icon={X}
                  onClick={() => transfer.abort.abort()}
                />
              )}
            </div>
          )}
          <QueueBar player={player} />
          {audio && (
            <AudioBar
              key={audio.id}
              file={audio}
              close={() => play(undefined)}
            />
          )}
          <nav className="tabs">
            {nav(navs[0])}
            {nav(navs[1])}
            <button
              className="nav-item"
              aria-current={selected ? "page" : undefined}
              onClick={() => layer("centers")}
            >
              <Grid2x2 size={19} />
              媒体
            </button>
            {nav(navs[2])}
            <button
              className="nav-item"
              aria-current={manage ? "page" : undefined}
              onClick={() => layer("manage")}
            >
              <Settings size={19} />
              管理
            </button>
          </nav>
        </div>
      </main>
      {dialog === "settings" && (
        <Preferences
          {...{ site, theme, setTheme, close, notify }}
          sites={() => layer("sites")}
          logout={() => switchSite("")}
        />
      )}
      {(dialog === "sites" || dialog === "add") && (
        <Login
          sites={dialog === "sites" ? (sites.data ?? []) : []}
          select={(id) => {
            close();
            switchSite(id);
          }}
          close={close}
        />
      )}
      {dialog === "openlist" && <Mounts close={close} />}
      {dialog === "manage" && (
        <Modal label="管理" close={close}>
          {hasKernel && <Action icon={Server} onClick={() => layer("openlist")}>OpenList 后台管理</Action>}
          {management.map(([id, title, Icon]) => (
            <Action key={id} icon={Icon} onClick={() => navigate({ view: id })}>
              {title}
            </Action>
          ))}
          <Action icon={Settings} onClick={() => layer("settings")}>
            设置
          </Action>
        </Modal>
      )}
      {dialog === "centers" && (
        <Modal label="媒体中心" close={close}>
          {centers.map(([id, title, Icon]) => (
            <Action icon={Icon} key={id} onClick={() => navigate({ view: id })}>
              {title}
            </Action>
          ))}
        </Modal>
      )}
      <CommandPalette
        open={dialog === "command"}
        close={close}
        hasKernel={hasKernel}
        theme={theme}
        setTheme={setTheme}
        onNavigate={(view) => navigate({ view: view as Place["view"] })}
        onSearch={(q) => navigate({ path: place.path, search: q, scope: place.scope })}
        onOpenDialog={(d) => layer(d)}
      />
      {preview && <Preview {...preview} close={() => view(undefined)} />}
      <Toaster
        position="bottom-center"
        theme={theme}
        offset={narrow ? 76 : 22}
        toastOptions={{ className: "drive-toast" }}
      />
    </div>
  );
}
const startStages: Record<string, string> = {
  profile_preflight: "正在检查本机配置",
  kernel_init: "正在初始化内核",
  admin_token: "正在初始化本机管理凭据",
  server_start: "正在启动官方内核",
  server_wait: "正在等待本机服务响应，旧配置或延迟启动可能需要更长时间",
  storage_check: "正在检查本机文件目录",
};
const startErrors: Record<string, string> = {
  profile_preflight: "本机目录或数据库检查失败，已保留原配置。请检查容器数据目录和写权限。",
  binary_missing: "未找到随应用安装的 OpenList。请检查安装目录是否完整。",
  server_start_failed: "无法启动 OpenList 进程，请检查程序运行权限。",
  admin_token_timeout: "本机管理凭据初始化超时，请检查原有 OpenList 是否仍在使用同一数据目录。",
  admin_token_failed: "官方内核初始化管理凭据失败，请检查数据目录权限。",
  admin_token_missing: "官方内核未返回管理凭据，请保留原配置并导出诊断。",
  server_timeout: "本机服务未在 90 秒内就绪，请检查延迟启动设置和本机回环连接。",
  site_path_invalid: "本机接口路径无效，请检查 OpenList 的站点路径设置。",
  admin_auth_failed: "本机 OpenList 拒绝了管理员认证，请保留原数据库并导出诊断。",
  local_auth_failed: "本机服务已响应，但客户端未能建立登录会话。",
  process_exit: "本机 OpenList 进程意外退出，请导出诊断。",
  storage_failed: "本机服务已响应，但文件目录检查失败，请检查本机文件目录权限。",
};

function StartupReport({ stage }: { stage?: string }) {
  const work = useWork();
  return (
    <div role="alert" className="toast" style={{ pointerEvents: "auto" }}>
      <p>{startErrors[stage ?? ""] ?? "本机内核启动失败，请重启应用或连接远程站点"}</p>
      <button className="underline" disabled={work.busy} onClick={() => work.run(async () => {
        const job = await submit("/diagnostics/export", { includeLogs: true, includeAudit: false });
        if (!job.artifact) throw Error("诊断暂不可用");
        await download("/artifacts/" + job.artifact.id, job.artifact.name);
      })}>导出启动诊断</button>
      {work.status}
    </div>
  );
}

function App() {
  const [theme, setTheme] = usePreference<Theme>("drive.theme", "system"),
    [active, choose] = usePreference("drive.site", ""),
    [online, connect] = useState(false);
  useEffect(() => {
    const scheme = matchMedia("(prefers-color-scheme:dark)");
    const sync = () => {
      document.documentElement.dataset.theme =
        theme === "system" ? (scheme.matches ? "dark" : "light") : theme;
    };
    sync();
    scheme.addEventListener("change", sync);
    return () => scheme.removeEventListener("change", sync);
  }, [theme]);
  const boot = useQuery({
    queryKey: ["bootstrap"],
    queryFn: initialize,
    staleTime: Infinity,
  });
  // Re-read readiness after subscribing. A fast local login can happen
  // between the bootstrap snapshot and the first WebSocket message.
  const kernel = useQuery({
    queryKey: ["startup-kernel"],
    enabled: !!boot.data?.capabilities.localKernel,
    queryFn: () => get<{ state: string; stage?: string }>("/kernel"),
    refetchInterval: (q) => (q.state.data?.state === "starting" ? 600 : false),
  });
  const [skipLocal, skip] = useState(false);
  const waiting =
    !!boot.data?.capabilities.localKernel &&
    !kernel.error &&
    (!kernel.data || kernel.data.state === "starting");
  const sites = useQuery({
    queryKey: ["sites"],
    queryFn: () => get<Site[]>("/sites"),
    enabled: boot.isSuccess && (!waiting || skipLocal),
  });
  useEffect(() => {
    if (boot.isSuccess) return subscribe(connect);
  }, [boot.isSuccess]);
  useEffect(() => {
    if (skipLocal && kernel.data?.state === "ready") {
      void cache.invalidateQueries({ queryKey: ["sites"] });
    }
  }, [skipLocal, kernel.data?.state]);
  const problem = boot.error ?? sites.error;
  function switchSite(id: string) {
    cache.removeQueries({
      predicate: (q) =>
        !["bootstrap", "sites", "startup-kernel"].includes(
          String(q.queryKey[0]),
        ),
    });
    choose(id);
    void sites.refetch();
  }
  if (waiting && !skipLocal)
    return (
      <div className="empty" role="status">
        <Spinner />
        <h2>正在启动本机 OpenList</h2>
        <small>本地接口已连接 · {startStages[kernel.data?.stage ?? ""] ?? "正在检查配置"}</small>
        <Action icon={Cloud} onClick={() => skip(true)}>
          先连接远程站点
        </Action>
      </div>
    );
  if (problem) return <Empty error={problem} retry={() => location.reload()} />;
  if (!sites.data)
    return (
      <div className="empty">
        <Cloud size={45} />
        <Spinner />
      </div>
    );
  const site =
    sites.data.find((s) => s.id === active && s.authenticated) ??
    sites.data.find((s) => s.authenticated);
  if (!site)
    return (
      <>
        {(kernel.data?.state === "failed" || kernel.error) && (
          <StartupReport stage={kernel.data?.stage} />
        )}
        <Login sites={sites.data} select={switchSite} />
      </>
    );
  return (
    <Drive key={site.id} {...{ site, switchSite, theme, setTheme, online }} />
  );
}
createRoot(document.getElementById("root")!).render(
  <MotionConfig reducedMotion="user">
    <QueryClientProvider client={cache}>
      <App />
    </QueryClientProvider>
  </MotionConfig>,
);
