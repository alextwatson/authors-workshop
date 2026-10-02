// The size of all the app's text, as one scale factor. It's a preference of the
// writer's eyes, not of a book, so it's app-wide and lives in localStorage rather
// than project.json. Applied as the --text-scale CSS variable that every
// font-size in style.css multiplies by; layout sizes stay fixed.

const STORAGE_KEY = "authorsWorkshop.textScale";

// Steps the A−/A+ buttons move through. 1 is the original size.
export const TEXT_SCALES = [0.85, 0.9, 1, 1.1, 1.2, 1.3, 1.45, 1.6, 1.75];
export const DEFAULT_TEXT_SCALE = 1;

export function loadTextScale(): number {
    try {
        const n = Number(localStorage.getItem(STORAGE_KEY));
        if (TEXT_SCALES.includes(n)) return n;
    } catch {
        // storage unavailable: fall back to the default
    }
    return DEFAULT_TEXT_SCALE;
}

export function applyTextScale(scale: number) {
    document.documentElement.style.setProperty("--text-scale", String(scale));
}

export function saveTextScale(scale: number) {
    applyTextScale(scale);
    try {
        localStorage.setItem(STORAGE_KEY, String(scale));
    } catch {
        // not remembered, but still applied for this session
    }
}

// stepTextScale moves one step up (+1) or down (-1), staying within range.
export function stepTextScale(scale: number, dir: 1 | -1): number {
    const i = TEXT_SCALES.indexOf(scale);
    const at = i < 0 ? TEXT_SCALES.indexOf(DEFAULT_TEXT_SCALE) : i;
    return TEXT_SCALES[Math.min(TEXT_SCALES.length - 1, Math.max(0, at + dir))];
}
