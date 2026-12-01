import { useEffect, useMemo, useState } from "react";
import { ChevronDown, Lock, Power, RotateCw, Search, Server, Users } from "lucide-react";
import { api, ApiError, type LiveServer, type RobloxUser, type ServersResp } from "../lib/api";
import { gameName, useApp } from "../lib/app";
import { useInterval } from "../lib/hooks";
import { num, uptime } from "../lib/format";
import { Alert, Avatar, Card, Empty, ICON, Kpi, Loading, PageHead, Pill, Spinner } from "../components/ui";

const AUTO_REFRESH = 20_000;

// Shown when the Open Cloud key lacks the scopes the live features need.
export function ScopeHint({ error }: { error: string }) {
  return (
    <Alert tone="warning" title="API key belum punya izin untuk fitur live">
      <p>{error}</p>
      <p className="mt-2">
        Buka Creator Hub, lalu API Keys, edit OpenCloudKey, dan tambahkan izin berikut untuk ketiga game:
        <span className="mt-1 block font-mono text-[12.5px] text-fg">memory-store.sorted-map: read</span>
        <span className="block font-mono text-[12.5px] text-fg">universe-messaging-service: publish</span>
      </p>
      <p className="mt-2">Key tetap sama, jadi .env tidak perlu diubah. Setelah disimpan, tekan Muat ulang.</p>
    </Alert>
  );
}

