import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { invoke } from "@tauri-apps/api/core";
import { Cloud, FolderOpen, HardDrive, Pin, RefreshCw, Upload } from "lucide-react";
import { cache, get, message, url, waitJob, write, type Entry, type Job, type Status } from "./api";
import { Modal, Spinner, bytes } from "./ui";

type Item = Pick<Entry, "id" | "rev" | "name" | "kind">;
type Snapshot = {
  state: string;
  rootId?: string;
  fileId?: string;
  rev?: string;
  path?: string;
  onDiskBytes: number;
  modifiedBytes: number;
  inSync: boolean;
  pinned: boolean;
};

const labels: Record<string, string> = {
  unmanaged: "尚未连接资源管理器",
  connected: "已连接资源管理器",
  incomplete: "已连接，目录尚未补齐。请查看传输任务。",
  paused: "已暂停按需读取",
  disconnected: "未连接，请检查 Windows 云文件支持并重试",
  nested: "已包含在上级同步目录中",
  unverified: "无法核对占位文件，请检查本机文件和云端版本",
  pinned: "始终在此设备上保留",
  local: "已下载到本机",
  partial: "部分内容在本机",
  online: "仅联机",
  dirty: "本机有未同步的修改，已阻止释放",
};
const prompts = {
  register: "在 Windows 个人配置目录中创建或补齐占位文件？首次打开时会下载内容。已有文件不会被覆盖。",
  pause: "暂停此目录的按需读取？已下载的文件将保留在本机。",
  pin: "下载完整文件并始终保留在此设备上？",
  release: "释放本机缓存？保留云端原件和占位文件。下次打开需要联网。",
  copy: "将本机修改作为新副本上传到原目录？原件保持不变，本机修改会继续受到保护。",
};

export function hasCloudFiles() {
  return cache.getQueryData<Status>(["bootstrap"])?.capabilities.cloudFiles === true;
}

function Reveal({ id }: { id: string }) {
  const [failed, setFailed] = useState(false);
  return (
    <>
      <button className="btn" onClick={() => {
        setFailed(false);
        void invoke("show_cloud_root", { id }).catch(() => setFailed(true));
      }}>
        <FolderOpen size={16} /> 在资源管理器中打开
      </button>
      {failed && <small role="alert">无法打开同步目录，请检查本机连接。</small>}
    </>
  );
}

