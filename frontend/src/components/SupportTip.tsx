import { useEffect, useState } from "react";
import { HasTips, OpenURL, SupportURL, Tip, TipProducts } from "../../wailsjs/go/main/App";
import { main } from "../../wailsjs/go/models";

// The quiet "support" item at the foot of the sidebar. The direct download
// links to Ko-fi; the App Store build (which may not link out to payments)
// opens its in-app tips in place. Each build offers only its own, so at most
// one applies — and if neither does, nothing shows. The App Store build always
// shows the item and asks the store for tips each time it opens, so a slow or
// failed first load never hides it.
export default function SupportTip() {
    const [url, setUrl] = useState("");
    const [hasTips, setHasTips] = useState(false);
    const [tips, setTips] = useState<main.TipProduct[]>([]);
    const [loading, setLoading] = useState(false);
    const [open, setOpen] = useState(false);
    const [busy, setBusy] = useState(false);
    const [msg, setMsg] = useState("");

    useEffect(() => {
        SupportURL().then(setUrl).catch(() => setUrl(""));
        HasTips().then(setHasTips).catch(() => setHasTips(false));
    }, []);

    if (!url && !hasTips) return null;

    async function loadTips() {
        setLoading(true);
        try {
            setTips(await TipProducts());
        } catch {
            setTips([]);
        } finally {
            setLoading(false);
        }
    }

    function toggle() {
        if (url) {
            OpenURL(url);
            return;
        }
        if (!open) {
            setMsg("");
            loadTips();
        }
        setOpen(!open);
    }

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
            <button type="button" className="support-tip-toggle" onClick={toggle}>
                ☕ Support Author’s Workshop
            </button>
            {open && (
                <div className="support-tip-panel">
                    <p>It’s free. If it helps your writing, you can leave a tip.</p>
                    {loading && tips.length === 0 && <p>Loading tips…</p>}
                    {!loading && tips.length === 0 && (
                        <p>Tips aren’t available right now — please try again later.</p>
                    )}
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
