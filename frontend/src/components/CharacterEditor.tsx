import { useEffect, useRef, useState } from "react";
import {
    ArcPoint,
    Character,
    CharAttr,
    DEFAULT_SCALE_MAX,
    DEFAULT_SCALE_MIN,
    emptyCharacter,
    isEmptyCharacter,
    parseCharacter,
    scaleFraction,
    serializeCharacter,
} from "../characters";
import { newId } from "../docnames";
import { useFlush } from "../flush";
import { LinkTarget } from "../links";
import { blurOnEnter } from "../ui";
import { DocEditorHandle } from "./DocEditor";
import Connections from "./Connections";

type Mode = "view" | "edit";

export interface OutlineMoment {
    id: string;
    label: string;
}

interface Props {
    // Lets the parent drop unsaved edits before trashing the file; otherwise the
    // flush on unmount would recreate it.
    handleRef?: React.MutableRefObject<DocEditorHandle | null>;
    projectPath: string;
    filename: string;
    read: () => Promise<string>;
    write: (content: string) => Promise<void>;
    onSaved?: (info: { name: string }) => void;
    fallbackName: string;
    // Outline objects this character's arc points can connect to.
    outlineMoments: OutlineMoment[];
    onJumpToOutline: (outlineId: string) => void;
    onOpenLink: (target: LinkTarget) => void;
    // Called when a row is removed, so it can be filed in the Trash. The editor
    // is deliberately given read/write rather than a project path, so the owner
    // does the trashing.
    onTrashRow?: (kind: "char-attr" | "char-arc", title: string, index: number, item: unknown) => void;
}

type SaveState = "idle" | "unsaved" | "saved" | "error";

const AUTOSAVE_DELAY_MS = 800;

