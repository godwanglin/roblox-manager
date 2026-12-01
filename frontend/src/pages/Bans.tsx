import { useEffect, useState } from "react";
import { Ban as BanIcon, Search, ShieldBan, ShieldCheck, Undo2 } from "lucide-react";
import { api, type Ban, type BanLog, type RobloxUser } from "../lib/api";
import { gameName, useApp } from "../lib/app";
import { useAsync } from "../lib/hooks";
import { ago, dateTime, duration, userIdOf } from "../lib/format";
import { Alert, Avatar, Card, Empty, Field, ICON, Loading, Modal, PageHead, Pill, Segmented, Spinner, Table } from "../components/ui";

const DURATIONS = [
  { value: "3600", label: "1 jam" },
  { value: "86400", label: "1 hari" },
  { value: "604800", label: "7 hari" },
  { value: "2592000", label: "30 hari" },
  { value: "0", label: "Permanen" },
];

export function Bans() {
  const { universe, toast, confirm } = useApp();
  const u = universe?.id ?? "";
  const [tab, setTab] = useState<"active" | "logs">("active");
  const [openBan, setOpenBan] = useState(false);
  const [names, setNames] = useState<Record<string, RobloxUser>>({});

  const bans = useAsync((signal) => (u ? api<{ userRestrictions?: Ban[] }>(`/universes/${u}/bans`, { query: { pageSize: 100 }, signal }) : Promise.resolve(null)), [u]);
  const logs = useAsync((signal) => (u && tab === "logs" ? api<{ logs?: BanLog[] }>(`/universes/${u}/bans/logs`, { query: { pageSize: 50 }, signal }) : Promise.resolve(null)), [u, tab]);

  const active = (bans.data?.userRestrictions ?? []).filter((b) => b.gameJoinRestriction?.active);

  useEffect(() => {
    const ids = [...active.map((b) => userIdOf(b.user ?? b.path)), ...(logs.data?.logs ?? []).map((l) => userIdOf(l.user))].filter((id) => id && !names[id]);
    const uniq = [...new Set(ids)].slice(0, 100);
    if (!uniq.length) return;
    api<{ users: RobloxUser[] }>("/users/batch", { query: { ids: uniq.join(",") } })
      .then((r) => setNames((n) => ({ ...n, ...Object.fromEntries(r.users.map((x) => [String(x.id), x])) })))
      .catch(() => {});
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [bans.data, logs.data]);

  const lift = async (id: string) => {
    const who = names[id]?.displayName ?? id;
    const ok = await confirm({ title: `Cabut ban ${who}?`, body: <p>{who} bisa masuk {gameName(universe)} lagi.</p>, confirmLabel: "Cabut ban" });
    if (!ok) return;
    try {
      await api(`/universes/${u}/bans/${id}`, { method: "PUT", body: { active: false }, confirm: true });
      toast(`Ban ${who} dicabut.`);
      bans.reload();
    } catch (e) {
      toast((e as Error).message, "danger");
    }
  };

  return (
    <>
      <PageHead
        title="Ban"
        sub={`Ban pemain dari ${gameName(universe)} lewat sistem ban resmi Roblox.`}
        actions={<button className="btn btn-primary" onClick={() => setOpenBan(true)}><BanIcon className="size-4" {...ICON} />Ban pemain</button>}
      />
      <Card
        title={tab === "active" ? "Ban aktif" : "Riwayat ban"}
        sub={tab === "active" ? `${active.length} pemain` : "Perubahan terbaru, termasuk dari script game"}
        actions={<Segmented value={tab} onChange={setTab} options={[{ value: "active", label: "Aktif" }, { value: "logs", label: "Riwayat" }]} />}
      >
        {tab === "active" ? (
          bans.loading ? <Loading /> : bans.error ? <Alert title="Gagal memuat ban">{bans.error}</Alert> : active.length ? (
            <Table head={<><th className="th">Pemain</th><th className="th">Durasi</th><th className="th">Mulai</th><th className="th">Alasan</th><th className="th w-0" /></>}>
              {active.map((b) => {
                const id = userIdOf(b.user ?? b.path);
                const n = names[id];
                const g = b.gameJoinRestriction!;
                return (
                  <tr key={id} className="row">
                    <td className="td"><UserCell id={id} user={n} /></td>
                    <td className="td"><Pill tone={g.duration ? "warning" : "danger"}>{duration(g.duration)}</Pill></td>
                    <td className="td whitespace-nowrap">{dateTime(g.startTime)}</td>
                    <td className="td max-w-[260px]"><span className="line-clamp-2">{g.displayReason || <span className="text-fg-subtle">-</span>}</span></td>
                    <td className="td text-right">
                      <button className="btn btn-ghost btn-sm" onClick={() => lift(id)}><Undo2 className="size-4" {...ICON} />Cabut</button>
                    </td>
                  </tr>
                );
              })}
            </Table>
          ) : <Empty icon={ShieldCheck} title="Tidak ada ban aktif" text="Pemain yang dibanned akan muncul di sini." />
        ) : logs.loading ? <Loading /> : logs.error ? <Alert title="Gagal memuat riwayat">{logs.error}</Alert> : logs.data?.logs?.length ? (
          <Table head={<><th className="th">Pemain</th><th className="th">Aksi</th><th className="th">Oleh</th><th className="th">Waktu</th></>}>
            {logs.data.logs.map((l, i) => {
              const id = userIdOf(l.user);
              return (
                <tr key={i} className="row">
                  <td className="td"><UserCell id={id} user={names[id]} /></td>
                  <td className="td">{l.active ? <Pill tone="danger">Ban · {duration(l.duration)}</Pill> : <Pill tone="success">Dicabut</Pill>}</td>
                  <td className="td">{l.moderator?.robloxUser ? `User ${userIdOf(l.moderator.robloxUser)}` : l.moderator?.gameServerScript ? "Script game" : "API key"}</td>
                  <td className="td whitespace-nowrap">{ago(l.createTime)}</td>
                </tr>
              );
            })}
          </Table>
        ) : <Empty icon={ShieldBan} title="Belum ada riwayat" />}
      </Card>

      <BanModal open={openBan} onClose={() => setOpenBan(false)} universe={u} onDone={() => { setOpenBan(false); bans.reload(); }} />
    </>
  );
}

function UserCell({ id, user }: { id: string; user?: RobloxUser }) {
  return (
    <div className="flex items-center gap-2.5 text-fg">
      <Avatar name={user?.displayName ?? id} src={user?.headshot} />
      <span className="min-w-0">
        <span className="block truncate">{user?.displayName ?? id}</span>
        {user && <span className="block truncate text-xs text-fg-subtle">@{user.name} · {id}</span>}
      </span>
    </div>
  );
}

function BanModal({ open, onClose, universe, onDone }: { open: boolean; onClose: () => void; universe: string; onDone: () => void }) {
  const { toast, confirm, universe: uni } = useApp();
  const [q, setQ] = useState("");
  const [user, setUser] = useState<RobloxUser | null>(null);
  const [finding, setFinding] = useState(false);
  const [findErr, setFindErr] = useState<string | null>(null);
  const [dur, setDur] = useState("86400");
  const [reason, setReason] = useState("");
  const [note, setNote] = useState("");
  const [alts, setAlts] = useState(true);
  const [saving, setSaving] = useState(false);

  useEffect(() => {
    if (!open) {
      setQ(""); setUser(null); setFindErr(null); setReason(""); setNote(""); setDur("86400"); setAlts(true);
    }
  }, [open]);

  const find = async () => {
    if (!q.trim()) return;
    setFinding(true);
    setFindErr(null);
    try {
      setUser(await api<RobloxUser>("/users/lookup", { query: { q: q.trim() } }));
    } catch (e) {
      setUser(null);
      setFindErr((e as Error).message);
    } finally {
      setFinding(false);
    }
  };

  const submit = async () => {
    if (!user) return;
    const label = DURATIONS.find((d) => d.value === dur)?.label ?? dur;
    const ok = await confirm({
      title: `Ban ${user.displayName}?`,
      body: <p>{user.displayName} (@{user.name}) dikeluarkan dari {gameName(uni)} dan tidak bisa masuk selama <span className="font-medium text-fg">{label.toLowerCase()}</span>.</p>,
      confirmLabel: "Ban pemain",
      danger: true,
    });
    if (!ok) return;
    setSaving(true);
    try {
      await api(`/universes/${universe}/bans/${user.id}`, {
        method: "PUT",
        body: { active: true, durationSeconds: Number(dur), displayReason: reason.trim(), privateReason: note.trim(), excludeAltAccounts: !alts },
        confirm: true,
      });
      toast(`${user.displayName} dibanned.`);
      onDone();
    } catch (e) {
      toast((e as Error).message, "danger");
    } finally {
      setSaving(false);
    }
  };

  return (
    <Modal open={open} onClose={onClose} title="Ban pemain" sub="Ban berlaku di semua server game ini."
      footer={<><button className="btn btn-ghost" onClick={onClose}>Batal</button><button className="btn btn-danger" disabled={!user || saving} onClick={submit}><BanIcon className="size-4" {...ICON} />Ban pemain</button></>}>
      <div className="space-y-4">
        <Field label="Pemain" htmlFor="ban-q">
          <div className="flex gap-2">
            <input id="ban-q" className="input" placeholder="builderman atau 156" value={q} onChange={(e) => setQ(e.target.value)} onKeyDown={(e) => e.key === "Enter" && find()} />
            <button className="btn btn-ghost" onClick={find} disabled={finding || !q.trim()}>{finding ? <Spinner /> : <Search className="size-4" {...ICON} />}Cari</button>
          </div>
          {findErr && <p className="mt-1.5 text-xs text-danger">{findErr}</p>}
        </Field>
        {user && (
          <div className="flex items-center gap-3 rounded-control bg-canvas p-3">
            <Avatar name={user.displayName} src={user.headshot} size="size-9" />
            <div className="min-w-0"><p className="truncate text-fg">{user.displayName}</p><p className="truncate text-xs text-fg-subtle">@{user.name} · {user.id}</p></div>
          </div>
        )}
        <Field label="Durasi">
          <div className="flex flex-wrap gap-1.5">
            {DURATIONS.map((d) => (
              <button key={d.value} type="button" onClick={() => setDur(d.value)}
                className={`rounded-control border px-3 py-1.5 text-[13px] transition-colors ${dur === d.value ? "border-line-strong bg-active text-fg" : "border-line text-fg-muted hover:bg-hover"}`}>
                {d.label}
              </button>
            ))}
          </div>
        </Field>
        <Field label="Alasan untuk pemain" htmlFor="ban-r" hint="Ditampilkan ke pemain saat dikeluarkan. Maks. 400 karakter.">
          <input id="ban-r" className="input" maxLength={400} placeholder="Memakai exploit di checkpoint 12" value={reason} onChange={(e) => setReason(e.target.value)} />
        </Field>
        <Field label="Catatan internal" htmlFor="ban-n" hint="Tidak terlihat oleh pemain.">
          <input id="ban-n" className="input" maxLength={1000} placeholder="Laporan dari 3 pemain, ada rekaman" value={note} onChange={(e) => setNote(e.target.value)} />
        </Field>
        <label className="flex items-center gap-2.5 text-fg-muted">
          <input type="checkbox" className="size-4 accent-accent" checked={alts} onChange={(e) => setAlts(e.target.checked)} />
          Ikut ban akun alt (deteksi Roblox)
        </label>
      </div>
    </Modal>
  );
}
