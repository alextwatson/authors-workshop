import SwiftUI

/// How a beta reader likes to read: text size, theme and layout. One setting
/// for every shared book on the phone, kept with @AppStorage under these keys.
enum ReaderSettings {
    static let sizeKey = "readerTextSize"
    static let themeKey = "readerTheme"
    static let layoutKey = "readerLayout"

    /// The text sizes A− / A+ step through; 19 matches the writing editor.
    static let sizes: [Double] = [15, 17, 19, 21, 23, 26, 29]
    static let defaultSize: Double = 19
}

enum ReaderTheme: String, CaseIterable {
    case dark, paper
}

enum ReaderLayout: String, CaseIterable {
    case pages, scroll
}

/// The colors of a shared book. Dark is the app's own look (Theme); paper is
/// an off-white tan page with black text.
struct ReaderPalette {
    let bg: UIColor
    let raised: UIColor
    let border: UIColor
    let text: UIColor
    let dim: UIColor
    let faint: UIColor
    let accent: UIColor
    let highlight: UIColor
    let scheme: ColorScheme

    static func of(_ theme: ReaderTheme) -> ReaderPalette {
        switch theme {
        case .dark:
            ReaderPalette(
                bg: UIColor(hex: 0x111113), raised: UIColor(hex: 0x18181B), border: UIColor(hex: 0x293121),
                text: UIColor(hex: 0xD8D5CE), dim: UIColor(hex: 0x8D8A82), faint: UIColor(hex: 0x5C5A54),
                accent: UIColor(hex: 0xB37B22), highlight: UIColor(hex: 0xB37B22).withAlphaComponent(0.32),
                scheme: .dark
            )
        case .paper:
            ReaderPalette(
                bg: UIColor(hex: 0xF4ECD8), raised: UIColor(hex: 0xEDE3CA), border: UIColor(hex: 0xD9CCAE),
                text: UIColor(hex: 0x1A1A1A), dim: UIColor(hex: 0x5E5546), faint: UIColor(hex: 0x958A74),
                accent: UIColor(hex: 0x8A5A12), highlight: UIColor(hex: 0xF2C14E).withAlphaComponent(0.55),
                scheme: .light
            )
        }
    }
}

extension UIColor {
    convenience init(hex: UInt32) {
        self.init(
            red: CGFloat((hex >> 16) & 0xFF) / 255,
            green: CGFloat((hex >> 8) & 0xFF) / 255,
            blue: CGFloat(hex & 0xFF) / 255,
            alpha: 1
        )
    }
}
