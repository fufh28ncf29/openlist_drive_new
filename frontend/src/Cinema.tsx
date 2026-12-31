import { useState } from "react";
import { Check, Film, Play } from "lucide-react";
import { type Entry, get, url, write } from "./api";
import { LibraryThumb } from "./Media";
import { Modal } from "./ui";
import {
  usePages,
  useResource,
  useWork,
  refresh,
  field,
  submit,
  WorkForm,
} from "./workspace";
import type { Open } from "./main";
import type { Item } from "./Center";

type Policy = {
  rev: string;
  moviePattern: string;
  episodePattern: string;
  language: string;
  providers: string[];
  autoOrganize: boolean;
  writeback: boolean;
  hasTmdbKey?: boolean;
  tmdbApiBase?: string;
};
type Episode = {
  id: string;
  title: string;
  season: number;
  number: number;
  fileId: string;
  watched: boolean;
};
type Plan = { planId: string; rev: string };
type Change = {
  source: { id: string };
  from: { path: string };
  to: { path: string };
  conflict?: string;
};
export function Organize({
  site,
  library,
  close,
}: {
  site: string;
  library: string;
  close: () => void;
}) {
  const policy = useResource<Policy>("/cinema/settings?siteId=" + site);
  const config = policy.data;
  const [plan, set] = useState<Plan>();
  const rows = usePages<Change>(plan ? "/cinema/plans/" + plan.planId : "");
  const { run, busy, status } = useWork();
  const providerLabels: Record<string, string> = {
    tmdb: "TMDB",
    bangumi: "Bangumi（番剧）",
    douban: "豆瓣",
    imdb: "IMDb",
  };
  return (
    <Modal label="命名与刮削" className="wide" close={close}>
      {config && !plan && (
        <>
          <p>此策略对当前站点的影视库生效。个人视频不参与自动整理。</p>
          <WorkForm
            label="保存策略"
            busy={busy}
            save={(d) =>
              run(async () => {
                const body: Record<string, unknown> = {
                  providers: d.getAll("provider"),
                  moviePattern: field(d, "movie"),
                  episodePattern: field(d, "episode"),
                  language: config.language,
                  autoOrganize: d.has("auto"),
                  writeback: d.has("write"),
                };
                const tmdbKey = field(d, "tmdbApiKey").trim();
                if (tmdbKey) body.tmdbApiKey = tmdbKey;
                const tmdbBase = field(d, "tmdbApiBase").trim();
                if (tmdbBase) body.tmdbApiBase = tmdbBase;
                await write(
                  "/cinema/settings/" + site,
                  body,
                  "PUT",
                  config.rev,
                );
                await policy.refetch();
              }, "策略已保存")
            }
          >
            <label>
              电影命名
              <input name="movie" required defaultValue={config.moviePattern} />
            </label>
            <label>
              剧集命名
              <input
                name="episode"
                required
                defaultValue={config.episodePattern}
              />
            </label>
            <small>
              优先同目录 NFO 和海报。仅在勾选后向以下来源发送影片查询（Bangumi 免密钥，TMDB 需填写 API Key）。
            </small>
            <div className="work-actions flex-wrap">
              {["tmdb", "bangumi", "douban", "imdb"].map((v) => (
                <label className="check" key={v}>
                  <input
                    name="provider"
                    value={v}
                    type="checkbox"
                    defaultChecked={config.providers.includes(v)}
                  />
                  {providerLabels[v]}
                </label>
              ))}
            </div>
            <label>
              TMDB API Key（可选）
              <input
                name="tmdbApiKey"
                type="password"
                autoComplete="off"
                placeholder={config.hasTmdbKey ? "已配置（留空保持不变）" : "填写 TMDB v3 API Key"}
              />
            </label>
            <label>
              TMDB API 地址（可选反代）
              <input
                name="tmdbApiBase"
                defaultValue={config.tmdbApiBase ?? ""}
                placeholder="https://api.themoviedb.org/3"
              />
            </label>
            <label className="check">
              <input
                type="checkbox"
                name="auto"
                defaultChecked={config.autoOrganize}
              />
              扫描时自动改名再刮削，冲突时停止自动整理
            </label>
            <label className="check">
              <input
                type="checkbox"
                name="write"
                defaultChecked={config.writeback}
              />
              自动整理时写回同目录元数据
            </label>
          </WorkForm>
          <hr />
          <button
            className="btn"
            disabled={busy}
            onClick={() =>
              run(async () => {
                const job = await submit("/cinema/plans", {
                  libraryId: library,
                });
                if (!job.plan) throw Error("无法读取整理计划");
                set(job.plan);
              })
            }
          >
            按已保存策略预览本目录
          </button>
        </>
      )}
      {policy.error && <p role="alert">无法读取站点策略</p>}
      {plan && (
        <div className="work-stack">
          {rows.items.map((v) => (
            <div className="work-block" key={v.source.id}>
              <small>{v.from.path}</small>
              <strong>→ {v.to.path}</strong>
              {v.conflict && <p role="alert">{v.conflict}</p>}
            </div>
          ))}
          {rows.footer}
          {rows.ready && !rows.items.length && <p>没有需要整理的文件</p>}
          {rows.ready &&
            !rows.more &&
            rows.items.length > 0 &&
            !rows.items.some((v) => v.conflict) && (
              <WorkForm
                label="确认改名并刮削"
                busy={busy}
                save={(d) =>
                  run(async () => {
                    await submit("/cinema/plans/" + plan.planId + "/apply", {
                      rev: plan.rev,
                      scrape: true,
                      writeback: d.has("write"),
                    });
                    refresh("center", "files", "libraries");
                    close();
                  })
                }
              >
                <label className="check">
                  <input type="checkbox" name="write" />
                  本次同时写回元数据
                </label>
              </WorkForm>
            )}
          <button className="btn" onClick={() => set(undefined)}>
            返回策略
          </button>
        </div>
      )}
      {status}
    </Modal>
  );
}
type Candidate = {provider:string; externalId:string; title:string; year?:number; score:number};

