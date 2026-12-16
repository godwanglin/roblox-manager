import { test } from "node:test";
import assert from "node:assert/strict";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { parseCommand, parseQuery, parseVolume } from "../src/commands.js";
import { parseEnv, readBots } from "../src/config.js";
import { formatTime, isLink } from "../src/sources.js";

test("commands and aliases", () => {
  assert.deepEqual(parseCommand("!p Hindia Evaluasi", "!"), { name: "play", args: "Hindia Evaluasi" });
  assert.deepEqual(parseCommand("!VOL 80", "!"), { name: "volume", args: "80" });
  assert.deepEqual(parseCommand("?np", "?"), { name: "nowplaying", args: "" });
  assert.equal(parseCommand("!ban someone", "!"), null);
  assert.equal(parseCommand("play x", "!"), null);
  assert.equal(parseCommand("!", "!"), null);
});

test("volume and query", () => {
  assert.equal(parseVolume("80"), 80);
  assert.equal(parseVolume("100%"), 100);
  assert.equal(parseVolume("0"), null);
  assert.equal(parseVolume("101"), null);
  assert.equal(parseVolume("abc"), null);
  assert.equal(parseQuery("<https://youtu.be/x>"), "https://youtu.be/x");
  assert.equal(isLink("https://youtu.be/x"), true);
  assert.equal(isLink("hindia evaluasi"), false);
  assert.equal(formatTime(232), "3:52");
  assert.equal(formatTime(3725), "1:02:05");
});

test("env parsing keeps quoted values", () => {
  assert.deepEqual(parseEnv("﻿A=1\n# c\nexport B=\"x y\"\nC='z'\n"), { A: "1", B: "x y", C: "z" });
});

test("bots file settings fall back per server", () => {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), "em-"));
  fs.writeFileSync(path.join(dir, "music_bots.json"), JSON.stringify({
    settings: { prefix: "!", volume: 70, idleMinutes: 3 },
    guilds: { "111": { prefix: "?", volume: 40, idleMinutes: 9 } },
    bots: [{ id: "a", source: "token", userId: "1", name: "Eclipse Music", enabled: true, token: "x" }],
  }));
  const cfg = readBots(dir);
  assert.equal(cfg.settingsFor("111").prefix, "?");
  assert.equal(cfg.settingsFor("222").volume, 70);
  assert.equal(cfg.bots[0].enabled, true);
  assert.deepEqual(readBots(path.join(dir, "missing")).bots, []);
});

test("youtube link ids", async () => {
  const { youtubeIds } = await import("../src/sources.js");
  assert.deepEqual(youtubeIds("https://www.youtube.com/watch?v=T7LAWZtf5cs&list=RDT7LAWZtf5cs&start_radio=1"), { videoId: "T7LAWZtf5cs", listId: "RDT7LAWZtf5cs" });
  assert.deepEqual(youtubeIds("https://youtu.be/cWrSjCZ5AeE?si=abc"), { videoId: "cWrSjCZ5AeE", listId: "" });
  assert.deepEqual(youtubeIds("https://music.youtube.com/watch?v=cWrSjCZ5AeE&list=PLx_1234"), { videoId: "cWrSjCZ5AeE", listId: "PLx_1234" });
  assert.deepEqual(youtubeIds("https://www.youtube.com/shorts/cWrSjCZ5AeE"), { videoId: "cWrSjCZ5AeE", listId: "" });
  assert.deepEqual(youtubeIds("https://example.com/watch?v=cWrSjCZ5AeE&list=RDx"), { videoId: "", listId: "" });
  assert.deepEqual(youtubeIds("https://www.youtube.com/watch?v=bad&list=$(rm)"), { videoId: "", listId: "" });
});
