import { useState } from "react";
import {
  Plus,
  HardDrive,
  RefreshCw,
  CloudDownload,
  Eye,
  EyeOff,
  Folder,
  KeyRound,
  ShieldCheck,
} from "lucide-react";
import { write, url, message } from "./api";
import { SynologyPhotosPanel } from "./SynologyPhotos";
import { Modal, Empty, IconButton, bytes, Spinner } from "./ui";
import {
  field,
  useResource,
  usePages,
  submit,
  useWork,
  WorkForm,
  refresh,
} from "./workspace";

const kinds = {
  dsm: "群晖 DSM",
  openlist: "OpenList / aria2",
  qbittorrent: "qBittorrent",
  tailscale: "Tailscale",
};
type Service = {
  id: string;
  kind: keyof typeof kinds;
  endpoints: { id: string; url: string; kind: string; priority: number }[];
  insecureTls?: boolean;
};
type Route = {
  serviceId: string;
  online: boolean;
  latencyMs?: number;
  authenticated?: boolean;
  username?: string;
  hasSavedCreds?: boolean;
};
type Device = {
  id: string;
  rev: string;
  name: string;
  services: Service[];
  routes: Route[];
  mappings: {
    containerPath: string;
    sharePath: string;
    remote: { siteId: string; path: string };
  }[];
};
type Health = {
  volumes: {
    id: string;
    name: string;
    total: string;
    free: string;
    status: string;
  }[];
  disks: { id: string; model: string; status: string; temperatureC?: number }[];
};
type Container = {
  id: string;
  rev: string;
  image: string;
  name: string;
  state: string;
};
type DockerLog = { time?: string; level: string; container: string; message: string };
type DockerImage = { id: string; repository: string; tags: string[]; size: number; upgradable: boolean };
type DockerNetwork = { id: string; name: string; driver: string; subnet?: string; gateway?: string };
type DockerProject = { id: string; name: string; status: string };
type FsPage = {
  path: string;
  offset: number;
  total: number;
  items: { path: string; name: string; isDir: boolean; size: number; owner?: string }[];
};
type Peer = { id: string; name: string; addresses: string[]; online: boolean };
type DTask = {
  id: string;
  rev: string;
  engine: string;
  state: string;
  progress: { done: string; total: string; unit: string };
  destination: { siteId: string; path: string };
};
type CredDraft = {
  username: string;
  password: string;
  otp: string;
  token: string;
  remember: boolean;
  showSecret: boolean;
};
const uuid = () => crypto.randomUUID();
const newEndpoint = () => ({ id: uuid(), kind: "lan", url: "", priority: 0 });
const newService = (): Service => ({
  id: uuid(),
  kind: "dsm",
  endpoints: [newEndpoint()],
});
const emptyCred = (username = ""): CredDraft => ({
  username,
  password: "",
  otp: "",
  token: "",
  remember: true,
  showSecret: false,
});
const devicesPath = "/nas/devices";

