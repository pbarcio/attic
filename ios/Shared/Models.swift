import Foundation
import UniformTypeIdentifiers

struct Place: Codable, Hashable, Sendable {
    var space: String
    var path: String
    static let mine = Place(space: "mine", path: ""), shared = Place(space: "shared", path: "")
    var name: String { path.isEmpty ? (space == "mine" ? "My files" : "Shared") : (path as NSString).lastPathComponent }
    /// What one other person shares is a space of its own ("with-7") with only that in it. It is found among the shared things: there is nothing between the two.
    var far: Bool { space.hasPrefix("with-") }
    var up: Place { let p = (path as NSString).deletingLastPathComponent; return far && (p.isEmpty || p == "Documents") ? .shared : Place(space: space, path: p) }
    func into(_ name: String) -> Place { Place(space: space, path: path.isEmpty ? name : "\(path)/\(name)") }
    var query: [(String, String)] { [("space", space), ("path", path)] }
    /// Is path the thing that is shared, or in it? The pages below a page belong to it.
    static func holds(_ thing: String, _ path: String) -> Bool {
        if path == thing || path.hasPrefix(thing + "/") { return true }
        guard thing.lowercased().hasSuffix(".md") else { return false }
        let folder = String(thing.dropLast(3))
        return path == folder || path.hasPrefix(folder + "/")
    }
}

struct Item: Codable, Hashable, Sendable, Identifiable {
    var space: String
    var path: String
    var name: String
    var folder = false
    var size: Int64 = 0
    var time: Int64 = 0
    var star = false
    var at: Int64 = 0
    var versions = 0
    var links = 0
    /// With how many people here it is shared
    var people = 0
    var icon = ""
    /// Whose it is, if another person shares it: then whether one may only look, and whether it is the very thing that is shared
    var by = ""
    var look = false
    var root = false
    /// It can get another name and another place, and be thrown away
    var free: Bool { !look && !root }
    var id: String { "\(space)/\(path)" }
    var place: Place { Place(space: space, path: path) }
    /// Where it lies: "My files / Reports"
    var whereabouts: String { let up = place.up; return up.path.isEmpty ? up.name : "\(up.space == "mine" ? "My files" : "Shared") / \(up.path.replacingOccurrences(of: "/", with: " / "))" }
    var isPage: Bool { !folder && path.hasPrefix("Documents/") && name.lowercased().hasSuffix(".md") }
    var title: String { isPage ? String(name.dropLast(3)) : name }

    private enum K: String, CodingKey { case space, path, name, folder, size, time, star, at, versions, links, people, icon, by, look, root }
    init(space: String, path: String, name: String, folder: Bool = false, size: Int64 = 0, time: Int64 = 0) { (self.space, self.path, self.name, self.folder, self.size, self.time) = (space, path, name, folder, size, time) }
    init(from d: Decoder) throws {
        let c = try d.container(keyedBy: K.self)
        space = try c.decode(String.self, forKey: .space)
        path = try c.decode(String.self, forKey: .path)
        name = try c.decodeIfPresent(String.self, forKey: .name) ?? (path as NSString).lastPathComponent
        folder = try c.decodeIfPresent(Bool.self, forKey: .folder) ?? false
        size = try c.decodeIfPresent(Int64.self, forKey: .size) ?? 0
        time = try c.decodeIfPresent(Int64.self, forKey: .time) ?? 0
        star = try c.decodeIfPresent(Bool.self, forKey: .star) ?? false
        at = try c.decodeIfPresent(Int64.self, forKey: .at) ?? 0
        versions = try c.decodeIfPresent(Int.self, forKey: .versions) ?? 0
        links = try c.decodeIfPresent(Int.self, forKey: .links) ?? 0
        people = try c.decodeIfPresent(Int.self, forKey: .people) ?? 0
        icon = try c.decodeIfPresent(String.self, forKey: .icon) ?? ""
        by = try c.decodeIfPresent(String.self, forKey: .by) ?? ""
        look = try c.decodeIfPresent(Bool.self, forKey: .look) ?? false
        root = try c.decodeIfPresent(Bool.self, forKey: .root) ?? false
    }
}

struct Items<T: Decodable & Sendable>: Decodable, Sendable { var items: [T] }
/// What is in a folder; with whose it is, if another person shares it
struct Inside: Decodable, Sendable { var items: [Item]; var by: String?; var look: Bool? }
struct Things: Encodable { var items: [Place]; var to: Place?; var name: String? }
struct Paths: Decodable { var paths: [String] }
struct IDs: Codable { var ids: [String] }
struct OnePath: Decodable { var path: String }

/// Who sees what, among the people who live on one Attic
struct Member: Decodable, Hashable, Sendable, Identifiable { var id: Int64, name: String, change: Bool }
struct Around: Decodable, Sendable {
    struct Person: Decodable, Hashable, Sendable, Identifiable { var id: Int64, name: String }
    var with: [Item], mine: [Own], people: [Person]
}
struct Own: Decodable, Hashable, Sendable, Identifiable {
    var id: Int64, space: String, path: String, name: String, folder: Bool, gone: Bool, people: [Member]
    var item: Item { Item(space: space, path: path, name: name, folder: folder) }
    var facts: String {
        let may = people.filter(\.change).map(\.name), look = people.filter { !$0.change }.map(\.name)
        if may.isEmpty || look.isEmpty { return "With \(Say.names(people.map(\.name))) · can \(may.isEmpty ? "look" : "change it")" }
        return "\(Say.names(may)) can change it · \(Say.names(look)) can look"
    }
    /// What happens when it isn't shared any more
    static func ends(_ people: [Member]) -> String { "\(Say.names(people.map(\.name))) \(people.count == 1 ? "doesn’t" : "don’t") see it any more. It stays where it is in your files." }
}

