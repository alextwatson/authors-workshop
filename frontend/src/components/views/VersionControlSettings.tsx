import { useEffect, useState } from "react";
import {
    GitStatus,
    GitInit,
    GitCommit,
    GitCreateRepo,
    GitSetRemote,
    GitPush,
    GitPull,
    GitCombine,
    GitLog,
    OpenURL,
    GitHubStartLogin,
    GitHubFinishLogin,
} from "../../../wailsjs/go/main/App";
import { main } from "../../../wailsjs/go/models";
import { blurOnEnter } from "../../ui";
import GitHubCodePrompt from "../GitHubCodePrompt";
import BetaReadersSettings from "./BetaReadersSettings";

// Optional, opt-in version control (git, built into the app), framed for
// writers rather than developers: "save a version" instead of commit, "back up
// to GitHub" instead of push. GitHub sign-in happens in-app via the OAuth device
// flow; the token lives in the app's own keychain item.

// webURL turns a clone URL (https or git@) into a browsable repo page, or "".
function webURL(remote: string): string {
    let u = remote.trim().replace(/\.git$/, "");
    const ssh = u.match(/^git@([^:]+):(.+)$/);
    if (ssh) u = `https://${ssh[1]}/${ssh[2]}`;
    return u.startsWith("http") ? u : "";
}

