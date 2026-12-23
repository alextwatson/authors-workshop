import { MutableRefObject, useEffect, useRef } from "react";

// Every editor auto-saves after a short pause. Search reads the project from
// disk, and replace writes to it, so both first ask whichever editors are open
// to save what's still waiting on that pause.

const flushers = new Set<() => Promise<boolean>>();

// Register an editor's save. `saveNow` must clear `dirtyRef` once it succeeds.
export function useFlush(dirtyRef: MutableRefObject<boolean>, saveNow: () => Promise<void>) {
    const latest = useRef(saveNow);
    latest.current = saveNow;
    useEffect(() => {
        const flush = async () => {
            if (dirtyRef.current) await latest.current();
            return !dirtyRef.current;
        };
        flushers.add(flush);
        return () => {
            flushers.delete(flush);
        };
    }, []);
}

// Save anything pending. Resolves false if an editor couldn't save.
export async function flushSaves(): Promise<boolean> {
    const saved = await Promise.all([...flushers].map((flush) => flush()));
    return saved.every(Boolean);
}
