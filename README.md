# HIHU Custom Dashboard

Local dashboard for the three games on the Open Cloud key (Mount HIHU, Skyfall Obstacle, Cataclysm FX).

- `backend/`: Go, standard library only. Holds the API key and talks to Roblox Open Cloud.
- `frontend/`: React + Vite (later). Talks only to the backend, using the dashboard token.

## Quick start (Windows)

Double-click `Start-Dashboard.bat`. It rebuilds the web app and the backend only when their source changed, starts the backend in a minimized "HIHU Dashboard" window, and opens http://127.0.0.1:8787. The backend serves the built frontend (`frontend/dist`, override with `WEB_DIR`) on the same port, so Vite is not needed. If the dashboard is already running, it just opens the browser. Close the "HIHU Dashboard" window to stop it. For frontend development, `npm run dev` on :5173 still works.

## Run the backend

```bash
cd backend
go build -o hihu-dashboard.exe .
./hihu-dashboard.exe            # reads ../.env, listens on http://127.0.0.1:8787
```

On the first start, `DASHBOARD_TOKEN` is generated and appended to `.env`. All settings are listed in `.env.example`.

## Safety

- The Open Cloud key never leaves the backend. The browser only sends `Authorization: Bearer <DASHBOARD_TOKEN>`.
- The backend listens on `127.0.0.1` only. Do not expose it without a login in front (for example Cloudflare Access).
- Every route that changes live data requires the header `X-Confirm: yes`. Otherwise it returns 428.
- Every write is appended to `data/audit.log`, together with the value before the change.
- Data store calls are rate-limited per universe (`RATE_*_PER_MIN`). Open Cloud shares the data store budget with live game servers, so a backup that runs too fast would throttle the game.
- Keys that contain `@` can be read but not written. Open Cloud treats the part after `@` as a revision.

## API

All routes are under `/api` and use JSON. `{u}` is the universe ID. Entry keys and scopes are passed as query params (`key`, `scope`), because keys may contain any character.

| Method | Route | Notes |
|---|---|---|
| GET | `/health` | no auth |
| GET | `/key` | key name, scopes, universes (`?refresh=1`) |
| GET | `/universes` | universes on the key + `DASHBOARD_UNIVERSES`, with display names |
| GET | `/universes/{u}` | raw universe info |
| POST | `/universes/{u}/message` | **confirm**. `{topic, message}` → MessagingService to live servers |
| POST | `/universes/{u}/restart` | **confirm**. Restart all servers (shutdown + migrate) |
| GET | `/universes/{u}/datastores` | `?prefix&pageToken&pageSize&showDeleted=true` |
| POST | `/universes/{u}/datastores/snapshot` | **confirm**. Roblox-side snapshot (do this before big restores) |
| GET | `/universes/{u}/datastores/{ds}/entries` | `?scope` (default all scopes) `&prefix&pageToken&pageSize` → `{entries:[{scope,key}]}` |
| GET | `/universes/{u}/datastores/{ds}/entry` | `?key&scope&revision` |
| PUT | `/universes/{u}/datastores/{ds}/entry` | **confirm**. `?key&scope` body `{value, users?, attributes?, etag?}` (full replace) |
| DELETE | `/universes/{u}/datastores/{ds}/entry` | **confirm**. `?key&scope` |
| GET | `/universes/{u}/datastores/{ds}/revisions` | `?key&scope&pageToken&pageSize` (read an old one via `entry?revision=`) |
| GET | `/universes/{u}/ordered/{ods}/entries` | `?scope&order=asc|desc&filter&pageToken&pageSize` |
| GET/PUT/DELETE | `/universes/{u}/ordered/{ods}/entry` | `?key&scope`. PUT body `{value: <int>}`; PUT and DELETE need **confirm** |
| GET | `/universes/{u}/bans` | `?pageToken&pageSize` |
| GET | `/universes/{u}/bans/logs` | `?userId&pageToken` |
| GET | `/universes/{u}/bans/{userId}` | |
| PUT | `/universes/{u}/bans/{userId}` | **confirm**. `{active, durationSeconds (0 = permanent), displayReason, privateReason, excludeAltAccounts}`. `active:false` lifts the ban |
| GET | `/users/lookup` | `?q=<username or id>` → id, name, displayName, headshot |
| GET | `/backups` | `?universe` → finished snapshots |
| POST | `/backups` | `{universe}` → starts a background backup job (409 if one is running) |
| GET | `/backups/jobs`, `/backups/jobs/{id}` | progress |
| POST | `/backups/jobs/{id}/cancel` | |
| GET | `/backups/{u}/{snap}` | manifest (stores, files, counts, errors) |
| GET | `/backups/{u}/{snap}/entries` | `?file&prefix&offset&limit&values=1` |
| GET | `/backups/{u}/{snap}/entry` | `?file&scope&key` |
| POST | `/backups/{u}/{snap}/restore` | **confirm**. `{file, store, scope, key}` writes the backed-up value back live |
| GET | `/audit` | `?limit` newest first |
| GET | `/streamers/config` | group, Discord bot state (never the token), store + topic names |
| GET | `/universes/{u}/streamers` | registered streamers (local `data/streamers.json`) |
| POST | `/universes/{u}/streamers/check` | body `{roblox, tiktok, discord, tiktokManual}`: validate only, nothing saved |
| POST | `/universes/{u}/streamers` | **confirm**. Re-checks everything, then writes the role to the game + saves metadata |
| PUT | `/universes/{u}/streamers/{user}/role` | **confirm**. `{role: "Streamers" \| "ContentCreators" \| ""}` ("" = revoke) |
| POST | `/universes/{u}/streamers/{user}/recheck` | refresh community, Discord, TikTok and the game record now |
| DELETE | `/universes/{u}/streamers/{user}` | **confirm**. Revoke the in-game role, then forget the local metadata |
| GET | `/music/config` | speeds, gains, the group read from the API key, Roblox limits, missing tools |
| GET | `/music/tracks` | processed and uploaded tracks (`data/music/tracks.json`) |
| POST | `/music/process` | download + convert links (yt-dlp, ffmpeg). Uploads nothing |
| GET | `/music/jobs/{id}` | progress of a process / upload job |
| POST | `/music/jobs/{id}/cancel` | **confirm**. Stop a running job |
| POST | `/music/upload` | **confirm**. `{ids:[…]}` → Audio assets owned by the group |
| POST | `/music/tracks/{id}/refresh` | **confirm**. Re-read the moderation state |
| DELETE | `/music/tracks/{id}` | **confirm**. Forget the track and delete its local files |
| GET | `/music/preview/{id}` | the converted mp3, so the browser can play it before uploading |

