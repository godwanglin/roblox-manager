import { useEffect } from "react";
import { api } from "./api";
import type { Channel } from "./discordPreview";
import { useAsync, useInterval } from "./hooks";

type Server = { guildId: string; name: string; channels: Channel[] };

export function useDiscordChannels(guildId: string, busy: boolean) {
  const result = useAsync(async signal => {
    const server = await api<Server>("/discord/channels", { signal, query: { guildId } });
    if (server.guildId !== guildId) throw new Error("Server berubah. Muat ulang daftar kanal.");
    return server;
  }, [guildId]);
  const { loading, reload } = result;
  const paused = busy || loading;
  useInterval(() => {
    if (!document.hidden && !paused) reload();
  }, 10000);
  useEffect(() => {
    if (paused) return;
    const refresh = () => { if (!document.hidden) reload(); };
    window.addEventListener("focus", refresh);
    document.addEventListener("visibilitychange", refresh);
    return () => {
      window.removeEventListener("focus", refresh);
      document.removeEventListener("visibilitychange", refresh);
    };
  }, [paused, reload]);
  return result;
}
