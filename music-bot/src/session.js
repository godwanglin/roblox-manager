// One Session is one music bot in one voice channel: its queue, player and timers.
import {
  AudioPlayerStatus, NoSubscriberBehavior, StreamType, VoiceConnectionStatus,
  createAudioPlayer, createAudioResource, entersState, joinVoiceChannel,
} from "@discordjs/voice";
import { decode, listEntries } from "./sources.js";
import { nowPlaying, notice } from "./messages.js";

export const MAX_QUEUE = 100;
const MAX_AUTO_FAILURES = 5;
const HISTORY = 200;
// Start downloading the next song this many seconds before the current one ends, and throw
// away a download that waited too long (a paused song) because YouTube may have closed it.
const PRELOAD_LEAD = 30;
const PRELOAD_MAX_AGE = 120_000;

export class Session {
  constructor({ env, client, guild, voiceChannel, textChannelId, settings, log, onClose }) {
    this.env = env;
    this.client = client;
    this.guild = guild;
    this.voiceChannelId = voiceChannel.id;
    this.textChannelId = textChannelId;
    this.settings = settings;
    this.volume = settings.volume;
    this.log = log;
    this.onClose = onClose;
    this.queue = [];
    this.current = null;
    this.loop = false;
    // Autoplay keeps going until someone stops it: it follows the list in the link, then
    // YouTube's Mix of the song that just played.
    this.autoplay = false;
    this.autoFailures = 0;
    this.history = [];
    this.last = null;
    // upcoming is the autoplay song picked in advance while `from` plays; preload is the next
    // song's audio, already downloading.
    this.upcoming = null;
    this.fetching = false;
    this.preload = null;
    this.closed = false;
    this.generation = 0;
    this.offset = 0;
    this.ffmpeg = null;
    this.resource = null;
    this.idleTimer = null;
    this.aloneTimer = null;
    this.ticker = setInterval(() => this.tick(), 1_000);
    this.player = createAudioPlayer({ behaviors: { noSubscriber: NoSubscriberBehavior.Pause } });
    // Only a track that finished by itself moves the queue. A skipped or stopped track has
    // already been replaced (this.resource changed), so its end is ignored.
    this.player.on("stateChange", (before, after) => {
      if (after.status === AudioPlayerStatus.Idle && before.status !== AudioPlayerStatus.Idle && before.resource && before.resource === this.resource) {
        this.finished();
      }
    });
    this.player.on("error", e => {
      this.log(`audio error in ${guild.id}: ${e.message}`);
    });
    // group keeps the voice connections of different bots in one server apart
    this.connection = joinVoiceChannel({
      channelId: voiceChannel.id, guildId: guild.id, adapterCreator: guild.voiceAdapterCreator,
      selfDeaf: true, group: client.user.id,
    });
    this.connection.subscribe(this.player);
    this.connection.on(VoiceConnectionStatus.Disconnected, async () => {
      try {
        // Moving the bot between channels passes through Disconnected briefly.
        await Promise.race([
          entersState(this.connection, VoiceConnectionStatus.Signalling, 5_000),
          entersState(this.connection, VoiceConnectionStatus.Connecting, 5_000),
        ]);
      } catch {
        this.destroy("Bot terputus dari voice channel.");
      }
    });
    this.connection.on(VoiceConnectionStatus.Destroyed, () => this.destroy());
  }

  async ready() {
    await entersState(this.connection, VoiceConnectionStatus.Ready, 20_000);
  }

  key() {
    return `${this.client.user.id}:${this.guild.id}`;
  }

  get busy() {
    return !!this.current || this.queue.length > 0;
  }

  // toggleAutoplay returns the new state. Turning it on while nothing plays continues
  // right away from the last song.
  toggleAutoplay() {
    this.autoplay = !this.autoplay;
    this.autoFailures = 0;
    if (this.autoplay && !this.current && !this.queue.length && this.last) this.autoNext(this.last);
    return this.autoplay;
  }

  position() {
    return this.offset + (this.resource ? this.resource.playbackDuration / 1000 : 0);
  }

  async send(payload) {
    const channel = this.client.channels.cache.get(this.textChannelId);
    if (!channel?.isTextBased()) return null;
    try {
      return await channel.send(payload);
    } catch (e) {
      this.log(`cannot send to ${this.textChannelId}: ${e.code ?? e.message}`);
      return null;
    }
  }

  enqueue(track) {
    if (this.queue.length >= MAX_QUEUE) return -1;
    this.queue.push(track);
    this.clearIdle();
    if (!this.current) this.advance();
    return this.current ? this.queue.length : 0;
  }

