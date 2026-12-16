import { useEffect, useRef, useState } from "react";
import { Alert, Modal, Spinner } from "../components/ui";
import { useApp } from "../lib/app";
import { api } from "../lib/api";
import { useAsync, useInterval } from "../lib/hooks";

export type Ticket = {
  number: number; channelId: string; owner: string; roblox: string; staff: string;
  opened: number; closed?: number; claimed?: string; closedBy?: string; archive: boolean;
};
type Line = { userId: string; author: string; time: string; text: string };
const date = (seconds: number) => new Date(seconds * 1000).toLocaleString("id-ID");

function Conversation({ guild, item, close, disabled }: { guild: string; item: Ticket; close: () => void; disabled: boolean }) {
  const [text, setText] = useState("");
  const [sending, setSending] = useState(false);
  const [error, setError] = useState("");
  const [review, setReview] = useState(false);
  const scroll = useRef<HTMLDivElement>(null);
  const follow = useRef(true);
  const closed = !!item.closed;
  const state = useAsync(signal => api<{ lines: Line[] }>("/discord/tickets", {
    signal, query: { guildId: guild, [closed ? "transcript" : "chat"]: item.channelId },
  }), [guild, item.channelId, closed]);
  useInterval(() => {
    if (!document.hidden && !state.loading && !sending) state.reload();
  }, closed ? null : 10000);
  useEffect(() => {
    const box = scroll.current;
    if (!closed && box && follow.current) box.scrollTop = box.scrollHeight;
  }, [state.data, closed]);
  async function send() {
    if (!text.trim() || disabled || sending || closed || item.claimed !== "Dashboard") return;
    setSending(true);
    setError("");
    try {
      await api("/discord/tickets/" + item.channelId, { method: "POST", confirm: true,
        query: { guildId: guild }, body: { action: "reply", text: text.trim() } });
      setText("");
      follow.current = true;
    } catch (e) { setError((e as Error).message); }
    finally { setReview(false); setSending(false); state.reload(); }
  }
  return <Modal open wide title={(closed ? "Transkrip" : "Percakapan") + " tiket #" + item.number}
    sub={"Roblox @" + item.roblox + (closed ? "" : " · 100 pesan terakhir · diperbarui tiap 10 detik")}
    onClose={() => { if (!sending) close(); }}>
    <div className="space-y-3">
      {state.loading && !state.data && <Spinner />}
      {state.error && <Alert title="Percakapan tidak tersedia" action={<button className="btn btn-ghost" onClick={state.reload}>Coba lagi</button>}>{state.error}</Alert>}
      <div ref={scroll} className="max-h-[42vh] space-y-3 overflow-y-auto pr-1"
        onScroll={e => { const el = e.currentTarget; follow.current = el.scrollHeight - el.clientHeight - el.scrollTop < 50; }}>
        {state.data?.lines.length === 0 && <p className="text-fg-muted">Belum ada pesan.</p>}
        {state.data?.lines.map((line, i) =>
          <article key={line.time + i} className={"w-fit max-w-[94%] space-y-1 rounded-control border border-line p-3 " +
            (line.userId === item.owner ? "bg-sidebar" : "ml-auto bg-hover")}>
            <p className="break-all font-medium">{line.author} <span className="text-xs text-fg-muted">{new Date(line.time).toLocaleString("id-ID")}</span></p>
            <p className="whitespace-pre-wrap break-words">{line.text}</p>
          </article>)}
      </div>
      {!closed && (item.claimed === "Dashboard" ? <>
        <label className="block"><span className="label">Balasan Tim bantuan · {text.length}/1900</span>
          <textarea className="input min-h-24" rows={3} maxLength={1900} value={text} disabled={sending || review}
            placeholder="Tulis balasan untuk pemilik tiket" onChange={e => setText(e.target.value)} />
        </label>
        {error && <Alert title="Periksa pengiriman">{error}</Alert>}
        {review && <p role="status">Kirim pesan di atas melalui Eclipse Warden ke tiket #{item.number} tanpa ping?</p>}
        <div className="flex flex-wrap justify-end gap-2">
          {review && <button className="btn btn-ghost" disabled={sending} onClick={() => setReview(false)}>Edit</button>}
          <button className="btn btn-primary" disabled={disabled || sending || !text.trim() || !state.data || !!state.error}
            onClick={() => review ? send() : setReview(true)}>{sending && <Spinner />}{review ? "Kirim ke Discord" : "Tinjau balasan"}</button>
        </div>
      </> : <p className="text-fg-muted">{item.claimed ? "Tiket ini ditangani petugas di Discord." : "Ambil tiket dari daftar untuk membalas lewat dashboard."}</p>)}
    </div>
  </Modal>;
}
export function TicketHistory({ guild, items, refresh, disabled }: {
  guild: string; items: Ticket[]; refresh: () => void; disabled: boolean;
}) {
  const { confirm, toast } = useApp();
  const [view, setView] = useState<Ticket | null>(null);
  const [pending, setPending] = useState(false);
  const [search, setSearch] = useState("");
  const [limit, setLimit] = useState(15);
  const filtered = items.filter(t => [t.roblox, t.owner, String(t.number)].some(v => v.toLowerCase().includes(search.trim().toLowerCase())));
  async function act(t: Ticket, action: "close" | "claim") {
    const close = action === "close";
    if (!await confirm({ title: (close ? "Tutup" : "Ambil") + " tiket #" + t.number + "?", danger: close,
      confirmLabel: close ? "Tutup tiket" : "Ambil tiket",
      body: <p>{close ? "Transkrip disimpan, kemudian kanal " + (t.archive ? "diarsipkan untuk petugas." : "dihapus permanen.") :
        "Eclipse Warden akan menandai akun botnya sebagai petugas di Discord. Kamu bisa membalas dari halaman ini."}</p> })) return;
    setPending(true);
    try {
      await api("/discord/tickets/" + t.channelId, { method: "POST", confirm: true, query: { guildId: guild }, body: { action } });
      toast(close ? "Tiket ditutup." : "Tiket diambil.");
    } catch (e) { toast((e as Error).message, "danger"); }
    finally { setPending(false); refresh(); }
  }
  return <div className="space-y-3">
    <div className="flex flex-wrap items-center justify-between gap-2">
      <h4 className="font-medium">Tiket bantuan · {items.filter(t => !t.closed).length} aktif</h4>
      <button className="btn btn-sm btn-ghost" disabled={pending} onClick={refresh}>Muat ulang</button>
    </div>
    {!!items.length && <input type="search" aria-label="Cari tiket" placeholder="Username Roblox, ID Discord, atau nomor tiket" className="input" value={search} onChange={e => setSearch(e.target.value)} />}
    {!filtered.length && <p className="text-fg-muted">{items.length ? "Tiket tidak ditemukan." : "Belum ada tiket."}</p>}
    {filtered.slice(0, limit).map(t => <div key={t.channelId} className="flex flex-wrap items-center justify-between gap-3 rounded-control bg-sidebar p-3">
      <div className="min-w-0 space-y-1 break-words">
        <p className="font-medium">#{t.number} · @{t.roblox} · {t.closed ? "Ditutup" : t.claimed ? "Ditangani" : "Menunggu"}</p>
        <p className="text-xs text-fg-muted">Discord {t.owner} · {date(t.opened)}{t.claimed && " · Petugas " + (t.claimed === "Dashboard" ? "@Eclipse Warden" : t.claimed)}</p>
        {t.closed && <p className="text-xs text-fg-muted">Ditutup oleh {t.closedBy === "Dashboard" ? "@Eclipse Warden" : t.closedBy} · {date(t.closed)}</p>}
      </div>
      <div className="flex flex-wrap gap-2">
        {(!t.closed || t.archive) && <a className="btn btn-sm btn-ghost" href={"https://discord.com/channels/" + guild + "/" + t.channelId} target="_blank" rel="noreferrer">Buka kanal</a>}
        {t.closed ? <button className="btn btn-sm btn-ghost" onClick={() => setView(t)}>Transkrip</button> : <>
          <button className="btn btn-sm btn-primary" onClick={() => setView(t)}>{t.claimed === "Dashboard" ? "Balas" : "Percakapan"}</button>
          {!t.claimed && <button className="btn btn-sm btn-ghost" disabled={pending || disabled} onClick={() => act(t, "claim")}>Ambil tiket</button>}
          <button className="btn btn-sm btn-danger" disabled={pending || disabled} onClick={() => act(t, "close")}>Tutup tiket</button>
        </>}
      </div>
    </div>)}
    {filtered.length > limit && <button className="btn btn-ghost" onClick={() => setLimit(limit + 15)}>Tampilkan lagi</button>}
    {view && <Conversation disabled={disabled} guild={guild} item={items.find(t => t.channelId === view.channelId) ?? view} close={() => setView(null)} />}
  </div>;
}
