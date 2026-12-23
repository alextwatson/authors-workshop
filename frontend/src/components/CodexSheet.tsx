import { ReactNode } from "react";
import { CodexEntry } from "../codex";

interface Props {
    entry: CodexEntry;
    fallbackTitle: string;
    emptyText: string;
    // Shown after the entry: the codex page puts its connections here.
    children?: ReactNode;
}

// Split a line into runs, rendering **bold** spans as <strong>.
function renderInline(text: string) {
    return text.split(/(\*\*[\s\S]+?\*\*)/g).map((part, i) => {
        const b = part.match(/^\*\*([\s\S]+?)\*\*$/);
        return b ? <strong key={i}>{b[1]}</strong> : part;
    });
}

// Render the read view of the body: bullet lines get a hanging indent (so
// wrapped overhang aligns under the text), with nesting from leading spaces.
function renderBody(body: string) {
    return body.split("\n").map((line, i) => {
        const m = line.match(/^(\s*)([•▪★])\s?(.*)$/);
        if (m) {
            const level = Math.floor(m[1].length / 4);
            return (
                <div
                    key={i}
                    className="codex-view-bullet"
                    style={{ marginLeft: `${level * 1.4}em` }}
                >
                    {`${m[2]} `}
                    {renderInline(m[3])}
                </div>
            );
        }
        if (line.trim() === "") return <div key={i} className="codex-view-gap" />;
        return (
            <div key={i} className="codex-view-line">
                {renderInline(line)}
            </div>
        );
    });
}

// A codex entry laid out for reading. Shared by the codex page and the panel
// that opens over the manuscript.
export default function CodexSheet({ entry, fallbackTitle, emptyText, children }: Props) {
    return (
        <div className="sheet-view">
            <h1 className="view-name">{entry.title.trim() || fallbackTitle}</h1>
            {entry.pronunciation.trim() && (
                <div className="view-pronunciation">{entry.pronunciation}</div>
            )}
            {entry.category.trim() && (
                <div className="view-role">{entry.category}</div>
            )}
            {entry.body.trim() ? (
                <div className="view-bio codex-body">{renderBody(entry.body)}</div>
            ) : (
                <p className="view-empty">{emptyText}</p>
            )}
            {children}
        </div>
    );
}
