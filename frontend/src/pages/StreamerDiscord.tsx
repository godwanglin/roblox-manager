import { useEffect, useState, type ReactNode } from "react";
import { Check, Mountain, Save, History, Inbox, Link2, MessageCircle, Radio, Users, Wrench, X } from "lucide-react";
import { api, type StreamerConfig, type StreamerRecord, type StreamerRequest, type StreamerRole, type StreamerSettings } from "../lib/api";
import { useApp } from "../lib/app";
import { useAsync } from "../lib/hooks";
import { ago } from "../lib/format";
import { Alert, Avatar, Empty, Field, ICON, Loading, Modal, Pill, Segmented, Spinner, Table, type Tone } from "../components/ui";

export const ROLE_LABEL: Record<string, string> = { Streamers: "Streamer", ContentCreators: "Content creator", "": "Tanpa role" };
export const ROLE_OPTS: { value: StreamerRole; label: string }[] = [
  { value: "Streamers", label: "Streamer" },
  { value: "ContentCreators", label: "Content creator" },
];

export function SetupCard({ cfg, error, onChange }: { cfg: StreamerConfig | null; error: string | null; onChange: () => void }) {
  const { toast, confirm, go } = useApp();
  const [fixing, setFixing] = useState(false);
  if (error) return <div className="mb-6"><Alert title="Pengaturan streamer tidak terbaca">{error}</Alert></div>;
  if (!cfg) return null;
  const d = cfg.discord;
  const bot = d.bot;

  const resetup = async () => {
    if (!await confirm({
      title: "Sinkronkan panel registrasi?",
      body: <p>Bot memperbarui panel registrasi di kanal yang terhubung lewat Apps. Panel yang hilang dikirim ulang. Kanal baru tidak dibuat.</p>,
      confirmLabel: "Sinkronkan",
    })) return;
    setFixing(true);
    try {
      await api("/streamers/bot/setup", { method: "POST", confirm: true });
      toast("Panel registrasi diperbarui.");
      onChange();
    } catch (e) {
      toast((e as Error).message, "danger");
      onChange();
    } finally {
      setFixing(false);
    }
  };
  const appsBtn = (
    <button className="btn btn-ghost btn-sm shrink-0" onClick={() => go("apps")}>
      <Link2 className="size-4" {...ICON} />Atur di Apps
    </button>
  );
  const fixBtn = (
    <button className="btn btn-ghost btn-sm shrink-0" disabled={fixing} onClick={resetup}>
      {fixing ? <Spinner /> : <Wrench className="size-4" {...ICON} />}Sinkronkan panel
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
        <Alert title="Panel registrasi bermasalah" action={<div className="flex flex-wrap gap-2">{appsBtn}{fixBtn}</div>}>{bot.setupError} Periksa kanal yang terhubung di Apps.</Alert>
      ) : !bot.claimChannel && !bot.liveChannel ? (
        <Alert tone="info" title="Kanal server utama belum aktif">Pilih server utama di Discord Apps untuk mengatur Registrasi dan Live TikTok. Koneksi server lain tetap berlaku.</Alert>
      ) : null}
      {bot?.liveError && <Alert tone="warning" title="Cek live TikTok bermasalah">{bot.liveError}</Alert>}
      <div className="flex flex-wrap items-center gap-x-6 gap-y-2 text-[13px] text-fg-muted">
        <span className="inline-flex items-center gap-1.5"><Users className="size-4 text-fg-subtle" {...ICON} />Komunitas: <span className="text-fg">{cfg.groupName ?? `Grup ${cfg.groupId}`}</span></span>
        <span className="inline-flex items-center gap-1.5">
          <MessageCircle className="size-4 text-fg-subtle" {...ICON} />Discord: <span className="text-fg">{!d.configured ? "belum diatur" : d.guilds ? `${d.guilds.length} server` : "-"}</span>
          {bot && <Pill tone={bot.connected ? "success" : "danger"}>{bot.connected ? `${bot.botName ?? "Bot"} online` : "Offline"}</Pill>}
        </span>
        {bot?.claimChannel && <span className="inline-flex items-center gap-1.5"><Inbox className="size-4 text-fg-subtle" {...ICON} />#{bot.claimChannel}</span>}
        {bot?.liveChannel && <span className="inline-flex items-center gap-1.5"><Radio className="size-4 text-fg-subtle" {...ICON} />#{bot.liveChannel}</span>}
        {bot?.connected && !bot.setupError && <span className="ml-auto flex flex-wrap gap-2 max-md:ml-0">{appsBtn}{bot.claimChannel && fixBtn}</span>}
      </div>
    </div>
  );
}

export function StatusText({ tone, children }: { tone: Tone; children: ReactNode }) {
  const cls = tone === "success" ? "text-success" : tone === "danger" ? "text-danger" : tone === "warning" ? "text-warning" : tone === "info" ? "text-info" : "text-fg-subtle";
  return <span className={cls}>{children}</span>;
}

// ---------------------------------------------------------------- self-registrations from Discord

const TT_REQ: Record<string, { tone: Tone; label: string }> = {
  ok: { tone: "success", label: "TikTok valid" },
  notfound: { tone: "warning", label: "TikTok tidak terbaca (private?)" },
  unknown: { tone: "warning", label: "TikTok belum pasti" },
};

export function Requests({ universe, data, loading, error, onChanged }: {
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
      const res = await api<{ record: StreamerRecord; warning?: string }>(`/universes/${universe}/streamer-requests/${approve.id}/approve`, { method: "POST", body: { role }, confirm: true });
      toast(`${approve.displayName || approve.name} diterima sebagai ${ROLE_LABEL[role].toLowerCase()}. ${res.warning || "Verified Streamer aktif di Discord."}`, res.warning ? "info" : "success");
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
                      {r.guildId && <span className="block text-xs text-fg-subtle">Server {r.guildId}</span>}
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

export function RequirementCard() {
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
      body: <p>Berlaku langsung untuk pendaftaran baru lewat Discord. Semua panel registrasi yang aktif ikut diperbarui. Streamer lama dan pendaftaran dari dashboard tidak terpengaruh.</p>,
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
