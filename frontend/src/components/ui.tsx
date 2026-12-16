import { useEffect, useRef, type ReactNode } from "react";
import { CircleCheck, CircleX, Info, LoaderCircle, TriangleAlert, X, type LucideIcon } from "lucide-react";
import { initials } from "../lib/format";

export const ICON = { strokeWidth: 1.75, "aria-hidden": true } as const;

export function PageHead({ title, sub, actions }: { title: string; sub?: ReactNode; actions?: ReactNode }) {
  return (
    <div className="mb-6 flex flex-wrap items-end justify-between gap-4">
      <div className="min-w-0">
        <h1 className="font-serif text-[28px] leading-tight font-medium tracking-tight max-sm:text-2xl">{title}</h1>
        {sub && <p className="mt-1 text-fg-muted">{sub}</p>}
      </div>
      {actions && <div className="flex flex-wrap gap-2">{actions}</div>}
    </div>
  );
}

export function Card({ title, sub, actions, children, className = "", bodyClass = "" }: {
  title?: ReactNode;
  sub?: ReactNode;
  actions?: ReactNode;
  children?: ReactNode;
  className?: string;
  bodyClass?: string;
}) {
  return (
    <section className={`card min-w-0 ${className}`}>
      {(title || actions) && (
        <div className="mb-4 flex flex-wrap items-center justify-between gap-3">
          <div className="min-w-[min(100%,13rem)] flex-1">
            {title && <h3 className="card-title truncate">{title}</h3>}
            {sub && <p className="card-sub">{sub}</p>}
          </div>
          {actions && <div className="flex max-w-full shrink-0 items-center gap-1.5">{actions}</div>}
        </div>
      )}
      <div className={bodyClass}>{children}</div>
    </section>
  );
}

export function Kpi({ label, value, icon: Icon, foot }: { label: string; value: ReactNode; icon: LucideIcon; foot?: ReactNode }) {
  return (
    <div className="card">
      <div className="flex items-center justify-between text-[13px] text-fg-muted">
        {label}
        <span className="grid size-8 place-items-center rounded-control bg-surface-2">
          <Icon className="size-4" {...ICON} />
        </span>
      </div>
      <p className="mt-3.5 mb-1.5 truncate text-[26px] font-medium tracking-tight">{value}</p>
      {foot && <div className="flex items-center gap-1.5 text-[12.5px] text-fg-subtle">{foot}</div>}
    </div>
  );
}

export type Tone = "success" | "danger" | "warning" | "info" | "accent" | "neutral";
export function Pill({ tone = "neutral", icon: Icon, children }: { tone?: Tone; icon?: LucideIcon; children: ReactNode }) {
  return (
    <span className={`pill pill-${tone}`}>
      {Icon && <Icon className="size-3" {...ICON} />}
      {children}
    </span>
  );
}

export function Spinner({ className = "size-4" }: { className?: string }) {
  return <LoaderCircle className={`${className} animate-spin text-fg-subtle`} {...ICON} />;
}

export function Loading({ text = "Memuat data" }: { text?: string }) {
  return (
    <div className="flex items-center justify-center gap-2 py-10 text-fg-subtle">
      <Spinner /> {text}
    </div>
  );
}

const ALERT = {
  success: { icon: CircleCheck, box: "bg-success-soft", text: "text-success" },
  warning: { icon: TriangleAlert, box: "bg-warning-soft", text: "text-warning" },
  danger: { icon: CircleX, box: "bg-danger-soft", text: "text-danger" },
  info: { icon: Info, box: "bg-info-soft", text: "text-info" },
};

export function Alert({ tone = "danger", title, children, action }: { tone?: keyof typeof ALERT; title: string; children?: ReactNode; action?: ReactNode }) {
  const a = ALERT[tone];
  return (
    <div className={`flex gap-3 rounded-control border border-line p-3.5 text-sm ${a.box}`}>
      <a.icon className={`mt-0.5 size-4 shrink-0 ${a.text}`} {...ICON} />
      <div className="min-w-0 flex-1">
        <p className={`font-medium ${a.text}`}>{title}</p>
        {children && <div className="break-words text-fg-muted">{children}</div>}
      </div>
      {action}
    </div>
  );
}

