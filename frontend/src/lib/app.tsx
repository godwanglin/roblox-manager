import { createContext, useCallback, useContext, useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { CircleCheck, CircleX, Info, X } from "lucide-react";
import { api, bypassCache, type Universe } from "./api";
import { useLocalState } from "./hooks";
import { isDiscord, legacyHashPage, navigate, routePath, useRoute, type Page } from "./router";
import { ICON, Modal } from "../components/ui";

type ToastTone = "success" | "danger" | "info";
type Toast = { id: number; tone: ToastTone; text: string };

type ConfirmOpts = {
  title: string;
  body?: ReactNode;
  confirmLabel: string;
  danger?: boolean;
  typeToConfirm?: string; // user must type this exact text first (for very destructive actions)
};

type Ctx = {
  universes: Universe[];
  universesError: string | null;
  universe: Universe | null;
  setUniverseId: (id: string) => void;
  reloadUniverses: () => void;
  page: Page;
  go: (p: Page) => void;
  refreshTick: number;
  refresh: () => void; // re-read the current page straight from Roblox, skipping the 5 min cache
  toast: (text: string, tone?: ToastTone) => void;
  confirm: (o: ConfirmOpts) => Promise<boolean>;
};

const AppCtx = createContext<Ctx | null>(null);

export function useApp(): Ctx {
  const c = useContext(AppCtx);
  if (!c) throw new Error("useApp outside AppProvider");
  return c;
}

export function gameName(u?: Universe | null): string {
  if (!u) return "-";
  return u.displayName ? u.displayName.replace(/^\[[^\]]*\]\s*/, "") : u.id; // drop "[FREE TITLE ...]" prefixes
}

// URL name of a game: "MOUNT HIHU" -> "mount-hihu". Falls back to the universe id.
export function slugOf(u: Universe): string {
  return gameName(u).toLowerCase().replace(/[^a-z0-9]+/g, "-").replace(/^-+|-+$/g, "") || u.id;
}

export function AppProvider({ children }: { children: ReactNode }) {
  const [universes, setUniverses] = useState<Universe[]>([]);
  const [universesError, setUniversesError] = useState<string | null>(null);
  const [selected, setSelected] = useLocalState<string>("hihu.dashboard.universe", "");
  const [tick, setTick] = useState(0);

  useEffect(() => {
    let alive = true;
    api<{ universes: Universe[] }>("/universes", { query: { refresh: tick > 0 ? 1 : undefined } })
      .then((r) => {
        if (!alive) return;
        setUniverses(r.universes ?? []);
        setUniversesError(null);
      })
      .catch((e: Error) => alive && setUniversesError(e.message));
    return () => {
      alive = false;
    };
  }, [tick]);

  // The URL decides the game. "/" or an unknown game falls back to the last one used, then HIHU.
  const route = useRoute();
  const universe = useMemo(
    () => isDiscord(route.page)
      ? universes.find((u) => u.id === selected) ?? universes[0] ?? null
      : universes.find((u) => slugOf(u) === route.slug || u.id === route.slug) ?? null,
    [universes, route.slug, route.page, selected],
  );
  const page: Page = route.page ?? "overview";

  useEffect(() => {
    if (!universes.length || isDiscord(route.page)) return;
    if (universe && route.page) {
      if (universe.id !== selected) setSelected(universe.id);
      if (slugOf(universe) !== route.slug) navigate(routePath(slugOf(universe), route.page), true); // /universe/<id>/.. -> slug
      return;
    }
    const target = universe ?? universes.find((u) => u.id === selected) ?? universes.find((u) => /hihu/i.test(u.displayName ?? "")) ?? universes[0];
    navigate(routePath(slugOf(target), route.page ?? legacyHashPage() ?? "overview"), true);
  }, [universes, universe, route.slug, route.page, selected, setSelected]);

  const go = useCallback((p: Page) => navigate(routePath(universe ? slugOf(universe) : "", p)), [universe]);
  const pick = useCallback((id: string) => {
    const u = universes.find((x) => x.id === id);
    if (u) navigate(routePath(slugOf(u), page));
  }, [universes, page]);

  const [refreshTick, setRefreshTick] = useState(0);
  const refresh = useCallback(() => {
    bypassCache();
    setTick((t) => t + 1);
    setRefreshTick((t) => t + 1);
  }, []);

  // toasts
  const [toasts, setToasts] = useState<Toast[]>([]);
  const nextId = useRef(1);
  const toast = useCallback((text: string, tone: ToastTone = "success") => {
    const id = nextId.current++;
    setToasts((t) => [...t.slice(-3), { id, tone, text }]);
    setTimeout(() => setToasts((t) => t.filter((x) => x.id !== id)), tone === "danger" ? 7000 : 4000);
  }, []);

  // confirm dialog
  const [pending, setPending] = useState<(ConfirmOpts & { resolve: (v: boolean) => void }) | null>(null);
  const [typed, setTyped] = useState("");
  const confirm = useCallback((o: ConfirmOpts) => new Promise<boolean>((resolve) => {
    setTyped("");
    setPending({ ...o, resolve });
  }), []);
  const close = (v: boolean) => {
    pending?.resolve(v);
    setPending(null);
  };
  const typedOk = !pending?.typeToConfirm || typed.trim() === pending.typeToConfirm;

  const value: Ctx = {
    universes,
    universesError,
    universe,
    setUniverseId: pick,
    reloadUniverses: () => setTick((t) => t + 1),
    page,
    go,
    refreshTick,
    refresh,
    toast,
    confirm,
  };

  return (
    <AppCtx.Provider value={value}>
      {children}

      <Modal
        open={!!pending}
        onClose={() => close(false)}
        title={pending?.title}
        footer={
          <>
            <button className="btn btn-ghost" onClick={() => close(false)}>Batal</button>
            <button className={`btn ${pending?.danger ? "btn-danger" : "btn-primary"}`} disabled={!typedOk} onClick={() => close(true)}>
              {pending?.confirmLabel}
            </button>
          </>
        }
      >
        <div className="space-y-3 text-fg-muted">
          {pending?.body}
          {pending?.typeToConfirm && (
            <div>
              <label className="label" htmlFor="confirm-type">
                Ketik <span className="font-medium text-fg">{pending.typeToConfirm}</span> untuk melanjutkan
              </label>
              <input id="confirm-type" className="input" value={typed} onChange={(e) => setTyped(e.target.value)} autoFocus />
            </div>
          )}
        </div>
      </Modal>

      <div className="pointer-events-none fixed right-4 bottom-4 z-[60] flex w-[min(380px,calc(100vw-2rem))] flex-col gap-2">
        {toasts.map((t) => {
          const Icon = t.tone === "success" ? CircleCheck : t.tone === "danger" ? CircleX : Info;
          const color = t.tone === "success" ? "text-success" : t.tone === "danger" ? "text-danger" : "text-info";
          return (
            <div key={t.id} className="pointer-events-auto flex items-start gap-3 rounded-control border border-line-strong bg-popover p-3.5 shadow-lg shadow-black/30">
              <Icon className={`mt-0.5 size-4 shrink-0 ${color}`} {...ICON} />
              <p className="min-w-0 flex-1 break-words text-fg">{t.text}</p>
              <button className="-m-1 text-fg-subtle hover:text-fg" onClick={() => setToasts((x) => x.filter((y) => y.id !== t.id))} aria-label="Tutup notifikasi">
                <X className="size-4" {...ICON} />
              </button>
            </div>
          );
        })}
      </div>
    </AppCtx.Provider>
  );
}
