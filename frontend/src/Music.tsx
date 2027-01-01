import { Virtuoso, type VirtuosoHandle } from "react-virtuoso";
import { useEffect, useRef, useState } from "react";
import {
  ChevronDown,
  Music2,
  ListMusic,
  SkipBack,
  SkipForward,
  X,
  Mic2,
  Trash2,
  Play,
  Pause,
  Repeat,
  Repeat1,
  Shuffle,
} from "lucide-react";
import { get, write, type Entry, type Page, message, mediaURL } from "./api";
import type { Item } from "./Center";
import { Layer, Modal, IconButton, usePreference } from "./ui";
import { LibraryThumb } from "./Media";
import { usePages, useResource, useWork, field, WorkForm } from "./workspace";
import { MediaSlider, formatClock } from "./components/DesignPrimitives";

export type Queue = {
  rev: string;
  entries: { id: string; trackId: string }[];
  currentId?: string;
  sessionId?: string;
  repeat: "off" | "one" | "all";
  shuffle: boolean;
};
type Continuation = { path: string; cursor: string };
type List = { id: string; rev: string; name: string; trackIds: string[] };
export type Lyrics = {
  rev: string;
  source: string;
  offsetMs: number;
  lines: { text: string; translation?: string; startMs: number | null }[];
};
type Props = { close: () => void };

