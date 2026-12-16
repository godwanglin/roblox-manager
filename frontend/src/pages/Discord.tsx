import { useEffect, useState } from "react";
import { Copy, ExternalLink, Folder, Hash, LogOut, MessageSquare, Plus, Volume2 } from "lucide-react";
import { Alert, Avatar, Card, Empty, Field, ICON, Loading, PageHead, Pill, Spinner } from "../components/ui";
import { api } from "../lib/api";
import { type Channel } from "../lib/discordPreview";
import { useDiscordChannels } from "../lib/useDiscordChannels";
import { useApp } from "../lib/app";
import { ChannelTree } from "./ChannelTree";
import { ChannelAccess, accessHint, type Access } from "./ChannelAccess";
import { CategoryTemplate, formatCategory } from "./CategoryTemplate";
import { DiscordApps } from "./DiscordApps";
import { TicketPage } from "./TicketPage";
import { useAsync, useInterval, useLocalState } from "../lib/hooks";

type Guild = { id: string; name: string; icon: string; canManage: boolean };
type Directory = { guilds: Guild[]; defaultId: string; inviteUrl: string; localApps?: boolean };
const path = "/discord/channels";
const kinds = [
  { type: 0, label: "Teks", icon: Hash },
  { type: 2, label: "Suara", icon: Volume2 },
  { type: 4, label: "Kategori", icon: Folder },
];
const emojis = ["💬", "📢", "📜", "🎮", "🎧", "🎤", "🎨", "🤖", "💭", "📬", "💰", "💦", "📄", "🌐", "🏆", "‼️"];
export function Discord({ apps, ticket }: { apps: boolean; ticket: boolean }) {
  const manage = !apps && !ticket;
  const { toast, confirm } = useApp();
  const [saved, save] = useLocalState("hihu.discord.guild.live", "");
  const [busy, setBusy] = useState(false);

  const { data, error, loading, reload } = useAsync(signal => api<Directory>("/discord/guilds", { signal }), []);
  useInterval(() => {
    if (!document.hidden && !loading) reload();
  }, 15000);
  useEffect(() => {
    const refresh = () => { if (!document.hidden) reload(); };
    window.addEventListener("focus", refresh);
    document.addEventListener("visibilitychange", refresh);
    return () => {
      window.removeEventListener("focus", refresh);
      document.removeEventListener("visibilitychange", refresh);
    };
  }, [reload]);
  const guilds = data?.guilds ?? [];
  const selected = guilds.find(g => g.id === (saved || data?.defaultId)) ?? (!saved ? guilds[0] : undefined);
  useEffect(() => {
    if (selected && !saved) save(selected.id);
  }, [selected, saved, save]);
  const invite = data?.inviteUrl;
  const local = !manage && data?.localApps === true;
  async function leave(guild: Guild) {
    if (!await confirm({
      title: "Keluarkan Eclipse Warden?", confirmLabel: "Keluarkan bot", danger: true, typeToConfirm: guild.name,
      body: <p>Eclipse Warden keluar dari {guild.name}. Fitur bot di server ini berhenti sampai bot diundang lagi.{guild.id === data?.defaultId ? " Ini server utama dashboard." : ""}</p>,
    })) return;
    setBusy(true);
    try {
      await api(`/discord/guilds/${guild.id}/bots/warden`, { method: "DELETE", confirm: true });
      save("");
      toast("Eclipse Warden sudah keluar dari server.");
      reload();
    } catch (e) {
      toast((e as Error).message, "danger");
    } finally {
      setBusy(false);
    }
  }
  async function copyInvite() {
    if (!invite) return;
    try {
      await navigator.clipboard.writeText(invite);
      toast("Tautan undangan disalin.");
    } catch {
      await confirm({
        title: "Salin tautan undangan", confirmLabel: "Selesai",
        body: <input aria-label="Tautan undangan" className="input" readOnly autoFocus onFocus={e => e.currentTarget.select()} value={invite} />,
      });
    }
  }
  return <>
    <PageHead title={ticket ? "Ticket" : apps ? "Apps" : "Kelola Discord"} sub={ticket ? "Tangani permintaan bantuan, balas melalui Eclipse Warden, dan periksa transkrip." : apps ? "Hubungkan fitur Eclipse Warden ke kanal yang sudah ada. Dua fitur boleh memakai kanal yang sama." : "Kanal diperbarui setiap 10 detik dan saat kembali ke tab ini."}
      actions={invite && <>
        <button className="btn btn-ghost" onClick={copyInvite}><Copy className="size-4" {...ICON} />Salin tautan</button>
        <a className="btn btn-primary" href={invite} target="_blank" rel="noopener noreferrer">
          <ExternalLink className="size-4" {...ICON} />Undang bot
        </a>
      </>} />
    <div className="space-y-4">
      {error && <Alert title="Gagal memuat daftar server" action={<button className="btn btn-ghost" onClick={reload}>Coba lagi</button>}>{error}</Alert>}
      {!data && loading && <Loading text="Memuat server Discord" />}
      {data && !invite && <Alert tone="warning" title="Tautan undangan belum tersedia">Coba muat ulang daftar server.</Alert>}
      {data && !guilds.length && <Empty icon={MessageSquare} title="Bot belum bergabung ke server" text="Klik Undang bot, lalu pilih server di Discord." />}
      {!!guilds.length && <Card>
        <div className="flex flex-wrap items-center gap-3">
          {selected && <Avatar name={selected.name} size="size-11" src={selected.icon ? "https://cdn.discordapp.com/icons/" + selected.id + "/" + selected.icon + ".png?size=128" : undefined} />}
          <div className="min-w-0 flex-1 basis-48">
            <label className="label" htmlFor="guild">Server Discord · {guilds.length}</label>
            <select id="guild" className="input truncate" disabled={busy} value={selected?.id ?? ""} onChange={e => save(e.target.value)}>
              {!selected && <option disabled value="">Pilih server tujuan</option>}
              {guilds.map(g => <option key={g.id} value={g.id}>{g.name} · {g.id}</option>)}
            </select>
          </div>
          {selected && <div className="flex flex-wrap items-center gap-2">
            <span className="text-xs text-fg-muted sm:hidden">ID {selected.id}</span>
            {local ? <Pill tone="info">Discord langsung</Pill> : manage && <Pill tone={selected.canManage ? "success" : "warning"}>{selected.canManage ? "Bisa kelola kanal" : "Hanya lihat"}</Pill>}
            {manage && <button className="btn btn-danger" disabled={busy} onClick={() => leave(selected)}><LogOut className="size-4" {...ICON} />Keluarkan bot</button>}
          </div>}
        </div>
      </Card>}
      {manage && selected?.canManage && <Alert tone="warning" title="Terhubung langsung ke Discord">Setelah dikonfirmasi, perubahan kanal dan kategori langsung berlaku di {selected.name}.</Alert>}
      {manage && selected && !selected.canManage && <Alert tone="warning" title="Bot belum bisa membuat kanal">Aktifkan izin Lihat Kanal dan Kelola Kanal untuk bot di server ini.</Alert>}
      {ticket && selected && <TicketPage key={selected.id} guild={selected} blocked={!!error} busy={busy} setBusy={setBusy} />}
      {apps && selected && <DiscordApps key={selected.id} guild={selected} local={local} blocked={!!error} busy={busy} setBusy={setBusy} />}
      {manage && selected && <ChannelEditor key={selected.id} guild={selected} blocked={!!error || !selected.canManage} busy={busy} setBusy={setBusy} />}
    </div>
  </>;
}

