// Reads the same .env and data directory as the Go dashboard. Tokens stay in memory only:
// nothing in this module logs or returns them outside the player process.
import fs from "node:fs";
import path from "node:path";

export const DEFAULT_SETTINGS = Object.freeze({ prefix: "!", volume: 70, idleMinutes: 3 });

export function findEnv(start = process.cwd()) {
  let dir = start;
  for (let i = 0; i < 3; i++) {
    const p = path.join(dir, ".env");
    if (fs.existsSync(p) && fs.statSync(p).isFile()) return p;
    const parent = path.dirname(dir);
    if (parent === dir) break;
    dir = parent;
  }
  return "";
}

export function parseEnv(text) {
  const out = {};
  for (let line of text.replace(/^﻿/, "").split(/\r?\n/)) {
    line = line.trim();
    if (!line || line.startsWith("#")) continue;
    if (line.startsWith("export ")) line = line.slice(7);
    const i = line.indexOf("=");
    if (i < 0) continue;
    const key = line.slice(0, i).trim();
    let value = line.slice(i + 1).trim();
    if (value.length >= 2 && ((value[0] === '"' && value.at(-1) === '"') || (value[0] === "'" && value.at(-1) === "'"))) value = value.slice(1, -1);
    out[key] = value;
  }
  return out;
}

// Environment variables win over the file, like the Go config loader.
export function loadEnvironment() {
  const envPath = findEnv();
  const file = envPath ? parseEnv(fs.readFileSync(envPath, "utf8")) : {};
  const get = (k, def = "") => process.env[k] || file[k] || def;
  const base = envPath ? path.dirname(envPath) : process.cwd();
  const dataDir = path.resolve(base, get("DATA_DIR", "data"));
  return {
    dataDir,
    ytdlp: get("YTDLP_PATH", "yt-dlp"),
    ffmpeg: get("FFMPEG_PATH", "ffmpeg"),
  };
}

function cleanSettings(s) {
  const out = { ...DEFAULT_SETTINGS };
  if (s && typeof s.prefix === "string" && s.prefix.trim()) out.prefix = s.prefix.trim();
  if (s && Number.isInteger(s.volume) && s.volume >= 1 && s.volume <= 100) out.volume = s.volume;
  if (s && Number.isInteger(s.idleMinutes) && s.idleMinutes >= 1 && s.idleMinutes <= 60) out.idleMinutes = s.idleMinutes;
  return out;
}

// readBots parses data/music_bots.json, which the dashboard writes.
export function readBots(dataDir) {
  const file = path.join(dataDir, "music_bots.json");
  let raw;
  try {
    raw = JSON.parse(fs.readFileSync(file, "utf8"));
  } catch (e) {
    if (e.code === "ENOENT") return { bots: [], settingsFor: () => ({ ...DEFAULT_SETTINGS }) };
    throw e;
  }
  const fallback = cleanSettings(raw.settings);
  const guilds = raw.guilds && typeof raw.guilds === "object" ? raw.guilds : {};
  const bots = (Array.isArray(raw.bots) ? raw.bots : []).map(b => ({
    id: String(b.id ?? ""),
    source: b.source === "warden" ? "warden" : "token",
    userId: String(b.userId ?? ""),
    name: String(b.name ?? ""),
    enabled: b.enabled === true,
    token: typeof b.token === "string" ? b.token : "",
  }));
  return { bots, settingsFor: guild => (guilds[guild] ? cleanSettings(guilds[guild]) : { ...fallback }) };
}

export function fileStamp(file) {
  try {
    const st = fs.statSync(file);
    return `${st.mtimeMs}:${st.size}`;
  } catch {
    return "missing";
  }
}

// writeAtomic replaces a file without leaving a half-written copy for the dashboard to read.
export function writeAtomic(file, data) {
  const tmp = `${file}.${process.pid}.tmp`;
  fs.writeFileSync(tmp, data, { mode: 0o600 });
  fs.renameSync(tmp, file);
}
