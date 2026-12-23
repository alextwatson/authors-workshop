import { useEffect, useLayoutEffect, useRef, useState } from "react";
import { main } from "../../wailsjs/go/models";
import { useFlush } from "../flush";
import { effectiveFocus, resolveFocusSettings } from "../focus";
import { blurOnEnter } from "../ui";

// Imperative escape hatch for the parent: drop any unsaved changes so the
// flush-on-unmount save won't rewrite a file the parent is about to delete or
// rename on disk (which would silently resurrect it).
export interface DocEditorHandle {
    discard: () => void;
}

// A run of text in a document's title or body, for search to select on arrival.
export interface TextMatch {
    field: "title" | "text";
    start: number;
    end: number;
}

// Where the writer was in a document: their selection and scroll position.
export interface DocPlace {
    start: number;
    end: number;
    scrollTop: number;
}

interface Props {
    read: () => Promise<string>;
    write: (content: string) => Promise<void>;
    onSaved?: (info: { title: string; wordCount: number }) => void;
    // Title written to disk when the writer leaves the title field blank, so a
    // document's first prose line can never be mistaken for its title.
    fallbackTitle: string;
    handleRef?: React.MutableRefObject<DocEditorHandle | null>;
    // When on, every sentence but the one under the caret is dimmed and the
    // current line is kept vertically centered (typewriter scrolling).
    focusMode?: boolean;
    // The user's focus-mode preferences (dim amount, typewriter, etc.). Omitted
    // outside the manuscript (e.g. the outline editor), where focus mode is off.
    focus?: main.FocusSettings;
    // How the document is stored: "md" (title as a "# " heading) or "txt"
    // (title on the first line). Defaults to markdown.
    format?: string;
    // Text to select and scroll to once the document is loaded. The parent
    // drops it when told it's been shown, so it only ever lands once.
    match?: TextMatch | null;
    onMatchShown?: () => void;
    // Put the caret back here once the document loads.
    initialPlace?: DocPlace;
    // Reports where the writer was as the editor closes.
    onLeave?: (place: DocPlace) => void;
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
    // Textareas only hold "\n", so settle on it here: a position in the parsed
    // body is then the same position in the editor.
    content = content.replace(/\r\n?/g, "\n");
    const lines = content.split("\n");
    for (let i = 0; i < lines.length; i++) {
        const trimmed = lines[i].trim();
        if (!trimmed) continue;
        if (format === "txt" || trimmed.startsWith("#")) {
            const rest = lines.slice(i + 1);
            // Drop only the single blank separator serializeDoc writes, so
            // blank lines the writer keeps at the top of the body survive.
            if (rest.length > 0 && rest[0].trim() === "") rest.shift();
            return {
                // A txt title keeps a leading "#" — it's prose, not markdown.
                title: format === "txt" ? trimmed : trimmed.replace(/^#+\s*/, ""),
                body: rest.join("\n"),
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
export default function DocEditor({ read, write, onSaved, fallbackTitle, handleRef, focusMode, focus: focusProp, format = "md", match, onMatchShown, initialPlace, onLeave }: Props) {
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
    const titleInputRef = useRef<HTMLInputElement>(null);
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
                if (initialPlace) setCaret(initialPlace.start);
                setLoaded(true);
            })
            .catch((err) => setError(String(err)));
        return () => {
            window.clearTimeout(saveTimer.current);
            window.clearTimeout(scrollHideTimer.current);
            if (dirtyRef.current) {
                const t = titleRef.current.trim() || fallbackTitle;
                const b = bodyRef.current;
                write(serializeDoc(t, b, format))
                    // Keep the chapter list's title/word count fresh even when
                    // the save happened on the way out.
                    .then(() => onSaved?.({ title: t, wordCount: countWords(b) }))
                    .catch(() => {});
            }
        };
    }, []);

    // A layout effect, because the textarea is already gone by the time an
    // ordinary effect cleans up.
    useLayoutEffect(
        () => () => {
            const ta = textareaRef.current;
            if (!ta) return;
            onLeave?.({ start: ta.selectionStart, end: ta.selectionEnd, scrollTop: ta.scrollTop });
        },
        []
    );

    // Return to the writer's place. Runs before typewriter centering below,
    // which has the last word on scrolling when it's on.
    useLayoutEffect(() => {
        const ta = textareaRef.current;
        if (!loaded || !initialPlace || !ta) return;
        ta.setSelectionRange(initialPlace.start, initialPlace.end);
        ta.focus({ preventScroll: true });
        ta.scrollTop = initialPlace.scrollTop;
    }, [loaded]);

    // Hand the parent a way to drop pending edits before it deletes or renames
    // the file, so the flush above can't recreate it.
    useEffect(() => {
        if (!handleRef) return;
        handleRef.current = {
            discard: () => {
                dirtyRef.current = false;
                window.clearTimeout(saveTimer.current);
            },
        };
        return () => {
            handleRef.current = null;
        };
    }, [handleRef]);

    // A real scroll gesture (wheel/trackpad) reveals the scrollbar briefly;
    // programmatic typewriter scrolling never fires this, so it stays hidden.
    function onUserScroll() {
        setScrolling(true);
        window.clearTimeout(scrollHideTimer.current);
        scrollHideTimer.current = window.setTimeout(() => setScrolling(false), 900);
    }

    async function saveNow() {
        window.clearTimeout(saveTimer.current);
        const t = titleRef.current.trim() || fallbackTitle;
        const b = bodyRef.current;
        try {
            await write(serializeDoc(t, b, format));
            dirtyRef.current = false;
            setSaveState("saved");
            onSaved?.({ title: t, wordCount: countWords(b) });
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

    // Drop the caret into the prose the moment focus mode opens.
    useEffect(() => {
        if (focusMode) textareaRef.current?.focus();
    }, [focusMode]);

    // Re-run typewriter centering when the window changes size — the caret
    // line's offset moves as the text re-wraps.
    const [resizeTick, setResizeTick] = useState(0);
    useEffect(() => {
        const onResize = () => setResizeTick((t) => t + 1);
        window.addEventListener("resize", onResize);
        return () => window.removeEventListener("resize", onResize);
    }, []);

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

    // Commit a Tab-driven edit: replace [replaceStart, replaceEnd) with
    // `insert` and land the selection on [selStart, selEnd]. Goes through
    // execCommand where available so the edit joins the textarea's native undo
    // history — committing via setState would wipe the undo stack.
    function applyTabEdit(
        ta: HTMLTextAreaElement,
        replaceStart: number,
        replaceEnd: number,
        insert: string,
        selStart: number,
        selEnd: number
    ) {
        ta.setSelectionRange(replaceStart, replaceEnd);
        let ok = false;
        try {
            ok = insert
                ? document.execCommand("insertText", false, insert)
                : document.execCommand("delete");
        } catch {
            ok = false;
        }
        if (ok) {
            // execCommand fired the input event, so onChange has already
            // committed the new value and scheduled the save.
            ta.setSelectionRange(selStart, selEnd);
        } else {
            const value = ta.value;
            const next = value.slice(0, replaceStart) + insert + value.slice(replaceEnd);
            setBody(next);
            bodyRef.current = next;
            scheduleSave();
        }
        setCaret(selEnd);
        pendingSelRef.current = [selStart, selEnd];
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
            applyTabEdit(ta, start, end, "\t", start + 1, start + 1);
            return;
        }

        // Otherwise operate on every line the selection touches.
        const from = value.lastIndexOf("\n", start - 1) + 1;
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
            if (totalRemoved === 0) return; // nothing to outdent; keep undo untouched
            applyTabEdit(ta, from, end, out.join("\n"), Math.max(from, start - firstRemoved), end - totalRemoved);
        } else {
            const out = lines.map((line) => "\t" + line);
            applyTabEdit(ta, from, end, out.join("\n"), start + 1, end + lines.length);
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
        // The backdrop's top padding means a real caret line never sits at
        // offset 0, so 0 past the start means the marker couldn't be measured.
        // Stay put rather than jumping to the top of the chapter.
        if (mk.offsetTop <= 0 && caret > 0) {
            syncBackdropScroll();
            return;
        }
        const target = mk.offsetTop - ta.clientHeight / 2;
        const max = ta.scrollHeight - ta.clientHeight;
        ta.scrollTop = Math.max(0, Math.min(target, max));
        syncBackdropScroll();
    }, [caret, body, eff.typewriter, loaded, resizeTick]);

    // Select the text a search result pointed at and bring it to the middle of
    // the page. A textarea can't say where its text sits, but the backdrop
    // mirrors it line for line, so measure there.
    useEffect(() => {
        if (!loaded || !match) return;
        const ta = textareaRef.current;
        const bd = backdropRef.current;
        if (match.field === "title") {
            titleInputRef.current?.focus();
            titleInputRef.current?.setSelectionRange(match.start, match.end);
        } else if (ta && bd) {
            ta.focus({ preventScroll: true });
            ta.setSelectionRange(match.start, match.end);
            setCaret(match.start);
            const top = textTop(bd, match.start);
            if (top !== null) ta.scrollTop = top - ta.clientHeight / 2;
            syncBackdropScroll();
        }
        onMatchShown?.();
    }, [loaded, match]);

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
    // A failed save always breaks through, even when focus mode hides the bar —
    // otherwise a writer could lose work without ever seeing a warning.
    const showStatus = !eff.hideWordCount || saveState === "error";

    return (
        <>
            <input
                ref={titleInputRef}
                className={`editor-title ${titleDimmed ? "dim" : ""}`}
                value={title}
                onChange={(e) => {
                    setTitle(e.target.value);
                    titleRef.current = e.target.value;
                    scheduleSave();
                }}
                onFocus={() => setEditingTitle(true)}
                onBlur={() => {
                    setEditingTitle(false);
                    // Saves fall back to the default title rather than writing
                    // a blank one; mirror that in the field so screen and disk
                    // agree.
                    if (!title.trim()) {
                        setTitle(fallbackTitle);
                        titleRef.current = fallbackTitle;
                    }
                }}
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

// How far down an element's scrollable content the character at `offset` sits.
function textTop(el: HTMLElement, offset: number): number | null {
    const walker = document.createTreeWalker(el, NodeFilter.SHOW_TEXT);
    for (let node = walker.nextNode(); node; node = walker.nextNode()) {
        const length = node.nodeValue?.length ?? 0;
        if (offset < length) {
            const range = document.createRange();
            range.setStart(node, offset);
            range.setEnd(node, offset + 1);
            return range.getBoundingClientRect().top - el.getBoundingClientRect().top + el.scrollTop;
        }
        offset -= length;
    }
    return null;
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
        // Keyed by length so every edit swaps in a fresh node rather than
        // patching one in place: older WebKit, on deleting a line's last
        // character, repaints only the now zero-width line and leaves the old
        // glyph on screen. A removed node always repaints its whole old area.
        return (
            <>
                <span key={body.length}>{body}</span>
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
            // space — harmless there since the line has nothing to wrap. (Not a
            // word joiner: older WebKit drops that entirely, leaving no box.)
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
                        {emptyLine ? "​" : ""}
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
