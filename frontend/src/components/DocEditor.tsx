import { useEffect, useLayoutEffect, useRef, useState } from "react";
import { main } from "../../wailsjs/go/models";
import { effectiveFocus, resolveFocusSettings } from "../focus";
import { blurOnEnter } from "../ui";

interface Props {
    read: () => Promise<string>;
    write: (content: string) => Promise<void>;
    onSaved?: (info: { title: string; wordCount: number }) => void;
    fallbackTitle: string;
    // When on, every sentence but the one under the caret is dimmed and the
    // current line is kept vertically centered (typewriter scrolling).
    focusMode?: boolean;
    // The user's focus-mode preferences (dim amount, typewriter, etc.). Omitted
    // outside the manuscript (e.g. the outline editor), where focus mode is off.
    focus?: main.FocusSettings;
    // How the document is stored: "md" (title as a "# " heading) or "txt"
    // (title on the first line). Defaults to markdown.
    format?: string;
}

type Segment = { start: number; end: number };

// Split text into sentence-ish spans whose ranges tile the whole string with no
// gaps, so joining the slices reproduces the original exactly. A span ends after
// terminal punctuation (with trailing quotes/brackets and whitespace) or at a
// line break, so each line and each sentence dims independently.
export function segmentSentences(text: string): Segment[] {
    const segs: Segment[] = [];
    let start = 0;
    for (let i = 0; i < text.length; i++) {
        const ch = text[i];
        const isTerminator = ch === "." || ch === "!" || ch === "?";
        if (!isTerminator && ch !== "\n") continue;
        let j = i + 1;
        if (isTerminator) {
            while (j < text.length && ".!?\"')]”’".includes(text[j])) j++;
        }
        while (j < text.length && /[^\S\n]/.test(text[j])) j++;
        if (isTerminator && text[j] === "\n") j++;
        segs.push({ start, end: j });
        start = j;
        i = j - 1;
    }
    if (start < text.length || segs.length === 0) segs.push({ start, end: text.length });
    return segs;
}

type SaveState = "idle" | "unsaved" | "saved" | "error";

const AUTOSAVE_DELAY_MS = 800;

export function countWords(text: string): number {
    const trimmed = text.trim();
    return trimmed ? trimmed.split(/\s+/).length : 0;
}

