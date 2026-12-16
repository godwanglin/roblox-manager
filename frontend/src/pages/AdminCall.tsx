import { useState } from "react";
import { TicketCheck } from "lucide-react";
import { useAsync } from "../lib/hooks";

import { Alert, Card, ICON, Pill, Spinner } from "../components/ui";
import { useApp } from "../lib/app";
import { api } from "../lib/api";


type Config = { limit: number; dailyLimit?: number; archive: boolean; staffId: string; categoryId: string; categoryName: string; moveChannel: string };
type Named = { id: string; name: string };
export type TicketSettings = { revision: number; adminCall?: { roleId: string; tickets?: Config; minutes: number; messages: Record<string, string> } };
type Props = {
  guild: { id: string; name: string }; apps: TicketSettings; online: boolean; busy: boolean; blocked: boolean;
  setBusy: (value: boolean) => void; saved: (apps: TicketSettings) => void;
  channels: { id: string; label: string }[];
  categories: Named[];
};

export function AdminCall({ apps, guild, channels, categories, online, busy, blocked, setBusy, saved }: Props) {
  const { confirm, toast } = useApp();
  const original = Object.keys(apps.adminCall?.messages ?? {});
  const history = useAsync(signal => api<{ roles: Named[]; category: string }>("/discord/tickets", { signal, query: { guildId: guild.id } }), [guild.id]);
  const [config, configure] = useState<Config>(apps.adminCall?.tickets ?? {
    staffId: apps.adminCall?.roleId ?? "", categoryId: "", categoryName: "── ° SUPPORT TICKETS ° ──",
    limit: 1, archive: false, moveChannel: original.length === 1 ? original[0] : "",
  });
  const staff = history.data?.roles.find(r => r.id === config.staffId);
  const [ids, select] = useState(original);
  const [minutes, setMinutes] = useState(String(apps.adminCall?.minutes ?? 5));
  const [pending, setPending] = useState(false);
  const [error, setError] = useState("");
  const delay = Number(minutes);
  const invalid = !Number.isInteger(delay) || delay < 1 || delay > 1440;
  const daily = config.dailyLimit ?? 3;
  const badConfig = !staff || !Number.isInteger(config.limit) || config.limit < 1 || config.limit > 10 || !config.categoryName.trim()
    || !Number.isInteger(daily) || daily < 1 || daily > 100;
  const active = original.length > 0;
  const missing = ids.filter(id => !channels.some(c => c.id === id));
  const label = (id: string) => channels.find(c => c.id === id)?.label ?? id;
  async function save(disconnect: boolean) {
    const next = disconnect ? [] : ids;
    const removed = original.filter(id => !next.includes(id));
    if (!await confirm({
      title: disconnect ? "Putuskan panel tiket?" : "Simpan sistem tiket?",
      confirmLabel: disconnect ? "Putuskan" : "Simpan", danger: !!removed.length,
      body: <>
        <p className="font-medium">{guild.name}</p>
        {!!next.length && <><p className="break-all">{next.map(label).join(", ")}</p>
          <p>Panel dipasang tanpa ping. Bot memanggil @{staff?.name} di tiket privat. Pengaturan berlaku pada tiket baru.</p>
          <p>Transkrip disimpan di server dashboard. Saat ditutup, kanal {config.archive ? "diarsipkan untuk petugas" : "dihapus permanen"}.</p>
          {next.includes(config.moveChannel) && <p>{label(config.moveChannel)} akan dipindah ke kategori tujuan saat tiket berikutnya dibuka.</p>}</>}
        {!!removed.length && <p className="break-all">Hapus panel dan hentikan panggilan di {removed.map(label).join(", ")}. Riwayat panggilan tetap ada.</p>}
      </>,
    })) return;
    setBusy(true);
    setPending(true);
    setError("");
    try {
      const result = await api<{ apps: TicketSettings; warning?: string }>("/discord/admin-call", {
        method: "PUT", confirm: true, body: { guildId: guild.id, revision: apps.revision, channels: next,
          minutes: disconnect ? apps.adminCall?.minutes : delay,
          tickets: disconnect ? undefined : { ...config, moveChannel: next.includes(config.moveChannel) ? config.moveChannel : "" } },
      });
      saved(result.apps);
      select(Object.keys(result.apps.adminCall?.messages ?? {}));
      setMinutes(String(result.apps.adminCall?.minutes ?? 5));
      toast(result.warning || "Pengaturan tiket tersimpan.", result.warning ? "info" : "success");
      history.reload();
    } catch (e) { setError((e as Error).message); }
    finally { setBusy(false); setPending(false); }
  }
  return <Card title={<span className="flex items-center gap-2"><TicketCheck {...ICON} className="size-5 text-fg-muted" />Pengaturan tiket</span>}
    sub="Formulir berisi Username Roblox dan Pesan. Setiap tiket memiliki kanal privat dan transkrip."
    bodyClass="space-y-4" actions={<Pill tone={active && online ? "success" : "neutral"}>{active ? online ? apps.adminCall?.tickets ? "Aktif" : "Panggil Admin" : "Gateway offline" : "Belum terhubung"}</Pill>}>
    {history.error && <Alert title="Gagal memuat tiket" action={<button className="btn btn-ghost" onClick={history.reload}>Coba lagi</button>}>{history.error}</Alert>}
    <fieldset disabled={busy || blocked || !online} className="min-w-0 space-y-4">
      <div className="grid gap-5 md:grid-cols-2">
        <fieldset className="min-w-0">
          <legend className="label">Kanal panel bantuan · {ids.length}/10</legend>
          <div className="max-h-52 overflow-auto rounded-control border border-line p-2">
            {!channels.length && <p>Belum ada kanal teks.</p>}
            {channels.map(c => <label key={c.id} className="flex items-center gap-2 rounded-control px-2 py-1.5 hover:bg-hover">
              <input type="checkbox" checked={ids.includes(c.id)} disabled={!ids.includes(c.id) && ids.length >= 10}
                onChange={e => select(e.target.checked ? [...ids, c.id] : ids.filter(id => id !== c.id))} />
              <span className="break-all">{c.label}</span>
            </label>)}
            {missing.map(id => <button key={id} className="btn btn-danger" onClick={() => select(ids.filter(v => v !== id))}>Lepas kanal hilang · {id}</button>)}
          </div>
        </fieldset>
        <div className="space-y-3">
          <label className="block"><span className="label">Jeda per anggota (menit)</span>
            <input className="input" type="number" min={1} max={1440} step={1} value={minutes} onChange={e => setMinutes(e.target.value)} />
          </label>
          {invalid && <p className="text-danger">Masukkan 1 sampai 1440 menit.</p>}
          <label className="block"><span className="label">Maksimal tiket aktif per anggota (1–10)</span>
            <input className="input" type="number" min={1} max={10} value={config.limit || ""} onChange={e => configure({ ...config, limit: Number(e.target.value) })} />
          </label>
          <label className="block"><span className="label">Maksimal tiket per anggota per hari (1–100)</span>
            <input className="input" type="number" min={1} max={100} value={daily || ""} onChange={e => configure({ ...config, dailyLimit: Number(e.target.value) })} />
            <span className="text-xs text-muted">Tiket yang ditutup tetap dihitung. Kuota direset pukul 00.00 WIB, termasuk untuk petugas.</span>
          </label>
          <label className="block"><span className="label">Role petugas · bebas jeda</span>
            <select className="input" value={config.staffId} onChange={e => configure({ ...config, staffId: e.target.value })}>
              <option value="">Pilih role khusus petugas</option>
              {history.data?.roles.map(r => <option value={r.id} key={r.id}>{r.name} · {r.id}</option>)}
            </select>
          </label>
        </div>
      </div>
      <div className="grid min-w-0 gap-4 md:grid-cols-2">
        <label className="min-w-0"><span className="label">Kategori tiket</span>
          <select className="input truncate" value={config.categoryId} onChange={e => configure({ ...config, categoryId: e.target.value })}>
            <option value="">Otomatis · {categories.find(c => c.id === history.data?.category)?.name || "Buat saat tiket pertama"}</option>
            {categories.map(c => <option key={c.id} value={c.id}>{c.name}</option>)}
          </select>
        </label>
        {!config.categoryId && !history.data?.category && <label><span className="label">Nama kategori baru</span>
          <input className="input" maxLength={100} value={config.categoryName} onChange={e => configure({ ...config, categoryName: e.target.value })} />
        </label>}
        <label className="min-w-0"><span className="label">Pindahkan kanal bantuan ke kategori tiket</span>
          <select className="input truncate" value={ids.includes(config.moveChannel) ? config.moveChannel : ""} onChange={e => configure({ ...config, moveChannel: e.target.value })}>
            <option value="">Jangan pindahkan</option>
            {ids.map(id => <option key={id} value={id}>{label(id)}</option>)}
          </select>
        </label>
        <label><span className="label">Setelah transkrip tersimpan</span>
          <select className="input" value={config.archive ? "keep" : "delete"} onChange={e => configure({ ...config, archive: e.target.value === "keep" })}>
            <option value="delete">Hapus kanal tiket</option><option value="keep">Arsipkan khusus petugas</option>
          </select>
        </label>
      </div>
      {error && <Alert title="Tiket belum diperbarui">{error}</Alert>}
      <div className="flex flex-wrap gap-2 border-t border-line pt-4">
        <button className="btn btn-primary" disabled={!ids.length || !!missing.length || invalid || badConfig} onClick={() => save(false)}>
          {pending && <Spinner />}{active ? "Simpan dan sinkronkan" : "Pasang panel"}</button>
        {active && <button className="btn btn-danger" onClick={() => save(true)}>Putuskan</button>}
      </div>
    </fieldset>
    {history.loading && <Spinner />}
  </Card>;
}

