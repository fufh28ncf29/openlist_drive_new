import { useEffect, useId, useState, type ReactNode } from "react";
import * as Tabs from "@radix-ui/react-tabs";
import * as Slider from "@radix-ui/react-slider";
import { Command } from "cmdk";
import { motion } from "motion/react";
import {
  Activity,
  ArrowDownUp,
  BookOpen,
  Clapperboard,
  CloudDownload,
  Files,
  FolderSync,
  HardDrive,
  Images,
  Laptop,
  Moon,
  Music2,
  Search,
  Server,
  Settings,
  Star,
  Sun,
  X,
  type LucideIcon,
} from "lucide-react";
import { Layer, IconButton } from "../ui";
import type { Theme } from "../main";

export type SegmentOption<T extends string> = {
  value: T;
  label: string;
  icon?: LucideIcon;
  count?: number;
  disabled?: boolean;
};

/**
 * Apple HIG Segmented Control (exclusive toggle button group with Motion layoutId spring pill).
 * Uses role="group" + aria-pressed buttons with Left/Right arrow navigation so controls that
 * switch filters/granularity/sources remain accessible buttons without orphaned tabpanel refs.
 */
export function SegmentedControl<T extends string>({
  value,
  onChange,
  options,
  ariaLabel,
  size = "md",
  className = "",
}: {
  value: T;
  onChange: (v: T) => void;
  options: SegmentOption<T>[];
  ariaLabel: string;
  size?: "sm" | "md";
  className?: string;
}) {
  const pillId = useId();
  return (
    <div
      role="group"
      aria-label={ariaLabel}
      className={`seg-root ${size} ${className}`}
      onKeyDown={(e) => {
        if (!["ArrowLeft", "ArrowRight"].includes(e.key)) return;
        const enabled = options.filter((o) => !o.disabled);
        const cur = enabled.findIndex((o) => o.value === value);
        if (cur < 0 || enabled.length < 2) return;
        e.preventDefault();
        const next =
          enabled[
            (cur + enabled.length + (e.key === "ArrowRight" ? 1 : -1)) %
              enabled.length
          ];
        onChange(next.value);
      }}
    >
      <div className="seg-list">
        {options.map((opt) => {
          const Icon = opt.icon;
          const active = opt.value === value;
          return (
            <button
              key={opt.value}
              type="button"
              disabled={opt.disabled}
              aria-pressed={active}
              data-state={active ? "active" : "inactive"}
              className="seg-trigger"
              onClick={() => onChange(opt.value)}
            >
              {active && (
                <motion.span
                  layoutId={`seg-pill-${pillId}`}
                  className="seg-pill"
                  transition={{ type: "spring", stiffness: 520, damping: 38, mass: 0.7 }}
                  aria-hidden="true"
                />
              )}
              <span className="seg-content">
                {Icon && <Icon size={size === "sm" ? 14 : 15} aria-hidden="true" />}
                <span>{opt.label}</span>
                {opt.count !== undefined && (
                  <span className="seg-count">{opt.count}</span>
                )}
              </span>
            </button>
          );
        })}
      </div>
    </div>
  );
}

/**
 * WAI-ARIA Tabbed view primitive powered by @radix-ui/react-tabs + Motion spring indicator.
 * Used when switching full tabpanels (such as Music Center's Songs / Lyrics / Albums / Artists).
 */
export function MediaTabs<T extends string>({
  value,
  onChange,
  options,
  ariaLabel,
  size = "sm",
  trailing,
  children,
}: {
  value: T;
  onChange: (v: T) => void;
  options: SegmentOption<T>[];
  ariaLabel: string;
  size?: "sm" | "md";
  trailing?: ReactNode;
  children: ReactNode;
}) {
  const pillId = useId();
  return (
    <Tabs.Root
      value={value}
      onValueChange={(v) => onChange(v as T)}
      className="media-tabs-root"
    >
      <div className="music-subbar">
        <div className={`seg-root ${size}`}>
          <Tabs.List className="seg-list" aria-label={ariaLabel}>
            {options.map((opt) => {
              const Icon = opt.icon;
              const active = opt.value === value;
              return (
                <Tabs.Trigger
                  key={opt.value}
                  value={opt.value}
                  disabled={opt.disabled}
                  className="seg-trigger"
                >
                  {active && (
                    <motion.span
                      layoutId={`tab-pill-${pillId}`}
                      className="seg-pill"
                      transition={{ type: "spring", stiffness: 520, damping: 38, mass: 0.7 }}
                      aria-hidden="true"
                    />
                  )}
                  <span className="seg-content">
                    {Icon && <Icon size={size === "sm" ? 14 : 15} aria-hidden="true" />}
                    <span>{opt.label}</span>
                    {opt.count !== undefined && (
                      <span className="seg-count">{opt.count}</span>
                    )}
                  </span>
                </Tabs.Trigger>
              );
            })}
          </Tabs.List>
        </div>
        {trailing}
      </div>
      {children}
    </Tabs.Root>
  );
}

