import SwiftUI
import WorkshopCore

/// "Open from GitHub", as on the Mac: sign in with a device code, pick a book
/// from the account's repositories (or type an address), and copy it onto the
/// phone.
struct GitHubCloneView: View {
    let onCancel: () -> Void
    let onCloned: (URL) -> Void

    @Environment(\.openURL) private var openURL
    @State private var account = Keychain.read()
    @State private var login: MobileLogin?
    @State private var repos: [Core.Repo] = []
    @State private var byAddress = false
    @State private var address = ""
    @State private var busy = false
    @State private var error: String?

    var body: some View {
        VStack(spacing: 16) {
            if let login {
                codePrompt(login)
            } else if byAddress {
                addressForm
            } else if account == nil {
                signInPrompt
            } else {
                repoPicker
            }

            if !byAddress, login == nil {
                Button("Use a repository address instead") { byAddress = true }
                    .font(.footnote)
                    .foregroundStyle(Theme.textDim)
            }
            if busy {
                note(login != nil ? "Waiting for you to confirm on GitHub…" : "Working…")
            }
            if let error {
                Text(error)
                    .font(.footnote)
                    .foregroundStyle(Theme.danger)
                    .multilineTextAlignment(.center)
            }
        }
        .disabled(busy && login == nil)
        .task { await loadRepos() }
    }

    private var signInPrompt: some View {
        VStack(spacing: 12) {
            note("Sign in to GitHub to open a book you’ve backed up. A short code will appear — confirm it on GitHub, and you’re done. You only do this once on this phone.")
            Button("Sign in to GitHub", action: signIn)
                .buttonStyle(PrimaryButtonStyle())
            Button("Cancel", action: onCancel)
                .buttonStyle(SecondaryButtonStyle())
        }
    }

    private func codePrompt(_ login: MobileLogin) -> some View {
        VStack(spacing: 12) {
            note("Enter this code on GitHub:")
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

    private var repoPicker: some View {
        VStack(spacing: 12) {
            let who = account.map { $0.login.isEmpty || $0.login == "x-access-token" ? "" : " as \($0.login)" } ?? ""
            note("Signed in\(who). Choose a book to copy onto this phone.")
            if repos.isEmpty {
                if !busy {
                    note("No repositories on this account yet. Back up a book from Project Settings on your Mac first, and it will appear here.")
                }
            } else {
                ScrollView {
                    VStack(spacing: 0) {
                        ForEach(repos) { repo in
                            Button { clone(repo.cloneUrl) } label: {
                                HStack {
                                    Text(repo.name).foregroundStyle(Theme.text)
                                    Spacer()
                                    Text(repo.private ? "private" : "public")
                                        .font(.caption)
                                        .foregroundStyle(Theme.textFaint)
                                }
                                .padding(.horizontal, 12)
                                .padding(.vertical, 11)
                                .contentShape(Rectangle())
                            }
                            if repo.id != repos.last?.id { Divider().overlay(Theme.border) }
                        }
                    }
                }
                .frame(maxHeight: 260)
                .background(Theme.bgRaised, in: RoundedRectangle(cornerRadius: 8))
                .overlay(RoundedRectangle(cornerRadius: 8).stroke(Theme.border))
            }
            Button("Cancel", action: onCancel)
                .buttonStyle(SecondaryButtonStyle())
        }
    }

    private var addressForm: some View {
        VStack(spacing: 12) {
            TextField("", text: $address, prompt: Text("https://github.com/you/my-novel.git").foregroundStyle(Theme.textFaint))
                .keyboardType(.URL)
                .textInputAutocapitalization(.never)
                .autocorrectionDisabled()
                .submitLabel(.go)
                .onSubmit { clone(address) }
                .fieldStyle()
            Button("Open") { clone(address) }
                .buttonStyle(PrimaryButtonStyle())
                .disabled(address.trimmingCharacters(in: .whitespaces).isEmpty)
            Button("Back") { byAddress = false }
                .buttonStyle(SecondaryButtonStyle())
        }
    }

    private func note(_ text: String) -> some View {
        Text(text)
            .font(.footnote)
            .foregroundStyle(Theme.textDim)
            .multilineTextAlignment(.center)
    }

    private func loadRepos() async {
        guard let token = account?.token else { return }
        busy = true
        error = nil
        do {
            if let list = try await Task.detached(operation: { try Core.listRepos(token: token) }).value {
                repos = list
            } else {
                // Revoked on github.com: forget it so the screen offers a fresh sign-in.
                Keychain.erase()
                account = nil
                error = "Your GitHub sign-in has expired — please sign in again."
            }
        } catch {
            self.error = error.localizedDescription
        }
        busy = false
    }

    private func signIn() {
        busy = true
        error = nil
        Task {
            do {
                let started = try await Task.detached { try Core.startLogin() }.value
                login = started
                UIPasteboard.general.string = started.userCode
                if let url = URL(string: started.verificationURI) { openURL(url) }
                let result = try await Task.detached { try Core.finishLogin(started) }.value
                Keychain.write(login: result.login, token: result.token)
                account = result
                login = nil
                busy = false
                await loadRepos()
            } catch {
                login = nil
                self.error = error.localizedDescription
                busy = false
            }
        }
    }

    private func clone(_ remote: String) {
        let remote = remote.trimmingCharacters(in: .whitespaces)
        guard !remote.isEmpty else { return }
        busy = true
        error = nil
        let credentials = account
        Task {
            do {
                let dir = try await Task.detached {
                    try Core.clone(remote, into: ProjectStore.localFolder(),
                                   login: credentials?.login ?? "", token: credentials?.token ?? "")
                }.value
                busy = false
                onCloned(dir)
            } catch {
                self.error = error.localizedDescription
                busy = false
            }
        }
    }
}
