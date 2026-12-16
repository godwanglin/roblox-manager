// Manager runs every enabled music bot. All bots in a server see the same command, so the
// first one to receive it handles it and picks which bot plays: the bot already in the
// member's voice channel, otherwise the first free bot that may join that channel.
import { Client, Events, GatewayIntentBits, PermissionFlagsBits } from "discord.js";
import { parseCommand, parseQuery, parseVolume } from "./commands.js";
import { controls, help, notice, nowPlaying, queueView } from "./messages.js";
import { Session } from "./session.js";
import { isLink, resolveTrack } from "./sources.js";

const VOICE = [PermissionFlagsBits.ViewChannel, PermissionFlagsBits.Connect, PermissionFlagsBits.Speak];
const TEXT = [PermissionFlagsBits.ViewChannel, PermissionFlagsBits.SendMessages, PermissionFlagsBits.EmbedLinks];
const SILENT = { parse: [] };

export class Manager {
  constructor({ env, log }) {
    this.env = env;
    this.log = log;
    this.bots = new Map(); // slot id -> { slot, client, ready, error }
    this.sessions = new Map(); // `${botUserId}:${guildId}` -> Session
    this.handled = new Map(); // message id -> time, so one command runs once
    this.config = { bots: [], settingsFor: () => ({ prefix: "!", volume: 70, idleMinutes: 3 }) };
    this.cooldown = new Map(); // member id -> time
  }

  // sync starts new or changed bots and stops removed or disabled ones.
  async sync(config) {
    this.config = config;
    const wanted = new Map();
    for (const slot of config.bots) {
      if (!slot.enabled) continue;
      if (slot.source === "warden") {
        this.log(`slot ${slot.id} uses the Eclipse Warden token and is skipped by the player`);
        continue;
      }
      if (slot.token) wanted.set(slot.id, slot);
    }
    for (const [id, bot] of this.bots) {
      const next = wanted.get(id);
      if (!next || next.token !== bot.slot.token) await this.stopBot(id);
      else bot.slot = next;
    }
    for (const [id, slot] of wanted) if (!this.bots.has(id)) this.startBot(slot);
  }

  startBot(slot) {
    const client = new Client({
      intents: [GatewayIntentBits.Guilds, GatewayIntentBits.GuildMessages, GatewayIntentBits.MessageContent, GatewayIntentBits.GuildVoiceStates],
      allowedMentions: SILENT,
    });
    const bot = { slot, client, ready: false, error: "" };
    this.bots.set(slot.id, bot);
    client.once(Events.ClientReady, c => {
      bot.ready = true;
      bot.error = "";
      this.log(`${c.user.tag} online in ${c.guilds.cache.size} server(s)`);
    });
    client.on(Events.MessageCreate, msg => this.onMessage(client, msg).catch(e => this.log(`command failed: ${e.stack ?? e}`)));
    client.on(Events.InteractionCreate, i => this.onButton(i).catch(e => this.log(`button failed: ${e.stack ?? e}`)));
    client.on(Events.VoiceStateUpdate, (before, after) => this.onVoice(client, before, after));
    client.on(Events.Error, e => this.log(`client error (${slot.id}): ${e.message}`));
    client.login(slot.token).catch(e => {
      bot.error = /token/i.test(e.message) ? "Token ditolak Discord." : /intent/i.test(e.message) ? "Message Content Intent belum aktif." : "Gagal login.";
      this.log(`bot ${slot.id} cannot log in: ${bot.error}`);
    });
  }

  async stopBot(id) {
    const bot = this.bots.get(id);
    if (!bot) return;
    for (const s of [...this.sessions.values()]) if (s.client === bot.client) s.destroy("Bot musik dimatikan dari dashboard.");
    this.bots.delete(id);
    await bot.client.destroy();
  }

  async shutdown() {
    for (const s of [...this.sessions.values()]) s.destroy();
    for (const id of [...this.bots.keys()]) await this.stopBot(id);
  }

  firstTime(id) {
    const now = Date.now();
    if (this.handled.has(id)) return false;
    this.handled.set(id, now);
    if (this.handled.size > 500) for (const [k, t] of this.handled) if (now - t > 60_000) this.handled.delete(k);
    return true;
  }

  readyClients() {
    return [...this.bots.values()].filter(b => b.ready && b.client.user).map(b => b.client);
  }