// Mirrors splitDoc in project.go. In markdown the title is the first "#"
// heading; in plain text it's simply the first non-empty line. Everything
// after that line is the body.
export function parseDoc(content: string, format: string = "md"): { title: string; body: string } {
    const lines = content.split("\n");
    for (let i = 0; i < lines.length; i++) {
        const trimmed = lines[i].trim();
        if (!trimmed) continue;
        if (format === "txt" || trimmed.startsWith("#")) {
            return {
                title: trimmed.replace(/^#+\s*/, ""),
                body: lines.slice(i + 1).join("\n").replace(/^\n+/, ""),
            };
        }
        break;
    }
    return { title: "", body: content };
}

export function serializeDoc(title: string, body: string, format: string = "md"): string {
    const t = title.trim();
    if (!t) return body;
    return format === "txt" ? `${t}\n\n${body}` : `# ${t}\n\n${body}`;
}

// A markdown document editor with a separate title field and debounced,
// flush-on-unmount auto-save. Remount (via key) to switch documents.
export default function DocEditor({ read, write, onSaved, fallbackTitle, focusMode, focus: focusProp, format = "md" }: Props) {
    const focus = resolveFocusSettings(focusProp);
    // Which effects are active right now, folding in the "always" overrides.
    const eff = effectiveFocus(focus, !!focusMode);
    const [loaded, setLoaded] = useState(false);
    const [title, setTitle] = useState("");
    const [body, setBody] = useState("");
    const [caret, setCaret] = useState(0);
    // Which field the caret is in, so the title can dim while editing the body.
    const [editingTitle, setEditingTitle] = useState(false);
    const [saveState, setSaveState] = useState<SaveState>("idle");
    const [error, setError] = useState("");
    // Only reveal the scrollbar while the writer is actively scrolling, so it
    // never flashes during typewriter auto-scroll as lines wrap.
    const [scrolling, setScrolling] = useState(false);

    const saveTimer = useRef<number | undefined>(undefined);
    const scrollHideTimer = useRef<number | undefined>(undefined);
    const titleRef = useRef("");
    const bodyRef = useRef("");
    const dirtyRef = useRef(false);
    const textareaRef = useRef<HTMLTextAreaElement>(null);
    const backdropRef = useRef<HTMLDivElement>(null);
    const markerRef = useRef<HTMLSpanElement>(null);
    // A [start, end] selection to reapply after a Tab edit re-renders the
    // controlled textarea (otherwise the caret would jump to the end).
    const pendingSelRef = useRef<[number, number] | null>(null);

    useEffect(() => {
        read()
            .then((content) => {
                const parsed = parseDoc(content, format);
                titleRef.current = parsed.title;
                bodyRef.current = parsed.body;
                setTitle(parsed.title);
                setBody(parsed.body);
                setLoaded(true);
            })
            .catch((err) => setError(String(err)));
        return () => {
            window.clearTimeout(saveTimer.current);
            window.clearTimeout(scrollHideTimer.current);
            if (dirtyRef.current) {
                write(serializeDoc(titleRef.current, bodyRef.current, format)).catch(() => {});
            }
        };
    }, []);

    // A real scroll gesture (wheel/trackpad) reveals the scrollbar briefly;
    // programmatic typewriter scrolling never fires this, so it stays hidden.
    function onUserScroll() {
        setScrolling(true);
        window.clearTimeout(scrollHideTimer.current);
        scrollHideTimer.current = window.setTimeout(() => setScrolling(false), 900);
    }

    async function saveNow() {
        window.clearTimeout(saveTimer.current);
        const t = titleRef.current;
        const b = bodyRef.current;
        try {
            await write(serializeDoc(t, b, format));
            dirtyRef.current = false;
            setSaveState("saved");
            onSaved?.({ title: t.trim() || fallbackTitle, wordCount: countWords(b) });
        } catch (err) {
            setSaveState("error");
            setError(String(err));
        }
    }

    function scheduleSave() {
        dirtyRef.current = true;
        setSaveState("unsaved");
        window.clearTimeout(saveTimer.current);
        saveTimer.current = window.setTimeout(saveNow, AUTOSAVE_DELAY_MS);
    }

    // Drop the caret into the prose the moment focus mode opens.
    useEffect(() => {
        if (focusMode) textareaRef.current?.focus();
    }, [focusMode]);

    // Restore the selection after a Tab edit updates the controlled value.
    useLayoutEffect(() => {
        const sel = pendingSelRef.current;
        const ta = textareaRef.current;
        if (sel && ta) {
            ta.selectionStart = sel[0];
            ta.selectionEnd = sel[1];
            pendingSelRef.current = null;
        }
    });

    // Commit a Tab-driven edit and remember where the selection should land.
    function applyTabEdit(next: string, selStart: number, selEnd: number) {
        setBody(next);
        bodyRef.current = next;
        setCaret(selEnd);
        pendingSelRef.current = [selStart, selEnd];
        scheduleSave();
    }

    // Tab inserts a tab (or indents the selected lines); Shift+Tab outdents.
    // Without this, Tab would move focus out of the textarea instead.
    function onBodyKeyDown(e: React.KeyboardEvent<HTMLTextAreaElement>) {
        if (e.key !== "Tab") return;
        e.preventDefault();
        const ta = e.currentTarget;
        const value = ta.value;
        const start = ta.selectionStart;
        const end = ta.selectionEnd;

        // Plain caret, no selection: just drop a tab in.
        if (!e.shiftKey && start === end) {
            applyTabEdit(value.slice(0, start) + "\t" + value.slice(end), start + 1, start + 1);
            return;
        }

        // Otherwise operate on every line the selection touches.
        const from = value.lastIndexOf("\n", start - 1) + 1;
        const before = value.slice(0, from);
        const after = value.slice(end);
        const lines = value.slice(from, end).split("\n");

        if (e.shiftKey) {
            let firstRemoved = 0;
            let totalRemoved = 0;
            const out = lines.map((line, i) => {
                const m = line.match(/^(\t| {1,4})/);
                const removed = m ? m[0].length : 0;
                if (i === 0) firstRemoved = removed;
                totalRemoved += removed;
                return line.slice(removed);
            });
            applyTabEdit(before + out.join("\n") + after, Math.max(from, start - firstRemoved), end - totalRemoved);
        } else {
            const out = lines.map((line) => "\t" + line);
            applyTabEdit(before + out.join("\n") + after, start + 1, end + lines.length);
        }
    }

    // Keep the dim overlay aligned with the textarea's own scroll position.
    function syncBackdropScroll() {
        const ta = textareaRef.current;
        const bd = backdropRef.current;
        if (ta && bd) {
            bd.scrollTop = ta.scrollTop;
            bd.scrollLeft = ta.scrollLeft;
        }
    }

    // Typewriter scrolling: keep the line under the caret near the vertical
    // centre. The hidden marker rendered inside the backdrop sits exactly at the
    // caret, so its offset gives us the target scroll position.
    useLayoutEffect(() => {
        if (!eff.typewriter) {
            syncBackdropScroll();
            return;
        }
        const ta = textareaRef.current;
        const mk = markerRef.current;
        if (!ta || !mk) return;
        const target = mk.offsetTop - ta.clientHeight / 2;
        const max = ta.scrollHeight - ta.clientHeight;
        ta.scrollTop = Math.max(0, Math.min(target, max));
        syncBackdropScroll();
    }, [caret, body, eff.typewriter, loaded]);

    if (error && !loaded) {
        return (
            <div className="view">
                <p className="subtitle">{error}</p>
            </div>
        );
    }
    if (!loaded) return <div className="editor-pane" />;

    // Dim the title while the writer is down in the body (and the setting is on).
    const titleDimmed = eff.dimTitle && !editingTitle;
    const showStatus = !eff.hideWordCount;

    return (
        <>
            <input
                className={`editor-title ${titleDimmed ? "dim" : ""}`}
                value={title}
                onChange={(e) => {
                    setTitle(e.target.value);
                    titleRef.current = e.target.value;
                    scheduleSave();
                }}
                onFocus={() => setEditingTitle(true)}
                onBlur={() => setEditingTitle(false)}
                onKeyDown={blurOnEnter}
                placeholder="Title"
                spellCheck
            />
            <div className={`editor-wrap ${eff.dimSentences ? "dimming" : ""} ${eff.typewriter ? "typewriter" : ""} ${scrolling ? "scrolling" : ""}`}>
                <div className="editor-backdrop" ref={backdropRef} aria-hidden>
                    {renderBackdrop(body, caret, eff.dimSentences, eff.typewriter, markerRef)}
                </div>
                <textarea
                    ref={textareaRef}
                    className="editor"
                    value={body}
                    onChange={(e) => {
                        setBody(e.target.value);
                        bodyRef.current = e.target.value;
                        setCaret(e.target.selectionStart);
                        scheduleSave();
                    }}
                    onSelect={(e) => setCaret(e.currentTarget.selectionStart)}
                    onKeyDown={onBodyKeyDown}
                    onScroll={syncBackdropScroll}
                    onWheel={onUserScroll}
                    onFocus={() => setEditingTitle(false)}
                    spellCheck
                    placeholder="Start writing…"
                />
            </div>
            {showStatus && <div className="editor-status">
                <span>{countWords(body).toLocaleString()} words</span>
                <span className={`save-status ${saveState}`}>
                    {saveState === "unsaved" && "Saving…"}
                    {saveState === "saved" && "Saved"}
                    {saveState === "error" && `Could not save: ${error}`}
                </span>
            </div>}
        </>
    );
}

// Render the visible text behind the transparent textarea. When `dim` is set,
// each sentence is its own span so all but the active one can be faded. When
// `marker` is set (typewriter scrolling), the active span is split at the caret
// around a zero-size marker whose offset drives the scroll position.
function renderBackdrop(
    body: string,
    caret: number,
    dim: boolean,
    marker: boolean,
    markerRef: React.RefObject<HTMLSpanElement>
) {
    // A trailing zero-width char keeps the backdrop's height in step with the
    // textarea when the body ends in a newline (an empty last line would
    // otherwise collapse in the div but not in the textarea).
    const trailer = (
        <span key="trail" className="seg">
            {"​"}
        </span>
    );
    if (!dim && !marker) {
        return (
            <>
                {body}
                {trailer}
            </>
        );
    }
    const segs = segmentSentences(body);
    const nodes = segs.map((s, idx) => {
        const text = body.slice(s.start, s.end);
        const last = idx === segs.length - 1;
        const active = (caret >= s.start && caret < s.end) || (last && caret >= s.end);
        const cls = dim ? (active ? "seg active" : "seg dim") : "seg";
        if (marker && active) {
            const local = Math.max(0, Math.min(caret - s.start, text.length));
            // The marker gives typewriter scrolling the caret line's offsetTop.
            // On an empty line an empty span collapses (no line box) and its
            // offsetTop drifts to the top/bottom, so seed it with a zero-width
            // word joiner — harmless there since the line has nothing to wrap.
            // On a non-empty line inject nothing: the line's own text supplies
            // the box, and a stray char (absent from the textarea) would make
            // the backdrop wrap differently and drift out of alignment.
            const atLineStart = caret === 0 || body[caret - 1] === "\n";
            const atLineEnd = caret >= body.length || body[caret] === "\n";
            const emptyLine = atLineStart && atLineEnd;
            return (
                <span className={cls} key={idx}>
                    {text.slice(0, local)}
                    <span className="caret-marker" ref={markerRef}>
                        {emptyLine ? "⁠" : ""}
                    </span>
                    {text.slice(local)}
                </span>
            );
        }
        return (
            <span className={cls} key={idx}>
                {text}
            </span>
        );
    });
    nodes.push(trailer);
    return nodes;
}
