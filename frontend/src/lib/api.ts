// Thin client for the Go backend. The dashboard token lives in localStorage; the
// Roblox API key never reaches the browser.
const TOKEN_KEY = "hihu.dashboard.token";

export function getToken(): string {
  try {
    return localStorage.getItem(TOKEN_KEY) ?? "";
  } catch {
    return "";
  }
}

export function setToken(t: string) {
  try {
    if (t) localStorage.setItem(TOKEN_KEY, t);
    else localStorage.removeItem(TOKEN_KEY);
  } catch {
    /* private mode: token only lives for this tab */
  }
}

export class ApiError extends Error {
  status: number;
  constructor(status: number, message: string) {
    super(message);
    this.status = status;
  }
}

type Opts = {
  method?: "GET" | "POST" | "PUT" | "DELETE";
  query?: Record<string, string | number | boolean | undefined | null>;
  body?: unknown;
  confirm?: boolean; // adds X-Confirm: yes (required by the backend for live writes)
  signal?: AbortSignal;
};

// The backend caches Roblox reads for 5 minutes. After bypassCache(), GETs for the next few
// seconds carry X-Refresh so the page that reloads gets fresh data (and refills the cache).
let bypassUntil = 0;
export function bypassCache(ms = 5000) {
  bypassUntil = Date.now() + ms;
}

let onUnauthorized: (() => void) | null = null;
export function setUnauthorizedHandler(fn: () => void) {
  onUnauthorized = fn;
}

export async function api<T = unknown>(path: string, opts: Opts = {}): Promise<T> {
  const url = new URL("/api" + path, window.location.origin);
  for (const [k, v] of Object.entries(opts.query ?? {})) {
    if (v !== undefined && v !== null && v !== "") url.searchParams.set(k, String(v));
  }
  const headers: Record<string, string> = { Authorization: "Bearer " + getToken() };
  if (opts.body !== undefined) headers["Content-Type"] = "application/json";
  if (opts.confirm) headers["X-Confirm"] = "yes";
  if ((opts.method ?? "GET") === "GET" && Date.now() < bypassUntil) headers["X-Refresh"] = "1";

  let res: Response;
  try {
    res = await fetch(url, {
      method: opts.method ?? "GET",
      headers,
      body: opts.body !== undefined ? JSON.stringify(opts.body) : undefined,
      signal: opts.signal,
    });
  } catch (e) {
    if ((e as Error).name === "AbortError") throw e;
    throw new ApiError(0, "Backend tidak bisa dihubungi. Pastikan hihu-dashboard.exe sedang jalan.");
  }
  const text = await res.text();
  let data: unknown = null;
  if (text) {
    try {
      data = JSON.parse(text);
    } catch {
      data = text;
    }
  }
  if (!res.ok) {
    if (res.status === 401 && onUnauthorized) onUnauthorized();
    const msg = (data && typeof data === "object" && "error" in data ? String((data as { error: unknown }).error) : "") || `HTTP ${res.status}`;
    throw new ApiError(res.status, path.startsWith("/discord/") ? msg : friendly(res.status, msg));
  }
  return data as T;
}

function friendly(status: number, msg: string): string {
  if (status === 429) return "Roblox sedang membatasi request (throttled). Tunggu sebentar lalu coba lagi.";
  if (status === 403) return "API key tidak punya izin untuk aksi ini. " + msg;
  if (status === 404) return "Data tidak ditemukan.";
  return msg;
}

// ---------------------------------------------------------------- types

export type Universe = { id: string; displayName?: string; error?: string };

export type KeyInfo = {
  name: string;
  enabled: boolean;
  expired: boolean;
  expirationTimeUtc?: string;
  universeIds: string[];
  scopes: { name: string; operations: string[] }[];
};

export type DataStore = { id: string; createTime?: string; state?: string };
export type EntryRef = { scope: string; key: string };

export type Entry = {
  id?: string;
  createTime?: string;
  revisionId?: string;
  revisionCreateTime?: string;
  state?: string;
  etag?: string;
  value?: unknown;
  users?: string[];
  attributes?: Record<string, unknown>;
};

export type Revision = { id?: string; revisionId?: string; revisionCreateTime?: string; state?: string };

export type OrderedEntry = { id: string; value: number };

export type RobloxUser = { id: number; name: string; displayName: string; headshot?: string };

export type Ban = {
  path?: string;
  user?: string;
  updateTime?: string;
  gameJoinRestriction?: {
    active?: boolean;
    startTime?: string;
    duration?: string;
    privateReason?: string;
    displayReason?: string;
    excludeAltAccounts?: boolean;
    inherited?: boolean;
  };
};

