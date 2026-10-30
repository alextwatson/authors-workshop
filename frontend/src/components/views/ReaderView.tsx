import { Fragment, useEffect, useRef, useState } from "react";
import { ListChapters, ListParts, ReadChapter, UpdateSharedBook } from "../../../wailsjs/go/main/App";
import { main } from "../../../wailsjs/go/models";
import { parseDoc } from "../DocEditor";

// A beta reader's copy of someone else's book (beta.go): the chapters only,
// read-only. It fetches the author's latest backup on opening, whenever the
// window comes back to the front, and on request, and marks chapters that are
// new or have changed since the reader last opened them.

// Which version of each chapter was last read, per book, in localStorage.
const MARKERS_KEY = "readMarkers";

type Markers = Record<string, Record<string, string>>;

function loadMarkers(): Markers {
    try {
        return JSON.parse(localStorage.getItem(MARKERS_KEY) || "{}");
    } catch {
        return {};
    }
}

// A short fingerprint of a chapter's text (FNV-1a), enough to notice a change.
function digest(text: string): string {
    let h = 0x811c9dc5;
    for (let i = 0; i < text.length; i++) {
        h ^= text.charCodeAt(i);
        h = Math.imul(h, 0x01000193);
    }
    return (h >>> 0).toString(16);
}

interface Chapter {
    info: main.ChapterInfo;
    content: string;
}

export default function ReaderView({ project, onClose }: { project: main.Project; onClose: () => void }) {
    const [chapters, setChapters] = useState<Chapter[]>([]);
    const [parts, setParts] = useState<main.ManuscriptPart[]>([]);
    const [active, setActive] = useState<string | null>(null);
    const [markers, setMarkers] = useState<Markers>(loadMarkers);
    const [updating, setUpdating] = useState(false);
    const [error, setError] = useState("");
    const [loaded, setLoaded] = useState(false);
    const updatingRef = useRef(false);

    async function refresh() {
        if (updatingRef.current) return;
        updatingRef.current = true;
        setUpdating(true);
        try {
            await UpdateSharedBook(project.path);
            setError("");
        } catch (err) {
            // Offline or no longer shared: say so, but keep showing what's here.
            setError(String(err));
        }
        try {
            const [list, partList] = await Promise.all([ListChapters(project.path), ListParts(project.path)]);
            const withText = await Promise.all(
                list.map(async (info) => ({ info, content: await ReadChapter(project.path, info.filename) }))
            );
            setChapters(withText);
            setParts(partList);
        } catch (err) {
            setError(String(err));
        } finally {
            updatingRef.current = false;
            setUpdating(false);
            setLoaded(true);
        }
    }

    useEffect(() => {
        refresh();
        const onFocus = () => refresh();
        window.addEventListener("focus", onFocus);
        return () => window.removeEventListener("focus", onFocus);
        // eslint-disable-next-line react-hooks/exhaustive-deps
    }, [project.path]);

    const book = markers[project.path] || {};
    const current = chapters.find((c) => c.info.filename === active);

    function open(c: Chapter) {
        setActive(c.info.filename);
        const next = { ...markers, [project.path]: { ...book, [c.info.filename]: digest(c.content) } };
        setMarkers(next);
        try {
            localStorage.setItem(MARKERS_KEY, JSON.stringify(next));
        } catch {
            // Markers are a convenience; reading works without them.
        }
    }

    function badge(c: Chapter): string {
        const seen = book[c.info.filename];
        if (seen === undefined) return "New";
        return seen === digest(c.content) ? "" : "Updated";
    }

    const doc = current ? parseDoc(current.content, project.meta.manuscriptFormat || "md") : null;

    return (
        <div className="manuscript">
            <div className="chapter-list">
                <div className="list-top">
                    <span className="list-heading">{project.meta.name}</span>
                </div>
                {chapters.map((c) => (
                    <Fragment key={c.info.filename}>
                        {parts
                            .filter((p) => p.before === c.info.filename)
                            .map((p) => (
                                <div className="part-row" key={p.id}>
                                    <span className="part-label">{p.label}</span>
                                </div>
                            ))}
                        <button
                            className={`doc-select ${active === c.info.filename ? "active" : ""}`}
                            onClick={() => open(c)}
                        >
                            <span className="chapter-title">{c.info.title}</span>
                            {badge(c) ? (
                                <span className="reader-badge">{badge(c)}</span>
                            ) : (
                                <span className="chapter-words">{c.info.wordCount.toLocaleString()}</span>
                            )}
                        </button>
                    </Fragment>
                ))}
                {loaded && chapters.length === 0 && !error && (
                    <p className="subtitle reader-note">The author hasn’t shared any chapters yet.</p>
                )}
                <button className="new-chapter" disabled={updating} onClick={refresh}>
                    {updating ? "Getting the latest…" : "Get latest"}
                </button>
                <button className="new-chapter" onClick={onClose}>
                    Close book
                </button>
                {error && <p className="save-status error reader-note">{error}</p>}
            </div>
            <div className="editor-pane">
                {doc && current ? (
                    <div className="reader-page">
                        <h1 className="reader-title">{doc.title || current.info.title}</h1>
                        <div className="reader-body">{doc.body}</div>
                    </div>
                ) : (
                    <div className="view">
                        <h2>{project.meta.name}</h2>
                        <p className="subtitle">
                            {loaded ? "Choose a chapter to start reading." : "Getting the latest from the author…"}
                        </p>
                    </div>
                )}
            </div>
        </div>
    );
}
