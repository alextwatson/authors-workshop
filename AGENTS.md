# AGENTS.md

Guidance for working with code in this repository.

## What this is

Author's Workshop — a distraction-free desktop writing app (manuscript, outline, characters, world-building) built with [Wails v2](https://wails.io): a Go backend bound into a React + TypeScript frontend, packaged as a native desktop app.

## Design philosophy

This app is deliberately **clean and simple** — a distraction-free tool for writers. Keep this in mind for every design and implementation choice:

- Favor the minimal solution. Prefer fewer features, fewer options, and fewer dependencies over more. The current stack (plain React 18 + Vite, no router or state library, flat files instead of a database) is intentional — don't reach for heavier tooling unless there's a clear need.
- Default to calm, uncluttered UI. New surfaces should feel like they belong in a focused writing environment; resist adding chrome, settings, or visual noise.
- When a change could be done simply or elaborately, choose simply. If a feature genuinely needs complexity, flag the trade-off rather than quietly adding it.

## Commands

- `./dev.sh` — the normal way to run during development. Runs `go vet`, `go build`, and a frontend `tsc --noEmit` type-check, then launches `wails dev` (hot-reload). Use this rather than `wails dev` directly so type/compile errors surface first.
- `wails build` — production app bundle into `build/bin`.
- `cd frontend && npx tsc --noEmit` — type-check the frontend alone.
- `go vet ./...` / `go build ./...` — check the Go backend alone.
- `wails generate module` — regenerate the `frontend/wailsjs` bindings after changing any exported `App` method signature (see below).
- `go test ./core` — tests for combining two edited copies of a book (`core/combine_test.go`). They run against a local bare repository, so no network or GitHub sign-in is needed. Nothing else has automated tests.

The scripts set `GOTOOLCHAIN=go1.25.14`, because the Wails v2 CLI can't read packages built by Go 1.27+. It fails with `package "context" without types was imported`. Go downloads that toolchain once. When running `wails dev` or `wails build` by hand, set the same variable.

### Running the app for testing

**The user runs and tests the app themselves and gives feedback — don't launch it.** This is a native macOS desktop app; there's no automated way to drive its window, and full-screen screenshots are intrusive. Verify your changes with the build/type-check commands above (or `./dev.sh`), then hand off to the user to try it. To launch it yourself only if explicitly asked: `wails dev` (hot-reload) or `open build/bin/authors-workshop.app` after a `wails build`.

Requires Go 1.25+, Node 18+, and the Wails CLI (`go install github.com/wailsapp/wails/v2/cmd/wails@latest`).

### The website

`website/` is the public site, served at **https://authorsworkshop.app** by the Cloudflare Pages project `authors-workshop` (`www` redirects to the bare domain). It's plain static HTML — `index.html` and `privacy.html` (served at `/privacy`, which the App Store listing links to). Deploy by hand after editing:

```
CLOUDFLARE_ACCOUNT_ID=eea800e68cb5a9d45ed0f96772618652 wrangler pages deploy website --project-name authors-workshop --branch main
```

Set `CLOUDFLARE_ACCOUNT_ID` on every `wrangler` command: the login can see two Cloudflare accounts. Support is the address `support@authorsworkshop.app`, forwarded to the owner's inbox by Cloudflare Email Routing.

### Releasing a downloadable Mac build

Downloads are served from the R2 bucket `authors-workshop-downloads` at **https://downloads.authorsworkshop.app/authors-workshop-mac.dmg** — the website and README link there, so shipping an update is just overwriting that object. To cut a release:

1. Bump `info.productVersion` in `wails.json`.
2. `./release.sh` — builds universal, signs with the Developer ID cert (hardened runtime), notarizes, and staples the app, then wraps it in a disk image that is itself signed, notarized, and stapled at `build/bin/authors-workshop-mac.dmg`. It prints the `wrangler r2 object put` command to publish; run it once you've tried the disk image. The object is cached for 5 minutes, so the new build is live shortly after.

Notes:
- The disk image holds the app (as `Author's Workshop.app`) and an Applications shortcut, so writers drag the app into Applications. Its window is 600×400, with an arrow background (`build/darwin/dmg-background.tiff`). `release.sh` lays the window out through Finder with AppleScript. The first run asks to let the terminal control Finder; allow it.
- Bundle ID is `com.authorsworkshop` (set in `build/darwin/Info.plist`, registered on the Alexander Watson team, `X3UVKT2D2Q`). Never change it: it can't change once on the App Store, and WebKit keys the app's `localStorage` (recent projects, UI prefs) by it.
- Signing uses the `Developer ID Application: Alexander Watson (X3UVKT2D2Q)` cert in the login keychain. Notarization uses a notarytool keychain profile named `authors-workshop`, created once with `xcrun notarytool store-credentials authors-workshop --apple-id <email> --team-id X3UVKT2D2Q` and an app-specific password.
- Build **universal** (`-platform darwin/universal`), not the default arm64-only, so Intel Macs work too.
- The object must keep the name `authors-workshop-mac.dmg`.
- Developer ID is for direct download only. The Mac App Store version is a separate sandboxed build signed with the Apple Distribution cert (see below).
- Publishing needs `wrangler` logged in (`wrangler login`); the disk image and `build/bin` are gitignored, so the binary lives only in R2, never in git.

