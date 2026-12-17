import { useState } from "react";
import { Link2Off, PanelsTopLeft, Pause, Play, RefreshCw, Save } from "lucide-react";
import { Card, ICON, Pill, Spinner } from "../components/ui";
import { useApp } from "../lib/app";
import { api } from "../lib/api";
import type { Connections } from "../lib/discordPreview";

type Props = {
  guild: { id: string; name: string }; busy: boolean; blocked: boolean; online: boolean;
  apps: Connections; roles?: { id: string; name: string }[];
  channels: { id: string; label: string }[];
  setBusy: (value: boolean) => void; saved: (apps: Connections) => void; reload: () => void;
};

export function StreamerPanel({ guild, busy, blocked, online, apps, roles, channels, setBusy, saved, reload }: Props) {
  const { confirm, toast } = useApp();
  const current = apps.panel?.channelId ? apps.panel : undefined;
  const [channel, select] = useState(current?.channelId ?? "");
  const [role, setRole] = useState(current?.adminOnly ? "admin" : current?.roleId || apps.verifiedRoleId || "");
  const [seconds, setSeconds] = useState(String(current?.seconds || 60));
  const [command, setCommand] = useState(current?.command ?? true);
  const [error, setError] = useState("");
  const [pending, setPending] = useState(false);
  const adminOnly = role === "admin";
  const selected = channels.find(c => c.id === channel);
  const access = adminOnly ? "Administrator server" : roles?.find(r => r.id === role)?.name;
  const claim = apps.claim.enabled && channels.find(c => c.id === apps.claim.channelId);
  const valid = Number.isInteger(+seconds) && +seconds >= 30 && +seconds <= 300;
  const changed = channel !== current?.channelId || command !== current?.command || +seconds !== current?.seconds ||
    adminOnly !== current?.adminOnly || (!adminOnly && role !== current?.roleId);
  const action = !current ? "Hubungkan" : !current.enabled ? "Aktifkan" : changed ? "Simpan perubahan" : "Sinkronkan kartu";
  const disabled = busy || blocked || !online;
  async function save(mode: "save" | "pause" | "disconnect") {
    const enabled = mode === "save";
    const disconnect = mode === "disconnect";
    const label = enabled ? action : disconnect ? "Putuskan" : "Jeda";
    if (!await confirm({
      title: label + " Streamer Panel?", confirmLabel: label, danger: disconnect,
      body: <div className="space-y-2">
        <p className="font-medium">{guild.name}</p>
        {enabled ? <>
          <p className="break-all">{selected?.label} · {access}</p>
          <p>Bot memasang atau memperbarui kartu tanpa ping. Perintah /panel {command ? "aktif" : "nonaktif"}. Tautan berlaku {seconds} detik.</p>
        </> : <p>Kartu dan /panel dinonaktifkan. Sesi panel yang terhubung berakhir setelah sinkronisasi. Kanal tetap ada.</p>}
      </div>,
    })) return;
    setBusy(true);
    setPending(true);
    setError("");
    try {
      const result = await api<{ apps: Connections; warning?: string }>("/discord/apps/panel", {
        method: "PUT", confirm: true,
        body: { guildId: guild.id, revision: apps.revision, enabled, channelId: enabled ? channel : disconnect ? "" : current?.channelId,
          panel: enabled ? { adminOnly, roleId: adminOnly ? "" : role, command, seconds: +seconds } : {} },
      });
      saved(result.apps);
      toast(result.warning || "Streamer Panel diperbarui.", result.warning ? "info" : "success");
    } catch (e) {
      setError((e as Error).message);
    } finally {
      setBusy(false);
      setPending(false);
    }
  }
  return <Card title={<span className="flex items-center gap-2"><PanelsTopLeft className="size-5 text-fg-muted" {...ICON} />Streamer Panel</span>}
    sub="Masuk lewat tautan pribadi sekali pakai. Anggota harus punya pendaftaran streamer aktif di server ini."
    actions={<Pill tone={current?.enabled ? "success" : current ? "warning" : "neutral"}>{current?.enabled ? "Aktif" : current ? "Dijeda" : "Belum terhubung"}</Pill>}
    bodyClass="space-y-4">
    <fieldset disabled={disabled} className="grid min-w-0 gap-4 md:grid-cols-2 xl:grid-cols-[2fr_1.4fr_1fr]">
      <label className="min-w-0"><span className="label">Kanal kartu login</span>
        <select className="input truncate" value={channel} onChange={e => select(e.target.value)}>
          <option value="">Pilih kanal</option>
          {channel && !selected && <option disabled value={channel}>Kanal tidak tersedia</option>}
          {channels.map(c => <option key={c.id} value={c.id}>{c.label}</option>)}
        </select>
      </label>
      <label className="min-w-0"><span className="label">Role akses</span>
        <select className="input truncate" value={role} onChange={e => setRole(e.target.value)}>
          <option value="">Pilih role</option>
          <option value="admin">Administrator server</option>
          {role && !access && <option disabled value={role}>Role tidak tersedia</option>}
          {roles?.map(r => <option key={r.id} value={r.id}>{r.name}</option>)}
        </select>
      </label>
      <label><span className="label">Masa berlaku (detik)</span>
        <input aria-label="Masa berlaku (detik)" type="number" className="input" min={30} max={300} value={seconds} onChange={e => setSeconds(e.target.value)} />
        {!valid && <span role="alert" className="text-xs text-danger">Masukkan 30–300 detik.</span>}
      </label>
      <label className="flex items-center gap-2"><input type="checkbox" checked={command} onChange={e => setCommand(e.target.checked)} />Aktifkan /panel</label>
      <p className="break-all text-fg-muted xl:col-span-2">Kanal pendaftaran · {claim ? claim.label : "Belum terhubung"}<span className="block text-xs text-fg-subtle">Mengikuti Apps Registrasi streamer. Izin melihat kanal diatur di Kelola Discord.</span></p>
    </fieldset>
    {(!online || !roles || error) && <p role="alert" className="text-warning">{error || (!online ? "Gateway server belum aktif." : "Role belum bisa dimuat.")} <button className="underline" disabled={busy} onClick={reload}>Muat ulang</button></p>}
    <div className="flex flex-wrap gap-2">
      <button className="btn btn-primary" disabled={disabled || !valid || !selected || !access} onClick={() => save("save")}>
        {pending ? <Spinner /> : !current?.enabled ? <Play {...ICON} /> : changed ? <Save {...ICON} /> : <RefreshCw {...ICON} />}{action}
      </button>
      {current?.enabled && <button className="btn btn-ghost" disabled={disabled} onClick={() => save("pause")}><Pause {...ICON} />Jeda</button>}
      {current && <button className="btn btn-danger" disabled={disabled} onClick={() => save("disconnect")}><Link2Off {...ICON} />Putuskan</button>}
    </div>
  </Card>;
}
