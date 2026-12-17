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
| GET / PUT | `/discord/music` | `?guildId` reads bot checks and that server's settings. PUT needs **confirm** `{revision,guildId,settings}`. |
| POST | `/discord/music/bots` | **confirm** `{revision,source}`: warden reference or token with a write-only bot token. |
| PUT / DELETE | `/discord/music/bots/{id}` | **confirm** revision and (PUT only) enabled. |
| DELETE | `/discord/guilds/{guild}/bots/{bot}` | **confirm** Leave one server as `warden` or a music bot record ID. Keeps bot configuration. |
| GET | `/discord/guilds` | Bot memberships, guild-level channel permissions and Discord OAuth2 invite URL |
| GET | `/discord/apps?guildId=…` | Channel links, revision, bot and member event status, greeting previews |
| PUT | `/discord/admin-call` | **confirm**. Send `{guildId,revision,channels,minutes,tickets:{staffId,categoryId,categoryName,moveChannel,limit,archive}}`. Empty category ID creates a private category on first use. Empty channels disconnects. Cooldown is 1–1440 minutes, active limit 1–10 per member. Staff bypass cooldown. New tickets ping the selected staff role only inside the private channel. |
| GET | `/discord/tickets?guildId=…` | Staff options and ticket history. Use `list=1` for the Ticket sidebar page at `/discord/ticket`, `chat=<channelId>` for the last 100 messages of an active ticket or `transcript=<channelId>` for a closed ticket. Keep the private data directory protected. Transcripts contain message text and attachment links, not copies of files. |
| POST | `/discord/tickets/{channelId}?guildId=…` | **confirm**. Send `{action}` with `claim` or `close`. Use `{action:"reply",text}` for dashboard-claimed private tickets. Replies are sent as Eclipse Warden with notifications for mentions disabled. Close locks the channel and writes the transcript before deletion or staff-only archival. Message Content access is required for member text. |
| PUT | `/discord/access-gate` | **confirm**. Send `{guildId,revision,config:{enabled,all,roles,except}}` with role and channel IDs. Any uses native Discord role overrides. All synchronizes a separate pass role. Get Roles stays exempt. The gateway watches new channels and reconciles every 90 seconds. Private channels are skipped. |
| GET | `/discord/role-cards?guildId=…` | Eligible Discord roles below the bot, excluding managed and privileged roles. Saved cards are in `apps.rolePanel` on the Apps endpoint. |
| POST | `/discord/member-roles?guildId=…` | **confirm**. Create a member role with no additional permissions. Body `{name}`. |
| PUT | `/discord/role-cards?guildId=…` | **confirm**. Submit `{revision,channelId,enabled,cards}`. Each ordered card has `title,description,color,image,multiple,buttons`. The buttons field stores reaction mappings. Each option has `roleId,label,emoji` (Unicode or guild emoji markup). Up to 10 cards and 20 distinct roles per card. Publishing requires a connected gateway. React to add a role, remove the reaction to drop it. The bot requires Add Reactions and Read Message History. Existing member roles do not create reactions. The multiple field is retained for compatibility. Disabling keeps the supplied draft and removes previous panel messages without revoking roles. |
| PUT | `/discord/apps/{app}` | **confirm**. `claim`, `live`, `welcome`, `goodbye`, `boosters` or `invite`. Body `{guildId,channelId,enabled,revision}`. Pause with enabled false, unlink with an empty channel ID and enabled false. A stale revision returns 409. |
| POST | `/discord/apps/{app}/test` | **confirm**. Send a mention-free welcome, goodbye or booster sample to the saved active channel. Body `{guildId,revision}`. |
| POST | `/streamers/bot/setup` | **confirm**. Refresh registration panels linked in Discord Apps. Never creates channels. |
| GET | `/discord/channels` | `?guildId` selects a server the bot has joined. Add `accessFor=<channelID>` for current overwrites and selectable guild roles. |
| PUT / DELETE | `/discord/channels/{id}` | **confirm**. Send `{guildId,before:{name,parent_id,accessVersion}}` and for PUT include `name,parent_id`. Optional `access` accepts public, private, readonly, default or roles with `roles:[{id,readOnly}]`. An empty parent removes the category. Reject stale changes, deletion of linked channels, and nonempty categories. |
| POST | `/discord/channels` | **confirm**. `{guildId, name, type, parent_id?}` creates text (0), voice (2) or category (4). Rechecks bot membership, View Channel and Manage Channels before writing. |
| GET | `/streamers/config` | group, Discord bot state (never the token), store + topic names. Lists every Discord server the bot joined (`discord.guilds`). Streamer checks search all of them and keep the server where the member was found. |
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

### Discord

