import { useState } from "react";
import { CalendarDays, Search, Heart, EyeOff, Check, X } from "lucide-react";
import { IconButton, Modal } from "./ui";
import { url, write, waitJob, type Job } from "./api";
import { usePages, useWork, refresh } from "./workspace";
import type { Item, Kind } from "./Center";
export type Period = {
  start: string;
  end: string;
  count: string;
  firstId: string;
};
export const periodName = (p: Period) =>
  new Date(p.start).toLocaleDateString("zh-CN", {
    year: "numeric",
    month: "long",
    day: Date.parse(p.end) - Date.parse(p.start) < 2*86400000 ? "numeric" : undefined,
  });
export function Timeline({
  library,
  choose,
  close,
  filters,
}: {
  library: string;
  choose: (v?: Period) => void;
  close: () => void;
  filters: Record<string, string | undefined>;
}) {
  const months = usePages<Period>(
    url("/photos/timeline", {
      ...filters,
      libraryId: library,
      group: "month",
      timezone: Intl.DateTimeFormat().resolvedOptions().timeZone || "UTC",
    }),
  );
  return (
    <Modal label="按月查看" close={close}>
      <form onSubmit={e => {
        e.preventDefault();
        const value = String(new FormData(e.currentTarget).get("month"));
        if (!/^[1-9]\d{3}-(0[1-9]|1[0-2])$/.test(value)) return;
        const [year, month] = value.split("-").map(Number);
        choose({ start: new Date(year, month - 1, 1).toISOString(),
          end: new Date(year, month, 1).toISOString(), firstId: "", count: "" });
      }}>
        <label>跳到年月
          <input name="month" type="month" min="1000-01" max="9998-12"
            pattern="[1-9][0-9]{3}-(0[1-9]|1[0-2])" placeholder="YYYY-MM" required />
        </label>
        <button className="btn" type="submit">定位月份</button>
      </form>
      <button className="action" onClick={() => choose()}>
        全部日期
      </button>
      {months.items.map((v) => (
        <button className="action" key={v.start} onClick={() => choose(v)}>
          <CalendarDays size={17} />
          {periodName(v)}
          <small className="ml-auto">{v.count} 项</small>
        </button>
      ))}
      {months.footer}
    </Modal>
  );
}
export function Filters({
  kind,
  filter,
  change,
  search,
  query,
}: {
  kind: Kind;
  filter: string;
  change: (f: string) => void;
  query: string;
  search: (v: string) => void;
}) {
  const [text, set] = useState(query);
  const options =
    kind === "photos"
      ? [
          ["anniversary", "那年今日"],
          ["still", "照片"],
          ["live", "实况"],
          ["located", "有位置信息"],
          ["video", "视频"],
          ["favorite", "已收藏"],
          ["hidden", "已隐藏"],
        ]
      : kind === "movies"
        ? [
            ["resume", "继续观看"],
            ["seen", "已看"],
            ["new", "未看"],
            ["favorite", "已收藏"],
          ]
        : [];
  return (
    <>
      <form
        onSubmit={(e) => {
          e.preventDefault();
          search(text.trim());
        }}
      >
        <input
          type="search"
          placeholder={{ photos: "照片、相机或目录", music: "歌名、歌手或专辑", books: "书名或作者", movies: "片名或文件名" }[kind]}
          aria-label="搜索当前媒体库"
          value={text}
          onChange={(e) => {
            set(e.target.value);
            if (!e.target.value) search("");
          }}
        />
        <IconButton label="搜索媒体" icon={Search} type="submit" />
      </form>
      {options.length > 0 && (
        <select
          aria-label="内容筛选"
          value={filter}
          onChange={(e) => change(e.target.value)}
        >
          <option value="">全部</option>
          {options.map(([id, name]) => (
            <option key={id} value={id}>
              {name}
            </option>
          ))}
        </select>
      )}
    </>
  );
}
export function PhotoActions({
  items,
  clear,
}: {
  items: Item[];
  clear: () => void;
}) {
  const { busy, run, status } = useWork();
  const fav = items.every((v) => v.favorite),
    hidden = items.every((v) => v.hidden);
  function apply(patch: object) {
    void run(async () => {
      try {
        for (const f of items)
          await write("/photos/" + f.id, patch, "PATCH", f.rev);
        clear();
      } finally {
        refresh("center", "pages");
      }
    });
  }
  return (
    <>
      <strong>{items.length} 项</strong>
      <button
        disabled={busy}
        className="btn"
        onClick={() => apply({ favorite: !fav })}
      >
        <Heart size={16} />
        {fav ? "取消收藏" : "收藏"}
      </button>
      <button
        className="btn"
        disabled={busy}
        onClick={() => apply({ hidden: !hidden })}
      >
        <EyeOff size={16} />
        {hidden ? "恢复显示" : "隐藏"}
      </button>
      <button className="btn" disabled={busy} onClick={() => void run(async () => {
        const task = await write<Job>("/photos/metadata", { mode: "exif", photoIds: items.map(item => item.id) });
        await waitJob(task);
        refresh("center", "pages");
        clear();
      })}>读取 EXIF</button>
      <IconButton icon={X} label="取消选择" onClick={clear} />
      {status}
    </>
  );
}
export function PhotoMark({ v, active }: { v: Item; active: boolean }) {
  return (
    <span className="photo-actions">
      {v.favorite && <Heart fill="#fa325d" color="white" size={19} />}
      {active && <Check size={21} color="white" />}
    </span>
  );
}
