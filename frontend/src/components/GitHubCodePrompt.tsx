import { useState } from "react";
import { OpenURL } from "../../wailsjs/go/main/App";
import { main } from "../../wailsjs/go/models";
import { ClipboardSetText } from "../../wailsjs/runtime/runtime";

// The device-flow prompt shown while GitHub sign-in waits: the code to confirm
// in the browser, on its own line with a one-click copy, so it can be pasted
// rather than retyped.
export default function GitHubCodePrompt({ login }: { login: main.GitHubLogin }) {
    const [copied, setCopied] = useState(false);

    function copy() {
        ClipboardSetText(login.userCode)
            .then((ok) => setCopied(ok))
            .catch(() => setCopied(false));
    }

    return (
        <div className="git-banner info git-code-prompt">
            <span>In your browser, enter this code to finish signing in:</span>
            <div className="git-code-row">
                <strong className="git-code">{login.userCode}</strong>
                <button type="button" onClick={copy}>
                    {copied ? "Copied" : "Copy"}
                </button>
            </div>
            <button type="button" className="linklike" onClick={() => OpenURL(login.verificationUri)}>
                Open GitHub again
            </button>
        </div>
    );
}
