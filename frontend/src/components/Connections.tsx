import { useEffect, useState } from "react";
import { Link, LinkKind, LinkTarget, listLinkTargets } from "../links";
import { blurOnEnter } from "../ui";

interface Props {
    projectPath: string;
    // The open document, so it isn't offered as a link to itself.
    self: { kind: LinkKind; filename: string };
    links: Link[];
    editing: boolean;
    onChange: (links: Link[]) => void;
    onOpen: (target: LinkTarget) => void;
}

// The connections section shared by character sheets and codex entries.
export default function Connections({
    projectPath,
    self,
    links,
    editing,
    onChange,
    onOpen,
}: Props) {
    const [targets, setTargets] = useState<LinkTarget[] | null>(null);
    const [error, setError] = useState("");

    useEffect(() => {
        listLinkTargets(projectPath)
            .then(setTargets)
            .catch((err) => setError(String(err)));
    }, [projectPath]);

    const find = (link: Link) =>
        targets?.find((t) => t.kind === link.kind && t.filename === link.target);
    const keyOf = (link: Link) => `${link.kind}:${link.target}`;

    if (!editing) {
        // A link whose target is in the Trash is hidden here, and comes back if
        // the target is restored.
        const live = links.flatMap((link) => {
            const target = find(link);
            return target ? [{ link, target }] : [];
        });
        if (live.length === 0) return null;
        return (
            <div className="view-section">
                <div className="attrs-heading">Connections</div>
                {live.map(({ link, target }) => (
                    <div className="view-connection" key={keyOf(link)}>
                        <button className="view-arc-link" onClick={() => onOpen(target)}>
                            {target.title} →
                        </button>
                        {link.note.trim() && <span>{link.note}</span>}
                    </div>
                ))}
            </div>
        );
    }

    const available = (targets ?? []).filter(
        (t) =>
            !(t.kind === self.kind && t.filename === self.filename) &&
            !links.some((l) => l.kind === t.kind && l.target === t.filename)
    );
    const group = (label: string, kind: LinkKind) => {
        const items = available.filter((t) => t.kind === kind);
        return items.length > 0 ? (
            <optgroup label={label}>
                {items.map((t) => (
                    <option key={t.filename} value={available.indexOf(t)}>
                        {t.title}
                    </option>
                ))}
            </optgroup>
        ) : null;
    };

    return (
        <div className="arc-section">
            <div className="attrs-heading">Connections</div>
            {links.map((link) => (
                <div className="arc-point-row" key={keyOf(link)}>
                    <span className="connection-title">
                        {find(link)?.title ?? (targets ? "(missing)" : "")}
                    </span>
                    <input
                        className="arc-point-text"
                        value={link.note}
                        placeholder="How they're connected (optional)"
                        onChange={(e) => {
                            const note = e.target.value;
                            onChange(links.map((l) => (l === link ? { ...l, note } : l)));
                        }}
                        onKeyDown={blurOnEnter}
                        spellCheck
                    />
                    <button
                        className="attr-remove"
                        title="Remove connection"
                        onClick={() => onChange(links.filter((l) => l !== link))}
                    >
                        ✕
                    </button>
                </div>
            ))}
            {available.length > 0 && (
                <select
                    className="attr-add"
                    value=""
                    onChange={(e) => {
                        const t = available[Number(e.target.value)];
                        onChange([...links, { kind: t.kind, target: t.filename, note: "" }]);
                    }}
                >
                    <option value="" disabled>
                        + Connect to…
                    </option>
                    {group("Characters", "character")}
                    {group("Codex", "codex")}
                </select>
            )}
            {error && <p className="arc-section-hint">{error}</p>}
        </div>
    );
}
