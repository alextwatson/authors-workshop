import { Fragment, useEffect, useRef, useState } from "react";
import {
    DeleteChapter,
    DeleteScene,
    ListChapters,
    ListParts,
    ListScenes,
    PromoteSceneToChapter,
    ReadChapter,
    ReadScene,
    SetManuscriptOrder,
    SetParts,
    SyncProgress,
    WriteChapter,
    WriteScene,
} from "../../../wailsjs/go/main/App";
import { main } from "../../../wailsjs/go/models";
import DocEditor, { serializeDoc } from "../DocEditor";
import { newId, nextNumberedFilename } from "../../docnames";
import { blurOnEnter } from "../../ui";

interface Props {
    project: main.Project;
    // A document to open on arrival, as "chapter:<file>" or "scene:<file>".
    // Set by search results.
    focusId?: string | null;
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

export default function ManuscriptView({
    project,
    focusId,
    chromeVisible,
    focusMode,
    focus,
    onToggleFocus,
}: Props) {
    const [chapters, setChapters] = useState<main.ChapterInfo[]>([]);
    const [scenes, setScenes] = useState<main.ChapterInfo[]>([]);
    const [parts, setParts] = useState<main.ManuscriptPart[]>([]);
    const [active, setActive] = useState<DocRef | null>(null);
    const [listOpen, setListOpen] = useState(true);
    const [loaded, setLoaded] = useState(false);
    const [error, setError] = useState("");
    const [dragOverKey, setDragOverKey] = useState<string | null>(null);
    // The manuscript word count this day started at, from progress.json.
    const [dayStart, setDayStart] = useState<number | null>(null);
    const dragRef = useRef<{ kind: DocRef["kind"]; index: number } | null>(null);
    const syncedOnce = useRef(false);

    const format = project.meta.manuscriptFormat || "md";
    const ext = format === "txt" ? ".txt" : ".md";

    useEffect(() => {
        setLoaded(false);
        setDayStart(null);
        syncedOnce.current = false;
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
                if (chapterList.length > 0) {
                    // Functional update: a search may already have picked a
                    // document while this load was in flight.
                    setActive((cur) => cur ?? { kind: "chapter", filename: chapterList[0].filename });
                }
                setLoaded(true);
            })
            .catch((err) => setError(String(err)));
    }, [project.path, format]);

    // Open the document a search result pointed at.
    useEffect(() => {
        if (!focusId) return;
        const sep = focusId.indexOf(":");
        const kind = focusId.slice(0, sep);
        const filename = focusId.slice(sep + 1);
        if (!filename || (kind !== "chapter" && kind !== "scene")) return;
        setActive({ kind, filename });
        setListOpen(true);
    }, [focusId]);

    // Everything under manuscript/ counts toward the goals: writing in a loose
    // scene should register, and promoting one to a chapter shouldn't make the
    // totals jump.
    const totalWords =
        chapters.reduce((sum, c) => sum + c.wordCount, 0) +
        scenes.reduce((sum, s) => sum + s.wordCount, 0);

    // Record the running total against today. Held back until the lists have
    // loaded — syncing a total of 0 first would drag the day's starting count
    // down to 0 and credit the whole manuscript to today. The first sync runs
    // straight away so the meters appear with the rest of the list; later ones
    // are debounced, since autosave would otherwise rewrite the file every
    // second while the writer is mid-sentence.
    useEffect(() => {
        if (!loaded) return;
        const timer = setTimeout(
            () => {
                syncedOnce.current = true;
                SyncProgress(project.path, totalWords)
                    .then((day) => setDayStart(day.start))
                    .catch(() => {});
            },
            syncedOnce.current ? 1500 : 0
        );
        return () => clearTimeout(timer);
    }, [loaded, totalWords, project.path]);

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
        const { filename, number } = nextNumberedFilename(chapters, "chapter", ext);
        try {
            await WriteChapter(project.path, filename, serializeDoc(`Chapter ${number}`, "", format));
            setChapters(await ListChapters(project.path));
            setActive({ kind: "chapter", filename });
        } catch (err) {
            setError(String(err));
        }
    }

    async function trashDoc(ref: DocRef) {
        setError("");
        try {
            if (ref.kind === "chapter") await DeleteChapter(project.path, ref.filename);
            else await DeleteScene(project.path, ref.filename);
            const [chapterList, sceneList] = await Promise.all([
                ListChapters(project.path),
                ListScenes(project.path),
            ]);
            setChapters(chapterList);
            setScenes(sceneList);
            if (active?.kind === ref.kind && active.filename === ref.filename) {
                setActive(
                    chapterList.length > 0
                        ? { kind: "chapter", filename: chapterList[0].filename }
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

    const dailyGoal = project.meta.dailyWordGoal || 0;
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
                    {scenes.length > 0 && (
                        <>
                            <div className="list-heading">Scenes</div>
                            <div className="list-hint">From the outline · manuscript/scenes/</div>
                            {scenes.map(docButton("scene"))}
                            {listDropEnd("scene", scenes.length)}
                        </>
                    )}
                    {loaded && (dailyGoal > 0 || totalGoal > 0) && (
                        <div className="progress-block">
                            {dailyGoal > 0 && dayStart !== null && (
                                <Meter
                                    label="Today"
                                    value={Math.max(0, totalWords - dayStart)}
                                    goal={dailyGoal}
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
                        key={`${active.kind}:${active.filename}`}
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
                        fallbackTitle={active.filename.replace(/\.(md|txt)$/, "")}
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
function Meter({ label, value, goal }: { label: string; value: number; goal: number }) {
    const filled = Math.min(1, value / goal);
    return (
        <div className="meter">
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
    );
}
