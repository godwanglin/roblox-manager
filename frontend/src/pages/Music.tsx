import { useEffect, useMemo, useRef, useState } from "react";
import { Code, Copy, Download, Music4, Play, RefreshCw, RotateCcw, Square, Trash2, Upload } from "lucide-react";
import { api, apiBlob, type MusicConfig, type MusicItem, type MusicJob, type MusicLuau, type MusicTrack } from "../lib/api";
import { useApp } from "../lib/app";
import { useAsync, useInterval } from "../lib/hooks";
import { bytes, dateTime } from "../lib/format";
import { Alert, Card, Empty, ICON, Loading, Modal, PageHead, Pill, Spinner, Table } from "../components/ui";

const POLL_MS = 1500;

// seconds -> "3:42"
function clock(sec: number): string {
  if (!sec || sec <= 0) return "-";
  const s = Math.round(sec);
  return `${Math.floor(s / 60)}:${String(s % 60).padStart(2, "0")}`;
}

// a track can be uploaded while it has no asset yet; a rejected asset can be replaced
function canUpload(t: MusicTrack): boolean {
  if (t.assetId) return t.moderation === "Rejected";
  return t.status === "processed" || t.status === "failed";
}

// a row can be picked to upload it, or to copy the Luau of the song it belongs to
function selectable(t: MusicTrack): boolean {
  return !!t.assetId || canUpload(t);
}

function statusPill(t: MusicTrack) {
  if (t.status === "uploaded") {
    const tone = t.moderation === "Approved" ? "success" : t.moderation === "Rejected" ? "danger" : "info";
    return <Pill tone={tone}>{t.moderation || "Reviewing"}</Pill>;
  }
  if (t.status === "uploading") return <Pill tone="info">Mengupload</Pill>;
  if (t.status === "failed") return <Pill tone="danger">Gagal</Pill>;
  return <Pill>Siap</Pill>;
}

// uploadPill shows a row's live state from the running upload job.
function uploadPill(it: MusicItem) {
  if (it.status === "running") {
    return (
      <span className="inline-flex items-center gap-1.5">
        <Spinner className="size-3.5" />
        <span className="text-[12.5px] text-fg">{it.stage || "mengupload"}</span>
      </span>
    );
  }
  if (it.status === "done") return <Pill tone="success">Terupload</Pill>;
  if (it.status === "pending") return <Pill>Antre</Pill>;
  return <Pill tone="danger">Gagal upload</Pill>;
}