export type BanLog = {
  user?: string;
  place?: string;
  moderator?: { robloxUser?: string; gameServerScript?: unknown };
  createTime?: string;
  active?: boolean;
  startTime?: string;
  duration?: string;
  privateReason?: string;
  displayReason?: string;
};

export type Job = {
  id: string;
  universe: string;
  trigger: string;
  status: "running" | "done" | "failed" | "canceled";
  snapshot: string;
  startedAt: string;
  finishedAt?: string;
  stores: number;
  storesDone: number;
  entries: number;
  errors: number;
  current?: string;
  error?: string;
};

export type Snapshot = {
  universe: string;
  snapshot: string;
  startedAt: string;
  finishedAt: string;
  totalEntries: number;
  totalErrors: number;
  stores: number;
  trigger: string;
};

export type StoreStat = { name: string; file: string; ordered?: boolean; scope?: string; entries: number; errors: number; bytes: number };
export type Manifest = Snapshot & { stores: StoreStat[]; errors?: string[] };

export type BackupLine = {
  scope: string;
  key: string;
  revisionId?: string;
  revisionCreateTime?: string;
  users?: string[];
  attributes?: unknown;
  value?: unknown;
};

export type AuditEvent = {
  time: string;
  action: string;
  universe?: string;
  target?: string;
  detail?: unknown;
  before?: unknown;
  ok: boolean;
  error?: string;
};

export type LivePlayer = { id: number; name: string; displayName: string };
export type LiveServer = {
  job: string;
  count: number;
  max: number;
  players: LivePlayer[];
  startedAt: number;
  version: number;
  private: boolean;
  closing?: string;
  updatedAt: number;
  outdated: boolean;
};
export type ServersResp = { servers: LiveServer[]; latest: number; now: number; playing?: number; rootPlaceId?: number; pingError?: string; listError?: string; listStatus?: number; publicServers?: number };

// ---------------------------------------------------------------- streamer registry

export type StreamerRole = "Streamers" | "ContentCreators";

export type StreamerConfig = {
  store: string;
  topic: string;
  groupId: number;
  groupName?: string;
  trackEvery: string;
  roles: Record<string, string>;
  universe: string;
  liveEvery: string;
  discord: {
    configured: boolean; guildId: string; guilds?: { id: string; name: string }[]; error?: string;
    category: string; claimChannel: string; liveChannel: string;
    bot?: { connected: boolean; botName?: string; claimChannel?: string; liveChannel?: string; setupError?: string; liveError?: string; lastLiveScan?: string };
  };
};

export type StreamerSettings = { minSummits: number; updatedAt?: string };

export type StreamerRequest = {
  guildId?: string;
  id: string;
  universe: string;
  status: "pending" | "approved" | "rejected";
  userId: number;
  name: string;
  displayName?: string;
  headshot?: string;
  groupRole?: string;
  summits?: number;
  tiktok: string;
  tiktokStatus: string;
  tiktokNick?: string;
  discordId: string;
  discordName: string;
  discordNick?: string;
  avatar?: string;
  createdAt: string;
  decidedAt?: string;
  role?: string;
  reason?: string;
  auto?: boolean;
};

export type StreamerRecord = {
  userId: number;
  name: string;
  displayName?: string;
  headshot?: string;
  role: StreamerRole | "";
  group: { member: boolean; role?: string; rank?: number; checkedAt: string; error?: string };
  tiktok: { username: string; status: string; nickname?: string; checkedAt: string };
  discord: { id: string; username: string; globalName?: string; avatar?: string; inServer: boolean; joinedAt?: string; leftAt?: string; checkedAt: string; error?: string };
  note?: string;
  game: { role: StreamerRole | ""; source?: string; at: string; live: boolean; error?: string };
  live?: { live: boolean; roomId?: string; title?: string; startedAt?: string; endedAt?: string; viewers?: number; checkedAt?: string; error?: string };
  createdAt: string;
  updatedAt: string;
  history?: { time: string; kind: string; text: string }[];
};

export type StreamerCheck = {
  roblox: { ok: boolean; user?: RobloxUser; error?: string };
  group: { ok: boolean; member: boolean; groupId: number; groupName?: string; role?: string; rank?: number; error?: string };
  tiktok: { ok: boolean; username: string; status: string; nickname?: string; message?: string };
  discord: { ok: boolean; status: string; user?: { id: string; username: string; global_name?: string }; avatar?: string; joinedAt?: string; guildId?: string; error?: string };
  summit?: { ok: boolean; count: number; min: number; error?: string };
  existing?: StreamerRecord;
  problems: string[];
  ok: boolean;
};