export const MediaTabPanel = Tabs.Content;

/**
 * Precision accessible slider built on @radix-ui/react-slider.
 * Used for audio scrubbing, volume, and photo grid density with uniform look across all 4 OS WebViews.
 */
export function MediaSlider({
  value,
  min = 0,
  max = 100,
  step = 1,
  label,
  disabled = false,
  compact = false,
  className = "",
  onChange,
  onCommit,
}: {
  value: number;
  min?: number;
  max?: number;
  step?: number;
  label: string;
  disabled?: boolean;
  compact?: boolean;
  className?: string;
  onChange: (value: number) => void;
  onCommit?: (value: number) => void;
}) {
  const safeMax = max > min ? max : min + 1;
  const clamped = Math.min(safeMax, Math.max(min, Number.isFinite(value) ? value : min));
  return (
    <Slider.Root
      className={`media-slider ${compact ? "compact" : ""} ${className}`}
      value={[clamped]}
      min={min}
      max={safeMax}
      step={step}
      disabled={disabled}
      onValueChange={([v]) => onChange(v)}
      onValueCommit={onCommit ? ([v]) => onCommit(v) : undefined}
    >
      <Slider.Track className="media-slider-track">
        <Slider.Range className="media-slider-range" />
      </Slider.Track>
      <Slider.Thumb className="media-slider-thumb" aria-label={label} />
    </Slider.Root>
  );
}

export function formatClock(seconds: number): string {
  if (!Number.isFinite(seconds) || seconds < 0) return "0:00";
  const total = Math.floor(seconds);
  const h = Math.floor(total / 3600);
  const m = Math.floor((total % 3600) / 60);
  const s = total % 60;
  if (h > 0) {
    return `${h}:${String(m).padStart(2, "0")}:${String(s).padStart(2, "0")}`;
  }
  return `${m}:${String(s).padStart(2, "0")}`;
}

export function scrollOffsetIn(el: HTMLElement | null, scroll: HTMLElement | null): number {
  if (!el || !scroll) return 0;
  return Math.max(
    0,
    Math.round(el.getBoundingClientRect().top - scroll.getBoundingClientRect().top + scroll.scrollTop),
  );
}

export function CenterEmptyCard({
  icon: Icon,
  accent,
  title,
  description,
  actions,
}: {
  icon: LucideIcon;
  accent: string;
  title: string;
  description: string;
  actions?: ReactNode;
}) {
  return (
    <div className="center-empty-wrap">
      <div className="center-empty-card">
        <div className={`center-empty-icon ${accent}`} aria-hidden="true">
          <Icon size={32} strokeWidth={1.65} />
        </div>
        <h2>{title}</h2>
        <p>{description}</p>
        {actions && <div className="center-empty-actions">{actions}</div>}
      </div>
    </div>
  );
}

/**
 * Raycast / Linear inspired global Command Palette built on cmdk.
 * Bound to Cmd+J / Ctrl+J (keeping Cmd+K / Ctrl+K focused on the top file search input).
 */
