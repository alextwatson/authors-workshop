// Trashing pieces of a document — a story point, a sticky note, a map pin —
// rather than whole files. The backend stores the payload opaquely (it doesn't
// know these schemas); this module owns what goes in and how it comes back out,
// mirroring the way outline.ts / noteboard.ts / atlas.ts own their own formats.
//
// Deleting a single word inside a document is not covered, and shouldn't be:
// that's what the editor's own undo is for. This is for the deletes that
// otherwise leave nothing behind.

import {
    DeleteItem,
    ListParts,
    ReadAtlas,
    ReadCharacter,
    ReadNoteBoard,
    ReadOutline,
    SetParts,
    WriteAtlas,
    WriteCharacter,
    WriteNoteBoard,
    WriteOutline,
} from "../wailsjs/go/main/App";
import { main } from "../wailsjs/go/models";
import { parseAtlas, serializeAtlas } from "./atlas";
import { parseCharacter, serializeCharacter } from "./characters";
import { parseNoteBoard, serializeNoteBoard, StickyNote, Thread } from "./noteboard";
import { parseOutlines, serializeOutlines } from "./outline";

export type ItemKind =
    | "outline-node"
    | "outline-group"
    | "outline"
    | "note"
    | "thread"
    | "pin"
    | "region"
    | "map"
    | "char-attr"
    | "char-arc"
    | "part";

// What each kind is called in the Trash list, and the glyph it shows with —
// reusing the glyphs each view already uses for the same thing.
export const ITEM_LABEL: Record<ItemKind, string> = {
    "outline-node": "story point",
    "outline-group": "plot arc",
    outline: "outline",
    note: "sticky note",
    thread: "thread",
    pin: "map pin",
    region: "territory",
    map: "map",
    "char-attr": "attribute",
    "char-arc": "arc beat",
    part: "part divider",
};

export const ITEM_GLYPH: Record<ItemKind, string> = {
    "outline-node": "•",
    "outline-group": "}",
    outline: "⌇",
    note: "▢",
    thread: "∿",
    pin: "⬤",
    region: "◇",
    map: "🗺",
    "char-attr": "▤",
    "char-arc": "↗",
    part: "¶",
};

export function isItemKind(kind: string): kind is ItemKind {
    return kind in ITEM_LABEL;
}

// `parent` is the id of whatever contained the item (the outline it sat in, the
// map it was pinned to, the character sheet it belonged to) — empty when the
// item sits at the top level. `index` is where it was, so restoring puts it
// back in place rather than at the end.
export interface TrashPayload {
    parent: string;
    index: number;
    item: any;
}

// File a deleted item away. Failures are deliberately swallowed by callers:
// losing the trash copy shouldn't block the delete the writer asked for.
export function trashItem(
    projectPath: string,
    kind: ItemKind,
    title: string,
    payload: TrashPayload
): Promise<void> {
    return DeleteItem(projectPath, kind, title, JSON.stringify(payload));
}

function insertAt<T>(list: T[], index: number, item: T): T[] {
    const at = Math.max(0, Math.min(index, list.length));
    return [...list.slice(0, at), item, ...list.slice(at)];
}

// A short label for the trash list. Falls back to the kind's own name so an
// untitled story point doesn't show up as a blank row.
export function itemTitle(kind: ItemKind, text: string): string {
    const clean = text.replace(/\s+/g, " ").trim();
    if (!clean) return `Untitled ${ITEM_LABEL[kind]}`;
    return clean.length > 70 ? clean.slice(0, 70) + "…" : clean;
}

// Put an item back where it came from. Throws with a readable message when its
// container is gone — restoring a pin to a map that's since been deleted can't
// silently succeed.
export async function restoreItem(
    projectPath: string,
    kind: ItemKind,
    content: string
): Promise<void> {
    const { parent, index, item }: TrashPayload = JSON.parse(content);

    switch (kind) {
        case "outline-node":
        case "outline-group":
        case "outline": {
            const outlines = parseOutlines(await ReadOutline(projectPath));
            if (kind === "outline") {
                await WriteOutline(projectPath, serializeOutlines(insertAt(outlines, index, item)));
                return;
            }
            // Fall back to the first outline if the one it came from is gone,
            // so the writing survives even when its plot didn't.
            const owner = outlines.find((o) => o.id === parent) ?? outlines[0];
            if (!owner) throw new Error("There's no outline to restore this into.");
            if (kind === "outline-node") owner.nodes = insertAt(owner.nodes, index, item);
            else owner.groups = insertAt(owner.groups, index, item);
            await WriteOutline(projectPath, serializeOutlines(outlines));
            return;
        }

        case "note":
        case "thread": {
            const board = parseNoteBoard(await ReadNoteBoard(projectPath));
            if (kind === "note") {
                // A note carries the threads that were cut when it went; they
                // come back only where the note at the other end still exists.
                board.notes = insertAt(board.notes, index, item.note as StickyNote);
                const live = new Set(board.notes.map((n) => n.id));
                for (const t of (item.threads ?? []) as Thread[]) {
                    if (live.has(t.from) && live.has(t.to) && !board.threads.some((x) => x.id === t.id)) {
                        board.threads.push(t);
                    }
                }
            } else {
                const live = new Set(board.notes.map((n) => n.id));
                if (!live.has(item.from) || !live.has(item.to)) {
                    throw new Error("One of the notes this thread connected is gone.");
                }
                board.threads = insertAt(board.threads, index, item as Thread);
            }
            await WriteNoteBoard(projectPath, serializeNoteBoard(board));
            return;
        }

        case "pin":
        case "region":
        case "map": {
            const atlas = parseAtlas(await ReadAtlas(projectPath));
            if (kind === "map") {
                atlas.maps = insertAt(atlas.maps, index, item);
            } else {
                const owner = atlas.maps.find((m) => m.id === parent);
                if (!owner) throw new Error("The map this belonged to is gone.");
                if (kind === "pin") owner.pins = insertAt(owner.pins, index, item);
                else owner.regions = insertAt(owner.regions, index, item);
            }
            await WriteAtlas(projectPath, serializeAtlas(atlas));
            return;
        }

        case "char-attr":
        case "char-arc": {
            let raw = "";
            try {
                raw = await ReadCharacter(projectPath, parent);
            } catch {
                throw new Error("The character sheet this belonged to is gone.");
            }
            const character = parseCharacter(raw);
            if (kind === "char-attr") character.attrs = insertAt(character.attrs, index, item);
            else character.arc = insertAt(character.arc, index, item);
            await WriteCharacter(projectPath, parent, serializeCharacter(character));
            return;
        }

        case "part": {
            const parts = await ListParts(projectPath);
            const restored = insertAt(parts, index, main.ManuscriptPart.createFrom(item));
            await SetParts(projectPath, restored);
            return;
        }
    }
}
