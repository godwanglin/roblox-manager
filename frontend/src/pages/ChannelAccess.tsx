import { Field } from "../components/ui";

export type Access = "" | "default" | "readonly" | "private";

export function accessHint(mode: Access, voice: boolean, edit = false) {
  switch (mode) {
    case "": return "Izin kanal saat ini tetap berlaku, termasuk saat pindah kategori.";
    case "default": return edit
      ? "Izin khusus kanal akan diganti dengan izin kategori tujuan atau server. Kanal privat bisa terbuka."
      : "Ikuti izin kategori tujuan atau server.";
    case "private": return "Hanya pemilik, administrator, dan Eclipse Warden yang bisa melihat kanal ini. Izin lihat khusus akan dicabut.";
    case "readonly": return (voice
      ? "Anggota tidak bisa berbicara, menyiarkan video, atau menulis di obrolan."
      : "Anggota tidak bisa mengirim pesan, membuat utas, atau membalas utas.") +
      " Akses lihat tetap. Izin tulis khusus dicabut kecuali untuk Eclipse Warden. Administrator tetap bisa menulis.";
  }
}

export function ChannelAccess({ value, onChange, voice, edit = false, disabled }: {
  value: Access; onChange: (mode: Access) => void; voice: boolean; edit?: boolean; disabled?: boolean;
}) {
  const id = edit ? "edit-access" : "create-access";
  return <Field label="Akses kanal" htmlFor={id} hint={accessHint(value, voice, edit)}>
    <select id={id} className="input" disabled={disabled} value={value}
      onChange={e => onChange(e.target.value as Access)}>
      {edit && <option value="">Pertahankan izin saat ini</option>}
      <option value="default">Default · Ikuti kategori atau server</option>
      <option value="readonly">{voice ? "Hanya dengar" : "Hanya baca"}</option>
      <option value="private">Privat</option>
    </select>
  </Field>;
}