export function CommandPalette({
  open,
  close,
  hasKernel,
  theme,
  setTheme,
  onNavigate,
  onSearch,
  onOpenDialog,
}: {
  open: boolean;
  close: () => void;
  hasKernel: boolean;
  theme: Theme;
  setTheme: (t: Theme) => void;
  onNavigate: (view: string) => void;
  onSearch: (q: string) => void;
  onOpenDialog: (dialog: string) => void;
}) {
  const [input, setInput] = useState("");
  useEffect(() => {
    if (open) setInput("");
  }, [open]);

  if (!open) return null;

  const run = (fn: () => void) => {
    close();
    fn();
  };

  return (
    <Layer label="快捷命令" className="cmdk-dialog" close={close}>
      <Command className="cmdk-root" label="快捷命令">
        <div className="cmdk-head">
          <Search size={17} aria-hidden="true" />
          <Command.Input
            value={input}
            onValueChange={setInput}
            placeholder="跳转媒体中心、管理页面、切换外观或输入关键词搜文件…"
            autoFocus
          />
          <IconButton icon={X} label="关闭快捷命令" onClick={close} />
        </div>
        <Command.List className="cmdk-list">
          <Command.Empty className="cmdk-empty">
            {input.trim() ? (
              <button
                type="button"
                className="btn primary"
                onClick={() => run(() => onSearch(input.trim()))}
              >
                <Search size={15} aria-hidden="true" />
                搜索文件「{input.trim()}」
              </button>
            ) : (
              "没有匹配的命令"
            )}
          </Command.Empty>

          {input.trim() && (
            <Command.Group heading="全站检索">
              <Command.Item
                value={`search ${input.trim()}`}
                onSelect={() => run(() => onSearch(input.trim()))}
              >
                <Search size={16} aria-hidden="true" />
                <span>搜索文件「{input.trim()}」</span>
              </Command.Item>
            </Command.Group>
          )}

          <Command.Group heading="四大媒体中心">
            <Command.Item value="时光相册 photos 照片" onSelect={() => run(() => onNavigate("photos"))}>
              <Images size={16} className="cmdk-ico photos" aria-hidden="true" />
              <span>时光相册</span>
              <small>时间轴 · 群晖 Photos · EXIF</small>
            </Command.Item>
            <Command.Item value="视界影院 cinema movies 电影 剧集 动漫" onSelect={() => run(() => onNavigate("movies"))}>
              <Clapperboard size={16} className="cmdk-ico movies" aria-hidden="true" />
              <span>视界影院</span>
              <small>海报墙 · 选集 · NFO 与刮削</small>
            </Command.Item>
            <Command.Item value="音乐中心 music 歌曲 歌词" onSelect={() => run(() => onNavigate("music"))}>
              <Music2 size={16} className="cmdk-ico music" aria-hidden="true" />
              <span>音乐中心</span>
              <small>沉浸双语歌词 · 专辑 · 歌单</small>
            </Command.Item>
            <Command.Item value="图书中心 books 阅读 电子书 漫画" onSelect={() => run(() => onNavigate("books"))}>
              <BookOpen size={16} className="cmdk-ico books" aria-hidden="true" />
              <span>图书中心</span>
              <small>精装书架 · foliate-js · 书源</small>
            </Command.Item>
          </Command.Group>

          <Command.Group heading="文件与系统">
            <Command.Item value="全部文件 files 网盘" onSelect={() => run(() => onNavigate("files"))}>
              <Files size={16} aria-hidden="true" />
              <span>全部文件</span>
            </Command.Item>
            <Command.Item value="我的收藏 favorites" onSelect={() => run(() => onNavigate("favorites"))}>
              <Star size={16} aria-hidden="true" />
              <span>我的收藏</span>
            </Command.Item>
            <Command.Item value="传输任务 tasks 下载 上传" onSelect={() => run(() => onNavigate("tasks"))}>
              <ArrowDownUp size={16} aria-hidden="true" />
              <span>传输任务</span>
            </Command.Item>
            <Command.Item value="同步中心 sync" onSelect={() => run(() => onNavigate("sync"))}>
              <FolderSync size={16} aria-hidden="true" />
              <span>同步中心</span>
            </Command.Item>
            <Command.Item value="NAS 管理 群晖 dsm synology" onSelect={() => run(() => onNavigate("nas"))}>
              <HardDrive size={16} aria-hidden="true" />
              <span>NAS 管理</span>
            </Command.Item>
            <Command.Item value="离线下载 downloads aria2 qbittorrent" onSelect={() => run(() => onNavigate("downloads"))}>
              <CloudDownload size={16} aria-hidden="true" />
              <span>离线下载</span>
            </Command.Item>
            <Command.Item value="服务与诊断 system 挂载" onSelect={() => run(() => onNavigate("system"))}>
              <Activity size={16} aria-hidden="true" />
              <span>服务与诊断</span>
            </Command.Item>
            {hasKernel && (
              <Command.Item value="OpenList 后台管理 挂载" onSelect={() => run(() => onOpenDialog("openlist"))}>
                <Server size={16} aria-hidden="true" />
                <span>OpenList 后台管理</span>
              </Command.Item>
            )}
            <Command.Item value="切换站点 sites" onSelect={() => run(() => onOpenDialog("sites"))}>
              <Server size={16} aria-hidden="true" />
              <span>切换或添加站点</span>
            </Command.Item>
            <Command.Item value="偏好设置 settings" onSelect={() => run(() => onOpenDialog("settings"))}>
              <Settings size={16} aria-hidden="true" />
              <span>偏好设置</span>
            </Command.Item>
          </Command.Group>

          <Command.Group heading="外观主题">
            <Command.Item value="浅色模式 light" onSelect={() => run(() => setTheme("light"))}>
              <Sun size={16} aria-hidden="true" />
              <span>切换至浅色外观</span>
              {theme === "light" && <small>当前</small>}
            </Command.Item>
            <Command.Item value="深色模式 dark" onSelect={() => run(() => setTheme("dark"))}>
              <Moon size={16} aria-hidden="true" />
              <span>切换至深色外观</span>
              {theme === "dark" && <small>当前</small>}
            </Command.Item>
            <Command.Item value="跟随系统 system" onSelect={() => run(() => setTheme("system"))}>
              <Laptop size={16} aria-hidden="true" />
              <span>外观跟随系统</span>
              {theme === "system" && <small>当前</small>}
            </Command.Item>
          </Command.Group>
        </Command.List>
      </Command>
    </Layer>
  );
}