export function usePlayer(notify: (v: string) => void, stopDirect: () => void) {
  const [queue, set] = useState<Queue>(),
    [visible, show] = useState(false),
    [panel, view] = useState(""),
    [playing, setPlaying] = useState(false),
    [timeMs, setTimeMs] = useState(0),
    [durationMs, setDurationMs] = useState(0);
  const audioRef = useRef<HTMLAudioElement>(null);
  const covers = useRef(new Map<string, Item>());
  function remember(songs: Item[]) {
    for (const song of songs) {
      if (covers.current.size >= 2048 && !covers.current.has(song.id)) {
        covers.current.delete(covers.current.keys().next().value!);
      }
      covers.current.set(song.id, song);
    }
  }
  function artwork(id: string) { return covers.current.get(id); }
  const chain = useRef(Promise.resolve()),
    epoch = useRef(0),
    seq = useRef(0);

  const continuation = useRef<(Continuation & { tail: string }) | undefined>(undefined);
  const [loadingNext, setLoadingNext] = useState(false);
  const [pageError, setPageError] = useState("");
  const [retry, setRetry] = useState(0);
  const pending = useRef(false);
  function forgetPages() {
    continuation.current = undefined;
    setPageError("");
  }
  function stop() {
    forgetPages();
    epoch.current++;
    show(false);
    view("");
    setPlaying(false);
    setTimeMs(0);
    setDurationMs(0);
  }
  function send(action: string, data: object = {}, start = false, pages?: Continuation) {
    if (["replace", "append", "clear", "appendFolder"].includes(action)) forgetPages();
    const ticket = epoch.current;
    chain.current = chain.current
      .then(async () => {
        if (ticket !== epoch.current) return;
        const q = await get<Queue>("/music/queue");
        const next =
          action === "event"
            ? await write<Queue>("/music/queue/events", data)
            : action === "open"
              ? q
              : await write<Queue>("/music/queue/actions", {
                  action,
                  rev: q.rev,
                  ...data,
                });
        if (ticket !== epoch.current) return;
        if (action === "replace" && pages && next.entries.length)
          continuation.current = { ...pages, tail: next.entries.at(-1)!.id };
        if (continuation.current && continuation.current.tail !== next.entries.at(-1)?.id)
          forgetPages();
        set(next);
        if (start) {
          stopDirect();
          show(true);
        }
        if (!next.currentId) {
          show(false);
          setPlaying(false);
        }
      })
      .catch((e) => notify(message(e)));
    return chain.current;
  }
  function event(state: string, el: HTMLAudioElement) {
    if (!queue?.sessionId) return;
    void send("event", {
      state,
      seq: String(++seq.current),
      entryId: queue.currentId,
      sessionId: queue.sessionId,
      positionMs: Math.round(el.currentTime * 1000) || 0,
    });
  }
  // Continue from the cursor captured when playback started. Browsing another
  // album or leaving the music tab must not redirect the queue.
  useEffect(() => {
    const page = continuation.current;
    if (!page || pending.current || pageError || !visible || !queue?.currentId) return;
    const at = queue.entries.findIndex(e => e.id === queue.currentId);
    if (at < 0 || queue.entries.length - at > 5) return;
    if (queue.entries.length >= 10000) {
      forgetPages();
      notify("已达到队列上限 10000 首");
      return;
    }
    pending.current = true;
    setLoadingNext(true);
    const ticket = epoch.current;
    const valid = () => ticket === epoch.current && continuation.current === page;
    void get<Page<Item>>(page.path + "&cursor=" + encodeURIComponent(page.cursor))
      .then(result => {
        if (!valid()) return;
        chain.current = chain.current.then(async () => {
          if (!valid()) return;
          const q = await get<Queue>("/music/queue");
          if (!valid()) return;
          if (!q.currentId || q.entries.at(-1)?.id !== page.tail) {
            forgetPages();
            return;
          }
          const seen = new Set(q.entries.map(e => e.trackId));
          const batch = result.items.filter(song => {
            if (seen.has(song.id)) return false;
            seen.add(song.id);
            return true;
          }).slice(0, 10000 - q.entries.length);
          if (!batch.length || result.next === page.cursor) {
            forgetPages();
            if (result.next) notify("曲库分页已变化，请重新选择歌曲");
            return;
          }
          const next = await write<Queue>("/music/queue/actions", {
            action: "append", rev: q.rev, trackIds: batch.map(s => s.id),
          });
          if (!valid()) return;
          remember(batch);
          continuation.current = result.next && next.entries.length < 10000
            ? { path: page.path, cursor: result.next, tail: next.entries.at(-1)!.id }
            : undefined;
          if (next.entries.length >= 10000 && (result.next || batch.length < result.items.length))
            notify("已达到队列上限 10000 首");
          set(next);
        }).catch(e => { if (valid()) setPageError(message(e)); });
        return chain.current;
      })
      .catch(e => { if (valid()) setPageError(message(e)); })
      .finally(() => {
        pending.current = false;
        setLoadingNext(false);
      });
  }, [queue, visible, pageError, retry, loadingNext]);

  function play(ids: string[], pages?: Continuation) {
    if (ids.length) {
      view("");
      setTimeMs(0);
      setDurationMs(0);
      void send("replace", { trackIds: ids }, true, pages);
    }
  }
  function togglePlay() {
    const el = audioRef.current;
    if (!el) return;
    if (el.paused) void el.play().catch(() => {});
    else el.pause();
  }
  function seek(ms: number) {
    const clamped = Math.max(0, ms);
    setTimeMs(clamped);
    if (audioRef.current) audioRef.current.currentTime = clamped / 1000;
  }
  const currentEntry = queue?.entries.find((v) => v.id === queue.currentId);
  return {
    queue,
    visible,
    stop,
    send,
    event,
    play,
    panel,
    view,
    audioRef, remember, artwork, loadingNext, pageError,
    retryPage: () => { setPageError(""); setRetry(n => n + 1); },
    playing,
    setPlaying,
    timeMs,
    setTimeMs,
    durationMs,
    setDurationMs,
    togglePlay,
    seek,
    currentEntry,
  };
}
export type Player = ReturnType<typeof usePlayer>;

export function TrackName({ id }: { id: string }) {
  const file = useResource<Entry>("/files/" + id);
  return (
    <span className="truncate">
      {file.data?.name ?? (file.error ? "文件不可用" : "读取中…")}
    </span>
  );
}

