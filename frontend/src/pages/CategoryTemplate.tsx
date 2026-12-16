const frame = /^── ° (.*?) ° ──$/u;

export function categoryTitle(name: string) {
  return frame.exec(name.trim())?.[1]?.trim();
}

export function formatCategory(name: string, prefix = "") {
  const title = categoryTitle(name) ?? name.trim();
  return title ? `── ° ${prefix}${title.toUpperCase()} ° ──` : "";
}

export function CategoryTemplate({ checked, onChange, disabled }: {
  checked: boolean; onChange: (checked: boolean) => void; disabled?: boolean;
}) {
  return <label className="flex items-center gap-2 text-sm">
    <input type="checkbox" className="size-4 accent-accent" checked={checked}
      disabled={disabled} onChange={e => onChange(e.target.checked)} />
    Gunakan format ── ° NAMA ° ──
  </label>;
}