### Streamer registry

- In-game role = Adonis creator rank (`Streamers` / `ContentCreators`). The dashboard never touches the Adonis data store:
  it writes `STREAMER_STORE` (default `HIHUStreamers_v1`, key = UserId, `{Role, Name, Source, By, At}`) and publishes
  `{"Op":"Sync","UserId":n}` on `STREAMER_TOPIC`. The game's `ServerStorage.ClimbSystem.Server.StreamerSync` applies it at once
  on the server that has the player, and on every join. The in-game TITLES panel writes the same record (Source "Panel").
- Requirements to register: Roblox account exists, member of the community (`STREAMER_GROUP_ID`), TikTok account found
  (oEmbed; private / unclear accounts need the admin's manual tick), member of the Discord server (`DISCORD_GUILD_ID`).
- The Discord bot is REST only and runs inside the backend: invite it, turn on **Server Members Intent**, set
  `DISCORD_BOT_TOKEN` + `DISCORD_GUILD_ID`. Every `STREAMER_TRACK_INTERVAL` (default 10m) it re-checks community + Discord
  membership of every streamer and writes leave / rejoin into the streamer's history (TikTok + game record once a day).

### Upload Music

Two steps, so nothing is published by accident:

1. **Process** — every link is downloaded with yt-dlp and re-encoded with ffmpeg as
   `asetrate=<sample rate × speed>,aresample=44100,volume=<gain>dB` → MP3 44.1 kHz stereo 192 kbps.
   `asetrate` (not `atempo`) makes the pitch rise with the speed, exactly like `Sound.PlaybackSpeed`.
   A result over Roblox's 7 minutes / 20 MB limit is split into ~294 s parts, and every part becomes
   its own track.
2. **Upload** — only the tracks picked in the UI become Audio assets, created with
   `creationContext.creator.groupId`, so they belong to the community. The group is the `groupIds`
   on the API key's `asset` scope (override with `MUSIC_GROUP_ID`). Roblox rejects an upload on
   behalf of another user (`403 PERMISSION_DENIED`), which is why assets are made for the group.

Links can be pasted as a numbered list, with bullets, comma separated, or bare (`youtu.be/…`);
numbering and `?si=…` are stripped and the same video counts once.

Requirements: `yt-dlp`, `ffmpeg` and `ffprobe` where the backend runs
(`YTDLP_PATH` / `FFMPEG_PATH` / `FFPROBE_PATH` when they are not on PATH). The page warns when
one is missing. Roblox also limits audio uploads by a monthly per-account quota.

Files live in `MUSIC_DIR` (default `data/music`): `raw/` (yt-dlp output, kept so a track can be
re-processed), `processed/` (the MP3 that gets uploaded) and `tracks.json`. Deleting a track in the
UI deletes its files; assets already uploaded stay on Roblox.

On the VPS the music feature needs one extra package: `apt-get install -y ffmpeg` (yt-dlp is
usually already at `/usr/local/bin/yt-dlp`). YouTube can refuse downloads from a datacenter IP:
if every link fails there with a "not a bot" message, process the links on the local machine and
only upload from the VPS.

### Backup format

`data/backups/<universe>/<YYYYMMDD-HHMMSS>/`:
- `manifest.json`
- one `<store>.ndjson` per data store, one entry per line: `{scope, key, revisionId, revisionCreateTime, users, attributes, value}`
- `ordered__<store>__<scope>.ndjson` for each store in `BACKUP_ORDERED`

A snapshot is written to `*.partial` first and renamed when complete. Only the newest `BACKUP_KEEP` snapshots per universe are kept.

Scheduled backups (`BACKUP_INTERVAL`) also keep the API key in use. Roblox auto-expires keys that are unused for 60 days.
