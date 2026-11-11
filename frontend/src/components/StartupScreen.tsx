import { FormEvent, useRef, useState } from "react";
import {
    CreateProject,
    OpenProject,
    GitClone,
    OpenSharedBook,
    GitHubStatus,
    GitHubStartLogin,
    GitHubFinishLogin,
    GitHubListRepos,
    OpenURL,
} from "../../wailsjs/go/main/App";
import { main } from "../../wailsjs/go/models";
import { ClipboardGetText } from "../../wailsjs/runtime/runtime";
import GitHubCodePrompt from "./GitHubCodePrompt";

// Opening a book that lives on GitHub happens here, before any project exists.
// Sign-in is the OAuth device flow: a short code confirmed in the browser, after
// which the writer picks a repository from a list. No SSH key, no repository
// address to look up, nothing to do in a terminal.

interface Props {
    onProjectReady: (project: main.Project) => void;
}

type Mode = "start" | "naming" | "github" | "shared";

export default function StartupScreen({ onProjectReady }: Props) {
    const [mode, setMode] = useState<Mode>("start");
    const [name, setName] = useState("");
    const [cloneUrl, setCloneUrl] = useState("");
    const [shareLink, setShareLink] = useState("");
    const [error, setError] = useState("");
    const [busy, setBusy] = useState(false);

    // "Open from GitHub" panel.
    const [account, setAccount] = useState<main.GitHubAccount | null>(null);
    const [login, setLogin] = useState<main.GitHubLogin | null>(null); // pending device code
    const [repos, setRepos] = useState<main.GitHubRepo[]>([]);
    const [selected, setSelected] = useState("");
    const [byAddress, setByAddress] = useState(false);

    // Signing in can block for minutes while the writer is in their browser. If
    // they back out meanwhile, a late reply must not reopen the panel — so each
    // visit gets a generation number and stale replies are dropped.
    const panelGen = useRef(0);
    const current = (gen: number) => panelGen.current === gen;

    async function handleOpen() {
        setError("");
        setBusy(true);
        try {
            const project = await OpenProject();
            if (project) onProjectReady(project);
        } catch (err) {
            setError(String(err));
        } finally {
            setBusy(false);
        }
    }

    async function handleCreate(e: FormEvent) {
        e.preventDefault();
        setError("");
        setBusy(true);
        try {
            const project = await CreateProject(name);
            if (project) onProjectReady(project);
        } catch (err) {
            setError(String(err));
        } finally {
            setBusy(false);
        }
    }

    // A beta reader link from an author: download the book into a folder the
    // reader picks and open it read-only.
    async function handleOpenShared(e: FormEvent) {
        e.preventDefault();
        openShared(shareLink);
    }

    async function pasteShared() {
        const text = (await ClipboardGetText()).trim();
        setShareLink(text);
        if (text) openShared(text);
    }

    async function openShared(link: string) {
        setError("");
        setBusy(true);
        try {
            const project = await OpenSharedBook(link);
            if (project) onProjectReady(project);
        } catch (err) {
            setError(String(err));
        } finally {
            setBusy(false);
        }
    }

    function leaveGitHub() {
        panelGen.current++; // abandon anything still in flight
        setMode("start");
        setLogin(null);
        setBusy(false);
        setError("");
    }

    async function openGitHub() {
        setError("");
        setMode("github");
        setByAddress(false);
        setSelected("");
        const gen = ++panelGen.current;
        setBusy(true);
        try {
            const acct = await GitHubStatus();
            if (!current(gen)) return;
            setAccount(acct);
            if (acct.signedIn) await loadRepos(gen);
        } catch (err) {
            if (current(gen)) setError(String(err));
        } finally {
            if (current(gen)) setBusy(false);
        }
    }

    // Fetches the repository list. A failure here is usually a token the writer
    // revoked on github.com; the backend clears it, so re-read the account and
    // let the panel fall back to the sign-in button.
    async function loadRepos(gen: number) {
        try {
            const list = await GitHubListRepos();
            if (current(gen)) setRepos(list);
        } catch (err) {
            if (!current(gen)) return;
            setRepos([]);
            setError(String(err));
            await refreshAccount(gen);
        }
    }

    async function refreshAccount(gen: number) {
        try {
            const acct = await GitHubStatus();
            if (current(gen)) setAccount(acct);
        } catch {
            // Keep showing whatever we had; the error above is the useful one.
        }
    }

    async function signIn() {
        setError("");
        const gen = ++panelGen.current;
        setBusy(true);
        let lg: main.GitHubLogin;
        try {
            lg = await GitHubStartLogin();
        } catch (err) {
            if (current(gen)) {
                setError(String(err));
                setBusy(false);
            }
            return;
        }
        if (!current(gen)) return;
        setLogin(lg);
        OpenURL(lg.verificationUri);
        try {
            const acct = await GitHubFinishLogin(lg.deviceCode, lg.interval);
            if (!current(gen)) return;
            setAccount(acct);
            setLogin(null);
            await loadRepos(gen);
        } catch (err) {
            if (current(gen)) setError(String(err));
        } finally {
            if (current(gen)) {
                setLogin(null);
                setBusy(false);
            }
        }
    }

    // Clones into a folder the writer picks, then opens it as a project.
    async function openRepo(url: string) {
        if (!url.trim()) return;
        const gen = panelGen.current;
        setError("");
        setBusy(true);
        try {
            const project = await GitClone(url);
            if (project) {
                onProjectReady(project);
                return;
            }
        } catch (err) {
            if (!current(gen)) return;
            setError(String(err));
            // When GitHub rejects the token, git erases it from the keychain —
            // which quietly signs the writer out. Make the panel reflect that.
            await refreshAccount(gen);
        } finally {
            if (current(gen)) setBusy(false);
        }
    }

    function openSelected() {
        const repo = repos.find((r) => r.fullName === selected);
        if (repo) openRepo(repo.cloneUrl);
    }

    return (
        <div className="startup">
            <h1>Author's Workshop</h1>
            <p className="tagline">Write, outline, and build your story world.</p>

            {mode === "naming" ? (
                <form onSubmit={handleCreate}>
                    <input
                        autoFocus
                        placeholder="Book title, e.g. My Novel"
                        value={name}
                        onChange={(e) => setName(e.target.value)}
                        disabled={busy}
                    />
                    <button type="submit" className="primary" disabled={busy || !name.trim()}>
                        Create
                    </button>
                    <button type="button" onClick={() => setMode("start")} disabled={busy}>
                        Cancel
                    </button>
                </form>
            ) : mode === "shared" ? (
                <form onSubmit={handleOpenShared}>
                    <p className="startup-note">Copy the link the author sent you, then click Paste.</p>
                    <button type="button" className="primary" onClick={pasteShared} disabled={busy}>
                        Paste
                    </button>
                    <input
                        autoFocus
                        placeholder="https://authorsworkshop.app/read#…"
                        value={shareLink}
                        onChange={(e) => setShareLink(e.target.value)}
                        disabled={busy}
                    />
                    <button type="submit" disabled={busy || !shareLink.trim()}>
                        Open
                    </button>
                    <button type="button" onClick={() => setMode("start")} disabled={busy}>
                        Cancel
                    </button>
                </form>
            ) : mode === "github" ? (
                <div className="startup-github">
                    {login ? (
                        <GitHubCodePrompt login={login} />
                    ) : byAddress ? (
                        <form
                            onSubmit={(e) => {
                                e.preventDefault();
                                openRepo(cloneUrl);
                            }}
                        >
                            <input
                                autoFocus
                                placeholder="https://github.com/you/my-novel.git"
                                value={cloneUrl}
                                onChange={(e) => setCloneUrl(e.target.value)}
                                disabled={busy}
                            />
                            <button type="submit" className="primary" disabled={busy || !cloneUrl.trim()}>
                                Open
                            </button>
                            <button type="button" onClick={() => setByAddress(false)} disabled={busy}>
                                Back
                            </button>
                        </form>
                    ) : !account?.signedIn ? (
                        <>
                            <p className="startup-note">
                                Sign in to GitHub to open a book you’ve backed up. A short code will
                                appear — confirm it in your browser, and you’re done. You only do this
                                once on this computer.
                            </p>
                            <div className="actions">
                                <button className="primary" disabled={busy} onClick={signIn}>
                                    Sign in to GitHub
                                </button>
                                <button onClick={leaveGitHub} disabled={busy}>
                                    Cancel
                                </button>
                            </div>
                        </>
                    ) : (
                        <>
                            <p className="startup-note">
                                Signed in{account.login ? ` as ${account.login}` : ""}. Choose a book to
                                copy onto this computer.
                            </p>
                            {repos.length > 0 ? (
                                <ul className="startup-repos">
                                    {repos.map((repo) => (
                                        <li key={repo.fullName}>
                                            <button
                                                type="button"
                                                className={repo.fullName === selected ? "selected" : ""}
                                                disabled={busy}
                                                onClick={() => setSelected(repo.fullName)}
                                                onDoubleClick={() => openRepo(repo.cloneUrl)}
                                            >
                                                <span>{repo.name}</span>
                                                <span className="repo-tag">
                                                    {repo.private ? "private" : "public"}
                                                </span>
                                            </button>
                                        </li>
                                    ))}
                                </ul>
                            ) : (
                                !busy && (
                                    <p className="startup-note">
                                        No repositories on this account yet. Back up a book from Project
                                        Settings first, and it will appear here.
                                    </p>
                                )
                            )}
                            <div className="actions">
                                <button className="primary" disabled={busy || !selected} onClick={openSelected}>
                                    Open
                                </button>
                                <button onClick={leaveGitHub} disabled={busy}>
                                    Cancel
                                </button>
                            </div>
                        </>
                    )}
                    {!login && !byAddress && (
                        <button
                            type="button"
                            className="linklike"
                            disabled={busy}
                            onClick={() => setByAddress(true)}
                        >
                            Use a repository address instead
                        </button>
                    )}
                </div>
            ) : (
                <>
                    <div className="actions">
                        <button className="primary" onClick={() => setMode("naming")} disabled={busy}>
                            New Book
                        </button>
                        <button onClick={handleOpen} disabled={busy}>
                            Open Book
                        </button>
                    </div>
                    <div className="startup-more">
                        <button type="button" onClick={openGitHub} disabled={busy}>
                            Open from GitHub
                        </button>
                        <span aria-hidden>·</span>
                        <button
                            type="button"
                            onClick={() => {
                                setError("");
                                setMode("shared");
                            }}
                            disabled={busy}
                        >
                            Open a book shared with you
                        </button>
                    </div>
                </>
            )}

            {busy && (
                <p className="startup-note">
                    {login ? "Waiting for you to confirm on GitHub…" : "Working…"}
                </p>
            )}
            {error && <p className="error">{error}</p>}
        </div>
    );
}
