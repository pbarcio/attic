import CryptoKit
import Foundation

extension Server {
    struct Announce: Encodable { var space: String, path: String, name: String, size: Int64, time: Int64, how: String; var folder: String? }
    struct Begun: Decodable { var id: String; var at: Int64; var piece: Int64 }
    struct At: Decodable { var at: Int64 }

    /// Puts a file into a folder of Attic, in pieces. If the connection breaks it goes on where it was; how: "ask", "replace" or "both".
    /// It answers with the path the file has there.
    func upload(_ file: URL, as name: String, to: Place, how: String = "ask", folder: String? = nil, at report: @escaping @Sendable (Int64) -> Void) async throws -> String {
        let open = file.startAccessingSecurityScopedResource()
        defer { if open { file.stopAccessingSecurityScopedResource() } }
        let facts = try FileManager.default.attributesOfItem(atPath: file.path(percentEncoded: false))
        let size = (facts[.size] as? Int64) ?? 0, time = Int64((facts[.modificationDate] as? Date ?? .now).timeIntervalSince1970)
        let u: Begun = try await patient { try await send("POST", "/api/uploads", Announce(space: to.space, path: to.path, name: name, size: size, time: time, how: how, folder: folder)) }
        let h = try FileHandle(forReadingFrom: file)
        defer { try? h.close() }
        var at = u.at
        while at < size {
            try Task.checkCancellation()
            try h.seek(toOffset: UInt64(at))
            guard let piece = try h.read(upToCount: Int(min(u.piece, 8 << 20))), !piece.isEmpty else { throw Trouble(code: "broken") }
            let from = at
            at = try await patient {
                var r = request("PUT", "/api/uploads/\(u.id)", [("at", "\(from)")])
                r.setValue(SHA256.hash(data: piece).map { String(format: "%02x", $0) }.joined(), forHTTPHeaderField: "X-Piece-Sha256")
                r.timeoutInterval = 120
                do {
                    let (data, answer) = try await Self.session.upload(for: r, from: piece, delegate: Watcher { n, _ in report(from + n) })
                    try Self.check(data, answer)
                    return try JSONDecoder().decode(At.self, from: data).at
                } catch let t as Trouble where t.code == "offset" { // the answer to the last piece got lost: the server knows how far it is
                    return try await (get("/api/uploads/\(u.id)") as At).at
                }
            }
            report(at)
            #if DEBUG
            if UserDefaults.standard.bool(forKey: "slow") { try await Task.sleep(for: .seconds(4)) }
            #endif
        }
        let done: OnePath = try await patient { try await send("POST", "/api/uploads/\(u.id)/done", Nothing()) }
        return done.path
    }

    /// Tries again when the connection breaks: a lift, a tunnel, from Wi-Fi to mobile. Gives up after about three minutes.
    func patient<T>(_ f: () async throws -> T) async throws -> T {
        for wait in [0.5, 1, 2, 4, 8, 15, 30, 60, 60] {
            do { return try await f() } catch {
                guard ["offline", "busy", "broken"].contains(Trouble.of(error).code) else { throw error } // busy: the server is still at it, only the line was cut. broken: it got damaged on the way
                try await Task.sleep(for: .seconds(wait))
            }
        }
        return try await f()
    }
}

enum Scratch {
    /// A folder of its own for each file, so that names can't get in each other's way.
    static func room(_ name: String) throws -> URL {
        let d = URL.temporaryDirectory.appending(path: "up-\(UUID().uuidString)", directoryHint: .isDirectory)
        try FileManager.default.createDirectory(at: d, withIntermediateDirectories: true)
        return d.appending(path: name.replacingOccurrences(of: "/", with: "-"))
    }
    /// Takes such a file away again, with its folder. Anything else is left alone.
    static func clear(_ u: URL) {
        let d = u.deletingLastPathComponent()
        if d.lastPathComponent.hasPrefix("up-") { try? FileManager.default.removeItem(at: d) }
    }
}
