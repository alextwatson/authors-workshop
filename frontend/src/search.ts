// Project-wide search. Everything the writer has typed — chapters, scenes,
// outline notes, character sheets, codex entries, map labels, sticky notes —
// is pulled into one in-memory index when the search panel opens, then filtered
// as they type. The index is rebuilt on each open, so it's always fresh and
// there's no cache to invalidate. Replace works from the same index: what search
// can find, it can rename.
//
// This lives in the frontend rather than the backend because every one of these
// JSON schemas is owned here and opaque to Go (see AGENTS.md); searching in Go
// would mean duplicating five parsers and keeping them in step forever. The
// existing bound read methods are enough.

import {
    ListChapters,
    ListCharacters,
    ListCodexEntries,
    ListParts,
    ListScenes,
    ReadAtlas,
    ReadChapter,
    ReadCharacter,
    ReadCodexEntry,
    ReadNoteBoard,
    ReadOutline,
    ReadScene,
    SetParts,
    WriteAtlas,
    WriteChapter,
    WriteCharacter,
    WriteCodexEntry,
    WriteNoteBoard,
    WriteOutline,
    WriteScene,
} from "../wailsjs/go/main/App";
import { main } from "../wailsjs/go/models";
import { parseAtlas, serializeAtlas } from "./atlas";
import { parseCharacter, serializeCharacter } from "./characters";
import { parseCodexEntry, serializeCodexEntry } from "./codex";
import { parseDoc, serializeDoc, TextMatch } from "./components/DocEditor";
import { Section } from "./components/Sidebar";
import { flushSaves } from "./flush";
import { Link } from "./links";
import { parseNoteBoard, serializeNoteBoard } from "./noteboard";
import { parseOutlines, serializeOutlines } from "./outline";

// A file behind the index. Its documents' fields edit one parsed copy of it, and
// `serialize` turns that copy back into the file's contents.
interface SourceFile {
    raw: string;
    read: () => Promise<string>;
    write: (content: string) => Promise<void>;
    serialize: () => string;
}

// A file as read, before it has a parsed copy to serialize.
type Source = Omit<SourceFile, "serialize">;

// One searchable thing the writer can navigate to. `focusId` is the value
// App.tsx hands the destination view to single out this document; its shape is
// per-section (see each view's focusId handling).
export interface SearchDoc {
    section: Section;
    focusId: string;
    // Short label for what this is ("Chapter", "Character", "Story point"…).
    kind: string;
    title: string;
    file: SourceFile;
    fields: SearchField[];
}

export interface SearchField {
    label: string;
    text: string;
    // Change this text in the parsed copy of its file.
    set: (text: string) => void;
}

// One document that matched, with a snippet around its first match. The snippet
// is split so the matched run can be wrapped in a <mark>.
export interface SearchHit {
    id: string;
    section: Section;
    focusId: string;
    kind: string;
    title: string;
    field: string;
    before: string;
    match: string;
    after: string;
    // Total matches in the whole document, so a chapter mentioning a name six
    // times can say so on its single row.
    count: number;
    // Where the match is, when the editor can select it (manuscript only).
    target: TextMatch | null;
}

// Characters of context shown either side of a match.
const SNIPPET_PAD = 44;
const MAX_HITS = 80;

// Results are grouped by section in this order — the manuscript is what the
// writer is usually looking for, the note board the most peripheral.
const SECTION_ORDER: Section[] = [
    "manuscript",
    "outline",
    "characters",
    "worldbuilding",
    "noteboard",
];

// A string property of a parsed file, as a searchable field. Blank ones drop out.
function field<K extends string>(label: string, owner: Record<K, string>, key: K): SearchField[] {
    const text = owner[key];
    if (!text || !text.trim()) return [];
    return [{ label, text, set: (next) => (owner[key] = next as Record<K, string>[K]) }];
}

