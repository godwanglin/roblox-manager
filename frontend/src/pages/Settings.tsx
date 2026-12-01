import { CircleCheck, CircleX, KeyRound, LogOut } from "lucide-react";
import { api, type KeyInfo } from "../lib/api";
import { gameName, useApp } from "../lib/app";
import { useAsync } from "../lib/hooks";
import { dateTime } from "../lib/format";
import { Alert, Card, ICON, Loading, PageHead, Pill } from "../components/ui";

export function Settings({ onLogout }: { onLogout: () => void }) {
  const { universes } = useApp();
  const key = useAsync((signal) => api<KeyInfo>("/key", { signal }), []);
  const k = key.data;

  return (
    <>
      <PageHead title="Pengaturan" sub="Info API key Open Cloud yang dipakai backend. Isi key tidak pernah dikirim ke browser." />
      <div className="grid grid-cols-[minmax(0,2fr)_minmax(0,1fr)] gap-4 max-xl:grid-cols-1">
        <Card title="API key" sub="Dibaca dari .env di backend">
          {key.loading ? <Loading /> : key.error ? <Alert title="Gagal membaca info key">{key.error}</Alert> : k && (
            <div className="space-y-5">
              <div className="flex flex-wrap items-center gap-3">
                <span className="grid size-10 place-items-center rounded-control bg-surface-2"><KeyRound className="size-5" {...ICON} /></span>
                <div className="min-w-0 flex-1">
                  <p className="truncate font-medium">{k.name}</p>
                  <p className="text-[12.5px] text-fg-subtle">{k.expirationTimeUtc ? `Kedaluwarsa ${dateTime(k.expirationTimeUtc)}` : "Tanpa tanggal kedaluwarsa"}</p>
                </div>
                {k.enabled && !k.expired ? <Pill tone="success" icon={CircleCheck}>Aktif</Pill> : <Pill tone="danger" icon={CircleX}>{k.expired ? "Kedaluwarsa" : "Nonaktif"}</Pill>}
              </div>
              <p className="text-[12.5px] text-fg-subtle">Roblox menonaktifkan key yang tidak dipakai selama 60 hari.</p>
              <div>
                <p className="label">Izin ({k.scopes.length})</p>
                <ul className="divide-y divide-line rounded-control border border-line">
                  {k.scopes.map((s) => (
                    <li key={s.name} className="flex flex-wrap items-center gap-2 px-3.5 py-2.5">
                      <span className="min-w-0 flex-1 font-mono text-[12.5px] break-all text-fg">{s.name}</span>
                      {s.operations.map((o) => <Pill key={o}>{o}</Pill>)}
                    </li>
                  ))}
                </ul>
              </div>
            </div>
          )}
        </Card>

        <div className="space-y-4">
          <Card title="Game" sub="Universe yang diizinkan key ini">
            <ul className="space-y-2">
              {universes.map((u) => (
                <li key={u.id} className="rounded-control bg-canvas px-3 py-2.5">
                  <p className="truncate text-fg">{gameName(u)}</p>
                  <p className="text-xs text-fg-subtle">Universe {u.id}{u.error ? ` · ${u.error}` : ""}</p>
                </li>
              ))}
            </ul>
          </Card>
          <Card title="Sesi" sub="Token dashboard tersimpan di browser ini">
            <button className="btn btn-ghost w-full" onClick={onLogout}><LogOut className="size-4" {...ICON} />Keluar dari dashboard</button>
          </Card>
        </div>
      </div>
    </>
  );
}
