import SwiftUI

/// The reader's "Aa" panel: text size, theme and layout, applied as they
/// change. Shared by every shared book on the phone.
struct ReaderSettingsView: View {
    @AppStorage(ReaderSettings.sizeKey) private var textSize = ReaderSettings.defaultSize
    @AppStorage(ReaderSettings.themeKey) private var theme = ReaderTheme.dark
    @AppStorage(ReaderSettings.layoutKey) private var layout = ReaderLayout.pages

    private var palette: ReaderPalette { .of(theme) }
    private var step: Int {
        ReaderSettings.sizes.enumerated().min { abs($0.element - textSize) < abs($1.element - textSize) }?.offset ?? 2
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 22) {
            Text("Reading")
                .font(.headline)
                .foregroundStyle(Color(palette.text))

            HStack(spacing: 12) {
                sizeButton("A", size: 15, by: -1)
                Text("The quick brown fox")
                    .font(Theme.serif(textSize))
                    .foregroundStyle(Color(palette.text))
                    .lineLimit(1)
                    .minimumScaleFactor(0.5)
                    .frame(maxWidth: .infinity)
                sizeButton("A", size: 24, by: 1)
            }

            HStack(spacing: 12) {
                swatch(.dark, label: "Dark")
                swatch(.paper, label: "Paper")
            }

            Picker("Layout", selection: $layout) {
                Text("Pages").tag(ReaderLayout.pages)
                Text("Scroll").tag(ReaderLayout.scroll)
            }
            .pickerStyle(.segmented)
        }
        .padding(24)
        .frame(maxHeight: .infinity, alignment: .top)
        .background(Color(palette.raised).ignoresSafeArea())
        .preferredColorScheme(palette.scheme)
        .tint(Color(palette.accent))
    }

    private func sizeButton(_ label: String, size: CGFloat, by delta: Int) -> some View {
        let next = step + delta
        return Button {
            textSize = ReaderSettings.sizes[next]
        } label: {
            Text(label)
                .font(Theme.serif(size))
                .foregroundStyle(Color(palette.text))
                .frame(width: 52, height: 44)
                .overlay(RoundedRectangle(cornerRadius: 8).stroke(Color(palette.border)))
        }
        .disabled(!ReaderSettings.sizes.indices.contains(next))
        .accessibilityLabel(delta < 0 ? "Smaller text" : "Larger text")
    }

    private func swatch(_ option: ReaderTheme, label: String) -> some View {
        let p = ReaderPalette.of(option)
        return Button { theme = option } label: {
            Text(label)
                .font(Theme.serif(17))
                .foregroundStyle(Color(p.text))
                .frame(maxWidth: .infinity)
                .padding(.vertical, 14)
                .background(Color(p.bg), in: RoundedRectangle(cornerRadius: 8))
                .overlay(RoundedRectangle(cornerRadius: 8)
                    .stroke(theme == option ? Color(palette.accent) : Color(palette.border), lineWidth: theme == option ? 2 : 1))
        }
    }
}
