import { useState } from "react";
import { Headphones, KeyRound, LogOut, Plus, Power, Save, Trash2, UserPlus } from "lucide-react";
import { api } from "../lib/api";
import { useApp } from "../lib/app";
import { useAsync, useInterval, useLocalState } from "../lib/hooks";
import { Alert, Avatar, Card, Empty, Field, ICON, Loading, Modal, PageHead, Pill, Segmented, Spinner, type Tone } from "../components/ui";

type Settings = { prefix: string; volume: number; idleMinutes: number };
type Identity = { id: string; name: string; avatar?: string; public: boolean; messageContent: boolean; inGuild: boolean; guilds: GuildRef[]; inviteUrl: string };
type GuildRef = { id: string; name: string };
type MusicBot = {
  id: string; source: "warden" | "token"; userId: string; name: string; avatar?: string; enabled: boolean; addedAt: string;
  state: "ready" | "invalid" | "missing" | "error"; identity?: Identity;
  player?: { online: boolean; error?: string; sessions: { guildId: string; channelId: string; title: string; queue: number; paused: boolean }[] };
};
type State = { revision: number; settings: Settings; bots: MusicBot[]; maxBots: number; guilds: GuildRef[]; guildId: string; wardenToken: boolean; player: boolean };

const STATE: Record<MusicBot["state"], { tone: Tone; label: string }> = {
  ready: { tone: "success", label: "Token valid" },
  invalid: { tone: "danger", label: "Token ditolak" },
  missing: { tone: "danger", label: "Token tidak ada" },
  error: { tone: "warning", label: "Gagal diperiksa" },
};

export function EclipseMusic() {
  // Same key as the server picker on /discord, so both pages follow one selection.
  const [saved, save] = useLocalState("hihu.discord.guild.live", "");
  const { data, error, loading, reload } = useAsync(signal => api<State>("/discord/music", { signal, query: { guildId: saved } }), [saved]);
  // Player status changes on its own (songs end, bots join voice), so refresh while the page is open.
  useInterval(() => { if (!document.hidden && !busy) reload(); }, 30_000);
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState("");
  const [adding, setAdding] = useState(false);
  const [removing, setRemoving] = useState<MusicBot | null>(null);
  const { confirm, toast } = useApp();

  const run = async (fn: () => Promise<unknown>) => {
    setBusy(true);
    setProblem("");
    try {
      await fn();
      reload();
      return true;
    } catch (e) {
      setProblem((e as Error).message);
      return false;
    } finally {
      setBusy(false);
    }
  };

  const head = <PageHead title="Eclipse Music" sub="Atur bot musik untuk server Discord kamu. Bot berikutnya dipakai saat voice channel lain sedang dipakai." />;
  if (loading && !data) return <>{head}<Loading text="Memeriksa bot musik" /></>;
  if (!data) return <>{head}<Alert title="Gagal memuat Eclipse Music" action={<button className="btn btn-ghost" onClick={reload}>Coba lagi</button>}>{error}</Alert></>;

  const full = data.bots.length >= data.maxBots;
  const guild = data.guilds.find(g => g.id === data.guildId);
  return (
    <>
      {head}
      <div className="flex flex-col gap-4">
        {!data.player && (
          <Alert tone="warning" title="Pemutar musik belum berjalan">
            Jalankan Start-Music.bat di komputer yang menyalakan bot, lalu muat ulang halaman ini. Jalankan di satu tempat saja.
          </Alert>
        )}
        {error && <Alert title="Data terakhir gagal dimuat">{error}</Alert>}
        {problem && <Alert title="Perubahan gagal">{problem}</Alert>}

        <Card>
          <Field label={`Server Discord · ${data.guilds.length}`} htmlFor="music-guild" hint="Pengaturan disimpan per server. Bot musik yang sama bisa dipakai di semua server.">
            <select id="music-guild" className="input truncate" disabled={busy || loading || !data.guilds.length} value={data.guildId} onChange={e => save(e.target.value)}>
              {!data.guilds.length && <option value="">Belum ada server</option>}
              {data.guilds.map(g => <option key={g.id} value={g.id}>{g.name || "Server tanpa nama"} · {g.id}</option>)}
            </select>
          </Field>
        </Card>

        {guild ? (
          <SettingsCard key={`${data.guildId}:${data.revision}`} state={data} server={guild.name} busy={busy || loading} save={settings =>
            run(() => api("/discord/music", { method: "PUT", confirm: true, body: { revision: data.revision, guildId: data.guildId, settings } }))} />
        ) : (
          <Alert tone="warning" title="Belum ada server">Undang bot musik atau Eclipse Warden ke server Discord dulu, lalu muat ulang halaman ini.</Alert>
        )}

        <Card
          title={`Bot musik · ${data.bots.length}/${data.maxBots}`}
          sub="Urutan menentukan bot yang dipakai lebih dulu."
          actions={<button className="btn btn-primary" disabled={busy || full} onClick={() => setAdding(true)}><Plus className="size-4" {...ICON} />Tambah bot</button>}
        >
          {!data.bots.length ? (
            <Empty icon={Headphones} title="Belum ada bot musik" text="Tambahkan bot pertama. Untuk tes, pakai token Eclipse Warden yang sudah ada." />
          ) : (
            <ul className="-mx-5 -mb-5 divide-y divide-line border-t border-line">
              {data.bots.map((bot, i) => (
                <BotRow key={bot.id} bot={bot} index={i + 1} busy={busy} server={guild?.name} guildId={data.guildId} running={data.player}
                  leave={async () => {
                    if (!guild || !await confirm({
                      title: "Keluarkan bot musik?", confirmLabel: "Keluarkan bot", danger: true, typeToConfirm: guild.name,
                      body: <p>{bot.name || "Bot musik"} keluar dari {guild.name}. Bot tetap tersimpan dan bisa diundang lagi.</p>,
                    })) return;
                    if (await run(() => api(`/discord/guilds/${data.guildId}/bots/${bot.id}`, { method: "DELETE", confirm: true }))) toast("Bot musik sudah keluar dari server.");
                  }}
                  toggle={() => run(() => api(`/discord/music/bots/${bot.id}`, { method: "PUT", confirm: true, body: { revision: data.revision, enabled: !bot.enabled } }))}
                  remove={() => setRemoving(bot)} />
              ))}
            </ul>
          )}
        </Card>
      </div>

      <AddBot open={adding} busy={busy} wardenAvailable={data.wardenToken && !data.bots.some(b => b.source === "warden")}
        onClose={() => setAdding(false)}
        submit={body => run(() => api("/discord/music/bots", { method: "POST", confirm: true, body: { revision: data.revision, ...body } }))} />

      <Modal open={!!removing} onClose={() => setRemoving(null)} title="Hapus bot musik?"
        sub={removing ? `${removing.name} akan dilepas dari Eclipse Music.` : undefined}
        footer={<>
          <button className="btn btn-ghost" onClick={() => setRemoving(null)}>Batal</button>
          <button className="btn btn-danger" disabled={busy} onClick={async () => {
            const bot = removing;
            if (bot && await run(() => api(`/discord/music/bots/${bot.id}`, { method: "DELETE", confirm: true, body: { revision: data.revision } }))) setRemoving(null);
          }}>{busy ? <Spinner /> : <Trash2 className="size-4" {...ICON} />}Hapus bot</button>
        </>}>
        <p className="text-fg-muted">
          {removing?.source === "warden"
            ? "Eclipse Warden tetap berjalan. Hanya penandanya di Eclipse Music yang dihapus."
            : "Token bot ini dihapus dari server dashboard. Akun bot di Discord tidak ikut terhapus."}
        </p>
      </Modal>
    </>
  );
}

