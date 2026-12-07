import { useEffect, useMemo, useState } from "react";
import { Copy, Image as ImageIcon, RefreshCw, RotateCcw, Trash2, Upload, X } from "lucide-react";
import { api, apiBlob, apiUpload, type ImageAsset, type ImageConfig, type ImageJob } from "../lib/api";
import { useApp } from "../lib/app";
import { useAsync, useInterval } from "../lib/hooks";
import { bytes, dateTime } from "../lib/format";
import { Alert, Card, Empty, ICON, Loading, PageHead, Pill, Spinner, Table } from "../components/ui";

const POLL_MS = 1200;

// a picture can be uploaded while it has no asset yet; a rejected one can be replaced
function canUpload(a: ImageAsset): boolean {
  if (a.assetId) return a.moderation === "Rejected";
  return a.status === "pending" || a.status === "failed";
}

function statusPill(a: ImageAsset) {
  if (a.status === "uploaded") {
    const tone = a.moderation === "Approved" ? "success" : a.moderation === "Rejected" ? "danger" : "info";
    return <Pill tone={tone}>{a.moderation || "Reviewing"}</Pill>;
  }
  if (a.status === "uploading") return <Pill tone="info">Mengupload</Pill>;
  if (a.status === "failed") return <Pill tone="danger">Gagal</Pill>;
  return <Pill>Siap</Pill>;
}

