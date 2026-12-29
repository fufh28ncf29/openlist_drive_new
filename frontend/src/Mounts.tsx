import { useState } from "react";
import { write, type Site } from "./api";
import {
  MetasPanel,
  roleLabel,
  SiteSettingsPanel,
  UnsupportedDriversBlock,
  UsersPanel,
  type Account,
} from "./AdminPanels";
import { DriverForm, type Driver } from "./DriverForm";
import { Restore } from "./Restore";
import { Empty, Modal, Spinner } from "./ui";
import {
  field,
  refresh,
  usePages,
  useResource,
  useWork,
  WorkForm,
} from "./workspace";

type Mount = {
  id: string;
  rev: string;
  driver: string;
  mountPath: string;
  remark?: string;
  system?: boolean;
  managed: boolean;
  imported: boolean;
  enabled: boolean;
  options: { cacheMinutes?: string; username?: string; address?: string };
  status: string;
};

type AdminTab = "storages" | "users" | "metas" | "settings";

function StoragesPanel({
  siteId,
  isLocal,
  onBusy,
}: {
  siteId: string;
  isLocal: boolean;
  onBusy: (busy: boolean) => void;
}) {
  const storageRoot = `/sites/${siteId}/storages`;
  const list = usePages<Mount>(storageRoot);
  const drivers = useResource<Driver[]>(`/sites/${siteId}/drivers`);
  const [mode, set] = useState<"browse" | "save" | "remove" | "restore" | "driver">("browse");
  const [importing, setImporting] = useState(false);
  const [selected, select] = useState<Mount>();
  const w = useWork();

  const availableDrivers = drivers.data?.filter((d) => d.restorable) || [];

  function lock(busy: boolean) {
    setImporting(busy);
    onBusy(busy);
  }

  function done() {
    refresh("pages", "files", "resource", "search");
    set("browse");
    select(undefined);
  }

  function save(d: FormData) {
    void w.run(
      async () => {
        onBusy(true);
        try {
          await write(
            selected ? storageRoot + "/" + selected.id : storageRoot,
            {
              driver: "WebDav",
              enabled: true,
              mountPath: selected?.mountPath || "/" + field(d, "folder"),
              options: selected?.options || {
                address: field(d, "address"),
                username: field(d, "username"),
              },
              secrets: { password: String(d.get("password")) },
            },
            selected ? "PUT" : "POST",
            selected?.rev,
          );
          done();
        } finally {
          onBusy(false);
        }
      },
      selected ? "密码已更新" : "存储已添加，打开目录时验证连接",
    );
  }

  if (mode === "driver") {
    return (
      <DriverForm
        siteId={siteId}
        target={selected}
        drivers={availableDrivers}
        back={done}
        lock={lock}
      />
    );
  }
  if (mode === "restore") {
    return <Restore siteId={siteId} back={done} busy={importing} setBusy={lock} />;
  }
  if (mode !== "browse") {
    return (
      <>
        <button className="btn" disabled={w.busy} onClick={done}>
          返回存储列表
        </button>
        {mode === "remove" && selected ? (
          <div className="work-block">
            <p>
              从{isLocal ? "本机" : "远端站点"}移除 {selected.mountPath}{" "}
              和对应目录索引？服务器上的文件会保留。
            </p>
            <button
              className="btn danger"
              disabled={w.busy}
              onClick={() =>
                w.run(async () => {
                  onBusy(true);
                  try {
                    await write(
                      storageRoot + "/" + selected.id,
                      undefined,
                      "DELETE",
                      selected.rev,
                    );
                    done();
                  } finally {
                    onBusy(false);
                  }
                }, "已移除挂载")
              }
            >
              确认移除
            </button>
          </div>
        ) : (
          <WorkForm
            busy={w.busy}
            label={selected ? "保存新密码" : "保存挂载"}
            save={save}
          >
            {selected ? (
              <strong>{selected.mountPath}</strong>
            ) : (
              <>
                <label>
                  文件夹名称
                  <input
                    required
                    maxLength={100}
                    name="folder"
                    pattern="[^/]+"
                    placeholder="家庭 NAS"
                  />
                </label>
                <label>
                  WebDAV 地址
                  <input
                    required
                    type="url"
                    pattern="https://.+"
                    name="address"
                    placeholder="https://nas.example.com/dav"
                  />
                </label>
                <label>
                  用户名
                  <input required autoComplete="off" name="username" />
                </label>
              </>
            )}
            <label>
              应用密码
              <input
                required
                autoComplete="new-password"
                name="password"
                type="password"
              />
            </label>
            <small>
              OpenList 会在私有数据库中保存连接信息和密码。建议使用权限受限的专用密码。
            </small>
          </WorkForm>
        )}
        {w.status}
      </>
    );
  }

  return (
    <>
      <div className="work-row">
        <strong>{isLocal ? "本机存储" : "远端站点存储"}</strong>
        <div className="work-actions">
          <button
            className="btn"
            disabled={w.busy}
            onClick={() =>
              w.run(async () => {
                onBusy(true);
                try {
                  await write(storageRoot + "/reload", {}, "POST");
                  done();
                } finally {
                  onBusy(false);
                }
              }, "已重新加载全部存储")
            }
          >
            全部重载
          </button>
          <button className="btn primary" disabled={w.busy} onClick={() => set("restore")}>
            导入备份
          </button>
        </div>
      </div>
      {availableDrivers.length > 0 && (
        <button className="btn" disabled={w.busy} onClick={() => set("driver")}>
          添加存储
        </button>
      )}
      <details className="work-block">
        <summary>
          已加载官方驱动 · {drivers.data ? `${drivers.data.length} 个` : "读取中"}
        </summary>
        <p className="muted break-all">
          {drivers.data?.map((d) => d.name).join("、") || "读取中"}
        </p>
      </details>
      {drivers.error && <Empty error={drivers.error} />}
      <UnsupportedDriversBlock drivers={drivers.data} />
      <div className="work-stack">
        {list.items.map((m) => (
          <div key={m.id} className="work-block">
            <div className="work-row">
              <strong>{m.mountPath}</strong>
              <small>
                {m.driver} ·{" "}
                {m.status === "loaded"
                  ? "已加载"
                  : m.status === "disabled"
                    ? "已停用"
                    : "加载失败"}
              </small>
            </div>
            {m.remark && <small className="break-all">备注：{m.remark}</small>}
            {m.managed && !m.system && (
              <>
                {m.options.address && <small className="break-all">{m.options.address}</small>}
                {m.imported && (
                  <details>
                    <summary>调整缓存时间（保留连接凭据）</summary>
                    <form
                      key={m.rev}
                      onSubmit={(event) => {
                        event.preventDefault();
                        const cacheMinutes = Number(
                          new FormData(event.currentTarget).get("minutes"),
                        );
                        void w.run(async () => {
                          onBusy(true);
                          try {
                            await write(storageRoot + "/" + m.id, { cacheMinutes }, "PUT", m.rev);
                          } finally {
                            onBusy(false);
                            done();
                          }
                        }, "已更新缓存时间");
                      }}
                    >
                      <label>
                        目录缓存分钟数
                        <input
                          name="minutes"
                          type="number"
                          min="0"
                          max="525600"
                          required
                          defaultValue={m.options.cacheMinutes}
                        />
                      </label>
                      <button className="btn" disabled={w.busy}>
                        仅保存缓存时间
                      </button>
                    </form>
                  </details>
                )}
                <div className="work-actions">
                  <button
                    className="btn"
                    disabled={w.busy}
                    onClick={() =>
                      w.run(async () => {
                        onBusy(true);
                        try {
                          await write(
                            storageRoot + "/" + m.id,
                            { enabled: !m.enabled },
                            "PUT",
                            m.rev,
                          );
                        } finally {
                          onBusy(false);
                          done();
                        }
                      }, m.enabled ? "挂载已停用" : "挂载已启用")
                    }
                  >
                    {m.enabled ? "停用" : "启用"}
                  </button>
                  {m.imported &&
                    drivers.data?.some((d) => d.name === m.driver && d.restorable) && (
                      <button
                        className="btn"
                        disabled={w.busy}
                        onClick={() => {
                          select(m);
                          set("driver");
                        }}
                      >
                        重新配置
                      </button>
                    )}
                  {!m.imported && m.enabled && (
                    <button
                      className="btn"
                      disabled={w.busy}
                      onClick={() => {
                        select(m);
                        set("save");
                      }}
                    >
                      更新密码
                    </button>
                  )}
                  <button
                    className="btn danger"
                    disabled={w.busy}
                    onClick={() => {
                      select(m);
                      set("remove");
                    }}
                  >
                    移除挂载
                  </button>
                </div>
              </>
            )}
          </div>
        ))}
        {list.footer}
      </div>
      {isLocal && drivers.data?.some((d) => d.name === "WebDav" && d.writable) && (
        <button
          className="btn primary"
          onClick={() => {
            select(undefined);
            set("save");
          }}
        >
          添加 WebDAV
        </button>
      )}
      {w.status}
    </>
  );
}