export default function VersionControlSettings({ projectPath }: { projectPath: string }) {
    const [status, setStatus] = useState<main.GitState | null>(null);
    const [history, setHistory] = useState<main.GitCommitInfo[]>([]);
    const [busy, setBusy] = useState(false);
    const [error, setError] = useState("");
    const [message, setMessage] = useState("");
    const [commitMsg, setCommitMsg] = useState("");
    const [remote, setRemote] = useState("");
    const [remoteDirty, setRemoteDirty] = useState(false);
    const [showLink, setShowLink] = useState(false); // manual "I already have a repo" / change
    const [login, setLogin] = useState<main.GitHubLogin | null>(null); // pending device-flow prompt

    async function load(st: main.GitState) {
        setStatus(st);
        if (!remoteDirty) setRemote(st.remoteUrl || "");
        if (st.isRepo) {
            try {
                setHistory(await GitLog(projectPath, 10));
            } catch {
                setHistory([]);
            }
        }
    }

    useEffect(() => {
        let cancelled = false;
        GitStatus(projectPath)
            .then((st) => {
                if (!cancelled) load(st);
            })
            .catch((err) => {
                if (!cancelled) setError(String(err));
            });
        return () => {
            cancelled = true;
        };
        // eslint-disable-next-line react-hooks/exhaustive-deps
    }, [projectPath]);

    // Shared wrapper for a backend call that returns fresh status. A failed
    // call still refreshes the status: a refused backup or update may have just
    // learned that the book changed in two places, which shows "Combine both".
    async function run(okMessage: string, fn: () => Promise<main.GitState>) {
        setBusy(true);
        setError("");
        setMessage("");
        try {
            await load(await fn());
            if (okMessage) setMessage(okMessage);
        } catch (err) {
            setError(String(err));
            GitStatus(projectPath).then(load, () => {});
        } finally {
            setBusy(false);
        }
    }

    // Join this computer's versions and GitHub's when the book changed in both
    // places, then say what (if anything) was set aside to compare.
    async function combine() {
        setBusy(true);
        setError("");
        setMessage("");
        try {
            const res = await GitCombine(projectPath);
            await load(res.state);
            let msg = "Combined with GitHub and backed up.";
            if (res.copies?.length)
                msg += ` Where both places changed the same passage, GitHub’s version was added alongside to compare (${res.copies.length === 1 ? "1 copy" : `${res.copies.length} copies`}).`;
            if (res.kept?.length)
                msg += ` ${res.kept.join(", ")} kept this computer’s version; GitHub’s is still in the version history.`;
            setMessage(msg);
        } catch (err) {
            setError(String(err));
        } finally {
            setBusy(false);
        }
    }

    // Save a version, and — when connected to GitHub — back it up in the same step,
    // so a writer never has to think about a separate "upload" action.
    async function saveVersion() {
        setBusy(true);
        setError("");
        setMessage("");
        try {
            let st = await GitCommit(projectPath, commitMsg);
            setCommitMsg("");
            if (st.hasRemote) {
                try {
                    st = await GitPush(projectPath);
                    setMessage("Version saved and backed up to GitHub.");
                } catch (err) {
                    setError(`Saved on this computer, but couldn’t back up: ${err}`);
                    st = await GitStatus(projectPath); // may now show "Combine both"
                }
            } else {
                setMessage("Version saved on this computer.");
            }
            await load(st);
        } catch (err) {
            setError(String(err));
        } finally {
            setBusy(false);
        }
    }

    // GitHub device-flow sign-in: get a code, open the browser, then wait for the
    // writer to confirm. The code stays on screen until GitHub responds.
    async function signIn() {
        setError("");
        setMessage("");
        let lg: main.GitHubLogin;
        try {
            lg = await GitHubStartLogin();
        } catch (err) {
            setError(String(err));
            return;
        }
        setLogin(lg);
        OpenURL(lg.verificationUri);
        setBusy(true);
        try {
            // Signing in is account-level and knows nothing about this project, so
            // refresh the project's own status separately afterwards.
            const acct = await GitHubFinishLogin(lg.deviceCode, lg.interval);
            await load(await GitStatus(projectPath));
            setMessage(`Signed in to GitHub${acct.login ? ` as ${acct.login}` : ""}.`);
        } catch (err) {
            setError(String(err));
        } finally {
            setLogin(null);
            setBusy(false);
        }
    }

    // Point at an existing GitHub repo and immediately back up to it.
    async function connectRemote() {
        setBusy(true);
        setError("");
        setMessage("");
        try {
            let st = await GitSetRemote(projectPath, remote);
            setRemoteDirty(false);
            if (st.hasRemote) {
                try {
                    st = await GitPush(projectPath);
                    setMessage("Connected and backed up to GitHub.");
                } catch (err) {
                    setError(`Connected, but couldn’t back up: ${err}`);
                }
            }
            await load(st);
        } catch (err) {
            setError(String(err));
        } finally {
            setBusy(false);
        }
    }

    const repoURL = status ? webURL(status.remoteUrl) : "";
    const showReaders = !!status?.hasRemote && !!status.signedIn && repoURL.includes("github.com/");

    // Feedback sits right under the status banner, where the writer is looking.
    const feedback = (
        <>
            {busy && (
                <div className="save-status saving">
                    {login ? "Waiting for you to confirm on GitHub…" : "Working…"}
                </div>
            )}
            {message && !busy && <div className="save-status saved">{message}</div>}
            {error && <div className="save-status error">{error}</div>}
        </>
    );

    // The address field for linking an existing repository (or changing it).
    const remoteField = (placeholder?: string) => (
        <input
            value={remote}
            placeholder={placeholder}
            disabled={busy}
            onChange={(e) => {
                setRemoteDirty(true);
                setRemote(e.target.value);
            }}
            onKeyDown={blurOnEnter}
        />
    );

    if (status && !status.isRepo) {
        return (
            <div className="settings-form git-settings">
                <p className="subtitle">
                    Keep snapshots of your drafts so you can return to any earlier version.
                    Everything stays on this computer until you choose to back up to GitHub.
                </p>
                <div className="export-buttons">
                    <button
                        type="button"
                        disabled={busy}
                        onClick={() => run("Version history turned on.", () => GitInit(projectPath))}
                    >
                        Turn on version history
                    </button>
                </div>
                {feedback}
            </div>
        );
    }

    if (!status) return error ? <div className="save-status error">{error}</div> : null;

    return (
        <div className="settings-form git-settings">
            {/* Where the book stands, in one line. */}
            <div className="git-group">
                {!status.hasRemote ? (
                    <div className="git-banner info">Saved on this computer only.</div>
                ) : status.diverged ? (
                    <div className="git-banner warn">
                        <span>Changed both here and on GitHub since the last sync.</span>
                        <button type="button" disabled={busy} onClick={combine}>
                            Combine both
                        </button>
                    </div>
                ) : status.ahead > 0 ? (
                    <div className="git-banner warn">
                        <span>
                            {status.ahead} version{status.ahead === 1 ? "" : "s"} not yet backed up.
                        </span>
                        <button
                            type="button"
                            disabled={busy}
                            onClick={() => run("Backed up to GitHub.", () => GitPush(projectPath))}
                        >
                            Back up now
                        </button>
                    </div>
                ) : status.dirty ? (
                    <div className="git-banner info">You have changes not yet saved as a version.</div>
                ) : (
                    <div className="git-banner ok">✓ Backed up to GitHub.</div>
                )}
                {feedback}
            </div>

            {/* Save a version (also backs up when connected). */}
            <div className="git-group">
                <div className="settings-subhead">Save a version</div>
                <div className="git-save-row">
                    <input
                        value={commitMsg}
                        placeholder="What changed? e.g. Finished chapter 3"
                        disabled={busy}
                        onChange={(e) => setCommitMsg(e.target.value)}
                        onKeyDown={(e) => {
                            if (e.key === "Enter" && status.dirty && !busy) saveVersion();
                        }}
                    />
                    <button type="button" disabled={busy || !status.dirty} onClick={saveVersion}>
                        Save version
                    </button>
                </div>
                <p className="git-hint">
                    {status.hasRemote
                        ? "Saves a snapshot and backs it up to GitHub."
                        : "Saves a snapshot you can return to later."}
                </p>
            </div>

            {/* GitHub connection. */}
            <div className="git-group">
                <div className="settings-subhead">GitHub</div>
                {status.hasRemote ? (
                    <>
                        <div className="git-remote-row">
                            {repoURL ? (
                                <button type="button" className="git-repo-link" onClick={() => OpenURL(repoURL)}>
                                    {repoURL.replace(/^https?:\/\//, "")}
                                </button>
                            ) : (
                                <span className="git-repo-link">Your repository</span>
                            )}
                            <button
                                type="button"
                                disabled={busy}
                                onClick={() => run("Updated from GitHub.", () => GitPull(projectPath))}
                            >
                                Get latest
                            </button>
                        </div>
                        <button type="button" className="git-quiet-link" onClick={() => setShowLink((v) => !v)}>
                            {showLink ? "Done" : "Change or disconnect"}
                        </button>
                        {showLink && (
                            <>
                                {remoteField()}
                                <div className="export-buttons">
                                    <button
                                        type="button"
                                        disabled={busy || remote.trim() === (status.remoteUrl || "")}
                                        onClick={() =>
                                            run("Repository updated.", () => GitSetRemote(projectPath, remote)).then(() =>
                                                setRemoteDirty(false)
                                            )
                                        }
                                    >
                                        Update
                                    </button>
                                    <button
                                        type="button"
                                        disabled={busy}
                                        onClick={() =>
                                            run("Disconnected from GitHub.", () => GitSetRemote(projectPath, "")).then(() => {
                                                setRemoteDirty(false);
                                                setShowLink(false);
                                            })
                                        }
                                    >
                                        Disconnect
                                    </button>
                                </div>
                            </>
                        )}
                    </>
                ) : login ? (
                    <GitHubCodePrompt login={login} />
                ) : !status.signedIn ? (
                    <>
                        <p className="git-hint">
                            Sign in once to keep your book backed up online and on all your devices.
                        </p>
                        <div className="export-buttons">
                            <button type="button" disabled={busy} onClick={signIn}>
                                Sign in to GitHub
                            </button>
                        </div>
                    </>
                ) : (
                    <>
                        <p className="git-hint">
                            Signed in{status.githubUser ? ` as ${status.githubUser}` : ""}. This creates a
                            private repository only you can see.
                        </p>
                        <div className="export-buttons">
                            <button
                                type="button"
                                disabled={busy}
                                onClick={() => run("Backed up to GitHub.", () => GitCreateRepo(projectPath))}
                            >
                                Back up to GitHub
                            </button>
                        </div>
                        <button type="button" className="git-quiet-link" onClick={() => setShowLink((v) => !v)}>
                            I already have a repository
                        </button>
                        {showLink && (
                            <div className="git-save-row">
                                {remoteField("https://github.com/you/your-novel.git")}
                                <button type="button" disabled={busy || !remote.trim()} onClick={connectRemote}>
                                    Connect
                                </button>
                            </div>
                        )}
                    </>
                )}
            </div>

            {history.length > 0 && (
                <div className="git-group">
                    <div className="settings-subhead">Recent versions</div>
                    <ul className="git-list git-history">
                        {history.map((c) => (
                            <li key={c.hash}>
                                <span className="git-history-msg">{c.message}</span>
                                <span className="git-history-date">{c.date}</span>
                            </li>
                        ))}
                    </ul>
                </div>
            )}

            {showReaders && (
                <div className="git-group">
                    <BetaReadersSettings projectPath={projectPath} />
                </div>
            )}
        </div>
    );
}
