import { useState } from "react";
import { Eclipse, Gem, Link2, Link2Off, Pause, Play, Radio, Send, Sunset, UserPlus } from "lucide-react";
import { Alert, Card, ICON, Loading, Pill, Spinner } from "../components/ui";
import { api } from "../lib/api";
import { useDiscordChannels } from "../lib/useDiscordChannels";
import { type Connections, type Feature } from "../lib/discordPreview";
import { useApp } from "../lib/app";
import { useAsync, useLocalState } from "../lib/hooks";
import { RoleCards } from "./RoleCards";
import { StreamerPanel } from "./StreamerPanel";
import { AccessGate } from "./AccessGate";

type Guild = { id: string; name: string };
type Greeting = { title: string; description: string; footer: string; banner?: string; thumbnail?: string };
type State = { panelRoles?: { id: string; name: string }[]; guildId: string; online: boolean; apps: Connections; memberEvents: boolean; boostWarning?: string; previews: Partial<Record<Feature, Greeting>> };
type Props = {
  guild: Guild; local: boolean; blocked: boolean; busy: boolean; setBusy: (v: boolean) => void;
};
const features = {
  claim: {
    title: "Registrasi streamer", icon: UserPlus,
    description: "Tampilkan tombol daftar dan formulir Roblox serta TikTok. Permintaan masuk ke menu Streamer.",
    hint: "Bot perlu izin membaca riwayat pesan untuk memperbarui panel.",
  },
  live: {
    title: "Notifikasi TikTok LIVE", icon: Radio,
    description: "Umumkan sesi baru dari semua streamer Mount HIHU yang aktif. Pesan diperbarui saat live berakhir.",
    hint: "Bot perlu izin menyebut @everyone untuk mengumumkan live.",
  },
  welcome: {
    title: "Selamat datang", icon: Eclipse,
    description: "Sapa anggota baru dengan menyebut akun mereka dan menampilkan foto profil di tengah gerhana.",
    hint: "Pesan tidak dikirim untuk akun bot.",
  },
  goodbye: {
    title: "Perpisahan", icon: Sunset,
    description: "Kirim salam perpisahan saat anggota meninggalkan server.",
    hint: "Termasuk anggota yang dikeluarkan, tanpa menyebut alasannya.",
  },
  invite: {
    title: "Tautan Discord", icon: Link2,
    description: "Pasang undangan permanen. Bot memeriksa tautan setiap 5 menit dan memperbarui pesan yang sama jika undangan dicabut.",
    hint: "Bot perlu izin membuat undangan dan membaca riwayat pesan.",
  },
  boosters: {
    title: "Server Boosters", icon: Gem,
    description: "Ucapkan terima kasih setiap kali Discord mengumumkan boost. Pesan menampilkan avatar, jumlah boost, dan level server.",
    hint: "Kanal tujuan ini menerima ucapan bot. Kanal pesan sistem diatur terpisah di Discord.",
  },
};

const tabs = [
  { id: "streamer", label: "Streamer" },
  { id: "community", label: "Komunitas" },
  { id: "roles", label: "Role & akses" },
];

