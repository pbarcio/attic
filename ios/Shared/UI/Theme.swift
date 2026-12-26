import SwiftUI
import UIKit

// The website's look (web/style.css): Plus Jakarta Sans, the same colours in light and dark, pill buttons, panels with a fine line.

extension Color {
    static let canvas = Color("Canvas")         // --bg
    static let panel = Color("Panel")           // --panel
    static let panel2 = Color("Panel2")         // --panel-2
    static let line = Color("Line")             // --line
    static let ink = Color("Ink")               // --text
    static let strong = Color("Strong")         // --text-strong
    static let soft = Color("Soft")             // --soft-text
    static let muted = Color("Muted")           // --muted
    static let dim = Color("Dim")               // --dim
    static let accent = Color("AccentColor")     // --accent
    static let accentText = Color("AccentText") // --accent-text
    static let accent2 = Color("Accent2")       // --accent-2
    static let inkTone = Color("InkTone")       // rgba(var(--ink), a)
    static let good = Color(uiColor: UIColor { $0.userInterfaceStyle == .dark ? UIColor(red: 134/255, green: 239/255, blue: 172/255, alpha: 1) : UIColor(red: 21/255, green: 128/255, blue: 61/255, alpha: 1) }) // --good-text
    static let bad = Color(uiColor: UIColor { $0.userInterfaceStyle == .dark ? UIColor(red: 252/255, green: 165/255, blue: 165/255, alpha: 1) : UIColor(red: 185/255, green: 28/255, blue: 28/255, alpha: 1) }) // --bad-text
    static let warn = Color(uiColor: UIColor { $0.userInterfaceStyle == .dark ? UIColor(red: 252/255, green: 211/255, blue: 77/255, alpha: 1) : UIColor(red: 180/255, green: 83/255, blue: 9/255, alpha: 1) }) // --warn-text
}

extension ShapeStyle where Self == LinearGradient {
    /// linear-gradient(90deg, var(--accent), var(--accent-2))
    static var brand: LinearGradient { LinearGradient(colors: [.accent, .accent2], startPoint: .leading, endPoint: .trailing) }
}

extension Font {
    /// The website's typeface. Sizes follow Dynamic Type from the given base size.
    static func jakarta(_ size: CGFloat, _ weight: Font.Weight = .regular, relativeTo style: Font.TextStyle = .body) -> Font {
        let name = switch weight {
        case .heavy, .black: "PlusJakartaSans-ExtraBold"
        case .bold: "PlusJakartaSans-Bold"
        case .semibold: "PlusJakartaSans-SemiBold"
        case .medium: "PlusJakartaSans-Medium"
        default: "PlusJakartaSans-Regular"
        }
        return .custom(name, size: size, relativeTo: style)
    }
}

enum Appearance: String, CaseIterable, Identifiable {
    case light, dark, system
    var id: String { rawValue }
    var label: LocalizedStringKey { switch self { case .light: "Light"; case .dark: "Dark"; case .system: "Match device" } }
    var scheme: ColorScheme? { switch self { case .light: .light; case .dark: .dark; case .system: nil } }
}

extension View {
    /// .panel: var(--panel), 1px var(--line), radius 14, the light theme's faint shadow.
    func card(_ radius: CGFloat = 14) -> some View {
        background(RoundedRectangle(cornerRadius: radius, style: .continuous).fill(Color.panel))
            .overlay(RoundedRectangle(cornerRadius: radius, style: .continuous).strokeBorder(Color.line, lineWidth: 1))
            .shadow(color: Color(red: 15/255, green: 23/255, blue: 42/255).opacity(0.05), radius: 1, y: 1)
    }
    /// The page background behind scrolling content and forms.
    /// A window with a long form: on the iPad higher than usual, or the button at its end is below the edge.
    @ViewBuilder func tall() -> some View {
        if #available(iOS 18, *) { presentationDetents([.large]).presentationSizing(Tall()) } else { presentationDetents([.large]) }
    }
    func canvas() -> some View {
        scrollContentBackground(.hidden).background(Color.canvas.ignoresSafeArea())
    }
}

// MARK: - Buttons

/// .btn.btn-primary.btn-lg: gradient pill with the indigo glow.
struct PrimaryPill: ButtonStyle {
    var large = true
    func makeBody(configuration: Configuration) -> some View {
        configuration.label
            .font(.jakarta(large ? 16 : 14, .bold))
            .foregroundStyle(.white).lineLimit(1).minimumScaleFactor(0.75)
            .padding(.horizontal, large ? 20 : 16).frame(minHeight: large ? 48 : 38)
            .background(Capsule().fill(.brand))
            .shadow(color: Color(red: 99/255, green: 102/255, blue: 241/255).opacity(0.55), radius: 12, y: 8)
            .brightness(configuration.isPressed ? 0.06 : 0)
            .scaleEffect(configuration.isPressed ? 0.98 : 1)
    }
}

/// .btn.btn-glass: rgba(ink, .1) fill, rgba(ink, .14) border. Round when the label is an icon only.
struct GlassPill: ButtonStyle {
    var round = false
    var large = true
    func makeBody(configuration: Configuration) -> some View {
        let h: CGFloat = large ? 48 : 38
        configuration.label
            .font(.jakarta(large ? 16 : 14, .bold))
            .foregroundStyle(Color.strong).lineLimit(1).minimumScaleFactor(0.75)
            .padding(.horizontal, round ? 0 : 18)
            .frame(minWidth: round ? h : nil, minHeight: h)
            .background(Capsule().fill(Color.inkTone.opacity(configuration.isPressed ? 0.16 : 0.1)))
            .overlay(Capsule().strokeBorder(Color.inkTone.opacity(0.14), lineWidth: 1))
    }
}