function Edit({
  device,
  site,
  close,
  onNeedOtp,
}: {
  device?: Device;
  site: string;
  close: () => void;
  onNeedOtp?: (svc: Service, username?: string) => void;
}) {
  const [services, set] = useState(() => device?.services ?? [newService()]);
  const [maps, map] = useState(() => device?.mappings ?? []);
  const [qcId, setQcId] = useState("");
  const [creds, setCreds] = useState<Record<string, CredDraft>>(() => {
    const init: Record<string, CredDraft> = {};
    for (const svc of device?.services ?? []) {
      const route = device?.routes?.find((r) => r.serviceId === svc.id);
      init[svc.id] = emptyCred(route?.username ?? "");
    }
    return init;
  });
  const work = useWork();
  function change(v: Service) {
    set(services.map((s) => (s.id === v.id ? v : s)));
  }
  function draftOf(id: string): CredDraft {
    return creds[id] ?? emptyCred();
  }
  function patchCred(id: string, patch: Partial<CredDraft>) {
    setCreds((prev) => ({ ...prev, [id]: { ...(prev[id] ?? emptyCred()), ...patch } }));
  }
  return (
    <Modal
      label={device ? "编辑设备" : "连接 NAS"}
      className="wide"
      close={close}
    >
      <WorkForm
        label="保存设备"
        busy={work.busy}
        save={(d) =>
          work.run(async () => {
            const mappings = maps.map((m, i) =>
              m.remote.siteId !== site
                ? m
                : {
                    containerPath: field(d, "container" + i),
                    sharePath: field(d, "share" + i),
                    remote: { siteId: site, path: field(d, "remote" + i) },
                  },
            );
            await write(
              devicesPath + (device ? "/" + device.id : ""),
              { name: field(d, "name"), services, mappings },
              device ? "PUT" : "POST",
              device?.rev,
            );
            let otpTarget: { svc: Service; username?: string } | null = null;
            const loginErrors: string[] = [];
            for (const svc of services) {
              const c = draftOf(svc.id);
              const isToken = svc.kind === "tailscale" || svc.kind === "openlist";
              const wantsLogin = isToken
                ? !!c.token.trim()
                : !!(c.username.trim() && c.password);
              if (!wantsLogin) continue;
              try {
                const res = await write<{ state: string }>(
                  "/nas/services/" + svc.id + "/login",
                  isToken
                    ? { token: c.token.trim(), remember: c.remember }
                    : {
                        username: c.username.trim(),
                        password: c.password,
                        otp: c.otp.trim() || undefined,
                        remember: c.remember,
                      },
                );
                if (res.state === "otpRequired") {
                  otpTarget = { svc, username: c.username.trim() };
                }
              } catch (e) {
                loginErrors.push(`${kinds[svc.kind]}：${message(e)}`);
              }
            }
            refresh("resource", "pages", "nas-photos-sources");
            if (otpTarget) {
              close();
              onNeedOtp?.(otpTarget.svc, otpTarget.username);
              return;
            }
            if (loginErrors.length) {
              throw Error("设备已保存，但服务登录失败：" + loginErrors.join("；"));
            }
            close();
          })
        }
      >
        <label>
          设备名称
          <input
            name="name"
            defaultValue={device?.name}
            required
            placeholder="家庭 NAS"
          />
        </label>
        <small>
          优先使用 HTTPS。HTTP 仅限可信局域网私有 IP、回环或对应的 Tailscale
          地址。填写下方账号密码后，保存设备时将自动连接并登录。
        </small>
        {services.map((s) => {
          const c = draftOf(s.id);
          const isToken = s.kind === "tailscale" || s.kind === "openlist";
          const route = device?.routes?.find((r) => r.serviceId === s.id);
          const pwdId = "nas-edit-pwd-" + s.id;
          const tokId = "nas-edit-tok-" + s.id;
          return (
            <section className="work-block" key={s.id}>
              <label>
                服务类型
                <select
                  aria-label="服务类型"
                  value={s.kind}
                  onChange={(e) =>
                    change({ ...s, kind: e.target.value as Service["kind"] })
                  }
                >
                  {Object.entries(kinds).map(([k, name]) => (
                    <option key={k} value={k}>
                      {name}
                    </option>
                  ))}
                </select>
              </label>
              {s.kind === "dsm" && (
                <div className="work-actions">
                  <input
                    aria-label="QuickConnect ID"
                    placeholder="QuickConnect ID（可选，一键解析地址）"
                    value={qcId}
                    onChange={(e) => setQcId(e.target.value)}
                  />
                  <button
                    type="button"
                    className="btn"
                    disabled={work.busy || !qcId.trim()}
                    onClick={() =>
                      work.run(async () => {
                        const res = await write<{
                          routeNote: string;
                          endpoints: { kind: string; baseUrl: string }[];
                        }>("/nas/quickconnect/resolve", {
                          quickConnectId: qcId.trim(),
                          allowRelay: true,
                        });
                        if (!res.endpoints?.length) throw Error("未解析到可用地址");
                        change({
                          ...s,
                          endpoints: res.endpoints.map((ep, idx) => ({
                            id: uuid(),
                            kind: ep.kind === "lan" ? "lan" : "wan",
                            url: ep.baseUrl,
                            priority: idx,
                          })),
                        });
                      }, "已解析 QuickConnect 地址")
                    }
                  >
                    解析 QuickConnect
                  </button>
                </div>
              )}
              {s.endpoints.map((v, i) => {
                const edit = (patch: Partial<typeof v>) =>
                  change({
                    ...s,
                    endpoints: s.endpoints.map((e) =>
                      e.id === v.id ? { ...e, ...patch } : e,
                    ),
                  });
                return (
                  <div className="work-stack" key={v.id}>
                    <label>
                      服务地址
                      <input
                        type="url"
                        placeholder={
                          s.kind === "dsm"
                            ? "https://192.168.1.10:5001 或 http://192.168.1.10:5000"
                            : "https://nas.example.com"
                        }
                        value={v.url}
                        onChange={(e) => edit({ url: e.target.value.trim() })}
                        required
                      />
                    </label>
                    <div className="work-actions">
                      <select
                        aria-label="访问路径"
                        value={v.kind}
                        onChange={(e) => edit({ kind: e.target.value })}
                      >
                        <option value="lan">局域网</option>
                        <option value="tailscale">Tailscale</option>
                        <option value="wan">公网</option>
                      </select>
                      {i > 0 && (
                        <button
                          type="button"
                          className="btn"
                          onClick={() =>
                            change({
                              ...s,
                              endpoints: s.endpoints.filter((e) => e !== v),
                            })
                          }
                        >
                          移除此地址
                        </button>
                      )}
                    </div>
                  </div>
                );
              })}
              <div className="nas-cred-box">
                <div className="work-row">
                  <strong className="flex items-center gap-1.5">
                    <KeyRound size={15} />
                    登录凭据（可选，填写后保存即自动登录）
                  </strong>
                  {route?.authenticated ? (
                    <span className="status-pill ok">
                      已登录{route.username ? ` · ${route.username}` : ""}
                    </span>
                  ) : route?.hasSavedCreds ? (
                    <span className="status-pill">已保存凭据</span>
                  ) : null}
                </div>
                {isToken ? (
                  <div className="field-group">
                    <label htmlFor={tokId}>服务访问令牌（可选）</label>
                    <div className="password-field">
                      <input
                        id={tokId}
                        type={c.showSecret ? "text" : "password"}
                        autoComplete="off"
                        placeholder={route?.hasSavedCreds ? "留空保持已保存令牌" : "填写访问令牌"}
                        value={c.token}
                        onChange={(e) => patchCred(s.id, { token: e.target.value })}
                      />
                      <button
                        type="button"
                        className="icon"
                        aria-label={c.showSecret ? "隐藏令牌" : "显示令牌"}
                        onClick={() => patchCred(s.id, { showSecret: !c.showSecret })}
                      >
                        {c.showSecret ? <EyeOff size={16} /> : <Eye size={16} />}
                      </button>
                    </div>
                  </div>
                ) : (
                  <div className="nas-cred-grid">
                    <label>
                      登录账号（可选）
                      <input
                        placeholder="admin"
                        autoComplete="username"
                        value={c.username}
                        onChange={(e) => patchCred(s.id, { username: e.target.value })}
                      />
                    </label>
                    <div className="field-group">
                      <label htmlFor={pwdId}>登录密码（可选）</label>
                      <div className="password-field">
                        <input
                          id={pwdId}
                          type={c.showSecret ? "text" : "password"}
                          autoComplete="current-password"
                          placeholder={route?.hasSavedCreds ? "留空保持已保存密码" : "输入 NAS 密码"}
                          value={c.password}
                          onChange={(e) => patchCred(s.id, { password: e.target.value })}
                        />
                        <button
                          type="button"
                          className="icon"
                          aria-label={c.showSecret ? "隐藏密码" : "显示密码"}
                          onClick={() => patchCred(s.id, { showSecret: !c.showSecret })}
                        >
                          {c.showSecret ? <EyeOff size={16} /> : <Eye size={16} />}
                        </button>
                      </div>
                    </div>
                    {s.kind === "dsm" && (
                      <label>
                        动态验证码 OTP（未开二步验证可留空）
                        <input
                          inputMode="numeric"
                          autoComplete="one-time-code"
                          placeholder="6 位数字验证码"
                          value={c.otp}
                          onChange={(e) => patchCred(s.id, { otp: e.target.value })}
                        />
                      </label>
                    )}
                  </div>
                )}
                <div className="work-actions flex-wrap">
                  <label className="check-inline">
                    <input
                      type="checkbox"
                      checked={c.remember}
                      onChange={(e) => patchCred(s.id, { remember: e.target.checked })}
                    />
                    记住凭据（加密保存至本机钥匙串，重启自动重连）
                  </label>
                  {s.kind === "dsm" && (
                    <label className="check-inline">
                      <input
                        type="checkbox"
                        checked={!!s.insecureTls}
                        onChange={(e) => change({ ...s, insecureTls: e.target.checked })}
                      />
                      允许局域网/Tailscale 自签 HTTPS 证书
                    </label>
                  )}
                </div>
              </div>
              <div className="work-actions">
                <button
                  className="btn"
                  type="button"
                  onClick={() =>
                    change({
                      ...s,
                      endpoints: [
                        ...s.endpoints,
                        {
                          ...newEndpoint(),
                          kind: "wan",
                          priority: s.endpoints.length,
                        },
                      ],
                    })
                  }
                >
                  添加备用地址
                </button>
                {services.length > 1 && (
                  <button
                    type="button"
                    className="btn"
                    onClick={() => set(services.filter((v) => v !== s))}
                  >
                    移除服务
                  </button>
                )}
              </div>
            </section>
          );
        })}
        <button
          type="button"
          className="btn"
          onClick={() => set([...services, newService()])}
        >
          添加服务
        </button>
        {maps.map((m, i) =>
          m.remote.siteId === site ? (
            <section className="work-block" key={i}>
              <label>
                站点目录
                <input
                  name={"remote" + i}
                  required
                  defaultValue={m.remote.path}
                />
              </label>
              <label>
                NAS 共享目录
                <input name={"share" + i} required defaultValue={m.sharePath} />
              </label>
              <label>
                容器内目录
                <input
                  name={"container" + i}
                  required
                  defaultValue={m.containerPath}
                />
              </label>
              <button
                className="btn"
                type="button"
                onClick={() => map(maps.filter((v) => v !== m))}
              >
                移除映射
              </button>
            </section>
          ) : null,
        )}
        <button
          type="button"
          className="btn"
          onClick={() =>
            map([
              ...maps,
              {
                containerPath: "/downloads",
                sharePath: "/volume1/downloads",
                remote: { siteId: site, path: "/downloads" },
              },
            ])
          }
        >
          添加 qBittorrent 路径映射
        </button>
      </WorkForm>
      {work.status}
    </Modal>
  );
}

