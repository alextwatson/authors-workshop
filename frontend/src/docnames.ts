import { main } from "../wailsjs/go/models";

// The title a new chapter or scene starts with: "Chapter 5" after four others.
// Counted from the list rather than the filename, whose numbers skip ahead once
// something has been deleted (see NextFilename in docnames.go).
export function newDocTitle(kind: "chapter" | "scene", docs: main.ChapterInfo[]): string {
    const label = kind === "chapter" ? "Chapter" : "Scene";
    let max = docs.length;
    for (const d of docs) {
        const m = d.title.match(new RegExp(`^${label} (\\d+)$`));
        if (m) max = Math.max(max, parseInt(m[1], 10));
    }
    return `${label} ${max + 1}`;
}

// The title a manuscript doc falls back to when the writer leaves the field
// blank: "chapter-03.md" → "Chapter 3". Unnumbered files keep their name stem.
export function defaultDocTitle(kind: "chapter" | "scene", filename: string): string {
    const m = filename.match(/(\d+)/);
    if (!m) return filename.replace(/\.(md|txt)$/, "");
    return `${kind === "chapter" ? "Chapter" : "Scene"} ${parseInt(m[1], 10)}`;
}

export function newId(): string {
    return `${Date.now().toString(36)}-${Math.random().toString(36).slice(2, 8)}`;
}