function ChannelEditor({ guild, blocked, busy, setBusy }: {
  guild: Guild; blocked: boolean; busy: boolean; setBusy: (busy: boolean) => void;
}) {
  const { confirm, toast } = useApp();
  const { data, error, loading, reload } = useDiscordChannels(guild.id, busy);
  const [kind, setKind] = useState(kinds[0]);
  const [raw, setRaw] = useState("");
  const [emoji, setEmoji] = useState("");
  const [framed, setFramed] = useState(true);
  const [parent, setParent] = useState("");
  const [access, setAccess] = useState<Access>("default");

  const [failure, setFailure] = useState("");
  const channels = [...(data?.channels ?? [])].sort((a,b) => (a.position ?? 0) - (b.position ?? 0));
  const categories = channels.filter(c => c.type === 4);
  const category = kind.type === 4;
  const destination = category ? "" : parent;
  const selected = categories.find(c => c.id === destination);
  const title = kind.type === 0 ? raw.trim().toLowerCase().replace(/\s+/g, "-") : raw.trim();
  const prefix = emoji.trim() ? "「" + emoji.trim() + "」" : "";
  const item = { type: kind.type, name: category && framed ? formatCategory(title, prefix) : prefix + title };
  const duplicate = channels.some(c => (c.parent_id || "") === destination && c.type === item.type && c.name.toLowerCase() === item.name.toLowerCase());
  const invalidEmoji = !!emoji.trim() && !/^(?:\p{Regional_Indicator}{2}|[\d#*]\uFE0F?\u20E3|\p{Extended_Pictographic}\uFE0F?\p{Emoji_Modifier}?(?:\u200D\p{Extended_Pictographic}\uFE0F?\p{Emoji_Modifier}?)*)$/u.test(emoji.trim());
  const problem = invalidEmoji ? "Pilih satu emoji atau kosongkan kolom."
    : title && !item.name ? "Isi nama kategori."
    : [...item.name].length > 100 ? "Nama lengkap termasuk simbol dan emoji maksimal 100 karakter."
    : duplicate ? "Nama ini sudah dipakai di tujuan yang sama."
    : destination && !selected ? "Pilih ulang kategori tujuan." : "";
  const server = data && (data.name || "Server Discord") + " · " + data.guildId;
  const preview = title && <div className="flex items-center gap-2 rounded-control bg-sidebar px-3 py-2">
    <kind.icon className="size-4 shrink-0 text-fg-subtle" {...ICON} />
    <span className="break-all">{item.name}</span>
  </div>;

  async function create() {
    if (!data || data.guildId !== guild.id || blocked || !title || problem || busy || error) return;
    const ok = await confirm({
      title: category ? "Buat kategori di Discord?" : "Buat kanal di Discord?",
      body: <><p className="break-words">{server}</p>
        <p>{selected ? "Kategori tujuan: " + selected.name : "Di tingkat utama server"}</p>
        {preview}{!category && <p>{accessHint(access, kind.type === 2)}</p>}<p>Perubahan langsung berlaku di Discord.</p></>,
      confirmLabel: "Buat di Discord",
    });
    if (!ok) return;
    setBusy(true);
    setFailure("");
    try {
      const created = await api<Channel>(path, {
        method: "POST", confirm: true, body: { ...item, guildId: data.guildId, parent_id: destination, access: category ? undefined : access },
      });
      toast(created.name + " berhasil dibuat di Discord.");
      setRaw("");
      setEmoji("");
      setAccess("default");
      if (category) {
        setParent(created.id);
        setKind(kinds[0]);
      }
    } catch (e) {
      setFailure((e as Error).message);
    } finally {
      setBusy(false);
      reload();
    }
  }

  return <>
    {error && <Alert title="Gagal memuat server" action={<button className="btn btn-ghost" onClick={reload}>Coba lagi</button>}>{error}</Alert>}
    {!data && loading && <Loading text="Memuat kanal Discord" />}
    {data && <div className="grid items-start gap-4 xl:grid-cols-[3fr_2fr]">
      <Card title="Buat di Discord" sub="Pilih jenis dan atur tampilan namanya.">
        <fieldset disabled={blocked || busy || !!error} className="min-w-0 space-y-4">
          <div className="grid grid-cols-3 gap-1 rounded-control border border-line bg-canvas p-1">
            {kinds.map(k => <button key={k.type} aria-pressed={kind === k}
              onClick={() => { setKind(k); setFailure(""); }}
              className={"flex items-center justify-center gap-1.5 rounded-md py-2 text-[13px] transition-colors duration-150 " +
                (kind === k ? "bg-surface-2 text-fg" : "text-fg-muted hover:bg-hover")}>
              <k.icon className="size-4" {...ICON} />{k.label}
            </button>)}
          </div>
          {!category && <Field label="Kategori tujuan" htmlFor="parent">
            <select id="parent" className="input" value={parent} onChange={e => setParent(e.target.value)}>
              <option value="">Tanpa kategori</option>
              {parent && !selected && <option disabled value={parent}>Kategori sudah tidak tersedia</option>}
              {categories.map(c => <option key={c.id} value={c.id}>{c.name}</option>)}
            </select>
          </Field>}
          {!category && <ChannelAccess value={access} onChange={setAccess} voice={kind.type === 2} />}
          <div className="grid grid-cols-[4.5rem_minmax(0,1fr)] gap-3">
            <Field label="Emoji" htmlFor="emoji"><input id="emoji" className="input text-center" maxLength={32}
              value={emoji} onChange={e => setEmoji(e.target.value)} /></Field>
            <Field label={category ? "Nama kategori" : "Nama kanal"} htmlFor="name">
              <input id="name" className="input" value={raw} onChange={e => setRaw(e.target.value)} />
            </Field>
          </div>
          <div>
            <div className="grid grid-cols-8 gap-1.5 max-[370px]:grid-cols-4">{emojis.map(icon => <button key={icon} aria-label={"Gunakan " + icon}
              aria-pressed={emoji === icon} onClick={() => setEmoji(icon)}
              className={"grid h-9 place-items-center rounded-control text-base hover:bg-hover " +
                (emoji === icon ? "bg-accent-soft ring-1 ring-accent" : "bg-surface-2")}>{icon}</button>)}</div>
            <p className="mt-2 text-xs text-fg-muted">Pilih atau tempel emoji. Kosongkan jika tidak perlu.</p>
          </div>
          {category && <CategoryTemplate checked={framed} onChange={setFramed} />}
          {title && <div><p className="label">Pratinjau</p>{preview}</div>}
          {problem && <p role="alert" className="text-sm text-danger">{problem}</p>}
          {failure && <Alert title="Pembuatan terhenti">{failure}</Alert>}
          <button className="btn btn-primary" disabled={!title || !!problem} onClick={create}>
            {busy ? <Spinner /> : <Plus className="size-4" {...ICON} />}
            {busy ? "Membuat…" : category ? "Buat kategori" : "Buat kanal"}
          </button>
        </fieldset>
      </Card>
      <Card title="Struktur server" sub={categories.length + " kategori · " + (channels.length - categories.length) + " kanal"}
        actions={loading ? <Spinner /> : <Pill>{error ? "Data lama" : "Discord"}</Pill>}>
        <ChannelTree channels={channels} guild={guild} reload={reload}
          disabled={busy || blocked || !!error} setBusy={setBusy}
          add={id => {
            setKind(kinds[0]); setParent(id); setFailure("");
            requestAnimationFrame(() => document.getElementById("name")?.focus());
          }} />
      </Card>
    </div>}
  </>;
}
