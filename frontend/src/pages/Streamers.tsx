import { useEffect, useMemo, useState, type ReactNode } from "react";
import {
  BadgeCheck, Check, Mountain, Save, CircleAlert, CircleCheck, CircleDashed, CircleX, History, Inbox, MessageCircle, Music2, Radio, RefreshCw,
  Search, ShieldOff, Trash2, UserPlus, Users, Video, Wrench, X, type LucideIcon,
} from "lucide-react";
import { api, type RobloxUser, type StreamerCheck, type StreamerConfig, type StreamerRecord, type StreamerRequest, type StreamerRole, type StreamerSettings } from "../lib/api";
import { gameName, useApp } from "../lib/app";
import { useAsync } from "../lib/hooks";
import { ago, dateTime } from "../lib/format";
import { Alert, Avatar, Card, Empty, Field, ICON, Loading, Modal, PageHead, Pill, Segmented, Spinner, Table, type Tone } from "../components/ui";

const ROLE_LABEL: Record<string, string> = { Streamers: "Streamer", ContentCreators: "Content creator", "": "Tanpa role" };
const ROLE_OPTS: { value: StreamerRole; label: string }[] = [
  { value: "Streamers", label: "Streamer" },
  { value: "ContentCreators", label: "Content creator" },
];

export function Streamers() {
  const { universe, toast, confirm } = useApp();
  const u = universe?.id ?? "";
  const [openReg, setOpenReg] = useState(false);
  const [detail, setDetail] = useState<StreamerRecord | null>(null);
  const [busy, setBusy] = useState<number | null>(null);
  const [q, setQ] = useState("");
  const [tab, setTab] = useState<"list" | "requests">("list");
  const [prefill, setPrefill] = useState<{ roblox: string; role: StreamerRole } | null>(null);
  const [gameTick, setGameTick] = useState(0);

  const cfg = useAsync((signal) => api<StreamerConfig>("/streamers/config", { signal }), []);
  const list = useAsync((signal) => (u ? api<{ streamers: StreamerRecord[] }>(`/universes/${u}/streamers`, { signal }) : Promise.resolve(null)), [u]);
  const reqs = useAsync((signal) => (u ? api<{ requests: StreamerRequest[]; pending: number }>(`/universes/${u}/streamer-requests`, { signal }) : Promise.resolve(null)), [u]);
  const pending = reqs.data?.pending ?? 0;

  const rows = useMemo(() => {
    const all = list.data?.streamers ?? [];
    const s = q.trim().toLowerCase();
    if (!s) return all;
    return all.filter((r) => [r.name, r.displayName, r.tiktok.username, r.discord.username, String(r.userId)].some((v) => v?.toLowerCase().includes(s)));
  }, [list.data, q]);

  const all = list.data?.streamers ?? [];
  const active = all.filter((r) => r.role).length;
  const issues = all.filter((r) => r.role && (!r.group.member || !r.discord.inServer)).length;

  const replace = (rec: StreamerRecord) => {
    list.setData((d) => (d ? { streamers: d.streamers.map((x) => (x.userId === rec.userId ? rec : x)) } : d));
    setDetail((d) => (d && d.userId === rec.userId ? rec : d));
  };

  const recheck = async (r: StreamerRecord) => {
    setBusy(r.userId);
    try {
      const res = await api<{ record: StreamerRecord }>(`/universes/${u}/streamers/${r.userId}/recheck`, { method: "POST" });
      replace(res.record);
      toast(`Data ${r.displayName || r.name} diperbarui.`, "info");
    } catch (e) {
      toast((e as Error).message, "danger");
    } finally {
      setBusy(null);
    }
  };

  const setRole = async (r: StreamerRecord, role: StreamerRole | "") => {
    const who = r.displayName || r.name;
    const ok = await confirm(role
      ? { title: `Jadikan ${who} ${ROLE_LABEL[role].toLowerCase()}?`, body: <p>Role di {gameName(universe)} langsung berubah di server yang sedang jalan, atau saat {who} masuk berikutnya.</p>, confirmLabel: "Simpan role" }
      : { title: `Cabut role ${who}?`, body: <p>{who} kehilangan fitur streamer di {gameName(universe)}. Data TikTok dan Discord tetap disimpan di dashboard.</p>, confirmLabel: "Cabut role", danger: true });
    if (!ok) return;
    setBusy(r.userId);
    try {
      const res = await api<{ record: StreamerRecord }>(`/universes/${u}/streamers/${r.userId}/role`, { method: "PUT", body: { role }, confirm: true });
      replace(res.record);
      toast(role ? `${who} sekarang ${ROLE_LABEL[role].toLowerCase()}.` : `Role ${who} dicabut.`);
      if (res.record.game.error) toast(res.record.game.error, "info");
    } catch (e) {
      toast((e as Error).message, "danger");
    } finally {
      setBusy(null);
    }
  };

  const remove = async (r: StreamerRecord) => {
    const who = r.displayName || r.name;
    const ok = await confirm({
      title: `Hapus ${who} dari daftar?`,
      body: <p>Role streamer di game dicabut, lalu data TikTok, Discord dan riwayatnya dihapus dari dashboard. Ketik nama akunnya untuk lanjut.</p>,
      confirmLabel: "Hapus streamer",
      danger: true,
      typeToConfirm: r.name,
    });
    if (!ok) return;
    setBusy(r.userId);
    try {
      await api(`/universes/${u}/streamers/${r.userId}`, { method: "DELETE", confirm: true });
      list.setData((d) => (d ? { streamers: d.streamers.filter((x) => x.userId !== r.userId) } : d));
      setDetail(null);
      toast(`${who} dihapus dari daftar.`);
    } catch (e) {
      toast((e as Error).message, "danger");
    } finally {
      setBusy(null);
    }
  };

  return (
    <>
      <PageHead
        title="Streamer"
        sub={`Daftarkan streamer dan content creator ${gameName(universe)}. Role-nya langsung membuka fitur streamer di game.`}
        actions={<button className="btn btn-primary" onClick={() => setOpenReg(true)}><UserPlus className="size-4" {...ICON} />Daftarkan streamer</button>}
      />

      <SetupCard cfg={cfg.data} error={cfg.error} onChange={cfg.reload} />
      <RequirementCard />

      <div className="mb-6 grid grid-cols-4 gap-4 max-lg:grid-cols-2 max-sm:grid-cols-1">
        <Stat icon={Users} label="Role aktif di game" value={active} hint={`${all.length} terdaftar`} />
        <Stat icon={Radio} label="Sedang live" value={all.filter((r) => r.live?.live).length} hint="TikTok LIVE saat ini" />
        <Stat icon={Inbox} label="Permintaan" value={pending} tone={pending ? "warning" : undefined} hint="Menunggu approval" />
        <Stat icon={CircleAlert} label="Perlu dicek" value={issues} tone={issues ? "warning" : undefined} hint="Keluar dari komunitas atau server Discord" />
      </div>

      <Card
        title={tab === "list" ? "Daftar streamer" : "Permintaan dari Discord"}
        sub={tab === "requests"
          ? `Pendaftaran mandiri lewat #${cfg.data?.discord.claimChannel ?? "claim-feature-streamer"}. Hasilnya dikirim ke pendaftar lewat DM.`
          : cfg.data ? `Komunitas dan Discord dicek ulang tiap ${trackLabel(cfg.data.trackEvery)}, status live TikTok tiap ${trackLabel(cfg.data.liveEvery)}.` : undefined}
        actions={
          <div className="flex flex-wrap items-center gap-2">
            {tab === "list" && (
              <div className="relative">
                <Search className="pointer-events-none absolute top-1/2 left-2.5 size-4 -translate-y-1/2 text-fg-subtle" {...ICON} />
                <input className="input h-9 w-56 pl-8 max-sm:w-40" placeholder="Cari nama, TikTok, Discord" value={q} onChange={(e) => setQ(e.target.value)} />
              </div>
            )}
            <Segmented value={tab} onChange={setTab} options={[{ value: "list", label: "Streamer" }, { value: "requests", label: pending ? `Permintaan (${pending})` : "Permintaan" }]} />
          </div>
        }
      >
        {tab === "requests" ? (
          <Requests universe={u} data={reqs.data?.requests ?? null} loading={reqs.loading} error={reqs.error}
            onChanged={(rec) => {
              reqs.reload();
              if (rec) list.setData((d) => ({ streamers: [rec, ...(d?.streamers ?? []).filter((x) => x.userId !== rec.userId)] }));
            }} />
        ) : list.loading ? <Loading /> : list.error ? <Alert title="Gagal memuat daftar">{list.error}</Alert> : rows.length ? (
          <Table minWidth="min-w-[960px]" head={<>
            <th className="th">Streamer</th><th className="th">Role</th><th className="th">Komunitas</th>
            <th className="th">TikTok</th><th className="th">Discord</th><th className="th">Di game</th><th className="th w-0" />
          </>}>
            {rows.map((r) => (
              <tr key={r.userId} className="row cursor-pointer" onClick={() => setDetail(r)}>
                <td className="td"><RobloxCell r={r} /></td>
                <td className="td">
                  <span className="flex flex-wrap items-center gap-1.5">
                    {r.role ? <Pill tone="accent">{ROLE_LABEL[r.role]}</Pill> : <Pill>Dicabut</Pill>}
                    {r.live?.live && <Pill tone="danger" icon={Radio}>Live</Pill>}
                  </span>
                </td>
                <td className="td"><GroupPill r={r} /></td>
                <td className="td"><TikTokCell r={r} /></td>
                <td className="td"><DiscordCell r={r} /></td>
                <td className="td"><GamePill r={r} /></td>
                <td className="td text-right" onClick={(e) => e.stopPropagation()}>
                  <button className="btn btn-ghost btn-sm" disabled={busy === r.userId} onClick={() => recheck(r)} title="Cek ulang komunitas, TikTok, Discord dan data game">
                    {busy === r.userId ? <Spinner /> : <RefreshCw className="size-4" {...ICON} />}Cek ulang
                  </button>
                </td>
              </tr>
            ))}
          </Table>
        ) : all.length ? <Empty icon={Search} title="Tidak ada yang cocok" text="Coba kata kunci lain." /> : (
          <Empty icon={Video} title="Belum ada streamer" text="Streamer yang didaftarkan lewat dashboard muncul di sini."
            action={<button className="btn btn-ghost" onClick={() => setOpenReg(true)}><UserPlus className="size-4" {...ICON} />Daftarkan streamer</button>} />
        )}
      </Card>

      {tab === "list" && <GameOnlyCard universe={u} onComplete={(g) => { setPrefill({ roblox: String(g.userId), role: g.role === "ContentCreators" ? "ContentCreators" : "Streamers" }); setOpenReg(true); }} tick={gameTick} />}

      <RegisterModal open={openReg} onClose={() => { setOpenReg(false); setPrefill(null); }} cfg={cfg.data} universe={u} initial={prefill}
        onDone={(rec) => {
          setOpenReg(false);
          setPrefill(null);
          setGameTick((t) => t + 1);
          list.setData((d) => ({ streamers: [rec, ...(d?.streamers ?? []).filter((x) => x.userId !== rec.userId)] }));
        }} />

      <DetailModal r={detail} busy={detail ? busy === detail.userId : false} onClose={() => setDetail(null)}
        onRecheck={recheck} onRole={setRole} onRemove={remove} />
    </>
  );
}

