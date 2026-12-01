import { useState } from "react";
import { Megaphone, RotateCw, Send } from "lucide-react";
import { api, ApiError } from "../lib/api";
import { gameName, useApp } from "../lib/app";
import { useLocalState } from "../lib/hooks";
import { Alert, Card, Field, ICON, PageHead, Segmented, Spinner } from "../components/ui";
import { ScopeHint } from "./Servers";

const MAX_ANN = 200;

export function Live() {
  const { universe, toast, confirm } = useApp();
  const u = universe?.id ?? "";
  const name = gameName(universe);

  // global announcement (game Announcer, topic SkyfallAnnounce)
  const [text, setText] = useState("");
  const [dur, setDur] = useState<"5" | "10" | "15">("10");
  const [theme, setTheme] = useState<"1" | "2">("1");
  const [announcing, setAnnouncing] = useState(false);
  const [scopeErr, setScopeErr] = useState(false);
  const annLen = [...text.trim()].length;

  // raw MessagingService message (other topics)
  const [topic, setTopic] = useLocalState("hihu.dashboard.topic", "Announcement");
  const [message, setMessage] = useState("");
  const [sending, setSending] = useState(false);
  const size = new TextEncoder().encode(message).length;

  const [restarting, setRestarting] = useState(false);

  const fail = (e: unknown) => {
    if (e instanceof ApiError && e.status === 403) setScopeErr(true);
    toast((e as Error).message, "danger");
  };

  const announce = async () => {
    const ok = await confirm({
      title: "Kirim pengumuman ke semua server?",
      body: (
        <div className="space-y-2">
          <p>Semua pemain {name} di semua server melihat kartu GLOBAL ANNOUNCEMENT dari "Developer" selama {dur} detik:</p>
          <p className="rounded-control bg-canvas p-3 text-fg">{text.trim()}</p>
        </div>
      ),
      confirmLabel: "Kirim pengumuman",
    });
    if (!ok) return;
    setAnnouncing(true);
    try {
      await api(`/universes/${u}/announce`, { method: "POST", body: { text: text.trim(), duration: Number(dur), theme: Number(theme) }, confirm: true });
      toast("Pengumuman terkirim ke semua server.");
      setText("");
    } catch (e) {
      fail(e);
    } finally {
      setAnnouncing(false);
    }
  };

  const send = async () => {
    const ok = await confirm({
      title: "Kirim pesan mentah ke semua server?",
      body: <p>Pesan dikirim ke topik <span className="font-medium text-fg">{topic}</span>. Hanya berguna kalau ada script game yang subscribe ke topik itu.</p>,
      confirmLabel: "Kirim pesan",
    });
    if (!ok) return;
    setSending(true);
    try {
      await api(`/universes/${u}/message`, { method: "POST", body: { topic: topic.trim(), message }, confirm: true });
      toast("Pesan terkirim ke server live.");
      setMessage("");
    } catch (e) {
      fail(e);
    } finally {
      setSending(false);
    }
  };

  const restart = async () => {
    const ok = await confirm({
      title: `Restart semua server ${name} lewat Roblox?`,
      body: <p>Ini restart bawaan Roblox: server versi lama langsung dimatikan tanpa hitung mundur dari game. Untuk restart yang lebih halus (simpan data, pindah otomatis), pakai halaman Server & pemain.</p>,
      confirmLabel: "Restart server",
      danger: true,
      typeToConfirm: "restart",
    });
    if (!ok) return;
    setRestarting(true);
    try {
      await api(`/universes/${u}/restart`, { method: "POST", confirm: true });
      toast("Perintah restart dikirim.");
    } catch (e) {
      fail(e);
    } finally {
      setRestarting(false);
    }
  };

  return (
    <>
      <PageHead title="Pengumuman" sub={`Kirim pengumuman ke semua server ${name} yang sedang jalan.`} />
      {scopeErr && <div className="mb-4"><ScopeHint error="Roblox menolak mengirim pesan ke server (izin messaging belum ada)." /></div>}

      <div className="grid grid-cols-[minmax(0,3fr)_minmax(0,2fr)] gap-4 max-xl:grid-cols-1">
        <Card title="Pengumuman global" sub="Tampil sebagai kartu GLOBAL ANNOUNCEMENT di semua server, sama seperti dari panel admin.">
          <div className="space-y-4">
            <Field label="Pesan" htmlFor="ann-text" hint={<span className={annLen > MAX_ANN ? "text-danger" : ""}>{annLen} / {MAX_ANN} karakter. Baris baru jadi spasi.</span>}>
              <textarea id="ann-text" className="textarea min-h-28" placeholder="Event summit double dimulai 10 menit lagi." value={text} onChange={(e) => setText(e.target.value)} />
            </Field>
            <div className="flex flex-wrap gap-6">
              <Field label="Durasi">
                <Segmented value={dur} onChange={setDur} options={[{ value: "5", label: "5 detik" }, { value: "10", label: "10 detik" }, { value: "15", label: "15 detik" }]} />
              </Field>
              <Field label="Tema kartu">
                <Segmented value={theme} onChange={setTheme} options={[{ value: "1", label: "Tema 1" }, { value: "2", label: "Tema 2" }]} />
              </Field>
            </div>
            <div className="flex justify-end">
              <button className="btn btn-primary" disabled={announcing || !u || !annLen || annLen > MAX_ANN} onClick={announce}>
                {announcing ? <Spinner /> : <Megaphone className="size-4" {...ICON} />}Kirim pengumuman
              </button>
            </div>
          </div>
        </Card>

        <div className="space-y-4">
          <Card title="Restart bawaan Roblox" sub="Sama seperti Restart servers di Creator Hub.">
            <div className="space-y-4">
              <Alert tone="warning" title="Lebih halus lewat Server & pemain">
                Restart dari game menyimpan data dulu dan memindahkan pemain otomatis. Pakai yang ini hanya kalau game tidak merespons.
              </Alert>
              <div className="flex justify-end">
                <button className="btn btn-danger" disabled={restarting || !u} onClick={restart}>
                  {restarting ? <Spinner /> : <RotateCw className="size-4" {...ICON} />}Restart server
                </button>
              </div>
            </div>
          </Card>

          <Card title="Pesan mentah" sub="Untuk developer: kirim teks ke topik MessagingService lain.">
            <div className="space-y-4">
              <Field label="Topik" htmlFor="live-topic">
                <input id="live-topic" className="input" maxLength={80} value={topic} onChange={(e) => setTopic(e.target.value)} />
              </Field>
              <Field label="Pesan" htmlFor="live-msg" hint={<span className={size > 1024 ? "text-danger" : ""}>{size} / 1024 byte</span>}>
                <textarea id="live-msg" className="textarea min-h-20" value={message} onChange={(e) => setMessage(e.target.value)} />
              </Field>
              <div className="flex justify-end">
                <button className="btn btn-ghost" disabled={sending || !u || !topic.trim() || !message.trim() || size > 1024} onClick={send}>
                  {sending ? <Spinner /> : <Send className="size-4" {...ICON} />}Kirim pesan
                </button>
              </div>
            </div>
          </Card>
        </div>
      </div>
    </>
  );
}