function uploadPill(it: ImageJob["items"][number]) {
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

// thumbnails are fetched once with the dashboard token and kept for the session
const thumbCache = new Map<string, string>();

function Thumb({ id, alt }: { id: string; alt: string }) {
  const [url, setUrl] = useState<string | null>(() => thumbCache.get(id) ?? null);
  const [failed, setFailed] = useState(false);
  useEffect(() => {
    if (url || failed) return;
    let alive = true;
    apiBlob(`/images/preview/${id}`)
      .then((b) => {
        if (!alive) return;
        const u = URL.createObjectURL(b);
        thumbCache.set(id, u);
        setUrl(u);
      })
      .catch(() => alive && setFailed(true));
    return () => {
      alive = false;
    };
  }, [id, url, failed]);
  if (failed) return <span className="grid size-10 shrink-0 place-items-center rounded bg-surface-2 text-fg-subtle"><ImageIcon className="size-4" {...ICON} /></span>;
  if (!url) return <span className="size-10 shrink-0 animate-pulse rounded bg-surface-2" />;
  return <img src={url} alt={alt} className="size-10 shrink-0 rounded bg-surface-2 object-cover" />;
}

export function Images() {
  const { toast, confirm } = useApp();
  const cfg = useAsync((signal) => api<ImageConfig>("/images/config", { signal }), []);
  const list = useAsync(
    (signal) => api<{ assets: ImageAsset[] }>("/images", { signal }).then((r) => r.assets ?? []),
    [],
  );
  const reload = list.reload;

  const [files, setFiles] = useState<File[]>([]);
  const [assetType, setAssetType] = useState<"Image" | "Decal">("Image");
  const [job, setJob] = useState<ImageJob | null>(null);
  const [busy, setBusy] = useState(false);

  const running = job?.status === "running";
  const assets = list.data ?? [];
  const groupName = cfg.data?.group?.name || cfg.data?.group?.id || "";
  const totalBytes = useMemo(() => files.reduce((n, f) => n + f.size, 0), [files]);

  useInterval(
    () => {
      if (!job) return;
      api<{ job: ImageJob }>(`/images/jobs/${job.id}`)
        .then((r) => setJob(r.job))
        .catch((e: Error) => toast(`Job upload: ${e.message}`, "danger"));
    },
    running ? POLL_MS : null,
  );

  // reload the list once the job settles
  const [handled, setHandled] = useState("");
  useEffect(() => {
    if (!job || job.status === "running" || handled === job.id) return;
    setHandled(job.id);
    reload();
    if (job.status === "done") toast(`${job.done} gambar terupload.`, "success");
    else if (job.status === "canceled") toast("Upload dibatalkan.", "info");
    else toast(`Selesai, ${job.failed} gambar gagal.`, "danger");
  }, [job, handled, reload, toast]);

  function addFiles(picked: FileList | null) {
    if (!picked) return;
    const next = [...files];
    for (const f of Array.from(picked)) {
      if (!next.some((x) => x.name === f.name && x.size === f.size)) next.push(f);
    }
    setFiles(next.slice(0, 20));
  }

  async function startUpload() {
    if (!files.length) {
      toast("Pilih dulu file gambarnya.", "danger");
      return;
    }
    setBusy(true);
    try {
      const form = new FormData();
      form.append("assetType", assetType);
      for (const f of files) form.append("files", f);
      const r = await apiUpload<{ job: ImageJob; accepted: number; skipped?: string[] }>("/images/upload", form);
      setJob(r.job);
      setFiles([]);
      if (r.skipped?.length) toast(`${r.accepted} diterima, ${r.skipped.length} dilewati: ${r.skipped[0]}`, "info");
      else toast(`${r.accepted} gambar dikirim ke Roblox.`, "info");
    } catch (e) {
      toast((e as Error).message, "danger");
    } finally {
      setBusy(false);
    }
  }

  async function reupload(a: ImageAsset) {
    const ok = await confirm({
      title: `Upload ulang “${a.name}”?`,
      body: (
        <p className="text-[12.5px] text-fg-muted">
          Asset yang ditolak tidak bisa dipakai di game. Upload ulang membuat asset <span className="font-medium text-fg">baru</span>{" "}
          dari file yang sama, dan asset ID-nya diganti.
        </p>
      ),
      confirmLabel: "Upload ulang",
    });
    if (!ok) return;
    try {
      const r = await api<{ job: ImageJob }>(`/images/${a.id}/reupload`, { method: "POST", confirm: true });
      setJob(r.job);
    } catch (e) {
      toast((e as Error).message, "danger");
    }
  }

  async function refreshModeration(a: ImageAsset) {
    try {
      await api(`/images/${a.id}/refresh`, { method: "POST", confirm: true });
      reload();
      toast("Status moderasi diperbarui.", "success");
    } catch (e) {
      toast((e as Error).message, "danger");
    }
  }

  async function remove(a: ImageAsset) {
    const ok = await confirm({
      title: "Hapus gambar dari daftar?",
      body: (
        <p className="text-[12.5px] text-fg-muted">
          File lokal “{a.name}” ikut dihapus.{" "}
          {a.assetId ? `Asset ${a.assetId} tetap ada di Roblox.` : "Belum ada asset di Roblox."}
        </p>
      ),
      confirmLabel: "Hapus",
      danger: true,
    });
    if (!ok) return;
    try {
      await api(`/images/${a.id}`, { method: "DELETE", confirm: true });
      reload();
      toast("Gambar dihapus dari daftar.", "success");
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

  return (
    <>
      <PageHead
        title="Upload Gambar"
        sub={
          groupName ? (
            <>
              Image / Decal dibuat atas nama group <span className="font-medium text-fg">{groupName}</span>, lalu masuk antrean
              moderasi Roblox.
            </>
          ) : (
            "Upload gambar sebagai asset Image atau Decal milik group."
          )
        }
      />

      {cfg.error && <Alert title="Gagal memuat konfigurasi">{cfg.error}</Alert>}
      {cfg.data?.groupError && (
        <div className="mb-4">
          <Alert tone="danger" title="Upload belum bisa jalan">
            {cfg.data.groupError}
          </Alert>
        </div>
      )}

      <div className="space-y-4">
        <Card
          title="1 · Pilih & upload"
          sub={
            running && job
              ? `${job.stage || "mengupload"} ${job.done}/${job.total}${job.current ? ` · ${job.current}` : ""}`
              : `Maksimal 20 file sekali upload · ${(cfg.data?.maxBytes ?? 20971520) / 1048576} MB per file · maksimal ${
                  cfg.data?.maxPixels ?? 8000
                }×${cfg.data?.maxPixels ?? 8000} px`
          }
          actions={
            <>
              <button className="btn btn-primary btn-sm" onClick={startUpload} disabled={!files.length || !!running || busy}>
                {busy || running ? <Spinner /> : <Upload className="size-4" {...ICON} />}
                Upload{files.length ? ` (${files.length})` : ""}
              </button>
            </>
          }
        >
          <div className="space-y-4">
            <div className="flex flex-wrap items-end gap-3">
              <div className="min-w-[220px] flex-1">
                <label className="label" htmlFor="img-files">
                  File gambar
                </label>
                <input
                  id="img-files"
                  type="file"
                  multiple
                  accept=".png,.jpg,.jpeg,.bmp,.tga"
                  className="input"
                  disabled={!!running}
                  onChange={(e) => {
                    addFiles(e.target.files);
                    e.target.value = "";
                  }}
                />
              </div>
              <div>
                <label className="label" htmlFor="img-type">
                  Jenis
                </label>
                <select
                  id="img-type"
                  className="input w-36"
                  value={assetType}
                  onChange={(e) => setAssetType(e.target.value as "Image" | "Decal")}
                  disabled={!!running}
                >
                  {(cfg.data?.assetTypes ?? ["Image", "Decal"]).map((t) => (
                    <option key={t} value={t}>
                      {t}
                    </option>
                  ))}
                </select>
              </div>
            </div>

            <p className="text-xs text-fg-subtle">
              <span className="font-medium text-fg">Image</span> dipakai untuk <span className="font-mono">ImageLabel.Image</span>{" "}
              atau Content; <span className="font-medium text-fg">Decal</span> untuk properti tekstur seperti{" "}
              <span className="font-mono">Decal.Texture</span>. Default Image.
            </p>

            {files.length > 0 && (
              <ul className="divide-y divide-line rounded-control border border-line">
                {files.map((f) => (
                  <li key={`${f.name}-${f.size}`} className="flex items-center gap-2 px-3 py-2 text-[13px]">
                    <ImageIcon className="size-4 shrink-0 text-fg-subtle" {...ICON} />
                    <span className="min-w-0 flex-1 truncate">{f.name}</span>
                    <span className="shrink-0 tabular-nums text-fg-subtle">{bytes(f.size)}</span>
                    <button
                      className="icon-btn"
                      onClick={() => setFiles((prev) => prev.filter((x) => !(x.name === f.name && x.size === f.size)))}
                      disabled={!!running}
                      aria-label={`Buang ${f.name}`}
                    >
                      <X className="size-4" {...ICON} />
                    </button>
                  </li>
                ))}
              </ul>
            )}
            {files.length > 0 && <p className="text-xs text-fg-subtle">Total {bytes(totalBytes)}</p>}

            {running && job && (
              <div className="space-y-1.5">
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
                      <span className="min-w-0 flex-1 truncate text-fg-subtle">{it.name}</span>
                      <span className="shrink-0">{uploadPill(it)}</span>
                    </li>
                  ))}
                </ul>
              </div>
            )}

            {!running && job?.status === "failed" && (
              <Alert tone="danger" title={`${job.failed} gambar gagal`}>
                <ul className="mt-1 space-y-1">
                  {job.items
                    .filter((i) => i.error)
                    .map((i) => (
                      <li key={i.index} className="break-words">
                        {i.name} — {i.error}
                      </li>
                    ))}
                </ul>
              </Alert>
            )}
          </div>
        </Card>

        <Card
          title="2 · Sudah diupload"
          sub={assets.length ? `${assets.length} gambar` : "Belum ada gambar"}
        >
          {list.loading ? (
            <Loading text="Memuat daftar gambar" />
          ) : list.error ? (
            <Alert title="Gagal memuat daftar gambar">{list.error}</Alert>
          ) : !assets.length ? (
            <Empty
              icon={ImageIcon}
              title="Belum ada gambar"
              text="Pilih file PNG/JPG di langkah 1 lalu tekan Upload. Hasilnya muncul di sini beserta asset ID-nya."
            />
          ) : (
            <Table
              minWidth="min-w-[760px]"
              head={
                <>
                  <th className="th w-0" />
                  <th className="th">Nama</th>
                  <th className="th">Jenis</th>
                  <th className="th">Ukuran</th>
                  <th className="th">Status</th>
                  <th className="th w-0" />
                </>
              }
            >
              {assets.map((a) => (
                <tr key={a.id} className={`border-b border-line last:border-0 ${a.moderation === "Rejected" ? "bg-danger-soft" : "hover:bg-hover"}`}>
                  <td className="td w-0">
                    <Thumb id={a.id} alt={a.name} />
                  </td>
                  <td className="td max-w-[280px]">
                    <p className="truncate text-fg" title={a.name}>
                      {a.name}
                    </p>
                    <p className="truncate text-xs text-fg-subtle">
                      {a.width && a.height ? `${a.width}×${a.height} · ` : ""}
                      {dateTime(a.createdAt)}
                    </p>
                    {a.error ? <p className="mt-0.5 break-words text-xs text-danger">{a.error}</p> : null}
                  </td>
                  <td className="td whitespace-nowrap">
                    <Pill>{a.assetType}</Pill>
                  </td>
                  <td className="td whitespace-nowrap tabular-nums text-fg-muted">{bytes(a.bytes)}</td>
                  <td className="td">
                    <div className="flex flex-col items-start gap-1">
                      {statusPill(a)}
                      {a.assetId ? (
                        <button
                          className="inline-flex items-center gap-1 font-mono text-[12px] text-fg-subtle hover:text-fg"
                          onClick={() => copyID(a.assetId as string)}
                          title="Salin asset ID"
                        >
                          <Copy className="size-3" {...ICON} />
                          {a.assetId}
                        </button>
                      ) : null}
                    </div>
                  </td>
                  <td className="td text-right whitespace-nowrap">
                    <span className="inline-flex gap-1">
                      {a.assetId ? (
                        <button className="icon-btn" onClick={() => refreshModeration(a)} title="Perbarui status moderasi">
                          <RefreshCw className="size-4" {...ICON} />
                        </button>
                      ) : null}
                      {canUpload(a) && a.assetId ? (
                        <button className="icon-btn" onClick={() => reupload(a)} title="Upload ulang (asset ditolak)" disabled={!!running}>
                          <RotateCcw className="size-4" {...ICON} />
                        </button>
                      ) : null}
                      <button className="icon-btn" onClick={() => remove(a)} title="Hapus dari daftar" disabled={!!running}>
                        <Trash2 className="size-4" {...ICON} />
                      </button>
                    </span>
                  </td>
                </tr>
              ))}
            </Table>
          )}
        </Card>
      </div>
    </>
  );
}