// Only the notes: a link's target is a filename, not something the writer typed.
function linkNotes(links: Link[]): SearchField[] {
    return links.flatMap((l) => field("connections", l, "note"));
}

// --- matching ---------------------------------------------------------------

function snippetAt(text: string, index: number, length: number) {
    const start = Math.max(0, index - SNIPPET_PAD);
    const end = Math.min(text.length, index + length + SNIPPET_PAD);
    const clean = (s: string) => s.replace(/\s+/g, " ");
    return {
        before: (start > 0 ? "…" : "") + clean(text.slice(start, index)),
        match: clean(text.slice(index, index + length)),
        after: clean(text.slice(index + length, end)) + (end < text.length ? "…" : ""),
    };
}

// Every place `query` appears in `text`, ignoring case. A regex rather than
// lowercasing both sides, because lowercasing can change a string's length
// ("İ" becomes two characters) and shift every position after it.
function findAll(text: string, query: string): { start: number; end: number }[] {
    const pattern = new RegExp(query.replace(/[.*+?^${}()|[\]\\/]/g, "\\$&"), "giu");
    return [...text.matchAll(pattern)].map((m) => ({
        start: m.index!,
        end: m.index! + m[0].length,
    }));
}

// Case-insensitive substring search. Each document yields at most one hit, its
// first match, so a name used throughout the book doesn't bury everything else.
export function matchDocs(docs: SearchDoc[], query: string): SearchHit[] {
    const q = query.trim();
    if (!q) return [];

    type Ranked = SearchHit & { rank: number; order: number };
    const hits: Ranked[] = [];

    for (const doc of docs) {
        let first: { field: SearchField; start: number; end: number } | null = null;
        let count = 0;
        for (const f of doc.fields) {
            const found = findAll(f.text, q);
            if (!first && found.length > 0) first = { field: f, ...found[0] };
            count += found.length;
        }
        if (!first) continue;
        hits.push({
            id: `${doc.section}:${doc.kind}:${doc.focusId}:${first.field.label}`,
            section: doc.section,
            focusId: doc.focusId,
            kind: doc.kind,
            title: doc.title,
            field: first.field.label,
            ...snippetAt(first.field.text, first.start, first.end - first.start),
            count,
            target:
                doc.section === "manuscript" && doc.kind !== "Part"
                    ? {
                          field: first.field.label === "title" ? "title" : "text",
                          start: first.start,
                          end: first.end,
                      }
                    : null,
            // A match in the document's own name is almost always the one being
            // looked for, so those float to the top.
            rank: findAll(doc.title, q).length > 0 ? 0 : 1,
            order: SECTION_ORDER.indexOf(doc.section),
        });
    }

    hits.sort(
        (a, b) =>
            a.rank - b.rank ||
            a.order - b.order ||
            a.title.toLowerCase().localeCompare(b.title.toLowerCase())
    );
    return hits.slice(0, MAX_HITS).map(({ rank, order, ...hit }) => hit);
}

// --- replacing --------------------------------------------------------------

// One exact match in the replace preview.
export interface Occurrence {
    id: string;
    field: SearchField;
    file: SourceFile;
    start: number;
    end: number;
    before: string;
    match: string;
    after: string;
}

export interface OccurrenceGroup {
    doc: SearchDoc;
    items: Occurrence[];
}

const ENDS_IN_WORD = /[\p{L}\p{N}\p{M}_]$/u;
const STARTS_WITH_WORD = /^[\p{L}\p{N}\p{M}_]/u;

// Whether text[start, end) stands on its own rather than inside a longer word.
function isWholeWord(text: string, start: number, end: number): boolean {
    const word = text.slice(start, end);
    // Two units either side is enough to hold any one character.
    const before = text.slice(Math.max(0, start - 2), start);
    const after = text.slice(end, end + 2);
    return !(
        (STARTS_WITH_WORD.test(word) && ENDS_IN_WORD.test(before)) ||
        (ENDS_IN_WORD.test(word) && STARTS_WITH_WORD.test(after))
    );
}

