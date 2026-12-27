import {
  useEffect,
  useLayoutEffect,
  useRef,
  useState,
  type ReactNode,
  type ButtonHTMLAttributes,
  type CSSProperties,
} from "react";
import { motion } from "motion/react";
import {
  CircleAlert,
  FolderOpen,
  LoaderCircle,
  X,
  type LucideIcon,
} from "lucide-react";
import { message } from "./api";

export function IconButton({
  icon: Icon,
  label,
  className = "",
  ...props
}: {
  icon: LucideIcon;
  label: string;
} & ButtonHTMLAttributes<HTMLButtonElement>) {
  return (
    <button
      type="button"
      aria-label={label}
      title={label}
      className={"icon " + className}
      {...props}
    >
      <Icon size={18} />
    </button>
  );
}
export function Spinner() {
  return <LoaderCircle size={20} className="spin" aria-label="正在载入" />;
}
export function Empty({
  error,
  children,
  retry,
  icon: Icon = FolderOpen,
}: {
  error?: unknown;
  children?: ReactNode;
  retry?: () => void;
  icon?: LucideIcon;
}) {
  const Symbol = error ? CircleAlert : Icon;
  return (
    <section className="empty">
      <Symbol size={43} strokeWidth={1.45} />
      {error ? <p role="alert">{message(error)}</p> : children}
      {retry && (
        <button className="btn" onClick={retry}>
          重新载入
        </button>
      )}
    </section>
  );
}
type LayerProps = {
  label: string;
  close: () => void;
  children: ReactNode;
  className?: string;
  style?: CSSProperties;
};
export function Layer({
  label,
  close,
  children,
  className = "",
  style,
}: LayerProps) {
  const ref = useRef<HTMLDialogElement>(null);
  useLayoutEffect(() => {
    const el = ref.current!;
    el.showModal();
    return () => el.close();
  }, []);
  return (
    <dialog
      ref={ref}
      className={className}
      style={style}
      aria-label={label}
      onCancel={(e) => {
        e.preventDefault();
        close();
      }}
      onClick={(e) => {
        if (e.target === e.currentTarget) close();
      }}
    >
      <motion.div
        className="surface"
        initial={{ opacity: 0, y: 7 }}
        animate={{ opacity: 1, y: 0 }}
        transition={{ duration: 0.16 }}
      >
        {children}
      </motion.div>
    </dialog>
  );
}
export function Modal(props: LayerProps) {
  return (
    <Layer {...props}>
      <div className="modal-title">
        <h2>{props.label}</h2>
        <IconButton label="关闭" icon={X} onClick={props.close} />
      </div>
      {props.children}
    </Layer>
  );
}
export function Menu({
  label,
  x,
  y,
  close,
  children,
}: {
  label: string;
  x: number;
  y: number;
  close: () => void;
  children: ReactNode;
}) {
  const ref = useRef<HTMLDivElement>(null);
  const [position, setPosition] = useState({ left: x, top: y });
  useLayoutEffect(() => {
    function fit() {
      const r = ref.current!.getBoundingClientRect();
      setPosition({
        left: Math.max(8, Math.min(x, window.innerWidth - r.width - 8)),
        top: Math.max(8, Math.min(y, window.innerHeight - r.height - 8)),
      });
    }
    fit();
    window.addEventListener("resize", fit);
    return () => window.removeEventListener("resize", fit);
  }, [x, y]);
  return (
    <Layer className="menu" label={label} close={close} style={position}>
      <div
        ref={ref}
        onKeyDown={(e) => {
          if (!["ArrowDown", "ArrowUp"].includes(e.key)) return;
          e.preventDefault();
          const buttons = Array.from(
            e.currentTarget.querySelectorAll("button"),
          );
          const i = buttons.indexOf(
            document.activeElement as HTMLButtonElement,
          );
          buttons[
            (i + buttons.length + (e.key === "ArrowDown" ? 1 : -1)) %
              buttons.length
          ]?.focus();
        }}
      >
        <div className="menu-name truncate">{label}</div>
        {children}
      </div>
    </Layer>
  );
}
export function Action({
  icon: Icon,
  children,
  onClick,
  danger = false,
}: {
  icon: LucideIcon;
  children: ReactNode;
  onClick: () => void;
  danger?: boolean;
}) {
  return (
    <button className={"action " + (danger ? "danger" : "")} onClick={onClick}>
      <Icon size={17} />
      {children}
    </button>
  );
}
export function usePreference<T>(key: string, initial: T) {
  const [v, set] = useState<T>(() => {
    try {
      return JSON.parse(localStorage.getItem(key) ?? "null") ?? initial;
    } catch {
      return initial;
    }
  });
  useEffect(() => {
    try {
      localStorage.setItem(key, JSON.stringify(v));
    } catch {
      /* WebView may disallow storage */
    }
  }, [key, v]);
  return [v, set] as const;
}
export function useNarrow() {
  const [narrow, set] = useState(
    () => matchMedia("(max-width: 720px)").matches,
  );
  useEffect(() => {
    const q = matchMedia("(max-width: 720px)");
    const fn = () => set(q.matches);
    q.addEventListener("change", fn);
    return () => q.removeEventListener("change", fn);
  }, []);
  return narrow;
}
export function bytes(value: string | null) {
  if (value === null) return "文件夹";
  let n = Number(value),
    i = 0;
  const units = ["B", "KB", "MB", "GB", "TB"];
  while (n >= 1024 && i < 4) {
    n /= 1024;
    i++;
  }
  return Number(n.toFixed(i ? 1 : 0)) + " " + units[i];
}
export const join = (dir: string, name: string) =>
  (dir === "/" ? "" : dir) + "/" + name;
export const parent = (path: string) =>
  path.slice(0, path.lastIndexOf("/")) || "/";
export const date = (raw: string | null) =>
  raw
    ? new Intl.DateTimeFormat("zh-CN", {
        year: "numeric",
        month: "2-digit",
        day: "2-digit",
      }).format(new Date(raw))
    : "—";
export const validName = (name: string) =>
  name.trim() !== "" &&
  !/[\\/\x00-\x1f]/.test(name) &&
  ![".", ".."].includes(name);
