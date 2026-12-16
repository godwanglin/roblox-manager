// Eclipse Music player. Run from music-bot/ with `npm start`.
// It reads bots and settings from data/music_bots.json (written by the dashboard), reloads
// them when the file changes and writes data/music_status.json for the dashboard.
// Only one copy may run per machine; run it in a single place so a bot never logs in twice.
import fs from "node:fs";
import path from "node:path";
import { fileStamp, loadEnvironment, readBots, writeAtomic } from "./config.js";
import { Manager } from "./manager.js";

const log = text => console.log(`${new Date().toISOString()} ${text}`);
const env = loadEnvironment();
fs.mkdirSync(env.dataDir, { recursive: true, mode: 0o700 });
const botsFile = path.join(env.dataDir, "music_bots.json");
const statusFile = path.join(env.dataDir, "music_status.json");
const lockFile = path.join(env.dataDir, "music_player.lock");

function alive(pid) {
  try {
    process.kill(pid, 0);
    return true;
  } catch (e) {
    return e.code === "EPERM";
  }
}

// The lock stops a second copy on this machine from logging the same bots in again.
try {
  const old = Number.parseInt(fs.readFileSync(lockFile, "utf8"), 10);
  if (Number.isInteger(old) && old !== process.pid && alive(old)) {
    console.error(`Eclipse Music sudah berjalan (PID ${old}). Hentikan proses itu dulu.`);
    process.exit(1);
  }
} catch {}
fs.writeFileSync(lockFile, String(process.pid), { mode: 0o600 });

const manager = new Manager({ env, log });
let stamp = "";

async function reload() {
  const next = fileStamp(botsFile);
  if (next === stamp) return;
  stamp = next;
  try {
    const config = readBots(env.dataDir);
    await manager.sync(config);
    log(`config loaded: ${config.bots.filter(b => b.enabled && b.source === "token").length} music bot(s) enabled`);
  } catch (e) {
    log(`config error: ${e.message}`);
  }
}

function writeStatus(running = true) {
  try {
    writeAtomic(statusFile, JSON.stringify({ updatedAt: new Date().toISOString(), running, pid: process.pid, bots: running ? manager.status() : [] }));
  } catch (e) {
    log(`status write failed: ${e.message}`);
  }
}

await reload();
writeStatus();
const timers = [setInterval(reload, 5_000), setInterval(() => writeStatus(), 10_000)];
log(`Eclipse Music berjalan. Data: ${env.dataDir}`);

let stopping = false;
async function stop() {
  if (stopping) return;
  stopping = true;
  log("stopping");
  timers.forEach(clearInterval);
  await manager.shutdown().catch(() => {});
  writeStatus(false);
  try {
    if (fs.readFileSync(lockFile, "utf8") === String(process.pid)) fs.unlinkSync(lockFile);
  } catch {}
  process.exit(0);
}
process.on("SIGINT", stop);
process.on("SIGTERM", stop);
process.on("unhandledRejection", e => log(`unhandled: ${e?.stack ?? e}`));