function Inspect({
  service: s,
  route,
  initialMode,
  prefillUser,
  needOtp,
  close,
}: {
  service: Service;
  route?: Route;
  initialMode?: string;
  prefillUser?: string;
  needOtp?: boolean;
  close: () => void;
}) {
  const base = "/nas/services/" + s.id + "/";
  const startMode =
    initialMode ??
    (route?.authenticated
      ? s.kind === "dsm"
        ? "storage"
        : s.kind === "tailscale"
          ? "peers"
          : "login"
      : "login");
  const [mode, view] = useState(startMode),
    [returnTab, setReturnTab] = useState<string>(""),
    [auth, set] = useState(needOtp ? "otpRequired" : route?.authenticated ? "authenticated" : ""),
    [remember, setRemember] = useState(true),
    [showSecret, setShowSecret] = useState(false),
    [logTarget, setLogTarget] = useState(""),
    [fsPath, setFsPath] = useState(""),
    work = useWork();
  const loggedIn = auth === "authenticated" || !!route?.authenticated;
  const volumes = useResource<Health>(mode === "storage" && loggedIn ? base + mode : "");
  const containers = usePages<Container>(
    mode === "containers" && loggedIn ? base + mode : "",
  );
  const logs = useResource<DockerLog[]>(
    mode === "logs" && loggedIn
      ? url(base + "containers/logs", { name: logTarget || undefined, limit: 120 })
      : "",
  );
  const images = usePages<DockerImage>(mode === "docker" && loggedIn ? base + "images" : "");
  const networks = usePages<DockerNetwork>(mode === "docker" && loggedIn ? base + "networks" : "");
  const projects = usePages<DockerProject>(mode === "docker" && loggedIn ? base + "projects" : "");
  const files = useResource<FsPage>(
    mode === "files" && loggedIn ? url(base + "files", { path: fsPath || undefined, limit: 200 }) : "",
  );
  const peers = usePages<Peer>(mode === "peers" && loggedIn ? base + mode : "");
  const token = s.kind === "tailscale" || s.kind === "openlist";
  const loginNotice = !loggedIn && mode !== "login" && mode !== "success";
  const pwdId = "nas-inspect-pwd-" + s.id;
  const tokId = "nas-inspect-tok-" + s.id;
  return (
    <Modal className="wide" label={kinds[s.kind]} close={close}>
      <div className="work-stack">
        <div className="work-actions flex-wrap">
          <button className={mode === "login" ? "btn primary" : "btn"} onClick={() => view("login")}>
            {loggedIn ? "账号会话" : "登录"}
          </button>
          {s.kind === "dsm" && (
            <>
              <button className={mode === "storage" ? "btn primary" : "btn"} onClick={() => view("storage")}>
                卷与硬盘
              </button>
              <button className={mode === "containers" ? "btn primary" : "btn"} onClick={() => view("containers")}>
                容器
              </button>
              <button className={mode === "logs" ? "btn primary" : "btn"} onClick={() => view("logs")}>
                容器日志
              </button>
              <button className={mode === "docker" ? "btn primary" : "btn"} onClick={() => view("docker")}>
                镜像与网络
              </button>
              <button className={mode === "files" ? "btn primary" : "btn"} onClick={() => view("files")}>
                File Station
              </button>
              <button className={mode === "photos" ? "btn primary" : "btn"} onClick={() => view("photos")}>
                群晖 Photos
              </button>
            </>
          )}
          {s.kind === "tailscale" && (
            <button className={mode === "peers" ? "btn primary" : "btn"} onClick={() => view("peers")}>
              节点
            </button>
          )}
          {loggedIn && (
            <button
              className="btn"
              disabled={work.busy}
              onClick={() =>
                work.run(async () => {
                  await write(base + "logout");
                  set("");
                  refresh("resource", "nas-photos-sources");
                  close();
                })
              }
            >
              退出服务
            </button>
          )}
        </div>
        {loginNotice && (
          <section className="work-block nas-auth-prompt">
            <strong>请先登录 {kinds[s.kind]} 服务</strong>
            <small>
              连接群晖存储空间、Docker 容器、File Station 与群晖 Photos 需要先使用账号密码验证会话。
            </small>
            <div className="work-actions">
              <button
                className="btn primary"
                onClick={() => {
                  setReturnTab(mode);
                  view("login");
                }}
              >
                <KeyRound size={15} />
                输入账号密码登录
              </button>
            </div>
          </section>
        )}
        {mode === "login" && (
          <WorkForm
            label="连接服务"
            busy={work.busy}
            save={(d) =>
              work.run(async () => {
                const r = await write<{ state: string }>(
                  base + "login",
                  token
                    ? { token: field(d, "token"), remember }
                    : {
                        username: field(d, "user"),
                        password: String(d.get("password")),
                        otp: field(d, "otp") || undefined,
                        remember,
                      },
                );
                set(r.state);
                if (r.state === "authenticated") {
                  refresh("resource", "pages", "nas-photos-sources");
                  if (returnTab) {
                    const next = returnTab;
                    setReturnTab("");
                    view(next);
                  } else {
                    view("success");
                  }
                }
              })
            }
          >
            {loggedIn && (
              <div className="status-banner ok">
                <ShieldCheck size={16} />
                <span>
                  当前已登录{route?.username ? `（${route.username}）` : ""}
                  {route?.hasSavedCreds ? " · 已记住凭据" : ""}，重新提交可切换账号。
                </span>
              </div>
            )}
            {token ? (
              <div className="field-group">
                <label htmlFor={tokId}>访问令牌</label>
                <div className="password-field">
                  <input
                    id={tokId}
                    required
                    autoComplete="off"
                    type={showSecret ? "text" : "password"}
                    name="token"
                  />
                  <button
                    type="button"
                    className="icon"
                    aria-label={showSecret ? "隐藏令牌" : "显示令牌"}
                    onClick={() => setShowSecret(!showSecret)}
                  >
                    {showSecret ? <EyeOff size={16} /> : <Eye size={16} />}
                  </button>
                </div>
              </div>
            ) : (
              <>
                <label>
                  账号
                  <input
                    required
                    name="user"
                    autoComplete="username"
                    defaultValue={prefillUser ?? route?.username ?? ""}
                    placeholder="admin"
                  />
                </label>
                <div className="field-group">
                  <label htmlFor={pwdId}>密码</label>
                  <div className="password-field">
                    <input
                      id={pwdId}
                      required
                      type={showSecret ? "text" : "password"}
                      autoComplete="current-password"
                      name="password"
                    />
                    <button
                      type="button"
                      className="icon"
                      aria-label={showSecret ? "隐藏密码" : "显示密码"}
                      onClick={() => setShowSecret(!showSecret)}
                    >
                      {showSecret ? <EyeOff size={16} /> : <Eye size={16} />}
                    </button>
                  </div>
                </div>
                {s.kind === "dsm" && (
                  <label>
                    动态验证码
                    <input
                      inputMode="numeric"
                      autoComplete="one-time-code"
                      placeholder="未开启 2FA 可留空"
                      name="otp"
                    />
                  </label>
                )}
              </>
            )}
            <label className="check-inline">
              <input
                type="checkbox"
                checked={remember}
                onChange={(e) => setRemember(e.target.checked)}
              />
              记住凭据（加密保存至本机安全钥匙串，下次自动连接）
            </label>
            {auth === "otpRequired" && <p>请填写 6 位动态验证码后重新连接。</p>}
          </WorkForm>
        )}
        {mode === "success" && (
          <p role="status">
            已登录（支持 DSM Auth v7 与 SynoToken）
            {remember ? "，凭据已安全保存至本机钥匙串。" : "，当前会话仅本次有效。"}
          </p>
        )}
        {mode === "storage" && loggedIn &&
          (volumes.error ? (
            <Empty error={volumes.error} />
          ) : volumes.data ? (
            <>
              <h2>存储空间</h2>
              {volumes.data.volumes.map((v) => (
                <div className="work-block" key={v.id}>
                  <strong>
                    {v.name} · {v.status}
                  </strong>
                  <progress
                    max={Number(v.total) || 1}
                    value={Number(v.total) - Number(v.free)}
                  />
                  <small>
                    剩余 {bytes(v.free)} / {bytes(v.total)}
                  </small>
                </div>
              ))}
              {volumes.data.disks.map((v) => (
                <div className="work-row" key={v.id}>
                  <strong>{v.model}</strong>
                  <small>
                    {v.status}　
                    {v.temperatureC != null && v.temperatureC + " °C"}
                  </small>
                </div>
              ))}
            </>
          ) : (
            <Spinner />
          ))}
        {mode === "containers" && loggedIn && (
          <>
            {containers.items.map((c) => (
              <section className="work-block" key={c.id}>
                <strong>
                  {c.name} · {c.state}
                </strong>
                <small>{c.image}</small>
                <div className="work-actions">
                  {Object.entries({
                    start: "启动",
                    stop: "停止",
                    restart: "重启",
                  }).map(([action, label]) => (
                    <button
                      className="btn"
                      disabled={work.busy}
                      key={action}
                      onClick={() => {
                        if (
                          window.confirm(
                            label + " " + c.name + "？可能中断当前连接。",
                          )
                        )
                          work.run(async () => {
                            await submit(
                              base +
                                "containers/" +
                                encodeURIComponent(c.id) +
                                "/actions",
                              { action, rev: c.rev, confirmImpact: true },
                            );
                            await containers.refresh();
                          }, "操作已完成");
                      }}
                    >
                      {label}
                    </button>
                  ))}
                  <button
                    className="btn"
                    onClick={() => {
                      setLogTarget(c.name);
                      view("logs");
                    }}
                  >
                    日志
                  </button>
                </div>
              </section>
            ))}
            {containers.footer}
            {containers.ready && !containers.items.length && "没有容器"}
          </>
        )}
        {mode === "logs" && loggedIn && (
          <div className="work-stack">
            <div className="work-actions">
              <input
                aria-label="筛选容器名"
                placeholder="按容器名查看 stdout/stderr（留空看全部事件）"
                value={logTarget}
                onChange={(e) => setLogTarget(e.target.value)}
              />
              <button className="btn" onClick={() => void logs.refetch()}>
                刷新日志
              </button>
            </div>
            {logs.error ? (
              <Empty error={logs.error} />
            ) : !logs.data ? (
              <Spinner />
            ) : logs.data.length === 0 ? (
              <small>暂无日志记录。</small>
            ) : (
              <div className="work-stack max-h-80 overflow-y-auto">
                {logs.data.map((l, idx) => (
                  <div className="work-block" key={idx}>
                    <small>
                      [{l.level}] {l.container} {l.time}
                    </small>
                    <span className="break-all">{l.message}</span>
                  </div>
                ))}
              </div>
            )}
          </div>
        )}
        {mode === "docker" && loggedIn && (
          <div className="work-stack">
            <h3>镜像（{images.items.length}）</h3>
            {images.items.map((img) => (
              <div className="work-row" key={img.id}>
                <strong>
                  {img.repository}:{img.tags.join(",") || "latest"}
                  {img.upgradable ? " · 可更新" : ""}
                </strong>
                <small>{bytes(String(img.size))}</small>
              </div>
            ))}
            {images.footer}
            <h3>网络（{networks.items.length}）</h3>
            {networks.items.map((n) => (
              <div className="work-row" key={n.id}>
                <strong>
                  {n.name} · {n.driver}
                </strong>
                <small>{[n.subnet, n.gateway].filter(Boolean).join(" / ")}</small>
              </div>
            ))}
            {networks.footer}
            <h3>Compose 项目（{projects.items.length}）</h3>
            {projects.items.map((p) => (
              <div className="work-row" key={p.id}>
                <strong>{p.name}</strong>
                <small>{p.status}</small>
              </div>
            ))}
            {projects.footer}
          </div>
        )}
        {mode === "files" && loggedIn && (
          <div className="work-stack">
            <div className="work-row">
              <strong>路径：{fsPath || "/（共享文件夹）"}</strong>
              {fsPath && (
                <button
                  className="btn"
                  onClick={() => {
                    const parent = fsPath.split("/").slice(0, -1).join("/");
                    setFsPath(parent);
                  }}
                >
                  上一级
                </button>
              )}
            </div>
            {files.error ? (
              <Empty error={files.error} />
            ) : !files.data ? (
              <Spinner />
            ) : (
              files.data.items.map((it) => (
                <div className="work-row" key={it.path}>
                  {it.isDir ? (
                    <button className="btn flex-1 text-left" onClick={() => setFsPath(it.path)}>
                      <Folder size={15} />
                      {it.name}
                    </button>
                  ) : (
                    <span className="flex-1 truncate">{it.name}</span>
                  )}
                  <small>{it.isDir ? it.owner || "目录" : bytes(String(it.size))}</small>
                </div>
              ))
            )}
          </div>
        )}
        {mode === "photos" && loggedIn && <SynologyPhotosPanel serviceId={s.id} />}
        {mode === "peers" && loggedIn && (
          <>
            {peers.items.map((v) => (
              <div className="work-row" key={v.id}>
                <strong>
                  {v.name} · {v.online ? "在线" : "离线"}
                </strong>
                <small>{v.addresses?.join(" ")}</small>
              </div>
            ))}
            {peers.footer}
            {peers.ready && !peers.items.length && "没有节点"}
          </>
        )}
        {work.status}
      </div>
    </Modal>
  );
}
export function Nas({ site }: { site: string }) {
  const devices = useResource<Device[]>(devicesPath),
    [edit, pick] = useState<Device | null>(),
    [inspect, setInspect] = useState<{
      service: Service;
      route?: Route;
      mode?: string;
      prefillUser?: string;
      needOtp?: boolean;
    }>(),
    work = useWork();
  return (
    <div className="browser">
      <div className="page-title">
        <h1>NAS 管理</h1>
        <button className="btn primary" onClick={() => pick(null)}>
          <Plus size={17} />
          连接 NAS
        </button>
      </div>
      <div className="scroll">
        <div className="work-stack">
          {devices.isLoading ? (
            <Spinner />
          ) : devices.error ? (
            <Empty error={devices.error} retry={() => devices.refetch()} />
          ) : !devices.data?.length ? (
            <Empty icon={HardDrive}>
              连接群晖、OpenList、qBittorrent 或 Tailscale
            </Empty>
          ) : (
            devices.data.map((d) => (
              <section key={d.id} className="work-block">
                <div className="work-row">
                  <strong>{d.name}</strong>
                  <div className="work-actions">
                    <button className="btn" onClick={() => pick(d)}>
                      编辑
                    </button>
                    <button
                      className="btn"
                      onClick={() => {
                        if (
                          window.confirm("解绑 " + d.name + " 并清除本地会话与已保存凭据？")
                        )
                          work.run(async () => {
                            await write(
                              devicesPath + "/" + d.id,
                              undefined,
                              "DELETE",
                              d.rev,
                            );
                            await devices.refetch();
                            refresh("nas-photos-sources");
                          });
                      }}
                    >
                      解绑
                    </button>
                  </div>
                </div>
                {d.services.map((s) => {
                  const r = d.routes?.find((v) => v.serviceId === s.id);
                  return (
                    <div className="work-row flex-wrap" key={s.id}>
                      <div className="min-w-0 flex-1">
                        <div className="flex items-center gap-2 flex-wrap">
                          <strong>{kinds[s.kind]}</strong>
                          {r?.authenticated ? (
                            <span className="status-pill ok">
                              已登录{r.username ? ` · ${r.username}` : ""}
                            </span>
                          ) : r?.hasSavedCreds ? (
                            <span className="status-pill">已保存凭据</span>
                          ) : (
                            <span className="status-pill warn">未登录</span>
                          )}
                        </div>
                        <small className="block truncate">
                          {s.endpoints[0]?.url}　
                          {r?.online
                            ? "在线 " + (r.latencyMs ?? 0) + " ms"
                            : "待连接"}
                        </small>
                      </div>
                      <div className="work-actions">
                        <button
                          className="btn"
                          disabled={work.busy}
                          onClick={() =>
                            work.run(async () => {
                              await write("/nas/services/" + s.id + "/probe");
                              await devices.refetch();
                            })
                          }
                        >
                          检测
                        </button>
                        {!r?.authenticated && (
                          <button
                            className="btn primary"
                            onClick={() =>
                              setInspect({ service: s, route: r, mode: "login" })
                            }
                          >
                            <KeyRound size={15} />
                            登录
                          </button>
                        )}
                        <button
                          className="btn"
                          onClick={() => setInspect({ service: s, route: r })}
                        >
                          管理服务
                        </button>
                      </div>
                    </div>
                  );
                })}
              </section>
            ))
          )}
          {work.status}
        </div>
      </div>
      {edit !== undefined && (
        <Edit
          device={edit ?? undefined}
          site={site}
          close={() => pick(undefined)}
          onNeedOtp={(svc, username) =>
            setInspect({
              service: svc,
              mode: "login",
              prefillUser: username,
              needOtp: true,
            })
          }
        />
      )}
      {inspect && (
        <Inspect
          service={inspect.service}
          route={inspect.route}
          initialMode={inspect.mode}
          prefillUser={inspect.prefillUser}
          needOtp={inspect.needOtp}
          close={() => setInspect(undefined)}
        />
      )}
    </div>
  );
}
export function Downloads({ site }: { site: string }) {
  const devices = useResource<Device[]>(devicesPath),
    tasks = usePages<DTask>("/downloads");
  const [adding, show] = useState(false),
    work = useWork();
  const choices = (devices.data ?? []).flatMap((d) =>
    d.services
      .filter((s) => ["qbittorrent", "openlist"].includes(s.kind))
      .map((s) => ({ ...s, name: d.name + " · " + kinds[s.kind] })),
  );
  const list = tasks.items.filter((t) => t.destination.siteId === site);
  return (
    <div className="browser">
      <div className="page-title">
        <h1>离线下载</h1>
        <div className="work-actions">
          <IconButton
            label="刷新下载"
            icon={RefreshCw}
            onClick={() => tasks.refresh()}
          />
          <button className="btn primary" onClick={() => show(true)}>
            新建下载
          </button>
        </div>
      </div>
      <div className="scroll">
        <div className="work-stack">
          {!adding && work.status}
          {list.map((v) => (
            <section className="work-block" key={v.id}>
              <div className="work-row">
                <strong>
                  {v.engine === "qbittorrent"
                    ? "qBittorrent"
                    : "OpenList / aria2"}
                </strong>
                <small>{v.state}</small>
              </div>
              <p>{v.destination.path}</p>
              <progress
                max={Number(v.progress.total) || 1}
                value={Number(v.progress.done)}
              />
              <div className="work-actions">
                {Object.entries({
                  pause: "暂停",
                  resume: "继续",
                  recheck: "重新校验",
                  remove: "移除任务",
                }).map(([action, label]) =>
                  action !== "remove" && v.engine !== "qbittorrent" ? null : (
                    <button
                      className="btn"
                      key={action}
                      disabled={work.busy}
                      onClick={() => {
                        if (
                          action === "remove" &&
                          !window.confirm("移除任务并保留下载数据？")
                        )
                          return;
                        work.run(async () => {
                          await submit("/downloads/" + v.id + "/actions", {
                            action,
                            rev: v.rev,
                            deleteData: false,
                          });
                          await tasks.refresh();
                        });
                      }}
                    >
                      {label}
                    </button>
                  ),
                )}
              </div>
            </section>
          ))}
          {tasks.footer}
          {!list.length && tasks.ready && (
            <Empty icon={CloudDownload}>
              没有可见的任务。NAS 下载需要先登录对应服务。
            </Empty>
          )}
        </div>
      </div>
      {adding && (
        <Modal label="新建下载" close={() => show(false)}>
          <WorkForm
            busy={work.busy}
            label="提交下载"
            save={(d) =>
              work.run(async () => {
                const serviceId = field(d, "agent"),
                  engine =
                    choices.find((v) => v.id === serviceId)?.kind ===
                    "qbittorrent"
                      ? "qbittorrent"
                      : "openlist_aria2";
                await submit("/downloads", {
                  serviceId: serviceId || undefined,
                  siteId: serviceId ? undefined : site,
                  engine,
                  urls: field(d, "links")
                    .split("\n")
                    .map((v) => v.trim())
                    .filter(Boolean),
                  destination: { siteId: site, path: field(d, "path") },
                });
                show(false);
                await tasks.refresh();
                refresh("jobs");
              }, "已提交，可在传输任务中查看执行结果")
            }
          >
            <label>
              下载服务
              <select name="agent">
                <option value="">当前站点 · OpenList / aria2</option>
                {choices.map((v) => (
                  <option value={v.id} key={v.id}>
                    {v.name}
                  </option>
                ))}
              </select>
            </label>
            <label>
              下载链接，每行一条
              <textarea
                name="links"
                required
                placeholder="https://… 或 magnet:…"
              />
            </label>
            <label>
              目标站点目录
              <input
                name="path"
                required
                pattern="/.*"
                placeholder="/downloads"
              />
            </label>
            <small>使用 qBittorrent 时，目标必须位于设备的路径映射内。</small>
          </WorkForm>
          {work.status}
        </Modal>
      )}
    </div>
  );
}