// A structured character sheet editor backed by JSON. Reuses DocEditor's
// debounced, flush-on-unmount autosave mechanics. Remount (via key) to switch
// characters.
export default function CharacterEditor({
    projectPath,
    filename,
    read,
    write,
    onSaved,
    fallbackName,
    outlineMoments,
    onJumpToOutline,
    onOpenLink,
    onTrashRow,
    handleRef,
}: Props) {
    const [loaded, setLoaded] = useState(false);
    const [character, setCharacter] = useState<Character>(emptyCharacter);
    const [mode, setMode] = useState<Mode>("view");
    const [saveState, setSaveState] = useState<SaveState>("idle");
    const [error, setError] = useState("");
    // Whether the optional pronunciation field is revealed in edit mode. It also
    // shows whenever a pronunciation is already set.
    const [showPron, setShowPron] = useState(false);

    const saveTimer = useRef<number | undefined>(undefined);
    const charRef = useRef<Character>(emptyCharacter());
    const dirtyRef = useRef(false);

    useEffect(() => {
        read()
            .then((content) => {
                const parsed = parseCharacter(content);
                charRef.current = parsed;
                setCharacter(parsed);
                // Fresh, unfilled sheets open in edit mode; ones with content
                // open read-only so the page isn't a wall of controls.
                setMode(isEmptyCharacter(parsed) ? "edit" : "view");
                setLoaded(true);
            })
            .catch((err) => setError(String(err)));
        if (handleRef) {
            handleRef.current = {
                discard: () => {
                    dirtyRef.current = false;
                    window.clearTimeout(saveTimer.current);
                },
            };
        }
        return () => {
            window.clearTimeout(saveTimer.current);
            if (dirtyRef.current) {
                write(serializeCharacter(charRef.current)).catch(() => {});
            }
        };
    }, []);

    async function saveNow() {
        window.clearTimeout(saveTimer.current);
        const c = charRef.current;
        try {
            await write(serializeCharacter(c));
            dirtyRef.current = false;
            setSaveState("saved");
            onSaved?.({ name: c.name.trim() || fallbackName });
        } catch (err) {
            setSaveState("error");
            setError(String(err));
        }
    }

    useFlush(dirtyRef, saveNow);

    function scheduleSave() {
        dirtyRef.current = true;
        setSaveState("unsaved");
        window.clearTimeout(saveTimer.current);
        saveTimer.current = window.setTimeout(saveNow, AUTOSAVE_DELAY_MS);
    }

    // Apply a change to the working character: update both the rendered state
    // and the ref the autosave/flush reads from, then debounce a save.
    function update(patch: Partial<Character>) {
        const next = { ...charRef.current, ...patch };
        charRef.current = next;
        setCharacter(next);
        scheduleSave();
    }

    function updateAttr(id: string, patch: Partial<CharAttr>) {
        update({
            attrs: charRef.current.attrs.map((a) => (a.id === id ? { ...a, ...patch } : a)),
        });
    }

    function addAttr() {
        update({
            attrs: [
                ...charRef.current.attrs,
                {
                    id: newId(),
                    label: "",
                    type: "text",
                    value: "",
                    min: DEFAULT_SCALE_MIN,
                    max: DEFAULT_SCALE_MAX,
                },
            ],
        });
    }

    function removeAttr(id: string) {
        const index = charRef.current.attrs.findIndex((a) => a.id === id);
        if (index >= 0) {
            const attr = charRef.current.attrs[index];
            onTrashRow?.("char-attr", `${attr.label || "attribute"}: ${attr.value}`, index, attr);
        }
        update({ attrs: charRef.current.attrs.filter((a) => a.id !== id) });
    }

    function addArcPoint() {
        update({
            arc: [...charRef.current.arc, { id: newId(), text: "", outlineId: "" }],
        });
    }

    function patchArcPoint(id: string, patch: Partial<ArcPoint>) {
        update({
            arc: charRef.current.arc.map((p) => (p.id === id ? { ...p, ...patch } : p)),
        });
    }

    function removeArcPoint(id: string) {
        const index = charRef.current.arc.findIndex((p) => p.id === id);
        if (index >= 0) {
            onTrashRow?.("char-arc", charRef.current.arc[index].text, index, charRef.current.arc[index]);
        }
        update({ arc: charRef.current.arc.filter((p) => p.id !== id) });
    }

    // Swap a point with its neighbour to reorder the emotional sequence.
    function moveArcPoint(id: string, dir: -1 | 1) {
        const arc = [...charRef.current.arc];
        const i = arc.findIndex((p) => p.id === id);
        const j = i + dir;
        if (i < 0 || j < 0 || j >= arc.length) return;
        [arc[i], arc[j]] = [arc[j], arc[i]];
        update({ arc });
    }

    if (error && !loaded) {
        return (
            <div className="view">
                <p className="subtitle">{error}</p>
            </div>
        );
    }
    if (!loaded) return <div className="editor-pane" />;

    const connections = (
        <Connections
            projectPath={projectPath}
            self={{ kind: "character", filename }}
            links={character.links}
            editing={mode === "edit"}
            onChange={(links) => update({ links })}
            onOpen={onOpenLink}
        />
    );

    return (
        <div className="character-sheet">
            <div className="sheet-toolbar">
                <button
                    className="mode-toggle"
                    onClick={() => setMode((m) => (m === "edit" ? "view" : "edit"))}
                >
                    {mode === "edit" ? "Done" : "Edit"}
                </button>
            </div>

            {mode === "edit" ? (
                <>
                    <input
                        className="editor-title"
                        value={character.name}
                        onChange={(e) => update({ name: e.target.value })}
                        onKeyDown={blurOnEnter}
                        placeholder="Character name"
                        spellCheck
                    />
                    {character.pronunciation.trim() || showPron ? (
                        <label className="field">
                            <span className="field-label">Pronunciation</span>
                            <div className="field-inline">
                                <input
                                    className="field-input"
                                    value={character.pronunciation}
                                    onChange={(e) => update({ pronunciation: e.target.value })}
                                    onKeyDown={blurOnEnter}
                                    placeholder="e.g. KAY-lee · /ˈkeɪli/"
                                    autoFocus={!character.pronunciation}
                                />
                                <button
                                    className="attr-remove"
                                    title="Remove pronunciation"
                                    onClick={() => {
                                        update({ pronunciation: "" });
                                        setShowPron(false);
                                    }}
                                >
                                    ✕
                                </button>
                            </div>
                        </label>
                    ) : (
                        <button
                            className="attr-add pron-add"
                            onClick={() => setShowPron(true)}
                        >
                            + Add pronunciation
                        </button>
                    )}
                    <label className="field">
                        <span className="field-label">Role</span>
                        <input
                            className="field-input"
                            value={character.role}
                            onChange={(e) => update({ role: e.target.value })}
                            onKeyDown={blurOnEnter}
                            placeholder="e.g. Protagonist, Antagonist, Mentor"
                            spellCheck
                        />
                    </label>
                    <label className="field">
                        <span className="field-label">Bio</span>
                        <textarea
                            className="field-input field-textarea"
                            value={character.bio}
                            onChange={(e) => update({ bio: e.target.value })}
                            placeholder="A short summary of who they are."
                            spellCheck
                        />
                    </label>

                    <div className="attrs">
                        <div className="attrs-heading">Attributes</div>
                        {character.attrs.map((attr) => (
                            <div className="attr-row" key={attr.id}>
                                <div className="attr-top">
                                    <input
                                        className="attr-label"
                                        value={attr.label}
                                        onChange={(e) =>
                                            updateAttr(attr.id, { label: e.target.value })
                                        }
                                        onKeyDown={blurOnEnter}
                                        placeholder="Attribute name"
                                        spellCheck
                                    />
                                    <select
                                        className="attr-type"
                                        value={attr.type}
                                        onChange={(e) =>
                                            updateAttr(attr.id, {
                                                type: e.target.value === "scale" ? "scale" : "text",
                                            })
                                        }
                                    >
                                        <option value="text">Text</option>
                                        <option value="scale">Scale</option>
                                    </select>
                                    <button
                                        className="attr-remove"
                                        title="Remove attribute"
                                        onClick={() => removeAttr(attr.id)}
                                    >
                                        ✕
                                    </button>
                                </div>
                                {attr.type === "text" ? (
                                    <textarea
                                        className="field-input field-textarea"
                                        value={attr.value}
                                        onChange={(e) =>
                                            updateAttr(attr.id, { value: e.target.value })
                                        }
                                        placeholder="Description…"
                                        spellCheck
                                    />
                                ) : (
                                    <div className="attr-scale">
                                        <input
                                            type="number"
                                            className="attr-scale-value"
                                            value={attr.value}
                                            min={attr.min}
                                            max={attr.max}
                                            onChange={(e) =>
                                                updateAttr(attr.id, { value: e.target.value })
                                            }
                                            onKeyDown={blurOnEnter}
                                            placeholder="—"
                                        />
                                        <span className="attr-scale-range">
                                            <label>
                                                min
                                                <input
                                                    type="number"
                                                    value={attr.min}
                                                    onChange={(e) =>
                                                        updateAttr(attr.id, {
                                                            min: Number(e.target.value),
                                                        })
                                                    }
                                                    onKeyDown={blurOnEnter}
                                                />
                                            </label>
                                            <label>
                                                max
                                                <input
                                                    type="number"
                                                    value={attr.max}
                                                    onChange={(e) =>
                                                        updateAttr(attr.id, {
                                                            max: Number(e.target.value),
                                                        })
                                                    }
                                                    onKeyDown={blurOnEnter}
                                                />
                                            </label>
                                        </span>
                                    </div>
                                )}
                            </div>
                        ))}
                        <button className="attr-add" onClick={addAttr}>
                            + Add Attribute
                        </button>
                    </div>

                    <div className="arc-section">
                        <div className="attrs-heading">Emotional Arc</div>
                        <p className="arc-section-hint">
                            A few words per beat. Optionally connect a beat to a moment in your
                            outline.
                        </p>
                        {character.arc.map((point, i) => {
                            const linked = outlineMoments.find((m) => m.id === point.outlineId);
                            return (
                                <div className="arc-point-row" key={point.id}>
                                    <div className="arc-point-move">
                                        <button
                                            title="Move up"
                                            disabled={i === 0}
                                            onClick={() => moveArcPoint(point.id, -1)}
                                        >
                                            ↑
                                        </button>
                                        <button
                                            title="Move down"
                                            disabled={i === character.arc.length - 1}
                                            onClick={() => moveArcPoint(point.id, 1)}
                                        >
                                            ↓
                                        </button>
                                    </div>
                                    <input
                                        className="arc-point-text"
                                        value={point.text}
                                        placeholder="e.g. hopeful"
                                        onChange={(e) =>
                                            patchArcPoint(point.id, { text: e.target.value })
                                        }
                                        onKeyDown={blurOnEnter}
                                        spellCheck
                                    />
                                    <select
                                        className="arc-point-link"
                                        value={point.outlineId}
                                        onChange={(e) =>
                                            patchArcPoint(point.id, { outlineId: e.target.value })
                                        }
                                    >
                                        <option value="">(link a moment)</option>
                                        {outlineMoments.map((m) => (
                                            <option key={m.id} value={m.id}>
                                                {m.label}
                                            </option>
                                        ))}
                                        {point.outlineId && !linked && (
                                            <option value={point.outlineId}>(missing moment)</option>
                                        )}
                                    </select>
                                    {point.outlineId && linked && (
                                        <button
                                            className="arc-point-jump"
                                            title="Go to this moment in the Outline"
                                            onClick={() => onJumpToOutline(point.outlineId)}
                                        >
                                            →
                                        </button>
                                    )}
                                    <button
                                        className="attr-remove"
                                        title="Remove beat"
                                        onClick={() => removeArcPoint(point.id)}
                                    >
                                        ✕
                                    </button>
                                </div>
                            );
                        })}
                        <button className="attr-add" onClick={addArcPoint}>
                            + Add Beat
                        </button>
                    </div>

                    {connections}

                    <div className="editor-status">
                        <span className="save-status-spacer" />
                        <span className={`save-status ${saveState}`}>
                            {saveState === "unsaved" && "Saving…"}
                            {saveState === "saved" && "Saved"}
                            {saveState === "error" && `Could not save: ${error}`}
                        </span>
                    </div>
                </>
            ) : (
                <div className="sheet-view">
                    <h1 className="view-name">{character.name.trim() || fallbackName}</h1>
                    {character.pronunciation.trim() && (
                        <div className="view-pronunciation">{character.pronunciation}</div>
                    )}
                    {character.role.trim() && <div className="view-role">{character.role}</div>}
                    {character.bio.trim() && <p className="view-bio">{character.bio}</p>}

                    {character.attrs.length > 0 && (
                        <div className="view-section">
                            <div className="attrs-heading">Attributes</div>
                            <div className="view-attrs">
                                {character.attrs.map((attr) => {
                                    const frac = scaleFraction(attr);
                                    return (
                                        <div className="view-attr" key={attr.id}>
                                            <div className="view-attr-label">
                                                {attr.label.trim() || "Untitled"}
                                            </div>
                                            {attr.type === "scale" ? (
                                                <div className="view-scale">
                                                    <span className="view-scale-track">
                                                        <span
                                                            className="view-scale-fill"
                                                            style={{ width: `${(frac ?? 0) * 100}%` }}
                                                        />
                                                    </span>
                                                    <span className="view-scale-num">
                                                        {attr.value.trim() || "—"}
                                                        <span className="view-scale-max">
                                                            {" "}
                                                            / {attr.max}
                                                        </span>
                                                    </span>
                                                </div>
                                            ) : (
                                                <div className="view-attr-value">
                                                    {attr.value.trim() || "—"}
                                                </div>
                                            )}
                                        </div>
                                    );
                                })}
                            </div>
                        </div>
                    )}

                    {character.arc.length > 0 && (
                        <div className="view-section">
                            <div className="attrs-heading">Emotional Arc</div>
                            <ol className="view-arc">
                                {character.arc.map((point) => {
                                    const label = outlineMoments.find(
                                        (m) => m.id === point.outlineId
                                    )?.label;
                                    return (
                                        <li className="view-arc-point" key={point.id}>
                                            <span className="view-arc-text">
                                                {point.text.trim() || "—"}
                                            </span>
                                            {label && (
                                                <button
                                                    className="view-arc-link"
                                                    title="Go to this moment in the Outline"
                                                    onClick={() => onJumpToOutline(point.outlineId)}
                                                >
                                                    {label} →
                                                </button>
                                            )}
                                        </li>
                                    );
                                })}
                            </ol>
                        </div>
                    )}

                    {connections}

                    {!character.role.trim() &&
                        !character.bio.trim() &&
                        character.attrs.length === 0 &&
                        character.arc.length === 0 &&
                        character.links.length === 0 && (
                            <p className="view-empty">
                                Nothing filled in yet. Press Edit to build this character.
                            </p>
                        )}
                </div>
            )}
        </div>
    );
}