// Everything a replace would touch, in book order. Stricter than search: only
// whole words with the same capitals, so renaming "Ash" leaves "ash" and
// "Ashes" alone. `others` counts the matches passed over for that reason.
export function findOccurrences(
    docs: SearchDoc[],
    query: string
): { groups: OccurrenceGroup[]; others: number } {
    const q = query.trim();
    const groups: OccurrenceGroup[] = [];
    let others = 0;
    if (!q) return { groups, others };
    docs.forEach((doc, d) => {
        const items: Occurrence[] = [];
        doc.fields.forEach((f, i) => {
            for (const { start, end } of findAll(f.text, q)) {
                if (f.text.slice(start, end) !== q || !isWholeWord(f.text, start, end)) {
                    others++;
                    continue;
                }
                const snippet = snippetAt(f.text, start, end - start);
                items.push({
                    // Includes the words around it, so if the project changes
                    // under the preview an unticked box can't move to another match.
                    id: `${d}:${i}:${start}:${snippet.before}|${snippet.after}`,
                    field: f,
                    file: doc.file,
                    start,
                    end,
                    ...snippet,
                });
            }
        });
        if (items.length > 0) groups.push({ doc, items });
    });
    return { groups, others };
}

// One file's contents before and after a replace. Swapping the two undoes it.
export interface FileChange {
    file: SourceFile;
    from: string;
    to: string;
}

// Replace the given occurrences on disk and return what changed, for undo. The
// index's parsed files are edited on the way, so rebuild it afterwards.
export async function replaceOccurrences(
    items: Occurrence[],
    replacement: string
): Promise<FileChange[]> {
    const byField = new Map<SearchField, Occurrence[]>();
    for (const item of items) {
        byField.set(item.field, [...(byField.get(item.field) ?? []), item]);
    }
    for (const [f, found] of byField) {
        let text = "";
        let from = 0;
        for (const { start, end } of found) {
            text += f.text.slice(from, start) + replacement;
            from = end;
        }
        f.set(text + f.text.slice(from));
    }
    const changes = [...new Set(items.map((item) => item.file))].map((file) => ({
        file,
        from: file.raw,
        to: file.serialize(),
    }));
    await writeChanges(changes);
    return changes;
}

export function undoReplace(changes: FileChange[]): Promise<void> {
    return writeChanges(changes.map(({ file, from, to }) => ({ file, from: to, to: from })));
}

// All or nothing: refuses if any file is no longer what the preview showed (a
// sync may have landed), and puts back what it wrote if a write fails.
async function writeChanges(changes: FileChange[]): Promise<void> {
    if (!(await flushSaves())) {
        throw new Error("The open page couldn't be saved, so nothing was changed.");
    }
    const current = await Promise.all(changes.map((c) => c.file.read()));
    if (current.some((content, i) => content !== changes[i].from)) {
        throw new Error("The project changed in the meantime, so nothing was changed. Check the preview again.");
    }
    const written: FileChange[] = [];
    try {
        for (const change of changes) {
            await change.file.write(change.to);
            written.push(change);
        }
    } catch (err) {
        const restored = await Promise.allSettled(written.map((c) => c.file.write(c.from)));
        throw new Error(
            restored.every((r) => r.status === "fulfilled")
                ? `Nothing was changed: ${err}`
                : `Only some files were changed: ${err}`
        );
    }
}

// --- index building ---------------------------------------------------------

function docFromManuscript(
    kind: "chapter" | "scene",
    info: main.ChapterInfo,
    source: Source,
    format: string
): SearchDoc {
    const doc = parseDoc(source.raw, format);
    return {
        section: "manuscript",
        focusId: `${kind}:${info.filename}`,
        kind: kind === "chapter" ? "Chapter" : "Scene",
        title: doc.title.trim() || info.title,
        file: { ...source, serialize: () => serializeDoc(doc.title, doc.body, format) },
        fields: [...field("title", doc, "title"), ...field("text", doc, "body")],
    };
}

