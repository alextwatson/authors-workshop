import { useEffect, useRef, useState } from "react";
import { ReadCharacter, ReadCodexEntry } from "../../wailsjs/go/main/App";
import { main } from "../../wailsjs/go/models";
import { Character, parseCharacter } from "../characters";
import { CodexEntry, parseCodexEntry } from "../codex";
import { useOverlayFocus } from "../ui";
import CharacterSheet from "./CharacterSheet";
import CodexSheet from "./CodexSheet";
import { SECTION_LABEL } from "./SearchOverlay";
import { Section } from "./Sidebar";

// A character or codex entry, addressed the way search results address them.
export interface LoreRef {
    section: Section;
    focusId: string;
}

const CODEX_PREFIX = "codex:";

// Whether a search result can be read over the manuscript. Everything else
// (chapters, the outline, maps, notes) needs its own page.
export function isLore({ section, focusId }: LoreRef): boolean {
    return (
        section === "characters" ||
        (section === "worldbuilding" && focusId.startsWith(CODEX_PREFIX))
    );
}

type Sheet =
    | { kind: "character"; character: Character }
    | { kind: "codex"; entry: CodexEntry }
    | { kind: "error"; message: string };

interface Props {
    project: main.Project;
    lore: LoreRef;
    // Goes up when search and replace rewrites files, so the sheet is read again.
    revision: number;
    onClose: () => void;
    // Leave the manuscript for the full page, where it can be edited.
    onOpenPage: () => void;
}

// A character or codex entry to read without leaving the chapter. The editor
// stays mounted underneath, so closing this lands back on the same cursor.
export default function LoreOverlay({ project, lore, revision, onClose, onOpenPage }: Props) {
    const [sheet, setSheet] = useState<Sheet | null>(null);
    const panelRef = useRef<HTMLDivElement>(null);
    useOverlayFocus(panelRef);

    const isCharacter = lore.section === "characters";
    const filename = isCharacter ? lore.focusId : lore.focusId.slice(CODEX_PREFIX.length);
    const fallbackName = filename.replace(/\.json$/, "");

    useEffect(() => {
        let live = true;
        setSheet(null);
        const load: Promise<Sheet> = isCharacter
            ? ReadCharacter(project.path, filename).then((json) => ({
                  kind: "character",
                  character: parseCharacter(json),
              }))
            : ReadCodexEntry(project.path, filename).then((json) => ({
                  kind: "codex",
                  entry: parseCodexEntry(json),
              }));
        load.catch((err): Sheet => ({ kind: "error", message: String(err) })).then(
            (next) => live && setSheet(next)
        );
        return () => {
            live = false;
        };
    }, [project.path, isCharacter, filename, revision]);

    return (
        <div
            className="search-backdrop"
            onMouseDown={(e) => {
                // Keep the click from taking focus off the page we return to.
                e.preventDefault();
                onClose();
            }}
        >
            <div
                className="search-panel lore-panel"
                ref={panelRef}
                tabIndex={-1}
                role="dialog"
                onMouseDown={(e) => e.stopPropagation()}
                onKeyDown={(e) => {
                    if (e.key !== "Escape") return;
                    e.preventDefault();
                    onClose();
                }}
            >
                <div className="lore-bar">
                    <button className="lore-action" onClick={onOpenPage}>
                        Open in {SECTION_LABEL[lore.section]}
                    </button>
                    <button className="lore-action" title="Close (Esc)" onClick={onClose}>
                        ✕
                    </button>
                </div>
                <div className="lore-body" key={lore.focusId}>
                    {sheet?.kind === "character" && (
                        <CharacterSheet
                            character={sheet.character}
                            fallbackName={fallbackName}
                            emptyText="Nothing filled in yet."
                        />
                    )}
                    {sheet?.kind === "codex" && (
                        <CodexSheet
                            entry={sheet.entry}
                            fallbackTitle={fallbackName}
                            emptyText="Nothing written yet."
                        />
                    )}
                    {sheet?.kind === "error" && <p className="view-empty">{sheet.message}</p>}
                </div>
            </div>
        </div>
    );
}
