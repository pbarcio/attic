import CryptoKit
import SwiftUI

extension Kind {
    var colors: [Color] {
        func c(_ a: UInt32, _ b: UInt32) -> [Color] { [a, b].map { Color(red: Double($0 >> 16 & 255) / 255, green: Double($0 >> 8 & 255) / 255, blue: Double($0 & 255) / 255) } }
        return switch self {
        case .pdf: c(0xfb7185, 0xe11d48); case .image, .slides: c(0xfbbf24, 0xf97316); case .video: c(0x818cf8, 0x4f46e5); case .doc, .text: c(0x5eead4, 0x0d9488); case .sheet: c(0x86efac, 0x16a34a)
        case .code: c(0x64748b, 0x1e293b); case .folder: c(0xc4b5fd, 0x7c3aed); case .zip, .other: c(0xd6d3d1, 0x78716c); case .audio: c(0xf0abfc, 0xc026d3); case .page: c(0xeceafd, 0xd5d1fa)
        }
    }
}

/// The small pictures. They are made by the server, and kept here until iOS needs the room.
actor Pictures {
    static let shared = Pictures()
    private let memory: NSCache<NSString, UIImage> = { let c = NSCache<NSString, UIImage>(); c.totalCostLimit = 60 << 20; return c }()
    private let folder = URL.cachesDirectory.appending(path: "pictures", directoryHint: .isDirectory)
    private var running: [String: Task<UIImage?, Never>] = [:]
    private var none: Set<String> = []

    func get(_ s: Server, _ i: Item, large: Bool = false) async -> UIImage? {
        let id = SHA256.hash(data: Data("\(s.account.id) \(i.id) \(i.time) \(i.size) \(large)".utf8)).prefix(16).map { String(format: "%02x", $0) }.joined()
        if let m = memory.object(forKey: id as NSString) { return m }
        if none.contains(id) { return nil }
        if let t = running[id] { return await t.value }
        let file = folder.appending(path: id)
        let t = Task<UIImage?, Never> {
            if let d = try? Data(contentsOf: file), let u = UIImage(data: d) { return await u.byPreparingForDisplay() ?? u }
            guard let (d, answer) = try? await Server.session.data(for: s.request("GET", "/api/thumb", i.place.query + (large ? [("large", "1")] : []))) else { return nil }
            guard (try? Server.check(d, answer)) != nil, let u = UIImage(data: d) else { self.never(id); return nil }
            try? FileManager.default.createDirectory(at: self.folder, withIntermediateDirectories: true)
            try? d.write(to: file, options: .completeFileProtectionUntilFirstUserAuthentication)
            return await u.byPreparingForDisplay() ?? u
        }
        running[id] = t
        let u = await t.value
        running[id] = nil
        if let u { memory.setObject(u, forKey: id as NSString, cost: Int(u.size.width * u.size.height * u.scale * u.scale * 4)) }
        return u
    }
    private func never(_ id: String) { none.insert(id) }
}

/// The square in front of a name; for pictures it is the picture.
struct Tile: View {
    @Environment(AppModel.self) private var model
    let item: Item
    var size: CGFloat = 40
    /// As wide as there is room, for the grid
    var wide = false
    /// On another server: there are no small pictures of what lies there
    var far = false
    @State private var picture: UIImage?
    var body: some View {
        let kind = Kind(item), r = wide ? 14 : size * 0.275
        ZStack {
            LinearGradient(colors: kind.colors, startPoint: .topLeading, endPoint: .bottomTrailing)
            if !item.icon.isEmpty, item.isPage { Text(item.icon).font(.system(size: wide ? 40 : size * 0.52)) } else {
                Image(systemName: kind.symbol).font(.system(size: wide ? 32 : size * 0.45, weight: .medium)).foregroundStyle(kind == .page ? Color(red: 79/255, green: 70/255, blue: 197/255) : .white)
            }
        }
        .overlay { if let picture { Image(uiImage: picture).resizable().scaledToFill().allowsHitTesting(false) } }
        .overlay(alignment: .bottomLeading) { if wide, kind != .folder, kind != .page, !Kind.ending(item.name).isEmpty { Text(Kind.ending(item.name).uppercased()).font(.jakarta(10.5, .heavy)).foregroundStyle(.white).padding(.horizontal, 8).padding(.vertical, 4).background(Capsule().fill(.black.opacity(0.55))).padding(8) } }
        .frame(width: wide ? nil : size, height: wide ? nil : size)
        .clipShape(RoundedRectangle(cornerRadius: r, style: .continuous))
        .contentShape(RoundedRectangle(cornerRadius: r, style: .continuous))
        .accessibilityHidden(true)
        .task(id: "\(item.id) \(item.time)") {
            guard !far, Kind.hasPicture(item), let s = model.server else { picture = nil; return }
            picture = await Pictures.shared.get(s, item)
        }
    }
}

/// A line of a list: the square, the name, and what there is to say about it.
struct ItemRow: View {
    @Environment(Kept.self) private var kept
    let item: Item
    var place = false
    var said: String?
    var far = false
    var body: some View {
        HStack(spacing: 13) {
            Tile(item: item, far: far)
            VStack(alignment: .leading, spacing: 2) {
                Text(item.title).font(.jakarta(15, .semibold)).foregroundStyle(Color.strong).lineLimit(2).truncationMode(.middle)
                HStack(spacing: 5) {
                    if item.star { Image(systemName: "star.fill").foregroundStyle(.yellow).accessibilityLabel("Favorite") }
                    if item.links > 0 { Image(systemName: "link").accessibilityLabel("Has a link") }
                    if !far, kept.has(item) { Image(systemName: "arrow.down.circle.fill").foregroundStyle(Color.good).accessibilityLabel("On this device") }
                    Text(said ?? facts).lineLimit(1).truncationMode(.middle)
                }
                .font(.jakarta(12.5)).foregroundStyle(Color.muted).imageScale(.small)
            }
            Spacer(minLength: 0)
        }
        .padding(.vertical, 3).contentShape(Rectangle())
    }
    private var facts: String { [place ? item.whereabouts : nil, item.folder ? nil : Say.size(item.size), item.time > 0 ? Say.when(item.time) : nil].compactMap { $0 }.joined(separator: " · ") }
}

struct GridCell: View {
    let item: Item
    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            Color.clear.aspectRatio(1.12, contentMode: .fit).overlay { Tile(item: item, wide: true) }.clipShape(RoundedRectangle(cornerRadius: 14, style: .continuous))
            Text(item.title).font(.jakarta(14, .semibold)).foregroundStyle(Color.strong).lineLimit(1).truncationMode(.middle).padding(.top, 8)
            Text(item.folder ? Say.when(item.time) : "\(Say.size(item.size)) · \(Say.when(item.time))").font(.jakarta(12)).foregroundStyle(Color.muted).lineLimit(1)
        }
        .contentShape(Rectangle())
    }
}