// Part dividers, which live in order.json. Each opens the chapter it sits above.
function docsFromParts(source: Source): SearchDoc[] {
    const parts: main.ManuscriptPart[] = JSON.parse(source.raw || "[]");
    const file = { ...source, serialize: () => JSON.stringify(parts) };
    return parts.map((p) => ({
        section: "manuscript",
        focusId: `chapter:${p.before}`,
        kind: "Part",
        title: p.label,
        file,
        fields: field("title", p, "label"),
    }));
}

function docsFromOutline(source: Source, docTitles: Record<string, string>): SearchDoc[] {
    const outlines = parseOutlines(source.raw);
    const file = { ...source, serialize: () => serializeOutlines(outlines) };
    // With parallel plots in play, name the outline each result came from so
    // beats from different plots stay distinguishable — as CharactersView does.
    const many = outlines.length > 1;
    const label = (o: { name: string }, what: string) => (many ? `${o.name} · ${what}` : what);

    return outlines.flatMap((o) => [
        ...o.nodes.map((n) => {
            const isDoc = n.kind === "scene" || n.kind === "chapter";
            const kind = n.kind === "point" ? "Story point" : n.kind === "scene" ? "Scene" : "Chapter";
            return {
                section: "outline" as const,
                focusId: n.id,
                kind: label(o, kind),
                title: (isDoc ? docTitles[n.file] || n.title : n.title) || "Untitled",
                file,
                // A doc node's title and prose belong to the manuscript file,
                // which is indexed separately — only its outline-side notes are
                // new here, so results don't come in pairs.
                fields: [
                    ...(isDoc ? [] : field("title", n, "title")),
                    ...field("note", n, "note"),
                    ...field("tag", n, "tagLabel"),
                ],
            };
        }),
        ...o.groups.map((g) => ({
            section: "outline" as const,
            focusId: g.members[0] ?? "",
            kind: label(o, "Plot arc"),
            title: g.label || "Untitled arc",
            file,
            fields: [...field("label", g, "label"), ...field("note", g, "note")],
        })),
    ]);
}

function docFromCharacter(filename: string, source: Source): SearchDoc {
    const c = parseCharacter(source.raw);
    return {
        section: "characters",
        focusId: filename,
        kind: "Character",
        title: c.name.trim() || filename.replace(/\.json$/, ""),
        file: { ...source, serialize: () => serializeCharacter(c) },
        fields: [
            ...field("name", c, "name"),
            ...field("pronunciation", c, "pronunciation"),
            ...field("role", c, "role"),
            ...field("bio", c, "bio"),
            ...c.attrs.flatMap((a) => field(a.label.trim() || "attribute", a, "value")),
            ...c.arc.flatMap((p) => field("arc", p, "text")),
            ...linkNotes(c.links),
        ],
    };
}

function docFromCodexEntry(filename: string, source: Source): SearchDoc {
    const e = parseCodexEntry(source.raw);
    return {
        section: "worldbuilding",
        focusId: `codex:${filename}`,
        kind: "Codex",
        title: e.title.trim() || filename.replace(/\.json$/, ""),
        file: { ...source, serialize: () => serializeCodexEntry(e) },
        fields: [
            ...field("title", e, "title"),
            ...field("pronunciation", e, "pronunciation"),
            ...field("category", e, "category"),
            ...field("text", e, "body"),
            ...linkNotes(e.links),
        ],
    };
}

// One document per map. Its pins and regions can only be navigated to as a
// whole (the Atlas has no per-marker deep link), so their labels are pooled and
// the snippet shows which one matched.
function docsFromAtlas(source: Source): SearchDoc[] {
    const atlas = parseAtlas(source.raw);
    const file = { ...source, serialize: () => serializeAtlas(atlas) };
    return atlas.maps.map((m) => ({
        section: "worldbuilding",
        focusId: "atlas",
        kind: "Map",
        title: m.name,
        file,
        fields: [
            ...field("name", m, "name"),
            ...m.pins.flatMap((p) => field("places", p, "label")),
            ...m.regions.flatMap((r) => field("territories", r, "label")),
        ],
    }));
}

