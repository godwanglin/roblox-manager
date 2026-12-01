import { useState } from "react";
import { ChevronRight, CircleCheck, Database, FileJson, Search, ShieldBan, Trophy, UserRound } from "lucide-react";
import { api, ApiError, type Ban, type DataStore, type EntryRef, type OrderedEntry, type RobloxUser } from "../lib/api";
import { gameName, useApp } from "../lib/app";
import { duration, num } from "../lib/format";
import { EntryModal, type EntryTarget } from "../components/EntryModal";
import { Alert, Avatar, Card, Empty, ICON, PageHead, Pill, Spinner } from "../components/ui";

type Found = { store: string; scope: string; key: string };
type Scan = { done: number; total: number; found: Found[]; errors: string[] };

const SUMMIT_STORE = "SkyfallSummits_v1";

export function Players() {
  const { universe } = useApp();
  const u = universe?.id ?? "";
  const [q, setQ] = useState("");
  const [user, setUser] = useState<RobloxUser | null>(null);
  const [err, setErr] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const [scan, setScan] = useState<Scan | null>(null);
  const [ban, setBan] = useState<Ban | null | "none">(null);
  const [summit, setSummit] = useState<number | null | "none">(null);
  const [open, setOpen] = useState<EntryTarget | null>(null);

  const search = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!q.trim() || !u) return;
    setBusy(true);
    setErr(null);
    setUser(null);
    setScan(null);
    setBan(null);
    setSummit(null);
    try {
      const found = await api<RobloxUser>("/users/lookup", { query: { q: q.trim() } });
      setUser(found);
      const id = String(found.id);
      api<Ban>(`/universes/${u}/bans/${id}`).then(setBan).catch(() => setBan("none"));
      api<OrderedEntry>(`/universes/${u}/ordered/${SUMMIT_STORE}/entry`, { query: { key: id } })
        .then((o) => setSummit(Number(o.value)))
        .catch(() => setSummit("none"));
      await scanStores(u, id, setScan);
    } catch (e) {
      setErr((e as Error).message);
    } finally {
      setBusy(false);
    }
  };

  const banned = ban && ban !== "none" && ban.gameJoinRestriction?.active;

  return (
    <>
      <PageHead title="Cari pemain" sub={`Cari semua data milik satu pemain di ${gameName(universe)}.`} />
      <Card className="mb-4">
        <form onSubmit={search} className="flex gap-2 max-sm:flex-col">
          <label className="flex h-9 flex-1 items-center gap-2 rounded-control border border-line bg-canvas px-3 text-fg-subtle focus-within:border-line-strong">
            <Search className="size-4 shrink-0" {...ICON} />
            <input className="min-w-0 flex-1 bg-transparent text-fg outline-none placeholder:text-fg-subtle" placeholder="Username atau user ID, misalnya builderman" value={q} onChange={(e) => setQ(e.target.value)} aria-label="Username atau user ID" />
          </label>
          <button className="btn btn-primary" disabled={busy || !q.trim()}>{busy ? <Spinner /> : <Search className="size-4" {...ICON} />}Cari pemain</button>
        </form>
        <p className="mt-2 text-xs text-fg-subtle">Data dicari dari awalan key yang dipakai tiap store (misalnya u_, b_, vip_ diikuti user ID).</p>
      </Card>

      {err && <div className="mb-4"><Alert title="Pemain tidak ditemukan">{err}</Alert></div>}

      {user && (
        <div className="grid grid-cols-[minmax(0,1fr)_minmax(0,2fr)] gap-4 max-xl:grid-cols-1">
          <Card>
            <div className="flex items-center gap-3">
              <Avatar name={user.displayName} src={user.headshot} size="size-14" />
              <div className="min-w-0">
                <p className="truncate text-[17px] font-medium">{user.displayName}</p>
                <p className="truncate text-fg-subtle">@{user.name} · {user.id}</p>
              </div>
            </div>
            <div className="mt-5 space-y-2.5">
              <Row icon={ShieldBan} label="Status ban">
                {ban === null ? <Spinner /> : banned ? (
                  <Pill tone="danger">Dibanned · {duration((ban as Ban).gameJoinRestriction?.duration)}</Pill>
                ) : <Pill tone="success" icon={CircleCheck}>Tidak dibanned</Pill>}
              </Row>
              <Row icon={Trophy} label="Summit global">
                {summit === null ? <Spinner /> : summit === "none" ? <span className="text-fg-subtle">Tidak ada</span> : <span className="tabular-nums text-fg">{num(summit)}</span>}
              </Row>
              <Row icon={Database} label="Entry ditemukan">
                {scan ? <span className="tabular-nums text-fg">{num(scan.found.length)}</span> : <Spinner />}
              </Row>
            </div>
            {banned && (ban as Ban).gameJoinRestriction?.displayReason && (
              <p className="mt-4 rounded-control bg-canvas p-3 text-[13px] text-fg-muted">Alasan: {(ban as Ban).gameJoinRestriction?.displayReason}</p>
            )}
          </Card>

          <Card title="Data pemain" sub={scan ? (scan.done < scan.total ? `Memeriksa store ${scan.done} dari ${scan.total}` : `${scan.total} store diperiksa`) : "Memeriksa store"}>
            {scan && scan.done < scan.total && (
              <div className="mb-4 h-1.5 overflow-hidden rounded-full bg-surface-2">
                <div className="h-full rounded-full bg-accent transition-[width] duration-300" style={{ width: `${(scan.done / Math.max(scan.total, 1)) * 100}%` }} />
              </div>
            )}
            {scan?.errors.length ? <div className="mb-3"><Alert tone="warning" title="Sebagian store gagal diperiksa">{scan.errors.slice(0, 3).join(" · ")}</Alert></div> : null}
            {scan?.found.length ? (
              <ul className="divide-y divide-line rounded-control border border-line">
                {scan.found.map((f) => (
                  <li key={f.store + f.scope + f.key}>
                    <button onClick={() => setOpen({ universe: u, ...f })} className="flex w-full items-center gap-3 px-3.5 py-2.5 text-left transition-colors hover:bg-hover">
                      <FileJson className="size-4 shrink-0 text-fg-subtle" {...ICON} />
                      <span className="min-w-0 flex-1">
                        <span className="block truncate text-fg">{f.store}</span>
                        <span className="block truncate font-mono text-xs text-fg-subtle">{f.scope !== "global" ? f.scope + " / " : ""}{f.key}</span>
                      </span>
                      <ChevronRight className="size-4 text-fg-subtle" {...ICON} />
                    </button>
                  </li>
                ))}
              </ul>
            ) : scan && scan.done >= scan.total ? (
              <Empty icon={UserRound} title="Tidak ada data" text="Pemain ini belum punya data tersimpan di game ini." />
            ) : null}
          </Card>
        </div>
      )}
      <EntryModal target={open} onClose={() => setOpen(null)} />
    </>
  );
}

