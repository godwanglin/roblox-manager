// Command names and aliases. Unknown words return null so other bots that share the
// prefix are left alone.
const ALIASES = {
  play: "play", p: "play",
  pause: "pause",
  resume: "resume", r: "resume",
  skip: "skip", s: "skip",
  stop: "stop",
  leave: "leave", dc: "leave",
  queue: "queue", q: "queue",
  nowplaying: "nowplaying", np: "nowplaying",
  loop: "loop", l: "loop",
  shuffle: "shuffle",
  volume: "volume", vol: "volume",
  remove: "remove", rm: "remove",
  autoplay: "autoplay", ap: "autoplay",
  help: "help", h: "help",
};

export function parseCommand(content, prefix) {
  if (typeof content !== "string" || !prefix || !content.startsWith(prefix)) return null;
  const rest = content.slice(prefix.length).trim();
  const match = /^(\S+)\s*([\s\S]*)$/.exec(rest);
  if (!match) return null;
  const name = ALIASES[match[1].toLowerCase()];
  if (!name) return null;
  return { name, args: match[2].trim() };
}

// parseVolume accepts 1-100, with or without a percent sign.
export function parseVolume(text) {
  const m = /^(\d{1,3})%?$/.exec(text.trim());
  if (!m) return null;
  const v = Number(m[1]);
  return v >= 1 && v <= 100 ? v : null;
}

// parseQuery strips the angle brackets Discord users put around links to hide previews.
export function parseQuery(text) {
  const q = text.trim().replace(/^<(https?:\/\/[^>]+)>$/i, "$1");
  return q.length > 300 ? q.slice(0, 300) : q;
}
