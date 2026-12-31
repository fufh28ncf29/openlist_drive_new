import { useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import { useVirtualizer } from "@tanstack/react-virtual";
import {
  Disc3,
  ListMusic,
  ListPlus,
  Mic2,
  Folder,
  Music2,
  Pause,
  Play,
  Repeat,
  Repeat1,
  Shuffle,
  SkipBack,
  SkipForward,
  UserRound,
} from "lucide-react";
import { LibraryThumb } from "../Media";
import { LyricsPanel, TrackArt, TrackName, type Player } from "../Music";
import { IconButton } from "../ui";
import {
  MediaSlider,
  MediaTabs,
  MediaTabPanel,
  formatClock,
  scrollOffsetIn,
} from "../components/DesignPrimitives";
import type { Item } from "../Center";

type MusicTab = "songs" | "immersive" | "albums" | "artists" | "folders";

/**
 * Apple Music / BetterLyrics inspired Music Center with:
 * - WAI-ARIA Radix Tabs view switching: All Songs (default) / Immersive Split Lyrics Stage / Albums / Artists
 * - @tanstack/react-virtual 60fps virtualized track list (.collection.music)
 * - Live animated equalizer indicator for the active playing track
 * - Shared audio element with global QueueBar (single audio source, zero overlap)
 */
export function MusicCenterView({
  items,
  player,
  onPlayTrack,
  onAddToPlaylist,
  more,
  next,
}: {
  items: Item[];
  player: Player;
  onPlayTrack: (v: Item) => void;
  onAddToPlaylist: (trackId: string) => void;
  more: boolean;
  next: () => void;
}) {
  const [tab, setTab] = useState<MusicTab>("songs");
  const listRef = useRef<HTMLDivElement>(null);
  const [scrollEl, setScrollEl] = useState<HTMLElement | null>(null);
  const [scrollMargin, setScrollMargin] = useState(0);

  useLayoutEffect(() => {
    const el = listRef.current;
    const s = (el?.closest(".scroll") as HTMLElement | null) ?? null;
    setScrollEl(s);
    setScrollMargin(scrollOffsetIn(el, s));
  }, [tab, player.currentEntry?.trackId]);

  const currentTrackId = player.currentEntry?.trackId;
  const activeItem = useMemo(
    () => items.find((v) => v.id === currentTrackId || v.fileId === currentTrackId),
    [items, currentTrackId],
  );

  // Zero-cost client grouping by Artist and Folder/Album for browse tabs
  const artists = useMemo(() => {
    const map = new Map<string, Item[]>();
    for (const it of items) {
      const key = (it.artist || "未知歌手").trim() || "未知歌手";
      const arr = map.get(key) ?? [];
      arr.push(it);
      map.set(key, arr);
    }
    return Array.from(map.entries())
      .map(([name, tracks]) => ({ name, tracks, cover: tracks.find((t) => t.coverId || t.posterId) }))
      .sort((a, b) => b.tracks.length - a.tracks.length);
  }, [items]);

  const albums = useMemo(() => {
    const map = new Map<string, Item[]>();
    for (const it of items) {
      const key = (it.album || it.folder?.split("/").pop() || "未知专辑").trim() || "精选曲集";
      const arr = map.get(key) ?? [];
      arr.push(it);
      map.set(key, arr);
    }
    return Array.from(map.entries())
      .map(([name, tracks]) => ({
        name,
        artist: tracks[0]?.artist || "多位歌手",
        tracks,
        cover: tracks.find((t) => t.coverId || t.posterId),
      }))
      .sort((a, b) => b.tracks.length - a.tracks.length);
  }, [items]);

  const folders = useMemo(() => {
    const groups = new Map<string, Item[]>();
    for (const song of items) {
      const dir = song.folder || "/";
      const group = groups.get(dir) ?? [];
      group.push(song);
      groups.set(dir, group);
    }
    return Array.from(groups.entries());
  }, [items]);

  const virtual = useVirtualizer({
    count: tab === "songs" ? items.length : 0,
    getScrollElement: () => scrollEl,
    estimateSize: () => 66,
    scrollMargin,
    overscan: 8,
  });

  useLayoutEffect(() => {
    if (tab === "songs" && scrollEl) virtual.measure();
  }, [tab, scrollEl, scrollMargin, virtual, items.length]);

  const visible = virtual.getVirtualItems();
  const last = visible.at(-1)?.index ?? -1;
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

  const q = player.queue;
  const repeatMode = q?.repeat ?? "off";
  const heroCover = activeItem?.coverId || activeItem?.posterId;

  return (
    <div className="music-center-wrap">
      <MediaTabs
        ariaLabel="音乐视图切换"
        value={tab}
        onChange={setTab}
        options={[
          { value: "songs", label: "全部歌曲", icon: ListMusic, count: items.length },
          { value: "immersive", label: "沉浸歌词", icon: Mic2 },
          { value: "albums", label: "专辑", icon: Disc3, count: albums.length },
          { value: "artists", label: "歌手", icon: UserRound, count: artists.length },
          { value: "folders", label: "按文件夹", icon: Folder, count: folders.length },
        ]}
        trailing={
          tab === "songs" && currentTrackId ? (
            <button
              type="button"
              className="music-now-pill"
              onClick={() => setTab("immersive")}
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
        <section className="music-stage" aria-label="沉浸播放与歌词">
          {heroCover && (
            <div className="music-stage-ambient" aria-hidden="true">
              <LibraryThumb
                file={{ id: heroCover, kind: "photo", name: activeItem?.name || "封面" }}
                edge={400}
              />
            </div>
          )}
          <div className="music-stage-grid">
            <div className="music-stage-left">
              <div className={`music-stage-art ${player.playing ? "playing" : ""}`}>
                {currentTrackId ? (
                  <TrackArt id={currentTrackId} cover={heroCover} rev={activeItem?.fileRev} large />
                ) : (
                  <div className="music-stage-art-fallback" aria-hidden="true">
                    <Music2 size={64} strokeWidth={1.45} />
                  </div>
                )}
              </div>
              <div className="music-stage-meta">
                <h2>
                  {activeItem?.name || activeItem?.title || (currentTrackId ? <TrackName id={currentTrackId} /> : "从「全部歌曲」点选一首开始播放")}
                </h2>
                <p>
                  {activeItem?.artist ||
                    (currentTrackId
                      ? "支持本地 LRC · 内嵌歌词 · LRCLIB / 网易云 / QQ 双语"
                      : "选择曲目即可开启双语滚屏歌词舞台")}
                </p>
              </div>
              <div className="music-stage-progress">
                <MediaSlider
                  label="沉浸播放进度"
                  value={player.timeMs / 1000}
                  min={0}
                  max={player.durationMs > 0 ? player.durationMs / 1000 : 1}
                  step={0.5}
                  disabled={!currentTrackId || !player.durationMs}
                  onChange={(sec) => player.seek(sec * 1000)}
                />
                <div className="music-stage-times">
                  <span>{formatClock(player.timeMs / 1000)}</span>
                  <span>{formatClock(player.durationMs / 1000)}</span>
                </div>
              </div>
              <div className="music-stage-controls">
                <IconButton
                  icon={Shuffle}
                  label="随机播放"
                  className={q?.shuffle ? "stage-btn active" : "stage-btn"}
                  disabled={!currentTrackId}
                  onClick={() => q && player.send("mode", { shuffle: !q.shuffle })}
                />
                <IconButton
                  icon={SkipBack}
                  label="上一首曲目"
                  className="stage-btn"
                  disabled={!currentTrackId}
                  onClick={() => player.send("previous")}
                />
                <button
                  type="button"
                  className="stage-play-btn"
                  aria-label={player.playing ? "暂停播放" : "开始播放"}
                  onClick={() => {
                    if (currentTrackId) player.togglePlay();
                    else if (items.length) onPlayTrack(items[0]);
                  }}
                >
                  {player.playing ? (
                    <Pause size={24} fill="currentColor" aria-hidden="true" />
                  ) : (
                    <Play size={24} fill="currentColor" aria-hidden="true" />
                  )}
                </button>
                <IconButton
                  icon={SkipForward}
                  label="下一首曲目"
                  className="stage-btn"
                  disabled={!currentTrackId}
                  onClick={() => player.send("next")}
                />
                <IconButton
                  icon={repeatMode === "one" ? Repeat1 : Repeat}
                  label="切换循环模式"
                  className={repeatMode !== "off" ? "stage-btn active" : "stage-btn"}
                  disabled={!currentTrackId}
                  onClick={() =>
                    q &&
                    player.send("mode", {
                      repeat: { off: "all", all: "one", one: "off" }[q.repeat],
                    })
                  }
                />
              </div>
            </div>

            <div className="music-stage-right">
              {currentTrackId ? (
                <LyricsPanel
                  immersive
                  id={currentTrackId}
                  timeMs={player.timeMs}
                  seek={(ms) => player.seek(ms)}
                />
              ) : (
                <div className="music-stage-empty">
                  <Mic2 size={36} strokeWidth={1.5} aria-hidden="true" />
                  <p>点击左侧播放按钮或从「全部歌曲」点选曲目</p>
                  {items.length > 0 && (
                    <button
                      type="button"
                      className="btn primary"
                      onClick={() => onPlayTrack(items[0])}
                    >
                      <Play size={15} fill="currentColor" aria-hidden="true" />
                      播放第一首
                    </button>
                  )}
                </div>
              )}
            </div>
          </div>
        </section>
        </MediaTabPanel>

        <MediaTabPanel value="folders" className="media-tab-panel">
          {folders.map(([path, songs]) => <details key={path} className="track-folder">
            <summary><Folder size={18} />{path} · {songs.length} 首</summary>
            <button className="btn" onClick={() => player.play(songs.map(t => t.id))}>播放此目录已加载歌曲</button>
            {songs.map(song => <button key={song.id} className="action" onClick={() => player.play([song.id])}>
              <Play size={15} />{song.title || song.name}
            </button>)}
          </details>)}
        </MediaTabPanel>
        <MediaTabPanel value="albums" className="media-tab-panel">
        <div className="music-group-grid">
          {albums.map((alb) => {
            const cover = alb.cover?.coverId || alb.cover?.posterId;
            return (
              <button
                key={alb.name}
                type="button"
                className="music-album-card"
                onClick={() => player.play(alb.tracks.map((t) => t.id))}
              >
                <span className="music-album-art">
                  {cover ? (
                    <LibraryThumb file={{ id: cover, kind: "photo", name: alb.name }} edge={320} />
                  ) : (
                    <TrackArt id={alb.tracks[0].id} rev={alb.tracks[0].fileRev} />
                  )}
                  <span className="cinema-hover-play" aria-hidden="true">
                    <Play size={16} fill="currentColor" />
                  </span>
                </span>
                <strong className="truncate block">{alb.name}</strong>
                <small className="truncate block">
                  {alb.artist} · {alb.tracks.length} 首
                </small>
              </button>
            );
          })}
        </div>
        </MediaTabPanel>

        <MediaTabPanel value="artists" className="media-tab-panel">
        <div className="music-artist-grid">
          {artists.map((art) => {
            const cover = art.cover?.coverId || art.cover?.posterId;
            return (
              <button
                key={art.name}
                type="button"
                className="music-artist-card"
                onClick={() => player.play(art.tracks.map((t) => t.id))}
              >
                <span className="music-artist-avatar">
                  {cover ? (
                    <LibraryThumb file={{ id: cover, kind: "photo", name: art.name }} edge={256} />
                  ) : (
                    <TrackArt id={art.tracks[0].id} rev={art.tracks[0].fileRev} />
                  )}
                </span>
                <strong className="truncate block">{art.name}</strong>
                <small>{art.tracks.length} 首曲目</small>
              </button>
            );
          })}
        </div>
        </MediaTabPanel>

        <MediaTabPanel value="songs" className="media-tab-panel">
        {/* Virtualized Song List (.collection.music & .library-card > .icon preserved) */}
        <div
          ref={listRef}
          className="collection music virtual-list"
          style={{ height: virtual.getTotalSize(), position: "relative" }}
        >
          {visible.map((slot) => {
            const v = items[slot.index];
            const cover = v.posterId || v.coverId;
            const name = v.name || v.title || "未命名";
            const isActive = currentTrackId === v.id || currentTrackId === v.fileId;
            return (
              <div
                key={v.id}
                className={`library-card music-row ${isActive ? "playing" : ""}`}
                style={{
                  position: "absolute",
                  top: slot.start - virtual.options.scrollMargin,
                  left: 0,
                  width: "100%",
                  height: slot.size,
                }}
              >
                <button
                  type="button"
                  className="music-row-main"
                  onClick={() => onPlayTrack(v)}
                >
                  <span className="music-idx" aria-hidden="true">
                    {isActive ? (
                      <span className={`eq-bars ${player.playing ? "active" : ""}`}>
                        <i />
                        <i />
                        <i />
                      </span>
                    ) : (
                      slot.index + 1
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
          })}
        </div>
        </MediaTabPanel>
      </MediaTabs>
    </div>
  );
}
