import { useEffect, useState } from "react";
import { OpenURL, SupportURL, Tip, TipProducts } from "../../wailsjs/go/main/App";
import { main } from "../../wailsjs/go/models";

// The quiet "support" item at the foot of the sidebar. The direct download
// links to Ko-fi; the App Store build (which may not link out to payments)
// opens its in-app tips in place. Each build returns only its own, so at most
// one applies — and if neither does, nothing shows.
export default function SupportTip() {
    const [url, setUrl] = useState("");
    const [tips, setTips] = useState<main.TipProduct[]>([]);
    const [open, setOpen] = useState(false);
    const [busy, setBusy] = useState(false);
    const [msg, setMsg] = useState("");

    useEffect(() => {
        SupportURL().then(setUrl).catch(() => setUrl(""));
        TipProducts().then(setTips).catch(() => setTips([]));
    }, []);

    if (!url && tips.length === 0) return null;

    async function tip(id: string) {
        setBusy(true);
        setMsg("");
        try {
            if (await Tip(id)) setMsg("Thank you — that means a lot. ☕");
        } catch (err) {
            setMsg(String(err));
        } finally {
            setBusy(false);
        }
    }

    return (
        <div className="support-tip">
            <button
                type="button"
                className="support-tip-toggle"
                onClick={() => (url ? OpenURL(url) : setOpen((v) => !v))}
            >
                ☕ Support Author’s Workshop
            </button>
            {open && (
                <div className="support-tip-panel">
                    <p>It’s free. If it helps your writing, you can leave a tip.</p>
                    {tips.map((t) => (
                        <button key={t.id} type="button" disabled={busy} onClick={() => tip(t.id)}>
                            {t.title} · {t.price}
                        </button>
                    ))}
                    {msg && <p>{msg}</p>}
                </div>
            )}
        </div>
    );
}
