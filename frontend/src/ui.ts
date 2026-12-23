import { KeyboardEvent, RefObject, useEffect } from "react";

// Commit a single-line text field by blurring it when the user presses Enter.
// Only attach to <input> elements — textareas rely on Enter for newlines.
export function blurOnEnter(e: KeyboardEvent<HTMLInputElement>) {
    if (e.key === "Enter") {
        e.preventDefault();
        e.currentTarget.blur();
    }
}

// Give an overlay the keyboard while it's up, then hand it back to whatever had
// it before. A textarea keeps its own selection and scroll position, so the
// writer returns to exactly where they were.
export function useOverlayFocus(ref: RefObject<HTMLElement>) {
    useEffect(() => {
        const previous = document.activeElement;
        ref.current?.focus();
        return () => {
            if (previous instanceof HTMLElement) previous.focus({ preventScroll: true });
        };
    }, []);
}