  sessionIn(voiceChannelId) {
    for (const s of this.sessions.values()) if (s.voiceChannelId === voiceChannelId) return s;
    return null;
  }

  // freeBot returns a bot that has joined the guild, has no session there and may join channel.
  freeBot(guildId, channelId) {
    let missing = false;
    for (const client of this.readyClients()) {
      const guild = client.guilds.cache.get(guildId);
      if (!guild || this.sessions.has(`${client.user.id}:${guildId}`)) continue;
      const channel = guild.channels.cache.get(channelId);
      const me = guild.members.me;
      if (channel && me && channel.permissionsFor(me)?.has(VOICE)) return { client, guild, channel };
      missing = true;
    }
    return { missing };
  }

  async reply(msg, client, payload) {
    const channel = client.channels.cache.get(msg.channelId);
    const me = channel?.guild?.members.me;
    const body = { ...payload, allowedMentions: SILENT, reply: { messageReference: msg.id, failIfNotExists: false } };
    try {
      if (channel && me && channel.permissionsFor(me)?.has(TEXT)) return await channel.send(body);
      return await msg.reply({ ...payload, allowedMentions: SILENT });
    } catch (e) {
      this.log(`reply failed in ${msg.channelId}: ${e.code ?? e.message}`);
      return null;
    }
  }

