import { useEffect, useRef, useState, type ReactNode } from "react";
import {
  Archive, Blocks, Bot, Check, ChevronDown, Database, Gamepad2, History, Image, LayoutDashboard, LogOut, PanelLeft,
  Headphones, Megaphone, Music, RefreshCw, Search, Server, Settings, ShieldBan, Ticket, Trophy, Video, type LucideIcon,
} from "lucide-react";
import { gameName, slugOf, useApp } from "../lib/app";
import { isDiscord, routePath, type Page } from "../lib/router";
import { ICON } from "./ui";

export type { Page } from "../lib/router";

const NAV: { page: Page; label: string; icon: LucideIcon }[] = [
  { page: "overview", label: "Ringkasan", icon: LayoutDashboard },
  { page: "servers", label: "Server & pemain", icon: Server },
  { page: "players", label: "Cari pemain", icon: Search },
  { page: "datastores", label: "Data store", icon: Database },
  { page: "leaderboard", label: "Leaderboard", icon: Trophy },
  { page: "bans", label: "Ban", icon: ShieldBan },
  { page: "backups", label: "Backup", icon: Archive },
  { page: "streamers", label: "Streamer", icon: Video },
];
const NAV2: { page: Page; label: string; icon: LucideIcon }[] = [
  { page: "discord", label: "Discord", icon: Bot },
  { page: "apps", label: "Apps", icon: Blocks },
  { page: "ticket", label: "Ticket", icon: Ticket },
  { page: "eclipse", label: "Eclipse Music", icon: Headphones },
  { page: "music", label: "Upload Music", icon: Music },
  { page: "images", label: "Upload Gambar", icon: Image },
  { page: "live", label: "Pengumuman", icon: Megaphone },
  { page: "audit", label: "Log aktivitas", icon: History },
  { page: "settings", label: "Pengaturan", icon: Settings },
];

export function Layout({ onLogout, children }: { onLogout: () => void; children: ReactNode }) {
  const { page, go, universe, refresh, universesError } = useApp();
  const [collapsed, setCollapsed] = useState(false);
  const [mobileOpen, setMobileOpen] = useState(false);
  const isMobile = () => window.matchMedia("(max-width: 767px)").matches;

  const nav = (items: typeof NAV) =>
    items.map((n) => (
      <a
        key={n.page}
        href={routePath(universe ? slugOf(universe) : "", n.page)}
        onClick={(e) => {
          if (e.metaKey || e.ctrlKey || e.shiftKey || e.button !== 0) return; // let the browser open a new tab
          e.preventDefault();
          go(n.page);
          setMobileOpen(false);
        }}
        className={`nav-item ${page === n.page ? "is-active" : ""} ${collapsed ? "md:justify-center" : ""}`}
        title={collapsed ? n.label : undefined}
      >
        <n.icon className="size-[18px] shrink-0" {...ICON} />
        <span className={collapsed ? "md:hidden" : ""}>{n.label}</span>
      </a>
    ));

  return (
    <div className="flex min-h-screen">
      <aside
        className={`fixed inset-y-0 left-0 z-40 flex w-sidebar flex-col overflow-y-auto border-r border-line bg-sidebar px-3 py-3.5 transition-[width,transform] duration-200
          ${collapsed ? "md:w-sidebar-collapsed" : ""} ${mobileOpen ? "max-md:translate-x-0" : "max-md:-translate-x-full"}`}
      >
        <div className={`flex items-center gap-2.5 overflow-hidden px-2 pt-1.5 pb-4 ${collapsed ? "md:justify-center" : ""}`}>
          <div className="grid size-[30px] shrink-0 place-items-center rounded-control bg-accent font-serif text-[17px] font-medium text-fg-inverse">H</div>
          <span className={`font-serif text-lg font-medium whitespace-nowrap ${collapsed ? "md:hidden" : ""}`}>HIHU Dashboard</span>
        </div>

        <nav className="flex flex-col gap-0.5">{nav(NAV)}</nav>
        <p className={`px-2.5 pt-3.5 pb-1.5 text-[11.5px] text-fg-subtle ${collapsed ? "md:hidden" : ""}`}>Lainnya</p>
        <nav className="flex flex-col gap-0.5">{nav(NAV2)}</nav>

        <div className="mt-auto border-t border-line pt-3">
          <button onClick={onLogout} className={`nav-item w-full ${collapsed ? "md:justify-center" : ""}`} title="Keluar">
            <LogOut className="size-[18px] shrink-0" {...ICON} />
            <span className={collapsed ? "md:hidden" : ""}>Keluar</span>
          </button>
        </div>
      </aside>

      <div
        onClick={() => setMobileOpen(false)}
        className={`fixed inset-0 z-30 bg-overlay transition-opacity md:hidden ${mobileOpen ? "opacity-100" : "pointer-events-none opacity-0"}`}
      />

      <main className={`min-w-0 flex-1 transition-[margin] duration-200 max-md:ml-0 ${collapsed ? "md:ml-sidebar-collapsed" : "md:ml-sidebar"}`}>
        <header className="sticky top-0 z-20 flex items-center gap-3 border-b border-line bg-canvas/85 px-7 py-3 backdrop-blur max-md:px-4">
          <button
            className="icon-btn"
            aria-label="Buka/tutup sidebar"
            onClick={() => (isMobile() ? setMobileOpen((v) => !v) : setCollapsed((v) => !v))}
          >
            <PanelLeft className="size-[18px]" {...ICON} />
          </button>
          {isDiscord(page) ? <span className="font-medium">{page === "eclipse" ? "Eclipse Music" : "Eclipse Warden"}</span> : <GamePicker />}
          <div className="ml-auto flex items-center gap-2">
            {universesError && <span className="pill pill-danger max-sm:hidden">Backend error</span>}
            <button className="btn btn-ghost btn-sm" onClick={refresh} title={isDiscord(page) ? "Muat ulang dari Discord" : "Ambil ulang dari Roblox. Data biasa disimpan 5 menit supaya kuota DataStore aman."}>
              <RefreshCw className="size-4" {...ICON} />
              <span className="max-sm:hidden">Muat ulang</span>
            </button>
          </div>
        </header>
        <div className="mx-auto max-w-[1320px] p-7 max-md:px-4 max-md:py-5">{children}</div>
      </main>
    </div>
  );
}