export function DiscordApps(props: Props) {
  const { guild, local } = props;
  const [savedTab, selectTab] = useLocalState("hihu.discord.apps.category." + guild.id, "streamer");
  const active = tabs.some(t => t.id === savedTab) ? savedTab : "streamer";
  const list = useDiscordChannels(guild.id, props.busy);
  const state = useAsync(async signal => {
    const response = await api<State>("/discord/apps", { signal, query: { guildId: guild.id } });
    if (response.guildId !== guild.id) throw new Error("Server berubah. Muat ulang halaman.");

    return response;
  }, [guild.id]);
  const data = state.data;
  const reload = () => { list.reload(); state.reload(); };
  const error = list.error || state.error;
  if (error) return <Alert title="Gagal memuat Apps" action={<button className="btn btn-ghost" onClick={reload}>Coba lagi</button>}>{error}</Alert>;
  if (!data || !list.data || state.loading) return <Loading text="Memuat koneksi aplikasi" />;
  const categories = new Map(list.data.channels.filter(c => c.type === 4).map(c => [c.id, c.name]));
  const channels = list.data.channels.filter(c => c.type === 0 || c.type === 5)
    .sort((a, b) => (a.position ?? 0) - (b.position ?? 0))
    .map(c => ({ ...c, label: [categories.get(c.parent_id ?? ""), "#" + c.name].filter(Boolean).join(" / ") }));
  const renderCards = (ids: Feature[]) => (
    <div className="grid gap-4 xl:grid-cols-2">
      {ids.map(id => <AppCard key={id} {...props} id={id}
        preview={data.previews?.[id]} memberEvents={data.memberEvents} online={data.online}
        warning={id === "boosters" ? data.boostWarning : undefined}
        blocked={props.blocked || (!local && !data.online)}
        channels={channels} apps={data.apps} reload={reload}
        saved={apps => state.setData({ ...data, apps })} />)}
    </div>
  );
  return <>
    {!local && !data.online && <Alert tone="warning" title="Eclipse Warden belum terhubung">Muat ulang setelah bot online untuk mengubah koneksi.</Alert>}
    {local && <Alert tone={data.online ? "info" : "warning"} title={data.online ? "Gateway lokal terhubung" : "Gateway lokal tidak aktif untuk server ini"}>
      {data.online ? "Koneksi tersimpan di komputer ini. Bot memproses pendaftaran dan boost. Pengumuman LIVE tanpa ping. Pendaftaran masuk antrean lokal tanpa mengubah role di game."
        : "Panel dan pesan uji dikirim langsung ke Discord. Pesan otomatis anggota, boost, dan LIVE tidak berjalan dari komputer ini."}
    </Alert>}
    {active === "community" && data.online && !data.memberEvents && <Alert tone="warning" title="Selamat datang dan Perpisahan belum aktif" action={<button className="btn btn-ghost" disabled={props.busy} onClick={reload}>Cek lagi</button>}>
      Aktifkan Server Members Intent di Discord Developer Portal lalu simpan.
      {local ? " Gateway lokal memeriksa izin setiap 30 detik dan akan tersambung ulang otomatis." : " Mulai ulang bot setelah izin aktif."}
    </Alert>}
    {!channels.length && <Alert tone="warning" title="Belum ada kanal yang tersedia">Buat kanal teks atau beri bot akses ke kanal yang sudah ada.</Alert>}
    <div role="tablist" aria-label="Kategori Apps" className="grid grid-cols-3 gap-1 rounded-control border border-line bg-canvas p-1">
      {tabs.map(({ id, label }, index) => (
        <button key={id} type="button" role="tab" id={"tab-" + id} aria-controls={"apps-" + id}
          aria-selected={active === id} tabIndex={active === id ? 0 : -1}
          className={"rounded-control px-1 py-2 text-xs font-medium sm:text-sm " +
            (active === id ? "bg-surface-2 text-fg" : "text-fg-muted hover:bg-hover")}
          onClick={() => selectTab(id)}
          onKeyDown={event => {
            const next = { ArrowRight: (index + 1) % tabs.length, ArrowLeft: (index + tabs.length - 1) % tabs.length,
              Home: 0, End: tabs.length - 1 }[event.key];
            if (typeof next !== "number") return;
            event.preventDefault();
            selectTab(tabs[next].id);
            document.getElementById("tab-" + tabs[next].id)?.focus();
          }}>{label}</button>
      ))}
    </div>
    <section role="tabpanel" id="apps-streamer" aria-labelledby="tab-streamer" hidden={active !== "streamer"} className="space-y-4">
      {renderCards(["claim", "live"])}
      <StreamerPanel key={guild.id + ":" + data.apps.revision} {...props} apps={data.apps}
        roles={data.panelRoles} channels={channels} online={data.online} reload={reload}
        saved={apps => state.setData({ ...data, apps })} />
    </section>
    <section role="tabpanel" id="apps-community" aria-labelledby="tab-community" hidden={active !== "community"}>
      {renderCards(["welcome", "goodbye", "invite", "boosters"])}
    </section>
    <section role="tabpanel" id="apps-roles" aria-labelledby="tab-roles" hidden={active !== "roles"} className="space-y-4">
      <RoleCards {...props} online={data.online} channels={channels} apps={data.apps}
        saved={apps => state.setData({ ...data, apps })} />
      <AccessGate {...props} online={data.online} channels={list.data.channels} apps={data.apps}
        saved={apps => state.setData({ ...data, apps })} />
    </section>
    <p className="text-xs text-fg-muted">Bot perlu izin melihat kanal, mengirim pesan, dan menyematkan tautan. Memutus koneksi tidak menghapus kanal.</p>
  </>;
}