function docsFromNoteBoard(source: Source): SearchDoc[] {
    const board = parseNoteBoard(source.raw);
    const file = { ...source, serialize: () => serializeNoteBoard(board) };
    return board.notes.map((n) => {
        const firstLine = n.text.split("\n").find((l) => l.trim()) ?? "";
        return {
            section: "noteboard",
            focusId: n.id,
            kind: "Note",
            title: firstLine.trim().slice(0, 60) || "Empty note",
            file,
            fields: field("text", n, "text"),
        };
    });
}

// Read the whole project into a searchable index. Reads that fail are skipped
// rather than failing the search: a single unreadable file shouldn't make the
// rest of the project unfindable. (It comes back empty, so it has no matches and
// a replace never writes to it.)
export async function buildSearchIndex(project: main.Project): Promise<SearchDoc[]> {
    // The index comes from disk, so include words typed a moment ago.
    await flushSaves();

    const path = project.path;
    const format = project.meta.manuscriptFormat || "md";
    const load = async (
        read: () => Promise<string>,
        write: (content: string) => Promise<void>
    ): Promise<Source> => ({ raw: await read().catch(() => ""), read, write });

    const [chapters, scenes, charNames, codexNames] = await Promise.all([
        ListChapters(path).catch(() => [] as main.ChapterInfo[]),
        ListScenes(path).catch(() => [] as main.ChapterInfo[]),
        ListCharacters(path).catch(() => [] as string[]),
        ListCodexEntries(path).catch(() => [] as string[]),
    ]);

    const all = <T, D>(list: T[], toDoc: (item: T) => Promise<D>) => Promise.all(list.map(toDoc));

    const [chapterDocs, sceneDocs, parts, outline, charDocs, codexDocs, atlas, board] =
        await Promise.all([
            all(chapters, async (c) =>
                docFromManuscript(
                    "chapter",
                    c,
                    await load(
                        () => ReadChapter(path, c.filename),
                        (s) => WriteChapter(path, c.filename, s)
                    ),
                    format
                )
            ),
            all(scenes, async (c) =>
                docFromManuscript(
                    "scene",
                    c,
                    await load(
                        () => ReadScene(path, c.filename),
                        (s) => WriteScene(path, c.filename, s)
                    ),
                    format
                )
            ),
            load(
                async () => JSON.stringify(await ListParts(path)),
                (s) => SetParts(path, JSON.parse(s))
            ),
            load(() => ReadOutline(path), (s) => WriteOutline(path, s)),
            all(charNames, async (n) =>
                docFromCharacter(
                    n,
                    await load(() => ReadCharacter(path, n), (s) => WriteCharacter(path, n, s))
                )
            ),
            all(codexNames, async (n) =>
                docFromCodexEntry(
                    n,
                    await load(() => ReadCodexEntry(path, n), (s) => WriteCodexEntry(path, n, s))
                )
            ),
            load(() => ReadAtlas(path), (s) => WriteAtlas(path, s)),
            load(() => ReadNoteBoard(path), (s) => WriteNoteBoard(path, s)),
        ]);

    // Outline nodes that point at a scene/chapter borrow that file's title.
    const docTitles: Record<string, string> = {};
    for (const d of [...chapters, ...scenes]) docTitles[d.filename] = d.title;

    return [
        ...chapterDocs,
        ...sceneDocs,
        ...docsFromParts(parts),
        ...docsFromOutline(outline, docTitles),
        ...charDocs,
        ...codexDocs,
        ...docsFromAtlas(atlas),
        ...docsFromNoteBoard(board),
    ];
}
