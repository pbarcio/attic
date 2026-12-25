#if DEBUG
import Foundation

/// For tests on a Mac: -server http://localhost:8080 -key atticapp_… signs in without a hand on it.
enum Debugging {
    /// -go page/mine/Documents/x.md opens that place, -view mine/Photos/x.jpg that file, -share mine/x.pdf the window for a link
    @MainActor static func go(_ m: AppModel) {
        let d = UserDefaults.standard
        func item(_ s: String) -> Item { let p = s.split(separator: "/", maxSplits: 1).map(String.init); return Item(space: p[0], path: p[1], name: (p[1] as NSString).lastPathComponent, size: Int64(d.integer(forKey: "size"))) }
        if d.bool(forKey: "connect"), let r = Remotes.shared.list.first { m.go(.remote(r.id, ""), in: .servers) }
        if let g = d.string(forKey: "go") { m.leave(g) }
        if let v = d.string(forKey: "view") { m.open(item(v)) }
        if let s = d.string(forKey: "share") { m.sharing = ShareDraft(items: [item(s)]) }
        if let u = d.string(forKey: "copy").map({ URL(filePath: $0) }), let to = try? Scratch.room(u.lastPathComponent), (try? FileManager.default.copyItem(at: u, to: to)) != nil { m.uploads.add([.init(file: to, name: u.lastPathComponent, ours: true)], to: .mine) } // like a photo
        if let u = d.string(forKey: "upload") { m.uploads.add(u.split(separator: ",").map { .init(file: URL(filePath: String($0)), name: ($0 as NSString).lastPathComponent, ours: false) }, to: .mine) }
    }
    static func start() {
        let d = UserDefaults.standard
        if d.bool(forKey: "signout") { for a in Accounts.all { Accounts.remove(a) }; d.removeObject(forKey: "uploads") }
        if d.bool(forKey: "noremotes") { MainActor.assumeIsolated { for old in Remotes.shared.list { Remotes.shared.remove(old) } } }
        if let r = d.string(forKey: "remote")?.split(separator: "@"), r.count == 2 { // sam@localhost:2222; the line for the server is in /tmp/attic-line.txt then
            let h = r[1].split(separator: ":"), new = Remote(name: "Test server", host: String(h[0]), port: Int(h.last!) ?? 22, user: String(r[0]))
            MainActor.assumeIsolated { for old in Remotes.shared.list { Remotes.shared.remove(old) }; do { try RemoteKey.make(new.id); Remotes.shared.set(new); try RemoteKey.line(new.id).write(toFile: "/tmp/attic-line.txt", atomically: true, encoding: .utf8) } catch { print("debugging: \(error)") } }
        }
        guard let s = d.string(forKey: "server").flatMap(URL.init), let key = d.string(forKey: "key") else { return }
        for a in Accounts.all where a.id == "debug" || !d.bool(forKey: "both") { Accounts.remove(a) }
        do { try Accounts.add(Account(id: "debug", address: s, person: "Sam Example"), key: key) } catch { print("debugging: \(error)") }
    }
}
#endif
