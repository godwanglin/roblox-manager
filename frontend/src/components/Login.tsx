import { useState } from "react";
import { LogIn } from "lucide-react";
import { api, setToken } from "../lib/api";
import { Alert, Field, ICON, Spinner } from "./ui";

export function Login({ onDone }: { onDone: () => void }) {
  const [value, setValue] = useState("");
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<string | null>(null);

  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    setBusy(true);
    setErr(null);
    setToken(value.trim());
    try {
      await api("/key");
      onDone();
    } catch (e) {
      setToken("");
      setErr((e as Error).message);
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className="grid min-h-screen place-items-center p-4">
      <form onSubmit={submit} className="card w-full max-w-sm">
        <div className="mb-5 flex items-center gap-2.5">
          <div className="grid size-[30px] place-items-center rounded-control bg-accent font-serif text-[17px] font-medium text-fg-inverse">H</div>
          <span className="font-serif text-lg font-medium">HIHU Dashboard</span>
        </div>
        <h1 className="text-[17px] font-medium">Masuk ke dashboard</h1>
        <p className="mt-1 mb-5 text-fg-muted">Pakai DASHBOARD_TOKEN dari file .env di folder CustomDashboard.</p>
        <div className="space-y-4">
          <Field label="Token dashboard" htmlFor="token">
            <input id="token" type="password" autoComplete="current-password" className="input" value={value} onChange={(e) => setValue(e.target.value)} autoFocus />
          </Field>
          {err && <Alert title="Gagal masuk">{err}</Alert>}
          <button className="btn btn-primary w-full" disabled={busy || !value.trim()}>{busy ? <Spinner /> : <LogIn className="size-4" {...ICON} />}Masuk</button>
        </div>
      </form>
    </div>
  );
}
