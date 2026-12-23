// Project-wide search. Everything the writer has typed — chapters, scenes,
// outline notes, character sheets, codex entries, map labels, sticky notes —
// is pulled into one in-memory index when the search panel opens, then filtered
// as they type. The index is rebuilt on each open, so it's always fresh and
// there's no cache to invalidate.
//
// This lives in the frontend rather than the backend because every one of these
// JSON schemas is owned here and opaque to Go (see AGENTS.md); searching in Go
// would mean duplicating five parsers and keeping them in step forever. The
// existing bound read methods are enough.

import {
    ListChapters,
    ListCharacters,
    ListCodexEntries,
    ListScenes,
    ReadAtlas,
    ReadChapter,
    ReadCharacter,
    ReadCodexEntry,
    ReadNoteBoard,
    ReadOutline,
    ReadScene,
} from "../wailsjs/go/main/App";
import { main } from "../wailsjs/go/models";
import { parseAtlas } from "./atlas";
import { parseCharacter } from "./characters";
import { parseCodexEntry } from "./codex";
import { parseDoc } from "./components/DocEditor";
import { Section } from "./components/Sidebar";
import { Link } from "./links";
import { parseNoteBoard } from "./noteboard";
import { parseOutlines } from "./outline";

// One searchable thing the writer can navigate to. `focusId` is the value
// App.tsx hands the destination view to single out this document; its shape is
// per-section (see each view's focusId handling).
export interface SearchDoc {
    section: Section;
    focusId: string;
    // Short label for what this is ("Chapter", "Character", "Story point"…).
    kind: string;
    title: string;
    fields: SearchField[];
}

