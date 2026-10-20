# Fix notes

Things to fix later.

## The download disk image looks bare

When the `.dmg` opens, it's a huge empty Finder window with two small icons. The app is on the right and Applications on the left, which is backwards for dragging, and nothing tells the writer what to do.

- **Name:** the app shows as `authors-workshop`, not "Author's Workshop". It's staged as `build/bin/authors-workshop.app` (from `name`/`outputfilename` in `wails.json`), and the same name follows it into /Applications.
- **Layout:** `release.sh` makes the image with a plain `hdiutil create -srcfolder`, so Finder uses its defaults: no window size, icon positions, icon size, or background.

To fix:

1. Stage the app as `Author's Workshop.app`. Renaming the bundle folder doesn't break its signature, but check it with `codesign --verify` and `spctl` after the rename. The other option is changing `outputfilename`, which would also rename the app on its own.
2. Lay out the window: make a read-write image, mount it, and set the window with AppleScript through Finder (about 600×400, icon view, 128px icons, app on the left, Applications on the right, toolbar and sidebar hidden, and a background image with a soft arrow in the app's colours). Then convert the image to UDZO. The `create-dmg` tool does all of this, but it's an extra dependency.
3. Keep signing, notarizing, and stapling the final `.dmg` exactly as now.
