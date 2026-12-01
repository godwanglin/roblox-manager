import { useState } from "react";
import { History } from "lucide-react";
import { api, type AuditEvent } from "../lib/api";
import { gameName, useApp } from "../lib/app";
import { useAsync } from "../lib/hooks";
import { ago, dateTime, pretty } from "../lib/format";
import { Alert, Card, Empty, Loading, Modal, PageHead, Pill, Segmented, Table, type Tone } from "../components/ui";

const ACTIONS: Record<string, { label: string; tone: Tone }> = {
  "message.publish": { label: "Kirim pesan ke server", tone: "info" },
  "servers.restart": { label: "Restart server", tone: "warning" },
  "datastores.snapshot": { label: "Snapshot data store", tone: "info" },
  "entry.put": { label: "Ubah entry", tone: "warning" },
  "entry.delete": { label: "Hapus entry", tone: "danger" },
  "entry.restore": { label: "Pulihkan entry", tone: "warning" },
  "ordered.put": { label: "Ubah leaderboard", tone: "warning" },
  "ordered.delete": { label: "Hapus leaderboard", tone: "danger" },
  "ban.set": { label: "Ban pemain", tone: "danger" },
  "ban.lift": { label: "Cabut ban", tone: "success" },
  "backup.start": { label: "Mulai backup", tone: "neutral" },
  "announce.global": { label: "Pengumuman global", tone: "info" },
  "servers.command": { label: "Perintah server", tone: "warning" },
};

export function actionLabel(action: string): string {
  return ACTIONS[action]?.label ?? action;
}
export function actionTone(action: string): Tone {
  return ACTIONS[action]?.tone ?? "neutral";
}

export function Audit() {
  const { universes } = useApp();
  const [limit, setLimit] = useState<"50" | "200" | "1000">("200");
  const [open, setOpen] = useState<AuditEvent | null>(null);
  const log = useAsync((signal) => api<{ events: AuditEvent[] }>("/audit", { query: { limit }, signal }), [limit]);
  const game = (id?: string) => {
    if (!id) return "-";
    const u = universes.find((x) => x.id === id);
    return u ? gameName(u) : id;
  };

  return (
    <>
      <PageHead title="Log aktivitas" sub="Semua perubahan lewat dashboard ini, termasuk nilai sebelum diubah." />
      <Card
        title="Aktivitas terbaru"
        sub={log.data ? `${log.data.events.length} aktivitas` : undefined}
        actions={<Segmented value={limit} onChange={setLimit} options={[{ value: "50", label: "50" }, { value: "200", label: "200" }, { value: "1000", label: "1000" }]} />}
      >
        {log.loading ? <Loading /> : log.error ? <Alert title="Gagal memuat log">{log.error}</Alert> : log.data?.events.length ? (
          <Table head={<><th className="th">Aksi</th><th className="th">Target</th><th className="th">Game</th><th className="th">Waktu</th><th className="th">Hasil</th></>}>
            {log.data.events.map((e, i) => (
              <tr key={i} className="row cursor-pointer" onClick={() => setOpen(e)}>
                <td className="td"><Pill tone={actionTone(e.action)}>{actionLabel(e.action)}</Pill></td>
                <td className="td max-w-[280px]"><span className="block truncate font-mono text-[12.5px] text-fg">{e.target || "-"}</span></td>
                <td className="td whitespace-nowrap">{game(e.universe)}</td>
                <td className="td whitespace-nowrap" title={dateTime(e.time)}>{ago(e.time)}</td>
                <td className="td">{e.ok ? <Pill tone="success">Berhasil</Pill> : <Pill tone="danger">Gagal</Pill>}</td>
              </tr>
            ))}
          </Table>
        ) : <Empty icon={History} title="Belum ada aktivitas" text="Perubahan dari dashboard akan tercatat di sini." />}
      </Card>

      <Modal open={!!open} onClose={() => setOpen(null)} wide title={open ? actionLabel(open.action) : ""} sub={open ? `${dateTime(open.time)} · ${game(open.universe)}` : ""}>
        {open && (
          <div className="space-y-4">
            {open.target && <p className="font-mono text-[13px] break-all text-fg">{open.target}</p>}
            {open.error && <Alert title="Error">{open.error}</Alert>}
            {open.detail !== undefined && open.detail !== null && <Block label="Detail">{pretty(open.detail)}</Block>}
            {open.before !== undefined && open.before !== null && <Block label="Nilai sebelumnya">{pretty(open.before)}</Block>}
            {!open.target && !open.error && open.detail == null && open.before == null && <p className="text-fg-subtle">Tidak ada detail tambahan.</p>}
          </div>
        )}
      </Modal>
    </>
  );
}

function Block({ label, children }: { label: string; children: string }) {
  return (
    <div>
      <p className="label">{label}</p>
      <pre className="max-h-[40vh] overflow-auto rounded-control border border-line bg-canvas p-3 font-mono text-[12.5px] leading-relaxed text-fg-muted">{children}</pre>
    </div>
  );
}
