import { useEffect, useState } from "react";
import { ChevronLeft, ChevronRight, Database, FileJson, Search } from "lucide-react";
import { api, type DataStore, type EntryRef } from "../lib/api";
import { gameName, useApp } from "../lib/app";
import { useAsync } from "../lib/hooks";
import { dateTime } from "../lib/format";
import { EntryModal, type EntryTarget } from "../components/EntryModal";
import { Alert, Card, Empty, ICON, Loading, PageHead, Pill, Table } from "../components/ui";

export function DataStores() {
  const { universe } = useApp();
  const u = universe?.id ?? "";
  const stores = useAsync((signal) => (u ? api<{ dataStores: DataStore[] }>(`/universes/${u}/datastores`, { signal }) : Promise.resolve(null)), [u]);
  const [store, setStore] = useState<string>("");

  useEffect(() => setStore(""), [u]);
  const list = (stores.data?.dataStores ?? []).filter((s) => !s.id.startsWith("__"));
  const hidden = (stores.data?.dataStores ?? []).filter((s) => s.id.startsWith("__"));
  const current = store || list[0]?.id || "";

  return (
    <>
      <PageHead title="Data store" sub={`Lihat dan ubah data pemain ${gameName(universe)} langsung di Roblox.`} />
      <div className="grid grid-cols-[minmax(0,280px)_minmax(0,1fr)] gap-4 max-lg:grid-cols-1">
        <Card title="Daftar store" sub={stores.data ? `${list.length} store` : undefined} bodyClass="-mx-2">
          {stores.loading ? <Loading /> : stores.error ? <div className="px-2"><Alert title="Gagal memuat">{stores.error}</Alert></div> : (
            <nav className="flex flex-col gap-0.5 max-lg:max-h-60 max-lg:overflow-y-auto">
              {[...list, ...hidden].map((s) => (
                <button key={s.id} onClick={() => setStore(s.id)} className={`nav-item text-left ${s.id === current ? "is-active" : ""}`}>
                  <Database className="size-4 shrink-0" {...ICON} />
                  <span className="truncate">{s.id}</span>
                  {s.id.startsWith("__") && <span className="ml-auto text-xs text-fg-subtle">tes</span>}
                </button>
              ))}
            </nav>
          )}
        </Card>
        {current ? <Entries key={u + current} universe={u} store={current} created={list.find((s) => s.id === current)?.createTime} /> : (
          <Card><Empty icon={Database} title="Pilih data store" text="Isi store akan muncul di sini." /></Card>
        )}
      </div>
    </>
  );
}

function Entries({ universe, store, created }: { universe: string; store: string; created?: string }) {
  const [prefix, setPrefix] = useState("");
  const [query, setQuery] = useState("");
  const [tokens, setTokens] = useState<string[]>([""]); // page token stack
  const page = tokens.length - 1;
  const [open, setOpen] = useState<EntryTarget | null>(null);

  const { data, error, loading, reload } = useAsync(
    (signal) => api<{ entries: EntryRef[]; nextPageToken?: string }>(`/universes/${universe}/datastores/${encodeURIComponent(store)}/entries`, {
      query: { prefix: query, pageToken: tokens[page], pageSize: 50 },
      signal,
    }),
    [universe, store, query, tokens],
  );

  const submit = (e: React.FormEvent) => {
    e.preventDefault();
    setTokens([""]);
    setQuery(prefix.trim());
  };

  return (
    <Card
      title={store}
      sub={created ? `Dibuat ${dateTime(created)}` : undefined}
      actions={
        <form onSubmit={submit} className="flex items-center gap-2">
          <label className="flex h-9 w-56 items-center gap-2 rounded-control border border-line bg-canvas px-3 text-fg-subtle focus-within:border-line-strong max-sm:w-40">
            <Search className="size-4 shrink-0" {...ICON} />
            <input className="min-w-0 flex-1 bg-transparent text-fg outline-none placeholder:text-fg-subtle" placeholder="u_9069042052" value={prefix} onChange={(e) => setPrefix(e.target.value)} aria-label="Cari awalan key" />
          </label>
        </form>
      }
    >
      {query && <p className="mb-3 text-[12.5px] text-fg-subtle">Key yang diawali "{query}"</p>}
      {loading ? <Loading /> : error ? <Alert title="Gagal memuat entry">{error}</Alert> : data?.entries.length ? (
        <>
          <Table head={<><th className="th">Key</th><th className="th">Scope</th><th className="th w-0" /></>} minWidth="min-w-[420px]">
            {data.entries.map((e) => (
              <tr key={e.scope + "/" + e.key} className="row cursor-pointer" onClick={() => setOpen({ universe, store, scope: e.scope, key: e.key })}>
                <td className="td">
                  <span className="flex items-center gap-2.5 text-fg"><FileJson className="size-4 shrink-0 text-fg-subtle" {...ICON} /><span className="truncate font-mono text-[13px]">{e.key}</span></span>
                </td>
                <td className="td">{e.scope === "global" ? <span className="text-fg-subtle">global</span> : <Pill tone="info">{e.scope}</Pill>}</td>
                <td className="td text-right"><ChevronRight className="inline size-4 text-fg-subtle" {...ICON} /></td>
              </tr>
            ))}
          </Table>
          <div className="mt-9 -mb-1 flex items-center justify-between gap-2">
            <span className="text-[12.5px] text-fg-subtle">Halaman {page + 1}</span>
            <div className="flex gap-2">
              <button className="btn btn-ghost btn-sm" disabled={page === 0} onClick={() => setTokens((t) => t.slice(0, -1))}>
                <ChevronLeft className="size-4" {...ICON} />Sebelumnya
              </button>
              <button className="btn btn-ghost btn-sm" disabled={!data.nextPageToken} onClick={() => data.nextPageToken && setTokens((t) => [...t, data.nextPageToken!])}>
                Berikutnya<ChevronRight className="size-4" {...ICON} />
              </button>
            </div>
          </div>
        </>
      ) : (
        <Empty icon={FileJson} title={query ? "Tidak ada key yang cocok" : "Store ini kosong"} text={query ? "Pencarian memakai awalan key, bukan isi." : undefined} />
      )}
      <EntryModal target={open} onClose={() => setOpen(null)} onChanged={reload} />
    </Card>
  );
}
