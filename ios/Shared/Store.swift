import Foundation
import SQLite3

/// What Files knows of one Attic. The server knows its things by where they lie, Files wants a name for each that stays when it moves:
/// that is kept here, together with how each thing looked the last time, so that it can be said what has changed since.
final class Store: @unchecked Sendable {
    struct Row: Equatable { var id: String, parent: String, space: String, path: String, name: String, folder: Bool, size: Int64, time: Int64; var place: Place { Place(space: space, path: path) } }
    static let roots = [Row(id: "mine", parent: "", space: "mine", path: "", name: "My files", folder: true, size: 0, time: 0), Row(id: "shared", parent: "", space: "shared", path: "", name: "Shared", folder: true, size: 0, time: 0)]

    private var db: OpaquePointer?
    private let lock = NSRecursiveLock()
    /// Goes up with every change made from here: a list that was asked for before it isn't believed any more.
    private(set) var writes = 0
    /// Says which book the numbers in log belong to
    private(set) var mark = ""

    init(_ file: URL) throws {
        guard sqlite3_open_v2(file.path(percentEncoded: false), &db, SQLITE_OPEN_READWRITE | SQLITE_OPEN_CREATE | SQLITE_OPEN_FULLMUTEX | SQLITE_OPEN_FILEPROTECTION_COMPLETEUNTILFIRSTUSERAUTHENTICATION, nil) == SQLITE_OK else { sqlite3_close(db); throw Trouble(code: "trouble") }
        sqlite3_busy_timeout(db, 4000)
        sqlite3_exec(db, """
            PRAGMA journal_mode = WAL; PRAGMA synchronous = NORMAL;
            CREATE TABLE IF NOT EXISTS items(id TEXT PRIMARY KEY, parent TEXT NOT NULL, space TEXT NOT NULL, path TEXT NOT NULL, name TEXT NOT NULL, folder INTEGER NOT NULL, size INTEGER NOT NULL, time INTEGER NOT NULL, UNIQUE(space, path)) WITHOUT ROWID;
            CREATE INDEX IF NOT EXISTS children ON items(parent);
            CREATE TABLE IF NOT EXISTS log(n INTEGER PRIMARY KEY AUTOINCREMENT, id TEXT NOT NULL, parent TEXT NOT NULL);
            CREATE TABLE IF NOT EXISTS looked(id TEXT PRIMARY KEY, at INTEGER NOT NULL) WITHOUT ROWID;
            CREATE TABLE IF NOT EXISTS about(name TEXT PRIMARY KEY, value TEXT NOT NULL) WITHOUT ROWID;
            """, nil, nil, nil)
        try run("INSERT OR IGNORE INTO about VALUES ('mark', ?)", [UUID().uuidString])
        guard let m = try ask("SELECT value, '', '', '', '', 0, 0, 0 FROM about WHERE name = 'mark'", []).first?.id else { throw Trouble(code: "trouble") }
        mark = m
    }
    deinit { sqlite3_close(db) }

    // MARK: SQLite

    private func prepare(_ q: String, _ args: [Any]) throws -> OpaquePointer {
        var s: OpaquePointer?
        guard sqlite3_prepare_v2(db, q, -1, &s, nil) == SQLITE_OK, let s else { throw Trouble(code: "trouble") }
        for (i, a) in args.enumerated() {
            let n = Int32(i + 1)
            if let t = a as? String { sqlite3_bind_text(s, n, t, -1, unsafeBitCast(-1, to: sqlite3_destructor_type.self)) } else { sqlite3_bind_int64(s, n, a as? Int64 ?? Int64(a as? Int ?? 0)) }
        }
        return s
    }
    private func run(_ q: String, _ args: [Any] = []) throws {
        lock.lock()
        defer { lock.unlock() }
        let s = try prepare(q, args)
        defer { sqlite3_finalize(s) }
        guard [SQLITE_DONE, SQLITE_ROW].contains(sqlite3_step(s)) else { throw Trouble(code: "trouble") }
    }
    private func ask(_ q: String, _ args: [Any]) throws -> [Row] {
        lock.lock()
        defer { lock.unlock() }
        let s = try prepare(q, args)
        defer { sqlite3_finalize(s) }
        var out: [Row] = []
        func t(_ n: Int32) -> String { sqlite3_column_text(s, n).map { String(cString: $0) } ?? "" }
        while true {
            switch sqlite3_step(s) {
            case SQLITE_ROW: out.append(Row(id: t(0), parent: t(1), space: t(2), path: t(3), name: t(4), folder: sqlite3_column_int64(s, 5) != 0, size: sqlite3_column_int64(s, 6), time: sqlite3_column_int64(s, 7)))
            case SQLITE_DONE: return out
            default: throw Trouble(code: "trouble")
            }
        }
    }
    private func number(_ q: String, _ args: [Any] = []) throws -> Int64 {
        lock.lock()
        defer { lock.unlock() }
        let s = try prepare(q, args)
        defer { sqlite3_finalize(s) }
        return sqlite3_step(s) == SQLITE_ROW ? sqlite3_column_int64(s, 0) : 0
    }
    /// All of it or nothing.
    private func whole<T>(_ f: () throws -> T) throws -> T {
        lock.lock()
        defer { lock.unlock() }
        try run("BEGIN IMMEDIATE")
        do { let v = try f(); try run("COMMIT"); return v } catch { try? run("ROLLBACK"); throw error }
    }
    private static let columns = "id, parent, space, path, name, folder, size, time"

    // MARK: what is there