export function TrackArt({ id, cover, rev, large = false, edge }: {
  id: string; cover?: string; rev?: string; large?: boolean; edge?: number;
}) {
  return <LibraryThumb
    file={cover ? { id: cover, kind: "photo", name: "专辑封面" }
      : { id, kind: "audio", name: "内嵌封面", rev, artwork: true }}
    edge={edge ?? (large ? 512 : 160)}
  />;
}

export function LyricsPanel({
  id,
  timeMs,
  seek,
  immersive = false,
}: {
  id: string;
  timeMs: number;
  seek: (ms: number) => void;
  immersive?: boolean;
}) {
  const [automatic, allow] = usePreference("lyrics.remote.fallback", false);
  const [source, change] = useState("auto");
  const path = "/music/tracks/" + id + "/lyrics";
  const local = useResource<Lyrics>(path + "?source=" + source);
  const fallback = automatic && source === "auto" && !!local.data && !local.data.lines?.length;
  const online = useResource<Lyrics>(fallback ? path + "?source=online" : "");
  const q = fallback ? online : local;
  const v = q.data;
  const [adjust, setAdjust] = useState(0);
  useEffect(() => setAdjust(0), [id, source]);
  const live = useRef<HTMLButtonElement>(null);
  let active = -1;
  const lines = v?.lines ?? [];
  lines.forEach((line, i) => {
    if (line.startMs != null && line.startMs + adjust + (v?.offsetMs || 0) <= timeMs)
      active = i;
  });
  useEffect(() => {
    const line = live.current, box = line?.parentElement;
    if (!box || !line) return;
    box.scrollTo({ top: box.scrollTop + line.getBoundingClientRect().top - box.getBoundingClientRect().top - (box.clientHeight - line.clientHeight) / 2,
      behavior: matchMedia("(prefers-reduced-motion: reduce)").matches ? "instant" : "smooth" });
  }, [active, id, v]);

  return (
    <div className={`lyrics-shell ${immersive ? "immersive" : ""}`}>
      <div className="lyrics-toolbar">
        {!immersive && <TrackName id={id} />}
        <select
          aria-label="歌词来源"
          value={source}
          onChange={(e) => change(e.target.value)}
        >
          <option value="auto">本地歌词优先</option>
          <option value="sibling">同目录 LRC</option>
          <option value="embedded">内嵌歌词</option>
          <option value="online">联网依次查询（LRCLIB / 网易云 / QQ）</option>
          <option value="lrclib">联网查询 LRCLIB</option>
          <option value="netease">联网查询 网易云音乐（双语）</option>
          <option value="qq">联网查询 QQ 音乐（双语）</option>
        </select>
        <label className="lyrics-opt">
          <input type="checkbox" checked={automatic} onChange={e => {
            if (!e.target.checked || window.confirm("本机所有站点在本地无歌词时，自动将歌名和歌手发送给 LRCLIB、网易云或 QQ 音乐查询歌词？可随时关闭。")) {
              allow(e.target.checked);
              change("auto");
            }
          }} />自动联网补词
        </label>
        {v && v.source !== "none" && <small>{v.source}</small>}
        {lines.some(line => line.startMs != null) && <div className="lyric-offset">
          <button className="btn" onClick={() => setAdjust(n => n-250)} aria-label="歌词提前四分之一秒">−</button>
          <button className="btn" onClick={() => setAdjust(0)} title="重置歌词偏移">{(adjust/1000).toFixed(2)} s</button>
          <button className="btn" onClick={() => setAdjust(n => n+250)} aria-label="歌词延后四分之一秒">+</button>
        </div>}
      </div>
      {q.error ? (
        <div className="lyrics-empty">读取歌词失败 <button className="btn" onClick={() => void q.refetch()}>重试</button></div>
      ) : q.isLoading ? (
        <div className="lyrics-empty">读取中…</div>
      ) : !lines.length ? (
        <div className="lyrics-empty">暂无歌词</div>
      ) : (
        <div className={`lyrics ${immersive ? "lyrics-stage" : ""}`}>
          {lines.map((l, i) => {
            const dist = active < 0 ? 0 : Math.abs(i - active);
            return (
              <button
                key={i}
                ref={i === active ? live : null}
                aria-current={i === active ? "true" : undefined}
                data-near={dist === 1 ? "true" : undefined}
                disabled={l.startMs === null}
                onClick={() =>
                  seek(Math.max(0, (l.startMs ?? 0) + adjust + (v?.offsetMs ?? 0)))
                }
              >
                <span>{l.text}</span>
                {l.translation && (
                  <small className="block lyrics-trans">{l.translation}</small>
                )}
              </button>
            );
          })}
        </div>
      )}
    </div>
  );
}

