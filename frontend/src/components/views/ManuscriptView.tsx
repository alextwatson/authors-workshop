import { Fragment, useEffect, useRef, useState } from "react";
import {
    DeleteChapter,
    DeleteScene,
    ListChapters,
    ListParts,
    ListScenes,
    NextFilename,
    PromoteSceneToChapter,
    ReadChapter,
    ReadScene,
    SetManuscriptOrder,
    SetParts,
    WriteChapter,
    WriteScene,
} from "../../../wailsjs/go/main/App";
import { main } from "../../../wailsjs/go/models";
import DocEditor, { DocEditorHandle, DocPlace, serializeDoc, TextMatch } from "../DocEditor";
import { defaultDocTitle, newDocTitle, newId } from "../../docnames";
import { itemTitle, trashItem } from "../../trashitems";
import { blurOnEnter } from "../../ui";

interface Props {
    project: main.Project;
    // A document to open on arrival, as "chapter:<file>" or "scene:<file>".
    // Set by search results.
    focusId?: string | null;
    // The text to select in that document. A new object on every jump.
    focusMatch?: TextMatch | null;
    // Goes up when files changed underneath the view (search and replace), so
    // the lists and the open document are read again.
    revision: number;
    // The chapter list is nested inside the sidebar menu: its reopen button
    // only shows once the menu itself is open.
    chromeVisible: boolean;
    // Focus mode hides the chapter list and dims everything but the sentence
    // being written. Owned by App so it can also hide the app sidebar.
    focusMode: boolean;
    focus: main.FocusSettings;
    onToggleFocus: () => void;
}

type DocRef = { kind: "chapter" | "scene"; filename: string };

// The manuscript word count each project stood at when it was first opened
// this session. Module-level so switching sidebar sections (which unmounts
// this view) doesn't restart the session meter; quitting the app does.
// Deliberately never written to disk — the project folder stays untouched.
const sessionStarts = new Map<string, number>();

// The document each project was last writing in, and the place in it, so coming
// back from another section picks up where the writer left off. Kept for the
// session only, like sessionStarts.
// `revision` is the text the place was measured in: after a replace it no longer
// points at the same words, so only the document is reopened.
const lastPlaces = new Map<string, { doc: DocRef; place: DocPlace; revision: number }>();