export function Servers() {
  const { universe, toast, confirm } = useApp();
  const u = universe?.id ?? "";
  const name = gameName(universe);
  const [data, setData] = useState<ServersResp | null>(null);
  const [error, setError] = useState<{ status: number; msg: string } | null>(null);
  const [loading, setLoading] = useState(true);
  const [busy, setBusy] = useState(false);
  const [filter, setFilter] = useState("");
  const [open, setOpen] = useState<Record<string, boolean>>({});
  const [faces, setFaces] = useState<Record<string, RobloxUser>>({});

  const load = async () => {
    setLoading(true);
    try {
      const r = await api<ServersResp>(`/universes/${u}/servers`, { query: { ping: 1 } });
      setData(r);
      setError(r.listError ? { status: r.listStatus ?? 0, msg: r.listError } : null);
    } catch (e) {
      setError({ status: e instanceof ApiError ? e.status : 0, msg: (e as Error).message });
    } finally {
      setLoading(false);
    }
  };

  // eslint-disable-next-line react-hooks/exhaustive-deps
  useEffect(() => { load(); }, [u]);
  useInterval(() => { if (!busy && !document.hidden) load(); }, error ? null : AUTO_REFRESH);

  // avatars for the visible players (names already come from the game)
  useEffect(() => {
    const ids = [...new Set((data?.servers ?? []).flatMap((s) => s.players.map((p) => String(p.id))))].filter((id) => !faces[id]).slice(0, 100);
    if (!ids.length) return;
    api<{ users: RobloxUser[] }>("/users/batch", { query: { ids: ids.join(",") } })
      .then((r) => setFaces((f) => ({ ...f, ...Object.fromEntries(r.users.map((x) => [String(x.id), x])) })))
      .catch(() => {});
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [data]);

  const listed = !!data && !error; // false while the server list could not be read
  const servers = data?.servers ?? [];
  const f = filter.trim().toLowerCase();
  const shown = useMemo(
    () => (f ? servers.filter((s) => s.job.toLowerCase().includes(f) || s.players.some((p) => p.name.toLowerCase().includes(f) || p.displayName.toLowerCase().includes(f) || String(p.id) === f)) : servers),
    [servers, f],
  );
  const inServers = servers.reduce((n, s) => n + s.count, 0);
  const outdated = servers.filter((s) => s.outdated && !s.private).length;

  const command = async (op: "Shutdown" | "Restart", mode: "One" | "All" | "Outdated", s?: LiveServer) => {
    const word = op === "Restart" ? "restart" : "shutdown";
    const target = mode === "One" ? `server ${s!.job.slice(0, 8)} (${s!.count} pemain)` : mode === "Outdated" ? `${outdated} server versi lama` : op === "Shutdown" ? "SEMUA server, termasuk private" : "semua server publik";
    const ok = await confirm({
      title: `${op === "Restart" ? "Restart" : "Shutdown"} ${target}?`,
      body: (
        <p>
          Server menjalankan hitung mundur dan menampilkan banner ke pemain dulu.{" "}
          {op === "Restart" ? "Data disimpan, lalu pemain dipindah otomatis ke server baru." : "Data disimpan, lalu pemain dikeluarkan dan harus join ulang."}
        </p>
      ),
      confirmLabel: op === "Restart" ? "Restart server" : "Shutdown server",
      danger: true,
      typeToConfirm: mode === "One" ? undefined : word,
    });
    if (!ok) return;
    setBusy(true);
    try {
      await api(`/universes/${u}/servers/command`, { method: "POST", body: { op, mode, job: s?.job ?? "" }, confirm: true });
      toast(`Perintah ${word} terkirim. Server mulai hitung mundur.`);
      setTimeout(load, 4000);
    } catch (e) {
      toast((e as Error).message, "danger");
    } finally {
      setBusy(false);
    }
  };

  const scopeError = error && error.status === 403;

  return (
    <>
      <PageHead
        title="Server & pemain"
        sub={`Server ${name} yang sedang jalan, dibaca langsung dari game. Diperbarui tiap 20 detik.`}
        actions={
          <>
            <button className="btn btn-ghost" disabled={loading} onClick={load}>{loading ? <Spinner /> : <RotateCw className="size-4" {...ICON} />}Perbarui</button>
            <button className="btn btn-ghost" disabled={busy || !outdated} onClick={() => command("Restart", "Outdated")}><RotateCw className="size-4" {...ICON} />Restart versi lama</button>
            <button className="btn btn-danger" disabled={busy || !servers.length} onClick={() => command("Shutdown", "All")}><Power className="size-4" {...ICON} />Shutdown semua</button>
          </>
        }
      />

      {error && (
        <div className="mb-4">
          {scopeError ? <ScopeHint error="Roblox menolak membaca daftar server (Scope not authorized)." /> : <Alert title="Gagal memuat server">{error.msg}</Alert>}
        </div>
      )}
      {data?.pingError && !error && (
        <div className="mb-4">
          <ScopeHint error="Daftar server tidak bisa diperbarui karena dashboard belum boleh mengirim pesan ke server." />
        </div>
      )}

      {listed && data?.publicServers !== undefined && data.publicServers > servers.filter((s) => !s.private).length && (
        <div className="mb-4">
          <Alert tone="warning" title={`${data.publicServers - servers.filter((s) => !s.private).length} server publik tidak membalas`}>
            Roblox melihat {data.publicServers} server publik, tapi hanya {servers.filter((s) => !s.private).length} yang membalas dashboard. Server yang tidak membalas
            kemungkinan masih memakai versi game lama (sebelum dukungan dashboard). Setelah publish, server itu muncul begitu di-restart atau diganti server baru.
          </Alert>
        </div>
      )}

      <section className="mb-4 grid grid-cols-4 gap-4 max-xl:grid-cols-2 max-sm:grid-cols-1">
        <Kpi label="Pemain online" value={data?.playing !== undefined ? num(data.playing) : "-"} icon={Users} foot="angka publik Roblox" />
        <Kpi label="Server aktif" value={listed ? num(servers.length) : "-"} icon={Server} foot={listed ? `${num(inServers)} pemain terbaca${data?.publicServers !== undefined ? `, Roblox: ${data.publicServers} publik` : ""}` : "menunggu data"} />
        <Kpi label="Versi terbaru" value={data?.latest ? `v${data.latest}` : "-"} icon={RotateCw} foot={!listed ? "menunggu data" : outdated ? `${outdated} server versi lama` : "semua server terbaru"} />
        <Kpi label="Server private" value={listed ? num(servers.filter((s) => s.private).length) : "-"} icon={Lock} foot="VIP server" />
      </section>

      <Card
        title="Daftar server"
        sub={listed ? `${shown.length} dari ${servers.length} server` : undefined}
        actions={
          <label className="flex h-9 w-60 items-center gap-2 rounded-control border border-line bg-canvas px-3 text-fg-subtle focus-within:border-line-strong max-sm:w-full">
            <Search className="size-4 shrink-0" {...ICON} />
            <input className="min-w-0 flex-1 bg-transparent text-fg outline-none placeholder:text-fg-subtle" placeholder="Cari pemain atau job ID" value={filter} onChange={(e) => setFilter(e.target.value)} aria-label="Cari pemain atau job ID" />
          </label>
        }
      >
        {!data && loading ? <Loading text="Menghubungi server game, sekitar 3 detik" /> : shown.length ? (
          <ul className="divide-y divide-line rounded-control border border-line">
            {shown.map((s) => {
              const isOpen = open[s.job] ?? !!f;
              const now = data?.now ?? Date.now() / 1000;
              return (
                <li key={s.job}>
                  <div className="flex flex-wrap items-center gap-x-4 gap-y-2 px-4 py-3">
                    <button className="flex min-w-0 flex-1 items-center gap-3 text-left" onClick={() => setOpen((o) => ({ ...o, [s.job]: !isOpen }))} aria-expanded={isOpen}>
                      <ChevronDown className={`size-4 shrink-0 text-fg-subtle transition-transform ${isOpen ? "" : "-rotate-90"}`} {...ICON} />
                      <span className="min-w-0">
                        <span className="flex flex-wrap items-center gap-2">
                          <span className="font-mono text-[13px] text-fg">{s.job.slice(0, 8)}</span>
                          {s.private && <Pill tone="info" icon={Lock}>Private</Pill>}
                          {s.outdated && <Pill tone="warning">Versi lama</Pill>}
                          {s.closing && <Pill tone="danger">{s.closing === "Restart" ? "Sedang restart" : "Sedang shutdown"}</Pill>}
                        </span>
                        <span className="mt-0.5 block text-xs text-fg-subtle">v{s.version} · jalan {uptime(now - s.startedAt)}</span>
                      </span>
                    </button>
                    <div className="flex w-40 items-center gap-2.5 max-sm:w-full">
                      <div className="h-1.5 flex-1 overflow-hidden rounded-full bg-surface-2">
                        <div className="h-full rounded-full bg-accent" style={{ width: `${Math.min(100, (s.count / Math.max(s.max, 1)) * 100)}%` }} />
                      </div>
                      <span className="w-12 text-right text-[13px] tabular-nums text-fg">{s.count}/{s.max}</span>
                    </div>
                    <div className="flex gap-1.5">
                      <button className="btn btn-ghost btn-sm" disabled={busy || !!s.closing} onClick={() => command("Restart", "One", s)}><RotateCw className="size-4" {...ICON} />Restart</button>
                      <button className="btn btn-ghost btn-sm" disabled={busy || !!s.closing} onClick={() => command("Shutdown", "One", s)}><Power className="size-4" {...ICON} />Shutdown</button>
                    </div>
                  </div>
                  {isOpen && (
                    <div className="border-t border-line bg-canvas px-4 py-3">
                      {s.players.length ? (
                        <ul className="grid grid-cols-3 gap-2 max-xl:grid-cols-2 max-sm:grid-cols-1">
                          {s.players.map((p) => (
                            <li key={p.id} className="flex min-w-0 items-center gap-2.5">
                              <Avatar name={p.displayName} src={faces[String(p.id)]?.headshot} />
                              <span className="min-w-0">
                                <span className="block truncate text-fg">{p.displayName}</span>
                                <span className="block truncate text-xs text-fg-subtle">@{p.name} · {p.id}</span>
                              </span>
                            </li>
                          ))}
                        </ul>
                      ) : <p className="text-fg-subtle">Tidak ada pemain.</p>}
                      <p className="mt-3 font-mono text-[11.5px] break-all text-fg-subtle">Job {s.job}</p>
                    </div>
                  )}
                </li>
              );
            })}
          </ul>
        ) : error ? null : (
          <Empty icon={Server} title={f ? "Tidak ada yang cocok" : "Tidak ada server aktif"} text={f ? "Coba nama pemain lain." : "Belum ada pemain, atau server belum membalas. Coba Perbarui."} />
        )}
      </Card>
    </>
  );
}
