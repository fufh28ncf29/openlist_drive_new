import { useEffect, useState } from "react";
import { blob, url } from "./api";
import { Empty, Spinner, bytes } from "./ui";
import { useResource } from "./workspace";

export type SynoPhotoCap = {
  personalAvailable: boolean;
  sharedAvailable: boolean;
  sharedDisabledByServer: boolean;
  userDisplayName?: string;
};

export type SynoPhotoItem = {
  id: number;
  filename: string;
  type: string;
  fileSize: number;
  takenUnix: number;
  width?: number;
  height?: number;
  unitId: number;
  cacheKey?: string;
  space: "personal" | "shared";
  source: string;
};

type SynoAlbum = { id: number; name: string; itemCount: number; type: string; shared: boolean };
type SynoFacet = { id: number; name: string; itemCount: number; space: string };

function SynoThumb({
  serviceId,
  item,
}: {
  serviceId: string;
  item: SynoPhotoItem;
}) {
  const [src, setSrc] = useState("");
  useEffect(() => {
    const ac = new AbortController();
    let objUrl = "";
    const path = url(`/nas/services/${serviceId}/photos/thumbnail`, {
      space: item.space,
      unitId: item.unitId,
      cacheKey: item.cacheKey || `${item.unitId}_0`,
      size: "m",
    });
    void blob(path, ac.signal)
      .then((b) => {
        if (ac.signal.aborted) return;
        objUrl = URL.createObjectURL(b);
        setSrc(objUrl);
      })
      .catch(() => {});
    return () => {
      ac.abort();
      if (objUrl) URL.revokeObjectURL(objUrl);
    };
  }, [serviceId, item.space, item.unitId, item.cacheKey]);

  return src ? (
    <img src={src} alt={item.filename} loading="lazy" className="w-full h-36 object-cover rounded" />
  ) : (
    <div className="w-full h-36 rounded bg-black/10 flex items-center justify-center text-xs opacity-70">
      {item.filename}
    </div>
  );
}