function trackLabel(d: string) {
  const m = /^(?:(\d+)h)?(?:(\d+)m)?(?:\d+s)?$/.exec(d);
  if (!m) return d;
  const h = Number(m[1] ?? 0), min = Number(m[2] ?? 0);
  if (h && !min) return `${h} jam`;
  if (h) return `${h} jam ${min} menit`;
  return `${min} menit`;
}

function Stat({ icon: Icon, label, value, tone, hint }: { icon: LucideIcon; label: string; value: number; tone?: "warning"; hint?: string }) {
  return (
    <div className="card">
      <div className="flex items-center justify-between text-[13px] text-fg-muted">
        {label}
        <span className={`grid size-8 place-items-center rounded-control ${tone ? "bg-warning-soft text-warning" : "bg-surface-2"}`}><Icon className="size-4" {...ICON} /></span>
      </div>
      <p className="mt-3 text-[26px] font-medium tracking-tight">{value}</p>
      {hint && <p className="text-[12.5px] text-fg-subtle">{hint}</p>}
    </div>
  );
}

function SetupCard({ cfg, error, onChange }: { cfg: StreamerConfig | null; error: string | null; onChange: () => void }) {
  const { toast } = useApp();
  const [fixing, setFixing] = useState(false);
  if (error) return <div className="mb-6"><Alert title="Pengaturan streamer tidak terbaca">{error}</Alert></div>;
  if (!cfg) return null;
  const d = cfg.discord;
  const bot = d.bot;

  const resetup = async () => {
    setFixing(true);
    try {
      await api("/streamers/bot/setup", { method: "POST" });
      toast("Channel Discord siap.");
      onChange();
    } catch (e) {
      toast((e as Error).message, "danger");
      onChange();
    } finally {
      setFixing(false);
    }
  };
  const fixBtn = (
    <button className="btn btn-ghost btn-sm shrink-0" disabled={fixing} onClick={resetup}>
      {fixing ? <Spinner /> : <Wrench className="size-4" {...ICON} />}Siapkan ulang channel
    </button>
  );

  return (
    <div className="mb-6 space-y-3">
      {!d.configured ? (
        <Alert tone="warning" title="Bot Discord belum diatur">
          Isi <code>DISCORD_BOT_TOKEN</code> dan <code>DISCORD_GUILD_ID</code> di <code>.env</code>, undang bot ke server, lalu jalankan ulang dashboard.
        </Alert>
      ) : d.error ? (
        <Alert title="Bot Discord bermasalah">{d.error}</Alert>
      ) : !bot?.connected ? (
        <Alert tone="warning" title="Bot Discord tidak online">Tombol pendaftaran dan notifikasi live tidak jalan sampai bot tersambung lagi. Lihat jendela HIHU Dashboard untuk pesan error.</Alert>
      ) : bot.setupError ? (
        <Alert title="Channel Discord belum siap" action={fixBtn}>{bot.setupError}</Alert>
      ) : null}
      {bot?.liveError && <Alert tone="warning" title="Cek live TikTok bermasalah">{bot.liveError}</Alert>}
      <div className="flex flex-wrap items-center gap-x-6 gap-y-2 text-[13px] text-fg-muted">
        <span className="inline-flex items-center gap-1.5"><Users className="size-4 text-fg-subtle" {...ICON} />Komunitas: <span className="text-fg">{cfg.groupName ?? `Grup ${cfg.groupId}`}</span></span>
        <span className="inline-flex items-center gap-1.5">
          <MessageCircle className="size-4 text-fg-subtle" {...ICON} />Discord: <span className="text-fg">{d.configured ? d.guildName ?? d.guildId : "belum diatur"}</span>
          {bot && <Pill tone={bot.connected ? "success" : "danger"}>{bot.connected ? `${bot.botName ?? "Bot"} online` : "Offline"}</Pill>}
        </span>
        {bot?.claimChannel && <span className="inline-flex items-center gap-1.5"><Inbox className="size-4 text-fg-subtle" {...ICON} />#{bot.claimChannel}</span>}
        {bot?.liveChannel && <span className="inline-flex items-center gap-1.5"><Radio className="size-4 text-fg-subtle" {...ICON} />#{bot.liveChannel}</span>}
        {bot?.connected && !bot.setupError && <span className="ml-auto max-md:ml-0">{fixBtn}</span>}
      </div>
    </div>
  );
}

// ---------------------------------------------------------------- cells

function RobloxCell({ r }: { r: StreamerRecord }) {
  return (
    <div className="flex items-center gap-2.5 text-fg">
      <Avatar name={r.displayName || r.name} src={r.headshot} />
      <span className="min-w-0">
        <span className="block truncate">{r.displayName || r.name}</span>
        <span className="block truncate text-xs text-fg-subtle">@{r.name} · {r.userId}</span>
      </span>
    </div>
  );
}

function GroupPill({ r }: { r: StreamerRecord }) {
  if (r.group.member) return <Pill tone="success" icon={CircleCheck}>{r.group.role || "Anggota"}</Pill>;
  return <Pill tone="danger" icon={CircleX}>Belum join</Pill>;
}

const TT: Record<string, { tone: Tone; label: string }> = {
  ok: { tone: "success", label: "Valid" },
  manual: { tone: "info", label: "Dicek manual" },
  notfound: { tone: "danger", label: "Tidak ditemukan" },
  unknown: { tone: "warning", label: "Belum pasti" },
  invalid: { tone: "danger", label: "Tidak valid" },
};

function TikTokCell({ r }: { r: StreamerRecord }) {
  const s = TT[r.tiktok.status] ?? TT.unknown;
  return (
    <div className="min-w-0">
      <a className="block truncate text-fg hover:underline" href={`https://www.tiktok.com/@${r.tiktok.username}`} target="_blank" rel="noreferrer" onClick={(e) => e.stopPropagation()}>@{r.tiktok.username}</a>
      <span className="text-xs"><StatusText tone={s.tone}>{s.label}</StatusText></span>
    </div>
  );
}

function DiscordCell({ r }: { r: StreamerRecord }) {
  const d = r.discord;
  return (
    <div className="flex min-w-0 items-center gap-2">
      <Avatar name={d.globalName || d.username} src={d.avatar} size="size-6" />
      <span className="min-w-0">
        <span className="block truncate text-fg">@{d.username}</span>
        <span className="text-xs">
          {d.inServer ? <StatusText tone="success">Di server</StatusText> : <StatusText tone="danger">Keluar {d.leftAt ? ago(d.leftAt) : ""}</StatusText>}
        </span>
      </span>
    </div>
  );
}

function GamePill({ r }: { r: StreamerRecord }) {
  const g = r.game;
  if (g.role !== r.role) return <Pill tone="warning" icon={CircleDashed}>Belum sinkron</Pill>;
  if (!r.role) return <Pill>Tanpa role</Pill>;
  return <Pill tone={g.live ? "success" : "info"} icon={g.live ? CircleCheck : CircleDashed}>{g.live ? "Aktif" : "Saat join"}</Pill>;
}

function StatusText({ tone, children }: { tone: Tone; children: ReactNode }) {
  const cls = tone === "success" ? "text-success" : tone === "danger" ? "text-danger" : tone === "warning" ? "text-warning" : tone === "info" ? "text-info" : "text-fg-subtle";
  return <span className={cls}>{children}</span>;
}

// ---------------------------------------------------------------- register

function RegisterModal({ open, onClose, cfg, universe, onDone, initial }: {
  open: boolean; onClose: () => void; cfg: StreamerConfig | null; universe: string; onDone: (r: StreamerRecord) => void;
  initial?: { roblox: string; role: StreamerRole } | null;
}) {
  const { toast, confirm, universe: uni } = useApp();
  const [roblox, setRoblox] = useState("");
  const [tiktok, setTiktok] = useState("");
  const [discord, setDiscord] = useState("");
  const [role, setRole] = useState<StreamerRole>("Streamers");
  const [manual, setManual] = useState(false);
  const [note, setNote] = useState("");
  const [check, setCheck] = useState<StreamerCheck | null>(null);
  const [checking, setChecking] = useState(false);
  const [saving, setSaving] = useState(false);
  const [err, setErr] = useState<string | null>(null);

  useEffect(() => {
    if (!open) {
      setRoblox(""); setTiktok(""); setDiscord(""); setRole("Streamers"); setManual(false); setNote("");
      setCheck(null); setErr(null);
    } else if (initial) {
      setRoblox(initial.roblox); setRole(initial.role);
    }
  }, [open, initial]);
  // any edit invalidates the last check (the backend re-checks on save anyway)
  useEffect(() => setCheck(null), [roblox, tiktok, discord, manual]);

  const body = { roblox: roblox.trim(), tiktok: tiktok.trim(), discord: discord.trim(), role, tiktokManual: manual, note: note.trim() };
  const filled = body.roblox && body.tiktok && body.discord;

  const runCheck = async () => {
    if (!filled) return;
    setChecking(true);
    setErr(null);
    try {
      setCheck(await api<StreamerCheck>(`/universes/${universe}/streamers/check`, { method: "POST", body }));
    } catch (e) {
      setErr((e as Error).message);
    } finally {
      setChecking(false);
    }
  };

  const submit = async () => {
    if (!check?.ok || !check.roblox.user) return;
    const user = check.roblox.user;
    const again = check.existing;
    const ok = await confirm({
      title: again ? `Perbarui data ${user.displayName}?` : `Daftarkan ${user.displayName} sebagai ${ROLE_LABEL[role].toLowerCase()}?`,
      body: <p>Role <span className="text-fg">{ROLE_LABEL[role]}</span> ditulis ke data store {gameName(uni)} dan langsung aktif di server yang sedang jalan. TikTok @{check.tiktok.username} dan Discord @{check.discord.user?.username} disimpan di dashboard.</p>,
      confirmLabel: again ? "Simpan" : "Daftarkan",
    });
    if (!ok) return;
    setSaving(true);
    setErr(null);
    try {
      const res = await api<{ record: StreamerRecord; check: StreamerCheck }>(`/universes/${universe}/streamers`, { method: "POST", body, confirm: true });
      toast(`${user.displayName} terdaftar sebagai ${ROLE_LABEL[role].toLowerCase()}.`);
      if (res.record.game.error) toast(res.record.game.error, "info");
      onDone(res.record);
    } catch (e) {
      setErr((e as Error).message);
      setCheck(null);
    } finally {
      setSaving(false);
    }
  };

  const tt = check?.tiktok;
  const canManual = !!tt && (tt.status === "unknown" || tt.status === "notfound" || tt.status === "manual");

  return (
    <Modal open={open} onClose={onClose} wide title="Daftarkan streamer"
      sub="Semua data dicek dulu: akun Roblox, join komunitas, akun TikTok, dan join server Discord."
      footer={<>
        <button className="btn btn-ghost" onClick={onClose}>Batal</button>
        {check?.ok
          ? <button className="btn btn-primary" disabled={saving} onClick={submit}>{saving ? <Spinner /> : <UserPlus className="size-4" {...ICON} />}{check.existing ? "Simpan perubahan" : "Daftarkan"}</button>
          : <button className="btn btn-primary" disabled={!filled || checking} onClick={runCheck}>{checking ? <Spinner /> : <BadgeCheck className="size-4" {...ICON} />}Cek data</button>}
      </>}>
      <div className="grid grid-cols-2 gap-6 max-md:grid-cols-1">
        <div className="space-y-4">
          <Field label="Akun Roblox" htmlFor="st-rbx" hint="Username atau UserId.">
            <input id="st-rbx" className="input" placeholder="builderman atau 156" value={roblox} onChange={(e) => setRoblox(e.target.value)} />
          </Field>
          <Field label="Username TikTok" htmlFor="st-tt" hint="Boleh pakai @ atau link profil.">
            <input id="st-tt" className="input" placeholder="@namatiktok" value={tiktok} onChange={(e) => setTiktok(e.target.value)} />
          </Field>
          <Field label="Username Discord" htmlFor="st-dc" hint="Username (bukan nama tampilan) atau User ID.">
            <input id="st-dc" className="input" placeholder="namadiscord" value={discord} onChange={(e) => setDiscord(e.target.value)} onKeyDown={(e) => e.key === "Enter" && runCheck()} />
          </Field>
          <Field label="Role di game">
            <Segmented value={role} onChange={setRole} options={ROLE_OPTS} />
          </Field>
          <Field label="Catatan internal" htmlFor="st-note" hint="Tidak terlihat oleh pemain.">
            <input id="st-note" className="input" maxLength={300} placeholder="Live tiap Jumat malam" value={note} onChange={(e) => setNote(e.target.value)} />
          </Field>
        </div>

        <div className="min-w-0">
          <p className="label">Hasil pengecekan</p>
          {checking ? <Loading text="Mengecek data" /> : check ? (
            <div className="space-y-2">
              <CheckRow ok={check.roblox.ok} icon={Users} title="Akun Roblox"
                text={check.roblox.user ? `${check.roblox.user.displayName} (@${check.roblox.user.name}) · ${check.roblox.user.id}` : check.roblox.error}
                img={check.roblox.user?.headshot} />
              <CheckRow ok={check.group.ok} icon={BadgeCheck} title={`Komunitas ${cfg?.groupName ?? ""}`.trim()}
                text={check.group.ok ? `Anggota · ${check.group.role}` : check.group.error} />
              {check.summit && (
                <CheckRow ok={check.summit.ok} warn={!check.summit.ok} icon={Mountain} title="Summit"
                  text={check.summit.error ? check.summit.error : `${check.summit.count} summit${check.summit.min ? ` · minimal ${check.summit.min} untuk daftar lewat Discord` : ""}`} />
              )}
              <CheckRow ok={check.tiktok.ok} warn={check.tiktok.status === "unknown"} icon={Music2} title="TikTok"
                text={check.tiktok.status === "ok" ? `@${check.tiktok.username}${check.tiktok.nickname ? ` · ${check.tiktok.nickname}` : ""}` : check.tiktok.message} />
              <CheckRow ok={check.discord.ok} icon={MessageCircle} title={`Discord ${cfg?.discord.guildName ?? ""}`.trim()}
                text={check.discord.ok ? `@${check.discord.user?.username}${check.discord.joinedAt ? ` · join ${dateTime(check.discord.joinedAt)}` : ""}` : check.discord.error}
                img={check.discord.avatar} />
              {check.existing && (
                <Alert tone="info" title="Sudah terdaftar">
                  {check.existing.displayName || check.existing.name} sudah ada di daftar ({ROLE_LABEL[check.existing.role]}). Menyimpan akan memperbarui datanya.
                </Alert>
              )}
            </div>
          ) : (
            <div className="rounded-control border border-dashed border-line p-4 text-sm text-fg-subtle">
              Isi ketiga akun lalu tekan <span className="text-fg-muted">Cek data</span>. Streamer baru bisa didaftarkan kalau semuanya lolos.
            </div>
          )}
          {canManual && (
            <label className="mt-3 flex items-start gap-2.5 text-[13px] text-fg-muted">
              <input type="checkbox" className="mt-0.5 size-4 accent-accent" checked={manual} onChange={(e) => setManual(e.target.checked)} />
              <span>Saya sudah membuka profil TikTok ini dan memastikan akunnya benar (akun private tidak bisa dicek otomatis).</span>
            </label>
          )}
          {err && <div className="mt-3"><Alert title="Gagal">{err}</Alert></div>}
        </div>
      </div>
    </Modal>
  );
}

function CheckRow({ ok, warn, icon: Icon, title, text, img }: { ok: boolean; warn?: boolean; icon: LucideIcon; title: string; text?: string; img?: string }) {
  const S = ok ? CircleCheck : warn ? CircleAlert : CircleX;
  const tone = ok ? "text-success" : warn ? "text-warning" : "text-danger";
  return (
    <div className="flex items-center gap-3 rounded-control bg-canvas p-3">
      {img ? <Avatar name={title} src={img} size="size-8" /> : <span className="grid size-8 shrink-0 place-items-center rounded-full bg-surface-2 text-fg-subtle"><Icon className="size-4" {...ICON} /></span>}
      <div className="min-w-0 flex-1">
        <p className="text-[13px] text-fg-muted">{title}</p>
        <p className="truncate text-fg">{text || "-"}</p>
      </div>
      <S className={`size-[18px] shrink-0 ${tone}`} {...ICON} />
    </div>
  );
}

// ---------------------------------------------------------------- detail

function DetailModal({ r, busy, onClose, onRecheck, onRole, onRemove }: {
  r: StreamerRecord | null; busy: boolean; onClose: () => void;
  onRecheck: (r: StreamerRecord) => void; onRole: (r: StreamerRecord, role: StreamerRole | "") => void; onRemove: (r: StreamerRecord) => void;
}) {
  if (!r) return null;
  const other: StreamerRole = r.role === "ContentCreators" ? "Streamers" : "ContentCreators";
  return (
    <Modal open onClose={onClose} wide title={r.displayName || r.name} sub={`@${r.name} · ${r.userId} · terdaftar ${dateTime(r.createdAt)}`}
      footer={<>
        <button className="btn btn-ghost mr-auto text-danger" disabled={busy} onClick={() => onRemove(r)}><Trash2 className="size-4" {...ICON} />Hapus</button>
        <button className="btn btn-ghost" disabled={busy} onClick={() => onRecheck(r)}>{busy ? <Spinner /> : <RefreshCw className="size-4" {...ICON} />}Cek ulang</button>
        {r.role ? (
          <>
            <button className="btn btn-ghost" disabled={busy} onClick={() => onRole(r, other)}>Jadikan {ROLE_LABEL[other].toLowerCase()}</button>
            <button className="btn btn-danger" disabled={busy} onClick={() => onRole(r, "")}><ShieldOff className="size-4" {...ICON} />Cabut role</button>
          </>
        ) : (
          <button className="btn btn-primary" disabled={busy} onClick={() => onRole(r, "Streamers")}><BadgeCheck className="size-4" {...ICON} />Aktifkan lagi</button>
        )}
      </>}>
      <div className="grid grid-cols-2 gap-6 max-md:grid-cols-1">
        <div className="space-y-2">
          <Info label="Role" value={r.role ? <Pill tone="accent">{ROLE_LABEL[r.role]}</Pill> : <Pill>Dicabut</Pill>} />
          <Info label="Di game" value={<span className="flex flex-wrap items-center gap-2"><GamePill r={r} /><span className="text-xs text-fg-subtle">{r.game.source ? `dari ${r.game.source === "Panel" ? "panel game" : "dashboard"} · ${ago(r.game.at)}` : ""}</span></span>} />
          {r.game.error && <p className="text-xs text-fg-subtle">{r.game.error}</p>}
          <Info label="Komunitas" value={<span className="flex items-center gap-2"><GroupPill r={r} /><span className="text-xs text-fg-subtle">dicek {ago(r.group.checkedAt)}</span></span>} />
          <Info label="TikTok" value={<TikTokCell r={r} />} />
          <Info label="Discord" value={<span className="flex flex-col gap-0.5"><DiscordCell r={r} />
            <span className="text-xs text-fg-subtle">{r.discord.joinedAt ? `Join server ${dateTime(r.discord.joinedAt)} · ` : ""}dicek {ago(r.discord.checkedAt)}</span>
            {r.discord.error && <span className="text-xs text-danger">{r.discord.error}</span>}</span>} />
          <Info label="Live TikTok" value={r.live?.live ? (
            <span className="flex flex-wrap items-center gap-2">
              <Pill tone="danger" icon={Radio}>Live</Pill>
              <a className="text-fg hover:underline" href={`https://www.tiktok.com/@${r.tiktok.username}/live`} target="_blank" rel="noreferrer">{r.live.title || "Tonton"}</a>
              <span className="text-xs text-fg-subtle">mulai {ago(r.live.startedAt)}</span>
            </span>
          ) : (
            <span className="text-xs text-fg-subtle">
              {r.live?.checkedAt ? `Tidak live · dicek ${ago(r.live.checkedAt)}` : "Belum dicek"}
              {r.live?.endedAt && !r.live.endedAt.startsWith("0001") ? ` · live terakhir selesai ${ago(r.live.endedAt)}` : ""}
            </span>
          )} />
          {r.note && <Info label="Catatan" value={<span className="text-fg-muted">{r.note}</span>} />}
        </div>
        <div className="min-w-0">
          <p className="label flex items-center gap-1.5"><History className="size-4 text-fg-subtle" {...ICON} />Riwayat</p>
          {r.history?.length ? (
            <ol className="max-h-80 space-y-2.5 overflow-y-auto pr-1">
              {r.history.map((h, i) => (
                <li key={i} className="flex gap-3 text-[13px]">
                  <span className="mt-1.5 size-1.5 shrink-0 rounded-full bg-line-strong" />
                  <span className="min-w-0"><span className="block text-fg">{h.text}</span><span className="text-xs text-fg-subtle">{dateTime(h.time)}</span></span>
                </li>
              ))}
            </ol>
          ) : <p className="text-sm text-fg-subtle">Belum ada riwayat.</p>}
        </div>
      </div>
    </Modal>
  );
}

// ---------------------------------------------------------------- self-registrations from Discord

const TT_REQ: Record<string, { tone: Tone; label: string }> = {
  ok: { tone: "success", label: "TikTok valid" },
  notfound: { tone: "warning", label: "TikTok tidak terbaca (private?)" },
  unknown: { tone: "warning", label: "TikTok belum pasti" },
};

function Requests({ universe, data, loading, error, onChanged }: {
  universe: string; data: StreamerRequest[] | null; loading: boolean; error: string | null; onChanged: (rec?: StreamerRecord) => void;
}) {
  const { toast } = useApp();
  const [approve, setApprove] = useState<StreamerRequest | null>(null);
  const [reject, setReject] = useState<StreamerRequest | null>(null);
  const [role, setRole] = useState<StreamerRole>("Streamers");
  const [reason, setReason] = useState("");
  const [saving, setSaving] = useState(false);
  const [showDone, setShowDone] = useState(false);

  if (loading) return <Loading />;
  if (error) return <Alert title="Gagal memuat permintaan">{error}</Alert>;
  const all = data ?? [];
  const rows = all.filter((r) => showDone || r.status === "pending");
  const decided = all.filter((r) => r.status !== "pending").length;

  const doApprove = async () => {
    if (!approve) return;
    setSaving(true);
    try {
      const res = await api<{ record: StreamerRecord }>(`/universes/${universe}/streamer-requests/${approve.id}/approve`, { method: "POST", body: { role }, confirm: true });
      toast(`${approve.displayName || approve.name} diterima sebagai ${ROLE_LABEL[role].toLowerCase()}. Pendaftar dapat DM.`);
      setApprove(null);
      onChanged(res.record);
    } catch (e) {
      toast((e as Error).message, "danger");
    } finally {
      setSaving(false);
    }
  };
  const doReject = async () => {
    if (!reject) return;
    setSaving(true);
    try {
      await api(`/universes/${universe}/streamer-requests/${reject.id}/reject`, { method: "POST", body: { reason: reason.trim() }, confirm: true });
      toast(`Permintaan ${reject.displayName || reject.name} ditolak.`);
      setReject(null);
      onChanged();
    } catch (e) {
      toast((e as Error).message, "danger");
    } finally {
      setSaving(false);
    }
  };

  return (
    <>
      {rows.length ? (
        <Table minWidth="min-w-[900px]" head={<>
          <th className="th">Roblox</th><th className="th">TikTok</th><th className="th">Discord</th><th className="th">Dikirim</th><th className="th">Status</th><th className="th w-0" />
        </>}>
          {rows.map((r) => {
            const tt = TT_REQ[r.tiktokStatus] ?? TT_REQ.unknown;
            return (
              <tr key={r.id} className="row">
                <td className="td">
                  <div className="flex items-center gap-2.5 text-fg">
                    <Avatar name={r.displayName || r.name} src={r.headshot} />
                    <span className="min-w-0">
                      <span className="block truncate">{r.displayName || r.name}</span>
                      <span className="block truncate text-xs text-fg-subtle">@{r.name} · {r.summits ?? 0} summit{r.groupRole ? ` · ${r.groupRole}` : ""}</span>
                    </span>
                  </div>
                </td>
                <td className="td">
                  <a className="block truncate text-fg hover:underline" href={`https://www.tiktok.com/@${r.tiktok}`} target="_blank" rel="noreferrer">@{r.tiktok}</a>
                  <span className="text-xs"><StatusText tone={tt.tone}>{r.tiktokNick ? `${tt.label} · ${r.tiktokNick}` : tt.label}</StatusText></span>
                </td>
                <td className="td">
                  <div className="flex items-center gap-2">
                    <Avatar name={r.discordNick || r.discordName} src={r.avatar} size="size-6" />
                    <span className="min-w-0">
                      <span className="block truncate text-fg">@{r.discordName}</span>
                      {r.discordNick && <span className="block truncate text-xs text-fg-subtle">{r.discordNick}</span>}
                    </span>
                  </div>
                </td>
                <td className="td whitespace-nowrap">{ago(r.createdAt)}</td>
                <td className="td">
                  {r.status === "pending" ? <Pill tone="warning">Menunggu</Pill>
                    : r.status === "approved" ? <Pill tone="success">{r.auto ? "Otomatis" : "Diterima"} · {ROLE_LABEL[r.role ?? ""] ?? r.role}</Pill>
                    : <Pill tone="danger">Ditolak</Pill>}
                  {r.reason && <span className="mt-0.5 block max-w-[220px] truncate text-xs text-fg-subtle" title={r.reason}>{r.reason}</span>}
                </td>
                <td className="td text-right whitespace-nowrap">
                  {r.status === "pending" && (
                    <>
                      <button className="btn btn-ghost btn-sm" onClick={() => { setReason(""); setReject(r); }}><X className="size-4" {...ICON} />Tolak</button>
                      <button className="btn btn-primary btn-sm ml-1.5" onClick={() => { setRole("Streamers"); setApprove(r); }}><Check className="size-4" {...ICON} />Terima</button>
                    </>
                  )}
                </td>
              </tr>
            );
          })}
        </Table>
      ) : (
        <Empty icon={Inbox} title={showDone ? "Belum ada permintaan" : "Tidak ada permintaan menunggu"} text="Player mendaftar sendiri lewat tombol di channel klaim Discord." />
      )}
      {decided > 0 && (
        <div className={rows.length ? "mt-9" : ""}>
          <button className="btn btn-ghost btn-sm" onClick={() => setShowDone((v) => !v)}>
            <History className="size-4" {...ICON} />{showDone ? "Sembunyikan yang sudah diproses" : `Lihat yang sudah diproses (${decided})`}
          </button>
        </div>
      )}

      <Modal open={!!approve} onClose={() => setApprove(null)} title={`Terima ${approve?.displayName || approve?.name}?`}
        sub="Semua syarat dicek ulang dulu. Kalau lolos, role langsung aktif di game dan pendaftar dapat DM."
        footer={<><button className="btn btn-ghost" onClick={() => setApprove(null)}>Batal</button>
          <button className="btn btn-primary" disabled={saving} onClick={doApprove}>{saving ? <Spinner /> : <Check className="size-4" {...ICON} />}Terima</button></>}>
        {approve && (
          <div className="space-y-4">
            <Field label="Role di game"><Segmented value={role} onChange={setRole} options={ROLE_OPTS} /></Field>
            {approve.tiktokStatus !== "ok" && (
              <Alert tone="warning" title="TikTok belum terverifikasi otomatis">
                Buka <a className="text-fg underline" href={`https://www.tiktok.com/@${approve.tiktok}`} target="_blank" rel="noreferrer">@{approve.tiktok}</a> dulu. Menerima berarti kamu sudah memastikan akunnya benar.
              </Alert>
            )}
          </div>
        )}
      </Modal>

      <Modal open={!!reject} onClose={() => setReject(null)} title={`Tolak ${reject?.displayName || reject?.name}?`} sub="Pendaftar dapat DM berisi alasan ini dan bisa daftar lagi."
        footer={<><button className="btn btn-ghost" onClick={() => setReject(null)}>Batal</button>
          <button className="btn btn-danger" disabled={saving} onClick={doReject}>{saving ? <Spinner /> : <X className="size-4" {...ICON} />}Tolak</button></>}>
        <Field label="Alasan (opsional)" htmlFor="rq-reason">
          <input id="rq-reason" className="input" maxLength={300} placeholder="Akun TikTok belum pernah live" value={reason} onChange={(e) => setReason(e.target.value)} />
        </Field>
      </Modal>
    </>
  );
}

// ---------------------------------------------------------------- requirements (live settings)

function RequirementCard() {
  const { toast, confirm } = useApp();
  const st = useAsync((signal) => api<StreamerSettings>("/streamers/settings", { signal }), []);
  const [val, setVal] = useState("");
  const [saving, setSaving] = useState(false);
  useEffect(() => {
    if (st.data) setVal(String(st.data.minSummits ?? 0));
  }, [st.data]);

  const cur = st.data?.minSummits ?? 0;
  const n = Number(val);
  const valid = val.trim() !== "" && Number.isInteger(n) && n >= 0 && n <= 1000000;
  const changed = valid && n !== cur;

  const save = async () => {
    if (!changed) return;
    const ok = await confirm({
      title: n ? `Minimal ${n} summit?` : "Hapus syarat summit?",
      body: <p>Berlaku langsung untuk pendaftaran baru lewat Discord. Pesan syarat di channel klaim ikut diperbarui. Streamer lama dan pendaftaran dari dashboard tidak terpengaruh.</p>,
      confirmLabel: "Simpan",
    });
    if (!ok) return;
    setSaving(true);
    try {
      const v = await api<StreamerSettings>("/streamers/settings", { method: "PUT", body: { minSummits: n }, confirm: true });
      st.setData(v);
      toast(n ? `Minimal summit sekarang ${n}.` : "Syarat summit dihapus.");
    } catch (e) {
      toast((e as Error).message, "danger");
    } finally {
      setSaving(false);
    }
  };

  if (st.error) return <div className="mb-6"><Alert tone="warning" title="Pengaturan syarat tidak terbaca">{st.error}</Alert></div>;
  return (
    <div className="card mb-6 flex flex-wrap items-center gap-x-6 gap-y-3">
      <div className="flex min-w-[min(100%,16rem)] flex-1 items-center gap-3">
        <span className="grid size-8 shrink-0 place-items-center rounded-control bg-surface-2"><Mountain className="size-4" {...ICON} /></span>
        <div className="min-w-0">
          <p className="text-fg">Minimal summit untuk daftar lewat Discord</p>
          <p className="text-[12.5px] text-fg-subtle">{cur ? `Sekarang ${cur} summit.` : "Belum ada syarat summit."} Streamer lama tetap diterima otomatis.</p>
        </div>
      </div>
      <div className="flex items-center gap-2">
        <input className="input h-9 w-28" type="number" min={0} step={1} inputMode="numeric" aria-label="Minimal summit" value={val}
          onChange={(e) => setVal(e.target.value)} onKeyDown={(e) => e.key === "Enter" && save()} disabled={st.loading} />
        <button className="btn btn-primary btn-sm" disabled={!changed || saving} onClick={save}>{saving ? <Spinner /> : <Save className="size-4" {...ICON} />}Simpan</button>
      </div>
    </div>
  );
}

// ---------------------------------------------------------------- creator roles that exist only in the game

type GameOnly = { userId: number; name: string; role: string; source?: string; at?: string };

function GameOnlyCard({ universe, onComplete, tick }: { universe: string; onComplete: (g: GameOnly) => void; tick: number }) {
  const [fresh, setFresh] = useState(0);
  const data = useAsync((signal) => api<{ streamers: GameOnly[] }>(`/universes/${universe}/streamers-game`, { signal, query: { fresh: fresh ? 1 : undefined } }), [universe, fresh, tick]);
  const [users, setUsers] = useState<Record<number, RobloxUser>>({});
  const list = data.data?.streamers ?? [];

  useEffect(() => {
    const ids = list.map((g) => g.userId).filter((id) => !users[id]).slice(0, 100);
    if (!ids.length) return;
    api<{ users: RobloxUser[] }>("/users/batch", { query: { ids: ids.join(",") } })
      .then((r) => setUsers((m) => ({ ...m, ...Object.fromEntries(r.users.map((x) => [x.id, x])) })))
      .catch(() => {});
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [data.data]);

  if (data.loading && !data.data) return null;
  if (data.error) return <div className="mt-6"><Alert tone="warning" title="Streamer lama dari game tidak terbaca">{data.error}</Alert></div>;
  if (!list.length) return null;

  return (
    <Card className="mt-6" title={`Streamer lama dari game (${list.length})`}
      sub="Sudah punya role dari panel game, tapi belum ada data TikTok dan Discord, jadi belum dapat notifikasi live. Mereka diterima otomatis kalau daftar lewat Discord, atau lengkapi di sini."
      actions={<button className="btn btn-ghost btn-sm" onClick={() => setFresh((n) => n + 1)} disabled={data.loading}>{data.loading ? <Spinner /> : <RefreshCw className="size-4" {...ICON} />}Pindai ulang</button>}>
      <Table minWidth="min-w-[560px]" head={<><th className="th">Pemain</th><th className="th">Role</th><th className="th">Tercatat</th><th className="th w-0" /></>}>
        {list.map((g) => {
          const u = users[g.userId];
          return (
            <tr key={g.userId} className="row">
              <td className="td">
                <div className="flex items-center gap-2.5 text-fg">
                  <Avatar name={u?.displayName ?? g.name ?? String(g.userId)} src={u?.headshot} />
                  <span className="min-w-0">
                    <span className="block truncate">{u?.displayName ?? g.name ?? g.userId}</span>
                    <span className="block truncate text-xs text-fg-subtle">@{u?.name ?? g.name ?? "?"} · {g.userId}</span>
                  </span>
                </div>
              </td>
              <td className="td"><Pill tone="accent">{ROLE_LABEL[g.role] ?? g.role}</Pill></td>
              <td className="td whitespace-nowrap text-fg-subtle">{g.source === "Panel" ? "Panel game" : "Impor"} · {ago(g.at)}</td>
              <td className="td text-right"><button className="btn btn-ghost btn-sm" onClick={() => onComplete(g)}><UserPlus className="size-4" {...ICON} />Lengkapi</button></td>
            </tr>
          );
        })}
      </Table>
    </Card>
  );
}

function Info({ label, value }: { label: string; value: ReactNode }) {
  return (
    <div className="flex items-start gap-3 border-b border-line py-2 last:border-0">
      <span className="w-24 shrink-0 text-[13px] text-fg-subtle">{label}</span>
      <div className="min-w-0 flex-1">{value}</div>
    </div>
  );
}