export function Empty({ icon: Icon, title, text, action }: { icon: LucideIcon; title: string; text?: string; action?: ReactNode }) {
  return (
    <div className="flex flex-col items-center gap-2 py-12 text-center">
      <span className="grid size-12 place-items-center rounded-full bg-surface-2 text-fg-subtle">
        <Icon className="size-6" {...ICON} />
      </span>
      <p className="font-medium">{title}</p>
      {text && <p className="max-w-xs text-sm text-fg-subtle">{text}</p>}
      {action && <div className="mt-2">{action}</div>}
    </div>
  );
}

export function Segmented<T extends string>({ value, options, onChange }: { value: T; options: { value: T; label: string }[]; onChange: (v: T) => void }) {
  return (
    <div className="flex rounded-control border border-line bg-canvas p-[3px]">
      {options.map((o) => (
        <button
          key={o.value}
          type="button"
          onClick={() => onChange(o.value)}
          className={`rounded-md px-2.5 py-1 text-[12.5px] transition-colors duration-150 ${o.value === value ? "bg-surface-2 text-fg" : "text-fg-subtle hover:text-fg"}`}
        >
          {o.label}
        </button>
      ))}
    </div>
  );
}

export function Avatar({ name, src, size = "size-7" }: { name: string; src?: string; size?: string }) {
  if (src) return <img src={src} alt="" className={`${size} shrink-0 rounded-full bg-surface-2 object-cover`} />;
  return <span className={`${size} grid shrink-0 place-items-center rounded-full bg-surface-2 text-[11px] font-medium text-fg`}>{initials(name)}</span>;
}

export function Modal({ open, onClose, title, sub, children, footer, wide }: {
  open: boolean;
  onClose: () => void;
  title: ReactNode;
  sub?: ReactNode;
  children: ReactNode;
  footer?: ReactNode;
  wide?: boolean;
}) {
  const ref = useRef<HTMLDivElement>(null);
  useEffect(() => {
    const dialog = ref.current;
    if (open && dialog && !dialog.contains(document.activeElement)) dialog.focus();
  }, [open]);
  useEffect(() => {
    if (!open) return;
    const onKey = (e: KeyboardEvent) => e.key === "Escape" && onClose();
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [open, onClose]);
  if (!open) return null;
  return (
    <div className="fixed inset-0 z-50 flex items-start justify-center overflow-y-auto bg-overlay p-4 pt-[8vh]" onMouseDown={(e) => e.target === e.currentTarget && onClose()}>
      <div
        ref={ref}
        tabIndex={-1}
        role="dialog"
        aria-modal="true"
        className={`w-full ${wide ? "max-w-3xl" : "max-w-md"} rounded-card border border-line-strong bg-popover shadow-lg shadow-black/30 outline-none`}
      >
        <div className="flex items-start justify-between gap-3 border-b border-line px-5 py-4">
          <div className="min-w-0">
            <h2 className="text-[15px] font-medium break-words">{title}</h2>
            {sub && <p className="mt-0.5 text-[12.5px] break-words text-fg-subtle">{sub}</p>}
          </div>
          <button className="icon-btn -mt-1 -mr-2" onClick={onClose} aria-label="Tutup">
            <X className="size-[18px]" {...ICON} />
          </button>
        </div>
        <div className="px-5 py-4">{children}</div>
        {footer && <div className="flex flex-wrap justify-end gap-2 border-t border-line px-5 py-3.5">{footer}</div>}
      </div>
    </div>
  );
}

export function Field({ label, htmlFor, hint, children }: { label: string; htmlFor?: string; hint?: ReactNode; children: ReactNode }) {
  return (
    <div>
      <label className="label" htmlFor={htmlFor}>{label}</label>
      {children}
      {hint && <p className="mt-1.5 text-xs text-fg-subtle">{hint}</p>}
    </div>
  );
}

export function Table({ head, children, minWidth = "min-w-[640px]" }: { head: ReactNode; children: ReactNode; minWidth?: string }) {
  return (
    <div className="-mx-5 -mb-5 overflow-x-auto">
      <table className={`w-full border-collapse ${minWidth}`}>
        <thead>
          <tr className="border-y border-line">{head}</tr>
        </thead>
        <tbody>{children}</tbody>
      </table>
    </div>
  );
}
