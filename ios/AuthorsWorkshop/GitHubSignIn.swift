import SwiftUI
import WorkshopCore

/// The GitHub device-code sign-in, shared by Open from GitHub and Settings:
/// shows a short code, copies it and opens GitHub, then waits for the writer to
/// confirm it there and keeps the sign-in in the keychain.
enum GitHubSignIn {
    @MainActor
    static func run(openURL: OpenURLAction, onCode: (MobileLogin) -> Void) async throws -> (login: String, token: String) {
        let started = try await Task.detached { try Core.startLogin() }.value
        onCode(started)
        UIPasteboard.general.string = started.userCode
        if let url = URL(string: started.verificationURI) { openURL(url) }
        let result = try await Task.detached { try Core.finishLogin(started) }.value
        Keychain.write(login: result.login, token: result.token)
        return result
    }
}

/// The code to enter on GitHub, with a button to copy it and open GitHub again.
struct GitHubCodePrompt: View {
    let login: MobileLogin

    @Environment(\.openURL) private var openURL

    var body: some View {
        VStack(spacing: 12) {
            Text("Enter this code on GitHub:")
                .font(.footnote)
                .foregroundStyle(Theme.textDim)
            Text(login.userCode)
                .font(.system(.title, design: .monospaced).weight(.semibold))
                .foregroundStyle(Theme.text)
                .textSelection(.enabled)
            Button("Copy Code and Open GitHub") {
                UIPasteboard.general.string = login.userCode
                if let url = URL(string: login.verificationURI) { openURL(url) }
            }
            .buttonStyle(PrimaryButtonStyle())
        }
    }
}