function AppCard({ guild, local, id, apps, channels, blocked, busy, setBusy, saved, reload, preview, memberEvents, online, warning }: Props & {
  preview?: Greeting; memberEvents: boolean; online: boolean; warning?: string;
  id: Feature; apps: Connections; channels: { id: string; label: string }[];
  saved: (apps: Connections) => void; reload: () => void;
}) {
  const { confirm, toast } = useApp();
  const current = apps[id];
  const [selected, select] = useState(current.channelId);
  const [pending, setPending] = useState(false);
  const [error, setError] = useState("");
  const { title, icon: Icon, description, hint } = features[id];
  const missing = current.channelId && !channels.some(c => c.id === current.channelId);
  const channel = channels.find(c => c.id === selected);
  const changed = selected !== current.channelId;
  const label = !current.channelId ? "Hubungkan" : changed ? "Pindahkan" : current.enabled ? "Jeda" : "Aktifkan";
  const pausing = !changed && current.enabled;
  const Action = changed || !current.channelId ? Link2 : pausing ? Pause : Play;
  const boost = id === "boosters";
  const status = warning ? "Periksa pengaturan" : preview && !boost && !memberEvents ? "Tujuan tersimpan" : online ? "Aktif"
    : id === "claim" || id === "invite" ? "Panel terpasang" : "Tujuan tersimpan";

  async function testMessage() {
    if (!preview || !current.enabled || changed || busy || blocked || !channel) return;
    if (!await confirm({
      title: "Kirim pesan uji?", confirmLabel: "Kirim tanpa ping",
      body: <><p className="break-all">{guild.name} · {channel.label}</p>
        <p>Pesan contoh “{preview.title}” akan terlihat di Discord. Nama Luna hanya contoh dan tidak memicu ping.</p></>,
    })) return;
    setBusy(true);
    setError("");
    try {
      await api("/discord/apps/" + id + "/test", {
        method: "POST", confirm: true, body: { guildId: guild.id, revision: apps.revision },
      });
      toast("Pesan uji terkirim tanpa ping.");
    } catch (e) {
      setError((e as Error).message);
    } finally {
      setBusy(false);
    }
  }

  async function update(unlink: boolean) {
    if (blocked || busy) return;
    const enabled = !unlink && !pausing;
    const channelId = unlink ? "" : selected;
    const action = unlink ? "Putuskan" : label;
    const target = channels.find(c => c.id === channelId)?.label;
    const ok = await confirm({
      title: action + " koneksi?", confirmLabel: action, danger: unlink || pausing,
      body: <>
        <p className="break-all font-medium text-fg">{guild.name} · {guild.id}</p>
        <p className="break-all">{title}{target && " · " + target}</p>
        {local && <p>Koneksi ini disimpan di komputer lokal.</p>}
        {id === "invite" ? <p>{unlink || pausing ? "Pemeriksaan otomatis berhenti. Undangan lama tetap berlaku sampai dicabut di Discord." : "Bot akan memasang undangan permanen tanpa ping dan menggantinya jika dicabut. Jeda koneksi sebelum mencabut undangan secara permanen."}</p>
          : unlink ? <p>Tujuan akan dilepas. Kanal dan riwayat pesan tetap ada.</p>
          : pausing ? <p>Kanal tetap tersimpan. Fitur berhenti sampai diaktifkan lagi.</p>
          : boost ? <p>{!online ? "Tujuan tersimpan. Ucapan otomatis memerlukan gateway aktif." : "Bot akan menyebut pemberi boost setiap kali Discord mengirim notifikasi boost."}</p>
          : preview ? <p>{memberEvents ? "Pesan akan dikirim saat anggota " + (id === "welcome" ? "bergabung." : "keluar.") : "Pesan otomatis belum berjalan. Setelah tersimpan, kamu bisa mengirim pesan uji."}</p>
          : id === "claim" ? <p>Bot akan memasang panel pendaftaran di kanal tujuan.</p>
          : local ? <p>{online ? "Bot akan mengumumkan LIVE tanpa ping." : "Kanal LIVE akan dicantumkan di panel. Pemantau LIVE belum berjalan."}</p>
          : <p>Setiap sesi live baru dari daftar streamer Mount HIHU akan diumumkan dengan @everyone di kanal ini.</p>}
        {id === "claim" && current.enabled && <p>Tombol pendaftaran sebelumnya akan dinonaktifkan.</p>}
        {id === "live" && apps.claim.enabled && <p>Bot juga akan memperbarui keterangan di panel registrasi.</p>}
      </>,
    });
    if (!ok) return;
    setPending(true);
    setBusy(true);
    setError("");
    try {
      const result = await api<{ apps: Connections; warning?: string }>("/discord/apps/" + id, {
        method: "PUT", confirm: true, body: { guildId: guild.id, channelId, enabled, revision: apps.revision },
      });
      saved(result.apps);
      select(result.apps[id].channelId);
      toast(result.warning || title + " berhasil diperbarui.", result.warning ? "info" : "success");
    } catch (e) {
      setError((e as Error).message);
    } finally {
      setPending(false);
      setBusy(false);
    }
  }

  return <Card title={<span className="flex items-center gap-2"><Icon className="size-5 text-fg-muted" {...ICON} />{title}</span>}
    actions={<Pill tone={missing ? "danger" : current.enabled && warning ? "warning" : current.enabled ? "success" : "neutral"}>
      {missing ? "Kanal tidak ditemukan" : current.enabled ? status : current.channelId ? "Dijeda" : "Belum terhubung"}
    </Pill>} bodyClass="space-y-4">
    <p className="text-fg-muted">{local && id === "claim" ? "Pasang panel pendaftaran dengan tombol Daftar streamer dan Komunitas Roblox."
      : local && id === "live" ? (online ? "Umumkan sesi LIVE dari daftar streamer lokal tanpa ping." : "Pilih kanal yang ditautkan di panel registrasi. Notifikasi otomatis belum berjalan dari sini.") : description}</p>
    <div>
      <label htmlFor={id} className="label">Kanal tujuan</label>
      <select id={id} className="input truncate" value={selected} disabled={busy || !channels.length}
        onChange={e => { select(e.target.value); setError(""); }}>
        <option value="" disabled>Pilih kanal</option>
        {missing && <option disabled value={current.channelId}>Tidak tersedia · {current.channelId}</option>}
        {channels.map(c => <option key={c.id} value={c.id}>{c.label} · {c.id}</option>)}
      </select>
      <p className="mt-1.5 text-xs text-fg-subtle">{local && id === "live" ? "Pengujian lokal tidak menyebut @everyone." : hint}</p>
    </div>
    {warning && <Alert tone="warning" title="Periksa notifikasi boost" action={<button className="btn btn-ghost" disabled={busy} onClick={reload}>Cek lagi</button>}>{warning}</Alert>}
    {preview && <div>
      <p className="label">Pratinjau pesan</p>
      {!boost && <p className="mb-2 font-semibold">{preview.title}</p>}
      <div className={"flow-root space-y-2 rounded-control border-l-4 bg-sidebar p-4 break-words " +
        (id === "goodbye" ? "border-l-[var(--eclipse-dusk)]" : "border-l-[var(--eclipse-dawn)]")}>
        {preview.thumbnail && <img alt="" className="float-right ml-3 size-14 rounded-control sm:size-20" src={preview.thumbnail} />}
        {boost && <p className="flex items-center gap-2 font-semibold">
          {preview.banner && <img alt="" className="size-6 shrink-0" src={"data:image/gif;base64," + preview.banner} />}
          {preview.title}
        </p>}
        <p className="whitespace-pre-line leading-relaxed text-fg-muted">{preview.description}</p>
        {!boost && preview.banner && <img src={"data:image/jpeg;base64," + preview.banner} width={724} height={241} alt="" className="w-full rounded-md" />}
        <p className="text-xs text-fg-subtle">{preview.footer}</p>
      </div>
      <p className="mt-1.5 text-xs text-fg-subtle">{boost ? "Ikon animasi" : "Banner"} memerlukan izin Lampirkan File.</p>
    </div>}
    {error && <Alert title="Permintaan gagal" action={<button className="btn btn-ghost" onClick={reload}>Muat ulang</button>}>{error}</Alert>}
    <div className="flex flex-wrap gap-2 border-t border-line pt-4">
      <button className={"btn " + (pausing ? "btn-ghost" : "btn-primary")} disabled={busy || blocked || (!channel && !pausing)}
        onClick={() => update(false)}>
        {pending ? <Spinner /> : <Action className="size-4" {...ICON} />}{label}
      </button>
      {preview && current.enabled && !changed && channel && <button className="btn btn-ghost" disabled={busy || blocked} onClick={testMessage}>
        <Send className="size-4" {...ICON} />Kirim pesan uji
      </button>}
      {current.channelId && <button className="btn btn-danger" disabled={busy || blocked} onClick={() => update(true)}>
        <Link2Off className="size-4" {...ICON} />Putuskan
      </button>}
    </div>
  </Card>;
}
