import { useEffect, useState } from "react";
import { Copy, Eye, History, Pencil, RotateCcw, Save, Trash2 } from "lucide-react";
import { api, type Entry, type Revision } from "../lib/api";
import { useApp } from "../lib/app";
import { useAsync } from "../lib/hooks";
import { dateTime, pretty } from "../lib/format";
import { Alert, ICON, Loading, Modal, Pill, Segmented } from "./ui";

export type EntryTarget = { universe: string; store: string; scope: string; key: string };

export function EntryModal({ target, onClose, onChanged }: { target: EntryTarget | null; onClose: () => void; onChanged?: () => void }) {
  return (
    <Modal open={!!target} onClose={onClose} wide title={target?.key ?? ""} sub={target ? `${target.store} · scope ${target.scope}` : ""}>
      {target && <EntryBody key={`${target.store}|${target.scope}|${target.key}`} t={target} onClose={onClose} onChanged={onChanged} />}
    </Modal>
  );
}

function EntryBody({ t, onClose, onChanged }: { t: EntryTarget; onClose: () => void; onChanged?: () => void }) {
  const { toast, confirm } = useApp();
  const base = `/universes/${t.universe}/datastores/${encodeURIComponent(t.store)}`;
  const [tab, setTab] = useState<"value" | "revisions">("value");
  const [revision, setRevision] = useState<string>("");
  const { data: entry, error, loading, reload } = useAsync(
    (signal) => api<Entry>(base + "/entry", { query: { key: t.key, scope: t.scope, revision }, signal }),
    [base, t.key, t.scope, revision],
  );
  const [editing, setEditing] = useState(false);
  const [draft, setDraft] = useState("");
  const [busy, setBusy] = useState(false);
  const parseErr = editing ? jsonError(draft) : null;
  const atInKey = t.key.includes("@");

  useEffect(() => {
    if (entry && !editing) setDraft(pretty(entry.value));
  }, [entry, editing]);

  const save = async () => {
    if (parseErr || !entry) return;
    const ok = await confirm({
      title: "Simpan perubahan ke data live?",
      body: <p>Nilai <span className="font-medium text-fg">{t.key}</span> di {t.store} akan diganti. Nilai lama tetap tercatat di log aktivitas dan riwayat revisi.</p>,
      confirmLabel: "Simpan perubahan",
    });
    if (!ok) return;
    setBusy(true);
    try {
      await api(base + "/entry", {
        method: "PUT",
        query: { key: t.key, scope: t.scope },
        body: { value: JSON.parse(draft), users: entry.users, attributes: entry.attributes, etag: entry.etag },
        confirm: true,
      });
      toast("Perubahan tersimpan.");
      setEditing(false);
      reload();
      onChanged?.();
    } catch (e) {
      toast((e as Error).message, "danger");
    } finally {
      setBusy(false);
    }
  };

  const remove = async () => {
    const ok = await confirm({
      title: "Hapus entry ini?",
      body: <p>Entry <span className="font-medium text-fg">{t.key}</span> dihapus dari {t.store}. Nilainya masih bisa dipulihkan dari riwayat revisi selama 30 hari atau dari backup.</p>,
      confirmLabel: "Hapus entry",
      danger: true,
      typeToConfirm: t.key,
    });
    if (!ok) return;
    setBusy(true);
    try {
      await api(base + "/entry", { method: "DELETE", query: { key: t.key, scope: t.scope }, confirm: true });
      toast("Entry dihapus.");
      onChanged?.();
      onClose();
    } catch (e) {
      toast((e as Error).message, "danger");
    } finally {
      setBusy(false);
    }
  };

  const restoreRevision = async () => {
    if (!entry || !revision) return;
    const ok = await confirm({
      title: "Pulihkan revisi ini?",
      body: <p>Nilai dari revisi {dateTime(entry.revisionCreateTime)} akan ditulis ulang sebagai nilai terbaru.</p>,
      confirmLabel: "Pulihkan revisi",
    });
    if (!ok) return;
    setBusy(true);
    try {
      await api(base + "/entry", {
        method: "PUT",
        query: { key: t.key, scope: t.scope },
        body: { value: entry.value, users: entry.users, attributes: entry.attributes },
        confirm: true,
      });
      toast("Revisi dipulihkan.");
      setRevision("");
      onChanged?.();
    } catch (e) {
      toast((e as Error).message, "danger");
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <Segmented
          value={tab}
          onChange={(v) => {
            setTab(v);
            setEditing(false);
          }}
          options={[
            { value: "value", label: "Nilai" },
            { value: "revisions", label: "Riwayat revisi" },
          ]}
        />
        {tab === "value" && entry && (
          <div className="flex flex-wrap gap-2">
            {revision ? (
              <>
                <Pill tone="warning" icon={History}>Revisi lama</Pill>
                <button className="btn btn-ghost btn-sm" onClick={() => setRevision("")}>Lihat terbaru</button>
                <button className="btn btn-primary btn-sm" disabled={busy || atInKey} onClick={restoreRevision}>
                  <RotateCcw className="size-4" {...ICON} />Pulihkan revisi
                </button>
              </>
            ) : editing ? (
              <>
                <button className="btn btn-ghost btn-sm" onClick={() => setEditing(false)}>Batal</button>
                <button className="btn btn-primary btn-sm" disabled={busy || !!parseErr} onClick={save}>
                  <Save className="size-4" {...ICON} />Simpan
                </button>
              </>
            ) : (
              <>
                <button
                  className="btn btn-ghost btn-sm"
                  onClick={() => {
                    navigator.clipboard?.writeText(pretty(entry.value));
                    toast("Nilai disalin.", "info");
                  }}
                >
                  <Copy className="size-4" {...ICON} />Salin
                </button>
                <button className="btn btn-ghost btn-sm" disabled={atInKey} onClick={() => setEditing(true)}>
                  <Pencil className="size-4" {...ICON} />Edit
                </button>
                <button className="btn btn-danger btn-sm" disabled={busy || atInKey} onClick={remove}>
                  <Trash2 className="size-4" {...ICON} />Hapus
                </button>
              </>
            )}
          </div>
        )}
      </div>

      {atInKey && <Alert tone="info" title="Hanya bisa dibaca">Key yang mengandung karakter @ tidak bisa diubah lewat Open Cloud.</Alert>}

      {tab === "value" ? (
        loading ? (
          <Loading />
        ) : error ? (
          <Alert title="Gagal memuat entry">{error}</Alert>
        ) : entry ? (
          <>
            <div className="grid grid-cols-2 gap-3 text-[12.5px] max-sm:grid-cols-1">
              <Meta label="Terakhir diubah" value={dateTime(entry.revisionCreateTime)} />
              <Meta label="Dibuat" value={dateTime(entry.createTime)} />
              <Meta label="User ID terkait" value={entry.users?.length ? entry.users.join(", ") : "-"} />
              <Meta label="Ukuran" value={`${new Blob([JSON.stringify(entry.value ?? null)]).size.toLocaleString("id-ID")} byte`} />
            </div>
            {editing ? (
              <div>
                <textarea className="textarea h-[46vh]" value={draft} onChange={(e) => setDraft(e.target.value)} spellCheck={false} />
                {parseErr ? <p className="mt-1.5 text-xs text-danger">JSON tidak valid: {parseErr}</p> : <p className="mt-1.5 text-xs text-fg-subtle">JSON valid.</p>}
              </div>
            ) : (
              <pre className="max-h-[46vh] overflow-auto rounded-control border border-line bg-canvas p-3 font-mono text-[12.5px] leading-relaxed text-fg-muted">
                {pretty(entry.value)}
              </pre>
            )}
          </>
        ) : null
      ) : (
        <Revisions base={base} t={t} onPick={(r) => { setRevision(r); setTab("value"); }} />
      )}
    </div>
  );
}

function Meta({ label, value }: { label: string; value: string }) {
  return (
    <div className="rounded-control bg-canvas px-3 py-2">
      <p className="text-fg-subtle">{label}</p>
      <p className="truncate text-fg">{value}</p>
    </div>
  );
}

function Revisions({ base, t, onPick }: { base: string; t: EntryTarget; onPick: (rev: string) => void }) {
  const { data, error, loading } = useAsync(
    (signal) => api<{ dataStoreEntries?: Revision[] }>(base + "/revisions", { query: { key: t.key, scope: t.scope, pageSize: 30 }, signal }),
    [base, t.key, t.scope],
  );
  if (loading) return <Loading />;
  if (error) return <Alert title="Gagal memuat revisi">{error}</Alert>;
  const revs = data?.dataStoreEntries ?? [];
  if (!revs.length) return <p className="py-6 text-center text-fg-subtle">Tidak ada revisi.</p>;
  return (
    <ul className="divide-y divide-line rounded-control border border-line">
      {revs.map((r, i) => (
        <li key={r.revisionId ?? i} className="flex items-center gap-3 px-3.5 py-2.5">
          <div className="min-w-0 flex-1">
            <p className="text-fg">{dateTime(r.revisionCreateTime)}</p>
            <p className="truncate font-mono text-xs text-fg-subtle">{r.revisionId}</p>
          </div>
          {i === 0 && <Pill tone="success">Terbaru</Pill>}
          {r.state === "DELETED" && <Pill tone="danger">Dihapus</Pill>}
          <button className="btn btn-ghost btn-sm" onClick={() => r.revisionId && onPick(r.revisionId)} disabled={!r.revisionId}>
            <Eye className="size-4" {...ICON} />Lihat
          </button>
        </li>
      ))}
    </ul>
  );
}

function jsonError(s: string): string | null {
  try {
    JSON.parse(s);
    return null;
  } catch (e) {
    return (e as Error).message;
  }
}
