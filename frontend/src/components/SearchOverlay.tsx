import { useEffect, useMemo, useRef, useState } from "react";
import { main } from "../../wailsjs/go/models";
import { buildSearchIndex, matchDocs, SearchDoc, SearchHit } from "../search";
import { useOverlayFocus } from "../ui";
import { Section } from "./Sidebar";

interface Props {
    project: main.Project;
    onClose: () => void;
    onJump: (section: Section, focusId: string) => void;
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

// Find anything the writer has typed, anywhere in the project. The index is
// read once when this opens, so typing filters it instantly; closing throws it
// away, which keeps it correct without any cache bookkeeping.
export default function SearchOverlay({ project, onClose, onJump }: Props) {
    const [docs, setDocs] = useState<SearchDoc[] | null>(null);
    const [query, setQuery] = useState("");
    const [selected, setSelected] = useState(0);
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

    const hits = useMemo(() => matchDocs(docs ?? [], query), [docs, query]);

    // A fresh query starts from the top of its own results.
    useEffect(() => setSelected(0), [query]);

    // Keep the keyboard-selected row in view as it moves past the panel edge.
    useEffect(() => {
        listRef.current
            ?.querySelector(".search-hit.selected")
            ?.scrollIntoView({ block: "nearest" });
    }, [selected, hits]);

    function jump(hit: SearchHit) {
        onJump(hit.section, hit.focusId);
    }

    function onKeyDown(e: React.KeyboardEvent) {
        if (e.key === "Escape") {
            e.preventDefault();
            onClose();
        } else if (e.key === "ArrowDown") {
            e.preventDefault();
            setSelected((i) => Math.min(i + 1, hits.length - 1));
        } else if (e.key === "ArrowUp") {
            e.preventDefault();
            setSelected((i) => Math.max(i - 1, 0));
        } else if (e.key === "Enter" && hits[selected]) {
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
                onClose();
            }}
        >
            <div
                className="search-panel"
                onMouseDown={(e) => e.stopPropagation()}
                onKeyDown={onKeyDown}
            >
                <input
                    ref={inputRef}
                    className="search-input"
                    value={query}
                    onChange={(e) => setQuery(e.target.value)}
                    placeholder="Search this project…"
                    spellCheck={false}
                />
                <div className="search-results" ref={listRef}>
                    {docs === null ? (
                        <div className="search-message">Reading the project…</div>
                    ) : query.trim() === "" ? (
                        <div className="search-message">
                            Chapters, outline notes, characters, the codex, maps and sticky
                            notes.
                        </div>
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
            </div>
        </div>
    );
}
