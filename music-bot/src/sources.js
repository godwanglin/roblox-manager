// Finds tracks with yt-dlp and decodes them with ffmpeg. Every argument goes through
// spawn without a shell, so a song title can never become a command.
import { spawn } from "node:child_process";

const SEARCH_TIMEOUT = 30_000;
// YouTube needs a JavaScript runtime to unlock audio addresses. yt-dlp only looks for Deno by
// default, so point it at Node, which this service already needs.
const YTDLP_COMMON = ["--no-config", "--js-runtimes", "node", "--no-warnings"];
const YTDLP_BASE = [...YTDLP_COMMON, "--no-playlist"];

const YOUTUBE_HOSTS = /(^|\.)(youtube\.com|youtu\.be|youtube-nocookie\.com)$/i;
const VIDEO_ID = /^[\w-]{11}$/;
const LIST_ID = /^[\w-]{2,64}$/;

// youtubeIds reads the video and list ids from a YouTube link. Both are "" when absent.
export function youtubeIds(link) {
  try {
    const u = new URL(link);
    if (!YOUTUBE_HOSTS.test(u.hostname)) return { videoId: "", listId: "" };
    let v = u.searchParams.get("v") || "";
    if (/youtu\.be$/i.test(u.hostname)) v = u.pathname.slice(1).split("/")[0];
    const shorts = /^\/(?:shorts|live)\/([\w-]{11})/.exec(u.pathname);
    if (shorts) v = shorts[1];
    const list = u.searchParams.get("list") || "";
    return { videoId: VIDEO_ID.test(v) ? v : "", listId: LIST_ID.test(list) ? list : "" };
  } catch {
    return { videoId: "", listId: "" };
  }
}

// listEntries returns up to 50 videos of a playlist or YouTube Mix, in order.
export async function listEntries(env, videoId, listId) {
  const url = `https://www.youtube.com/watch?v=${videoId}&list=${listId}`;
  const out = await run(env.ytdlp, [...YTDLP_COMMON, "--yes-playlist", "--flat-playlist", "--playlist-end", "50", "-J", "--", url], SEARCH_TIMEOUT);
  const data = JSON.parse(out);
  return (Array.isArray(data.entries) ? data.entries : [])
    .filter(e => e && VIDEO_ID.test(String(e.id)))
    .map(e => ({
      videoId: String(e.id),
      title: String(e.title || "Tanpa judul").slice(0, 200),
      url: `https://www.youtube.com/watch?v=${e.id}`,
      duration: Number.isFinite(e.duration) ? Math.round(e.duration) : 0,
      live: e.live_status === "is_live",
      thumbnail: `https://i.ytimg.com/vi/${e.id}/hqdefault.jpg`,
      author: String(e.channel || e.uploader || "").slice(0, 100),
    }));
}

export class SourceError extends Error {}

function run(cmd, args, timeout) {
  return new Promise((resolve, reject) => {
    const child = spawn(cmd, args, { windowsHide: true, stdio: ["ignore", "pipe", "pipe"] });
    let out = "", err = "";
    const timer = setTimeout(() => {
      child.kill();
      reject(new SourceError("Pencarian terlalu lama. Coba lagi."));
    }, timeout);
    child.stdout.on("data", d => { if (out.length < 4_000_000) out += d; });
    child.stderr.on("data", d => { if (err.length < 20_000) err += d; });
    child.on("error", e => {
      clearTimeout(timer);
      reject(new SourceError(e.code === "ENOENT" ? `${cmd} tidak ditemukan di komputer ini.` : "Pencarian lagu gagal."));
    });
    child.on("close", code => {
      clearTimeout(timer);
      if (code === 0) resolve(out);
      else reject(new SourceError(explain(err)));
    });
  });
}

function explain(stderr) {
  const s = stderr.toLowerCase();
  if (s.includes("sign in to confirm") || s.includes("not a bot")) return "YouTube menolak permintaan dari jaringan ini.";
  if (s.includes("private video")) return "Video ini privat.";
  if (s.includes("age")) return "Video ini dibatasi usia.";
  if (s.includes("unavailable") || s.includes("not available")) return "Video tidak tersedia.";
  if (s.includes("unsupported url")) return "Link ini belum didukung.";
  return "Lagu tidak bisa diambil.";
}

