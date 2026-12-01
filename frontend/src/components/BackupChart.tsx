import { useEffect, useRef, useState } from "react";
import type { Snapshot } from "../lib/api";
import { num, snapshotLabel } from "../lib/format";

// Entries per backup as a smooth line + soft area (accent), with a hover tooltip.
export function BackupChart({ snaps }: { snaps: Snapshot[] }) {
  const wrap = useRef<HTMLDivElement>(null);
  const [w, setW] = useState(600);
  const [hover, setHover] = useState<number | null>(null);
  const H = 240;

  useEffect(() => {
    const el = wrap.current;
    if (!el) return;
    const ro = new ResizeObserver(() => setW(el.clientWidth));
    ro.observe(el);
    setW(el.clientWidth);
    return () => ro.disconnect();
  }, []);

  const pad = { l: 48, r: 10, t: 12, b: 26 };
  const vals = snaps.map((s) => s.totalEntries);
  const max = Math.max(1, ...vals) * 1.15;
  const n = snaps.length;
  const x = (i: number) => (n === 1 ? (pad.l + w - pad.r) / 2 : pad.l + (i / (n - 1)) * (w - pad.l - pad.r));
  const y = (v: number) => pad.t + (1 - v / max) * (H - pad.t - pad.b);
  const pts = vals.map((v, i) => [x(i), y(v)] as const);

  const path = pts.length > 1 ? smooth(pts) : "";
  const area = pts.length > 1 ? `${path} L${x(n - 1)},${H - pad.b} L${x(0)},${H - pad.b} Z` : "";
  const ticks = [0, 1, 2, 3, 4].map((i) => (max / 4) * i);
  const step = Math.max(1, Math.ceil(n / 6));

  const onMove = (e: React.MouseEvent<SVGRectElement>) => {
    const r = e.currentTarget.getBoundingClientRect();
    const rel = (e.clientX - r.left) / r.width;
    setHover(Math.max(0, Math.min(n - 1, Math.round(rel * (n - 1)))));
  };

  return (
    <div ref={wrap} className="relative h-[240px]">
      <svg viewBox={`0 0 ${w} ${H}`} className="block h-full w-full overflow-visible">
        <defs>
          <linearGradient id="bkFill" x1="0" x2="0" y1="0" y2="1">
            <stop offset="0" stopColor="var(--accent)" stopOpacity="0.22" />
            <stop offset="1" stopColor="var(--accent)" stopOpacity="0" />
          </linearGradient>
        </defs>
        {ticks.map((v, i) => (
          <g key={i}>
            <line x1={pad.l} x2={w - pad.r} y1={y(v)} y2={y(v)} stroke="var(--grid)" />
            <text x={pad.l - 10} y={y(v) + 4} textAnchor="end" fill="var(--fg-subtle)" fontSize="11">{compact(v)}</text>
          </g>
        ))}
        {snaps.map((s, i) => (i % step === 0 || i === n - 1) && (
          <text key={s.snapshot} x={x(i)} y={H - 6} textAnchor="middle" fill="var(--fg-subtle)" fontSize="11">
            {snapshotLabel(s.snapshot).split(",")[0]}
          </text>
        ))}
        {area && <path d={area} fill="url(#bkFill)" />}
        {path && <path d={path} fill="none" stroke="var(--accent)" strokeWidth="2.2" />}
        {n === 1 && <circle cx={pts[0][0]} cy={pts[0][1]} r="4.5" fill="var(--accent)" />}
        {hover != null && (
          <>
            <line x1={x(hover)} x2={x(hover)} y1={pad.t} y2={H - pad.b} stroke="var(--line-strong)" />
            <circle cx={x(hover)} cy={y(vals[hover])} r="4.5" fill="var(--accent)" stroke="var(--surface)" strokeWidth="2" />
          </>
        )}
        <rect x={pad.l} y={0} width={Math.max(0, w - pad.l - pad.r)} height={H} fill="transparent" onMouseMove={onMove} onMouseLeave={() => setHover(null)} />
      </svg>
      {hover != null && (
        <div
          className="pointer-events-none absolute -translate-x-1/2 -translate-y-[110%] rounded-control border border-line-strong bg-popover px-2.5 py-2 text-xs whitespace-nowrap"
          style={{ left: x(hover), top: y(vals[hover]) }}
        >
          <span className="text-fg-subtle">{snapshotLabel(snaps[hover].snapshot)}</span>
          <b className="block text-sm font-medium text-fg">{num(vals[hover])} entry</b>
          <span className="text-fg-subtle">{snaps[hover].totalErrors ? `${num(snaps[hover].totalErrors)} error` : "Tanpa error"}</span>
        </div>
      )}
    </div>
  );
}

function compact(v: number): string {
  if (v >= 1e6) return (v / 1e6).toLocaleString("id-ID", { maximumFractionDigits: 1 }) + " jt";
  if (v >= 1e3) return (v / 1e3).toLocaleString("id-ID", { maximumFractionDigits: 1 }) + " rb";
  return Math.round(v).toString();
}

function smooth(pts: readonly (readonly [number, number])[]): string {
  let d = `M${pts[0][0]},${pts[0][1]}`;
  for (let i = 0; i < pts.length - 1; i++) {
    const [x0, y0] = pts[i - 1] ?? pts[i];
    const [x1, y1] = pts[i];
    const [x2, y2] = pts[i + 1];
    const [x3, y3] = pts[i + 2] ?? pts[i + 1];
    d += ` C${x1 + (x2 - x0) / 6},${y1 + (y2 - y0) / 6} ${x2 - (x3 - x1) / 6},${y2 - (y3 - y1) / 6} ${x2},${y2}`;
  }
  return d;
}