### Building for the Mac App Store

`./appstore.sh` builds with `-tags appstore`, embeds `build/darwin/embedded.provisionprofile` (gitignored — download the Mac App Store profile for `com.authorsworkshop` from the developer portal), signs with the Apple Distribution cert and `build/darwin/appstore.entitlements` (sandbox, network client, user-selected files, bookmarks), and packages `build/bin/authors-workshop.pkg` with the Mac Installer Distribution cert. Upload the `.pkg` with Apple's Transporter app.

The `appstore` build tag switches support: `support.go` / `support_appstore.go` (Ko-fi link only in the direct download — Apple forbids outside payment links), and `tips_appstore.go` / `tips_other.go` (StoreKit 1 tip jar only in the App Store build, product IDs in `tips.go`, which must match App Store Connect). Both variants bind the same methods, so the frontend just shows whichever returns something. After touching tagged files, `go vet -tags appstore ./...` too.

### The iPhone app (`ios/`)

A separate, smaller SwiftUI app (bundle ID `com.authorsworkshop.ios`, iOS 17+, iPhone) that opens the same project folders: start screen (New / Open / Open from GitHub), then the project's chapters, each opening into a full-screen auto-saving editor. Swift owns the UI and all file access (coordinated reads/writes so iCloud Drive projects download first and never get written mid-sync). The shared Go code reaches it through gomobile:

- `core/` — Wails-free code both apps use: `SplitDoc`/`SerializeDoc` (chapter title parsing), `SortByOrder` (order.json rules), the GitHub device-flow sign-in, and `Clone`. The Mac's `App` methods are thin wrappers over it; tokens are passed in, never read from a keychain, since each app stores its own.
- `mobile/` — the gomobile façade over `core` (strings/ints/errors only; lists cross as JSON). Swift calls it through `ios/AuthorsWorkshop/Core.swift`.
- `ios/build-core.sh` builds `ios/WorkshopCore.xcframework` (gitignored) — run it before opening `ios/AuthorsWorkshop.xcodeproj`, and again after changing `core/` or `mobile/`. Needs gomobile pinned to the last x/mobile that still allows Go 1.25: `go install golang.org/x/mobile/cmd/gomobile@1960c775504c && gomobile init` (a newer one bumps `go.mod` to 1.26).
- Check: `xcodebuild -project ios/AuthorsWorkshop.xcodeproj -scheme AuthorsWorkshop -destination 'generic/platform=iOS Simulator' CODE_SIGNING_ALLOWED=NO build`. Any change to `core/` must keep both apps building (`go vet ./...`, `go vet -tags appstore ./...`, and that).
- TestFlight: `ios/testflight.sh` rebuilds the core, archives with a timestamp build number, and uploads to App Store Connect using the Xcode-signed-in account (`--no-upload` just writes `build/ios/export/AuthorsWorkshop.ipa`). Bump `MARKETING_VERSION` in the Xcode project for a new version.
- The Xcode project uses a folder-synchronized group: new `.swift` files in `ios/AuthorsWorkshop/` are picked up automatically.
- A writer's book has a Settings sheet (gear in the chapter list, `ProjectSettingsView.swift`) with **Back up to GitHub** (commit everything + `core.Push`) and **Get latest from GitHub** (`core.Pull`, fast-forward only, refusing while the phone has edits GitHub doesn't), and **Combine both** when the phone and GitHub have split. The Mac's `GitCommit`/`GitPush`/`GitPull` use the same `core` functions. Not offered for books in iCloud Drive.
- New Project goes into the app's iCloud Drive folder (container `iCloud.com.authorsworkshop.ios`, shown as "Author's Workshop" in iCloud Drive), falling back to the phone if iCloud is off. Clones go to the app's local Documents ("On My iPhone"), never iCloud, which can corrupt a `.git` folder. The open project is remembered as a bookmark and reopened on launch.

## Architecture

### The Go ⇄ frontend boundary

