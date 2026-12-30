import { useEffect, useRef, useState } from "react";
import {
  ListMusic,
  SkipBack,
  SkipForward,
  X,
  Mic2,
  Trash2,
} from "lucide-react";
import { get, write, type Entry, message, mediaURL } from "./api";
import { Modal, IconButton } from "./ui";
import { usePages, useResource, useWork, field, WorkForm } from "./workspace";

type Queue = {
  rev: string;
  entries: { id: string; trackId: string }[];
  currentId?: string;
  sessionId?: string;
  repeat: "off" | "one" | "all";
  shuffle: boolean;
};
type List = { id: string; rev: string; name: string; trackIds: string[] };
type Lyrics = {
  rev: string;
  source: string;
  offsetMs: number;
  lines: { text: string; translation?: string; startMs: number | null }[];
};
type Props = { close: () => void };

export function usePlayer(notify: (v: string) => void, stopDirect: () => void) {
  const [queue, set] = useState<Queue>(),
    [visible, show] = useState(false),
    [panel, view] = useState("");
  const chain = useRef(Promise.resolve()),
    epoch = useRef(0),
    seq = useRef(0);
  function stop() {
    epoch.current++;
    show(false);
    view("");
  }
  function send(action: string, data: object = {}, start = false) {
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
        set(next);
        if (start) {
          stopDirect();
          show(true);
        }
        if (!next.currentId) show(false);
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
  function play(ids: string[]) {
    if (ids.length) {
      view("");
      void send("replace", { trackIds: ids }, true);
    }
  }
  return { queue, visible, stop, send, event, play, panel, view };
}
export type Player = ReturnType<typeof usePlayer>;
function TrackName({ id }: { id: string }) {
  const file = useResource<Entry>("/files/" + id);
  return (
    <span className="truncate">
      {file.data?.name ?? (file.error ? "文件不可用" : "读取中…")}
    </span>
  );
}
function LyricsView({
  id,
  time,
  seek,
  close,
}: Props & { id: string; time: number; seek: (n: number) => void }) {
  const [source, change] = useState("auto");
  const path = "/music/tracks/" + id + "/lyrics";
  const q = useResource<Lyrics>(path + "?source=" + source),
    v = q.data;
  const live = useRef<HTMLButtonElement>(null);
  let active = -1;
  const lines = v?.lines ?? [];
  lines.forEach((line, i) => {
    if (line.startMs != null && line.startMs + (v?.offsetMs || 0) <= time)
      active = i;
  });
  useEffect(() => {
    live.current?.scrollIntoView({ block: "center" });
  }, [active]);
  return (
    <Modal label="歌词" close={close}>
      <div className="work-stack">
        <TrackName id={id} />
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
        {q.error ? (
          "读取歌词失败"
        ) : q.isLoading ? (
          "读取中…"
        ) : !lines.length ? (
          "暂无歌词"
        ) : (
          <div className="lyrics">
            {lines.map((l, i) => (
              <button
                key={i}
                ref={i === active ? live : null}
                aria-current={i === active}
                disabled={l.startMs === null}
                onClick={() =>
                  seek(Math.max(0, (l.startMs ?? 0) + (v?.offsetMs ?? 0)))
                }
              >
                {l.text}
                {l.translation && (
                  <small className="block">{l.translation}</small>
                )}
              </button>
            ))}
          </div>
        )}
      </div>
    </Modal>
  );
}
export function QueueBar({ player: p }: { player: Player }) {
  const q = p.queue,
    current = q?.entries.find((v) => v.id === q.currentId);
  const ref = useRef<HTMLAudioElement>(null);
  const [time, set] = useState(0);
  if (!q) return null;
  return (
    <>
      {p.visible && current && (
        <div className="audio-bar queue-player">
          <button
            className="truncate text-left"
            onClick={() => p.view("queue")}
          >
            <TrackName id={current.trackId} />
          </button>
          <IconButton
            icon={SkipBack}
            label="上一首"
            onClick={() => p.send("previous")}
          />
          <audio
            key={q.sessionId}
            ref={ref}
            controls
            autoPlay
            src={mediaURL(current.trackId)}
            onTimeUpdate={(e) => set(e.currentTarget.currentTime * 1000)}
            onPlaying={(e) => p.event("playing", e.currentTarget)}
            onPause={(e) => {
              if (!e.currentTarget.ended) p.event("paused", e.currentTarget);
            }}
            onEnded={(e) => p.event("ended", e.currentTarget)}
            onError={(e) => p.event("error", e.currentTarget)}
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
          {!q.sessionId && <small role="alert">当前文件无法播放</small>}
        </div>
      )}
      {p.panel === "lyrics" && current && (
        <LyricsView
          id={current.trackId}
          time={time}
          seek={(n) => {
            if (ref.current) ref.current.currentTime = n / 1000;
          }}
          close={() => p.view("")}
        />
      )}
      {p.panel === "queue" && (
        <Modal label="播放队列" close={() => p.view("")}>
          <div className="work-stack">
            <div className="work-actions">
              <button
                className="btn"
                aria-pressed={q.shuffle}
                onClick={() => p.send("mode", { shuffle: !q.shuffle })}
              >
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
                {
                  { off: "顺序播放", one: "单曲循环", all: "列表循环" }[
                    q.repeat
                  ]
                }
              </button>
            </div>
            {!q.entries.length && <p>队列为空</p>}
            {q.entries.map((v, i) => (
              <div className="work-row" key={v.id}>
                <button
                  className={
                    "truncate flex-1 text-left " +
                    (v.id === q.currentId ? "accent" : "")
                  }
                  onClick={() => p.send("select", { entryId: v.id }, true)}
                >
                  {i + 1}　<TrackName id={v.trackId} />
                </button>
                <IconButton
                  label="从队列移除"
                  icon={X}
                  onClick={() => p.send("remove", { entryId: v.id })}
                />
              </div>
            ))}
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
              className="btn"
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
              <Trash2 size={15} />
              删除歌单
            </button>
          </div>
        )}
        {status}
      </div>
    </Modal>
  );
}
