import { ReactNode } from "react";
import { Character, scaleFraction } from "../characters";

export interface OutlineMoment {
    id: string;
    label: string;
}

interface Props {
    character: Character;
    fallbackName: string;
    emptyText: string;
    // Outline objects the arc's beats link to. Left out where there's nowhere
    // to jump, which shows the beats without their links.
    outlineMoments?: OutlineMoment[];
    onJumpToOutline?: (outlineId: string) => void;
    // Shown after the sheet: the character page puts its connections here.
    children?: ReactNode;
}

// A character laid out for reading. Shared by the character page and the panel
// that opens over the manuscript.
export default function CharacterSheet({
    character,
    fallbackName,
    emptyText,
    outlineMoments = [],
    onJumpToOutline,
    children,
}: Props) {
    return (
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
                                            onClick={() => onJumpToOutline?.(point.outlineId)}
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

            {children}

            {!character.role.trim() &&
                !character.bio.trim() &&
                character.attrs.length === 0 &&
                character.arc.length === 0 &&
                character.links.length === 0 && (
                    <p className="view-empty">{emptyText}</p>
                )}
        </div>
    );
}
