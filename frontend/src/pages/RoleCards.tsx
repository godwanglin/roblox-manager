import { useState } from "react";
import { ArrowDown, ArrowUp, BadgeCheck, Plus, RefreshCw, Trash2 } from "lucide-react";
import { Alert, Card, ICON, Pill, Spinner } from "../components/ui";
import { useApp } from "../lib/app";
import { useAsync } from "../lib/hooks";
import { api } from "../lib/api";
import type { Connections } from "../lib/discordPreview";

type Role = { id: string; name: string };
type Button = { roleId: string; label: string; emoji: string };
type Category = { title: string; description: string; color: string; image: string; multiple: boolean; buttons: Button[] };
type Panel = { channelId: string; enabled: boolean; cards: Category[] };
type Apps = Connections & { rolePanel?: Panel };
type Props = {
  guild: Role; online: boolean; apps: Apps; channels: { id: string; label: string }[];
  busy: boolean; blocked: boolean; setBusy: (v: boolean) => void; saved: (apps: Apps) => void;
};

function move<T>(items: T[], index: number, delta: number) {
  const copy = [...items];
  copy.splice(index + delta, 0, ...copy.splice(index, 1));
  return copy;
}

function Order({ name, index, count, shift, remove }: {
  name: string; index: number; count: number; shift: (delta: number) => void; remove: () => void;
}) {
  return <div className="flex items-center gap-1">
    <button className="btn btn-sm btn-ghost" aria-label={"Naikkan " + name} disabled={!index} onClick={() => shift(-1)}><ArrowUp {...ICON} className="size-4" /></button>
    <button className="btn btn-sm btn-ghost" aria-label={"Turunkan " + name} disabled={index === count - 1} onClick={() => shift(1)}><ArrowDown {...ICON} className="size-4" /></button>
    <button className="btn btn-sm btn-danger" aria-label={"Hapus " + name} onClick={remove}><Trash2 {...ICON} className="size-4" /></button>
  </div>;
}

const emptyButton = (): Button => ({ roleId: "", label: "", emoji: "" });

