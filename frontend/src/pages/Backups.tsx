import { useState } from "react";
import { Archive, ArrowLeft, ChevronRight, Database, Download, Eye, FileJson, Play, RotateCcw, Search, Square, Trophy } from "lucide-react";
import { api, apiBlob, type BackupLine, type Job, type Manifest, type Snapshot } from "../lib/api";
import { gameName, useApp } from "../lib/app";
import { useAsync, useInterval } from "../lib/hooks";
import { ago, bytes, num, pretty, snapshotLabel } from "../lib/format";
import { Alert, Card, Empty, ICON, Loading, Modal, PageHead, Pill, Spinner, Table, type Tone } from "../components/ui";

const JOB_TONE: Record<Job["status"], Tone> = { running: "info", done: "success", failed: "danger", canceled: "neutral" };
const JOB_LABEL: Record<Job["status"], string> = { running: "Berjalan", done: "Selesai", failed: "Gagal", canceled: "Dibatalkan" };

// downloadBackup pulls a file with the dashboard token and hands it to the browser.
// A plain <a href> cannot do this: the API wants an Authorization header.
async function downloadBackup(path: string, filename: string): Promise<void> {
  const blob = await apiBlob(path);
  const url = URL.createObjectURL(blob);
  const a = document.createElement("a");
  a.href = url;
  a.download = filename;
  document.body.appendChild(a);
  a.click();
  a.remove();
  setTimeout(() => URL.revokeObjectURL(url), 10000);
}