export function SynologyPhotosPanel({
  serviceId,
  deviceName,
}: {
  serviceId: string;
  deviceName?: string;
}) {
  const base = `/nas/services/${serviceId}/photos`;
  const caps = useResource<SynoPhotoCap>(base + "/capabilities");
  const [space, setSpace] = useState<"personal" | "shared">("personal");
  const [tab, setTab] = useState<"all" | "albums" | "people" | "places" | "themes">("all");
  const [filter, setFilter] = useState<{ kind: string; id: number; label: string } | null>(null);
  const [q, setQ] = useState("");
  const [offset, setOffset] = useState(0);

  const itemsPath =
    tab === "all" || filter
      ? url(base + "/items", {
          space,
          offset,
          limit: 60,
          albumId: filter?.kind === "album" ? filter.id : undefined,
          personId: filter?.kind === "person" ? filter.id : undefined,
          placeId: filter?.kind === "place" ? filter.id : undefined,
          themeId: filter?.kind === "theme" ? filter.id : undefined,
          q: q.trim() || undefined,
        })
      : "";
  const items = useResource<SynoPhotoItem[]>(itemsPath);
  const albums = useResource<SynoAlbum[]>(tab === "albums" && !filter ? base + "/albums?limit=200" : "");
  const people = useResource<SynoFacet[]>(tab === "people" && !filter ? `${base}/people?space=${space}` : "");
  const places = useResource<SynoFacet[]>(tab === "places" && !filter ? `${base}/places?space=${space}` : "");
  const themes = useResource<SynoFacet[]>(tab === "themes" && !filter ? `${base}/themes?space=${space}` : "");

  return (
    <div className="work-stack">
      <div className="work-actions flex-wrap">
        <span className="pill">
          来源：群晖 Photos{deviceName ? ` · ${deviceName}` : ""}
          {caps.data?.userDisplayName ? `（${caps.data.userDisplayName}）` : ""}
        </span>
        <button
          className={space === "personal" ? "btn primary" : "btn"}
          onClick={() => {
            setSpace("personal");
            setFilter(null);
            setOffset(0);
          }}
        >
          个人空间
        </button>
        <button
          className={space === "shared" ? "btn primary" : "btn"}
          disabled={caps.data ? !caps.data.sharedAvailable : false}
          onClick={() => {
            setSpace("shared");
            setFilter(null);
            setOffset(0);
          }}
        >
          共享空间{caps.data?.sharedDisabledByServer ? "（NAS 未开启）" : ""}
        </button>
      </div>

      <div className="work-actions flex-wrap">
        {(
          [
            ["all", "全部时间线"],
            ["albums", "相册"],
            ["people", "人物"],
            ["places", "地点"],
            ["themes", "主题"],
          ] as const
        ).map(([k, label]) => (
          <button
            key={k}
            className={tab === k && !filter ? "btn primary" : "btn"}
            onClick={() => {
              setTab(k);
              setFilter(null);
              setOffset(0);
            }}
          >
            {label}
          </button>
        ))}
        <input
          aria-label="搜索群晖照片"
          placeholder="搜索群晖 Photos 关键词"
          value={q}
          onChange={(e) => {
            setQ(e.target.value);
            setTab("all");
            setFilter(null);
            setOffset(0);
          }}
        />
      </div>

      {filter && (
        <div className="work-row">
          <strong>当前筛选：{filter.label}</strong>
          <button className="btn" onClick={() => setFilter(null)}>
            返回分类
          </button>
        </div>
      )}

      {caps.error && <Empty error={caps.error} />}

      {!filter && tab === "albums" && (
        albums.error ? <Empty error={albums.error} /> : !albums.data ? <Spinner /> : (
          <div className="work-stack">
            {albums.data.map((a) => (
              <button
                key={a.id}
                className="work-block text-left"
                onClick={() => {
                  setFilter({ kind: "album", id: a.id, label: `相册 · ${a.name}` });
                  setOffset(0);
                }}
              >
                <strong>{a.name}{a.shared ? " · 共享" : ""}</strong>
                <small>{a.itemCount} 项 · {a.type}</small>
              </button>
            ))}
            {albums.data.length === 0 && <small>暂无相册</small>}
          </div>
        )
      )}

      {!filter && (tab === "people" || tab === "places" || tab === "themes") && (() => {
        const res = tab === "people" ? people : tab === "places" ? places : themes;
        const kind = tab === "people" ? "person" : tab === "places" ? "place" : "theme";
        const prefix = tab === "people" ? "人物" : tab === "places" ? "地点" : "主题";
        if (res.error) return <Empty error={res.error} />;
        if (!res.data) return <Spinner />;
        return (
          <div className="work-actions flex-wrap">
            {res.data.map((f) => (
              <button
                key={f.id}
                className="btn"
                onClick={() => {
                  setFilter({ kind, id: f.id, label: `${prefix} · ${f.name}` });
                  setOffset(0);
                }}
              >
                {f.name} ({f.itemCount})
              </button>
            ))}
            {res.data.length === 0 && <small>暂无{prefix}分类</small>}
          </div>
        );
      })()}

      {(tab === "all" || filter) && (
        items.error ? <Empty error={items.error} /> : !items.data ? <Spinner /> : (
          <>
            <div className="grid grid-cols-2 sm:grid-cols-3 md:grid-cols-4 gap-2">
              {items.data.map((it) => (
                <div className="work-block p-2" key={`${it.space}-${it.id}`}>
                  <SynoThumb serviceId={serviceId} item={it} />
                  <small className="truncate block mt-1">{it.filename}</small>
                  <small className="opacity-70">
                    {it.space === "shared" ? "共享" : "个人"} · {it.type} · {bytes(String(it.fileSize))}
                  </small>
                </div>
              ))}
            </div>
            {items.data.length === 0 && <small>当前条件暂无群晖照片。</small>}
            <div className="work-actions">
              <button
                className="btn"
                disabled={offset === 0}
                onClick={() => setOffset(Math.max(0, offset - 60))}
              >
                上一页
              </button>
              <button
                className="btn"
                disabled={items.data.length < 60}
                onClick={() => setOffset(offset + 60)}
              >
                下一页
              </button>
            </div>
          </>
        )
      )}
    </div>
  );
}
