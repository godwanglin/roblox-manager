import { useState } from "react";
import { Alert, Modal, Spinner } from "../components/ui";
import { api } from "../lib/api";
import { useApp } from "../lib/app";
import { useAsync } from "../lib/hooks";
import type { Channel } from "../lib/discordPreview";

type Rule = { id: string; type: number; allow: string; deny: string };
type Role = { id: string; name: string };
type Data = { channel: Channel & { permission_overwrites?: Rule[] }; roles: Role[] };
type Props = { guild: Role; item: Channel; close: () => void; reload: () => void; setBusy: (busy: boolean) => void };
const view = 1n << 10n;
const send = 1n << 11n;

export function ChannelPermissions({ guild, item, close, reload, setBusy }: Props) {
  const { toast, confirm } = useApp();
  const [mode, setMode] = useState("");
  const [chosen, setChosen] = useState<Record<string, boolean>>({});
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState("");
  const voice = item.type === 2;
  const read = voice ? "Hanya dengar" : "Hanya baca";
  const state = useAsync(async signal => {
    const result = await api<Data>("/discord/channels", { signal, query: { guildId: guild.id, accessFor: item.id } });
    if (result.channel?.id !== item.id) throw new Error("Kanal tidak tersedia.");
    const rules = result.channel.permission_overwrites ?? [];
    const initial: Record<string, boolean> = {};
    for (const r of rules) {
      if (r.type === 0 && result.roles.some(role => role.id === r.id) && (BigInt(r.allow) & view)) {
        initial[r.id] = !!(BigInt(r.deny) & send);
      }
    }
    if (!signal.aborted) setChosen(initial);
    return result;
  }, [guild.id, item.id]);
  const data = state.data;
  const everyone = data?.channel.permission_overwrites?.find(r => r.id === guild.id);
  const restricted = !!(BigInt(everyone?.deny ?? "0") & view);
  const selected = data?.roles.filter(r => r.id in chosen) ?? [];
  const hints: Record<string, string> = {
    roles: "Hanya role terpilih, pemilik, administrator, dan bot ini yang bisa melihat kanal. Izin lihat dan tulis khusus lainnya akan dicabut. Jika beberapa role cocok, izin tulis menang.",
    public: "Izinkan semua anggota melihat dan menulis, termasuk jika kategori privat. Pengecualian khusus yang sudah ada tetap berlaku.",
    readonly: "Pertahankan akses lihat saat ini dan cabut izin tulis anggota biasa.",
    private: "Batasi akses lihat ke pemilik, administrator, dan bot ini.",
    default: "Ganti seluruh izin kanal dengan izin kategori atau server. Kanal privat bisa terbuka.",
  };
  async function save() {
    if (!data || !mode || saving) return;
    const c = data.channel;
    const roles = mode === "roles" ? selected.map(r => ({ id: r.id, readOnly: chosen[r.id] })) : [];
    if (!await confirm({ title: "Terapkan akses di Discord?", danger: true, confirmLabel: "Terapkan",
      body: <><p className="break-all">{guild.name} · {c.name}</p><p>{hints[mode]}</p>
        {mode === "roles" && selected.map(r => <p key={r.id}>@{r.name} · {chosen[r.id] ? read : "Akses penuh ke obrolan"}</p>)}</> })) return;
    setBusy(true);
    setSaving(true);
    try {
      const before = { name: c.name, parent_id: c.parent_id || "", accessVersion: c.accessVersion };
      await api("/discord/channels/" + c.id, { method: "PUT", confirm: true,
        body: { guildId: guild.id, before, name: c.name, parent_id: before.parent_id, access: mode, roles } });
      toast("Akses kanal diperbarui.");
      close();
    } catch (e) { setError((e as Error).message); }
    finally { setSaving(false); setBusy(false); reload(); }
  }
  return <Modal open title="Atur akses" sub={guild.name + " · " + item.name} onClose={() => !saving && close()}
    footer={<><button className="btn btn-ghost" disabled={saving} onClick={close}>Batal</button>
      <button className="btn btn-primary" disabled={!data || !!state.error || state.loading || saving || !mode || (mode === "roles" && !selected.length)} onClick={save}>
        {saving && <Spinner />}Simpan akses</button></>}>
    {state.loading ? <Spinner /> : state.error ? <Alert title="Gagal memuat akses" action={<button className="btn btn-ghost" onClick={state.reload}>Ulangi</button>}>{state.error}</Alert> :
    data && <fieldset disabled={saving} className="space-y-4">
      <p className="text-fg-muted">{restricted ? "Akses @everyone dibatasi." : "Tidak ada larangan lihat langsung untuk @everyone."}</p>
      <label className="block"><span className="label">Akses kanal</span>
        <select className="input" value={mode} onChange={e => setMode(e.target.value)}>
          <option value="" disabled>Pilih pengaturan</option>
          <option value="roles">Khusus role</option><option value="public">Publik</option>
          <option value="readonly">{read}</option><option value="private">Privat</option>
          <option value="default">Ikuti kategori atau server</option>
        </select>
      </label>
      {mode === "roles" && <div className="max-h-64 divide-y divide-line overflow-y-auto">
        {!data.roles.length && <p>Belum ada role yang bisa dipilih.</p>}
        {data.roles.map(r => <div key={r.id} className="flex flex-wrap items-center justify-between gap-2 py-2">
          <label className="flex items-center gap-2 break-all"><input type="checkbox" checked={r.id in chosen}
            onChange={e => { const next = { ...chosen }; if (e.target.checked) next[r.id] = false; else delete next[r.id]; setChosen(next); }} />
            <span>{r.name}<small className="block text-fg-subtle">{r.id}</small></span>
          </label>
          {r.id in chosen && <select aria-label={"Izin " + r.name} className="input max-w-44" value={chosen[r.id] ? "read" : "write"}
            onChange={e => setChosen({ ...chosen, [r.id]: e.target.value === "read" })}>
            <option value="write">{voice ? "Bisa bicara" : "Baca dan tulis"}</option><option value="read">{read}</option>
          </select>}
        </div>)}
      </div>}
      {mode && <p className="text-xs text-fg-muted">{hints[mode]}</p>}
      {error && <Alert title="Gagal mengubah akses">{error}</Alert>}
    </fieldset>}
  </Modal>;
}