export function Music() {
  const { toast, confirm } = useApp();
  const cfg = useAsync((signal) => api<MusicConfig>("/music/config", { signal }), []);
  const tracks = useAsync(
    (signal) => api<{ tracks: MusicTrack[] }>("/music/tracks", { signal }).then((r) => r.tracks ?? []),
    [],
  );
  const reloadTracks = tracks.reload;

  const [text, setText] = useState("");
  const [speed, setSpeed] = useState(2.4);
  const [gain, setGain] = useState(-5);
  const [busy, setBusy] = useState(false);
  const [copying, setCopying] = useState(false);
  const [deleting, setDeleting] = useState<MusicTrack | null>(null);
  const [alsoRoblox, setAlsoRoblox] = useState(false);

  const [job, setJob] = useState<MusicJob | null>(null);
  const [uploadJob, setUploadJob] = useState<MusicJob | null>(null);
  const [selected, setSelected] = useState<Set<string>>(new Set());

  // audio preview (fetched with the dashboard token, so a blob URL is needed)
  const audioRef = useRef<HTMLAudioElement | null>(null);
  const urlRef = useRef<string | null>(null);
  const [playing, setPlaying] = useState<string | null>(null);
  const [loadingAudio, setLoadingAudio] = useState<string | null>(null);

  const procRunning = job?.status === "running";
  const upRunning = uploadJob?.status === "running";

  // a 1 s tick while a job runs, so the elapsed counter moves between polls
  const [, setTick] = useState(0);
  useInterval(() => setTick((t) => t + 1), procRunning || upRunning ? 1000 : null);
  const elapsed = (startedAt?: string) =>
    startedAt ? Math.max(0, Math.floor((Date.now() - Date.parse(startedAt)) / 1000)) : 0;

  const list = tracks.data ?? [];
  const byId = useMemo(() => new Map(list.map((t) => [t.id, t])), [list]);
  const selectedTracks = useMemo(
    () => [...selected].map((id) => byId.get(id)).filter((t): t is MusicTrack => !!t && canUpload(t)),
    [selected, byId],
  );

  // which table row a running upload job is working on right now
  const uploadByTrack = useMemo(() => {
    const m = new Map<string, MusicItem>();
    for (const it of uploadJob?.items ?? []) {
      for (const id of it.trackIds ?? []) m.set(id, it);
    }
    return m;
  }, [uploadJob]);

  // counts for the summary line of the upload card
  const upCount = useMemo(() => {
    const c = { done: 0, failed: 0, running: 0, pending: 0 };
    for (const it of uploadJob?.items ?? []) {
      if (it.status === "done") c.done++;
      else if (it.status === "failed") c.failed++;
      else if (it.status === "running") c.running++;
      else c.pending++;
    }
    return c;
  }, [uploadJob]);

  // rough count for the hint under the textarea; the backend does the real parsing
  const detectedLinks = useMemo(() => {
    const urls = text.match(/https?:\/\/[^\s,<>"']+/gi) ?? [];
    if (urls.length) return urls.length;
    return text.split(/[,\n\r]+/).filter((t) => t.trim() && t.includes(".") && t.includes("/")).length;
  }, [text]);

  const speeds = cfg.data?.speeds ?? [1.5, 2, 2.4, 3, 3.5, 5, 8];
  const gains = cfg.data?.gains ?? [0, -2, -3, -5, -6, -8, -10, -12, -15, -20];
  const groupName = cfg.data?.group?.name || cfg.data?.group?.id || "";
  const toolsMissing = cfg.data?.toolsMissing ?? [];

  // ---- polling
  useInterval(
    () => {
      if (!job) return;
      api<{ job: MusicJob }>(`/music/jobs/${job.id}`)
        .then((r) => setJob(r.job))
        .catch((e: Error) => toast(`Job proses: ${e.message}`, "danger"));
    },
    procRunning ? POLL_MS : null,
  );
  useInterval(
    () => {
      if (!uploadJob) return;
      api<{ job: MusicJob }>(`/music/jobs/${uploadJob.id}`)
        .then((r) => setUploadJob(r.job))
        .catch((e: Error) => toast(`Job upload: ${e.message}`, "danger"));
    },
    upRunning ? POLL_MS : null,
  );

  // ---- when a process job finishes: reload the list and preselect its tracks
  const handledProc = useRef("");
  useEffect(() => {
    if (!job || job.status === "running" || handledProc.current === job.id) return;
    handledProc.current = job.id;
    reloadTracks();
    const ids = job.items.flatMap((i) => i.trackIds ?? []);
    if (ids.length) setSelected((prev) => new Set([...prev, ...ids]));
    if (job.status === "done") {
      const links = job.items.filter((i) => i.status === "done").length;
      const extra = ids.length - links;
      toast(
        `${ids.length} lagu siap${extra > 0 ? ` (${extra} part tambahan dari lagu di atas 7 menit)` : ""}. Pilih lalu upload.`,
        "success",
      );
    } else if (job.status === "canceled") toast("Proses dibatalkan.", "info");
    else toast(`Selesai dengan ${job.failed} link gagal. Lihat pesan di daftar link.`, "danger");
  }, [job, reloadTracks, toast]);

  // ---- when an upload job finishes
  const handledUp = useRef("");
  useEffect(() => {
    if (!uploadJob || uploadJob.status === "running" || handledUp.current === uploadJob.id) return;
    handledUp.current = uploadJob.id;
    reloadTracks();
    const ids = uploadJob.items.filter((i) => i.status === "done" && i.assetId).map((i) => i.assetId as string);
    if (uploadJob.status === "done") toast(`${ids.length} asset dibuat: ${ids.join(", ")}`, "success");
    else if (uploadJob.status === "canceled") toast("Upload dibatalkan.", "info");
    else toast(`Upload selesai, ${uploadJob.failed} gagal.`, "danger");
  }, [uploadJob, reloadTracks, toast]);

  // ---- stop the preview when the page goes away
  useEffect(
    () => () => {
      audioRef.current?.pause();
      if (urlRef.current) URL.revokeObjectURL(urlRef.current);
    },
    [],
  );

  async function startProcess() {
    if (!text.trim()) {
      toast("Isi minimal satu link.", "danger");
      return;
    }
    setBusy(true);
    try {
      const r = await api<{ job: MusicJob }>("/music/process", { method: "POST", body: { text, speed, gainDb: gain } });
      setJob(r.job);
      toast("Mulai mengunduh dan mengubah. Belum ada yang diupload.", "info");
    } catch (e) {
      toast((e as Error).message, "danger");
    } finally {
      setBusy(false);
    }
  }

  async function cancelProcess() {
    if (!job) return;
    try {
      await api(`/music/jobs/${job.id}/cancel`, { method: "POST", confirm: true });
      toast("Membatalkan...", "info");
    } catch (e) {
      toast((e as Error).message, "danger");
    }
  }

  // startUpload uploads the selection, or just one row when a "upload ulang" button calls it
  async function startUpload(only?: string[]) {
    const picked = only ? list.filter((t) => only.includes(t.id) && canUpload(t)) : selectedTracks;
    if (!picked.length) {
      toast("Pilih dulu lagu yang mau diupload.", "danger");
      return;
    }
    const reupload = picked.some((t) => t.moderation === "Rejected");
    const ok = await confirm({
      title:
        picked.length === 1
          ? `${reupload ? "Upload ulang" : "Upload"} “${picked[0].title}”?`
          : `Upload ${picked.length} lagu ke ${groupName || "group"}?`,
      body: (
        <div className="space-y-2.5">
          <p>
            Asset <span className="font-medium text-fg">Audio</span> dibuat atas nama group{" "}
            <span className="font-medium text-fg">{groupName || "community"}</span>, lalu masuk antrean moderasi Roblox.
          </p>
          {reupload ? (
            <p className="text-[12.5px] text-warning">
              Asset yang ditolak tidak bisa dipakai di game. Upload ulang membuat asset <span className="font-medium">baru</span>{" "}
              dari file yang sama, dan asset ID-nya akan diganti dengan yang baru.
            </p>
          ) : (
            <p className="text-[12.5px] text-fg-subtle">
              Ini memakai kuota upload audio akun pemilik API key. Kalau moderasi menolak, asset itu hangus.
            </p>
          )}
          <ul className="max-h-44 space-y-0.5 overflow-y-auto rounded-control bg-canvas px-3 py-2 text-[13px]">
            {picked.map((t) => (
              <li key={t.id} className="truncate">
                {t.title}
                {t.partCount && t.partCount > 1 ? ` · ${t.part}/${t.partCount}` : ""}
                <span className="text-fg-subtle"> · {clock(t.outputSec)}</span>
              </li>
            ))}
          </ul>
        </div>
      ),
      confirmLabel: reupload ? "Upload ulang" : "Upload sekarang",
    });
    if (!ok) return;
    try {
      const r = await api<{ job: MusicJob }>("/music/upload", {
        method: "POST",
        body: { ids: picked.map((t) => t.id) },
        confirm: true,
      });
      setUploadJob(r.job);
      if (!only) setSelected(new Set());
    } catch (e) {
      toast((e as Error).message, "danger");
    }
  }

  async function togglePlay(t: MusicTrack) {
    const a = audioRef.current ?? (audioRef.current = new Audio());
    if (playing === t.id) {
      a.pause();
      setPlaying(null);
      return;
    }
    setLoadingAudio(t.id);
    try {
      const blob = await apiBlob(`/music/preview/${t.id}`);
      if (urlRef.current) URL.revokeObjectURL(urlRef.current);
      urlRef.current = URL.createObjectURL(blob);
      a.src = urlRef.current;
      a.onended = () => setPlaying(null);
      await a.play();
      setPlaying(t.id);
    } catch (e) {
      toast((e as Error).message, "danger");
    } finally {
      setLoadingAudio(null);
    }
  }

  function removeTrack(t: MusicTrack) {
    setDeleting(t);
    setAlsoRoblox(false);
  }

  async function doDelete() {
    const t = deleting;
    if (!t) return;
    try {
      const r = await api<{ deleted: string; archivedAsset?: string }>(
        `/music/tracks/${t.id}${alsoRoblox ? "?roblox=1" : ""}`,
        { method: "DELETE", confirm: true },
      );
      setSelected((prev) => {
        const n = new Set(prev);
        n.delete(t.id);
        return n;
      });
      reloadTracks();
      setDeleting(null);
      toast(
        r.archivedAsset ? `Lagu dihapus, asset ${r.archivedAsset} diarsipkan di Roblox.` : "Lagu dihapus dari daftar.",
        "success",
      );
    } catch (e) {
      toast((e as Error).message, "danger");
    }
  }

  async function refreshModeration(t: MusicTrack) {
    try {
      await api(`/music/tracks/${t.id}/refresh`, { method: "POST", confirm: true });
      reloadTracks();
      toast("Status moderasi diperbarui.", "success");
    } catch (e) {
      toast((e as Error).message, "danger");
    }
  }

  async function copyID(id: string) {
    try {
      await navigator.clipboard.writeText(id);
      toast(`Asset ID ${id} disalin.`, "success");
    } catch {
      toast(`Asset ID: ${id}`, "info");
    }
  }

  // copyFormat copies the Luau entry of the selected rows (a split song comes out whole)
  async function copyFormat() {
    const ids = [...selected];
    if (!ids.length) {
      toast("Pilih dulu baris yang mau di-copy format-nya.", "danger");
      return;
    }
    setCopying(true);
    try {
      const r = await api<MusicLuau>("/music/luau", { query: { ids: ids.join(",") } });
      if (!r.code.trim()) {
        toast("Yang dipilih belum lengkap terupload, jadi belum ada format yang bisa dipakai.", "danger");
        return;
      }
      await navigator.clipboard.writeText(r.code);
      toast(`Format ${r.complete} lagu disalin.`, "success");
    } catch (e) {
      toast((e as Error).message, "danger");
    } finally {
      setCopying(false);
    }
  }

  const limits = cfg.data?.limits;
  const failedLinks = (job?.items ?? []).filter((i) => i.error);

  return (
    <>
      <PageHead
        title="Upload Music"
        sub={
          groupName ? (
            <>
              Asset Audio dibuat atas nama group <span className="font-medium text-fg">{groupName}</span>. Tidak ada yang
              diupload sampai kamu memilih lagunya.
            </>
          ) : (
            "Tempel link, proses, lalu pilih lagu yang mau diupload ke group."
          )
        }
      />

      {cfg.error && <Alert title="Gagal memuat konfigurasi musik">{cfg.error}</Alert>}
      {cfg.data?.groupError && (
        <div className="mb-4">
          <Alert tone="danger" title="Upload belum bisa jalan">
            {cfg.data.groupError}
          </Alert>
        </div>
      )}
      {toolsMissing.length > 0 && (
        <div className="mb-4">
          <Alert tone="warning" title="yt-dlp / ffmpeg tidak ditemukan">
            Tidak ketemu: <span className="font-mono">{toolsMissing.join(", ")}</span>. Pasang dulu atau set{" "}
            <span className="font-mono">YTDLP_PATH</span> / <span className="font-mono">FFMPEG_PATH</span> di{" "}
            <span className="font-mono">.env</span>. Daftar lagu yang sudah ada tetap bisa dipakai.
          </Alert>
        </div>
      )}

      <div className="space-y-4">
        <Card title="1 · Ambil & proses" sub="Tempel link satu per baris, dipisah koma, atau sebagai daftar bernomor. Speed mengubah pitch juga (bukan tempo).">
          <div className="space-y-4">
            <div>
              <label className="label" htmlFor="music-links">
                Link
              </label>
              <textarea
                id="music-links"
                className="input min-h-24 font-mono text-[12.5px] leading-relaxed"
                placeholder={"1. https://youtu.be/aaaaaaaaaaa\n2. https://youtu.be/bbbbbbbbbbb\n\natau: https://youtu.be/ccccccccccc, https://youtu.be/ddddddddddd"}
                value={text}
                onChange={(e) => setText(e.target.value)}
                disabled={!!procRunning}
                spellCheck={false}
              />
              <p className="mt-1.5 flex flex-wrap items-center gap-x-2 text-xs text-fg-subtle">
                <span className={detectedLinks ? "font-medium text-fg" : ""}>
                  {detectedLinks ? `${detectedLinks} link terdeteksi` : "Belum ada link"}
                </span>
                <span aria-hidden>·</span>
                <span>Maksimal {limits?.maxLinks ?? 50} sekali proses, duplikat digabung.</span>
              </p>
              <p className="mt-1 text-xs text-fg-subtle">
                Nomor daftar (<span className="font-mono">1.</span> <span className="font-mono">2)</span>{" "}
                <span className="font-mono">#3</span> <span className="font-mono">-</span>) dan{" "}
                <span className="font-mono">?si=…</span> di belakang link dibuang otomatis.
              </p>
            </div>

            <div className="flex flex-wrap items-end gap-3">
              <div>
                <label className="label" htmlFor="music-speed">
                  Speed
                </label>
                <select
                  id="music-speed"
                  className="input w-28"
                  value={speed}
                  onChange={(e) => setSpeed(Number(e.target.value))}
                  disabled={!!procRunning}
                >
                  {speeds.map((s) => (
                    <option key={s} value={s}>
                      x{s}
                    </option>
                  ))}
                </select>
              </div>
              <div>
                <label className="label" htmlFor="music-gain">
                  Volume
                </label>
                <select
                  id="music-gain"
                  className="input w-28"
                  value={gain}
                  onChange={(e) => setGain(Number(e.target.value))}
                  disabled={!!procRunning}
                >
                  {gains.map((g) => (
                    <option key={g} value={g}>
                      {g} dB
                    </option>
                  ))}
                </select>
              </div>
              <button className="btn btn-primary" onClick={startProcess} disabled={!!procRunning || busy}>
                {busy ? <Spinner /> : <Download className="size-4" {...ICON} />}
                Proses
              </button>
              {procRunning && (
                <button className="btn btn-ghost" onClick={cancelProcess}>
                  Batalkan
                </button>
              )}
            </div>

            {procRunning && job && (
              <div className="space-y-1.5">
                <div className="flex items-center justify-between gap-3 text-[12.5px] text-fg-subtle">
                  <span className="flex min-w-0 items-center gap-2">
                    <Spinner className="size-3.5" />
                    <span className="min-w-0 truncate">
                      {job.stage ? <span className="text-fg">{job.stage}</span> : null}
                      {job.stage && job.current ? " · " : null}
                      {job.current}
                    </span>
                  </span>
                  <span className="shrink-0 tabular-nums">
                    {job.done}/{job.total} · {elapsed(job.startedAt)} dtk
                  </span>
                </div>
                <div className="h-1.5 overflow-hidden rounded-full bg-surface-2">
                  <div
                    className="h-full rounded-full bg-accent transition-[width] duration-300"
                    style={{ width: `${job.total ? Math.round((job.done / job.total) * 100) : 0}%` }}
                  />
                </div>
                <ul className="max-h-40 space-y-0.5 overflow-y-auto rounded-control bg-canvas px-2.5 py-2 text-[12px]">
                  {job.items.map((it) => (
                    <li key={it.index} className="flex items-center gap-2">
                      <span className="shrink-0 tabular-nums text-fg-subtle">#{it.index}</span>
                      <span className="min-w-0 flex-1 truncate font-mono text-fg-subtle">{it.link}</span>
                      <span
                        className={`shrink-0 ${
                          it.status === "failed"
                            ? "text-danger"
                            : it.status === "done"
                              ? "text-success"
                              : it.status === "running"
                                ? "text-fg"
                                : "text-fg-subtle"
                        }`}
                      >
                        {it.status === "running"
                          ? it.stage || "jalan"
                          : it.status === "done"
                            ? "selesai"
                            : it.status === "failed"
                              ? "gagal"
                              : "antre"}
                      </span>
                    </li>
                  ))}
                </ul>
              </div>
            )}

            {!procRunning && job?.status === "failed" && failedLinks.length > 0 && (
              <Alert tone="danger" title={`${failedLinks.length} link gagal`}>
                <ul className="mt-1 space-y-1">
                  {failedLinks.map((f) => (
                    <li key={f.index} className="break-words">
                      <span className="font-mono text-[12px] text-fg-subtle">#{f.index}</span> {f.link} — {f.error}
                    </li>
                  ))}
                </ul>
              </Alert>
            )}
          </div>
        </Card>

        <Card
          title="2 · Pilih & upload"
          sub={
            upRunning && uploadJob ? (
              <>
                mengupload {uploadJob.done}/{uploadJob.total} · {uploadJob.stage || "…"}
                {uploadJob.current ? ` · ${uploadJob.current}` : ""} · {elapsed(uploadJob.startedAt)} dtk
              </>
            ) : uploadJob && (upCount.done > 0 || upCount.failed > 0) ? (
              <>
                Selesai: <span className="text-success">{upCount.done} berhasil</span>
                {upCount.failed > 0 ? (
                  <>
                    {" · "}
                    <span className="text-danger">{upCount.failed} gagal</span>
                  </>
                ) : null}
                {upCount.pending > 0 ? ` · ${upCount.pending} belum terkirim` : ""}
              </>
            ) : groupName ? (
              `Target: ${groupName}`
            ) : (
              "Pilih lagu yang mau dijadikan asset Audio Roblox."
            )
          }
          actions={
            <>
              <span className="text-[12.5px] whitespace-nowrap text-fg-subtle">{selected.size} dipilih</span>
              <button
                className="btn btn-ghost btn-sm"
                onClick={() => setSelected(new Set(list.filter(selectable).map((t) => t.id)))}
                disabled={!list.some(selectable) || !!upRunning}
              >
                Pilih semua
              </button>
              <button className="btn btn-ghost btn-sm" onClick={() => setSelected(new Set())} disabled={!selected.size}>
                Kosongkan
              </button>
              {selected.size > 0 && (
                <button className="btn btn-ghost btn-sm" onClick={copyFormat} disabled={!!copying}>
                  {copying ? <Spinner /> : <Code className="size-4" {...ICON} />}
                  Copy Format
                </button>
              )}
              <button className="btn btn-primary btn-sm" onClick={() => startUpload()} disabled={!selectedTracks.length || !!upRunning}>
                {upRunning ? <Spinner /> : <Upload className="size-4" {...ICON} />}
                Upload{selectedTracks.length ? ` (${selectedTracks.length})` : ""}
              </button>
            </>
          }
        >
          {upRunning && uploadJob && (
            <div className="mb-3 h-1.5 overflow-hidden rounded-full bg-surface-2">
              <div
                className="h-full rounded-full bg-accent transition-[width] duration-300"
                style={{ width: `${uploadJob.total ? Math.round((uploadJob.done / uploadJob.total) * 100) : 0}%` }}
              />
            </div>
          )}
          {tracks.loading ? (
            <Loading text="Memuat daftar lagu" />
          ) : tracks.error ? (
            <Alert title="Gagal memuat daftar lagu">{tracks.error}</Alert>
          ) : !list.length ? (
            <Empty
              icon={Music4}
              title="Belum ada lagu"
              text="Tempel link di langkah 1, pilih speed dan volume, lalu tekan Proses. Hasilnya muncul di sini sebelum ada yang diupload."
            />
          ) : (
            <Table
              minWidth="min-w-[820px]"
              head={
                <>
                  <th className="th w-0" />
                  <th className="th">Judul</th>
                  <th className="th">Durasi</th>
                  <th className="th">Ukuran</th>
                  <th className="th">Proses</th>
                  <th className="th">Status</th>
                  <th className="th w-0" />
                </>
              }
            >
              {list.map((t) => {
                const up = uploadByTrack.get(t.id);
                const active = up?.status === "running";
                const rowTone = active
                  ? "bg-surface-2"
                  : up?.status === "failed"
                    ? "bg-danger-soft"
                    : "hover:bg-hover";
                return (
                <tr key={t.id} className={`border-b border-line last:border-0 ${rowTone}`}>
                  <td className="td w-0 align-top">
                    <input
                      type="checkbox"
                      className="mt-0.5 size-4 accent-accent"
                      checked={selected.has(t.id)}
                      disabled={!selectable(t) || !!upRunning}
                      onChange={(e) => {
                        const on = e.target.checked;
                        setSelected((prev) => {
                          const n = new Set(prev);
                          if (on) n.add(t.id);
                          else n.delete(t.id);
                          return n;
                        });
                      }}
                      aria-label={`Pilih ${t.title}`}
                    />
                  </td>
                  <td className="td max-w-[300px]">
                    <div className="flex min-w-0 items-center gap-1.5">
                      {t.partCount && t.partCount > 1 ? (
                        <span className="shrink-0 rounded bg-surface-2 px-1.5 py-0.5 text-[11px] font-medium tabular-nums whitespace-nowrap text-fg-muted">
                          Part {t.part}/{t.partCount}
                        </span>
                      ) : null}
                      <p className="min-w-0 truncate text-fg" title={t.title}>
                        {t.title}
                      </p>
                    </div>
                    <p className="truncate text-xs text-fg-subtle" title={t.link || dateTime(t.createdAt)}>
                      {t.link || dateTime(t.createdAt)}
                    </p>
                    {up?.error ? (
                      <p className="mt-0.5 break-words text-xs text-danger">{up.error}</p>
                    ) : !up && t.error ? (
                      <p className="mt-0.5 break-words text-xs text-danger">{t.error}</p>
                    ) : null}
                  </td>
                  <td className="td whitespace-nowrap tabular-nums">
                    {clock(t.outputSec)}
                    <span className="text-fg-subtle"> / {clock(t.inputSec)}</span>
                  </td>
                  <td className="td whitespace-nowrap tabular-nums text-fg-muted">{bytes(t.bytes)}</td>
                  <td className="td whitespace-nowrap">
                    <span className="inline-flex gap-1">
                      <Pill>x{t.speed}</Pill>
                      <Pill>{t.gainDb} dB</Pill>
                    </span>
                  </td>
                  <td className="td">
                    <div className="flex flex-col items-start gap-1">
                      {up && !t.assetId ? uploadPill(up) : statusPill(t)}
                      {t.assetId ? (
                        <button className="inline-flex items-center gap-1 font-mono text-[12px] text-fg-subtle hover:text-fg" onClick={() => copyID(t.assetId as string)} title="Salin asset ID">
                          <Copy className="size-3" {...ICON} />
                          {t.assetId}
                        </button>
                      ) : null}
                    </div>
                  </td>
                  <td className="td text-right whitespace-nowrap">
                    <span className="inline-flex gap-1">
                      <button className="icon-btn" onClick={() => togglePlay(t)} title={playing === t.id ? "Berhenti" : "Dengarkan"}>
                        {loadingAudio === t.id ? (
                          <Spinner />
                        ) : playing === t.id ? (
                          <Square className="size-4" {...ICON} />
                        ) : (
                          <Play className="size-4" {...ICON} />
                        )}
                      </button>
                      {t.assetId ? (
                        <button className="icon-btn" onClick={() => refreshModeration(t)} title="Perbarui status moderasi">
                          <RefreshCw className="size-4" {...ICON} />
                        </button>
                      ) : null}
                      {canUpload(t) && t.assetId ? (
                        <button
                          className="icon-btn"
                          onClick={() => startUpload([t.id])}
                          title="Upload ulang (asset ditolak)"
                          disabled={!!upRunning}
                        >
                          <RotateCcw className="size-4" {...ICON} />
                        </button>
                      ) : null}
                      <button className="icon-btn" onClick={() => removeTrack(t)} title="Hapus dari daftar" disabled={!!upRunning}>
                        <Trash2 className="size-4" {...ICON} />
                      </button>
                    </span>
                  </td>
                </tr>
                );
              })}
            </Table>
          )}
        </Card>

        <div className="grid grid-cols-2 gap-4 max-lg:grid-cols-1">
          <Card title="Batas Roblox" sub="Dicek otomatis sebelum upload">
            <ul className="space-y-1.5 text-[13px] text-fg-muted">
              <li>Durasi maksimal <span className="text-fg">{limits?.maxSeconds ?? 420} detik</span> (7 menit)</li>
              <li>Ukuran file maksimal <span className="text-fg">20 MB</span></li>
              <li>Output MP3 <span className="text-fg">44.1 kHz stereo 192 kbps</span></li>
              <li>
                Hasil lebih dari itu <span className="text-fg">otomatis dipotong</span> jadi Part 1, Part 2, … tiap{" "}
                {limits?.splitSeconds ?? 294} detik — masing-masing baris sendiri, bisa dipilih terpisah
              </li>
            </ul>
          </Card>
          <Card title="File lokal" sub="Unduhan dan hasil konversi">
            <p className="font-mono text-[12.5px] break-all text-fg-muted">{cfg.data?.dir || "-"}</p>
            <p className="mt-2 text-[12.5px] text-fg-subtle">
              <span className="font-mono">raw/</span> = hasil yt-dlp, <span className="font-mono">processed/</span> = MP3
              yang siap diupload. Menghapus lagu di sini ikut menghapus filenya.
            </p>
            <p className="mt-2 text-[12.5px] text-fg-subtle">
              Upload memakai akun pemilik API key, jadi asset jadi milik group — bukan akun lain.
            </p>
          </Card>
        </div>
      </div>

      <Modal
        open={!!deleting}
        onClose={() => setDeleting(null)}
        title="Hapus lagu dari daftar?"
        footer={
          <>
            <button className="btn btn-ghost" onClick={() => setDeleting(null)}>
              Batal
            </button>
            <button className="btn btn-danger" onClick={doDelete}>
              Hapus
            </button>
          </>
        }
      >
        {deleting && (
          <div className="space-y-3">
            <p className="break-words text-fg-muted">“{deleting.title}” beserta file lokalnya akan dihapus dari daftar ini.</p>
            {deleting.assetId ? (
              <label className="flex cursor-pointer items-start gap-2.5 rounded-control bg-canvas p-3">
                <input
                  type="checkbox"
                  className="mt-0.5 size-4 accent-accent"
                  checked={alsoRoblox}
                  onChange={(e) => setAlsoRoblox(e.target.checked)}
                />
                <span className="min-w-0">
                  <span className="block text-[13px] text-fg">Arsipkan juga asset-nya di Roblox</span>
                  <span className="block text-[12px] text-fg-subtle">
                    Asset <span className="font-mono">{deleting.assetId}</span> disembunyikan dari Roblox dan berhenti bekerja di
                    game. Masih bisa dipulihkan lewat API.
                  </span>
                </span>
              </label>
            ) : (
              <p className="text-[12.5px] text-fg-subtle">Lagu ini belum punya asset di Roblox, jadi tidak ada yang perlu diarsipkan.</p>
            )}
          </div>
        )}
      </Modal>
    </>
  );
}