  // advance plays the next track: the same one when loop is on, otherwise the queue head.
  advance({ skip = false } = {}) {
    if (this.closed) return;
    const repeat = this.loop && this.current && !skip;
    const track = repeat ? this.current : this.queue.shift();
    const last = this.current ?? this.last;
    this.stopDecoder();
    this.player.stop(true);
    if (!track) {
      this.current = null;
      const up = this.upcoming;
      this.upcoming = null;
      if (this.autoplay && last && up?.from === last && up.track) this.start(up.track, 0, true);
      else if (this.autoplay && last) this.autoNext(last);
      else this.startIdle();
      return;
    }
    this.start(track, 0, !repeat);
  }

  // autoNext picks the next song for autoplay. A newer action (play, skip, stop) bumps the
  // generation, which discards this pick.
  async autoNext(last) {
    const generation = ++this.generation;
    this.clearIdle();
    try {
      const next = await this.pickAuto(last);
      if (generation !== this.generation || this.closed || this.current || !this.autoplay) return;
      if (!next) {
        this.autoplay = false;
        await this.send(notice("Autoplay berhenti karena tidak menemukan lagu lanjutan.", "warning"));
        this.startIdle();
        return;
      }
      this.start(next, 0, true);
    } catch (e) {
      if (generation !== this.generation || this.closed) return;
      this.log(`autoplay failed in ${this.guild.id}: ${e.message}`);
      this.autoFailures++;
      if (this.autoFailures >= MAX_AUTO_FAILURES) {
        this.autoplay = false;
        await this.send(notice("Autoplay dimatikan karena lagu lanjutan terus gagal diambil.", "danger"));
        this.startIdle();
        return;
      }
      setTimeout(() => generation === this.generation && !this.current && this.autoplay && this.autoNext(last), 3_000);
    }
  }

  async pickAuto(last) {
    if (!last.videoId) throw new Error("autoplay needs a YouTube song");
    const fresh = e => e.videoId !== last.videoId && !this.history.includes(e.videoId);
    const make = (e, listId) => ({ ...e, listId, requesterId: last.requesterId, auto: true });
    // A list from the link keeps its order and stays attached to the next song.
    if (last.listId) {
      const entries = await listEntries(this.env, last.videoId, last.listId);
      const at = entries.findIndex(e => e.videoId === last.videoId);
      const next = entries.slice(at + 1).find(fresh);
      if (next) return make(next, last.listId);
    }
    // No list, or the list ran out: songs related to the last one.
    const mix = await listEntries(this.env, last.videoId, `RD${last.videoId}`);
    const next = mix.find(fresh) ?? mix.find(e => e.videoId !== last.videoId);
    return next ? make(next, "") : null;
  }

  // tick runs every second: it picks the next autoplay song early, and starts downloading
  // the next song shortly before the current one ends.
  tick() {
    const cur = this.current;
    if (this.closed || !cur) return;
    if (this.autoplay && !this.loop && !this.queue.length && this.upcoming?.from !== cur && !this.fetching) {
      this.prefetchAuto(cur);
    }
    const next = this.loop ? null : this.queue[0] ?? (this.autoplay && this.upcoming?.from === cur ? this.upcoming.track : null);
    const p = this.preload;
    if (p && (p.track !== next || p.dead || Date.now() - p.at > PRELOAD_MAX_AGE)) this.dropPreload();
    if (!next || this.preload || cur.live || !cur.duration || next.live) return;
    if (cur.duration - this.position() > PRELOAD_LEAD) return;
    const ffmpeg = decode(this.env, next.url);
    const preload = { track: next, ffmpeg, at: Date.now(), dead: false };
    ffmpeg.onExit(code => { if (code && ffmpeg.received === 0) preload.dead = true; });
    this.preload = preload;
  }

  async prefetchAuto(from) {
    this.fetching = true;
    let track = null;
    try {
      track = await this.pickAuto(from);
    } catch (e) {
      this.log(`autoplay prefetch failed in ${this.guild.id}: ${e.message}`);
    } finally {
      this.fetching = false;
    }
    // A failed or empty pick is kept too: autoNext retries it when the song ends.
    if (!this.closed && this.current === from) this.upcoming = { from, track };
  }

  // takePreload hands over the downloaded audio of track, or null when there is none.
  takePreload(track) {
    const p = this.preload;
    this.preload = null;
    if (p && p.track === track && !p.dead && Date.now() - p.at <= PRELOAD_MAX_AGE) return p.ffmpeg;
    p?.ffmpeg.kill();
    return null;
  }

  dropPreload() {
    this.preload?.ffmpeg.kill();
    this.preload = null;
  }