Every backend capability is an exported method on the `App` struct (`app.go`, `trash.go`). Wails generates TypeScript stubs for these into `frontend/wailsjs/go/main/App.*` and Go struct types into `frontend/wailsjs/go/models.ts`. The frontend imports and calls them like async functions. **After changing an `App` method's signature or any bound struct, run `wails generate module` or the frontend bindings go stale.** `dev.sh` regenerates as part of `wails dev`.

Key design rule: **the frontend is the single source of truth for which project is open.** Backend methods are stateless w.r.t. the current project — they take `projectPath` as their first argument every time. The backend holds almost no state; the one exception is the session trash (`App.trash*` fields, guarded by `trashMu`).

### Data model: flat files, no database

Each project is a plain folder the user can sync/back up. The layout (constants in `project.go`):

```
my-novel/
  project.json            # ProjectMeta: name, goals, focus + manuscriptFormat ("md" | "txt")
  manuscript/
    chapter-NN.md/.txt    # one file per chapter; md title is a "# heading", txt the first line
    scenes/scene-NN.*     # loose scenes (same format as chapters), can be promoted to chapters
    order.json            # user's drag-order for chapters/scenes + Part dividers
  outline.json            # hierarchical outline (opaque JSON owned by frontend)
  characters/character-NN.json # one file per character
  worldbuilding/
    locations.json, lore.json
    codex/entry-NN.json   # wiki entries, one file each
    atlas.json            # map config (pins, regions, which image)
    maps/                 # imported map image files
```

Conventions that recur across the backend:
- **Numbered filenames** (`chapter-NN.md`, `character-NN.json`, `entry-NN.json`) are allocated by `NextFilename` (`docnames.go`). Links between things (map pins, outline cards, Part dividers) are filenames, so a deleted document's name is never reused while a file, the trash, or any saved link still mentions it. It finds links as whole quoted strings, so store a link as exactly the filename (`"entry-07.json"`), in a `.json` file in one of the folders it scans.
- **Atomic writes**: all saves go through `writeFileAtomic` / `writeJSON` (temp file + rename) so an interrupted auto-save never truncates a file.
- **Connections** between characters and codex entries (`links.ts`, `Connections.tsx`) are stored on the document they were added to, as `links: [{kind, target, note}]`. `target` is the bare filename in its own string, which `NextFilename` relies on to keep it reserved.
- **Path-traversal guard**: any filename arriving from the frontend is passed through `safeName` before being joined to a path. World-building files use the stricter `worldFile` allowlist.
- **Missing files return defaults, not errors**: e.g. `ReadOutline` returns `defaultOutline` if the file doesn't exist yet. Reads should generally treat `os.IsNotExist` as "empty/default".
- **JSON blobs are opaque to Go**: outline, character, codex, and atlas contents are read/written as raw strings; their schema lives entirely in the frontend (`outline.ts`, `characters.ts`, `codex.ts`, `atlas.ts`). Go only parses enough to extract a display title when trashing.
- **Manuscript format is md or txt**: `splitDoc`/`serializeDoc` (mirrored by `parseDoc`/`serializeDoc` in `DocEditor.tsx`) handle both — markdown uses a `# ` title heading, plain text the first line. `SetManuscriptFormat` converts the whole manuscript at once: it rewrites + renames every chapter/scene file and remaps the filename references stored in `order.json` (Go struct) and `outline.json` (opaque — patched by quoted-string replace). `ExportManuscript` stitches chapters into one file in either format, independent of how they're stored. `ExportEpub` (`epub.go`) builds an EPUB 3 from the same chapters, order, and Parts (stdlib zip, no dependencies).

### Version control, GitHub, and the sandbox