export function Backups() {
  const { universe, toast } = useApp();
  const u = universe?.id ?? "";
  const snaps = useAsync((signal) => (u ? api<{ snapshots: Snapshot[] }>("/backups", { query: { universe: u }, signal }) : Promise.resolve(null)), [u]);
  const jobs = useAsync((signal) => api<{ jobs: Job[] }>("/backups/jobs", { signal }), []);
  const [view, setView] = useState<string | null>(null);

  const mine = (jobs.data?.jobs ?? []).filter((j) => j.universe === u);
  const running = mine.find((j) => j.status === "running");

  useInterval(() => {
    const wasRunning = !!running;
    api<{ jobs: Job[] }>("/backups/jobs").then((r) => {
      jobs.setData(r);
      const still = r.jobs.find((j) => j.universe === u && j.status === "running");
      if (wasRunning && !still) {
        snaps.reload();
        const last = r.jobs.find((j) => j.universe === u);
        if (last) toast(last.status === "done" ? `Backup selesai: ${num(last.entries)} entry.` : `Backup ${JOB_LABEL[last.status].toLowerCase()}.`, last.status === "done" ? "success" : "danger");
      }
    }).catch(() => {});
  }, running ? 1500 : null);

  const start = async () => {
    try {
      await api("/backups", { method: "POST", body: { universe: u } });
      toast("Backup dimulai.", "info");
      jobs.reload();
    } catch (e) {
      toast((e as Error).message, "danger");
    }
  };

  const cancel = async (id: string) => {
    try {
      await api(`/backups/jobs/${id}/cancel`, { method: "POST" });
      jobs.reload();
    } catch (e) {
      toast((e as Error).message, "danger");
    }
  };

  if (view) return <SnapshotView universe={u} snapshot={view} onBack={() => setView(null)} />;

  return (
    <>
      <PageHead
        title="Backup"
        sub={`Salinan semua data store ${gameName(universe)} di PC kamu. Bisa dipulihkan per key.`}
        actions={<button className="btn btn-primary" onClick={start} disabled={!!running || !u}><Play className="size-4" {...ICON} />Backup sekarang</button>}
      />

      {running && (
        <Card className="mb-4" title="Backup berjalan" sub={running.current ? `Sedang memproses ${running.current}` : "Menyiapkan"}
          actions={<button className="btn btn-ghost btn-sm" onClick={() => cancel(running.id)}><Square className="size-4" {...ICON} />Batalkan</button>}>
          <div className="mb-2 flex justify-between text-[13px]">
            <span>{num(running.entries)} entry disalin</span>
            <span className="text-fg-subtle">Store {running.storesDone} dari {running.stores || "?"}</span>
          </div>
          <div className="h-1.5 overflow-hidden rounded-full bg-surface-2">
            <div className="h-full rounded-full bg-accent transition-[width] duration-500" style={{ width: `${running.stores ? (running.storesDone / running.stores) * 100 : 3}%` }} />
          </div>
          <p className="mt-3 text-xs text-fg-subtle">Kecepatan dibatasi supaya kuota DataStore game live tidak habis. Store besar bisa butuh beberapa menit.</p>
        </Card>
      )}

      <Card title="Backup tersimpan" sub="Yang terbaru di atas">
        {snaps.loading ? <Loading /> : snaps.error ? <Alert title="Gagal memuat backup">{snaps.error}</Alert> : snaps.data?.snapshots.length ? (
          <Table head={<><th className="th">Waktu</th><th className="th">Pemicu</th><th className="th text-right">Store</th><th className="th text-right">Entry</th><th className="th">Status</th><th className="th w-0" /></>}>
            {snaps.data.snapshots.map((s) => (
              <tr key={s.snapshot} className="row cursor-pointer" onClick={() => setView(s.snapshot)}>
                <td className="td text-fg">{snapshotLabel(s.snapshot)}<span className="block text-xs text-fg-subtle">{ago(s.finishedAt)}</span></td>
                <td className="td">{s.trigger === "schedule" ? "Terjadwal" : "Manual"}</td>
                <td className="td text-right tabular-nums">{num(s.stores)}</td>
                <td className="td text-right tabular-nums text-fg">{num(s.totalEntries)}</td>
                <td className="td">{s.totalErrors ? <Pill tone="warning">{num(s.totalErrors)} error</Pill> : <Pill tone="success">Lengkap</Pill>}</td>
                <td className="td text-right whitespace-nowrap">
                  <span className="inline-flex items-center gap-1">
                    <button
                      className="icon-btn"
                      title="Unduh ZIP"
                      onClick={(e) => {
                        e.stopPropagation();
                        downloadBackup(`/backups/${u}/${s.snapshot}/archive`, `backup-${u}-${s.snapshot}.zip`).catch((err: Error) =>
                          toast(err.message, "danger"),
                        );
                      }}
                    >
                      <Download className="size-4" {...ICON} />
                    </button>
                    <ChevronRight className="inline size-4 text-fg-subtle" {...ICON} />
                  </span>
                </td>
              </tr>
            ))}
          </Table>
        ) : <Empty icon={Archive} title="Belum ada backup" text="Tekan Backup sekarang untuk menyalin semua data store game ini." />}
      </Card>

      {mine.some((j) => j.status !== "running") && (
        <Card className="mt-4" title="Riwayat job" sub="Sejak backend dinyalakan">
          <ul className="divide-y divide-line">
            {mine.filter((j) => j.status !== "running").slice(0, 8).map((j) => (
              <li key={j.id} className="flex flex-wrap items-center gap-3 py-2.5">
                <Pill tone={JOB_TONE[j.status]}>{JOB_LABEL[j.status]}</Pill>
                <span className="text-fg">{snapshotLabel(j.snapshot)}</span>
                <span className="text-fg-subtle">{num(j.entries)} entry{j.errors ? `, ${num(j.errors)} error` : ""}</span>
                {j.error && <span className="w-full truncate text-xs text-danger">{j.error}</span>}
              </li>
            ))}
          </ul>
        </Card>
      )}
    </>
  );
}

