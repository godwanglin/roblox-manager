import { useEffect, useLayoutEffect, useRef, useState, type MouseEvent } from "react";
import { CategoryTemplate, categoryTitle, formatCategory } from "./CategoryTemplate";
import { createPortal } from "react-dom";
import { ChevronDown, Copy, Ellipsis, Folder, Hash, Megaphone, MessageSquare, Pencil, Plus, Trash2, Volume2, Eye, Lock, RotateCcw } from "lucide-react";
import { ChannelAccess, accessHint, type Access } from "./ChannelAccess";
import { Empty, Field, ICON, Modal, Spinner } from "../components/ui";
import { api } from "../lib/api";
import { useApp } from "../lib/app";
import type { Channel } from "../lib/discordPreview";
import { ChannelPermissions } from "./ChannelPermissions";

type Props = {
  guild: { id: string; name: string }; channels: Channel[]; disabled: boolean;
  setBusy: (value: boolean) => void; reload: () => void; add: (id: string) => void;
};
type Menu = { item: Channel; x: number; y: number; opener: HTMLElement };

function MenuPopup({ menu, close, children }: { menu: Menu; close: () => void; children: React.ReactNode }) {
  const ref = useRef<HTMLDivElement>(null);
  useLayoutEffect(() => {
    const box = ref.current!;
    box.style.left = Math.max(8, Math.min(menu.x, innerWidth - box.offsetWidth - 8)) + "px";
    box.style.top = Math.max(8, Math.min(menu.y, innerHeight - box.offsetHeight - 8)) + "px";
    box.querySelector<HTMLButtonElement>("button:not(:disabled)")?.focus({ preventScroll: true });
  }, [menu]);
  useEffect(() => {
    const outside = (e: Event) => { if (!ref.current?.contains(e.target as Node)) close(); };
    document.addEventListener("pointerdown", outside);
    document.addEventListener("focusin", outside);
    window.addEventListener("scroll", outside, true);
    window.addEventListener("resize", close);
    return () => {
      document.removeEventListener("pointerdown", outside);
      document.removeEventListener("focusin", outside);
      window.removeEventListener("scroll", outside, true);
      window.removeEventListener("resize", close);
    };
  }, [close]);
  return createPortal(<div ref={ref} role="menu" aria-label={menu.item.name}
    className="fixed z-[70] max-h-[95dvh] w-52 overflow-auto rounded-control border border-line-strong bg-popover p-1 shadow-lg"
    onKeyDown={e => {
      if (e.key === "Escape") { close(); menu.opener.focus(); return; }
      if (!["ArrowUp", "ArrowDown", "Home", "End"].includes(e.key)) return;
      e.preventDefault();
      const items = Array.from(e.currentTarget.querySelectorAll<HTMLButtonElement>("button:enabled"));
      const at = items.indexOf(document.activeElement as HTMLButtonElement);
      const index = e.key === "Home" ? 0 : e.key === "End" ? items.length - 1 : at + (e.key === "ArrowDown" ? 1 : -1);
      items[(index + items.length) % items.length]?.focus();
    }}>{children}</div>, document.body);
}