export default function ManuscriptView({
    project,
    focusId,
    focusMatch,
    revision,
    chromeVisible,
    focusMode,
    focus,
    onToggleFocus,
}: Props) {
    const [chapters, setChapters] = useState<main.ChapterInfo[]>([]);
    const [scenes, setScenes] = useState<main.ChapterInfo[]>([]);
    const [parts, setParts] = useState<main.ManuscriptPart[]>([]);
    const [active, setActive] = useState<DocRef | null>(null);
    // Where to land in the active document; cleared once the editor gets there.
    const [match, setMatch] = useState<TextMatch | null>(null);
    const [listOpen, setListOpen] = useState(true);
    const [loaded, setLoaded] = useState(false);
    const [error, setError] = useState("");
    const [dragOverKey, setDragOverKey] = useState<string | null>(null);
    // The manuscript word count this session started at, from sessionStarts.
    const [sessionStart, setSessionStart] = useState<number | null>(null);
    const dragRef = useRef<{ kind: DocRef["kind"]; index: number } | null>(null);
    // Imperative handle on the open editor, to discard pending edits before
    // the file it would flush to is deleted or renamed.
    const editorRef = useRef<DocEditorHandle | null>(null);

    const format = project.meta.manuscriptFormat || "md";

    useEffect(() => {
        setLoaded(false);
        setSessionStart(null);
        Promise.all([ListChapters(project.path), ListScenes(project.path), ListParts(project.path)])
            .then(([chapterList, sceneList, partList]) => {
                setChapters(chapterList);
                setScenes(sceneList);
                // Drop dividers whose anchor chapter is gone, so they never orphan.
                const names = new Set(chapterList.map((c) => c.filename));
                const live = partList.filter((p) => names.has(p.before));
                setParts(live);
                if (live.length !== partList.length) {
                    SetParts(project.path, live).catch(() => {});
                }
                // Pick up in the last document if it's still there, or else
                // start at the first chapter.
                const last = lastPlaces.get(project.path)?.doc;
                const lastList = last?.kind === "scene" ? sceneList : chapterList;
                const first: DocRef | null =
                    last && lastList.some((c) => c.filename === last.filename)
                        ? last
                        : chapterList.length > 0
                          ? { kind: "chapter", filename: chapterList[0].filename }
                          : null;
                // Functional update: a search may already have picked a
                // document while this load was in flight.
                setActive((cur) => cur ?? first);
                setLoaded(true);
            })
            .catch((err) => setError(String(err)));
    }, [project.path, format, revision]);

    // Open the document a search result pointed at.
    useEffect(() => {
        if (!focusId) return;
        const sep = focusId.indexOf(":");
        const kind = focusId.slice(0, sep);
        const filename = focusId.slice(sep + 1);
        if (!filename || (kind !== "chapter" && kind !== "scene")) return;
        setActive({ kind, filename });
        setMatch(focusMatch ?? null);
        setListOpen(true);
    }, [focusId, focusMatch]);

    // Everything under manuscript/ counts toward the goals: writing in a loose
    // scene should register, and promoting one to a chapter shouldn't make the
    // totals jump.
    const totalWords =
        chapters.reduce((sum, c) => sum + c.wordCount, 0) +
        (project.meta.excludeScenesFromWordCount
            ? 0
            : scenes.reduce((sum, s) => sum + s.wordCount, 0));

    // Pin the session's starting count the first time this project's lists
    // finish loading — waiting for `loaded` so a transient total of 0 doesn't
    // credit the whole manuscript to this session. Cutting text below the
    // starting count drags the start down with it, so the meter never goes
    // negative and later writing counts from the new low-water mark.
    useEffect(() => {
        if (!loaded) return;
        const prev = sessionStarts.get(project.path);
        const start = prev === undefined ? totalWords : Math.min(prev, totalWords);
        sessionStarts.set(project.path, start);
        setSessionStart(start);
    }, [loaded, totalWords, project.path]);

    // Start a fresh session from the current count, without quitting the app.
    function resetSession() {
        sessionStarts.set(project.path, totalWords);
        setSessionStart(totalWords);
    }

    function persistParts(next: main.ManuscriptPart[]) {
        setParts(next);
        SetParts(project.path, next).catch((err) => setError(String(err)));
    }

    function addPartBefore(filename: string) {
        if (parts.some((p) => p.before === filename)) return;
        persistParts([
            ...parts,
            main.ManuscriptPart.createFrom({ id: newId(), label: "New Part", before: filename }),
        ]);
    }

    function renamePart(id: string, label: string) {
        setParts((ps) => ps.map((p) => (p.id === id ? main.ManuscriptPart.createFrom({ ...p, label }) : p)));
    }

    function commitParts() {
        SetParts(project.path, parts).catch((err) => setError(String(err)));
    }

    function deletePart(id: string) {
        const index = parts.findIndex((p) => p.id === id);
        if (index >= 0) {
            trashItem(project.path, "part", itemTitle("part", parts[index].label), {
                parent: "",
                index,
                item: parts[index],
            }).catch(() => {});
        }
        persistParts(parts.filter((p) => p.id !== id));
    }

    function updateListEntry(ref: DocRef, info: { title: string; wordCount: number }) {
        const apply = (list: main.ChapterInfo[]) =>
            list.map((c) =>
                c.filename === ref.filename
                    ? main.ChapterInfo.createFrom({ filename: ref.filename, ...info })
                    : c
            );
        if (ref.kind === "chapter") setChapters(apply);
        else setScenes(apply);
    }

    async function newChapter() {
        try {
            const filename = await NextFilename(project.path, "chapter");
            await WriteChapter(project.path, filename, serializeDoc(newDocTitle("chapter", chapters), "", format));
            setChapters(await ListChapters(project.path));
            setActive({ kind: "chapter", filename });
        } catch (err) {
            setError(String(err));
        }
    }

    async function newScene() {
        try {
            const filename = await NextFilename(project.path, "scene");
            await WriteScene(project.path, filename, serializeDoc(newDocTitle("scene", scenes), "", format));
            setScenes(await ListScenes(project.path));
            setActive({ kind: "scene", filename });
        } catch (err) {
            setError(String(err));
        }
    }

    async function trashDoc(ref: DocRef) {
        setError("");
        const wasActive = active?.kind === ref.kind && active.filename === ref.filename;
        try {
            // The open editor's unmount flush would recreate the file we're
            // about to trash — drop its pending edits first.
            if (wasActive) editorRef.current?.discard();
            if (ref.kind === "chapter") await DeleteChapter(project.path, ref.filename);
            else await DeleteScene(project.path, ref.filename);
            const [chapterList, sceneList] = await Promise.all([
                ListChapters(project.path),
                ListScenes(project.path),
            ]);
            setChapters(chapterList);
            setScenes(sceneList);
            if (wasActive) {
                // Stay in the same list: the doc that slid into the deleted
                // one's slot (or the new last one), before falling back to the
                // other list.
                const oldList = ref.kind === "chapter" ? chapters : scenes;
                const oldIndex = oldList.findIndex((c) => c.filename === ref.filename);
                const same = ref.kind === "chapter" ? chapterList : sceneList;
                const pick = same[Math.min(Math.max(oldIndex, 0), same.length - 1)];
                const other = ref.kind === "chapter" ? sceneList : chapterList;
                const otherKind: DocRef["kind"] = ref.kind === "chapter" ? "scene" : "chapter";
                setActive(
                    pick
                        ? { kind: ref.kind, filename: pick.filename }
                        : other.length > 0
                          ? { kind: otherKind, filename: other[0].filename }
                          : null
                );
            }
        } catch (err) {
            setError(String(err));
        }
    }

    async function makeChapter(filename: string) {
        setError("");
        try {
            // Same guard as trashDoc: the promotion renames the scene file, so
            // a pending flush to the old name would resurrect it.
            if (active?.kind === "scene" && active.filename === filename) {
                editorRef.current?.discard();
            }
            const newName = await PromoteSceneToChapter(project.path, filename);
            const [chapterList, sceneList] = await Promise.all([
                ListChapters(project.path),
                ListScenes(project.path),
            ]);
            setChapters(chapterList);
            setScenes(sceneList);
            if (active?.kind === "scene" && active.filename === filename) {
                setActive({ kind: "chapter", filename: newName });
            }
        } catch (err) {
            setError(String(err));
        }
    }

    // Drop before `index`; index === list.length appends to the end.
    function reorder(kind: DocRef["kind"], index: number) {
        const d = dragRef.current;
        dragRef.current = null;
        setDragOverKey(null);
        if (!d || d.kind !== kind) return;
        if (d.index === index || d.index + 1 === index) return;
        const list = kind === "chapter" ? chapters : scenes;
        const next = [...list];
        const [moved] = next.splice(d.index, 1);
        next.splice(d.index < index ? index - 1 : index, 0, moved);
        if (kind === "chapter") setChapters(next);
        else setScenes(next);
        SetManuscriptOrder(project.path, kind, next.map((c) => c.filename)).catch((err) =>
            setError(String(err))
        );
    }

    const docButton = (kind: DocRef["kind"]) => (c: main.ChapterInfo, index: number) => (
        <div
            className={`doc-row ${dragOverKey === `${kind}-${index}` ? "drag-over" : ""}`}
            key={c.filename}
            draggable
            onDragStart={() => (dragRef.current = { kind, index })}
            onDragEnd={() => {
                dragRef.current = null;
                setDragOverKey(null);
            }}
            onDragOver={(e) => {
                e.preventDefault();
                setDragOverKey(`${kind}-${index}`);
            }}
            onDragLeave={() => setDragOverKey(null)}
            onDrop={() => reorder(kind, index)}
        >
            <button
                className={`doc-select ${
                    active?.kind === kind && active.filename === c.filename ? "active" : ""
                }`}
                onClick={() => setActive({ kind, filename: c.filename })}
            >
                <span className="chapter-title">{c.title}</span>
                <span className="chapter-words">{c.wordCount.toLocaleString()}</span>
            </button>
            {kind === "chapter" && (
                <button
                    className="doc-trash"
                    title="Add a Part break above"
                    onClick={() => addPartBefore(c.filename)}
                >
                    ¶
                </button>
            )}
            {kind === "scene" && (
                <button
                    className="doc-trash"
                    title="Make chapter"
                    onClick={() => makeChapter(c.filename)}
                >
                    §
                </button>
            )}
            <button
                className="doc-trash"
                title="Move to Trash"
                onClick={() => trashDoc({ kind, filename: c.filename })}
            >
                ✕
            </button>
        </div>
    );

    const partRows = (filename: string) =>
        parts
            .filter((p) => p.before === filename)
            .map((p) => (
                <div className="part-row" key={p.id}>
                    <input
                        className="part-label"
                        value={p.label}
                        placeholder="Part title"
                        onChange={(e) => renamePart(p.id, e.target.value)}
                        onKeyDown={blurOnEnter}
                        onBlur={commitParts}
                    />
                    <button
                        className="part-delete"
                        title="Remove Part break"
                        onClick={() => deletePart(p.id)}
                    >
                        ✕
                    </button>
                </div>
            ));

    const listDropEnd = (kind: DocRef["kind"], length: number) => (
        <div
            className={`list-drop-end ${dragOverKey === `${kind}-end` ? "drag-over" : ""}`}
            onDragOver={(e) => {
                e.preventDefault();
                setDragOverKey(`${kind}-end`);
            }}
            onDragLeave={() => setDragOverKey(null)}
            onDrop={() => reorder(kind, length)}
        />
    );

    // Only the document last left has a remembered place; opening any other
    // starts at the top as usual.
    const last = lastPlaces.get(project.path);
    const activePlace =
        last?.revision === revision &&
        active?.kind === last.doc.kind &&
        active.filename === last.doc.filename
            ? last.place
            : undefined;

    const sessionGoal = project.meta.dailyWordGoal || 0;
    const totalGoal = project.meta.wordCountGoal || 0;

    return (
        <div className="manuscript">
            {listOpen && !focusMode && (
                <div className="chapter-list">
                    <div className="list-top">
                        <span className="list-heading">Chapters</span>
                        <button
                            className="collapse-btn"
                            title="Hide chapters"
                            onClick={() => setListOpen(false)}
                        >
                            «
                        </button>
                    </div>
                    {chapters.map((c, index) => (
                        <Fragment key={c.filename}>
                            {partRows(c.filename)}
                            {docButton("chapter")(c, index)}
                        </Fragment>
                    ))}
                    {listDropEnd("chapter", chapters.length)}
                    <button className="new-chapter" onClick={newChapter}>
                        + New Chapter
                    </button>
                    <div className="list-heading">Scenes</div>
                    {scenes.map(docButton("scene"))}
                    {listDropEnd("scene", scenes.length)}
                    <button className="new-chapter" onClick={newScene}>
                        + New Scene
                    </button>
                    {loaded && (sessionGoal > 0 || totalGoal > 0) && (
                        <div className="progress-block">
                            {sessionGoal > 0 && sessionStart !== null && (
                                <Meter
                                    label="This session"
                                    value={Math.max(0, totalWords - sessionStart)}
                                    goal={sessionGoal}
                                    onReset={resetSession}
                                />
                            )}
                            {totalGoal > 0 && (
                                <Meter label="Manuscript" value={totalWords} goal={totalGoal} />
                            )}
                        </div>
                    )}
                </div>
            )}
            <div className="editor-pane">
                {!listOpen && chromeVisible && !focusMode && (
                    <button
                        className="list-reopen"
                        title="Show chapters"
                        onClick={() => setListOpen(true)}
                    >
                        ☰
                    </button>
                )}
                {active && (
                    <button
                        className={`focus-toggle ${focusMode ? "on" : ""}`}
                        title={focusMode ? "Exit focus mode (Esc)" : "Focus mode"}
                        onClick={onToggleFocus}
                    >
                        <span className="focus-toggle-icon">◐</span>
                        Focus mode
                    </button>
                )}
                {active ? (
                    <DocEditor
                        key={`${active.kind}:${active.filename}:${revision}`}
                        format={format}
                        focusMode={focusMode}
                        focus={focus}
                        read={() =>
                            active.kind === "chapter"
                                ? ReadChapter(project.path, active.filename)
                                : ReadScene(project.path, active.filename)
                        }
                        write={(content) =>
                            active.kind === "chapter"
                                ? WriteChapter(project.path, active.filename, content)
                                : WriteScene(project.path, active.filename, content)
                        }
                        onSaved={(info) => updateListEntry(active, info)}
                        fallbackTitle={defaultDocTitle(active.kind, active.filename)}
                        handleRef={editorRef}
                        match={match}
                        onMatchShown={() => setMatch(null)}
                        initialPlace={activePlace}
                        onLeave={(place) =>
                            lastPlaces.set(project.path, { doc: active, place, revision })
                        }
                    />
                ) : (
                    <div className="view">
                        <h2>Manuscript</h2>
                        <p className="subtitle">
                            {error || "No chapters yet — create one to start writing."}
                        </p>
                    </div>
                )}
            </div>
        </div>
    );
}

// A quiet progress bar for one of the project's word goals. Kept deliberately
// plain — a count and a line, no streaks or badges.
function Meter({
    label,
    value,
    goal,
    onReset,
}: {
    label: string;
    value: number;
    goal: number;
    onReset?: () => void;
}) {
    const filled = Math.min(1, value / goal);
    return (
        <div className="meter">
            <div className="meter-body">
                <div className="meter-row">
                    <span>{label}</span>
                    <span className="meter-count">
                        {value.toLocaleString()} / {goal.toLocaleString()}
                    </span>
                </div>
                <div className="meter-track">
                    <div
                        className={`meter-fill ${value >= goal ? "done" : ""}`}
                        style={{ width: `${filled * 100}%` }}
                    />
                </div>
            </div>
            {onReset && (
                <button
                    type="button"
                    className="meter-reset"
                    title="Reset session count"
                    aria-label="Reset session count"
                    onClick={onReset}
                >
                    ↺
                </button>
            )}
        </div>
    );
}