export function RoleCards({ guild, apps, online, channels, busy, blocked, setBusy, saved }: Props) {
  const { confirm, toast } = useApp();
  const original = apps.rolePanel;
  const active = !!original?.enabled;
  const [cards, setCards] = useState<Category[]>(original?.cards ?? []);
  const [channelId, select] = useState(original?.channelId ?? "");
  const [index, focus] = useState(0);
  const [error, setError] = useState("");
  const [pending, setPending] = useState(false);
  const [roleName, setRoleName] = useState("");
  const [roleError, setRoleError] = useState("");
  const options = useAsync(async signal => {
    const res = await api<{ guildId: string; roles: Role[]; emojis: string[] }>("/discord/role-cards", { signal, query: { guildId: guild.id } });
    if (res.guildId !== guild.id) throw new Error("Server berubah. Muat ulang halaman.");
    return res;
  }, [guild.id]);
  const roles = options.data?.roles ?? [];
 const emojis = options.data?.emojis ?? [];
  async function createRole() {
    const name = roleName.trim();
    if (!name || !await confirm({ title: "Buat role di Discord?", confirmLabel: "Buat role",
      body: <p className="break-words">Role “{name}” langsung dibuat di {guild.name} tanpa izin tambahan. Kartu belum diterbitkan.</p> })) return;
    setBusy(true);
    setRoleError("");
    try {
      await api<Role>("/discord/member-roles", { method: "POST", query: { guildId: guild.id }, body: { name }, confirm: true });
      setRoleName("");
      options.reload();
      toast("Role dibuat. Pilih role di daftar pilihan.");
    } catch (e) {
      setRoleError((e as Error).message);
    } finally {
      setBusy(false);
    }
  }
  const channel = channels.find(c => c.id === channelId);
  const used = new Set(cards.flatMap(c => c.buttons.map(b => b.roleId)));
  const current = cards[index];
  const invalid = cards.findIndex(c => !c.title.trim() || !c.buttons.length ||
    c.buttons.some(b => !b.emoji.trim() || !b.label.trim() || !roles.some(r => r.id === b.roleId)));
  const changed = channelId !== (original?.channelId ?? "") || JSON.stringify(cards) !== JSON.stringify(original?.cards ?? []);
  function update(patch: Partial<Category>) {
    setCards(cards.map((c, i) => i === index ? { ...c, ...patch } : c));
  }
  function add() {
    const color = getComputedStyle(document.documentElement).getPropertyValue("--eclipse-dawn").trim();
    setCards([...cards, { title: "", description: "", color, image: "", multiple: true, buttons: [emptyButton()] }]);
    focus(cards.length);
  }
  async function remove() {
    if (!await confirm({ title: "Hapus kategori?", danger: true, confirmLabel: "Hapus",
      body: <p>{current.title || "Kategori ini"} akan dihapus dari editor. Perubahan berlaku setelah disimpan. Role anggota tetap ada.</p> })) return;
    setCards(cards.filter((_, i) => i !== index));
    focus(Math.max(0, index - 1));
  }
  async function save(enabled: boolean) {
    const label = enabled ? active ? "Sinkronkan" : "Terbitkan" : active ? "Nonaktifkan" : "Simpan draf";
    if (!await confirm({ title: label + " Get Roles?", confirmLabel: label, danger: active && (!enabled || channelId !== original?.channelId || cards.length < original.cards.length),
      body: <>
        <p className="break-all">{guild.name} · {channel?.label || "Tanpa kanal"} · {cards.length} kategori</p>
        {enabled && <p>Bot akan memasang satu pesan per kategori tanpa ping. Anggota bisa mengambil dan melepas role lewat reaksi emoji. Pastikan akses kanal setiap role sesuai.</p>}
        {active && <p>Pesan lama yang tidak dipakai akan dihapus. Role yang sudah dimiliki anggota tetap ada.</p>}
        {!enabled && <p>Pengaturan disimpan tanpa menerbitkan kartu.</p>}
      </> })) return;
    setBusy(true);
    setPending(true);
    setError("");
    try {
      const result = await api<{ apps: Apps; warning?: string }>("/discord/role-cards", {
        method: "PUT", confirm: true, query: { guildId: guild.id },
        body: { channelId, enabled, cards: cards.map(c => ({ ...c, multiple: true })), revision: apps.revision },
      });
      saved(result.apps);
      toast(result.warning || (enabled ? "Kartu Get Roles tersinkron." : "Pengaturan Get Roles tersimpan."), result.warning ? "info" : "success");
    } catch (e) {
      setError((e as Error).message);
    } finally {
      setBusy(false);
      setPending(false);
    }
  }

  return <Card title={<span className="flex items-center gap-2"><BadgeCheck {...ICON} className="size-5 text-fg-muted" />Get Roles</span>}
    sub="Satu kartu per kategori. Anggota memilih role lewat reaksi emoji di Discord."
    actions={<Pill tone={active && online ? "success" : "neutral"}>{active ? online ? "Aktif" : "Gateway offline" : original?.cards.length ? "Draf" : "Belum terhubung"}</Pill>}>
    <fieldset disabled={busy || blocked} className="min-w-0 space-y-4">
      <div className="flex flex-wrap items-end gap-3">
        <label className="min-w-0 grow"><span className="label">Kanal Get Roles</span>
          <select className="input truncate" value={channelId} onChange={e => select(e.target.value)}>
            <option value="">Tanpa kanal</option>
            {channelId && !channel && <option value={channelId} disabled>Kanal tidak tersedia</option>}
            {channels.map(c => <option key={c.id} value={c.id}>{c.label} · {c.id}</option>)}
          </select>
        </label>
        <button className="btn btn-ghost" disabled={options.loading} onClick={options.reload}>
          {options.loading ? <Spinner /> : <RefreshCw {...ICON} className="size-4" />}Muat ulang role
        </button>
      </div>
      {options.error ? <Alert title="Gagal membaca role">{options.error}</Alert> :
        !options.loading && !roles.length && <Alert tone="info" title="Belum ada role yang bisa dipilih">Buat role anggota di bawah ini. Hanya role biasa di bawah posisi bot yang bisa dipilih.</Alert>}
      <div className="flex flex-wrap items-end gap-3">
        <label className="min-w-0 grow"><span className="label">Nama role baru</span>
          <input className="input" maxLength={100} value={roleName} onChange={e => setRoleName(e.target.value)} />
        </label>
        <button className="btn btn-ghost" disabled={!online || !roleName.trim() || options.loading || !!options.error} onClick={createRole}>
          <Plus {...ICON} className="size-4" />Buat role
        </button>
      </div>
      {roleError && <Alert title="Gagal membuat role">{roleError}</Alert>}
      <div className="flex flex-wrap gap-2 border-t border-line pt-4">
        {cards.map((c, i) => <button key={i} aria-pressed={i === index} className={"btn btn-sm max-w-full " + (i === index ? "btn-primary" : "btn-ghost")}
          onClick={() => focus(i)}><span className="truncate">{i + 1}. {c.title || "Kategori baru"}</span></button>)}
        <button className="btn btn-sm btn-ghost" disabled={cards.length >= 10} onClick={add}><Plus {...ICON} className="size-4" />Tambah kategori</button>
      </div>
      {current && <div className="grid min-w-0 gap-5 xl:grid-cols-[minmax(0,3fr)_minmax(0,2fr)]">
        <div className="min-w-0 space-y-4">
          <div className="flex items-center justify-between gap-2">
            <strong>Kategori {index + 1}</strong>
            <Order name="kategori" count={cards.length} index={index} shift={delta => { setCards(move(cards, index, delta)); focus(index + delta); }} remove={remove} />
          </div>
          <div className="grid grid-cols-[minmax(0,1fr)_4rem] gap-3">
            <label><span className="label">Judul kategori</span><input className="input" maxLength={256} value={current.title} onChange={e => update({ title: e.target.value })} /></label>
            <label><span className="label">Warna</span><input className="input cursor-pointer" type="color" value={current.color} onChange={e => update({ color: e.target.value })} /></label>
          </div>
          <label className="block"><span className="label">Deskripsi</span><textarea className="input min-h-20" maxLength={4096} value={current.description} onChange={e => update({ description: e.target.value })} /></label>
          <label className="block"><span className="label">URL logo HTTPS (opsional)</span><input type="url" className="input" maxLength={2048} value={current.image} onChange={e => update({ image: e.target.value.trim() })} /></label>
          <Buttons emojis={emojis} buttons={current.buttons} roles={roles} used={used} change={buttons => update({ buttons })} />
        </div>
        <div className="min-w-0">
          <p className="label">Pratinjau Discord</p>
          <div className="space-y-2 break-words rounded-control border-l-4 bg-sidebar p-4" style={{ borderLeftColor: current.color }}>
            <p className="font-semibold">{current.title || "Judul kategori"}</p>
            <p className="whitespace-pre-wrap text-fg-muted">{current.description}</p>
            {current.image.startsWith("https://") && <a className="text-xs underline" href={current.image} target="_blank" rel="noopener noreferrer">Lihat gambar</a>}
            <p className="text-xs text-fg-muted">Pilih beberapa role. Hapus reaksi untuk melepas.</p>
          </div>
          <p className="mt-3 font-medium">Reaksi</p>
          <p className="mt-1 text-xs text-fg-muted">Klik emoji di bawah kartu untuk mengambil role.</p>
          <ul className="mt-2 divide-y divide-line rounded-control border border-line">{current.buttons.map((b, i) =>
            <li key={i} className="truncate px-3 py-2"><ReactionIcon value={b.emoji} /> = @{roles.find(r => r.id === b.roleId)?.name || b.label || "Role"}</li>)}</ul>
        </div>
      </div>}
      {invalid >= 0 && !options.loading && <p className="text-xs text-fg-muted">Lengkapi judul, role, emoji, dan label pilihan di kategori {invalid + 1}.</p>}
      {!online && <p className="text-xs text-fg-muted">Penerbitan memerlukan gateway aktif di server ini.</p>}
      {error && <Alert title="Gagal menyimpan">{error}</Alert>}
      <div className="flex flex-wrap items-center gap-2 border-t border-line pt-4">
        <button className="btn btn-primary" disabled={!online || !channel || !cards.length || invalid >= 0 || !!options.error || options.loading} onClick={() => save(true)}>
          {pending && <Spinner />}{active ? "Sinkronkan kartu" : "Terbitkan kartu"}
        </button>
        <button className={"btn " + (active ? "btn-danger" : "btn-ghost")} disabled={(!active && !changed) || (invalid >= 0 && changed)} onClick={() => save(false)}>
          {active ? "Nonaktifkan dan simpan" : "Simpan draf"}
        </button>
        {changed && <span className="text-xs text-fg-muted">Belum disimpan</span>}
      </div>
    </fieldset>
  </Card>;
}

