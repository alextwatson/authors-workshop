import { useEffect, useState } from "react";
import { AddBetaReader, BetaReaders, RemoveBetaReader } from "../../../wailsjs/go/main/App";
import { ClipboardSetText } from "../../../wailsjs/runtime/runtime";
import { main } from "../../../wailsjs/go/models";

// Share a book that's backed up to GitHub with beta readers (beta.go). Each
// reader gets a personal link holding their own read-only key; removing them
// deletes that key. A link can only be shown once, when the reader is added.

export default function BetaReadersSettings({ projectPath }: { projectPath: string }) {
    const [readers, setReaders] = useState<main.BetaReader[]>([]);
    const [name, setName] = useState("");
    const [added, setAdded] = useState<main.BetaReader | null>(null);
    const [copied, setCopied] = useState(false);
    const [busy, setBusy] = useState(false);
    const [error, setError] = useState("");

    useEffect(() => {
        let cancelled = false;
        BetaReaders(projectPath)
            .then((list) => {
                if (!cancelled) setReaders(list);
            })
            .catch((err) => {
                if (!cancelled) setError(String(err));
            });
        return () => {
            cancelled = true;
        };
    }, [projectPath]);

    async function add() {
        setBusy(true);
        setError("");
        try {
            const r = await AddBetaReader(projectPath, name);
            setReaders((list) => [...list, r]);
            setAdded(r);
            setCopied(false);
            setName("");
        } catch (err) {
            setError(String(err));
        } finally {
            setBusy(false);
        }
    }

    async function remove(r: main.BetaReader) {
        setBusy(true);
        setError("");
        try {
            await RemoveBetaReader(projectPath, r.id);
            setReaders((list) => list.filter((x) => x.id !== r.id));
            if (added?.id === r.id) setAdded(null);
        } catch (err) {
            setError(String(err));
        } finally {
            setBusy(false);
        }
    }

    function copy(link: string) {
        ClipboardSetText(link).then(() => setCopied(true));
    }

    return (
        <>
            <div className="settings-subhead">Beta readers</div>
            <p className="subtitle">
                Share this book with readers you trust. Each one gets a personal link to read it
                in Author's Workshop on their iPhone or Mac. They see what you’ve backed up to
                GitHub, only the chapters, and can’t change anything.
            </p>

            {readers.length > 0 && (
                <ul className="beta-readers">
                    {readers.map((r) => (
                        <li key={r.id}>
                            <span>{r.name}</span>
                            <button type="button" className="linklike" disabled={busy} onClick={() => remove(r)}>
                                Remove
                            </button>
                        </li>
                    ))}
                </ul>
            )}

            {added && (
                <div className="git-banner ok git-code-prompt">
                    <span>
                        Send this link to <strong>{added.name}</strong>. It’s shown only once. If it’s
                        lost, remove {added.name} and add them again.
                    </span>
                    <code className="beta-link">{added.link}</code>
                    <button type="button" onClick={() => copy(added.link)}>
                        {copied ? "Copied" : "Copy link"}
                    </button>
                </div>
            )}

            <label>
                Reader’s name
                <input
                    value={name}
                    placeholder="e.g. Sam"
                    disabled={busy}
                    onChange={(e) => setName(e.target.value)}
                    onKeyDown={(e) => {
                        if (e.key === "Enter" && name.trim()) add();
                    }}
                />
            </label>
            <div className="export-buttons">
                <button type="button" disabled={busy || !name.trim()} onClick={add}>
                    Share with reader
                </button>
            </div>
            {error && <div className="save-status error">{error}</div>}
        </>
    );
}
