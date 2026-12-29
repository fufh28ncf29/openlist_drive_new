import { DriverForm, type Driver } from "./DriverForm";
import { Restore } from "./Restore";
import { useState } from "react";
import { write } from "./api";
import { Empty, Modal } from "./ui";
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
  managed: boolean;
  imported: boolean;
  enabled: boolean;
  options: { cacheMinutes?: string; username?: string; address?: string };
  status: string;
};
const root = "/sites/local/storages";

export function Mounts({ close }: { close: () => void }) {
  const list = usePages<Mount>(root);
  const drivers = useResource<Driver[]>(
    "/sites/local/drivers",
  );
  const [mode, set] = useState<"browse" | "save" | "remove" | "restore" | "driver">("browse");
  const [importing, setImporting] = useState(false);
  const [selected, select] = useState<Mount>();
  const w = useWork();
  function done() {
    refresh("pages", "files", "resource", "search");
    set("browse");
    select(undefined);
  }
  function save(d: FormData) {
    void w.run(
      async () => {
        await write(
          selected ? root + "/" + selected.id : root,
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
      },
      selected ? "密码已更新" : "存储已添加，打开目录时验证连接",
    );
  }
  return (
    <Modal label="OpenList 后台管理" close={() => { if (!w.busy && !importing) close(); }}>
      {mode === "driver" ? (
        <DriverForm target={selected} drivers={drivers.data?.filter((d) => d.restorable && d.additional?.length) || []} back={done} lock={setImporting} />
      ) : mode === "restore" ? (
        <Restore back={done} busy={importing} setBusy={setImporting} />
      ) : mode === "browse" ? (
        <>
          <div className="work-row">
            <strong>本机存储</strong>
            <button className="btn primary" disabled={w.busy} onClick={() => set("restore")}>导入备份</button>
          </div>
          {drivers.data?.some((d) => d.restorable && d.additional?.length) && (
            <button className="btn" disabled={w.busy} onClick={() => set("driver")}>添加存储</button>
          )}
          <p className="muted break-all">
            已加载驱动 ·{" "}
            {drivers.data?.map((d) => d.name).join("、") || "读取中"}
          </p>
          {drivers.error && <Empty error={drivers.error} />}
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
                {m.managed && (
                  <>
                    {m.options.address && <small className="break-all">{m.options.address}</small>}
                    {m.imported && m.enabled && <details>
                      <summary>调整缓存时间（保留连接凭据）</summary>
                      <form key={m.rev} onSubmit={event => {
                        event.preventDefault();
                        const cacheMinutes = Number(new FormData(event.currentTarget).get("minutes"));
                        void w.run(async () => {
                          try { await write(root + "/" + m.id, {cacheMinutes}, "PUT", m.rev); }
                          finally { done(); }
                        }, "已更新缓存时间");
                      }}>
                        <label>目录缓存分钟数<input name="minutes" type="number" min="0" max="525600" required defaultValue={m.options.cacheMinutes} /></label>
                        <button className="btn" disabled={w.busy}>仅保存缓存时间</button>
                      </form>
                    </details>}
                    <div className="work-actions">
                      <button className="btn" disabled={w.busy} onClick={() => w.run(async () => {
                        try {
                          await write(root + "/" + m.id, {enabled: !m.enabled}, "PUT", m.rev);
                        } finally { done(); }
                      }, m.enabled ? "挂载已停用" : "挂载已启用")}>
                        {m.enabled ? "停用" : "启用"}
                      </button>
                      {m.imported && m.enabled && drivers.data?.some((d) => d.name === m.driver && d.restorable && d.additional?.length) && (
                        <button className="btn" disabled={w.busy} onClick={() => { select(m); set("driver"); }}>
                          重新配置
                        </button>
                      )}
                      {!m.imported && m.enabled && <button
                        className="btn"
                        disabled={w.busy}
                        onClick={() => {
                          select(m);
                          set("save");
                        }}
                      >
                        更新密码
                      </button>}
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
          {drivers.data?.some((d) => d.name === "WebDav" && d.writable) && (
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
        </>
      ) : (
        <>
          <button className="btn" disabled={w.busy} onClick={done}>
            返回存储列表
          </button>
          {mode === "remove" && selected ? (
            <div className="work-block">
              <p>
                从本机移除 {selected.mountPath}{" "}
                和对应目录索引？服务器上的文件会保留。
              </p>
              <button
                className="btn danger"
                disabled={w.busy}
                onClick={() =>
                  w.run(async () => {
                    await write(
                      root + "/" + selected.id,
                      undefined,
                      "DELETE",
                      selected.rev,
                    );
                    done();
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
                本机 OpenList
                会在应用私有数据库中保存连接信息和密码。建议使用权限受限的专用密码。
              </small>
            </WorkForm>
          )}
        </>
      )}
      {mode !== "restore" && mode !== "driver" && w.status}
    </Modal>
  );
}