`/discord/music` configures up to ten bots shared by all servers. Settings are per server, and the server list joins Eclipse Warden's servers with every music bot's. Invite links preselect the chosen server but keep the picker enabled. Warden is a test reference only and the player skips it. Other bot credentials are stored unencrypted in `data/music_bots.json` (0600 on Linux); restrict data and backup access. Use HTTPS or localhost only. Preview saves locally.

Open `/discord` to select a server, copy the invite link, preview Unicode emoji names and create channels.

Discord streamer applications use `minSummits` as the automatic approval threshold (minimum 100, including older settings below 100). Lower counts and inconclusive summit or TikTok checks go to admin review. Automatic approval rechecks eligibility, keeps an existing supported game role or grants Streamers. Public profile checks do not prove account ownership.

Creating Verified Streamer through member-roles saves its ID in that installation's guild settings. Get Roles excludes this role. Manual streamer approvals grant it in the registration guild after the decision is saved. Grant failures return a warning. Local Discord preview only queues registrations. Automatic approvals also grant it in STREAMER_ACCESS_GUILD. Existing records do not receive a retroactive role grant.
The dashboard can manage channels across all servers that grant the bot access. Only share dashboard access with trusted admins.
The visible page refreshes memberships every 15 seconds and on focus. The browser remembers the selected server.
Invitations require approval in Discord. Open `/discord/apps` to link registration, TikTok notifications, welcome and goodbye independently.
Welcome and goodbye use Server Members Intent on the gateway and ignore bot accounts. Removals include kicks and bans.
Server Boosters listens for Discord boost system messages (types 8–11) with the Guild Messages intent.
Enable boost notifications in Discord and give Warden access to the system channel. The Apps destination
can differ from that channel. Each distinct notification triggers one thank-you, including repeat supporters.
Allow Attach Files for the eclipse banners. Linking sends no greeting. Local REST can send confirmed tests only.
Only new members can be pinged by their own welcome. Sample greetings use a non-pinging placeholder.
The invite app creates a permanent invite and checks every five minutes while running, including in local REST mode.
After Discord confirms an unknown invite, the bot replaces the link in the original panel. Pause before deliberately revoking.
Pausing, moving or disconnecting does not revoke old codes. Keep only one active manager per server.
Both can share a text or announcement channel. The bot needs View Channel, Send Messages and Embed Links.
Registration additionally requires Read Message History. Live alerts require Mention Everyone and ping @everyone.
The channel-management invite alone may not grant all these permissions.

Links persist by guild and channel ID in `data/discord_state.json`. There is no primary guild: every server
is configured on its own in Discord Apps. Pausing keeps the destination.
Unlinking never deletes a channel. Old registration panels are retired when moved or disabled.
Membership checks stay in the recorded guild. Only unbound records use the cross-server lookup.
For the streamer universe, leaving the configured STREAMER_ACCESS_GUILD (Eclipse Ascenders by default)
suspends new LIVE announcements and revokes the game role. The gateway and tracker verify membership
via Discord REST. A newer join time also identifies a missed departure. Rejoining requires a fresh
Discord claim. Discord errors never count as departures. Failed game writes retry on the next check.
All linked guilds share the configured streamer universe. Each enabled live destination receives future
sessions from that registry. Local preview reads local state, which can differ from the VPS.

For local Discord management, build the frontend and run `go run ./cmd/discord-preview` from `backend/`.
Open http://127.0.0.1:5189/discord and sign in with the local dashboard token.
Confirmed channel and category edits change Discord directly and are audited locally.
The channel list refreshes every 10 seconds while visible and when the tab regains focus.
Browser simulations are ignored. Confirmed Apps changes persist in local discord_state.json and publish or update the real registration panel. VPS connections are separate.
By default the preview runs without a gateway. For a separate test guild only, run
`go run ./cmd/discord-preview -gateway-guild GUILD_ID` after stopping the REST preview.
This starts a gateway restricted to that guild and a local LIVE watcher without pings.
Use only when no other process handles that guild. Enable Server Members Intent in the
Discord Developer Portal for welcome and goodbye. If Discord refuses member events,
the local gateway checks application flags every 30 seconds and reconnects after approval.
Local registrations
are queued without automatic in-game grants. No Roblox backup scheduler runs here.
Stop the preview with Ctrl+C.
Categories start empty. Right-click a channel or select its options menu to edit or delete it.
Channel access presets are available on creation, edit and right-click. Read-only keeps existing visibility,
blocks chat and thread writes, and on voice channels blocks speaking and streaming. Private removes
explicit view grants for other members and roles. Administrators bypass channel restrictions.
Eclipse Warden retains panel access. Resetting access replaces custom rules with the target category's
rules or clears them at server level. Renaming alone keeps existing rules. Editing permissions requires Manage Roles.
Use the category menu to add a channel. Production writes require confirmation and are audited.

### Streamer Panel login