export interface SearchField {
    label: string;
    text: string;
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

function field(label: string, text: string): SearchField[] {
    return text && text.trim() ? [{ label, text }] : [];
}

function linkNotes(links: Link[]): SearchField[] {
    return field("connections", links.map((l) => l.note.trim()).filter(Boolean).join(" · "));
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

// Case-insensitive substring search. Each document yields at most one hit — its
// first match — because opening a result opens the whole document; there's no
// scroll-to-offset to make per-occurrence rows land anywhere different.
export function matchDocs(docs: SearchDoc[], query: string): SearchHit[] {
    const q = query.trim().toLowerCase();
    if (!q) return [];

    type Ranked = SearchHit & { rank: number; order: number };
    const hits: Ranked[] = [];

    for (const doc of docs) {
        let first: { field: SearchField; index: number } | null = null;
        let count = 0;
        for (const f of doc.fields) {
            const hay = f.text.toLowerCase();
            let from = 0;
            for (;;) {
                const i = hay.indexOf(q, from);
                if (i < 0) break;
                if (!first) first = { field: f, index: i };
                count++;
                from = i + q.length;
            }
        }
        if (!first) continue;
        hits.push({
            id: `${doc.section}:${doc.focusId}:${first.field.label}`,
            section: doc.section,
            focusId: doc.focusId,
            kind: doc.kind,
            title: doc.title,
            field: first.field.label,
            ...snippetAt(first.field.text, first.index, q.length),
            count,
            // A match in the document's own name is almost always the one being
            // looked for, so those float to the top.
            rank: doc.title.toLowerCase().includes(q) ? 0 : 1,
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

// --- index building ---------------------------------------------------------

function docsFromManuscript(
    kind: "chapter" | "scene",
    infos: main.ChapterInfo[],
    contents: string[],
    format: string
): SearchDoc[] {
    return infos.map((info, i) => {
        const { title, body } = parseDoc(contents[i], format);
        return {
            section: "manuscript" as const,
            focusId: `${kind}:${info.filename}`,
            kind: kind === "chapter" ? "Chapter" : "Scene",
            title: title.trim() || info.title,
            fields: [...field("title", title), ...field("text", body)],
        };
    });
}

function docsFromOutline(json: string, docTitles: Record<string, string>): SearchDoc[] {
    const outlines = parseOutlines(json);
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
                // A doc node's title and prose belong to the manuscript file,
                // which is indexed separately — only its outline-side notes are
                // new here, so results don't come in pairs.
                fields: [
                    ...(isDoc ? [] : field("title", n.title)),
                    ...field("note", n.note),
                    ...field("tag", n.tagLabel),
                ],
            };
        }),
        ...o.groups.map((g) => ({
            section: "outline" as const,
            focusId: g.members[0] ?? "",
            kind: label(o, "Plot arc"),
            title: g.label || "Untitled arc",
            fields: [...field("label", g.label), ...field("note", g.note)],
        })),
    ]);
}

function docFromCharacter(filename: string, json: string): SearchDoc {
    const c = parseCharacter(json);
    return {
        section: "characters",
        focusId: filename,
        kind: "Character",
        title: c.name.trim() || filename.replace(/\.json$/, ""),
        fields: [
            ...field("name", c.name),
            ...field("pronunciation", c.pronunciation),
            ...field("role", c.role),
            ...field("bio", c.bio),
            ...c.attrs.flatMap((a) => field(a.label.trim() || "attribute", a.value)),
            ...field("arc", c.arc.map((p) => p.text).join(" · ")),
            ...linkNotes(c.links),
        ],
    };
}

function docFromCodexEntry(filename: string, json: string): SearchDoc {
    const e = parseCodexEntry(json);
    return {
        section: "worldbuilding",
        focusId: `codex:${filename}`,
        kind: "Codex",
        title: e.title.trim() || filename.replace(/\.json$/, ""),
        fields: [
            ...field("title", e.title),
            ...field("pronunciation", e.pronunciation),
            ...field("category", e.category),
            ...field("text", e.body),
            ...linkNotes(e.links),
        ],
    };
}

// One document per map. Its pins and regions can only be navigated to as a
// whole (the Atlas has no per-marker deep link), so their labels are pooled and
// the snippet shows which one matched.
function docsFromAtlas(json: string): SearchDoc[] {
    return parseAtlas(json).maps.map((m) => ({
        section: "worldbuilding" as const,
        focusId: "atlas",
        kind: "Map",
        title: m.name,
        fields: [
            ...field("name", m.name),
            ...field("places", m.pins.map((p) => p.label).filter(Boolean).join(", ")),
            ...field("territories", m.regions.map((r) => r.label).filter(Boolean).join(", ")),
        ],
    }));
}

function docsFromNoteBoard(json: string): SearchDoc[] {
    return parseNoteBoard(json).notes.map((n) => {
        const firstLine = n.text.split("\n").find((l) => l.trim()) ?? "";
        return {
            section: "noteboard" as const,
            focusId: n.id,
            kind: "Note",
            title: firstLine.trim().slice(0, 60) || "Empty note",
            fields: field("text", n.text),
        };
    });
}

// Read the whole project into a searchable index. Reads that fail are skipped
// rather than failing the search: a single unreadable file shouldn't make the
// rest of the project unfindable.
export async function buildSearchIndex(project: main.Project): Promise<SearchDoc[]> {
    const path = project.path;
    const format = project.meta.manuscriptFormat || "md";
    const read = (p: Promise<string>) => p.catch(() => "");

    const [chapters, scenes, outlineJson, charNames, codexNames, atlasJson, boardJson] =
        await Promise.all([
            ListChapters(path).catch(() => [] as main.ChapterInfo[]),
            ListScenes(path).catch(() => [] as main.ChapterInfo[]),
            read(ReadOutline(path)),
            ListCharacters(path).catch(() => [] as string[]),
            ListCodexEntries(path).catch(() => [] as string[]),
            read(ReadAtlas(path)),
            read(ReadNoteBoard(path)),
        ]);

    const [chapterText, sceneText, charJson, codexJson] = await Promise.all([
        Promise.all(chapters.map((c) => read(ReadChapter(path, c.filename)))),
        Promise.all(scenes.map((s) => read(ReadScene(path, s.filename)))),
        Promise.all(charNames.map((n) => read(ReadCharacter(path, n)))),
        Promise.all(codexNames.map((n) => read(ReadCodexEntry(path, n)))),
    ]);

    // Outline nodes that point at a scene/chapter borrow that file's title.
    const docTitles: Record<string, string> = {};
    for (const d of [...chapters, ...scenes]) docTitles[d.filename] = d.title;

    return [
        ...docsFromManuscript("chapter", chapters, chapterText, format),
        ...docsFromManuscript("scene", scenes, sceneText, format),
        ...docsFromOutline(outlineJson, docTitles),
        ...charNames.map((n, i) => docFromCharacter(n, charJson[i])),
        ...codexNames.map((n, i) => docFromCodexEntry(n, codexJson[i])),
        ...docsFromAtlas(atlasJson),
        ...docsFromNoteBoard(boardJson),
    ];
}