The app is built to run inside the Mac App Store sandbox, which can't launch other programs and only reaches folders the user picked. So:
- **Git runs in-process via go-git** (`git.go`), never the system `git` binary — writers don't need git installed. go-git can't merge, so `GitPull` only fast-forwards and refuses up front if there are uncommitted changes (go-git moves the branch before updating files, so a half-finished pull would corrupt the working tree). A book edited in two places since it last synced (pull/push return `core.ErrDiverged`) is fixed by **Combine both** (`core.Combine` in `core/combine.go`; `GitCombine` on the Mac, `mobile.Combine` on iPhone): it saves unsaved edits, fetches, does its own per-file three-way merge against the merge base (one-sided changes win; both-sided text edits are patched together with go-diff; a passage rewritten on both sides keeps this copy's text and adds GitHub's chapter/scene as a loose scene titled "… (other copy)"; same-numbered new files get the next free number; other files keep this copy's version), commits with both parents, and pushes. The button shows when `core.Diverged` (from the last fetch, no network) is true.
- **The GitHub token lives in the app's own keychain item** (`keychain_darwin.go`, Security framework via cgo), not git's credential helper. `authFor` only hands it to `https://github.com` remotes.
- **Project folders get security-scoped bookmarks** (`folders.go`, `bookmark_darwin.go`, Foundation via cgo) whenever one is picked — create, open, clone — saved to `bookmarks.json` in the user config dir (inside the app container when sandboxed). `LoadProject` unlocks a folder through its bookmark before reading, which is what lets the recent-projects list work after a relaunch. Any new code path that has the user pick a project folder should call `rememberFolder`.

### Beta readers (`core/reader.go`, `beta.go`)

An author shares a GitHub-backed book by giving each reader a **read-only deploy key** on its repo (`POST /repos/{repo}/keys`, titled `Beta reader: <name>`); GitHub's key list is the reader list, and nothing is stored locally or on any server. The private key travels in a link, `https://authorsworkshop.app/read#repo=…&key=…&title=…` (fragment, so the website never sees it; `website/read.html` is the fallback page, `website/.well-known/apple-app-site-association` makes it a universal link to the iPhone app). The Mac shows a link only once.

A reader copy is a clone over SSH (`ssh.github.com:443`, GitHub's host keys pinned in `core/reader.go`) with `{repo, key}` saved in `.git/authors-workshop-reader.json`; that file is what marks it as a reader copy (`Project.Reader` on the Mac, `Project.isReader` on iPhone). Updates fetch and hard-reset to the remote branch, so they can never conflict. Reader copies show only the manuscript, read-only: `ReaderView.tsx` on the Mac (replaces the whole workspace), `BookReaderView.swift` on iPhone (shared books live in `Documents/Reading`). "New"/"Updated" markers compare a content hash against the version last opened (localStorage / UserDefaults). On iPhone the reader is an e-reader (`BookReaderView.swift`): Pages mode (default) flows through the whole book with a title page per chapter (`PagedReaderView`, TextKit pagination in `BookModel`), or Scroll mode one chapter at a time; text size, theme (dark / paper) and layout are device-wide `@AppStorage` (`ReaderSettings.swift`). Highlights and notes are private to the reader, stored as JSON in Application Support (`Highlights.swift`, never in the clone), and re-anchored by their quoted text when the author edits a chapter.

### Trash (`trash.go`)

Deletes don't unlink — they move the file into a per-session temp dir and record a `TrashItem`. Trash is wiped on app shutdown (`App.shutdown`), so it's recover-until-you-quit, not a persistent recycle bin. `moveFile` falls back to copy+delete for cross-device moves (temp dir may be on another volume).

### Frontend structure

- `App.tsx` — top-level state: which `project` is open, which `section` is active, sidebar/focus-mode toggles. Renders `StartupScreen` until a project loads, then a sidebar + the active section view.
- `components/views/*` — one component per sidebar section (Manuscript, Outline, Characters, WorldBuilding, ProjectSettings, Trash).
- `components/*` — shared editors (`DocEditor`, `CharacterEditor`, `CodexEditor`, `AtlasView`).
- `LoreOverlay` — search results for a character or codex entry open here, read-only, when the manuscript is showing; `ManuscriptView` stays mounted underneath so the cursor doesn't move. From any other section they open their full page. Overlays use `useOverlayFocus` (`ui.ts`) to hand focus back on close.
- `src/*.ts` (non-component) — pure-ish domain helpers: ids and default titles (`docnames`), outline/character/codex/atlas data shapes, focus-mode resolution (`focus`).
- Plain React 18 + Vite, no router or state library; navigation is the `section` enum in `App.tsx`. Recent-projects list and similar UI prefs live in browser `localStorage`, not on disk.

### Search and replace (`search.ts`, `SearchOverlay.tsx`)

Opening the panel reads the whole project into an in-memory index. Each `SearchField` can write itself back into its parsed file, so whatever search finds, replace can rename: a new searchable field needs nothing extra. Search ignores case; replace only touches whole words with the same capitals, and writes only after the preview is confirmed. Both call `flushSaves()` first, so **any new auto-saving editor must register with `useFlush`** (`flush.ts`), or its pending save could overwrite a replace. After a replace, `revision` in `App.tsx` goes up and the open view rereads its files.

### Focus mode

A per-project writing mode (dim non-active sentences, typewriter scrolling, hide chrome). Settings persist in `project.json` as `FocusSettings`. Note the custom `FocusSettings.UnmarshalJSON` in `project.go`: it starts from defaults so a config written by an older build (missing newer keys) keeps each absent flag at its *default*, not Go's zero value. A nil `Focus` on load is backfilled with `defaultFocusSettings()`.

### macOS specifics

`main.go` builds a native menu bar only on darwin (for the standard Edit shortcuts and the AppKit-provided "Enter Full Screen"), and sets an empty `mac.Options{}` so Wails keeps the green zoom traffic-light enabled.