export function isLink(query) {
  return /^https?:\/\/\S+$/i.test(query);
}

// resolveTrack returns metadata only. The stream address is fetched right before playback
// because YouTube addresses expire.
export async function resolveTrack(env, query) {
  const target = isLink(query) ? query : `ytsearch1:${query}`;
  const out = await run(env.ytdlp, [...YTDLP_BASE, "--skip-download", "-f", "bestaudio/best", "-j", "--", target], SEARCH_TIMEOUT);
  const line = out.split(/\r?\n/).find(l => l.startsWith("{"));
  if (!line) throw new SourceError("Lagu tidak ditemukan.");
  const info = JSON.parse(line);
  const ids = isLink(query) ? youtubeIds(query) : { videoId: "", listId: "" };
  const fromYouTube = /youtube/i.test(String(info.extractor_key || info.extractor || ""));
  return {
    videoId: fromYouTube && VIDEO_ID.test(String(info.id)) ? String(info.id) : ids.videoId,
    listId: ids.listId,
    title: String(info.title || "Tanpa judul").slice(0, 200),
    url: String(info.webpage_url || info.original_url || query),
    duration: Number.isFinite(info.duration) ? Math.round(info.duration) : 0,
    live: info.is_live === true,
    thumbnail: typeof info.thumbnail === "string" ? info.thumbnail : "",
    author: String(info.uploader || info.channel || "").slice(0, 100),
  };
}

// decode streams the track through yt-dlp into ffmpeg and returns raw 48 kHz stereo PCM.
// yt-dlp does the download itself (with the headers YouTube expects), so ffmpeg never opens
// the signed media address. kill() stops both processes.
export function decode(env, pageUrl) {
  const dl = spawn(env.ytdlp, [...YTDLP_BASE, "--quiet", "--no-part", "-f", "bestaudio/best", "-o", "-", "--", pageUrl],
    { windowsHide: true, stdio: ["ignore", "pipe", "pipe"] });
  const ff = spawn(env.ffmpeg, ["-hide_banner", "-loglevel", "error", "-i", "pipe:0", "-vn", "-f", "s16le", "-ar", "48000", "-ac", "2", "pipe:1"],
    { windowsHide: true, stdio: ["pipe", "pipe", "pipe"] });
  // Keep each tool's last error separately so ffmpeg's follow-up error does not hide the cause.
  const tail = { "yt-dlp": "", ffmpeg: "" };
  let received = 0;
  const keep = name => d => {
    tail[name] = String(d).replace(/https?:\/\/\S+/g, "<url>").trim().slice(-300);
  };
  dl.stderr.on("data", keep("yt-dlp"));
  ff.stderr.on("data", keep("ffmpeg"));
  dl.stdout.on("data", d => { received += d.length; });
  dl.stdout.pipe(ff.stdin);
  // Stopping a song closes the pipe mid-write. That is expected, not an error.
  ff.stdin.on("error", () => {});
  dl.stdout.on("error", () => {});
  dl.on("error", e => { tail["yt-dlp"] = e.code === "ENOENT" ? "yt-dlp tidak ditemukan" : e.message; ff.kill(); });
  ff.on("error", e => { tail.ffmpeg = e.code === "ENOENT" ? "ffmpeg tidak ditemukan" : e.message; dl.kill(); });
  ff.on("close", () => dl.kill());
  return {
    stdout: ff.stdout,
    get errorTail() { return Object.entries(tail).filter(([, t]) => t).map(([k, t]) => `${k}: ${t}`).join(" | "); },
    get received() { return received; },
    onExit(fn) { ff.on("close", code => fn(code)); },
    kill() { dl.kill(); ff.kill(); },
  };
}

export function formatTime(seconds) {
  if (!Number.isFinite(seconds) || seconds <= 0) return "0:00";
  const s = Math.floor(seconds % 60), m = Math.floor(seconds / 60) % 60, h = Math.floor(seconds / 3600);
  const mm = h ? String(m).padStart(2, "0") : String(m);
  return `${h ? h + ":" : ""}${mm}:${String(s).padStart(2, "0")}`;
}