export function ChannelTree({ guild, channels, disabled, setBusy, reload, add }: Props) {
  const { confirm, toast } = useApp();
  const [menu, setMenu] = useState<Menu | null>(null);
  const [permissions, setPermissions] = useState<Channel | null>(null);
  const [editing, setEditing] = useState<Channel | null>(null);
  const [name, setName] = useState("");
  const [framed, setFramed] = useState(false);
  const [parent, setParent] = useState("");
  const [access, setAccess] = useState<Access>("");
  const [saving, setSaving] = useState(false);
  const categories = channels.filter(c => c.type === 4);
  const groups = new Map<string, Channel[]>();
  for (const c of channels) {
    if (c.type === 4) continue;
    const id = c.parent_id && categories.some(cat => cat.id === c.parent_id) ? c.parent_id : "";
    if (!groups.has(id)) groups.set(id, []);
    groups.get(id)!.push(c);
  }
  const normalized = editing?.type === 4 && framed ? formatCategory(name)
    : editing?.type === 0 || editing?.type === 5 ? name.trim().toLowerCase().replace(/\s+/g, "-") : name.trim();
  const duplicate = channels.some(c => c.id !== editing?.id && c.type === editing?.type && (c.parent_id || "") === parent && c.name.toLowerCase() === normalized.toLowerCase());
  const current = channels.find(c => c.id === editing?.id);
  const stale = editing && (!current || editing.name !== current.name || editing.parent_id !== current.parent_id || editing.accessVersion !== current.accessVersion);
  const issue = stale ? "Kanal berubah di Discord. Tutup dan buka kembali formulir ini."
    : parent && !categories.some(c => c.id === parent) ? "Kategori tidak tersedia. Pilih ulang tujuan."
    : !normalized || [...normalized].length > 100 ? "Nama harus berisi 1–100 karakter." : duplicate ? "Nama ini sudah dipakai di kategori tujuan." : "";
  const target = menu?.item;
  const label = target?.type === 4 ? "kategori" : "kanal";

  async function change(item: Channel, remove: boolean, quick?: Access) {
    if (disabled || saving) return;
    if (remove && groups.get(item.id)?.length) {
      toast("Pindahkan semua kanal sebelum menghapus kategori.", "danger");
      return;
    }
    if (remove && !await confirm({
      title: item.type === 4 ? "Hapus kategori?" : "Hapus kanal?", danger: true, confirmLabel: "Hapus",
      body: <><p className="break-all">{guild.name} · {item.name}</p>
        <p>Penghapusan di Discord bersifat permanen. Riwayat pesan kanal akan hilang.</p></>,
    })) return;
    if (quick && !await confirm({
      title: "Ubah akses kanal?", confirmLabel: "Ubah akses", danger: true,
      body: <><p className="break-all">{guild.name} · {item.name}</p>
        <p>{accessHint(quick, item.type === 2, true)}</p></>,
    })) return;
    setSaving(true);
    setBusy(true);
    const draft = quick ? { name: item.name, parent_id: item.parent_id || "", access: quick }
      : { name: normalized, parent_id: parent, access };
    try {
      await api("/discord/channels/" + encodeURIComponent(item.id), {
        method: remove ? "DELETE" : "PUT", confirm: true,
        body: { guildId: guild.id, before: { name: item.name, parent_id: item.parent_id || "", accessVersion: item.accessVersion }, ...(!remove && draft) },
      });
      toast("Struktur server diperbarui di Discord.");
      setEditing(null);
    } catch (error) {
      toast((error as Error).message, "danger");
    } finally { setBusy(false); setSaving(false); reload(); }
  }

  function row(c: Channel) {
    const category = c.type === 4;
    const Icon = c.type === 0 ? Hash : c.type === 2 ? Volume2 : c.type === 5 ? Megaphone : MessageSquare;
    const open = (el: HTMLElement, x?: number, y?: number) => {
      const rect = el.getBoundingClientRect();
      setMenu({ item: c, x: x ?? rect.left, y: y ?? rect.bottom, opener: el });
    };
    const content = <>
      {category ? <ChevronDown className="size-4 shrink-0 -rotate-90 group-open:rotate-0" {...ICON} /> : <Icon className="size-[18px] shrink-0 text-fg-subtle" {...ICON} />}
      <span className="min-w-0 flex-1 break-all">{c.name}</span>

      {category && <span className="text-xs text-fg-subtle">{groups.get(c.id)?.length ?? 0}</span>}
      <button type="button" className="icon-btn size-8 shrink-0 transition-opacity duration-150 [@media(hover:hover)_and_(pointer:fine)]:opacity-0 group-hover/row:opacity-100! group-focus-within/row:opacity-100! aria-expanded:opacity-100!" aria-label={"Opsi " + c.name} aria-haspopup="menu"
        aria-expanded={target?.id === c.id} onClick={e => { e.preventDefault(); e.stopPropagation(); open(e.currentTarget); }}>
        <Ellipsis className="size-4" {...ICON} />
      </button>
    </>;
    const attrs = {
      className: "group/row flex items-center gap-2 rounded-control px-1.5 hover:bg-hover " + (category ? "cursor-pointer font-medium text-[13px]" : "text-fg-muted"),
      onContextMenu: (e: MouseEvent<HTMLElement>) => {
        e.preventDefault(); open(e.currentTarget.querySelector("button")!, e.clientX, e.clientY);
      },
      onKeyDown: (e: React.KeyboardEvent<HTMLElement>) => {
        if (e.key === "ContextMenu" || (e.shiftKey && e.key === "F10")) { e.preventDefault(); open(e.currentTarget.querySelector("button")!); }
      },
    };
    return category ? <details key={c.id} open className="group">
      <summary {...attrs}>{content}</summary>
      <div className="pl-3">{groups.get(c.id)?.map(row)}</div>
    </details> : <div key={c.id} {...attrs}>{content}</div>;
  }
  const button = "flex w-full items-center gap-2 rounded-md px-2.5 py-2 text-left hover:bg-hover";
  return <>
    {!channels.length ? <Empty icon={Folder} title="Belum ada kanal" text="Buat kanal atau kategori pertama di server ini." /> :
      <div className="max-h-[36rem] space-y-1 overflow-y-auto rounded-control bg-sidebar p-2">
        {groups.get("")?.map(row)}{categories.map(row)}
      </div>}
    {menu && target && <MenuPopup menu={menu} close={() => setMenu(null)}>
      {target.type === 4 && <button role="menuitem" className={button} disabled={disabled} onClick={() => { setMenu(null); add(target.id); }}>
        <Plus className="size-4" {...ICON} />Tambah kanal</button>}
      {[0,2,4,5].includes(target.type) && <button role="menuitem" className={button} disabled={disabled} onClick={() => {
        const title = target.type === 4 ? categoryTitle(target.name) : undefined;
        setAccess("");
        setFramed(title !== undefined);
        setMenu(null); setName(title ?? target.name); setParent(target.parent_id || ""); setEditing(target);
      }}><Pencil className="size-4" {...ICON} />Edit {label}</button>}
      {[0, 2, 5].includes(target.type) && <button role="menuitem" className={button} disabled={disabled}
        onClick={() => { setMenu(null); setPermissions(target); }}><Lock className="size-4" {...ICON} />Atur akses</button>}
      {[0, 2, 5].includes(target.type) && ([
        ["readonly", target.type === 2 ? "Jadikan hanya dengar" : "Jadikan hanya baca", Eye],
        ["private", "Jadikan privat", Lock],
        ["default", "Pulihkan akses default", RotateCcw],
      ] as const).map(([mode, text, Icon]) => <button key={mode} role="menuitem" className={button} disabled={disabled}
        onClick={() => { setMenu(null); void change(target, false, mode); }}>
        <Icon className="size-4" {...ICON} />{text}
      </button>)}
      <button role="menuitem" className={button} onClick={async () => {
        setMenu(null);
        try { await navigator.clipboard.writeText(target.id); toast("ID disalin."); }
        catch { toast("Gagal menyalin ID.", "danger"); }
      }}><Copy className="size-4" {...ICON} />Salin ID</button>
      {[0,2,4,5].includes(target.type) && <button role="menuitem" className={button + " text-danger hover:bg-danger-soft"} disabled={disabled}
        onClick={() => { setMenu(null); void change(target, true); }}><Trash2 className="size-4" {...ICON} />Hapus {label}</button>}
    </MenuPopup>}
    {permissions && <ChannelPermissions guild={guild} item={permissions} setBusy={setBusy} reload={reload} close={() => setPermissions(null)} />}
    <Modal open={!!editing} title={editing?.type === 4 ? "Edit kategori" : "Edit kanal"}
      sub={guild.name + " · Perubahan langsung di Discord"}
      onClose={() => { if (!saving) setEditing(null); }}
      footer={<>
        <button className="btn btn-ghost" disabled={saving} onClick={() => setEditing(null)}>Batal</button>
        <button className="btn btn-primary" disabled={disabled || !!issue || saving || (!access && normalized === editing?.name && parent === (editing?.parent_id || ""))}
          onClick={() => editing && change(editing, false)}>{saving && <Spinner />}Simpan di Discord</button>
      </>}>
      <div className="space-y-4">
        <Field label="Nama" htmlFor="edit-channel-name" hint="Emoji bisa langsung ditempel di nama.">
          <input id="edit-channel-name" className="input" value={name} onChange={e => setName(e.target.value)} disabled={saving} />
        </Field>
        {editing?.type === 4 && <CategoryTemplate checked={framed} onChange={setFramed} disabled={saving} />}
        {editing?.type !== 4 && <Field label="Kategori tujuan" htmlFor="edit-channel-parent">
          <select id="edit-channel-parent" className="input truncate" value={parent} onChange={e => setParent(e.target.value)} disabled={saving}>
            <option value="">Tanpa kategori</option>
            {categories.map(c => <option key={c.id} value={c.id}>{c.name}</option>)}
          </select>
        </Field>}
        {editing && editing.type !== 4 && <ChannelAccess edit value={access} onChange={setAccess} voice={editing.type === 2} disabled={saving} />}
        {issue ? <p role="alert" className="text-danger">{issue}</p> : <p className="break-all text-fg-muted">{normalized}</p>}
      </div>
    </Modal>
  </>;
}