Production only. Configure the same dedicated random `STREAMER_PANEL_SECRET` (at least 32 random bytes encoded as hex) on both backends. Never expose it to the web bundle or reuse a Discord token. Only one dashboard should publish access. Without this setting the integration stays off. Run both backends in the same network namespace. Warden calls only `http://127.0.0.1:18787` for sync and ticket issuance, with no public fallback. StreamerPanel binds this dedicated listener only when its secret is configured. Do not proxy or expose port 18787. The web listener returns 404 for `/api/warden/*`. The browser uses https://streamer.devnuby.id for login and `POST /api/auth/discord` for redemption.

In Discord Apps, configure Streamer Panel separately for each server. Choose a login channel, a member role or server administrators, the `/panel` switch and a 30–300 second lifetime (default 60). Channel visibility is managed separately. Login hints use the active registration channel of the same guild. Pausing or unlinking disables login and revokes managed sessions at the next sync. Existing manually posted cards need to be connected once. Sync reuses the saved message or looks for a Warden login button in the last 50 messages of the chosen channel.

The production worker pushes the approved active roster for enabled panel guilds to `POST /api/warden/sync` on changes and every minute. This is a full list, including eligible previous approvals. Removed claims invalidate managed sessions. The panel denies managed sessions after five minutes without updates. Active manual and legacy registrations in the configured membership guild also qualify with a linked Discord member and a valid join date. Standalone logins require explicit migration after checking the Roblox ID, TikTok and Discord binding. Migrated password sessions remain independent. Admin accounts are excluded unless an operator explicitly pins the panel account, Discord ID, guild, Roblox ID and approved claim in the private database. The API cannot add these bindings. Fresh Discord approvals renew the claim only for the same pinned account, guild, Discord ID and Roblox ID. Renewal invalidates the previous ticket and session. Owner Discord sessions expire within one hour and require a current sync lease. Password login remains independent. Resolve username, Roblox ID or TikTok conflicts manually. A public username check does not establish account ownership.

The guild command `/panel` and button `streamer:panel:v1` require the configured Verified Streamer role and a valid registration. Both use private Discord responses. The server requests a single-use ticket with the configured lifetime from `POST /api/warden/ticket`. Opening the link and confirming on the website redeems it via `POST /api/auth/discord`. Do not log ticket values, cookies or authorization headers.

### Eclipse Music player

`music-bot/` is a separate Node.js service (discord.js + @discordjs/voice, which supports Discord's current voice encryption and DAVE). The Go backend stays dependency free and only reads its status.

- Start: double-click `Start-Music.bat` (installs packages on first run), or `cd music-bot; npm ci; npm start`. Needs Node 22.12+, `yt-dlp` and `ffmpeg` (`YTDLP_PATH` / `FFMPEG_PATH`).
- It reads `.env` and `data/music_bots.json`, reloads within 5 seconds when the dashboard changes bots or settings, and writes `data/music_status.json` every 10 seconds. The dashboard shows the player as stopped when that heartbeat is older than 45 seconds.
- Run it on one machine only. `data/music_player.lock` blocks a second copy on the same machine, not on another machine.
- Commands (default prefix `!`, per server): play/p, pause, resume/r, skip/s, stop, leave/dc, queue/q, nowplaying/np, loop/l, shuffle, volume/vol, remove/rm, autoplay/ap, help/h. Autoplay runs until someone stops it: it follows the `list=` of the link, then YouTube's Mix of the last song, skipping songs played in the session. Five failed autoplay songs in a row turn it off. Any text channel the bot can read works; the bot joins the caller's voice channel.
- Several bots: a command is handled once. The bot already in the caller's voice channel answers; otherwise the first free bot that may connect joins.
- YouTube may refuse datacenter IPs, so the player is meant to run on a home connection for now.
- Tests: `cd music-bot; npm test`.

### Streamer registry

- In-game role = Adonis creator rank (`Streamers` / `ContentCreators`). The dashboard never touches the Adonis data store:
  it writes `STREAMER_STORE` (default `HIHUStreamers_v1`, key = UserId, `{Role, Name, Source, By, At}`) and publishes
  `{"Op":"Sync","UserId":n}` on `STREAMER_TOPIC`. The game's `ServerStorage.ClimbSystem.Server.StreamerSync` applies it at once
  on the server that has the player, and on every join. The in-game TITLES panel writes the same record (Source "Panel").
- Requirements to register: Roblox account exists, member of the community (`STREAMER_GROUP_ID`), TikTok account found
  (oEmbed; private / unclear accounts need the admin's manual tick), member of any Discord server the bot joined.
- The Discord bot is REST only and runs inside the backend: invite it, turn on **Server Members Intent**, set
  `DISCORD_BOT_TOKEN`. Every `STREAMER_TRACK_INTERVAL` (default 10m) it re-checks community + Discord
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
