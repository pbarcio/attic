import CryptoKit
import SwiftUI

/// What stays on this device: files and folders that are there without a connection, too. When they change on the server they are fetched again.
@MainActor @Observable final class Kept {
    /// Things somebody has chosen; a folder stands for everything in it.
    private(set) var chosen: [Item] = []
    /// Everything that is here, by space and path.
    private(set) var here: [String: Item] = [:]
    private(set) var busy: Set<String> = []
    private(set) var part: [String: Double] = [:]
    @ObservationIgnored weak var model: AppModel?
    @ObservationIgnored private var server: Server?
    @ObservationIgnored private var running: Task<Void, Never>?
    private struct Book: Codable { var chosen: [Item] = [], here: [String: Item] = [:] }

    private static let root = URL.applicationSupportDirectory.appending(path: "kept", directoryHint: .isDirectory)
    private static func folder(_ a: Account) -> URL { root.appending(path: a.id, directoryHint: .isDirectory) }
    private var book: URL? { server.map { Self.folder($0.account).appending(path: "list.json") } }

    func use(_ s: Server?) {
        running?.cancel()
        running = nil
        server = s
        busy = []
        let b = book.flatMap { try? Data(contentsOf: $0) }.flatMap { try? JSONDecoder().decode(Book.self, from: $0) } ?? Book()
        (chosen, here) = (b.chosen, b.here)
        Task { await refresh() }
    }
    func forget(_ a: Account) { try? FileManager.default.removeItem(at: Self.folder(a)) }
    private func save() {
        guard let book else { return }
        do {
            try FileManager.default.createDirectory(at: book.deletingLastPathComponent(), withIntermediateDirectories: true)
            var d = book.deletingLastPathComponent(), v = URLResourceValues()
            v.isExcludedFromBackup = true // it can be fetched again
            try d.setResourceValues(v)
            try JSONEncoder().encode(Book(chosen: chosen, here: here)).write(to: book, options: [.atomic, .completeFileProtectionUntilFirstUserAuthentication])
        } catch { model?.oops(error) }
    }
    /// The name of the file here says nothing about its place, so no name from the server can lead anywhere else.
    private func file(_ i: Item) -> URL? {
        server.map { Self.folder($0.account).appending(path: SHA256.hash(data: Data(i.id.utf8)).prefix(16).map { String(format: "%02x", $0) }.joined(), directoryHint: .isDirectory).appending(path: (i.name as NSString).lastPathComponent) }
    }

    func has(_ i: Item) -> Bool { chosen.contains { $0.id == i.id } }
    /// The file, if it is here as it is on the server.
    func find(_ i: Item) -> URL? { if let h = here[i.id], h.time == i.time, h.size == i.size || i.time == 0, let f = file(h), FileManager.default.fileExists(atPath: f.path(percentEncoded: false)) { f } else { nil } }
    /// What is kept of a file, whether it is the newest or not
    func whatever(_ id: String) -> Data? { here[id].flatMap(file).flatMap { try? Data(contentsOf: $0) } }
    var size: Int64 { here.values.reduce(0) { $0 + $1.size } }

    func flip(_ i: Item) {
        if has(i) { chosen.removeAll { $0.id == i.id }; sweep(); save(); model?.toast("“\(Say.brief(i.title))” isn’t kept here any more") } else {
            chosen.append(i)
            save()
            model?.toast("“\(Say.brief(i.title))” is coming onto this device")
            Task { await refresh() }
        }
    }
    /// Looks what is new on the server and fetches it.
    func refresh() async {
        guard let server, !chosen.isEmpty else { return }
        if let running { return await running.value }
        let t = Task {
            var missing: [Item] = [], there: [String: Item] = [:], whole = true
            for c in chosen {
                do { for f in try await all(server, c) { there[f.id] = f; if find(f) == nil { missing.append(f) } } } catch { let t = Trouble.of(error); if t.code != "gone" { whole = false }; if t.code == "offline" || t.code == "cancelled" { return } }
            }
            for f in missing {
                if Task.isCancelled { return }
                guard let to = file(f) else { return }
                busy.insert(f.id)
                do {
                    try await server.fetch(server.request("GET", "/api/raw", f.place.query), to: to) { n, _ in Task { @MainActor in self.part[f.id] = Double(n) / Double(max(1, f.size)) } }
                    if Task.isCancelled { return }
                    here[f.id] = f
                    save()
                } catch { let t = Trouble.of(error); if t.code == "offline" { busy.remove(f.id); break } }
                busy.remove(f.id)
                part[f.id] = nil
            }
            if whole { sweep(there) }
            save()
        }
        running = t
        await t.value
        if running == t { running = nil }
    }
    private func all(_ s: Server, _ i: Item) async throws -> [Item] {
        if !i.folder { // its time may be another by now
            let items = try await (s.get("/api/files", i.place.up.query) as Items<Item>).items
            guard let now = items.first(where: { $0.id == i.id }) else { throw Trouble(code: "gone") }
            return [now]
        }
        var out: [Item] = []
        for f in try await (s.get("/api/files", i.place.query) as Items<Item>).items { if f.folder { out += try await all(s, f) } else { out.append(f) } }
        return out
    }
    /// Takes away what nobody has chosen any more. there: what the server has.
    private func sweep(_ there: [String: Item]? = nil) {
        for (id, i) in here where !chosen.contains(where: { $0.id == id || ($0.folder && id.hasPrefix($0.id + "/")) }) || (there != nil && there![id] == nil) {
            if let f = file(i) { try? FileManager.default.removeItem(at: f.deletingLastPathComponent()) }
            here[id] = nil
        }
    }