function SnapshotView({ universe, snapshot, onBack }: { universe: string; snapshot: string; onBack: () => void }) {
  const { toast } = useApp();
  const man = useAsync((signal) => api<Manifest>(`/backups/${universe}/${snapshot}`, { signal }), [universe, snapshot]);
  const [file, setFile] = useState<string>("");
  const stores = man.data?.stores ?? [];
  const current = stores.find((s) => s.file === file) ?? stores[0];

  return (
    <>
      <PageHead
        title={`Backup ${snapshotLabel(snapshot)}`}
        sub={man.data ? `${num(man.data.totalEntries)} entry di ${stores.length} store` : undefined}
        actions={
          <>
            <button
              className="btn btn-ghost"
              onClick={() =>
                downloadBackup(`/backups/${universe}/${snapshot}/archive`, `backup-${universe}-${snapshot}.zip`).catch((e: Error) =>
                  toast(e.message, "danger"),
                )
              }
            >
              <Download className="size-4" {...ICON} />
              Unduh ZIP
            </button>
            <button className="btn btn-ghost" onClick={onBack}><ArrowLeft className="size-4" {...ICON} />Kembali</button>
          </>
        }
      />
      {man.loading ? <Loading /> : man.error ? <Alert title="Gagal membuka backup">{man.error}</Alert> : (
        <>
          {man.data?.errors?.length ? <div className="mb-4"><Alert tone="warning" title={`${num(man.data.totalErrors)} entry gagal disalin`}>{man.data.errors.slice(0, 3).join(" · ")}</Alert></div> : null}
          <div className="grid grid-cols-[minmax(0,280px)_minmax(0,1fr)] gap-4 max-lg:grid-cols-1">
            <Card title="Store" bodyClass="-mx-2">
              <nav className="flex flex-col gap-0.5">
                {stores.map((s) => (
                  <button key={s.file} onClick={() => setFile(s.file)} className={`nav-item text-left ${s.file === current?.file ? "is-active" : ""}`}>
                    {s.ordered ? <Trophy className="size-4 shrink-0" {...ICON} /> : <Database className="size-4 shrink-0" {...ICON} />}
                    <span className="truncate">{s.name}</span>
                    <span className="ml-auto text-xs text-fg-subtle tabular-nums">{num(s.entries)}</span>
                  </button>
                ))}
              </nav>
            </Card>
            {current && <SnapshotStore key={current.file} universe={universe} snapshot={snapshot} store={current} />}
          </div>
        </>
      )}
    </>
  );
}

