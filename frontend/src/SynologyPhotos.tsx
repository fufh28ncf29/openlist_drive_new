import { useEffect, useState } from "react";
import {
  ArrowLeft,
  FolderHeart,
  Image as ImageIcon,
  MapPin,
  Search,
  Sparkles,
  Users,
} from "lucide-react";
import { blob, url } from "./api";
import { Empty, Spinner, bytes } from "./ui";
import { useResource } from "./workspace";
import { SegmentedControl } from "./components/DesignPrimitives";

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

type SynoAlbum = {
  id: number;
  name: string;
  itemCount: number;
  type: string;
  shared: boolean;
};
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
    <img
      src={src}
      alt={item.filename}
      loading="lazy"
      decoding="async"
      className="syno-thumb-img thumb-fade"
    />
  ) : (
    <div className="syno-thumb-placeholder thumb-shimmer" aria-hidden="true">
      <ImageIcon size={24} strokeWidth={1.5} />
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
  const [tab, setTab] = useState<
    "all" | "albums" | "people" | "places" | "themes"
  >("all");
  const [filter, setFilter] = useState<{
    kind: string;
    id: number;
    label: string;
  } | null>(null);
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
  const albums = useResource<SynoAlbum[]>(
    tab === "albums" && !filter ? base + "/albums?limit=200" : "",
  );
  const people = useResource<SynoFacet[]>(
    tab === "people" && !filter ? `${base}/people?space=${space}` : "",
  );
  const places = useResource<SynoFacet[]>(
    tab === "places" && !filter ? `${base}/places?space=${space}` : "",
  );
  const themes = useResource<SynoFacet[]>(
    tab === "themes" && !filter ? `${base}/themes?space=${space}` : "",
  );

  return (
    <div className="syno-photos-wrap">
      <div className="syno-bar">
        <span className="status-pill">
          来源：群晖 Photos{deviceName ? ` · ${deviceName}` : ""}
          {caps.data?.userDisplayName ? `（${caps.data.userDisplayName}）` : ""}
        </span>
        <SegmentedControl
          size="sm"
          ariaLabel="群晖照片空间"
          value={space}
          onChange={(v) => {
            setSpace(v);
            setFilter(null);
            setOffset(0);
          }}
          options={[
            { value: "personal", label: "个人空间" },
            {
              value: "shared",
              label: caps.data?.sharedDisabledByServer
                ? "共享空间（NAS 未开启）"
                : "共享空间",
              disabled: caps.data ? !caps.data.sharedAvailable : false,
            },
          ]}
        />
      </div>

      <div className="syno-bar">
        <SegmentedControl
          size="sm"
          ariaLabel="群晖照片分类"
          value={tab}
          onChange={(k) => {
            setTab(k);
            setFilter(null);
            setOffset(0);
          }}
          options={[
            { value: "all", label: "全部时间线", icon: ImageIcon },
            { value: "albums", label: "相册", icon: FolderHeart },
            { value: "people", label: "人物", icon: Users },
            { value: "places", label: "地点", icon: MapPin },
            { value: "themes", label: "主题", icon: Sparkles },
          ]}
        />
        <div className="syno-search">
          <Search size={15} aria-hidden="true" />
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
      </div>

      {filter && (
        <div className="syno-filter-banner">
          <strong>当前筛选：{filter.label}</strong>
          <button className="btn" onClick={() => setFilter(null)}>
            <ArrowLeft size={15} aria-hidden="true" />
            返回分类
          </button>
        </div>
      )}

      {caps.error && <Empty error={caps.error} />}

      {!filter &&
        tab === "albums" &&
        (albums.error ? (
          <Empty error={albums.error} />
        ) : !albums.data ? (
          <div className="empty">
            <Spinner />
          </div>
        ) : (
          <div className="syno-album-grid">
            {albums.data.map((a) => (
              <button
                key={a.id}
                type="button"
                className="syno-album-card"
                onClick={() => {
                  setFilter({
                    kind: "album",
                    id: a.id,
                    label: `相册 · ${a.name}`,
                  });
                  setOffset(0);
                }}
              >
                <span className="syno-album-ico" aria-hidden="true">
                  <FolderHeart size={22} />
                </span>
                <strong className="truncate block">
                  {a.name}
                  {a.shared ? " · 共享" : ""}
                </strong>
                <small>
                  {a.itemCount} 项 · {a.type}
                </small>
              </button>
            ))}
            {albums.data.length === 0 && <Empty>暂无相册</Empty>}
          </div>
        ))}

      {!filter &&
        (tab === "people" || tab === "places" || tab === "themes") &&
        (() => {
          const res =
            tab === "people" ? people : tab === "places" ? places : themes;
          const kind =
            tab === "people"
              ? "person"
              : tab === "places"
                ? "place"
                : "theme";
          const prefix =
            tab === "people" ? "人物" : tab === "places" ? "地点" : "主题";
          if (res.error) return <Empty error={res.error} />;
          if (!res.data)
            return (
              <div className="empty">
                <Spinner />
              </div>
            );
          return (
            <div className="syno-facet-grid">
              {res.data.map((f) => (
                <button
                  key={f.id}
                  type="button"
                  className="syno-facet-chip"
                  onClick={() => {
                    setFilter({
                      kind,
                      id: f.id,
                      label: `${prefix} · ${f.name}`,
                    });
                    setOffset(0);
                  }}
                >
                  <strong>{f.name}</strong>
                  <small>{f.itemCount}</small>
                </button>
              ))}
              {res.data.length === 0 && <Empty>暂无{prefix}分类</Empty>}
            </div>
          );
        })()}

      {(tab === "all" || filter) &&
        (items.error ? (
          <Empty error={items.error} />
        ) : !items.data ? (
          <div className="empty">
            <Spinner />
          </div>
        ) : (
          <>
            <div className="syno-photo-grid">
              {items.data.map((it) => (
                <div className="syno-photo-tile" key={`${it.space}-${it.id}`}>
                  <div className="syno-photo-media">
                    <SynoThumb serviceId={serviceId} item={it} />
                    {it.type === "video" && (
                      <span className="syno-type-badge">视频</span>
                    )}
                  </div>
                  <div className="syno-photo-caption">
                    <strong className="truncate block">{it.filename}</strong>
                    <small className="truncate block">
                      {it.space === "shared" ? "共享" : "个人"} · {it.type} ·{" "}
                      {bytes(String(it.fileSize))}
                    </small>
                  </div>
                </div>
              ))}
            </div>
            {items.data.length === 0 && <Empty>当前条件暂无群晖照片。</Empty>}
            {items.data.length > 0 && (
              <div className="syno-pager">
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
            )}
          </>
        ))}
    </div>
  );
}