    /// The file on this device: kept, seen lately, or fetched now.
    func local(_ i: Item, at: (@Sendable (Int64, Int64) -> Void)? = nil) async throws -> URL {
        if let f = find(i) { return f }
        guard let server else { throw Trouble(code: "signin") }
        let to = URL.cachesDirectory.appending(path: "seen/" + SHA256.hash(data: Data("\(server.account.id) \(i.id) \(i.time) \(i.size)".utf8)).prefix(16).map { String(format: "%02x", $0) }.joined(), directoryHint: .isDirectory).appending(path: (i.name as NSString).lastPathComponent)
        if FileManager.default.fileExists(atPath: to.path(percentEncoded: false)) { return to }
        do { try await server.fetch(server.request("GET", "/api/raw", i.place.query), to: to, at: at) } catch { // an older one is better than none on the train
            if Trouble.of(error).code == "offline", let h = here[i.id], let f = file(h), FileManager.default.fileExists(atPath: f.path(percentEncoded: false)) { return f }
            throw error
        }
        return to
    }
}

struct KeptView: View {
    @Environment(AppModel.self) private var model
    @Environment(Kept.self) private var kept
    /// Inside a folder that is kept
    var inside: Item?
    var body: some View {
        List {
            if items.isEmpty { EmptyNote(symbol: "arrow.down.circle", title: "Nothing here yet", text: "Choose “Keep on this device” in the menu of a file or folder. Then it is there without a connection, too.").listRowBackground(Color.clear) } else {
                Section {
                    ForEach(items) { i in
                        Group {
                            if i.folder { NavigationLink(value: Route.keptIn(i)) { row(i) } } else { Button { model.viewing = Viewing(item: i, list: items.filter { !$0.folder }) } label: { row(i) }.buttonStyle(.plain).disabled(kept.here[i.id] == nil) }
                        }
                        .listRowBackground(Color.panel).listRowSeparatorTint(Color.line)
                        .swipeActions { if inside == nil { Button("Remove", systemImage: "xmark.circle", role: .destructive) { kept.flip(i) } } }
                    }
                } footer: { if inside == nil { Text("\(Say.size(kept.size)) on this device. Removing something here leaves it in Attic.").font(.jakarta(12.5)) } }
            }
        }
        .canvas().navigationTitle(inside?.name ?? "On this device").navigationBarTitleDisplayMode(.inline).refreshable { await kept.refresh() }
    }
    private func row(_ i: Item) -> some View {
        let missing = kept.busy.contains(i.id)
        return HStack { ItemRow(item: i, place: inside == nil, said: missing ? "\(Int((kept.part[i.id] ?? 0) * 100)) % of \(Say.size(i.size))" : nil); if missing { ProgressView() } }
    }
    private var items: [Item] {
        guard let inside else { return kept.chosen.map { i in i.folder ? i : kept.here[i.id] ?? i } }
        let below = inside.id + "/"
        var out: [String: Item] = [:]
        for (id, i) in kept.here where id.hasPrefix(below) {
            let rest = id.dropFirst(below.count)
            if let cut = rest.firstIndex(of: "/") { let n = String(rest[..<cut]); out[n] = Item(space: i.space, path: inside.path + "/" + n, name: n, folder: true) } else { out[String(rest)] = i }
        }
        return out.values.sorted { $0.folder != $1.folder ? $0.folder : $0.name.localizedStandardCompare($1.name) == .orderedAscending }
    }
}
