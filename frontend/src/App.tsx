import { useEffect, useState } from "react";
import { getToken, setToken, setUnauthorizedHandler } from "./lib/api";
import { AppProvider, useApp } from "./lib/app";
import { Layout } from "./components/Layout";
import { Login } from "./components/Login";
import { Alert, Loading } from "./components/ui";
import { Overview } from "./pages/Overview";
import { Players } from "./pages/Players";
import { Servers } from "./pages/Servers";
import { DataStores } from "./pages/DataStores";
import { Leaderboard } from "./pages/Leaderboard";
import { Bans } from "./pages/Bans";
import { Backups } from "./pages/Backups";
import { Live } from "./pages/Live";
import { Streamers } from "./pages/Streamers";
import { isDiscord } from "./lib/router";
import { EclipseMusic } from "./pages/EclipseMusic";
import { Discord } from "./pages/Discord";
import { Music as MusicPage } from "./pages/Music";
import { Images } from "./pages/Images";
import { Audit } from "./pages/Audit";
import { Settings } from "./pages/Settings";

export function App() {
  const [authed, setAuthed] = useState(() => !!getToken());
  const logout = () => {
    setToken("");
    setAuthed(false);
  };
  useEffect(() => setUnauthorizedHandler(logout), []);

  if (!authed) return <Login onDone={() => setAuthed(true)} />;

  return (
    <AppProvider>
      <Shell onLogout={logout} />
    </AppProvider>
  );
}

function Shell({ onLogout }: { onLogout: () => void }) {
  const { universe, universesError, page, go, refreshTick } = useApp();

  let body;
  if (page === "eclipse") {
    body = <EclipseMusic />;
  } else if (isDiscord(page)) {
    body = <Discord apps={page === "apps"} ticket={page === "ticket"} />;
  } else if (!universe) {
    body = universesError ? <Alert title="Gagal memuat daftar game">{universesError}</Alert> : <Loading text="Memuat game" />;
  } else {
    switch (page) {
      case "servers": body = <Servers />; break;
      case "players": body = <Players />; break;
      case "datastores": body = <DataStores />; break;
      case "leaderboard": body = <Leaderboard />; break;
      case "bans": body = <Bans />; break;
      case "backups": body = <Backups />; break;
      case "streamers": body = <Streamers />; break;
      case "music": body = <MusicPage />; break;
      case "images": body = <Images />; break;
      case "live": body = <Live />; break;
      case "audit": body = <Audit />; break;
      case "settings": body = <Settings onLogout={onLogout} />; break;
      default: body = <Overview go={go} />;
    }
  }

  // key: switching game or pressing "Muat ulang" remounts the page so it re-reads everything
  return (
    <Layout onLogout={onLogout}>
      <div key={`${isDiscord(page) ? "" : universe?.id}:${page}:${refreshTick}`}>{body}</div>
    </Layout>
  );
}
