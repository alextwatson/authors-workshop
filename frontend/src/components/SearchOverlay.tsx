import { useEffect, useMemo, useRef, useState } from "react";
import { main } from "../../wailsjs/go/models";
import {
    buildSearchIndex,
    FileChange,
    findOccurrences,
    matchDocs,
    replaceOccurrences,
    SearchDoc,
    SearchHit,
    undoReplace,
} from "../search";
import { TextMatch } from "./DocEditor";
import { useOverlayFocus } from "../ui";
import { Section } from "./Sidebar";

interface Props {
    project: main.Project;
    onClose: () => void;
    onJump: (section: Section, focusId: string, match: TextMatch | null) => void;
    // Files were rewritten by a replace (or its undo).
    onReplaced: () => void;
}

export const SECTION_LABEL: Record<Section, string> = {
    manuscript: "Manuscript",
    outline: "Outline",
    characters: "Characters",
    worldbuilding: "World Building",
    noteboard: "Note Board",
    settings: "Project Settings",
    trash: "Trash",
};

function plural(n: number, one: string, many: string): string {
    return `${n.toLocaleString()} ${n === 1 ? one : many}`;
}

// Find anything the writer has typed, anywhere in the project. The index is
// read once when this opens, so typing filters it instantly; closing throws it
// away, which keeps it correct without any cache bookkeeping.
//
// Replace turns the results into a preview of every change, each of which can be
// unticked. Nothing is written until the Replace button at the bottom is pressed.
export default function SearchOverlay({ project, onClose, onJump, onReplaced }: Props) {
    const [docs, setDocs] = useState<SearchDoc[] | null>(null);
    const [query, setQuery] = useState("");
    const [selected, setSelected] = useState(0);
    const [replacing, setReplacing] = useState(false);
    const [replacement, setReplacement] = useState("");
    // Occurrences the writer has unticked, by id.
    const [skipped, setSkipped] = useState<Set<string>>(new Set());
    const [busy, setBusy] = useState(false);
    const [error, setError] = useState("");
    // The replace just made, kept so it can be undone while the panel is open.
    const [done, setDone] = useState<{ message: string; changes: FileChange[] } | null>(null);
    const listRef = useRef<HTMLDivElement>(null);
    const inputRef = useRef<HTMLInputElement>(null);
    useOverlayFocus(inputRef);

    useEffect(() => {
        let live = true;
        buildSearchIndex(project)
            .then((index) => live && setDocs(index))
            .catch(() => live && setDocs([]));
        return () => {
            live = false;
        };
    }, [project.path]);

    const hits = useMemo(
        () => (replacing ? [] : matchDocs(docs ?? [], query)),
        [docs, query, replacing]
    );
    const { groups, others } = useMemo(
        () => findOccurrences(replacing ? docs ?? [] : [], query),
        [docs, query, replacing]
    );
    const chosen = groups.flatMap((g) => g.items).filter((o) => !skipped.has(o.id));
    const newText = replacement.trim();

    // A fresh query starts from the top of its own results.
    useEffect(() => {
        setSelected(0);
        setSkipped(new Set());
        setDone(null);
        setError("");
    }, [query]);

    // Everything is disabled while files are written, which drops the keyboard.
    // Take it back, or Esc would stop closing the panel.
    useEffect(() => {
        if (!busy && document.activeElement === document.body) inputRef.current?.focus();
    }, [busy]);

    // Keep the keyboard-selected row in view as it moves past the panel edge.
    useEffect(() => {
        listRef.current
            ?.querySelector(".search-hit.selected")
            ?.scrollIntoView({ block: "nearest" });
    }, [selected, hits]);

    function jump(hit: SearchHit) {
        onJump(hit.section, hit.focusId, hit.target);
    }

    // Stay put while files are being written.
    function close() {
        if (!busy) onClose();
    }

    function setTicked(ids: string[], ticked: boolean) {
        setSkipped((cur) => {
            const next = new Set(cur);
            for (const id of ids) {
                if (ticked) next.delete(id);
                else next.add(id);
            }
            return next;
        });
    }

    // Write to disk, then read the project back so the panel and the view
    // behind it both show what's really there.
    async function rewrite(write: () => Promise<typeof done>) {
        setBusy(true);
        setError("");
        let result: typeof done = null;
        let failure = "";
        try {
            result = await write();
        } catch (err) {
            failure = err instanceof Error ? err.message : String(err);
        }
        onReplaced();
        const index = await buildSearchIndex(project).catch(() => []);
        setDocs(index);
        if (!failure) {
            setDone(result);
            setSkipped(new Set());
        }
        setError(failure);
        setBusy(false);
    }

    const replace = () =>
        rewrite(async () => ({
            message: `Replaced ${plural(chosen.length, "match", "matches")}.`,
            changes: await replaceOccurrences(chosen, newText),
        }));

    const undo = (changes: FileChange[]) =>
        rewrite(async () => {
            await undoReplace(changes);
            return null;
        });

    function onKeyDown(e: React.KeyboardEvent) {
        if (e.key === "Escape") {
            e.preventDefault();
            close();
        } else if (replacing) {
            return;
        } else if (e.key === "ArrowDown") {
            e.preventDefault();
            setSelected((i) => Math.min(i + 1, hits.length - 1));
        } else if (e.key === "ArrowUp") {
            e.preventDefault();
            setSelected((i) => Math.max(i - 1, 0));
        } else if (e.key === "Enter" && e.target instanceof HTMLInputElement && hits[selected]) {
            e.preventDefault();
            jump(hits[selected]);
        }
    }

    return (
        <div
            className="search-backdrop"
            onMouseDown={(e) => {
                // Keep the click from taking focus off the page we return to.
                e.preventDefault();
                close();
            }}
        >
            <div
                className="search-panel"
                onMouseDown={(e) => e.stopPropagation()}
                onKeyDown={onKeyDown}
            >
                <div className="search-row">
                    <input
                        ref={inputRef}
                        className="search-input"
                        value={query}
                        onChange={(e) => setQuery(e.target.value)}
                        placeholder="Search this project…"
                        spellCheck={false}
                        disabled={busy}
                    />
                    <button
                        className={`search-replace-toggle ${replacing ? "on" : ""}`}
                        aria-pressed={replacing}
                        disabled={busy}
                        onClick={() => {
                            setReplacing((r) => !r);
                            setDone(null);
                            setError("");
                        }}
                    >
                        Replace
                    </button>
                </div>
                {replacing && (
                    <div className="search-row">
                        <input
                            className="search-input"
                            value={replacement}
                            onChange={(e) => {
                                setReplacement(e.target.value);
                                setDone(null);
                            }}
                            placeholder="Replace with…"
                            autoFocus
                            spellCheck={false}
                            disabled={busy}
                        />
                    </div>
                )}
                <div className="search-results" ref={listRef}>
                    {docs === null ? (
                        <div className="search-message">Reading the project…</div>
                    ) : query.trim() === "" ? (
                        <div className="search-message">
                            Chapters, outline notes, characters, the codex, maps and sticky
                            notes.
                        </div>
                    ) : replacing ? (
                        done ? (
                            <div className="search-message">{done.message}</div>
                        ) : (
                            <>
                                {groups.map(({ doc, items }) => {
                                    const ids = items.map((o) => o.id);
                                    return (
                                        <div className="replace-group" key={ids[0]}>
                                            <label className="replace-row">
                                                <input
                                                    type="checkbox"
                                                    checked={ids.some((id) => !skipped.has(id))}
                                                    disabled={busy}
                                                    onChange={(e) => setTicked(ids, e.target.checked)}
                                                />
                                                <span className="search-hit-title">{doc.title}</span>
                                                <span className="search-hit-kind">
                                                    {SECTION_LABEL[doc.section]} · {doc.kind}
                                                </span>
                                            </label>
                                            {items.map((o) => (
                                                <label className="replace-row" key={o.id}>
                                                    <input
                                                        type="checkbox"
                                                        checked={!skipped.has(o.id)}
                                                        disabled={busy}
                                                        onChange={(e) =>
                                                            setTicked([o.id], e.target.checked)
                                                        }
                                                    />
                                                    <span className="search-hit-snippet">
                                                        {o.before}
                                                        {newText && !skipped.has(o.id) ? (
                                                            <>
                                                                <del>{o.match}</del>{" "}
                                                                <mark>{newText}</mark>
                                                            </>
                                                        ) : (
                                                            <mark>{o.match}</mark>
                                                        )}
                                                        {o.after}
                                                    </span>
                                                </label>
                                            ))}
                                        </div>
                                    );
                                })}
                                {groups.length === 0 && (
                                    <div className="search-message">No exact matches.</div>
                                )}
                                {others > 0 && (
                                    <div className="search-message">
                                        {plural(others, "other match", "other matches")} left alone:
                                        different capitals, or part of a longer word.
                                    </div>
                                )}
                            </>
                        )
                    ) : hits.length === 0 ? (
                        <div className="search-message">No matches.</div>
                    ) : (
                        hits.map((hit, i) => (
                            <button
                                key={hit.id}
                                className={`search-hit ${i === selected ? "selected" : ""}`}
                                onMouseMove={() => setSelected(i)}
                                onClick={() => jump(hit)}
                            >
                                <div className="search-hit-top">
                                    <span className="search-hit-title">{hit.title}</span>
                                    <span className="search-hit-kind">
                                        {SECTION_LABEL[hit.section]} · {hit.kind}
                                        {hit.count > 1 ? ` · ${hit.count} matches` : ""}
                                    </span>
                                </div>
                                <div className="search-hit-snippet">
                                    {hit.before}
                                    <mark>{hit.match}</mark>
                                    {hit.after}
                                </div>
                            </button>
                        ))
                    )}
                </div>
                {replacing && (done || error || groups.length > 0) && (
                    <div className="replace-footer">
                        <span className="replace-error">{error}</span>
                        {done ? (
                            <>
                                <button disabled={busy} onClick={() => undo(done.changes)}>
                                    Undo
                                </button>
                                <button className="primary" autoFocus disabled={busy} onClick={close}>
                                    Done
                                </button>
                            </>
                        ) : (
                            <button
                                className="primary"
                                disabled={
                                    busy ||
                                    chosen.length === 0 ||
                                    !newText ||
                                    newText === query.trim()
                                }
                                onClick={replace}
                            >
                                Replace {plural(chosen.length, "match", "matches")}
                            </button>
                        )}
                    </div>
                )}
            </div>
        </div>
    );
}
