import { CloudRoots, hasCloudFiles } from "./CloudFiles";
import { useEffect, useState } from "react";
import { ArrowRightLeft, FolderSync, Plus } from "lucide-react";
import { write, type Job } from "./api";
import { Modal, Empty, date } from "./ui";
import {
  submit,
  useResource,
  usePages,
  useWork,
  field,
  WorkForm,
  refresh,
} from "./workspace";

type Root = { id: string; label: string; writable: boolean };
type Rule = {
  id: string;
  rev: string;
  name: string;
  direction: "both" | "download" | "upload";
  enabled: boolean;
  local: { rootId: string; relative: string };
  remote: { siteId: string; path: string };
  intervalSec: number;
  ignore: string[];
  lastSuccessAt: string | null;
  deletePolicy: string;
  conflict: string;
};
type Result = {
  itemId: string;
  label: string;
  before?: string;
  after?: string;
  outcome: string;
  problem?: { message: string };
};
type Conflict = { id: string; rev: string; relative: string; reason: string; localRev: string | null; remoteRev: string | null };
const directions = { both: "双向同步", upload: "仅上传", download: "仅下载" };
export function Results({
  id,
  close,
  title = "任务明细",
}: {
  id: string;
  close: () => void;
  title?: string;
}) {
  const list = usePages<Result>("/jobs/" + id + "/results");
  return (
    <Modal className="wide" label={title} close={close}>
      <div className="work-stack">
        {list.items.map((v, i) => (
          <div key={i} className="work-block">
            <strong>{v.label || v.itemId}</strong>
            <small>{[v.before, v.after].filter(Boolean).join(" → ")}</small>
            <small>
              {v.problem?.message ||
                (
                  {
                    ok: "正常",
                    failed: "失败",
                    skipped: "跳过",
                    rolledBack: "已回滚",
                  } as Record<string, string>
                )[v.outcome] ||
                v.outcome}
            </small>
          </div>
        ))}
        {list.footer}
        {!list.items.length && list.ready && <p>没有逐项变更记录</p>}
      </div>
    </Modal>
  );
}
function RuleEditor({
  rule,
  site,
  transfer,
  close,
  notify,
}: {
  notify: (s: string) => void;
  rule?: Rule;
  site: string;
  transfer: boolean;
  close: () => void;
}) {
  const roots = useResource<Root[]>("/roots");
  const { busy, run, status } = useWork();
  return (
    <Modal
      label={transfer ? "新建传输" : rule ? "编辑同步" : "新建同步"}
      close={close}
    >
      {!roots.data?.length ? (
        <p>尚未授权本地目录。请在宿主配置中启用应用文件夹。</p>
      ) : (
        <WorkForm
          busy={busy}
          label={transfer ? "提交传输" : "保存规则"}
          save={(d) =>
            run(async () => {
              const local = {
                  rootId: field(d, "root"),
                  relative: field(d, "local"),
                },
                remote = { siteId: site, path: field(d, "remote") },
                direction = field(d, "direction");
              if (transfer) {
                const [source, destination] =
                  direction === "upload"
                    ? [{ local }, { remote }]
                    : [{ remote }, { local }];
                await write<Job>("/transfers", {
                  source,
                  destination,
                  engine: field(d, "engine"),
                  collision: "fail",
                });
                refresh("jobs");
                notify("已提交，请查看传输任务");
              } else {
                const interval = Number(field(d, "interval")) * 60;
                if (
                  interval > 0 &&
                  d.has("enabled") &&
                  !window.confirm("定时同步将按规则自动修改文件，确认启用？")
                )
                  return;
                await write(
                  "/sync/rules" + (rule ? "/" + rule.id : ""),
                  {
                    local,
                    remote,
                    direction,
                    name: field(d, "name"),
                    enabled: d.has("enabled"),
                    intervalSec: interval,
                    conflict: field(d, "conflict"),
                    ignore: field(d, "ignore")
                      .split("\n")
                      .map((s) => s.trim())
                      .filter(Boolean),
                    deletePolicy: field(d, "deletion"),
                  },
                  rule ? "PUT" : "POST",
                  rule?.rev,
                );
                refresh("pages");
              }
              close();
            })
          }
        >
          {!transfer && (
            <label>
              规则名称
              <input name="name" defaultValue={rule?.name} required />
            </label>
          )}
          <label>
            方向
            <select
              name="direction"
              defaultValue={rule?.direction || "download"}
            >
              {Object.entries(directions).map(([k, v]) =>
                transfer && k === "both" ? null : (
                  <option value={k} key={k}>
                    {v}
                  </option>
                ),
              )}
            </select>
          </label>
          <label>
            本地位置
            <select name="root" defaultValue={rule?.local.rootId}>
              {roots.data.map((v) => (
                <option value={v.id} key={v.id}>
                  {v.label}
                  {!v.writable ? "（只读）" : ""}
                </option>
              ))}
            </select>
          </label>
          <label>
            {transfer ? "本地文件相对路径" : "本地子目录，点号代表根目录"}
            <input
              name="local"
              required
              defaultValue={rule?.local.relative ?? (transfer ? "" : ".")}
              placeholder="文档/笔记.txt"
            />
          </label>
          <label>
            {transfer ? "站点文件完整路径" : "站点目录"}
            <input
              required
              name="remote"
              pattern="/.*"
              defaultValue={rule?.remote.path}
              placeholder={transfer ? "/文档/笔记.txt" : "/我的文档"}
            />
          </label>
          {transfer ? (
            <>
              <label>
                引擎
                <select name="engine">
                  <option value="auto">自动</option>
                  <option value="go">Go</option>
                  <option value="rclone">Rclone</option>
                </select>
              </label>
              <small>重名时停止，不覆盖原件。提交后在传输任务中查看。</small>
            </>
          ) : (
            <>
              <label>
                冲突处理
                <select name="conflict" defaultValue={rule?.conflict || "ask"}>
                  <option value="ask">手动解决</option>
                  <option value="keepBoth">保留两份</option>
                  <option value="local">优先本地</option>
                  <option value="remote">优先远端</option>
                </select>
              </label>
              <label>
                删除策略
                <select
                  name="deletion"
                  defaultValue={rule?.deletePolicy || "never"}
                >
                  <option value="never">不传播删除</option>
                  <option value="trash">移到目标端 .drive-trash</option>
                </select>
                <small>一侧没有文件或一次移除至少 10 项时，先逐项确认冲突。</small>
              </label>
              <label>
                忽略规则，每行一条
                <textarea
                  name="ignore"
                  placeholder="*.tmp"
                  defaultValue={rule?.ignore?.join("\n")}
                />
              </label>
              <label>
                间隔分钟，0 为手动
                <input
                  type="number"
                  min="0"
                  name="interval"
                  defaultValue={rule ? rule.intervalSec / 60 : 0}
                  required
                />
              </label>
              <label className="check">
                <input
                  type="checkbox"
                  name="enabled"
                  defaultChecked={rule?.enabled ?? true}
                />
                启用规则
              </label>
            </>
          )}
        </WorkForm>
      )}
      {status}
    </Modal>
  );
}
function Conflicts({ rule, close }: { rule: Rule; close: () => void }) {
  const list = usePages<Conflict>("/sync/conflicts?ruleId=" + rule.id);
  const work = useWork();
  return (
    <Modal label="待解决冲突" close={close}>
      <div className="work-stack">
        {list.items.map((c) => (
          <div className="work-block" key={c.id}>
            <strong>{c.relative}</strong>
            <small>{c.reason === "delete_review" ? "删除保护，请确认保留哪一端" : c.reason}</small>
            <div className="work-actions">
              {Object.entries({
                keepBoth: "保留两份",
                local: c.localRev === null ? "将远端文件移到 .drive-trash" : "使用本地",
                remote: c.remoteRev === null ? "将本地文件移到 .drive-trash" : "使用远端",
                skip: "跳过",
              }).filter(([choice]) => {
                if (choice === "keepBoth") return c.localRev !== null && c.remoteRev !== null;
                if (choice === "local" && c.localRev === null) return rule.deletePolicy === "trash" && rule.direction !== "download";
                if (choice === "remote" && c.remoteRev === null) return rule.deletePolicy === "trash" && rule.direction !== "upload";
                return true;
              }).map(([choice, label]) => (
                <button
                  className="btn"
                  disabled={work.busy}
                  key={choice}
                  onClick={() => {
                    if (window.confirm(label + " · " + c.relative + "？"))
                      work.run(async () => {
                        await submit("/sync/conflicts/" + c.id + "/resolve", {
                          rev: c.rev,
                          choice,
                        });
                        await list.refresh();
                      });
                  }}
                >
                  {label}
                </button>
              ))}
            </div>
          </div>
        ))}
        {list.footer}
        {list.ready && !list.items.length && "暂无冲突"}
        {work.status}
      </div>
    </Modal>
  );
}
type Replica = {
  rev: string;
  enabled: boolean;
  deviceId: string;
  scopes: string[];
  pending: string;
  root: { siteId: string; path: string };
};
function Metadata({ site, close }: { site: string; close: () => void }) {
  const q = useResource<Replica>("/sync/metadata"),
    m = q.data,
    peers =
      useResource<{ deviceId: string; lastSeenAt: string }[]>("/sync/peers");
  const work = useWork();
  useEffect(() => {
    void q.refetch();
    void peers.refetch();
  }, []);
  return (
    <Modal label="跨设备数据同步" close={close}>
      {m && (
        <div className="work-stack">
          <small>
            这是全局设置。保存后使用当前站点的独立目录。请确保每台设备的编号不同。
          </small>
          <WorkForm
            busy={work.busy}
            label="保存同步范围"
            save={(d) =>
              work.run(async () => {
                await write(
                  "/sync/metadata",
                  {
                    deviceId: field(d, "device"),
                    enabled: d.has("enabled"),
                    scopes: d.getAll("scope"),
                    root: { siteId: site, path: field(d, "path") },
                  },
                  "PUT",
                  m.rev,
                );
                await q.refetch();
              }, "设置已保存")
            }
          >
            <label>
              设备编号
              <input
                required
                name="device"
                defaultValue={m.deviceId || crypto.randomUUID()}
              />
            </label>
            <label>
              站点数据目录
              <input
                name="path"
                required
                pattern="/.*"
                defaultValue={m.root?.path || "/DriveMetadata"}
              />
            </label>
            <div className="work-actions">
              {Object.entries({
                favorites: "收藏",
                progress: "进度",
                playlists: "歌单",
                highlights: "书签",
                watched: "已看",
                tags: "标签",
                preferences: "偏好",
              }).map(([key, v]) => (
                <label className="check" key={key}>
                  <input
                    name="scope"
                    type="checkbox"
                    value={key}
                    defaultChecked={m.scopes?.includes(key)}
                  />
                  {v}
                </label>
              ))}
            </div>
            <label className="check">
              <input
                name="enabled"
                type="checkbox"
                defaultChecked={m.enabled}
              />
              启用跨设备同步
            </label>
          </WorkForm>
          <button
            disabled={work.busy || !m.enabled || site !== m.root?.siteId}
            className="btn"
            onClick={() =>
              work.run(async () => {
                await submit("/sync/metadata/runs", {});
                await q.refetch();
                await peers.refetch();
              }, "同步完成")
            }
          >
            立即同步 · 待处理 {m.pending}
          </button>
          {peers.data?.map((p) => (
            <small key={p.deviceId}>
              {p.deviceId} · {date(p.lastSeenAt)}
            </small>
          ))}
        </div>
      )}
      {q.error && <Empty error={q.error} />}
      {work.status}
    </Modal>
  );
}
export function Sync({
  site,
  notify,
}: {
  site: string;
  notify: (s: string) => void;
}) {
  const rules = usePages<Rule>("/sync/rules"),
    list = rules.items.filter((v) => v.remote.siteId === site);
  const [mode, show] = useState(""),
    [active, pick] = useState<Rule>(),
    [preview, set] = useState("");
  const work = useWork();
  const close = () => show("");
  function launch(v: Rule, dryRun: boolean) {
    if (
      !dryRun &&
      !window.confirm(
        "立即按「" + v.name + "」同步，两端文件可能发生更改。确认继续？",
      )
    )
      return;
    work.run(async () => {
      const job = await submit("/sync/rules/" + v.id + "/runs", { dryRun });
      await rules.refresh();
      if (dryRun) set(job.id);
      else notify("同步完成");
    });
  }
  return (
    <div className="browser">
      <div className="page-title">
        <h1>同步中心</h1>
        <button
          className="btn primary"
          onClick={() => {
            pick(undefined);
            show("edit");
          }}
        >
          <Plus size={16} />
          新建同步
        </button>
      </div>
      <div className="work-actions">
        <button className="btn" onClick={() => show("meta")}>
          跨设备数据
        </button>
        <button className="btn" onClick={() => show("transfer")}>
          <ArrowRightLeft size={16} />
          新建传输
        </button>
      </div>
      <div className="scroll">
        <div className="work-stack">
          {work.status}
          {hasCloudFiles() && <CloudRoots key={site} site={site} />}
          {list.map((v) => (
            <section className="work-block" key={v.id}>
              <div className="work-row">
                <FolderSync size={20} className="accent" />
                <strong>{v.name}</strong>
                <small>
                  {v.enabled
                    ? v.intervalSec
                      ? "每 " + v.intervalSec / 60 + " 分钟"
                      : "手动"
                    : "已停用"}
                </small>
              </div>
              <p>
                {v.local.relative}　·　{directions[v.direction]}　·　
                {v.remote.path}
              </p>
              <small>
                {v.lastSuccessAt
                  ? "上次同步 " + date(v.lastSuccessAt)
                  : "尚未同步"}{" "}
                · {v.deletePolicy === "never" ? "不传播删除" : "移到目标端 .drive-trash"}
              </small>
              <div className="work-actions">
                <button
                  className="btn"
                  disabled={work.busy || !v.enabled}
                  onClick={() => launch(v, true)}
                >
                  预演
                </button>
                <button
                  disabled={work.busy || !v.enabled}
                  className="btn primary"
                  onClick={() => launch(v, false)}
                >
                  立即同步
                </button>
                <button
                  className="btn"
                  onClick={() => {
                    pick(v);
                    show("conflict");
                  }}
                >
                  冲突
                </button>
                <button
                  className="btn"
                  onClick={() => {
                    pick(v);
                    show("edit");
                  }}
                >
                  编辑
                </button>
                <button
                  className="btn"
                  onClick={() => {
                    if (window.confirm("移除规则并保留两端文件？"))
                      work.run(async () => {
                        await write(
                          "/sync/rules/" + v.id,
                          undefined,
                          "DELETE",
                          v.rev,
                        );
                        await rules.refresh();
                      });
                  }}
                >
                  移除
                </button>
              </div>
            </section>
          ))}
          {rules.footer}
          {!list.length && rules.ready && (
            <Empty icon={FolderSync}>
              添加同步规则后，可先预演并检查文件变更。
            </Empty>
          )}
        </div>
      </div>
      {preview && (
        <Results
          title="预演结果 · 未修改文件"
          id={preview}
          close={() => set("")}
        />
      )}
      {(mode === "edit" || mode === "transfer") && (
        <RuleEditor
          site={site}
          transfer={mode === "transfer"}
          rule={mode === "edit" ? active : undefined}
          close={close}
          notify={notify}
        />
      )}
      {mode === "conflict" && active && (
        <Conflicts rule={active} close={close} />
      )}
      {mode === "meta" && <Metadata site={site} close={close} />}
    </div>
  );
}