function ManualMatch({site,item,file,close}:{site:string;item:Item;file:string;close:()=>void}) {
  const [request, setRequest] = useState("");
  const choices = usePages<Candidate>(request);
  const work = useWork();
  return <details className="manual-match">
    <summary>手动匹配影片</summary>
    <form onSubmit={event => {
      event.preventDefault();
      const data = new FormData(event.currentTarget);
      const q = field(data,"q").trim(), externalId = field(data,"externalId").trim();
      if (!q && !externalId) return;
      setRequest(url("/cinema/candidates", {siteId:site,q,year:field(data,"year") || undefined,
        externalId:externalId || undefined, provider:field(data,"provider")}));
    }}>
      <label>在线来源<select name="provider">
        <option value="tmdb">TMDB</option><option value="bangumi">Bangumi</option>
        <option value="douban">豆瓣</option><option value="imdb">IMDb</option>
      </select></label>
      <label>匹配片名<input name="q" defaultValue={item.name} maxLength={512}/></label>
      <label>上映年份<input type="number" name="year" min={1800} max={2200} defaultValue={item.year}/></label>
      <label>外部 ID<input name="externalId"/></label>
      <small>只向选定来源提交上面的查询条件。TMDB 需要先配置密钥。</small>
      <button className="btn" type="submit">联网查找候选</button>
    </form>
    {choices.items.map(match => <button key={match.provider + match.externalId} type="button"
      className="action" disabled={!file || work.busy} onClick={() => {
        if (!confirm("应用所选候选资料并更新未锁定的影片信息？")) return;
        void work.run(async () => {
          await submit("/cinema/scrape",{fileIds:[file],providers:[match.provider],match,overwrite:true});
          refresh("center");
          close();
        });
      }}>{match.title} {match.year || ""} · {match.provider} {match.externalId}</button>)}
    {choices.ready && !choices.items.length && <p>无匹配结果</p>}
    {choices.footer}
    {work.status}
  </details>;
}

