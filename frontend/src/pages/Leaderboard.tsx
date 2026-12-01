import { useEffect, useState } from "react";
import { ChevronLeft, ChevronRight, Crown, Pencil, Trophy } from "lucide-react";
import { api, type OrderedEntry, type RobloxUser } from "../lib/api";
import { gameName, useApp } from "../lib/app";
import { useAsync, useLocalState } from "../lib/hooks";
import { num } from "../lib/format";
import { Alert, Avatar, Card, Empty, Field, ICON, Loading, Modal, PageHead, Table } from "../components/ui";

export function Leaderboard() {
  const { universe, toast, confirm } = useApp();
  const u = universe?.id ?? "";
  const [store, setStore] = useLocalState("hihu.dashboard.ordered", "SkyfallSummits_v1");
  const [draftStore, setDraftStore] = useState(store);
  const [tokens, setTokens] = useState<string[]>([""]);
  const page = tokens.length - 1;
  const [names, setNames] = useState<Record<string, RobloxUser>>({});
  const [edit, setEdit] = useState<{ key: string; value: string } | null>(null);
  const [saving, setSaving] = useState(false);

  useEffect(() => setTokens([""]), [u, store]);

  const list = useAsync(
    (signal) => (u ? api<{ orderedDataStoreEntries: OrderedEntry[]; nextPageToken?: string }>(`/universes/${u}/ordered/${encodeURIComponent(store)}/entries`, {
      query: { pageSize: 50, pageToken: tokens[page] },
      signal,
    }) : Promise.resolve(null)),
    [u, store, tokens],
  );
  const rows = list.data?.orderedDataStoreEntries ?? [];

  useEffect(() => {
    const ids = rows.map((r) => r.id).filter((id) => /^\d+$/.test(id) && !names[id]);
    if (!ids.length) return;
    api<{ users: RobloxUser[] }>("/users/batch", { query: { ids: ids.slice(0, 100).join(",") } })
      .then((r) => setNames((n) => ({ ...n, ...Object.fromEntries(r.users.map((x) => [String(x.id), x])) })))
      .catch(() => { /* names are optional */ });
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [list.data]);

  const save = async () => {
    if (!edit) return;
    const v = Number(edit.value);
    if (!Number.isInteger(v)) return;
    const who = names[edit.key]?.displayName ?? edit.key;
    const ok = await confirm({ title: "Ubah nilai leaderboard?", body: <p>Nilai {who} di {store} menjadi <span className="font-medium text-fg">{num(v)}</span>.</p>, confirmLabel: "Simpan nilai" });
    if (!ok) return;
    setSaving(true);
    try {
      await api(`/universes/${u}/ordered/${encodeURIComponent(store)}/entry`, { method: "PUT", query: { key: edit.key }, body: { value: v }, confirm: true });
      toast("Nilai leaderboard tersimpan.");
      setEdit(null);
      list.reload();
    } catch (e) {
      toast((e as Error).message, "danger");
    } finally {
      setSaving(false);
    }
  };

  return (
    <>
      <PageHead title="Leaderboard" sub={`Ordered data store ${gameName(universe)}, diurutkan dari nilai tertinggi.`} />
      <Card
        title={store}
        sub="Nama store tidak bisa dicari otomatis oleh Roblox, jadi ketik namanya."
        actions={
          <form onSubmit={(e) => { e.preventDefault(); if (draftStore.trim()) setStore(draftStore.trim()); }} className="flex gap-2">
            <input className="input w-56 max-sm:w-40" value={draftStore} onChange={(e) => setDraftStore(e.target.value)} aria-label="Nama ordered data store" />
            <button className="btn btn-ghost">Buka</button>
          </form>
        }
      >
        {list.loading ? <Loading /> : list.error ? <Alert title="Gagal memuat leaderboard">{list.error}</Alert> : rows.length ? (
          <>
            <Table head={<><th className="th w-16">Rank</th><th className="th">Pemain</th><th className="th text-right">Nilai</th><th className="th w-0" /></>} minWidth="min-w-[340px]">
              {rows.map((r, i) => {
                const rank = page * 50 + i + 1;
                const n = names[r.id];
                return (
                  <tr key={r.id} className="row">
                    <td className="td tabular-nums">
                      {rank <= 3 ? <span className="inline-flex items-center gap-1 text-accent"><Crown className="size-4" {...ICON} />{rank}</span> : rank}
                    </td>
                    <td className="td w-full max-w-0">
                      <div className="flex items-center gap-2.5 text-fg">
                        <Avatar name={n?.displayName ?? r.id} src={n?.headshot} />
                        <span className="min-w-0">
                          <span className="block truncate">{n?.displayName ?? r.id}</span>
                          {n && <span className="block truncate text-xs text-fg-subtle">@{n.name} · {r.id}</span>}
                        </span>
                      </div>
                    </td>
                    <td className="td text-right tabular-nums text-fg">{num(Number(r.value))}</td>
                    <td className="td text-right">
                      <button className="icon-btn" aria-label={`Ubah nilai ${n?.displayName ?? r.id}`} onClick={() => setEdit({ key: r.id, value: String(r.value) })}>
                        <Pencil className="size-4" {...ICON} />
                      </button>
                    </td>
                  </tr>
                );
              })}
            </Table>
            <div className="mt-9 -mb-1 flex items-center justify-between gap-2">
              <span className="text-[12.5px] text-fg-subtle">Halaman {page + 1}</span>
              <div className="flex gap-2">
                <button className="btn btn-ghost btn-sm" disabled={page === 0} onClick={() => setTokens((t) => t.slice(0, -1))}><ChevronLeft className="size-4" {...ICON} />Sebelumnya</button>
                <button className="btn btn-ghost btn-sm" disabled={!list.data?.nextPageToken} onClick={() => list.data?.nextPageToken && setTokens((t) => [...t, list.data!.nextPageToken!])}>Berikutnya<ChevronRight className="size-4" {...ICON} /></button>
              </div>
            </div>
          </>
        ) : <Empty icon={Trophy} title="Leaderboard kosong" text="Store ini belum punya entry, atau namanya salah." />}
      </Card>

      <Modal open={!!edit} onClose={() => setEdit(null)} title="Ubah nilai" sub={edit ? names[edit.key]?.displayName ?? edit.key : ""}
        footer={<><button className="btn btn-ghost" onClick={() => setEdit(null)}>Batal</button><button className="btn btn-primary" disabled={saving || !edit || !Number.isInteger(Number(edit.value))} onClick={save}>Simpan nilai</button></>}>
        {edit && (
          <Field label="Nilai baru" htmlFor="ov" hint="Harus bilangan bulat. Nilai ini dipakai papan summit global.">
            <input id="ov" className="input tabular-nums" inputMode="numeric" value={edit.value} onChange={(e) => setEdit({ ...edit, value: e.target.value })} autoFocus />
          </Field>
        )}
      </Modal>
    </>
  );
}