    func row(_ id: String) throws -> Row? { try Self.roots.first { $0.id == id } ?? ask("SELECT \(Self.columns) FROM items WHERE id = ?", [id]).first }
    func row(_ p: Place) throws -> Row? { p.path.isEmpty ? Self.roots.first { $0.space == p.space } : try ask("SELECT \(Self.columns) FROM items WHERE space = ? AND path = ?", [p.space, p.path]).first }
    func children(_ id: String) throws -> [Row] { try ask("SELECT \(Self.columns) FROM items WHERE parent = ? ORDER BY name", [id]) }
    func all(after: String, _ n: Int) throws -> [Row] { try ask("SELECT \(Self.columns) FROM items WHERE id > ? ORDER BY id LIMIT ?", [after, n]) }
    /// The folders Files has looked into, the last ones first
    func looked(_ n: Int) throws -> [Row] { try ask("SELECT id, '', '', '', '', 0, 0, 0 FROM looked ORDER BY at DESC LIMIT ?", [n]).compactMap { try row($0.id) } }
    /// Known already, and not asked for in the last seconds
    func due(_ id: String) -> Bool {
        lock.lock()
        defer { lock.unlock() }
        guard (try? number("SELECT count(*) FROM looked WHERE id = ?", [id])) == 1, -(asked[id] ?? .distantPast).timeIntervalSinceNow > 3 else { return false }
        asked[id] = .now
        return true
    }
    private var asked: [String: Date] = [:]
    func looks(_ id: String) throws { try run("INSERT INTO looked VALUES (?, ?) ON CONFLICT(id) DO UPDATE SET at = excluded.at", [id, Int64(Date.now.timeIntervalSince1970)]) }

    // MARK: what has changed

    func last() throws -> Int64 { max(try number("SELECT max(n) FROM log"), try number("SELECT seq FROM sqlite_sequence WHERE name = 'log'")) }
    /// What is different since n; nil if that is too long ago to say. Without a folder: everywhere.
    func since(_ n: Int64, in folder: String?) throws -> (now: [Row], gone: [String], last: Int64)? {
        lock.lock()
        defer { lock.unlock() }
        let end = try last(), first = try number("SELECT min(n) FROM log")
        if n > end || (first > 0 && n < first - 1) || (first == 0 && n < end) { return nil }
        let ids = try folder.map { try ask("SELECT DISTINCT id, '', '', '', '', 0, 0, 0 FROM log WHERE n > ? AND parent = ?", [n, $0]) } ?? ask("SELECT DISTINCT id, '', '', '', '', 0, 0, 0 FROM log WHERE n > ?", [n])
        var now: [Row] = [], gone: [String] = []
        for i in ids { if let r = try row(i.id) { now.append(r) } else { gone.append(i.id) } } // what was moved away is still there, only elsewhere
        return (now, gone, end)
    }
    private func note(_ r: Row) throws { try run("INSERT INTO log(id, parent) VALUES (?, ?)", [r.id, r.parent]) }

    private func put(_ r: Row) throws {
        try run("INSERT OR REPLACE INTO items(\(Self.columns)) VALUES (?, ?, ?, ?, ?, ?, ?, ?)", [r.id, r.parent, r.space, r.path, r.name, r.folder ? 1 : 0, r.size, r.time])
        try note(r)
    }
    private func under(_ r: Row) throws -> [Row] { try ask("SELECT \(Self.columns) FROM items WHERE space = ? AND substr(path, 1, ?) = ?", [r.space, (r.path + "/").unicodeScalars.count, r.path + "/"]) }
    private func drop(_ r: Row) throws {
        for x in try (r.folder ? under(r) : []) + [r] {
            try run("DELETE FROM items WHERE id = ?", [x.id])
            try run("DELETE FROM looked WHERE id = ?", [x.id])
            try note(x)
        }
    }

    /// Takes over what the server says lies in a folder. False: something was changed from here in the meantime, so it has to be asked again.
    func sync(_ folder: Row, _ list: [Item], asked: Int) throws -> Bool {
        try whole {
            guard writes == asked else { return false }
            var old = Dictionary(try children(folder.id).map { ($0.path, $0) }, uniquingKeysWith: { a, _ in a })
            for i in list {
                let was = old.removeValue(forKey: i.path)
                if let was, was.folder == i.folder {
                    if was.size == i.size && was.time == i.time || i.folder && was.name == i.name { continue } // when something in a folder changes, the folder itself doesn't
                    var r = was
                    (r.size, r.time) = (i.size, i.time)
                    try put(r)
                } else {
                    if let was { try drop(was) }
                    try put(Row(id: UUID().uuidString, parent: folder.id, space: folder.space, path: i.path, name: i.name, folder: i.folder, size: i.size, time: i.time))
                }
            }
            for r in old.values { try drop(r) }
            try run("DELETE FROM log WHERE n < (SELECT max(n) FROM log) - 20000")
            return true
        }
    }
    /// Something new was put there from here.
    func added(_ r: Row) throws -> Row {
        try whole {
            writes += 1
            var r = r
            if let was = try row(r.place) { if was.folder == r.folder { r.id = was.id } else { try drop(was) } }
            try put(r)
            return r
        }
    }
    func moved(_ r: Row, to parent: Row, path: String) throws -> Row {
        try whole {
            writes += 1
            var new = r
            (new.parent, new.space, new.path, new.name) = (parent.id, parent.space, path, (path as NSString).lastPathComponent)
            let inside = r.folder ? try under(r) : []
            if r.parent != new.parent { try note(r) } // the folder it was in hears of it, too
            try put(new)
            for var x in inside { (x.space, x.path) = (new.space, new.path + x.path.dropFirst(r.path.count)); try put(x) }
            return new
        }
    }
    func removed(_ r: Row) throws { try whole { writes += 1; try drop(r) } }
}
