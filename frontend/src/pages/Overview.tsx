import { Archive, Database, Gamepad2, History, KeyRound, ShieldBan } from "lucide-react";
import { api, type AuditEvent, type Ban, type DataStore, type KeyInfo, type Snapshot } from "../lib/api";
import { gameName, useApp } from "../lib/app";
import { useAsync } from "../lib/hooks";
import { ago, num, snapshotLabel } from "../lib/format";
import type { Page } from "../components/Layout";
import { Alert, Card, Empty, ICON, Kpi, Loading, Pill, Table } from "../components/ui";
import { BackupChart } from "../components/BackupChart";
import { actionLabel, actionTone } from "./Audit";

export function Overview({ go }: { go: (p: Page) => void }) {
  const { universe, universes } = useApp();
  const u = universe?.id;

  const stores = useAsync((signal) => (u ? api<{ dataStores: DataStore[] }>(`/universes/${u}/datastores`, { signal }) : Promise.resolve(null)), [u]);
  const bans = useAsync((signal) => (u ? api<{ userRestrictions?: Ban[] }>(`/universes/${u}/bans`, { query: { pageSize: 100 }, signal }) : Promise.resolve(null)), [u]);
  const snaps = useAsync((signal) => api<{ snapshots: Snapshot[] }>("/backups", { signal }), []);
  const audit = useAsync((signal) => api<{ events: AuditEvent[] }>("/audit", { query: { limit: 6 }, signal }), []);
  const key = useAsync((signal) => api<KeyInfo>("/key", { signal }), []);

  const activeBans = bans.data?.userRestrictions?.filter((b) => b.gameJoinRestriction?.active).length;
  const uniSnaps = (snaps.data?.snapshots ?? []).filter((s) => s.universe === u);
  const last = uniSnaps[0];

  const h = new Date().getHours();
  const greet = h < 11 ? "Selamat pagi" : h < 15 ? "Selamat siang" : h < 19 ? "Selamat sore" : "Selamat malam";

  return (
    <>
      <div className="mb-6">
        <h1 className="font-serif text-[28px] leading-tight font-medium tracking-tight max-sm:text-2xl">{greet}</h1>
        <p className="mt-1 text-fg-muted">Ringkasan {gameName(universe)} dan backup data pemain.</p>
      </div>

      <section className="mb-4 grid grid-cols-4 gap-4 max-xl:grid-cols-2 max-sm:grid-cols-1">
        <Kpi label="Game terhubung" value={num(universes.length)} icon={Gamepad2} foot="dari API key Open Cloud" />
        <Kpi
          label="Data store"
          value={stores.loading ? "..." : num((stores.data?.dataStores ?? []).filter((s) => !s.id.startsWith("__")).length)}
          icon={Database}
          foot={stores.data?.dataStores && (stores.data as { nextPageToken?: string }).nextPageToken ? "lebih dari 100" : "di game ini"}
        />
        <Kpi label="Ban aktif" value={bans.loading ? "..." : num(activeBans ?? 0)} icon={ShieldBan} foot="di game ini" />
        <Kpi
          label="Backup terakhir"
          value={last ? ago(last.finishedAt) : "Belum ada"}
          icon={Archive}
          foot={last ? <><Pill tone={last.totalErrors ? "warning" : "success"}>{num(last.totalEntries)} entry</Pill> {last.totalErrors ? `${num(last.totalErrors)} error` : "tanpa error"}</> : "jalankan backup pertama"}
        />
      </section>

      {key.data && (!key.data.enabled || key.data.expired) && (
        <div className="mb-4">
          <Alert title="API key tidak aktif">Key "{key.data.name}" {key.data.expired ? "sudah kedaluwarsa" : "dinonaktifkan"}. Aktifkan lagi di Creator Hub.</Alert>
        </div>
      )}

      <section className="mb-4 grid grid-cols-[minmax(0,2fr)_minmax(0,1fr)] gap-4 max-xl:grid-cols-1">
        <Card title="Jumlah entry per backup" sub={`${gameName(universe)} · ${uniSnaps.length} backup tersimpan`}
          actions={<button className="btn btn-ghost btn-sm" onClick={() => go("backups")}>Kelola backup</button>}>
          {snaps.loading ? <Loading /> : uniSnaps.length ? <BackupChart snaps={[...uniSnaps].reverse()} /> : (
            <Empty icon={Archive} title="Belum ada backup" text="Backup menyalin semua data pemain ke PC kamu." action={<button className="btn btn-primary" onClick={() => go("backups")}>Buka backup</button>} />
          )}
        </Card>

        <Card title="Aktivitas terbaru" actions={<button className="btn btn-ghost btn-sm" onClick={() => go("audit")}>Lihat semua</button>}>
          {audit.loading ? <Loading /> : audit.data?.events?.length ? (
            <ul>
              {audit.data.events.map((e, i) => (
                <li key={i} className="flex gap-3 py-2.5 [&+&]:border-t [&+&]:border-line">
                  <span className={`mt-[7px] size-2 shrink-0 rounded-full ${e.ok ? DOT[actionTone(e.action)] : "bg-danger"}`} />
                  <div className="min-w-0">
                    <p className="truncate text-[13.5px] text-fg-muted"><span className="font-medium text-fg">{actionLabel(e.action)}</span> {e.target}</p>
                    <p className="text-xs text-fg-subtle">{ago(e.time)}{!e.ok && " · gagal"}</p>
                  </div>
                </li>
              ))}
            </ul>
          ) : (
            <Empty icon={History} title="Belum ada aktivitas" text="Setiap perubahan dari dashboard akan tercatat di sini." />
          )}
        </Card>
      </section>

      <Card title="Game" sub="Semua universe yang bisa diakses API key">
        <Table head={<><th className="th">Game</th><th className="th">Universe ID</th><th className="th">Backup terakhir</th><th className="th text-right">Entry</th></>}>
          {universes.map((g) => {
            const s = (snaps.data?.snapshots ?? []).find((x) => x.universe === g.id);
            return (
              <tr key={g.id} className="row">
                <td className="td">
                  <div className="flex items-center gap-2.5 text-fg">
                    <span className="grid size-7 place-items-center rounded-full bg-surface-2"><Gamepad2 className="size-4 text-fg-muted" {...ICON} /></span>
                    {gameName(g)}
                    {g.id === u && <Pill tone="accent">Dipilih</Pill>}
                  </div>
                </td>
                <td className="td tabular-nums">{g.id}</td>
                <td className="td">{s ? snapshotLabel(s.snapshot) : <Pill tone="warning">Belum ada</Pill>}</td>
                <td className="td text-right tabular-nums text-fg">{s ? num(s.totalEntries) : "-"}</td>
              </tr>
            );
          })}
        </Table>
      </Card>

      {key.data && (
        <p className="mt-4 flex items-center gap-1.5 text-xs text-fg-subtle">
          <KeyRound className="size-3.5" {...ICON} /> API key "{key.data.name}" aktif, {key.data.scopes.length} izin.
        </p>
      )}
    </>
  );
}

const DOT: Record<string, string> = {
  success: "bg-success",
  danger: "bg-danger",
  warning: "bg-warning",
  info: "bg-info",
  accent: "bg-accent",
  neutral: "bg-fg-subtle",
};
