// Connections between codex entries and characters. A link stores the target's
// filename, so renaming the target never breaks it. The filename must stay a
// whole JSON string of its own: that's how the backend finds names that are still
// linked to, so it never gives a deleted file's name to a new one.

import {
    ListCharacters,
    ListCodexEntries,
    ReadCharacter,
    ReadCodexEntry,
} from "../wailsjs/go/main/App";
import { parseCharacter } from "./characters";
import { parseCodexEntry } from "./codex";

export type LinkKind = "character" | "codex";

export interface Link {
    kind: LinkKind;
    // The filename of the character or entry this points at.
    target: string;
    // How the two are connected, in the author's words (e.g. "sister of").
    note: string;
}

// Something that can be linked to.
export interface LinkTarget {
    kind: LinkKind;
    filename: string;
    title: string;
}

export function parseLinks(raw: unknown): Link[] {
    if (!Array.isArray(raw)) return [];
    return raw
        .filter(
            (l) =>
                l &&
                (l.kind === "character" || l.kind === "codex") &&
                typeof l.target === "string" &&
                l.target
        )
        .map((l) => ({ kind: l.kind, target: l.target, note: typeof l.note === "string" ? l.note : "" }));
}

// Everything in the project that can be linked to. A file that can't be read is
// left out rather than failing the whole list.
export async function listLinkTargets(projectPath: string): Promise<LinkTarget[]> {
    const [chars, entries] = await Promise.all([
        ListCharacters(projectPath),
        ListCodexEntries(projectPath),
    ]);
    const load = async (kind: LinkKind, filename: string): Promise<LinkTarget | null> => {
        try {
            const title =
                kind === "character"
                    ? parseCharacter(await ReadCharacter(projectPath, filename)).name
                    : parseCodexEntry(await ReadCodexEntry(projectPath, filename)).title;
            return { kind, filename, title: title.trim() || filename.replace(/\.json$/, "") };
        } catch {
            return null;
        }
    };
    const all = await Promise.all([
        ...chars.map((f) => load("character", f)),
        ...entries.map((f) => load("codex", f)),
    ]);
    return all.filter((t): t is LinkTarget => t !== null);
}