function Buttons({ buttons, roles, used, change, emojis }: { emojis: string[]; buttons: Button[]; roles: Role[]; used: Set<string>; change: (items: Button[]) => void }) {
  const { confirm } = useApp();
  const edit = (index: number, patch: Partial<Button>) => change(buttons.map((b, i) => i === index ? { ...b, ...patch } : b));
  return <div className="space-y-3">
    <p className="font-medium">Pilihan role · {buttons.length}/20</p>
    {buttons.map((b, i) => <div key={i} className="grid grid-cols-[5rem_minmax(0,1fr)] items-end gap-2 rounded-control border border-line p-3 sm:grid-cols-[5rem_minmax(0,1fr)_auto]">
      <label className="col-span-full"><span className="label">Role Discord {i + 1}</span>
        <select className="input truncate" value={b.roleId} onChange={e => {
          const role = roles.find(r => r.id === e.target.value);
          if (role) edit(i, { roleId: role.id, label: role.name.slice(0, 80) });
        }}>
          <option value="" disabled>Pilih role</option>
          {b.roleId && !roles.some(r => r.id === b.roleId) && <option disabled value={b.roleId}>Tidak tersedia · {b.roleId}</option>}
          {roles.map(r => <option key={r.id} value={r.id} disabled={used.has(r.id) && b.roleId !== r.id}>{r.name} · {r.id}</option>)}
        </select>
      </label>
      {!!emojis.length && <div className="col-span-full flex flex-wrap gap-1">{emojis.map(value => <button key={value} className="btn btn-sm btn-ghost aria-pressed:bg-hover" aria-pressed={value === b.emoji} title={value.split(":")[1]} onClick={() => edit(i, { emoji: value })}><ReactionIcon value={value} /></button>)}</div>}
      <label><span className="label">Emoji</span><input className="input" value={b.emoji} maxLength={60} onChange={e => edit(i, { emoji: e.target.value.trim() })} /></label>
      <label><span className="label">Label pilihan</span><input className="input" value={b.label} maxLength={80} onChange={e => edit(i, { label: e.target.value })} /></label>
      <Order name={"pilihan " + (i + 1)} count={buttons.length} index={i} shift={delta => change(move(buttons, i, delta))}
        remove={async () => { if (await confirm({ title: "Hapus pilihan?", danger: true, confirmLabel: "Hapus", body: <p>Role di Discord tetap ada.</p> })) change(buttons.filter((_, n) => n !== i)); }} />
    </div>)}
    <button className="btn btn-sm btn-ghost" disabled={buttons.length >= 20} onClick={() => change([...buttons, emptyButton()])}>
      <Plus {...ICON} className="size-4" />Tambah pilihan
    </button>
  </div>;
}

function ReactionIcon({ value }: { value: string }) {
  const match = /^<(a?):(\w+):(\d+)>$/.exec(value);
  return match ? <img alt={match[2]} className="inline-block size-5" src={"https://cdn.discordapp.com/emojis/" + match[3] + (match[1] ? ".gif" : ".png")} /> : <span>{value}</span>;
}