  async start(track, seek, announce, attempt = 1) {
    const generation = ++this.generation;
    this.current = track;
    this.last = track;
    if (track.videoId && attempt === 1) {
      this.history = [...this.history.filter(id => id !== track.videoId), track.videoId].slice(-HISTORY);
    }
    this.offset = seek;
    this.clearIdle();
    try {
      if (generation !== this.generation || this.closed) return;
      const ffmpeg = (!seek && attempt === 1 && this.takePreload(track)) || decode(this.env, track.url);
      const startedAt = Date.now();
      ffmpeg.onExit(code => {
        if (code && generation === this.generation && !this.closed) {
          this.log(`decoder exited ${code} in ${this.guild.id} (attempt ${attempt}, ${ffmpeg.received} bytes): ${ffmpeg.errorTail}`);
        }
      });
      this.attempt = { track, attempt, startedAt, ffmpeg };
      const resource = createAudioResource(ffmpeg.stdout, { inputType: StreamType.Raw, inlineVolume: true, metadata: track });
      resource.volume.setVolume(this.volume / 100);
      this.ffmpeg = ffmpeg;
      this.resource = resource;
      this.player.play(resource);
      if (track.auto) this.autoFailures = 0;
      if (announce) await this.send(nowPlaying(this, track));
    } catch (e) {
      if (generation !== this.generation || this.closed) return;
      this.log(`track failed in ${this.guild.id}: ${e.message}`);
      await this.send(notice(`Gagal memutar **${track.title}**. ${e.message} Lanjut ke lagu berikutnya.`, "danger"));
      this.current = this.loop ? null : this.current;
      this.advance({ skip: true });
    }
  }

  // finished runs when the current audio ended by itself. An audio that ended without any
  // downloaded data never played: retry it once, then report it and move on.
  finished() {
    const a = this.attempt;
    if (a && a.ffmpeg === this.ffmpeg && a.ffmpeg.received === 0 && Date.now() - a.startedAt < 15_000) {
      if (a.attempt < 2) {
        this.stopDecoder();
        this.start(a.track, 0, false, a.attempt + 1);
        return;
      }
      this.send(notice(`Audio **${a.track.title}** gagal diambil. Lanjut ke lagu berikutnya.`, "danger"));
      if (a.track.auto) this.autoFailures++;
      if (this.autoFailures >= MAX_AUTO_FAILURES) {
        this.autoplay = false;
        this.send(notice("Autoplay dimatikan karena lagu lanjutan terus gagal diambil.", "danger"));
      }
      this.advance({ skip: true });
      return;
    }
    this.advance();
  }

  stopDecoder() {
    if (this.ffmpeg) {
      this.ffmpeg.kill();
      this.ffmpeg = null;
    }
    this.resource = null;
  }

  skip() {
    if (!this.current) return false;
    this.generation++;
    this.advance({ skip: true });
    return true;
  }

  stop() {
    this.queue = [];
    this.loop = false;
    this.autoplay = false;
    this.upcoming = null;
    this.dropPreload();
    this.generation++;
    this.current = null;
    this.player.stop(true);
    this.stopDecoder();
    this.startIdle();
  }

  pause() {
    return this.player.pause(true);
  }

  resume() {
    return this.player.unpause();
  }

  get paused() {
    return this.player.state.status === AudioPlayerStatus.Paused || this.player.state.status === AudioPlayerStatus.AutoPaused;
  }

  setVolume(v) {
    this.volume = v;
    this.resource?.volume?.setVolume(v / 100);
  }

  shuffle() {
    for (let i = this.queue.length - 1; i > 0; i--) {
      const j = Math.floor(Math.random() * (i + 1));
      [this.queue[i], this.queue[j]] = [this.queue[j], this.queue[i]];
    }
  }

  remove(position) {
    if (position < 1 || position > this.queue.length) return null;
    return this.queue.splice(position - 1, 1)[0];
  }

  startIdle() {
    this.clearIdle();
    this.idleTimer = setTimeout(() => {
      this.send(notice(`Keluar dari voice karena tidak ada lagu selama ${this.settings.idleMinutes} menit.`));
      this.destroy();
    }, this.settings.idleMinutes * 60_000);
  }

  clearIdle() {
    clearTimeout(this.idleTimer);
    this.idleTimer = null;
  }

  // listeners counts people in the bot's voice channel, ignoring bots.
  listeners() {
    const channel = this.guild.channels.cache.get(this.voiceChannelId);
    return channel?.members?.filter(m => !m.user.bot).size ?? 0;
  }

  checkAlone() {
    if (this.listeners() > 0) {
      clearTimeout(this.aloneTimer);
      this.aloneTimer = null;
      return;
    }
    if (this.aloneTimer) return;
    this.aloneTimer = setTimeout(() => {
      if (this.listeners() > 0) return;
      this.send(notice(`Keluar dari voice karena tidak ada pendengar selama ${this.settings.idleMinutes} menit.`));
      this.destroy();
    }, this.settings.idleMinutes * 60_000);
  }

  destroy(reason) {
    if (this.closed) return;
    this.closed = true;
    this.generation++;
    clearTimeout(this.idleTimer);
    clearTimeout(this.aloneTimer);
    clearInterval(this.ticker);
    this.dropPreload();
    this.queue = [];
    this.current = null;
    this.player.stop(true);
    this.stopDecoder();
    if (reason) this.send(notice(reason, "warning"));
    if (this.connection.state.status !== VoiceConnectionStatus.Destroyed) this.connection.destroy();
    this.onClose(this);
  }
}
