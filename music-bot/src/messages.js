// Discord messages for Eclipse Music. Mentions are disabled everywhere so a song title
// or a command can never ping a member or a role.
import { ActionRowBuilder, ButtonBuilder, ButtonStyle, EmbedBuilder } from "discord.js";
import { formatTime } from "./sources.js";

const COLORS = { accent: 0x9674f5, danger: 0xe0857a, warning: 0xd9b26f, success: 0x7fb88a };
const SILENT = { parse: [] };

function clean(text, max = 256) {
  return String(text).replace(/[\\*_`~|[\]()>]/g, m => "\\" + m).slice(0, max);
}

export function notice(text, tone = "accent") {
  return { embeds: [new EmbedBuilder().setColor(COLORS[tone] ?? COLORS.accent).setDescription(text)], allowedMentions: SILENT };
}

export function controls(session) {
  const key = session.key();
  return new ActionRowBuilder().addComponents(
    new ButtonBuilder().setCustomId(`em:toggle:${key}`).setLabel(session.paused ? "Lanjutkan" : "Jeda").setStyle(ButtonStyle.Secondary),
    new ButtonBuilder().setCustomId(`em:skip:${key}`).setLabel("Lewati").setStyle(ButtonStyle.Secondary),
    new ButtonBuilder().setCustomId(`em:loop:${key}`).setLabel(session.loop ? "Ulangi: aktif" : "Ulangi").setStyle(session.loop ? ButtonStyle.Primary : ButtonStyle.Secondary),
    new ButtonBuilder().setCustomId(`em:auto:${key}`).setLabel(session.autoplay ? "Autoplay: aktif" : "Autoplay").setStyle(session.autoplay ? ButtonStyle.Primary : ButtonStyle.Secondary),
    new ButtonBuilder().setCustomId(`em:stop:${key}`).setLabel("Berhenti").setStyle(ButtonStyle.Danger),
  );
}

function shortDuration(sec) {
  const s = Math.max(0, Math.round(Number(sec) || 0));
  if (!s) return "-";
  const h = Math.floor(s / 3600), m = Math.floor((s % 3600) / 60), r = s % 60;
  return [h && `${h}h`, m && `${m}m`, (r || !(h || m)) && `${r}s`].filter(Boolean).join(" ");
}

export function nowPlaying(session, track) {
  const embed = new EmbedBuilder()
    .setColor(COLORS.accent)
    .setAuthor({ name: "Sedang diputar" })
    .setTitle(clean(track.title))
    .setURL(track.url)
    .addFields(
      { name: "Durasi", value: track.live ? "Live" : shortDuration(track.duration), inline: true },
      { name: "Diminta oleh", value: track.auto ? `Autoplay · dari <@${track.requesterId}>` : `<@${track.requesterId}>`, inline: true },
      { name: "Autoplay", value: session.autoplay ? (track.listId ? "Aktif · ikut playlist" : "Aktif · lagu mirip") : "Nonaktif", inline: true },
    )
    .setFooter({ text: `Eclipse Music${track.author ? " · " + track.author.slice(0, 80) : ""}` });
  if (track.thumbnail) embed.setThumbnail(track.thumbnail);
  return { embeds: [embed], components: [controls(session)], allowedMentions: SILENT };
}

export function queueView(session) {
  const lines = session.queue.slice(0, 10).map((t, i) => `\`${i + 1}.\` [${clean(t.title, 80)}](${t.url}) · ${t.live ? "Live" : formatTime(t.duration)}`);
  const more = session.queue.length > 10 ? `\n…dan ${session.queue.length - 10} lagu lagi` : "";
  const now = session.current ? `**Sekarang:** [${clean(session.current.title, 90)}](${session.current.url})\n\n` : "";
  return {
    embeds: [new EmbedBuilder().setColor(COLORS.accent).setTitle("Antrean").setDescription((now + (lines.join("\n") || "Antrean kosong.") + more).slice(0, 4000))],
    allowedMentions: SILENT,
  };
}

export function help(prefix) {
  const p = prefix;
  const rows = [
    ["**Pemutaran**", ""],
    [`${p}play <judul/link>`, "Putar lagu atau tambah ke antrean"],
    [`${p}pause`, "Jeda lagu"],
    [`${p}resume`, "Lanjutkan lagu"],
    [`${p}skip`, "Lewati lagu"],
    [`${p}stop`, "Hentikan musik dan kosongkan antrean"],
    [`${p}leave`, "Keluar dari voice channel"],
    ["**Antrean**", ""],
    [`${p}queue`, "Lihat antrean"],
    [`${p}remove <nomor>`, "Hapus lagu dari antrean"],
    [`${p}shuffle`, "Acak antrean"],
    [`${p}loop`, "Ulangi lagu yang diputar"],
    [`${p}autoplay`, "Putar terus dari playlist link atau lagu mirip"],
    ["**Lainnya**", ""],
    [`${p}nowplaying`, "Lagu yang sedang diputar"],
    [`${p}volume <1-100>`, "Atur volume"],
    [`${p}help`, "Daftar perintah"],
  ];
  const body = rows.map(([cmd, text]) => (text ? `\`${cmd}\` ${text}` : `\n${cmd}`)).join("\n").trim();
  return {
    embeds: [new EmbedBuilder().setColor(COLORS.accent).setTitle("Eclipse Music").setDescription(
      `${body}\n\nAlias: \`${p}p\` \`${p}r\` \`${p}s\` \`${p}dc\` \`${p}q\` \`${p}np\` \`${p}l\` \`${p}ap\` \`${p}vol\` \`${p}rm\` \`${p}h\`\nMasuk voice channel dulu sebelum memutar lagu.`,
    )],
    allowedMentions: SILENT,
  };
}
