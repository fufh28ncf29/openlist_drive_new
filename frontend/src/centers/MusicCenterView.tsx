import { useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import { Virtuoso } from "react-virtuoso";
import {
  Disc3,
  ListMusic,
  ListPlus,
  Mic2,
  Folder,
  Play,
  UserRound,
} from "lucide-react";
import { MusicStage, TrackArt, type Player } from "../Music";
import { usePages } from "../workspace";
import { url } from "../api";
import { Modal } from "../ui";
import { IconButton } from "../ui";
import {
  MediaTabs,
  MediaTabPanel,
} from "../components/DesignPrimitives";
import type { Item } from "../Center";

type MusicTab = "songs" | "immersive" | "albums" | "artists" | "folders";


export function MusicCenterView({
  items, libraryId, query,
  player,
  onPlayTrack,
  onAddToPlaylist,
  more,
  next,
}: {
  items: Item[];
  libraryId: string;
  query: string;
  player: Player;
  onPlayTrack: (v: Item) => void;
  onAddToPlaylist: (trackId: string) => void;
  more: boolean;
  next: () => void;
}) {
  const [tab, setTab] = useState<MusicTab>("songs");
  const listRef = useRef<HTMLDivElement>(null);
  const [scrollEl, setScrollEl] = useState<HTMLElement | null>(null);
  useLayoutEffect(() => {
    setScrollEl(listRef.current?.closest<HTMLElement>(".scroll") ?? null);
  }, []);

  const currentTrackId = player.visible ? player.currentEntry?.trackId : undefined;
  const activeItem = useMemo(
    () => currentTrackId ? items.find((v) => v.id === currentTrackId || v.fileId === currentTrackId) : undefined,
    [items, currentTrackId],
  );

  const [picked, selectGroup] = useState<{id:string;name:string}>();
  const by = tab === "artists" || tab === "albums" || tab === "folders" ? tab : undefined;
  const params = {libraryId, group:by, q:query || undefined};
  const groups = usePages<{id:string;name:string;cover:Item;count:number}>(by ? url("/music/tracks", params) : "");
  const groupPath = by && picked ? url("/music/tracks", {...params, groupKey: picked.id}) : "";
  const songs = usePages<Item>(groupPath);
  function playGroup(index: number) {
    player.play(songs.items.slice(index).map(song => song.id),
      songs.cursor ? { path: groupPath + "&limit=100", cursor: songs.cursor } : undefined);
    selectGroup(undefined);
  }
  useEffect(() => { player.remember(items); }, [items]);
  useEffect(() => { if (songs.items.length) player.remember(songs.items); }, [songs.items.length, picked]);
  const fallback = by === "artists" ? "未知歌手" : by === "albums" ? "未知专辑" : "根目录";
  const [last, setLast] = useState(-1);
  const requested = useRef(-1);
  useEffect(() => {
    if (
      tab === "songs" &&
      more &&
      last >= 0 &&
      last >= items.length - 6 &&
      requested.current !== items.length
    ) {
      requested.current = items.length;
      next();
    }
  }, [tab, last, more, next, items.length]);

  return (
    <div ref={listRef} className="music-center-wrap">
      <MediaTabs
        ariaLabel="音乐视图切换"
        value={tab}
        onChange={setTab}
        options={[
          { value: "songs", label: "全部歌曲", icon: ListMusic },
          { value: "immersive", label: "沉浸歌词", icon: Mic2 },
          { value: "albums", label: "专辑", icon: Disc3 },
          { value: "artists", label: "歌手", icon: UserRound },
          { value: "folders", label: "按文件夹", icon: Folder },
        ]}
        trailing={
          tab === "songs" && currentTrackId ? (
            <button
              type="button"
              className="music-now-pill"
              onClick={() => player.view("immersive")}
            >
              <span className={`eq-bars ${player.playing ? "active" : ""}`} aria-hidden="true">
                <i />
                <i />
                <i />
              </span>
              <span className="truncate">
                正在播放：{activeItem?.name || activeItem?.title || "查看沉浸歌词"}
              </span>
            </button>
          ) : undefined
        }
      >
        <MediaTabPanel value="immersive" className="media-tab-panel">
          <MusicStage player={player} item={activeItem} first={items[0]} onStart={() => onPlayTrack(items[0])} />
        </MediaTabPanel>

        {by && <MediaTabPanel value={by} className="media-tab-panel">
          <div className={by === "albums" ? "music-group-grid" : by === "artists" ? "music-artist-grid" : "work-stack"}>
            {groups.items.map(group => {
              const song = group.cover;
              return <button key={group.id} type="button" onClick={() => selectGroup(group)}
                className={by === "folders" ? "action indexed-row" : by === "artists" ? "music-artist-card" : "music-album-card"}>
                {by === "folders" ? <Folder size={20}/> : <span className={by === "artists" ? "music-artist-avatar" : "music-album-art"}>
                  <TrackArt id={song.id} cover={song.coverId} rev={song.fileRev} edge={256}/>
                </span>}
                <strong className="truncate block">{group.name || fallback}</strong>
                <small>{group.count} 首</small>
              </button>;
            })}
          </div>
          {groups.footer}
          {picked && <Modal label={picked.name || fallback} close={() => selectGroup(undefined)}>
            <button className="btn primary" disabled={!songs.items.length} onClick={() => {
              playGroup(0);
            }}>播放全部</button>
            {songs.items.map((song,i) => <button key={song.id} className="action indexed-row"
              onClick={() => { if (song.id === currentTrackId) { selectGroup(undefined); player.view("immersive"); } else playGroup(i); }}>
              <TrackArt id={song.id} cover={song.coverId} rev={song.fileRev}/>
              <span className="truncate flex-1">{song.title || song.name}</span><Play size={16}/>
            </button>)}
            {songs.footer}
          </Modal>}
        </MediaTabPanel>}

        <MediaTabPanel value="songs" className="media-tab-panel">
        {scrollEl && <Virtuoso
          className="collection music virtual-list"
          customScrollParent={scrollEl}
          data={items}
          fixedItemHeight={66}
          increaseViewportBy={{top: 528, bottom: 660}}
          computeItemKey={(_, song) => song.id}
          rangeChanged={({endIndex}) => setLast(endIndex)}
          itemContent={(index, v) => {
            const cover = v.posterId || v.coverId;
            const name = v.title || v.name || "未命名";
            const isActive = !!currentTrackId && (currentTrackId === v.id || currentTrackId === v.fileId);
            return (
              <div
                key={v.id}
                className={`library-card music-row ${isActive ? "playing" : ""}`}
                style={{ height: 66 }}
              >
                <button
                  type="button"
                  className="music-row-main"
                  aria-current={isActive ? "true" : undefined}
                  onClick={() => isActive ? player.view("immersive") : onPlayTrack(v)}
                >
                  <span className="music-idx" aria-hidden="true">
                    {isActive ? (
                      <span className={`eq-bars ${player.playing ? "active" : ""}`}>
                        <i />
                        <i />
                        <i />
                      </span>
                    ) : (
                      index + 1
                    )}
                  </span>
                  <span className="cover music-cover">
                    <TrackArt id={v.id} cover={cover} rev={v.fileRev} />
                  </span>
                  <span className="music-row-text">
                    <strong className="block truncate">{name}</strong>
                    <small className="block truncate">
                      {[v.artist || "未知歌手", v.album || v.format?.toUpperCase()]
                        .filter(Boolean)
                        .join(" · ")}
                    </small>
                  </span>
                </button>
                <IconButton
                  label={"添加到歌单 " + name}
                  icon={ListPlus}
                  onClick={() => onAddToPlaylist(v.id)}
                />
              </div>
            );
          }}
        />}
        </MediaTabPanel>
      </MediaTabs>
    </div>
  );
}