export function FilmDetails({
  item,
  open,
  close,
  personal,
  site,
}: {
  item: Item;
  open: Open;
  close: () => void;
  personal: boolean;
  site: string;
}) {
  const path = "/cinema/titles/" + item.id;
  const episodes = usePages<Episode>(path + "/episodes");
  const [id, pick] = useState(item.fileIds?.[0] ?? "");
  const [edit, editing] = useState(false);
  const info = useResource<Entry>(id ? "/files/" + id : "");
  const watched = useResource<{ watched: boolean; rev: string }>(
    id ? "/cinema/watched/" + id : "",
  );
  const { run, busy, status } = useWork();
  const seen = watched.data;
  const list = episodes.items.length
    ? episodes.items.map((v) => ({
        id: v.fileId,
        short: `S${v.season}E${v.number}`,
        label: `第 ${v.season} 季 · 第 ${v.number} 集  ${v.title}`,
        watched: v.watched,
      }))
    : item.fileIds?.map((fileId, i) => ({
        id: fileId,
        short: `P${i + 1}`,
        label: "视频 " + (i + 1),
        watched: false,
      }));
  const poster = item.posterId || item.coverId;
  return (
    <Modal label={item.name || "影片详情"} className="wide film-modal" close={close}>
      <div className="work-stack">
        <div className="film-detail-hero">
          <div className="film-detail-poster">
            {poster ? (
              <LibraryThumb
                file={{ id: poster, kind: "photo", name: item.name || "海报" }}
                edge={512}
              />
            ) : (
              <span className="cinema-cover-placeholder" aria-hidden="true">
                <Film size={36} strokeWidth={1.5} />
              </span>
            )}
          </div>
          <div className="film-detail-body">
            <div className="film-detail-tags">
              {item.year && <span className="status-pill">{item.year}</span>}
              {(item.genres ?? []).map((g) => (
                <span className="status-pill" key={g}>
                  {g}
                </span>
              ))}
              {seen?.watched && (
                <span className="status-pill ok">
                  <Check size={12} aria-hidden="true" />
                  已看
                </span>
              )}
            </div>
            {item.summary && <p className="film-detail-summary">{item.summary}</p>}
            {info.data?.name && (
              <small className="film-detail-file truncate">{info.data.name}</small>
            )}
            <div className="work-actions">
              <button
                className="btn primary"
                disabled={!info.data}
                onClick={() => {
                  close();
                  open([info.data!], 0);
                }}
              >
                <Play size={15} fill="currentColor" aria-hidden="true" />
                立即播放
              </button>
              {seen && (
                <button
                  className="btn"
                  disabled={busy}
                  onClick={() =>
                    run(async () => {
                      await write(
                        "/cinema/watched/" + id,
                        { watched: !seen.watched },
                        "PUT",
                        seen.rev,
                      );
                      await watched.refetch();
                      refresh("center");
                    })
                  }
                >
                  {seen.watched ? "取消已看" : "标记已看"}
                </button>
              )}
              <button className="btn" onClick={() => editing(!edit)}>
                编辑资料
              </button>
              <button
                className="btn"
                disabled={busy || !id}
                onClick={() =>
                  run(async () => {
                    await submit("/cinema/writeback", {
                      fileIds: [id],
                      kinds: ["nfo", "poster"],
                      overwrite: false,
                    });
                    refresh("center", "files");
                  }, "已补齐同目录 NFO 与海报")
                }
              >
                补齐 NFO 与海报
              </button>
              <button
                className="btn"
                disabled={busy}
                onClick={() =>
                  run(async () => {
                    const providers = personal
                      ? []
                      : (await get<Policy>("/cinema/settings?siteId=" + site))
                          .providers;
                    await submit("/cinema/scrape", {
                      fileIds: [id],
                      providers,
                      overwrite: false,
                    });
                    refresh("center");
                    close();
                  })
                }
              >
                {personal ? "重读本地资料" : "按策略重新刮削"}
              </button>
            </div>
          </div>
        </div>

        {!!list && list.length > 1 && (
          <div className="film-episodes-box">
            <div className="film-episodes-head">
              <strong>剧集与分片（{list.length}）</strong>
              <select
                aria-label="选集"
                value={id}
                onChange={(e) => pick(e.target.value)}
              >
                {list.map((v) => (
                  <option key={v.id} value={v.id}>
                    {v.label}
                  </option>
                ))}
              </select>
            </div>
            <div className="film-episodes-grid">
              {list.map((v) => (
                <button
                  key={v.id}
                  type="button"
                  className={`film-ep-chip ${v.id === id ? "active" : ""} ${v.watched ? "seen" : ""}`}
                  title={v.label}
                  onClick={() => pick(v.id)}
                >
                  <span>{v.short}</span>
                  {v.watched && <Check size={12} aria-hidden="true" />}
                </button>
              ))}
            </div>
          </div>
        )}
        {episodes.footer}
        {!personal && <ManualMatch site={site} item={item} file={id} close={close}/>}

        {edit && (
          <WorkForm
            label="保存并锁定修改"
            busy={busy}
            save={(d) =>
              run(async () => {
                const name = field(d, "name"),
                  summary = field(d, "summary"),
                  year = Number(field(d, "year"));
                const patch = {
                  name: name !== item.name ? name : undefined,
                  summary:
                    summary !== (item.summary || "") ? summary : undefined,
                  year: year && year !== item.year ? year : undefined,
                };
                if (!Object.values(patch).some((v) => v !== undefined))
                  throw Error("还没有修改");
                await write(path, patch, "PATCH", item.rev);
                refresh("center");
                close();
              })
            }
          >
            <label>
              片名
              <input name="name" defaultValue={item.name} required />
            </label>
            <label>
              年份
              <input
                type="number"
                min={1800}
                max={2200}
                name="year"
                defaultValue={item.year}
              />
            </label>
            <label>
              简介
              <textarea name="summary" defaultValue={item.summary} />
            </label>
          </WorkForm>
        )}
        {status}
      </div>
    </Modal>
  );
}
