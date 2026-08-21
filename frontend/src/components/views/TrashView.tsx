import { useEffect, useState } from "react";
import {
    DiscardTrashItem,
    EmptyTrash,
    ListTrash,
    RestoreTrashItem,
} from "../../../wailsjs/go/main/App";
import { main } from "../../../wailsjs/go/models";
import {
    ITEM_GLYPH,
    ITEM_LABEL,
    isItemKind,
    restoreItem,
    trashItem,
} from "../../trashitems";

interface Props {
    project: main.Project;
}

const DOC_GLYPH: Record<string, string> = {
    scene: "◇",
    character: "☻",
    codex: "❡",
    chapter: "§",
};

function glyph(kind: string): string {
    return isItemKind(kind) ? ITEM_GLYPH[kind] : DOC_GLYPH[kind] ?? "§";
}

function kindLabel(kind: string): string {
    return isItemKind(kind) ? ITEM_LABEL[kind] : kind;
}

// Deleted-at is stored as RFC3339; show it in the reader's own locale.
function when(stamp: string): string {
    const d = new Date(stamp);
    if (Number.isNaN(d.getTime())) return "";
    const today = new Date();
    const sameDay = d.toDateString() === today.toDateString();
    return sameDay
        ? d.toLocaleTimeString(undefined, { hour: "numeric", minute: "2-digit" })
        : d.toLocaleDateString(undefined, { month: "short", day: "numeric" });
}

export default function TrashView({ project }: Props) {
    const [items, setItems] = useState<main.TrashItem[]>([]);
    const [confirming, setConfirming] = useState(false);
    const [error, setError] = useState("");

    function load() {
        ListTrash(project.path)
            .then(setItems)
            .catch((err) => setError(String(err)));
    }

    useEffect(load, [project.path]);

    async function restore(item: main.TrashItem) {
        setError("");
        try {
            const result = await RestoreTrashItem(project.path, item.id);
            // Documents are already back on disk; pieces of a document come
            // back as JSON for us to slot into their parent.
            if (isItemKind(result.kind)) {
                const kind = result.kind;
                try {
                    await restoreItem(project.path, kind, result.content);
                } catch (err) {
                    // Putting it back failed, so don't let it vanish from the
                    // trash — file it again exactly as it was.
                    await trashItem(project.path, kind, item.title, JSON.parse(result.content));
                    throw err;
                }
            }
            load();
        } catch (err) {
            setError(String(err instanceof Error ? err.message : err));
            load();
        }
    }

    async function discard(id: string) {
        setError("");
        try {
            await DiscardTrashItem(project.path, id);
            load();
        } catch (err) {
            setError(String(err));
        }
    }

    async function empty() {
        setError("");
        try {
            await EmptyTrash(project.path);
            setConfirming(false);
            load();
        } catch (err) {
            setError(String(err));
        }
    }

    return (
        <>
            <h2>Trash</h2>
            <p className="subtitle">
                Anything you delete — chapters, characters, story points, sticky notes, map
                pins — waits here until you empty it. Kept inside the project folder, so it
                survives closing the app.
            </p>
            {error && <p className="subtitle save-status error">{error}</p>}
            {items.length === 0 ? (
                <div className="placeholder">The trash is empty.</div>
            ) : (
                <>
                    <ul className="file-list">
                        {items.map((item) => (
                            <li key={item.id}>
                                <span>
                                    <span className="doc-glyph">{glyph(item.kind)} </span>
                                    {item.title}
                                </span>
                                <span className="trash-row-end">
                                    <span className="meta">
                                        {kindLabel(item.kind)}
                                        {item.filename ? ` · ${item.filename}` : ""}
                                        {when(item.deletedAt) ? ` · ${when(item.deletedAt)}` : ""}
                                    </span>
                                    <button onClick={() => restore(item)}>Restore</button>
                                    <button
                                        className="doc-trash"
                                        title="Delete permanently"
                                        onClick={() => discard(item.id)}
                                    >
                                        ✕
                                    </button>
                                </span>
                            </li>
                        ))}
                    </ul>
                    {confirming ? (
                        <div className="trash-confirm">
                            <span>
                                Permanently delete {items.length} item
                                {items.length === 1 ? "" : "s"}?
                            </span>
                            <button className="primary" onClick={empty}>
                                Empty Trash
                            </button>
                            <button onClick={() => setConfirming(false)}>Cancel</button>
                        </div>
                    ) : (
                        <button onClick={() => setConfirming(true)}>Empty Trash…</button>
                    )}
                </>
            )}
        </>
    );
}
