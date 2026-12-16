import { useEffect, useState } from "react";

// Path routing: /universe/<game-slug>/<page>. The game in the URL decides which universe
// every page reads, so a link always opens the same game.
export const PAGES = ["overview", "servers", "players", "datastores", "leaderboard", "bans", "backups", "streamers", "discord", "apps", "eclipse", "ticket", "music", "images", "live", "audit", "settings"] as const;
export type Page = (typeof PAGES)[number];

export type Route = { slug: string; page: Page | null };

const EVENT = "hihu:route";

function isPage(p: string | undefined): p is Page {
  return !!p && (PAGES as readonly string[]).includes(p);
}

export function isDiscord(page: Page | null) {
  return page === "eclipse" || page === "discord" || page === "apps" || page === "ticket";
}

function parse(): Route {
  if (window.location.pathname === "/discord/music") return { slug: "", page: "eclipse" };
  if (window.location.pathname === "/discord/ticket") return { slug: "", page: "ticket" };
  if (window.location.pathname === "/discord/apps") return { slug: "", page: "apps" };
  if (window.location.pathname === "/discord") return { slug: "", page: "discord" };
  const m = /^\/universe\/([^/]+)(?:\/([^/?#]+))?/.exec(window.location.pathname);
  return { slug: m ? decodeURIComponent(m[1]) : "", page: m && isPage(m[2]) ? m[2] : null };
}

// Page from an old "#/bans" style link, so bookmarks from the hash router still land right.
export function legacyHashPage(): Page | null {
  const p = window.location.hash.replace(/^#\/?/, "").split("?")[0];
  return isPage(p) ? p : null;
}

export function navigate(path: string, replace = false) {
  if (path === window.location.pathname && !window.location.hash) return;
  window.history[replace ? "replaceState" : "pushState"](null, "", path);
  window.dispatchEvent(new Event(EVENT));
}

export function routePath(slug: string, page: Page): string {
  if (page === "eclipse") return "/discord/music";
  if (page === "ticket") return "/discord/ticket";
  if (page === "apps") return "/discord/apps";
  if (page === "discord") return "/discord";
  if (!slug) return "/";
  return `/universe/${encodeURIComponent(slug)}/${page}`;
}

export function useRoute(): Route {
  const [route, setRoute] = useState<Route>(parse);
  useEffect(() => {
    const on = () => setRoute(parse());
    window.addEventListener("popstate", on);
    window.addEventListener(EVENT, on);
    return () => {
      window.removeEventListener("popstate", on);
      window.removeEventListener(EVENT, on);
    };
  }, []);
  return route;
}