function Row({ icon: Icon, label, children }: { icon: typeof Database; label: string; children: React.ReactNode }) {
  return (
    <div className="flex items-center justify-between gap-3 rounded-control bg-canvas px-3 py-2.5">
      <span className="flex items-center gap-2 text-fg-muted"><Icon className="size-4" {...ICON} />{label}</span>
      {children}
    </div>
  );
}

// For every store: read one page of keys, learn the prefixes used before a numeric id
// ("u_123" -> "u_", "123" -> ""), then GET <prefix><userId> for each prefix.
async function scanStores(u: string, id: string, set: (s: Scan) => void) {
  const stores = (await api<{ dataStores: DataStore[] }>(`/universes/${u}/datastores`)).dataStores.filter((s) => !s.id.startsWith("__"));
  const state: Scan = { done: 0, total: stores.length, found: [], errors: [] };
  set({ ...state });
  const queue = [...stores];
  const worker = async () => {
    for (let s = queue.shift(); s; s = queue.shift()) {
      const base = `/universes/${u}/datastores/${encodeURIComponent(s.id)}`;
      try {
        const page = await api<{ entries: EntryRef[] }>(base + "/entries", { query: { pageSize: 100 } });
        const combos = new Map<string, { scope: string; prefix: string }>();
        for (const e of page.entries) {
          const m = /^(.*?)(\d{5,})$/.exec(e.key);
          if (m && m[1].length <= 12) combos.set(e.scope + "|" + m[1], { scope: e.scope, prefix: m[1] });
        }
        for (const { scope, prefix } of combos.values()) {
          const key = prefix + id;
          try {
            await api(base + "/entry", { query: { key, scope } });
            state.found.push({ store: s.id, scope, key });
          } catch (e) {
            if (!(e instanceof ApiError && e.status === 404)) state.errors.push(`${s.id}: ${(e as Error).message}`);
          }
        }
      } catch (e) {
        state.errors.push(`${s.id}: ${(e as Error).message}`);
      }
      state.done++;
      set({ ...state, found: [...state.found] });
    }
  };
  await Promise.all([worker(), worker(), worker()]);
}
