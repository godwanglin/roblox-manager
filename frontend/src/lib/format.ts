const nf = new Intl.NumberFormat("id-ID");

export const num = (n: number | undefined | null) => (n == null || Number.isNaN(n) ? "-" : nf.format(n));

export function bytes(n: number): string {
  if (n < 1024) return `${n} B`;
  if (n < 1024 * 1024) return `${(n / 1024).toLocaleString("id-ID", { maximumFractionDigits: 1 })} KB`;
  return `${(n / 1024 / 1024).toLocaleString("id-ID", { maximumFractionDigits: 1 })} MB`;
}

export function dateTime(s?: string): string {
  if (!s || s.startsWith("0001")) return "-";
  const d = new Date(s);
  if (Number.isNaN(d.getTime())) return s;
  return d.toLocaleString("id-ID", { day: "numeric", month: "short", year: "numeric", hour: "2-digit", minute: "2-digit" });
}

export function ago(s?: string): string {
  if (!s || s.startsWith("0001")) return "-";
  const d = new Date(s).getTime();
  if (Number.isNaN(d)) return s;
  const sec = Math.round((Date.now() - d) / 1000);
  if (sec < 60) return "baru saja";
  if (sec < 3600) return `${Math.floor(sec / 60)} menit lalu`;
  if (sec < 86400) return `${Math.floor(sec / 3600)} jam lalu`;
  if (sec < 86400 * 2) return "kemarin";
  if (sec < 86400 * 30) return `${Math.floor(sec / 86400)} hari lalu`;
  return dateTime(s);
}

// protobuf duration "86400s" -> "1 hari"
export function duration(s?: string): string {
  if (!s) return "Permanen";
  const n = parseInt(s, 10);
  if (!n) return s;
  if (n % 86400 === 0) return `${n / 86400} hari`;
  if (n % 3600 === 0) return `${n / 3600} jam`;
  if (n % 60 === 0) return `${n / 60} menit`;
  return `${n} detik`;
}

export function snapshotLabel(s: string): string {
  // 20261127-142457 (UTC) -> local readable
  const m = /^(\d{4})(\d{2})(\d{2})-(\d{2})(\d{2})(\d{2})$/.exec(s);
  if (!m) return s;
  return dateTime(new Date(Date.UTC(+m[1], +m[2] - 1, +m[3], +m[4], +m[5], +m[6])).toISOString());
}

export function pretty(v: unknown): string {
  try {
    return JSON.stringify(v, null, 2) ?? "null";
  } catch {
    return String(v);
  }
}

export function userIdOf(resource?: string): string {
  return resource?.split("/").pop() ?? "";
}

export function initials(name: string): string {
  const parts = name.replace(/[_-]+/g, " ").trim().split(/\s+/);
  return ((parts[0]?.[0] ?? "") + (parts[1]?.[0] ?? parts[0]?.[1] ?? "")).toUpperCase();
}

// seconds -> "2 j 14 m" / "35 m" / "40 d"
export function uptime(sec: number): string {
  sec = Math.max(0, Math.floor(sec));
  const d = Math.floor(sec / 86400), h = Math.floor((sec % 86400) / 3600), m = Math.floor((sec % 3600) / 60);
  if (d) return `${d} hr ${h} j`;
  if (h) return `${h} j ${m} m`;
  if (m) return `${m} m`;
  return `${sec} d`;
}