function GamePicker() {
  const { universes, universe, setUniverseId } = useApp();
  const [open, setOpen] = useState(false);
  const ref = useRef<HTMLDivElement>(null);
  useEffect(() => {
    if (!open) return;
    const on = (e: MouseEvent) => !ref.current?.contains(e.target as Node) && setOpen(false);
    window.addEventListener("mousedown", on);
    return () => window.removeEventListener("mousedown", on);
  }, [open]);

  return (
    <div className="relative min-w-0" ref={ref}>
      <button
        onClick={() => setOpen((v) => !v)}
        className="flex h-[38px] max-w-[min(300px,100%)] items-center gap-2 rounded-control border border-line bg-surface px-3 text-fg transition-colors duration-150 hover:border-line-strong"
        aria-haspopup="listbox"
        aria-expanded={open}
      >
        <Gamepad2 className="size-4 shrink-0 text-fg-subtle" {...ICON} />
        <span className="truncate">{universe ? gameName(universe) : "Pilih game"}</span>
        <ChevronDown className="size-4 shrink-0 text-fg-subtle" {...ICON} />
      </button>
      {open && (
        <div className="absolute top-full left-0 mt-1.5 min-w-64 rounded-control border border-line-strong bg-popover p-1 shadow-lg shadow-black/30" role="listbox">
          {universes.map((u) => (
            <button
              key={u.id}
              role="option"
              aria-selected={u.id === universe?.id}
              onClick={() => {
                setUniverseId(u.id);
                setOpen(false);
              }}
              className="flex w-full items-center gap-2.5 rounded-md px-2.5 py-2 text-left text-fg-muted hover:bg-hover hover:text-fg"
            >
              <span className="min-w-0 flex-1">
                <span className="block truncate text-fg">{gameName(u)}</span>
                <span className="block text-xs text-fg-subtle">Universe {u.id}</span>
              </span>
              {u.id === universe?.id && <Check className="size-4 text-accent" {...ICON} />}
            </button>
          ))}
          {!universes.length && <p className="px-2.5 py-2 text-fg-subtle">Belum ada game.</p>}
        </div>
      )}
    </div>
  );
}