function SnapshotStore({ universe, snapshot, store }: { universe: string; snapshot: string; store: Manifest["stores"][number] }) {
  const { toast, confirm } = useApp();
  const [prefix, setPrefix] = useState("");
  const [query, setQuery] = useState("");
  const [offset, setOffset] = useState(0);
  const [open, setOpen] = useState<BackupLine | null>(null);
  const [restoring, setRestoring] = useState(false);
  const LIMIT = 50;

  const list = useAsync(
    (signal) => api<{ entries: BackupLine[]; total: number }>(`/backups/${universe}/${snapshot}/entries`, { query: { file: store.file, prefix: query, offset, limit: LIMIT }, signal }),
    [universe, snapshot, store.file, query, offset],
  );
  const full = useAsync(
    (signal) => (open ? api<BackupLine>(`/backups/${universe}/${snapshot}/entry`, { query: { file: store.file, scope: open.scope, key: open.key }, signal }) : Promise.resolve(null)),
    [open],
  );

  const restore = async () => {
    if (!open) return;
    const ok = await confirm({
      title: "Pulihkan entry dari backup?",
      body: <p>Nilai <span className="font-medium text-fg">{open.key}</span> di {store.name} akan diganti dengan isi backup {snapshotLabel(snapshot)}. Nilai saat ini tetap tercatat di log aktivitas.</p>,
      confirmLabel: "Pulihkan entry",
      danger: true,
    });
    if (!ok) return;
    setRestoring(true);
    try {
      await api(`/backups/${universe}/${snapshot}/restore`, { method: "POST", body: { file: store.file, store: store.name, scope: open.scope, key: open.key }, confirm: true });
      toast("Entry dipulihkan dari backup.");
      setOpen(null);
    } catch (e) {
      toast((e as Error).message, "danger");
    } finally {
      setRestoring(false);
    }
  };

  const total = list.data?.total ?? 0;
  return (
    <Card
      title={store.name}
      sub={`${num(store.entries)} entry · ${bytes(store.bytes)}${store.ordered ? " · ordered" : ""}`}
      actions={
        <>
          <button
            className="btn btn-ghost btn-sm"
            title="Unduh file store ini (.ndjson)"
            onClick={() =>
              downloadBackup(`/backups/${universe}/${snapshot}/file?file=${encodeURIComponent(store.file)}`, `${snapshot}-${store.file}`).catch(
                (e: Error) => toast(e.message, "danger"),
              )
            }
          >
            <Download className="size-4" {...ICON} />
            Unduh
          </button>
          <form onSubmit={(e) => { e.preventDefault(); setOffset(0); setQuery(prefix.trim()); }}>
            <label className="flex h-9 w-56 items-center gap-2 rounded-control border border-line bg-canvas px-3 text-fg-subtle focus-within:border-line-strong max-sm:w-40">
              <Search className="size-4 shrink-0" {...ICON} />
              <input className="min-w-0 flex-1 bg-transparent text-fg outline-none placeholder:text-fg-subtle" placeholder="u_9069042052" value={prefix} onChange={(e) => setPrefix(e.target.value)} aria-label="Cari awalan key" />
            </label>
          </form>
        </>
      }
    >
      {list.loading ? <Loading /> : list.error ? <Alert title="Gagal membaca backup">{list.error}</Alert> : list.data?.entries.length ? (
        <>
          <Table head={<><th className="th">Key</th><th className="th">Scope</th><th className="th w-0" /></>} minWidth="min-w-[420px]">
            {list.data.entries.map((e) => (
              <tr key={e.scope + "/" + e.key} className="row cursor-pointer" onClick={() => setOpen(e)}>
                <td className="td"><span className="flex items-center gap-2.5 text-fg"><FileJson className="size-4 shrink-0 text-fg-subtle" {...ICON} /><span className="truncate font-mono text-[13px]">{e.key}</span></span></td>
                <td className="td">{e.scope}</td>
                <td className="td text-right"><Eye className="inline size-4 text-fg-subtle" {...ICON} /></td>
              </tr>
            ))}
          </Table>
          <div className="mt-9 -mb-1 flex items-center justify-between gap-2">
            <span className="text-[12.5px] text-fg-subtle">{num(offset + 1)}-{num(Math.min(offset + LIMIT, total))} dari {num(total)}</span>
            <div className="flex gap-2">
              <button className="btn btn-ghost btn-sm" disabled={offset === 0} onClick={() => setOffset(Math.max(0, offset - LIMIT))}>Sebelumnya</button>
              <button className="btn btn-ghost btn-sm" disabled={offset + LIMIT >= total} onClick={() => setOffset(offset + LIMIT)}>Berikutnya</button>
            </div>
          </div>
        </>
      ) : <Empty icon={FileJson} title={query ? "Tidak ada key yang cocok" : "Store ini kosong di backup"} />}

      <Modal open={!!open} onClose={() => setOpen(null)} wide title={open?.key ?? ""} sub={`${store.name} · scope ${open?.scope ?? ""} · backup ${snapshotLabel(snapshot)}`}
        footer={<>
          <button className="btn btn-ghost" onClick={() => setOpen(null)}>Tutup</button>
          {!store.ordered && <button className="btn btn-primary" disabled={restoring || !full.data || open?.key.includes("@")} onClick={restore}>{restoring ? <Spinner /> : <RotateCcw className="size-4" {...ICON} />}Pulihkan ke live</button>}
        </>}>
        {full.loading ? <Loading /> : full.error ? <Alert title="Gagal membaca entry">{full.error}</Alert> : full.data ? (
          <pre className="max-h-[52vh] overflow-auto rounded-control border border-line bg-canvas p-3 font-mono text-[12.5px] leading-relaxed text-fg-muted">{pretty(full.data.value)}</pre>
        ) : null}
        {store.ordered && <p className="mt-3 text-xs text-fg-subtle">Nilai leaderboard dipulihkan lewat halaman Leaderboard.</p>}
      </Modal>
    </Card>
  );
}