export function Mounts({
  close,
  siteId = "local",
}: {
  close: () => void;
  siteId?: string;
}) {
  const [target, setTarget] = useState(siteId);
  const [tab, setTab] = useState<AdminTab>("storages");
  const [busy, setBusy] = useState(false);

  const sites = useResource<Site[]>("/sites");
  const me = useResource<Account>(target ? "/sites/" + target + "/me" : "");

  const authSites = (sites.data ?? []).filter((s) => s.authenticated && s.kind !== "webdav");
  const currentSite = sites.data?.find((s) => s.id === target);
  const isLocal = target === "local";
  const siteLabel = isLocal
    ? "本机内嵌 OpenList"
    : currentSite
      ? `${currentSite.name}（远端）`
      : `远端站点 ${target}`;

  const tabs: readonly [AdminTab, string][] = [
    ["storages", "存储与驱动"],
    ["users", "用户与权限"],
    ["metas", "路径元信息"],
    ["settings", "站点设置"],
  ];

  return (
    <Modal
      className="wide"
      label="OpenList 后台管理"
      close={() => {
        if (!busy) close();
      }}
    >
      <div
        className={"admin-scope " + (isLocal ? "local" : "remote")}
        data-scope={isLocal ? "local" : "remote"}
      >
        <div className="work-row">
          <strong>
            {isLocal
              ? "本机内嵌 OpenList"
              : `远端站点 · ${currentSite?.name || target}`}
          </strong>
          <small>{isLocal ? "本机实例" : "远端实例"}</small>
        </div>
        <small className="break-all">
          {isLocal
            ? "当前操作仅影响本机 OpenList；远端站点不会成为默认管理目标。"
            : `${currentSite?.baseUrl || target} · 修改将直接生效于远端站点，请确认已选定正确目标。`}
        </small>
        {authSites.length > 1 && (
          <label>
            切换管理目标站点
            <select
              disabled={busy}
              value={target}
              onChange={(e) => {
                setTarget(e.target.value);
                setTab("storages");
              }}
            >
              {authSites.map((s) => (
                <option key={s.id} value={s.id}>
                  {s.id === "local"
                    ? `本机内嵌 · ${s.name}`
                    : `远端站点 · ${s.name}`}
                </option>
              ))}
            </select>
          </label>
        )}
      </div>

      {me.error ? (
        <Empty error={me.error} retry={() => me.refetch()} />
      ) : !me.data ? (
        <Spinner />
      ) : !me.data.admin ? (
        <div className="work-block admin-notice" role="alert">
          <strong>普通用户无权操作 OpenList 后台</strong>
          <p>
            当前账号 {me.data.username}（{roleLabel(me.data.role)}）不是该站点管理员，无权查看或修改存储、用户权限、元信息与站点设置。
          </p>
        </div>
      ) : (
        <>
          <div className="work-actions admin-tabs" role="tablist" aria-label="后台管理分组">
            {tabs.map(([id, label]) => (
              <button
                key={id}
                type="button"
                role="tab"
                aria-selected={tab === id}
                className="btn"
                disabled={busy}
                onClick={() => setTab(id)}
              >
                {label}
              </button>
            ))}
          </div>

          {tab === "storages" && (
            <StoragesPanel key={target} siteId={target} isLocal={isLocal} onBusy={setBusy} />
          )}
          {tab === "users" && (
            <UsersPanel
              key={target}
              siteId={target}
              siteLabel={siteLabel}
              me={me.data}
              onBusy={setBusy}
            />
          )}
          {tab === "metas" && (
            <MetasPanel key={target} siteId={target} onBusy={setBusy} />
          )}
          {tab === "settings" && (
            <SiteSettingsPanel key={target} siteId={target} onBusy={setBusy} />
          )}
        </>
      )}
    </Modal>
  );
}
