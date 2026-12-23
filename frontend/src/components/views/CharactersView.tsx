import { useEffect, useRef, useState } from "react";
import {
    DeleteCharacter,
    ListChapters,
    ListCharacters,
    ListScenes,
    NextFilename,
    ReadCharacter,
    ReadOutline,
    WriteCharacter,
} from "../../../wailsjs/go/main/App";
import { main } from "../../../wailsjs/go/models";
import { emptyCharacter, parseCharacter, serializeCharacter } from "../../characters";
import { parseOutlines } from "../../outline";
import { itemTitle, trashItem } from "../../trashitems";
import { Section } from "../Sidebar";
import { DocEditorHandle } from "../DocEditor";
import CharacterEditor from "../CharacterEditor";
import { OutlineMoment } from "../CharacterSheet";

interface Props {
    project: main.Project;
    // A character file to open on arrival, set by search results.
    focusId?: string | null;
    onNavigate: (section: Section, focusId?: string | null) => void;
}

type CharRef = { filename: string; name: string };

function displayName(name: string, filename: string): string {
    return name.trim() || filename.replace(/\.json$/, "");
}

export default function CharactersView({ project, focusId, onNavigate }: Props) {
    const [chars, setChars] = useState<CharRef[]>([]);
    const [moments, setMoments] = useState<OutlineMoment[]>([]);
    const [active, setActive] = useState<string | null>(null);
    const [listOpen, setListOpen] = useState(true);
    const [error, setError] = useState("");
    const editorRef = useRef<DocEditorHandle | null>(null);

    // Load the outline's objects so arc beats can connect to them. Doc nodes
    // borrow their title from the manuscript file lists.
    useEffect(() => {
        Promise.all([
            ReadOutline(project.path),
            ListScenes(project.path),
            ListChapters(project.path),
        ])
            .then(([json, sceneList, chapterList]) => {
                const titles: Record<string, string> = {};
                for (const d of [...sceneList, ...chapterList]) titles[d.filename] = d.title;
                const outlines = parseOutlines(json);
                // With parallel outlines, prefix each moment with its outline
                // name so beats from different plots stay distinguishable.
                const multiple = outlines.length > 1;
                const list = outlines.flatMap((o) =>
                    o.nodes.map((n) => {
                        const glyph = n.kind === "scene" ? "◇" : n.kind === "chapter" ? "§" : "•";
                        const label =
                            n.kind === "point"
                                ? n.title || "Story point"
                                : titles[n.file] || n.title || n.file;
                        return {
                            id: n.id,
                            label: multiple ? `${o.name} — ${glyph} ${label}` : `${glyph} ${label}`,
                        };
                    })
                );
                setMoments(list);
            })
            .catch(() => setMoments([]));
    }, [project.path]);

    useEffect(() => {
        ListCharacters(project.path)
            .then(async (names) => {
                const refs = await Promise.all(
                    names.map(async (filename) => {
                        const content = await ReadCharacter(project.path, filename).catch(() => "");
                        return { filename, name: parseCharacter(content).name };
                    })
                );
                setChars(refs);
                // Functional update: a search may already have picked a sheet
                // while this load was in flight.
                if (refs.length > 0) setActive((cur) => cur ?? refs[0].filename);
            })
            .catch((err) => setError(String(err)));
    }, [project.path]);

    // Open the sheet a search result pointed at.
    useEffect(() => {
        if (focusId) setActive(focusId);
    }, [focusId]);

    async function newCharacter() {
        setError("");
        try {
            const filename = await NextFilename(project.path, "character");
            await WriteCharacter(project.path, filename, serializeCharacter(emptyCharacter()));
            setChars((cs) => [...cs, { filename, name: "" }]);
            setActive(filename);
        } catch (err) {
            setError(String(err));
        }
    }

    async function deleteCharacter(filename: string) {
        setError("");
        try {
            if (active === filename) editorRef.current?.discard();
            await DeleteCharacter(project.path, filename);
            const next = chars.filter((c) => c.filename !== filename);
            setChars(next);
            if (active === filename) {
                setActive(next.length > 0 ? next[0].filename : null);
            }
        } catch (err) {
            setError(String(err));
        }
    }

    function onSaved(filename: string, name: string) {
        setChars((cs) => cs.map((c) => (c.filename === filename ? { ...c, name } : c)));
    }

    return (
        <div className="manuscript">
            {listOpen && (
                <div className="chapter-list">
                    <div className="list-top">
                        <span className="list-heading">Characters</span>
                        <button
                            className="collapse-btn"
                            title="Hide characters"
                            onClick={() => setListOpen(false)}
                        >
                            «
                        </button>
                    </div>
                    {chars.map((c) => (
                        <div className="doc-row" key={c.filename}>
                            <button
                                className={`doc-select ${active === c.filename ? "active" : ""}`}
                                onClick={() => setActive(c.filename)}
                            >
                                <span className="chapter-title">
                                    {displayName(c.name, c.filename)}
                                </span>
                            </button>
                            <button
                                className="doc-trash"
                                title="Move to Trash"
                                onClick={() => deleteCharacter(c.filename)}
                            >
                                ✕
                            </button>
                        </div>
                    ))}
                    <button className="new-chapter" onClick={newCharacter}>
                        + New Character
                    </button>
                </div>
            )}
            <div className="editor-pane">
                {!listOpen && (
                    <button
                        className="list-reopen"
                        title="Show characters"
                        onClick={() => setListOpen(true)}
                    >
                        ☰
                    </button>
                )}
                {active ? (
                    <CharacterEditor
                        handleRef={editorRef}
                        key={active}
                        projectPath={project.path}
                        filename={active}
                        read={() => ReadCharacter(project.path, active)}
                        write={(content) => WriteCharacter(project.path, active, content)}
                        onSaved={(info) => onSaved(active, info.name)}
                        fallbackName={active.replace(/\.json$/, "")}
                        outlineMoments={moments}
                        onJumpToOutline={(id) => onNavigate("outline", id)}
                        onOpenLink={(t) =>
                            t.kind === "character"
                                ? setActive(t.filename)
                                : onNavigate("worldbuilding", `codex:${t.filename}`)
                        }
                        onTrashRow={(kind, title, index, item) => {
                            trashItem(project.path, kind, itemTitle(kind, title), {
                                parent: active,
                                index,
                                item,
                            }).catch(() => {});
                        }}
                    />
                ) : (
                    <div className="view">
                        <h2>Characters</h2>
                        <p className="subtitle">
                            {error || "No characters yet — create one to start building your cast."}
                        </p>
                    </div>
                )}
            </div>
        </div>
    );
}