/// .chip
struct ChipStyle: ButtonStyle {
    var on = false
    func makeBody(configuration: Configuration) -> some View {
        configuration.label
            .font(.jakarta(13.5, .semibold))
            .foregroundStyle(on ? Color.accentText : Color.muted)
            .padding(.horizontal, 14).padding(.vertical, 7)
            .background(Capsule().fill(on ? Color.accent.opacity(0.12) : Color.panel))
            .overlay(Capsule().strokeBorder(on ? Color.accent.opacity(0.35) : Color.line, lineWidth: 1))
            .opacity(configuration.isPressed ? 0.8 : 1)
    }
}

// MARK: - Pieces

/// .hero-bar: 6px track rgba(ink, .12), gradient fill.
struct GradientBar: View {
    let value: Double
    var height: CGFloat = 6
    var body: some View {
        GeometryReader { g in
            ZStack(alignment: .leading) {
                Capsule().fill(Color.inkTone.opacity(0.12))
                Capsule().fill(.brand).frame(width: max(value > 0 ? height : 0, g.size.width * min(1, max(0, value))))
            }
        }
        .frame(height: height)
        .accessibilityElement().accessibilityLabel("\(Int((value * 100).rounded())) percent")
    }
}

/// .row-head: "Title  12 ›"
struct RowHead: View {
    let title: LocalizedStringKey
    var count: Int? = nil
    /// The arrow, only where the title opens the whole list.
    var more = false
    var body: some View {
        HStack(alignment: .firstTextBaseline, spacing: 8) {
            Text(title).font(.jakarta(19, .heavy, relativeTo: .title3)).tracking(-0.4).foregroundStyle(Color.strong)
            if let count { Text("\(count)").font(.jakarta(15, .medium)).foregroundStyle(Color.dim) }
            if more { Image(systemName: "chevron.right").font(.system(size: 13, weight: .bold)).foregroundStyle(Color.dim) }
        }
        .accessibilityElement(children: .combine)
    }
}

/// .page-title
struct PageTitle: View {
    let text: LocalizedStringKey
    init(_ text: LocalizedStringKey) { self.text = text }
    var body: some View {
        Text(text).font(.jakarta(30, .heavy, relativeTo: .largeTitle)).tracking(-0.9).foregroundStyle(Color.strong)
            .accessibilityAddTraits(.isHeader)
    }
}

/// The eyebrow above the hero title: "CONTINUE LISTENING ›"
struct Eyebrow: View {
    let text: LocalizedStringKey
    var body: some View {
        HStack(spacing: 4) {
            Text(text).font(.jakarta(11.5, .heavy, relativeTo: .caption)).tracking(1.6)
            Image(systemName: "chevron.right").font(.system(size: 9, weight: .heavy))
        }
        .foregroundStyle(Color.accentText)
    }
}

// MARK: - Kinds of files

extension Kind {
    var colors: [Color] {
        func c(_ a: UInt32, _ b: UInt32) -> [Color] { [a, b].map { Color(red: Double($0 >> 16 & 255) / 255, green: Double($0 >> 8 & 255) / 255, blue: Double($0 & 255) / 255) } }
        return switch self {
        case .pdf: c(0xfb7185, 0xe11d48); case .image, .slides: c(0xfbbf24, 0xf97316); case .video: c(0x818cf8, 0x4f46e5); case .doc, .text: c(0x5eead4, 0x0d9488); case .sheet: c(0x86efac, 0x16a34a)
        case .code: c(0x64748b, 0x1e293b); case .folder: c(0xc4b5fd, 0x7c3aed); case .zip, .other: c(0xd6d3d1, 0x78716c); case .audio: c(0xf0abfc, 0xc026d3); case .page: c(0xeceafd, 0xd5d1fa)
        }
    }
}
struct KindTile: View {
    let kind: Kind
    var size: CGFloat = 40
    var body: some View {
        Image(systemName: kind.symbol).font(.system(size: size * 0.45, weight: .medium)).foregroundStyle(kind == .page ? Color(red: 79/255, green: 70/255, blue: 197/255) : .white).frame(width: size, height: size)
            .background(RoundedRectangle(cornerRadius: size * 0.275, style: .continuous).fill(LinearGradient(colors: kind.colors, startPoint: .topLeading, endPoint: .bottomTrailing)))
    }
}

/// What SwiftUI leaves to UIKit: the letters of the bars.
enum Look {
    @MainActor static func setUp() {
        let bar = UINavigationBar.appearance()
        bar.titleTextAttributes = [.font: UIFontMetrics(forTextStyle: .headline).scaledFont(for: UIFont(name: "PlusJakartaSans-Bold", size: 16) ?? .boldSystemFont(ofSize: 16)), .foregroundColor: UIColor(named: "Strong") ?? .label]
        bar.largeTitleTextAttributes = [.font: UIFontMetrics(forTextStyle: .largeTitle).scaledFont(for: UIFont(name: "PlusJakartaSans-ExtraBold", size: 30) ?? .boldSystemFont(ofSize: 30)), .foregroundColor: UIColor(named: "Strong") ?? .label, .kern: -0.9]
        UITabBarItem.appearance().setTitleTextAttributes([.font: UIFont(name: "PlusJakartaSans-SemiBold", size: 10.5) ?? .systemFont(ofSize: 10.5)], for: .normal)
    }
}

@available(iOS 18, *) private struct Tall: PresentationSizing {
    func proposedSize(for _: PresentationSizingRoot, context _: PresentationSizingContext) -> ProposedViewSize { .init(width: 600, height: 860) }
}