struct Me: Decodable, Sendable { var name: String; var role: String; var used: Int64; var quota: Int64; var free: Int64 }
struct Status: Decodable, Sendable { var app: Int?; var signedIn: Bool; var demo: Int?; var setup: Bool? }

/// What kind of thing a file is, by its ending. The same list as on the website.
enum Kind: String {
    case folder, image, video, audio, pdf, sheet, text, doc, slides, code, zip, page, other
    private static let endings: [Kind: String] = [.image: "jpg jpeg png gif webp avif heic heif bmp tif tiff svg", .video: "mp4 mov m4v webm mkv avi", .audio: "mp3 m4a aac ogg opus wav flac", .pdf: "pdf", .sheet: "xls xlsx ods csv tsv numbers",
        .text: "txt md markdown log rtf", .doc: "doc docx odt pages", .slides: "ppt pptx odp key", .code: "js mjs ts json yml yaml toml ini conf sh py go rs c h cpp java css html htm xml sql php rb swift env dockerfile", .zip: "zip tar gz tgz 7z rar bz2 xz dmg iso"]
    private static let by: [String: Kind] = Dictionary(uniqueKeysWithValues: endings.flatMap { k, l in l.split(separator: " ").map { (String($0), k) } })
    static func ending(_ name: String) -> String { (name as NSString).pathExtension.lowercased() }
    init(_ i: Item) { self = i.folder ? .folder : i.isPage ? .page : Kind.by[Kind.ending(i.name)] ?? .other }
    init(name: String, folder: Bool = false) { self = folder ? .folder : Kind.by[Kind.ending(name)] ?? .other }
    var symbol: String {
        switch self {
        case .folder: "folder"; case .image: "photo"; case .video: "play"; case .audio: "music.note"; case .pdf, .text, .doc, .page: "doc.text"; case .sheet: "tablecells"
        case .slides: "rectangle.on.rectangle"; case .code: "chevron.left.forwardslash.chevron.right"; case .zip: "archivebox"; case .other: "doc"
        }
    }
    static func hasPicture(_ i: Item) -> Bool { !i.folder && ["jpg", "jpeg", "png", "gif", "webp", "avif", "heic", "heif", "tif", "tiff", "pdf"].contains(ending(i.name)) }
    static func type(_ name: String) -> UTType { UTType(filenameExtension: ending(name)) ?? .data }
}

enum Say {
    /// As on the website: thousands, not 1024
    static func size(_ n: Int64) -> String {
        if n < 1000 { return "\(n) B" }
        var x = Double(n), u = -1
        repeat { x /= 1000; u += 1 } while x >= 999.5 && u < 3
        return "\(x < 9.95 ? x.formatted(.number.precision(.fractionLength(1))) : x.formatted(.number.precision(.fractionLength(0)))) \(["KB", "MB", "GB", "TB"][u])"
    }
    static func when(_ sec: Int64) -> String {
        if sec <= 0 { return "" }
        let d = Date(timeIntervalSince1970: Double(sec)), ago = -d.timeIntervalSinceNow, cal = Calendar.current
        if ago >= 0, ago < 60 { return "Just now" }
        if ago >= 0, ago < 3600 { return "\(Int(ago / 60)) min ago" }
        if cal.isDateInToday(d) { return d.formatted(date: .omitted, time: .shortened) }
        if cal.isDateInYesterday(d) { return "Yesterday" }
        return cal.isDate(d, equalTo: .now, toGranularity: .year) ? d.formatted(.dateTime.month(.abbreviated).day()) : d.formatted(.dateTime.month(.abbreviated).day().year())
    }
    /// "Kim, Alex and Jo"; from the fourth on only how many
    static func names(_ l: [String]) -> String { l.count > 3 ? many(l.count, "person", "people") : l.count < 2 ? l.first ?? "" : "\(l.dropLast().joined(separator: ", ")) and \(l.last!)" }
    static func day(_ sec: Int64) -> String { Date(timeIntervalSince1970: Double(sec)).formatted(date: .abbreviated, time: .omitted) }
    static func exact(_ sec: Int64) -> String { Date(timeIntervalSince1970: Double(sec)).formatted(date: .abbreviated, time: .shortened) }
    static func many(_ n: Int, _ one: String, _ more: String? = nil) -> String { "\(n.formatted()) \(n == 1 ? one : more ?? one + "s")" }
    /// A long name, shortened in the middle: the beginning and the ending say the most.
    static func brief(_ name: String, _ max: Int = 34) -> String { name.count <= max ? name : "\(name.prefix(max - 13))…\(name.suffix(12))" }
}

/// What the server is told about a short link, and what it says when there is one.
struct ShortSaid: Encodable { var url: String, title: String, name: String? = nil, expires: Int64 = 0, off = false }
struct ShortMade: Decodable { var id: Int64, link: String }
