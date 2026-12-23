import { useEffect, useState } from "react";
import { main } from "../wailsjs/go/models";
import { TextMatch } from "./components/DocEditor";
import StartupScreen from "./components/StartupScreen";
import Sidebar, { Section } from "./components/Sidebar";
import ManuscriptView from "./components/views/ManuscriptView";
import OutlineView from "./components/views/OutlineView";
import CharactersView from "./components/views/CharactersView";
import WorldBuildingView from "./components/views/WorldBuildingView";
import NoteBoardView from "./components/views/NoteBoardView";
import ProjectSettingsView from "./components/views/ProjectSettingsView";
import SearchOverlay from "./components/SearchOverlay";
import LoreOverlay, { isLore, LoreRef } from "./components/LoreOverlay";
import TrashView from "./components/views/TrashView";
import ReaderView from "./components/views/ReaderView";
import { resolveFocusSettings } from "./focus";

export default function App() {
    const [project, setProject] = useState<main.Project | null>(null);
    const [section, setSection] = useState<Section>("manuscript");
    // An optional id to single out on arriving in a section — used by the
    // bidirectional Outline <-> Emotional Arc hyperlinks and by search results.
    // Its shape is per-section; see each view's focusId handling.
    const [focusId, setFocusId] = useState<string | null>(null);
    // The text a search result pointed at inside that document.
    const [focusMatch, setFocusMatch] = useState<TextMatch | null>(null);
    // Goes up when search and replace rewrites files, so the open view rereads them.
    const [revision, setRevision] = useState(0);
    const [sidebarOpen, setSidebarOpen] = useState(true);
    // Focus mode strips all chrome down to the page you're writing on. It only
    // applies in the manuscript editor; Esc leaves it.
    const [focusMode, setFocusMode] = useState(false);
    const [searchOpen, setSearchOpen] = useState(false);
    // The character or codex entry being read over the manuscript, if any.
    const [lore, setLore] = useState<LoreRef | null>(null);

    function navigate(to: Section, focus: string | null = null, match: TextMatch | null = null) {
        setSection(to);
        setFocusId(focus);
        setFocusMatch(match);
        setLore(null);
    }

    // Cmd/Ctrl-F opens project-wide search from anywhere, focus mode included.
    // There's no native find in the webview, so nothing is being taken away.
    useEffect(() => {
        if (!project) return;
        const onKey = (e: KeyboardEvent) => {
            if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === "f") {
                e.preventDefault();
                setSearchOpen(true);
            }
        };
        window.addEventListener("keydown", onKey);
        return () => window.removeEventListener("keydown", onKey);
    }, [project]);

    useEffect(() => {
        if (!focusMode) return;
        const onKey = (e: KeyboardEvent) => {
            // Esc belongs to the search or lore panel while one is up; it closes
            // itself. That can finish before this runs, so also skip an Esc a
            // panel has already used.
            if (e.key === "Escape" && !searchOpen && !lore && !e.defaultPrevented) {
                // Consume it so the keypress doesn't also fall through to the
                // native macOS layer and exit fullscreen along with focus mode.
                e.preventDefault();
                setFocusMode(false);
            }
        };
        window.addEventListener("keydown", onKey);
        return () => window.removeEventListener("keydown", onKey);
    }, [focusMode, searchOpen, lore]);

    // Leaving the manuscript section drops focus mode so other views keep chrome.
    useEffect(() => {
        if (section !== "manuscript" && focusMode) setFocusMode(false);
    }, [section, focusMode]);

    if (!project) {
        return <StartupScreen onProjectReady={(p) => {
            setProject(p);
            navigate("manuscript");
        }} />;
    }

    // A beta reader's copy of someone else's book shows only its chapters, read-only.
    if (project.reader) {
        return (
            <div className="workspace">
                <main className="main">
                    <ReaderView project={project} onClose={() => setProject(null)} />
                </main>
            </div>
        );
    }

    return (
        <div className={`workspace ${focusMode ? "focus-mode" : ""}`}>
            {focusMode ? null : sidebarOpen ? (
                <Sidebar
                    projectName={project.meta.name}
                    active={section}
                    onNavigate={(s) => navigate(s)}
                    onCloseProject={() => setProject(null)}
                    onCollapse={() => setSidebarOpen(false)}
                />
            ) : (
                <div className="sidebar-rail">
                    <button
                        className="sidebar-reopen"
                        title="Show menu"
                        onClick={() => setSidebarOpen(true)}
                    >
                        ☰
                    </button>
                </div>
            )}
            <main className="main">
                {section === "manuscript" ? (
                    <ManuscriptView
                        project={project}
                        focusId={focusId}
                        focusMatch={focusMatch}
                        revision={revision}
                        chromeVisible={sidebarOpen}
                        focusMode={focusMode}
                        focus={resolveFocusSettings(project.meta.focus)}
                        onToggleFocus={() => setFocusMode((f) => !f)}
                    />
                ) : section === "outline" ? (
                    <OutlineView key={revision} project={project} focusId={focusId} />
                ) : section === "characters" ? (
                    <CharactersView key={revision} project={project} focusId={focusId} onNavigate={navigate} />
                ) : section === "worldbuilding" ? (
                    <WorldBuildingView
                        key={revision}
                        project={project}
                        focusId={focusId}
                        onNavigate={navigate}
                    />
                ) : section === "noteboard" ? (
                    <NoteBoardView key={revision} project={project} focusId={focusId} />
                ) : (
                    <div className="view">
                        {section === "trash" && <TrashView project={project} />}
                        {section === "settings" && (
                            <ProjectSettingsView project={project} onMetaSaved={(meta) => {
                                setProject(main.Project.createFrom({ ...project, meta }));
                            }} />
                        )}
                    </div>
                )}
            </main>
            {lore && (
                <LoreOverlay
                    project={project}
                    lore={lore}
                    revision={revision}
                    onClose={() => setLore(null)}
                    onOpenPage={() => navigate(lore.section, lore.focusId)}
                />
            )}
            {searchOpen && (
                <SearchOverlay
                    project={project}
                    onClose={() => setSearchOpen(false)}
                    onReplaced={() => setRevision((r) => r + 1)}
                    onJump={(to, focus, match) => {
                        const target = { section: to, focusId: focus };
                        // Mid-chapter, look lore up without leaving the page.
                        if (section === "manuscript" && isLore(target)) setLore(target);
                        else navigate(to, focus, match);
                        setSearchOpen(false);
                    }}
                />
            )}
        </div>
    );
}