// ---------------------------------------------------------------- upload music

export type MusicConfig = {
  speeds: number[];
  gains: number[];
  dir: string;
  toolsMissing?: string[];
  group?: { id: string; name: string };
  groupError?: string;
  limits: { maxSeconds: number; maxBytes: number; splitSeconds: number; maxLinks: number };
};

export type MusicTrack = {
  id: string;
  index: number;
  link?: string;
  title: string;
  speed: number;
  gainDb: number;
  inputSec: number;
  outputSec: number;
  bytes: number;
  file: string;
  part?: number;
  partCount?: number;
  createdAt: string;
  status: "processed" | "uploading" | "uploaded" | "failed";
  assetId?: string;
  displayName?: string;
  moderation?: string;
  error?: string;
};

export type MusicItem = {
  index: number;
  link?: string;
  title?: string;
  trackIds?: string[];
  assetId?: string;
  status: "pending" | "running" | "done" | "failed";
  stage?: string;
  error?: string;
};

export type MusicSong = {
  title: string;
  assetIds: string[];
  parts: number;
  missing: number;
  speed: number;
  gainDb: number;
  seconds: number;
};

export type MusicLuau = {
  imageId: string;
  code: string;
  total: number;
  complete: number;
  songs: MusicSong[];
};

// ---------------------------------------------------------------- upload gambar

export type ImageAsset = {
  id: string;
  name: string;
  assetType: "Image" | "Decal";
  assetId?: string;
  moderation?: string;
  file: string;
  bytes: number;
  width?: number;
  height?: number;
  status: "pending" | "uploading" | "uploaded" | "failed";
  error?: string;
  createdAt: string;
};

export type ImageItem = {
  index: number;
  name: string;
  assetId?: string;
  status: "pending" | "running" | "done" | "failed";
  stage?: string;
  error?: string;
};

export type ImageJob = {
  id: string;
  status: "running" | "done" | "failed" | "canceled";
  assetType: string;
  total: number;
  done: number;
  failed: number;
  current?: string;
  stage?: string;
  items: ImageItem[];
  error?: string;
  startedAt: string;
  finishedAt?: string;
};

export type ImageConfig = {
  assetTypes: string[];
  maxBytes: number;
  maxPixels: number;
  formats: string[];
  dir: string;
  group?: { id: string; name: string };
  groupError?: string;
};

// apiUpload posts multipart/form-data (the browser sets the boundary itself, so no
// Content-Type header here) and always sends X-Confirm.
export async function apiUpload<T = unknown>(path: string, form: FormData): Promise<T> {
  let res: Response;
  try {
    res = await fetch(new URL("/api" + path, window.location.origin), {
      method: "POST",
      headers: { Authorization: "Bearer " + getToken(), "X-Confirm": "yes" },
      body: form,
    });
  } catch {
    throw new ApiError(0, "Backend tidak bisa dihubungi.");
  }
  const text = await res.text();
  let data: unknown = null;
  if (text) {
    try {
      data = JSON.parse(text);
    } catch {
      data = text;
    }
  }
  if (!res.ok) {
    if (res.status === 401 && onUnauthorized) onUnauthorized();
    const msg =
      (data && typeof data === "object" && "error" in data ? String((data as { error: unknown }).error) : "") ||
      `HTTP ${res.status}`;
    throw new ApiError(res.status, friendly(res.status, msg));
  }
  return data as T;
}

export type MusicJob = {
  id: string;
  kind: "process" | "upload";
  status: "running" | "done" | "failed" | "canceled";
  speed?: number;
  gainDb: number;
  total: number;
  done: number;
  failed: number;
  current?: string;
  stage?: string;
  items: MusicItem[];
  error?: string;
  startedAt: string;
  finishedAt?: string;
};

// apiBlob fetches a binary response (an mp3 preview) with the dashboard token, because
// <audio src> cannot send an Authorization header.
export async function apiBlob(path: string): Promise<Blob> {
  let res: Response;
  try {
    res = await fetch(new URL("/api" + path, window.location.origin), {
      headers: { Authorization: "Bearer " + getToken() },
    });
  } catch {
    throw new ApiError(0, "Backend tidak bisa dihubungi.");
  }
  if (!res.ok) {
    let msg = `HTTP ${res.status}`;
    try {
      const t = await res.text();
      if (t) {
        const d = JSON.parse(t) as { error?: string };
        if (d.error) msg = d.error;
      }
    } catch {
      /* keep HTTP code */
    }
    if (res.status === 401 && onUnauthorized) onUnauthorized();
    throw new ApiError(res.status, msg);
  }
  return res.blob();
}
