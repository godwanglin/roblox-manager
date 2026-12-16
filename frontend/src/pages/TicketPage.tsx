import { useState } from "react";
import { Alert, Card, Loading, Pill } from "../components/ui";
import { useAsync, useInterval } from "../lib/hooks";
import { useDiscordChannels } from "../lib/useDiscordChannels";
import { api } from "../lib/api";
import { AdminCall, type TicketSettings } from "./AdminCall";
import { TicketHistory, type Ticket } from "./TicketHistory";

type Props = { guild: { id: string; name: string }; busy: boolean; blocked: boolean; setBusy: (v: boolean) => void };
type State = { online: boolean; apps: TicketSettings; items: Ticket[] | null };

export function TicketPage(props: Props) {
  const [settings, showSettings] = useState(false);
  const state = useAsync(signal => api<State>("/discord/tickets", {
    signal, query: { guildId: props.guild.id, list: 1 },
  }), [props.guild.id]);
  useInterval(() => {
    if (!document.hidden && !state.loading && !props.busy && !settings) state.reload();
  }, 15000);
  const data = state.data;
  if (!data && state.loading) return <Loading text="Memuat tiket" />;
  return <>
    {state.error && <Alert title="Gagal memuat tiket" action={<button className="btn btn-ghost" onClick={state.reload}>Coba lagi</button>}>{state.error}</Alert>}
    {data && <>
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex flex-wrap gap-2">
          <button className={"btn " + (settings ? "btn-ghost" : "btn-primary")} aria-pressed={!settings} disabled={props.busy}
            onClick={() => { showSettings(false); state.reload(); }}>Daftar tiket</button>
          <button className={"btn " + (settings ? "btn-primary" : "btn-ghost")} aria-pressed={settings} disabled={props.busy}
            onClick={() => showSettings(true)}>Pengaturan</button>
        </div>
        <Pill tone={data.online ? "success" : "warning"}>{data.online ? "Bot terhubung" : "Bot offline"}</Pill>
      </div>
      {settings ? <Settings {...props} blocked={props.blocked || !!state.error} data={data}
        saved={apps => state.setData({ ...data, apps })} /> :
        <Card><TicketHistory guild={props.guild.id} items={data.items ?? []} refresh={state.reload}
          disabled={props.busy || props.blocked || !data.online || !!state.error} /></Card>}
    </>}
  </>;
}

function Settings({ data, saved, ...props }: Props & { data: State; saved: (apps: TicketSettings) => void }) {
  const list = useDiscordChannels(props.guild.id, props.busy);
  if (list.error) return <Alert title="Gagal memuat kanal" action={<button className="btn btn-ghost" onClick={list.reload}>Coba lagi</button>}>{list.error}</Alert>;
  if (!list.data) return <Loading text="Memuat kanal" />;
  const categories = list.data.channels.filter(c => c.type === 4);
  const names = new Map(categories.map(c => [c.id, c.name]));
  const channels = list.data.channels.filter(c => c.type === 0 || c.type === 5)
    .map(c => ({ ...c, label: [names.get(c.parent_id ?? ""), "#" + c.name].filter(Boolean).join(" / ") }));
  return <AdminCall {...props} online={data.online} channels={channels} categories={categories} apps={data.apps} saved={saved} />;
}
