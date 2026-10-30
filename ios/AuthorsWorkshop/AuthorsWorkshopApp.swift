import SwiftUI

@main
struct AuthorsWorkshopApp: App {
    @StateObject private var store = ProjectStore()

    var body: some Scene {
        WindowGroup {
            RootView()
                .environmentObject(store)
                .preferredColorScheme(.dark)
                .tint(Theme.accent)
        }
    }
}

/// The start screen until a project is open, then that project's chapters.
/// On launch it reopens the last project, like picking up a notebook. A beta
/// reader link (https://authorsworkshop.app/read#…) opens the shared book.
struct RootView: View {
    @EnvironmentObject private var store: ProjectStore

    var body: some View {
        ZStack {
            Theme.bg.ignoresSafeArea()
            if let project = store.project {
                ChapterListView(project: project)
            } else if store.restored {
                StartView()
            }
            if store.openingShared {
                VStack(spacing: 12) {
                    ProgressView()
                    Text("Opening the shared book…")
                        .font(.footnote)
                        .foregroundStyle(Theme.textDim)
                }
                .frame(maxWidth: .infinity, maxHeight: .infinity)
                .background(Theme.bg.opacity(0.92).ignoresSafeArea())
            }
        }
        .task { await store.restore() }
        .onOpenURL { url in
            guard url.host() == "authorsworkshop.app", url.path().hasPrefix("/read") else { return }
            Task { await store.openShared(url.absoluteString) }
        }
        .alert("Couldn’t open the shared book", isPresented: Binding(
            get: { store.sharedError != nil },
            set: { if !$0 { store.sharedError = nil } }
        )) {
            Button("OK", role: .cancel) {}
        } message: {
            Text(store.sharedError ?? "")
        }
    }
}