function SettingsCard({ state, server, busy, save }: { state: State; server: string; busy: boolean; save: (s: Settings) => void }) {
  const [form, setForm] = useState({ prefix: state.settings.prefix, volume: String(state.settings.volume), idleMinutes: String(state.settings.idleMinutes) });
  const next: Settings = { prefix: form.prefix.trim(), volume: Number(form.volume), idleMinutes: Number(form.idleMinutes) };
  const changed = next.prefix !== state.settings.prefix || next.volume !== state.settings.volume || next.idleMinutes !== state.settings.idleMinutes;
  const valid = /^[^\s@#`]{1,5}$/u.test(next.prefix) && Number.isInteger(next.volume) && next.volume >= 1 && next.volume <= 100
    && Number.isInteger(next.idleMinutes) && next.idleMinutes >= 1 && next.idleMinutes <= 60;
  return (
    <Card title={`Pengaturan · ${server || "Server tanpa nama"}`} sub={`Contoh perintah: ${next.prefix || "!"}play Hindia Evaluasi`}
      actions={<button className="btn btn-ghost" disabled={busy || !changed || !valid} onClick={() => save(next)}><Save className="size-4" {...ICON} />Simpan</button>}>
      <div className="grid grid-cols-3 gap-4 max-md:grid-cols-1">
        <Field label="Prefix perintah" htmlFor="music-prefix" hint="1–5 karakter tanpa spasi.">
          <input id="music-prefix" className="input" maxLength={5} value={form.prefix} onChange={e => setForm({ ...form, prefix: e.target.value })} />
        </Field>
        <Field label="Volume awal (%)" htmlFor="music-volume" hint="1–100.">
          <input id="music-volume" className="input" type="number" min={1} max={100} value={form.volume} onChange={e => setForm({ ...form, volume: e.target.value })} />
        </Field>
        <Field label="Keluar otomatis (menit)" htmlFor="music-idle" hint="Saat tidak ada lagu atau pendengar.">
          <input id="music-idle" className="input" type="number" min={1} max={60} value={form.idleMinutes} onChange={e => setForm({ ...form, idleMinutes: e.target.value })} />
        </Field>
      </div>
      {!valid && <p className="mt-3 text-xs text-danger">Periksa lagi isian di atas.</p>}
    </Card>
  );
}

function BotRow({ bot, index, busy, server, guildId, running, leave, toggle, remove }: {
  bot: MusicBot; index: number; busy: boolean; server?: string; guildId: string; running: boolean; leave: () => void; toggle: () => void; remove: () => void;
}) {
  const session = bot.player?.sessions.find(s => s.guildId === guildId);
  const id = bot.identity;
  const state = STATE[bot.state];
  return (
    <li className="flex flex-wrap items-center gap-3 px-5 py-3.5">
      <Avatar name={bot.name} src={bot.avatar} size="size-9" />
      <div className="min-w-0 flex-1">
        <p className="flex flex-wrap items-center gap-2">
          <span className="truncate font-medium">{bot.name || "Bot tanpa nama"}</span>
          <span className="text-xs text-fg-subtle">Bot {index}</span>
        </p>
        <div className="mt-1 flex flex-wrap gap-1.5">
          <Pill tone={state.tone}>{state.label}</Pill>
          {!bot.enabled && <Pill>Nonaktif</Pill>}
          {running && bot.enabled && bot.source === "token" && (bot.player?.online
            ? <Pill tone="success">Online</Pill>
            : <Pill tone="danger">{bot.player?.error || "Offline"}</Pill>)}
          {bot.source === "warden" && <Pill tone="info" icon={KeyRound}>Token Eclipse Warden</Pill>}
          {id && server !== undefined && <Pill tone={id.inGuild ? "success" : "warning"}>{id.inGuild ? "Sudah di server ini" : "Belum di server ini"}</Pill>}
          {id && <Pill>Ada di {id.guilds.length} server</Pill>}
          {id && !id.messageContent && <Pill tone="warning">Message Content mati</Pill>}
          {id?.public && <Pill tone="warning">Bot publik</Pill>}
        </div>
        {session && (
          <p className="mt-1.5 truncate text-xs text-fg-muted">
            {session.title ? `${session.paused ? "Dijeda" : "Memutar"}: ${session.title}` : "Di voice channel, antrean kosong"}
            {session.queue > 0 && ` · ${session.queue} lagu di antrean`}
          </p>
        )}
        {bot.source === "warden" && <p className="mt-1.5 text-xs text-fg-subtle">Tidak dipakai pemutar agar Eclipse Warden tidak terganggu. Tambahkan bot terpisah untuk memutar musik.</p>}
      </div>
      <div className="flex items-center gap-1.5">
        {id && <a className="btn btn-ghost" href={id.inviteUrl} target="_blank" rel="noreferrer" title="Server bisa dipilih di Discord"><UserPlus className="size-4" {...ICON} />{id.inGuild ? "Undang ke server lain" : "Undang"}</a>}
        {id?.inGuild && bot.source === "token" && <button className="btn btn-ghost" disabled={busy} onClick={leave}><LogOut className="size-4" {...ICON} />Keluarkan</button>}
        <button className="btn btn-ghost" disabled={busy} onClick={toggle}><Power className="size-4" {...ICON} />{bot.enabled ? "Nonaktifkan" : "Aktifkan"}</button>
        <button className="icon-btn" disabled={busy} onClick={remove} aria-label={`Hapus ${bot.name}`}><Trash2 className="size-[18px]" {...ICON} /></button>
      </div>
    </li>
  );
}

function AddBot({ open, busy, wardenAvailable, onClose, submit }: {
  open: boolean; busy: boolean; wardenAvailable: boolean; onClose: () => void;
  submit: (body: { source: "warden" | "token"; token?: string }) => Promise<boolean>;
}) {
  const [source, setSource] = useState<"warden" | "token">(wardenAvailable ? "warden" : "token");
  const [token, setToken] = useState("");
  const mode = wardenAvailable ? source : "token";
  const close = () => {
    setToken("");
    onClose();
  };
  const send = async () => {
    if (await submit(mode === "warden" ? { source: "warden" } : { source: "token", token })) close();
  };
  return (
    <Modal open={open} onClose={close} title="Tambah bot musik" sub="Token diperiksa ke Discord sebelum disimpan."
      footer={<>
        <button className="btn btn-ghost" onClick={close}>Batal</button>
        <button className="btn btn-primary" disabled={busy || (mode === "token" && token.trim().length < 50)} onClick={send}>
          {busy ? <Spinner /> : <Plus className="size-4" {...ICON} />}Periksa dan simpan
        </button>
      </>}>
      <div className="flex flex-col gap-4">
        {wardenAvailable && (
          <Segmented value={mode} onChange={setSource} options={[{ value: "warden", label: "Pakai token Eclipse Warden" }, { value: "token", label: "Token bot baru" }]} />
        )}
        {mode === "warden" ? (
          <p className="text-fg-muted">Dashboard memakai token Eclipse Warden yang sudah tersimpan di server. Token tidak disalin dan tidak ditampilkan.</p>
        ) : (
          <Field label="Token bot" htmlFor="music-token" hint="Dikirim sekali ke server dashboard, lalu tidak pernah ditampilkan lagi. Aktifkan Message Content Intent di Developer Portal.">
            <input id="music-token" className="input" type="password" autoComplete="off" spellCheck={false} value={token} onChange={e => setToken(e.target.value)} />
          </Field>
        )}
      </div>
    </Modal>
  );
}