function LyricsView({
  id,
  time,
  seek,
  close,
}: Props & { id: string; time: number; seek: (n: number) => void }) {
  return (
    <Modal label="歌词" className="wide" close={close}>
      <LyricsPanel id={id} timeMs={time} seek={seek} />
    </Modal>
  );
}

export function MusicStage({player, item, first, onStart}: {
  player: Player; item?: Item; first?: Item; onStart?: () => void;
}) {
  const currentTrackId = player.visible ? player.currentEntry?.trackId : undefined;
  const activeItem = item ?? (currentTrackId ? player.artwork(currentTrackId) : undefined);
  const q = player.queue;
  const repeatMode = q?.repeat ?? "off";
  const heroCover = activeItem?.coverId || activeItem?.posterId;
  return (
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
              {activeItem?.title || activeItem?.name || (currentTrackId ? <TrackName id={currentTrackId} /> : "从「全部歌曲」点选一首开始播放")}
            </h2>
            <p>
              {[activeItem?.artist, activeItem?.album].filter(Boolean).join(" · ") || (currentTrackId ? "未知歌手" : "")}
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
                else if (first) onStart?.();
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
              {first && (
                <button
                  type="button"
                  className="btn primary"
                  onClick={() => onStart?.()}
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
  );
}

export function QueueBar({ player: p }: { player: Player }) {
  const list = useRef<VirtuosoHandle>(null);
  const q = p.queue,
    current = p.currentEntry;
  if (!q) return null;
  const repeatLabel = { off: "顺序播放", one: "单曲循环", all: "列表循环" }[
    q.repeat
  ];
  return (
    <>
      {p.visible && current && (
        <div className="audio-bar queue-player mini-player">
          <div className="mini-lead">
            <button type="button"
              onClick={() => p.view("immersive")}
              className={`mini-art music ${p.playing ? "spinning" : ""}`}
              aria-label="打开沉浸播放"
            >
              <TrackArt id={current.trackId} cover={p.artwork(current.trackId)?.coverId} rev={p.artwork(current.trackId)?.fileRev} />
            </button>
            <button
              className="mini-title-btn"
              title="沉浸播放"
              onClick={() => p.view("immersive")}
            >
              <TrackName id={current.trackId} />
              <small className="mini-time">
                {formatClock(p.timeMs / 1000)} / {formatClock(p.durationMs / 1000)}
              </small>
            </button>
          </div>

          <audio
            key={q.sessionId}
            ref={p.audioRef}
            className="sr-only"
            preload="auto"
            autoPlay
            src={mediaURL(current.trackId)}
            onLoadedMetadata={(e) =>
              p.setDurationMs((e.currentTarget.duration || 0) * 1000)
            }
            onDurationChange={(e) =>
              p.setDurationMs((e.currentTarget.duration || 0) * 1000)
            }
            onTimeUpdate={(e) =>
              p.setTimeMs((e.currentTarget.currentTime || 0) * 1000)
            }
            onPlaying={(e) => {
              p.setPlaying(true);
              p.event("playing", e.currentTarget);
            }}
            onPause={(e) => {
              p.setPlaying(false);
              if (!e.currentTarget.ended) p.event("paused", e.currentTarget);
            }}
            onEnded={(e) => {
              p.setPlaying(false);
              p.event("ended", e.currentTarget);
            }}
            onError={(e) => {
              p.setPlaying(false);
              p.event("error", e.currentTarget);
            }}
          />

          <div className="mini-scrubber">
            <MediaSlider
              compact
              label="曲目进度"
              value={p.timeMs / 1000}
              min={0}
              max={p.durationMs > 0 ? p.durationMs / 1000 : 1}
              step={0.5}
              disabled={!p.durationMs}
              onChange={(sec) => p.seek(sec * 1000)}
            />
          </div>

          <div className="mini-controls">
            <IconButton
              icon={SkipBack}
              label="上一首"
              onClick={() => p.send("previous")}
            />
            <IconButton
              icon={p.playing ? Pause : Play}
              label={p.playing ? "暂停" : "播放"}
              className="mini-play-btn"
              onClick={() => p.togglePlay()}
            />
            <IconButton
              icon={SkipForward}
              label="下一首"
              onClick={() => p.send("next")}
            />
            <IconButton
              icon={Mic2}
              label="歌词"
              onClick={() => p.view("lyrics")}
            />
            <IconButton
              icon={ListMusic}
              label="当前播放队列"
              onClick={() => p.view("queue")}
            />
            <IconButton icon={X} label="关闭播放" onClick={() => p.stop()} />
          </div>
          {!q.sessionId && <small role="alert">当前文件无法播放</small>}
        </div>
      )}
      {p.visible && current && p.panel === "immersive" && (
        <Layer className="now-playing" label="沉浸播放" close={() => p.view("")}>
          <header className="now-playing-header">
            <IconButton icon={ChevronDown} label="收起播放器" onClick={() => p.view("")}/>
            <span>正在播放</span>
            <IconButton icon={ListMusic} label="查看播放队列" onClick={() => p.view("stageQueue")}/>
          </header>
          <MusicStage player={p} />
        </Layer>
      )}
      {p.panel === "lyrics" && current && (
        <LyricsView
          id={current.trackId}
          time={p.timeMs}
          seek={(n) => p.seek(n)}
          close={() => p.view("")}
        />
      )}
      {(p.panel === "queue" || p.panel === "stageQueue") && (
        <Modal label="播放队列" close={() => p.view(p.panel === "stageQueue" ? "immersive" : "")}>
          <div className="work-stack">
            <div className="work-actions">
              <button
                className="btn"
                aria-pressed={q.shuffle}
                onClick={() => p.send("mode", { shuffle: !q.shuffle })}
              >
                <Shuffle size={15} aria-hidden="true" />
                随机
              </button>
              <button
                className="btn"
                onClick={() =>
                  p.send("mode", {
                    repeat: { off: "all", all: "one", one: "off" }[q.repeat],
                  })
                }
              >
                {q.repeat === "one" ? (
                  <Repeat1 size={15} aria-hidden="true" />
                ) : (
                  <Repeat size={15} aria-hidden="true" />
                )}
                {repeatLabel}
              </button>
            </div>
            {!q.entries.length && <p>队列为空</p>}
            {!!q.entries.length && <>
              <div className="queue-position">
                <strong>{q.currentId ? q.entries.findIndex(e => e.id === q.currentId) + 1 + " / " : ""}{q.entries.length} 首</strong>
                {p.loadingNext && <span role="status">正在续载…</span>}
                {q.currentId && <button className="btn" onClick={() => list.current?.scrollToIndex({
                  index: q.entries.findIndex(e => e.id === q.currentId), align: "center",
                })}>定位当前曲目</button>}
              </div>
              {p.pageError && <div role="alert">续播失败 · {p.pageError}
                <button className="btn" onClick={p.retryPage}>重试续播</button>
              </div>}
              <Virtuoso ref={list} className="playback-queue" data={q.entries}
                style={{ height: "min(48dvh, " + Math.min(480, q.entries.length * 56) + "px)" }}
                fixedItemHeight={56}
                initialTopMostItemIndex={Math.max(0, q.entries.findIndex(e => e.id === q.currentId) - 2)}
                computeItemKey={(_, entry) => entry.id}
                itemContent={(i, v) => (
              <div className="work-row" data-current={v.id === q.currentId}>
                <button
                  className={
                    "truncate flex-1 text-left " +
                    (v.id === q.currentId ? "accent" : "")
                  }
                  onClick={() => p.visible && v.id === current?.id ? p.view("immersive") : p.send("select", { entryId: v.id }, true)}
                >
                  {i + 1}　<TrackName id={v.trackId} />
                </button>
                <IconButton
                  label="从队列移除"
                  icon={X}
                  onClick={() => p.send("remove", { entryId: v.id })}
                />
              </div>
            )} />
            </>}
          </div>
        </Modal>
      )}
    </>
  );
}

export function Playlists({
  site,
  track,
  player,
  close,
}: Props & { site: string; track?: string; player: Player }) {
  const lists = usePages<List>("/music/playlists?siteId=" + site);
  const { run, busy, status } = useWork();
  const [selected, select] = useState("");
  const active = lists.items.find((v) => v.id === selected);
  function update(v: List, ids: string[]) {
    run(async () => {
      await write(
        "/music/playlists/" + v.id,
        { siteId: site, name: v.name, trackIds: ids },
        "PUT",
        v.rev,
      );
      await lists.refresh();
    }, "歌单已更新");
  }
  return (
    <Modal label={track ? "添加到歌单" : "我的歌单"} close={close}>
      <div className="work-stack">
        {track && (
          <button
            className="btn"
            onClick={async () => {
              await player.send("append", { trackIds: [track] });
              close();
            }}
          >
            加入播放队列
          </button>
        )}
        <WorkForm
          busy={busy}
          label="新建歌单"
          save={(d) =>
            run(async () => {
              await write("/music/playlists", {
                siteId: site,
                name: field(d, "name"),
                trackIds: track ? [track] : [],
              });
              await lists.refresh();
            }, "已创建歌单")
          }
        >
          <input name="name" placeholder="歌单名称" required />
        </WorkForm>
        {lists.items.map((v) => (
          <div className="work-row" key={v.id}>
            <strong>
              {v.name} · {v.trackIds.length}
            </strong>
            {track ? (
              <button
                className="btn"
                disabled={busy || v.trackIds.includes(track)}
                onClick={() => update(v, [...v.trackIds, track])}
              >
                {v.trackIds.includes(track) ? "已添加" : "添加"}
              </button>
            ) : (
              <>
                <button className="btn" onClick={() => select(v.id)}>
                  管理
                </button>
                <button
                  className="btn"
                  disabled={!v.trackIds.length}
                  onClick={() => {
                    player.play(v.trackIds);
                    close();
                  }}
                >
                  播放
                </button>
              </>
            )}
          </div>
        ))}
        {lists.footer}
        {active && (
          <div className="work-block">
            <strong>{active.name}</strong>
            {active.trackIds.map((id, i) => (
              <div key={i} className="work-row">
                <div>
                  <TrackName id={id} />
                </div>
                <IconButton
                  label="移除歌曲"
                  icon={X}
                  onClick={() =>
                    update(
                      active,
                      active.trackIds.filter((_, n) => n !== i),
                    )
                  }
                />
              </div>
            ))}
            <button
              className="btn destructive"
              onClick={() => {
                if (window.confirm("删除歌单？音频文件会保留。"))
                  run(async () => {
                    await write(
                      "/music/playlists/" + active.id,
                      undefined,
                      "DELETE",
                      active.rev,
                    );
                    await lists.refresh();
                  });
              }}
            >
              <Trash2 size={15} aria-hidden="true" />
              删除歌单
            </button>
          </div>
        )}
        {status}
      </div>
    </Modal>
  );
}
