import { useEffect, useRef, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { RotateCcw, RotateCw, Maximize, RefreshCw, Film, MonitorPlay, Square, Gauge } from "lucide-react";
import { get, write, mediaURL, type Job, type Status } from "./api";
import { IconButton, Spinner } from "./ui";

type Position = {
  rev: string;
  positionMs?: number;
  durationMs?: number;
  completed: boolean;
};

export function Video({
  id,
  live,
  size,
  stop,
}: {
  id: string;
  live: boolean;
  size?: string | null;
  stop: () => void;
}) {
  const path = "/media/" + id + "/progress";
  const node = useRef<HTMLVideoElement>(null);
  const revision = useRef(""),
    position = useRef(0),
    resume = useRef(true);
  const pending = useRef<Promise<void>>(Promise.resolve());
  const last = useRef(""),
    watch = useRef<number>(0);
  const [ready, init] = useState(live);
  const [failed, fail] = useState(""),
    [notice, tell] = useState("");
  const [artifact, converted] = useState(""),
    [confirm, ask] = useState(false);
  const [job, setJob] = useState<Job>();
  const [busy, lock] = useState(false);
  const [external, markExternal] = useState("");
  const native = useRef("");
  const mounted = useRef(true);
  const [rate, speed] = useState(1);
  const [retry, reload] = useState(0);
  const status = useQuery({
    queryKey: ["status"],
    queryFn: () => get<Status>("/status"),
    enabled: !live,
  });
  const supported =
    !!status.data?.capabilities.ffmpeg && Number(size || 0) <= 2 ** 31;
  const src = mediaURL(artifact ? "compat-" + artifact : id);

  async function nativePlay() {
    if (busy || native.current) return;
    const v = node.current;
    v?.pause();
    native.current = "launching";
    lock(true);
    try {
      const seconds = v && !v.error && v.currentTime > 0 ? v.currentTime : position.current;
      await pending.current;
      if (!mounted.current) return;
      const launch = await write<{id: string}>("/player", {fileId: id, positionMs: Math.round(seconds * 1000)});
      if (!mounted.current) {
        await write("/player", undefined, "DELETE", launch.id);
        return;
      }
      native.current = launch.id;
      markExternal(launch.id);
      tell("原生播放器已启动");
    } catch {
      native.current = "";
      tell("原生播放器启动失败，可重试或使用内置预览");
    } finally {
      lock(false);
    }
  }
  useEffect(() => {
    mounted.current = true;
    return () => {
      mounted.current = false;
      const session = native.current;
      if (session && session !== "launching")
        void write("/player", undefined, "DELETE", session).catch(() => {});
    };
  }, [id]);
  useEffect(() => {
    if (!external) return;
    const ac = new AbortController();
    let timer = 0;
    async function poll() {
      try {
        const state = await get<{id?: string; active: boolean; issue?: string}>("/player", ac.signal);
        if (state.id !== external || !state.active) {
          const saved = await get<Position>(path, ac.signal);
          if (ac.signal.aborted || native.current !== external) return;
          revision.current = saved.rev;
          last.current = "";
          position.current = saved.completed ? 0 : (saved.positionMs || 0) / 1000;
          resume.current = false;
          native.current = "";
          markExternal("");
          reload(n => n + 1);
          tell(state.issue === "expired" ? "串流已到期，请从当前位置重新播放" :
            state.issue ? "播放或进度保存异常，请检查后重试" : "已返回内置预览");
          return;
        }
      } catch {
        if (ac.signal.aborted) return;
        tell("正在重新连接播放器");
      }
      if (!ac.signal.aborted) timer = window.setTimeout(poll, 1200);
    }
    void poll();
    return () => { ac.abort(); clearTimeout(timer); };
  }, [external, path]);
  function save(v: HTMLVideoElement, finished = false) {
    if (
      live ||
      native.current ||
      !revision.current ||
      !Number.isFinite(v.duration) ||
      v.duration <= 0 ||
      v.seeking ||
      v.error
    )
      return;
    const durationMs = Math.round(v.duration * 1000);
    const positionMs = Math.min(durationMs, Math.round(v.currentTime * 1000));
    if (positionMs === 0 && !finished && !v.played.length) return;
    const body = { positionMs, durationMs, completed: finished || v.ended };
    const key = JSON.stringify(body);
    if (last.current === key) return;
    last.current = key;
    pending.current = pending.current
      .then(async () => {
        if (!revision.current) return;
        const out = await write<Position>(path, body, "PUT", revision.current);
        revision.current = out.rev;
      })
      .catch(() => {
        revision.current = "";
        tell("进度未保存，请重新打开视频后重试");
      });
  }
  useEffect(() => {
    if (live) return;
    const ac = new AbortController();
    get<Position>(path, ac.signal)
      .then((p) => {
        if (ac.signal.aborted) return;
        revision.current = p.rev;
        if (!p.completed && p.positionMs)
          position.current = p.positionMs / 1000;
      })
      .catch(() => {
        if (!ac.signal.aborted) tell("无法读取进度，本次从头播放");
      })
      .finally(() => {
        if (!ac.signal.aborted) init(true);
      });
    return () => ac.abort();
  }, [path, live]);
  useEffect(() => {
    const v = node.current;
    if (!v) return;
    const tick = () => {
      if (!v.paused) save(v);
    };
    const timer = setInterval(tick, 10000);
    const hide = () => {
      if (document.hidden) save(v);
    };
    document.addEventListener("visibilitychange", hide);
    return () => {
      clearInterval(timer);
      clearTimeout(watch.current);
      document.removeEventListener("visibilitychange", hide);
      if (!external) save(v);
    };
  }, [ready, src, retry, external]);
  useEffect(() => {
    if (!job) return;
    const ac = new AbortController();
    let timer = 0;
    async function poll(id: string) {
      try {
        const task = await get<Job>("/jobs/" + id, ac.signal);
        if (ac.signal.aborted) return;
        if (task.state === "succeeded" && task.artifact) {
          const v = node.current;
          if (v && !v.error) position.current = v.currentTime;
          resume.current = true;
          fail("");
          tell("");
          converted(task.artifact.id);
          setJob(undefined);
          lock(false);
          return;
        }
        if (["failed", "cancelled", "partial"].includes(task.state))
          throw Error();
        timer = window.setTimeout(() => poll(id), 1200);
      } catch {
        if (!ac.signal.aborted) {
          tell("未能生成兼容副本，请查看传输任务");
          setJob(undefined);
          lock(false);
        }
      }
    }
    void poll(job.id);
    return () => {
      ac.abort();
      clearTimeout(timer);
    };
  }, [job]);
  async function convert() {
    ask(false);
    lock(true);
    tell("");
    try {
      setJob(
        await write<Job>("/tools/media", { fileId: id, action: "compatible" }),
      );
    } catch {
      lock(false);
      tell("无法启动转换，请检查 FFmpeg 配置");
    }
  }
  async function cancel() {
    if (!job) return;
    try {
      const current = await get<Job>("/jobs/" + job.id);
      if (current.actions.includes("cancel")) {
        await write("/jobs/" + job.id + "/actions", {
          action: "cancel",
          rev: current.rev,
        });
        setJob(undefined);
        lock(false);
        tell("已请求取消转换");
      }
    } catch {
      tell("请在传输任务中查看转换状态");
    }
  }
  function waiting(v: HTMLVideoElement) {
    if (!v.seeking && v.paused) return;
    clearTimeout(watch.current);
    watch.current = window.setTimeout(() => {
      if (v === node.current && (v.seeking || (!v.paused && v.readyState < 3)))
        fail("加载时间过长，可从当前位置重试");
    }, 10000);
  }
  function playing(v: HTMLVideoElement) {
    if (v.seeking || v.readyState < 2) return;
    clearTimeout(watch.current);
    position.current = v.currentTime;
    if (!v.error) fail("");
  }
  function jump(sec: number) {
    const v = node.current;
    if (v && Number.isFinite(v.duration))
      v.currentTime = Math.min(v.duration, Math.max(0, v.currentTime + sec));
  }
  async function fullscreen() {
    const v = node.current as
      (HTMLVideoElement & { webkitEnterFullscreen?: () => void }) | null;
    if (!v) return;
    try {
      if (v.requestFullscreen && document.fullscreenEnabled)
        await v.requestFullscreen();
      else if (v.webkitEnterFullscreen) v.webkitEnterFullscreen();
      else tell("当前设备不支持全屏");
    } catch {
      tell("无法进入全屏，请使用播放器自带的全屏按钮");
    }
  }
  if (!ready) return <Spinner />;
  return (
    <div className="movie-player">
      <div className="movie-stage">
        <video
          ref={node}
          key={src + retry}
          controls={!external}
          onRateChange={(e) => speed(e.currentTarget.playbackRate)}
          playsInline
          src={src}
          onLoadedMetadata={({ currentTarget: v }) => {
            v.playbackRate = rate;
            if (position.current > 0 && position.current < v.duration)
              v.currentTime = position.current;
            if (resume.current) void v.play().catch(() => {});
          }}
          onPlay={({currentTarget: v}) => {
            if (native.current) { v.pause(); return; }
            resume.current = true;
          }}
          onPause={({ currentTarget: v }) => {
            if (!v.error && !v.seeking && !failed) {
              resume.current = false;
              save(v);
            }
          }}
          onTimeUpdate={({ currentTarget: v }) => playing(v)}
          onSeeking={({ currentTarget: v }) => {
            position.current = v.currentTime;
            waiting(v);
          }}
          onWaiting={({ currentTarget: v }) => waiting(v)}
          onSeeked={({ currentTarget: v }) => {
            playing(v);
            if (v.paused) save(v);
          }}
          onPlaying={({ currentTarget: v }) => playing(v)}
          onEnded={({ currentTarget: v }) => {
            save(v, true);
            if (live) stop();
          }}
          onError={() => {
            clearTimeout(watch.current);
            fail("无法解码视频或读取分段数据");
          }}
        />
        {(failed || confirm || notice || busy) && (
          <div className="movie-hint" role="status">
            {confirm ? (
              <>
                <p>
                  转换为 H.264 / AAC，输入和输出各限 2 GiB。副本保留 24
                  小时，关闭预览后任务会继续。
                </p>
                <button onClick={() => ask(false)}>返回</button>
                <button onClick={convert}>生成兼容副本</button>
              </>
            ) : (
              <>
                {failed && <p>{failed}</p>}
                {failed && (
                  <button
                    onClick={() => {
                      fail("");
                      reload((n) => n + 1);
                    }}
                  >
                    从当前位置重试
                  </button>
                )}
                {failed && live && <button onClick={stop}>返回照片</button>}
                {failed && !live && !supported && (
                  <p>
                    {Number(size) > 2 ** 31
                      ? "文件超过兼容转换上限"
                      : "此设备未配置 FFmpeg"}
                  </p>
                )}
                {busy && (
                  <p>
                    <Spinner /> 正在转换，关闭预览后可在传输任务中查看
                  </p>
                )}
                {job && <button onClick={cancel}>取消转换</button>}
                {notice && <button onClick={() => tell("")}>{notice} ×</button>}
              </>
            )}
          </div>
        )}
      </div>
      {!live && (
        <div className="movie-tools" role="group" aria-label="播放控制">
          {!external && (
            <>
              <div className="movie-skip">
                <IconButton
                  label="后退 10 秒"
                  icon={RotateCcw}
                  onClick={() => jump(-10)}
                />
                <IconButton
                  label="前进 10 秒"
                  icon={RotateCw}
                  onClick={() => jump(10)}
                />
              </div>
              <label className="movie-rate" title="播放速度">
                <Gauge size={17} aria-hidden="true" />
                <span aria-hidden="true">{rate}×</span>
                <select
                  value={rate}
                  aria-label="播放速度"
                  onChange={(e) => {
                    const n = Number(e.target.value);
                    speed(n);
                    if (node.current) node.current.playbackRate = n;
                  }}
                >
                  {[0.5, 0.75, 1, 1.25, 1.5, 1.75, 2].map((n) => (
                    <option key={n} value={n}>
                      {n}×
                    </option>
                  ))}
                </select>
              </label>
              <div className="movie-divider" />
              {artifact ? (
                <IconButton
                  icon={RefreshCw}
                  label="切回原片"
                  onClick={() => {
                    fail("");
                    converted("");
                  }}
                />
              ) : (
                supported && !external && (
                  <button aria-label="兼容播放" title="兼容播放" disabled={busy} onClick={() => ask(true)}>
                    <Film size={19} /> <span>兼容播放</span>
                  </button>
                )
              )}
            </>
          )}
          {status.data?.capabilities.nativePlayer && (
            external ? <button onClick={() => {
              void write("/player", undefined, "DELETE", external).catch(() => tell("请重试结束串流"));
            }}><Square size={17} />结束串流</button> : (
              <button disabled={busy} aria-label="原生播放" title="原生播放" onClick={nativePlay}>
                <MonitorPlay size={20} /><span>原生播放</span>
              </button>
            )
          )}
          {!external && <IconButton label="全屏播放" icon={Maximize} onClick={fullscreen} />}
        </div>
      )}
    </div>
  );
}
