import { useState } from "react";
import { ShieldCheck } from "lucide-react";
import { Alert, Card, ICON, Pill, Spinner } from "../components/ui";
import type { Channel, Connections } from "../lib/discordPreview";
import { useApp } from "../lib/app";
import { api } from "../lib/api";

type Config = { enabled: boolean; all: boolean; roles: string[]; except: string[] };
type Apps = Connections & {
  gate?: Config;
  rolePanel?: { enabled: boolean; channelId: string; cards: { title: string; buttons: { roleId: string; label: string }[] }[] };
};
type Props = {
  guild: { id: string; name: string }; apps: Apps; channels: Channel[]; online: boolean; blocked: boolean;
  busy: boolean; setBusy: (busy: boolean) => void; saved: (apps: Apps) => void;
};

function toggle(ids: string[], id: string) {
  return ids.includes(id) ? ids.filter(x => x !== id) : [...ids, id];
}

export function AccessGate({ guild, apps, channels, online, blocked, busy, setBusy, saved }: Props) {
  const { toast, confirm } = useApp();
  const gate = apps.gate;
  const panel = apps.rolePanel;
  const [all, setAll] = useState(gate?.all ?? false);
  const [roles, setRoles] = useState<string[]>(gate?.roles ?? []);
  const [except, setExcept] = useState<string[]>(gate?.except ?? []);
  const [error, setError] = useState("");
  const [pending, setPending] = useState(false);
  const choices = panel?.cards.flatMap(c => c.buttons) ?? [];
  const selected = choices.filter(b => roles.includes(b.roleId));
  const eligible = channels.filter(c => [0, 2, 5, 13, 15, 16].includes(c.type));
  const excluded = eligible.filter(c => except.includes(c.id) || c.id === panel?.channelId);
  const ready = panel?.enabled && selected.length > 0 && selected.length <= 20;
  const action = gate?.enabled ? "Sinkronkan" : "Aktifkan";
  async function update(enabled: boolean) {
    const label = enabled ? action : "Nonaktifkan";
    if (!await confirm({ title: label + " Access Gate?", confirmLabel: label, danger: true, body: <>
      <p className="font-medium">{guild.name}</p>
      {enabled ? <>
        <p>{all ? "Semua role wajib" : "Minimal satu role"} · {selected.map(b => b.label).join(", ")}</p>
        <p>Pengecualian · {excluded.map(c => c.name).join(", ")}</p>
        <p>Akses lihat khusus pada kanal publik akan diganti. Kanal privat dan izin tulis tetap. Perubahan juga berlaku untuk anggota lama.</p>
        {all && <p>Bot akan membuat atau memakai role tambahan untuk menyinkronkan anggota yang memenuhi semua syarat.</p>}
      </> : <p>Pulihkan izin lihat yang dikelola bot. Kanal dapat terbuka kembali untuk semua anggota.</p>}
    </> })) return;
    setBusy(true);
    setPending(true);
    setError("");
    try {
      const config = { enabled, all, roles: selected.map(r => r.roleId), except: excluded.map(c => c.id) };
      const result = await api<{ apps: Apps; warning?: string }>("/discord/access-gate", {
        method: "PUT", confirm: true, body: { guildId: guild.id, revision: apps.revision, config },
      });
      saved(result.apps);
      setError(result.warning || "");
      if (!result.warning) toast(enabled ? "Access Gate tersinkron." : "Akses kanal dipulihkan.");
    } catch (e) { setError((e as Error).message); }
    finally { setPending(false); setBusy(false); }
  }
  return <Card title={<span className="flex items-center gap-2"><ShieldCheck {...ICON} className="size-5 text-fg-muted" />Access Gate</span>}
    sub="Batasi kanal publik berdasarkan role dari Get Roles. Kanal baru ikut disinkronkan."
    actions={<Pill tone={gate?.enabled ? "success" : "neutral"}>{gate?.enabled ? "Aktif" : "Nonaktif"}</Pill>}>
    <fieldset className="space-y-4" disabled={busy || blocked || !online}>
      {!panel?.enabled && <Alert tone="info" title="Aktifkan Get Roles terlebih dahulu">Anggota perlu kanal terbuka untuk mengambil role.</Alert>}
      <div className="grid gap-5 md:grid-cols-2">
        <div className="min-w-0 space-y-3">
          <label className="block"><span className="label">Syarat masuk</span>
            <select className="input" value={all ? "all" : "any"} onChange={e => setAll(e.target.value === "all")}>
              <option value="any">Minimal satu role</option><option value="all">Semua role terpilih</option>
            </select>
          </label>
          {panel?.cards.map((card, i) => <fieldset key={i} className="min-w-0">
            <legend className="label break-all">{card.title}</legend>
            <div className="flex flex-wrap gap-2">{card.buttons.map(r =>
              <label key={r.roleId} className="flex items-center gap-2 rounded-control border border-line px-3 py-2">
                <input type="checkbox" checked={roles.includes(r.roleId)} onChange={() => setRoles(toggle(roles, r.roleId))} />
                <span className="break-all">{r.label}</span>
              </label>)}</div>
          </fieldset>)}
          {selected.length > 20 && <p className="text-danger">Pilih maksimal 20 role.</p>}
        </div>
        <fieldset className="min-w-0">
          <legend className="label">Kanal pengecualian</legend>
          <div className="max-h-60 overflow-auto rounded-control border border-line p-2">
            {eligible.map(c => <label key={c.id} className="flex items-center gap-2 rounded-control px-2 py-1.5 hover:bg-hover">
              <input type="checkbox" checked={except.includes(c.id) || panel?.channelId === c.id} disabled={panel?.channelId === c.id}
                onChange={() => setExcept(toggle(except, c.id))} />
              <span className="break-all">{c.name}{panel?.channelId === c.id && " · Get Roles"}</span>
            </label>)}
          </div>
        </fieldset>
      </div>
      <p className="text-xs text-fg-muted">Kanal privat tetap mengikuti izin khususnya. Pemilik dan administrator tetap punya akses. Pesan sambutan mengarahkan anggota ke Get Roles.</p>
      {error && <Alert title="Periksa sinkronisasi">{error}</Alert>}
      <div className="flex flex-wrap gap-2 border-t border-line pt-4">
        <button className="btn btn-primary" disabled={!ready} onClick={() => update(true)}>{pending && <Spinner />}{action} Access Gate</button>
        {gate?.enabled && <button className="btn btn-danger" onClick={() => update(false)}>Nonaktifkan</button>}
      </div>
    </fieldset>
  </Card>;
}