export function CloudDialog({ site, file, close }: {
  site: string;
  file: Item;
  close: () => void;
}) {
  const [busy, setBusy] = useState(false);
  const [note, setNote] = useState("");
  const folder = file.kind === "folder";
  const query = useQuery({
    queryKey: ["cloud-files", site, file.id, file.rev],
    queryFn: ({ signal }) => get<Snapshot>(url("/cloud-files", { siteId: site, fileId: file.id }), signal),
    staleTime: 0,
    refetchInterval: 2500,
    refetchOnWindowFocus: true,
  });
  const v = query.data;
  const connected = v?.state === "connected" || v?.state === "incomplete";
  const managed = v && ["local", "pinned", "partial", "online", "dirty"].includes(v.state);
  const clean = managed && v.inSync && v.modifiedBytes === 0;

  async function act(action: keyof typeof prompts) {
    if (busy || !window.confirm(prompts[action])) return;
    setBusy(true);
    setNote("");
    try {
      const job = await write<Job>("/cloud-files", {
        fileId: file.id,
        rev: folder && v?.fileId === file.id && v.rev ? v.rev : file.rev,
        action,
        confirm: true,
      });
      void cache.invalidateQueries({ queryKey: ["jobs"] });
      await waitJob(job);
      const result = await query.refetch();
      if (result.isError) throw Error("任务已执行，暂时无法核对系统状态，请刷新。");
      const status = result.data;
      if (action === "pin" && status?.state !== "pinned")
        throw Error("尚未确认文件已完整保留在本机，请刷新状态。");
      if (action === "release" && (status?.state !== "online" || status.onDiskBytes !== 0))
        throw Error("尚未确认磁盘空间已释放，请刷新状态。");
      setNote(action === "copy" ? "已上传本地编辑副本，云端原件未改动。" : "任务完成，已重新读取系统状态。");
    } catch (e) {
      setNote(message(e));
    } finally {
      setBusy(false);
      void cache.invalidateQueries({ queryKey: ["cloud-files", site] });
    }
  }

  return (
    <Modal label="Windows 按需文件" close={close}>
      <div className="work-stack">
        <strong className="break-all">{file.name}</strong>
        {query.isLoading && <Spinner />}
        {query.error ? <p role="alert">{message(query.error)}</p> : v && (
          <>
            <div className="work-row" role="status">
              {v.state === "online" ? <Cloud size={19} /> : <HardDrive size={19} />}
              <strong>{labels[v.state] ?? "状态未知"}</strong>
            </div>
            {v.path && <small className="break-all">同步目录 · {v.path}</small>}
            {managed && <small>本机数据 · {bytes(String(v.onDiskBytes))}　修改数据 · {bytes(String(v.modifiedBytes))}</small>}
            {!folder && v.state === "unmanaged" && <p>请先在上级文件夹菜单中选择“Windows 按需文件”，再连接资源管理器。</p>}
            <div className="work-row">
              {folder && v.state !== "nested" && (
                <button className="btn primary" disabled={busy} onClick={() => act("register")}>
                  {connected ? "补齐占位文件" : "连接资源管理器"}
                </button>
              )}
              {folder && connected && <button className="btn" disabled={busy} onClick={() => act("pause")}>暂停连接</button>}
              {managed && (
                <>
                  <button className="btn" disabled={busy || !clean || v.state === "pinned"} onClick={() => act("pin")}>
                    <Pin size={16} /> 固定离线
                  </button>
                  <button className="btn" disabled={busy || !clean || v.state === "online"} onClick={() => act("release")}>
                    <Cloud size={16} /> 释放空间
                  </button>
                  {v.state === "dirty" && (
                    <button className="btn" disabled={busy} onClick={() => act("copy")}><Upload size={16} /> 上传编辑副本</button>
                  )}
                </>
              )}
            </div>
            {v.rootId && <Reveal id={v.rootId} />}
          </>
        )}
        <button className="btn" disabled={query.isFetching} onClick={() => void query.refetch()}>
          <RefreshCw size={16} /> 刷新系统状态
        </button>
        {busy && <small role="status">正在执行，可关闭窗口并在传输任务中查看。</small>}
        {note && <p role="status">{note}</p>}
      </div>
    </Modal>
  );
}

export function CloudRoots({ site }: { site: string }) {
  const [chosen, choose] = useState<Item>();
  const roots = useQuery({
    queryKey: ["cloud-files", site, "roots"],
    queryFn: ({ signal }) => get<Snapshot[]>(url("/cloud-files", { siteId: site }), signal),
    staleTime: 0,
    refetchOnWindowFocus: true,
    refetchInterval: 10000,
  });
  return (
    <section className="work-block">
      <div className="work-row"><HardDrive size={18} /><strong>Windows 按需文件</strong></div>
      {roots.error ? <p role="alert">{message(roots.error)}</p> :
        !roots.data?.length && <small>在文件管理中右键文件夹，选择“Windows 按需文件”连接资源管理器。</small>}
      {roots.data?.map((v) => (
        <div key={v.rootId} className="work-row">
          <strong className="break-all">{v.path}</strong>
          <small>{labels[v.state]}</small>
          {v.rootId && <Reveal id={v.rootId} />}
          {v.fileId && v.rev && <button className="btn" onClick={() =>
            choose({ id: v.fileId!, rev: v.rev!, name: v.path!, kind: "folder" })
          }>管理连接</button>}
        </div>
      ))}
      {chosen && <CloudDialog site={site} file={chosen} close={() => choose(undefined)} />}
    </section>
  );
}