  async onMessage(client, msg) {
    if (msg.author.bot || !msg.inGuild()) return;
    const settings = this.config.settingsFor(msg.guildId);
    const cmd = parseCommand(msg.content, settings.prefix);
    if (!cmd || !this.firstTime(msg.id)) return;
    const say = (text, tone) => this.reply(msg, client, notice(text, tone));
    if (cmd.name === "help") return this.reply(msg, client, help(settings.prefix));

    const last = this.cooldown.get(msg.author.id) ?? 0;
    if (Date.now() - last < 1500) return;
    this.cooldown.set(msg.author.id, Date.now());

    const voice = msg.member?.voice?.channel;
    if (!voice) return say("Masuk ke voice channel dulu, lalu ulangi perintahnya.", "warning");
    let session = this.sessionIn(voice.id);
    const via = session?.client ?? client;
    const tell = (text, tone) => this.reply(msg, via, notice(text, tone));

    if (cmd.name === "play") {
      const query = parseQuery(cmd.args);
      if (!query) return tell(`Tulis judul atau link. Contoh: \`${settings.prefix}play Hindia Evaluasi\``, "warning");
      if (isLink(query) && !/^https:\/\//i.test(query)) return tell("Gunakan link https.", "warning");
      if (!session) {
        const free = this.freeBot(msg.guildId, voice.id);
        if (!free.client) {
          return say(free.missing
            ? "Bot musik tidak punya izin masuk ke voice channel ini. Beri izin View Channel, Connect dan Speak."
            : "Semua bot musik sedang dipakai di voice lain. Tambah bot di dashboard atau tunggu sebentar.", "warning");
        }
        session = new Session({
          env: this.env, client: free.client, guild: free.guild, voiceChannel: free.channel, textChannelId: msg.channelId,
          settings, log: this.log, onClose: s => this.sessions.get(s.key()) === s && this.sessions.delete(s.key()),
        });
        this.sessions.set(session.key(), session);
        try {
          await session.ready();
        } catch {
          session.destroy();
          return say("Gagal masuk ke voice channel. Coba lagi sebentar.", "danger");
        }
        session.checkAlone();
      }
      const searching = await this.reply(msg, session.client, notice(`Mencari **${query.slice(0, 100).replace(/[*_`~|]/g, "")}**...`));
      let track;
      try {
        track = await resolveTrack(this.env, query);
      } catch (e) {
        const text = `Lagu tidak bisa diputar. ${e.message}`;
        if (searching) await searching.edit(notice(text, "danger")).catch(() => {});
        else await this.reply(msg, session.client, notice(text, "danger"));
        if (!session.busy) session.startIdle();
        return;
      }
      track.requesterId = msg.author.id;
      const position = session.enqueue(track);
      const text = position < 0 ? "Antrean penuh. Maksimal 100 lagu."
        : position === 0 ? `Memutar **${track.title.replace(/[*_`~|]/g, "")}**.`
          : `Ditambahkan ke antrean nomor ${position}: **${track.title.replace(/[*_`~|]/g, "")}**.`;
      if (searching) await searching.edit(notice(text, position < 0 ? "warning" : "success")).catch(() => {});
      return;
    }

    if (!session) return say("Tidak ada musik di voice channel kamu.", "warning");
    switch (cmd.name) {
      case "pause": return tell(session.pause() ? "Musik dijeda." : "Musik sudah dijeda atau belum diputar.");
      case "resume": return tell(session.resume() ? "Musik dilanjutkan." : "Musik tidak sedang dijeda.");
      case "skip": return tell(session.skip() ? "Lagu dilewati." : "Tidak ada lagu yang diputar.");
      case "stop": session.stop(); return tell("Musik dihentikan dan antrean dikosongkan.");
      case "leave": await tell("Sampai jumpa."); session.destroy(); return;
      case "queue": return this.reply(msg, via, queueView(session));
      case "nowplaying": return session.current ? this.reply(msg, via, nowPlaying(session, session.current)) : tell("Tidak ada lagu yang diputar.");
      case "loop": session.loop = !session.loop; return tell(session.loop ? "Ulangi lagu aktif." : "Ulangi lagu nonaktif.");
      case "autoplay":
        return tell(session.toggleAutoplay()
          ? "Autoplay aktif. Musik jalan terus: ikut playlist di link, lalu lagu yang mirip. Matikan dengan autoplay lagi atau stop."
          : "Autoplay nonaktif.");
      case "shuffle":
        if (session.queue.length < 2) return tell("Antrean butuh minimal 2 lagu.", "warning");
        session.shuffle(); return tell("Antrean diacak.");
      case "volume": {
        if (!cmd.args) return tell(`Volume sekarang ${session.volume}%.`);
        const v = parseVolume(cmd.args);
        if (v === null) return tell("Volume harus 1 sampai 100.", "warning");
        session.setVolume(v); return tell(`Volume diatur ke ${v}%.`);
      }
      case "remove": {
        const n = Number.parseInt(cmd.args, 10);
        const removed = Number.isInteger(n) ? session.remove(n) : null;
        return removed ? tell(`Dihapus dari antrean: **${removed.title.replace(/[*_`~|]/g, "")}**.`) : tell("Nomor antrean tidak ditemukan. Lihat dengan queue.", "warning");
      }
    }
  }

  async onButton(i) {
    if (!i.isButton() || !i.customId.startsWith("em:")) return;
    // customId is em:<action>:<botUserId>:<guildId>
    const parts = i.customId.split(":");
    const action = parts[1];
    const key = parts.slice(2).join(":");
    const session = this.sessions.get(key);
    if (!session || session.client !== i.client) return i.reply({ content: "Sesi musik ini sudah berakhir.", ephemeral: true });
    if (i.member?.voice?.channelId !== session.voiceChannelId) return i.reply({ content: "Masuk ke voice channel yang sama untuk mengontrol musik.", ephemeral: true });
    switch (action) {
      case "toggle": session.paused ? session.resume() : session.pause(); break;
      case "skip": session.skip(); break;
      case "loop": session.loop = !session.loop; break;
      case "auto": session.toggleAutoplay(); break;
      case "stop": session.stop(); break;
      default: return;
    }
    // Ended sessions keep their old message, so only refresh controls while a song is on.
    if (session.current && action !== "skip") await i.update({ components: [controls(session)] });
    else await i.update({ components: [] });
  }

  onVoice(client, before, after) {
    for (const id of [before.channelId, after.channelId]) {
      const session = id && this.sessionIn(id);
      if (session && session.client === client) session.checkAlone();
    }
    // The bot itself was moved: follow the new channel. It was kicked: end the session.
    if (after.id === client.user?.id) {
      const session = this.sessions.get(`${client.user.id}:${after.guild.id}`);
      if (!session) return;
      if (!after.channelId) session.destroy();
      else session.voiceChannelId = after.channelId;
    }
  }

  status() {
    return [...this.bots.values()].map(b => ({
      id: b.slot.id,
      userId: b.client.user?.id ?? b.slot.userId,
      online: b.ready,
      error: b.error,
      sessions: [...this.sessions.values()].filter(s => s.client === b.client).map(s => ({
        guildId: s.guild.id, channelId: s.voiceChannelId, title: s.current?.title ?? "", queue: s.queue.length, paused: s.paused,
      })),
    }));
  }
}
