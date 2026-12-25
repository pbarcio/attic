import CommonCrypto
import CryptoKit
import Foundation
import Network

/// The shared folders of a server, as Windows, macOS, Samba and every NAS have them (SMB 2 and 3), straight from the phone.
/// At the top are the names of the folders it shares. Version 1, the unsafe one, isn't spoken here.
///
/// Whoever signs in with a name has everything signed, both ways, and with version 3.1.1 encrypted: nobody in the network can
/// read or change it. A server that takes a name it doesn't know for a guest is refused, so a wrong password shows.
final class SMB: FarSide, @unchecked Sendable {
    struct Answer: Sendable { let status: UInt32, tree: UInt32, session: UInt64, all: Bytes; func part(_ at: Int, _ n: Int) throws -> Data { try all.part(at, n) } }
    private typealias Done = (Result<Answer, Error>) -> Void

    private let host: String, line: NWConnection, q = DispatchQueue(label: "smb", qos: .userInitiated)
    // all of these are only touched on q
    private var waiting: [UInt64: Done] = [:], later: [() -> Void] = [], number: UInt64 = 0, credits = 1, over: Far.Wrong?
    private var session: UInt64 = 0, trees: [String: UInt32] = [:]
    private var signature: ((Data) -> Data)?, seal: SymmetricKey?, unseal: SymmetricKey?, sealed: UInt64 = 0
    private var hashing = true, past = Data(count: 64) // of everything said before the login, for the keys of 3.1.1
    // these are set before anybody else asks
    private var dialect: UInt16 = 0, canSeal = false, large = false, most = 65536

    private init(_ host: String, _ port: Int) {
        self.host = host
        let tcp = NWProtocolTCP.Options()
        tcp.noDelay = true
        line = NWConnection(host: .init(host), port: .init(rawValue: UInt16(port)) ?? 445, using: .init(tls: nil, tcp: tcp))
    }
    deinit { line.cancel() }
    var isOpen: Bool { line.state == .ready }
    func close() { q.async { self.end(.closed) } }

    /// user "": as a guest. `speak` is for the tests: which versions are offered.
    static func open(host: String, port: Int, user: String, password: String, speak: [UInt16] = [0x0202, 0x0210, 0x0300, 0x0302, 0x0311]) async throws -> SMB {
        let s = SMB(host, port)
        do {
            try await s.connect()
            try await s.hello(speak, named: !user.isEmpty)
            try await s.login(user, password)
            return s
        } catch { s.close(); throw error }
    }

    // MARK: the line

    private final class Once: @unchecked Sendable { var yes = false; func first() -> Bool { defer { yes = true }; return !yes } }
    private func connect() async throws {
        try await withCheckedThrowingContinuation { (c: CheckedContinuation<Void, Error>) in
            let once = Once()
            line.stateUpdateHandler = { [weak self] s in
                switch s {
                case .ready: if once.first() { c.resume(); self?.listen() }
                case .waiting(.posix(.ECONNREFUSED)), .failed, .cancelled: // any other .waiting may still be somebody reading "Attic would like to find devices"
                    if once.first() { c.resume(throwing: Far.Wrong.noServer) }
                    self?.end(.closed)
                default: break
                }
            }
            line.start(queue: q)
            q.asyncAfter(deadline: .now() + 15) { if once.first() { c.resume(throwing: Far.Wrong.noServer) } }
        }
    }
    private func end(_ w: Far.Wrong) {
        guard over == nil else { return }
        over = w
        line.cancel()
        let (a, b) = (waiting.values, later)
        (waiting, later) = ([:], [])
        for f in a { f(.failure(w)) }
        for f in b { f() }
    }
    private func ask(_ command: UInt16, _ body: Data, tree: UInt32 = 0, charge: Int = 1) async throws -> Answer {
        try await withCheckedThrowingContinuation { c in q.async { self.send(command, body, tree, charge) { c.resume(with: $0) } } }
    }
    private func send(_ command: UInt16, _ body: Data, _ tree: UInt32, _ charge: Int, _ done: @escaping Done) {
        if let over { return done(.failure(over)) }
        guard credits >= charge else { return later.append { self.send(command, body, tree, charge, done) } } // the server says how much one may ask at once
        let id = number
        number += UInt64(charge)
        credits -= charge
        var m = Data([0xFE, 0x53, 0x4D, 0x42])
        m.add(UInt16(64)); m.add(UInt16(dialect > 0x0202 ? charge : 0)); m.add(UInt32(0)); m.add(command); m.add(UInt16(max(charge, 128 - min(credits, 127))))
        m.add(UInt32(signature != nil && seal == nil ? 8 : 0)); m.add(UInt32(0)); m.add(id); m.add(UInt32(0)); m.add(tree); m.add(session)
        m.append(Data(count: 16))
        m.append(body)
        if hashing { past = Data(SHA512.hash(data: past + m)) }
        if let seal {
            sealed += 1
            var h = Data()
            h.add(sealed); h.append(Data(count: 8)); h.add(UInt32(m.count)); h.add(UInt16(0)); h.add(UInt16(1)); h.add(session)
            guard let box = try? AES.GCM.seal(m, using: seal, nonce: .init(data: h.prefix(12)), authenticating: h) else { return end(.closed) }
            m = Data([0xFD, 0x53, 0x4D, 0x42]) + box.tag + h + box.ciphertext
        } else if let signature { m.replaceSubrange(48..<64, with: signature(m)) }
        waiting[id] = done
        q.asyncAfter(deadline: .now() + 45) { [weak self] in if self?.waiting[id] != nil { self?.end(.closed) } } // long enough for a disk that was asleep
        line.send(content: Data([0, UInt8(m.count >> 16), UInt8(m.count >> 8 & 255), UInt8(m.count & 255)]) + m, completion: .contentProcessed { [weak self] e in if e != nil { self?.end(.closed) } })
    }
    private func listen() {
        line.receive(minimumIncompleteLength: 4, maximumLength: 4) { [weak self] d, _, _, _ in
            guard let self, self.over == nil else { return }
            let l = [UInt8](d ?? Data()), n = l.count == 4 && l[0] == 0 ? Int(l[1]) << 16 | Int(l[2]) << 8 | Int(l[3]) : 0
            guard n >= 64, n <= 10 << 20 else { return self.end(self.dialect == 0 ? .noSMB : .closed) }
            self.line.receive(minimumIncompleteLength: n, maximumLength: n) { [weak self] d, _, _, _ in
                guard let self, self.over == nil else { return }
                guard let d, d.count == n else { return self.end(.closed) }
                do { try self.heard(Data(d)); self.listen() } catch { self.end(self.dialect == 0 ? .noSMB : .closed) }
            }
        }
    }
    private func heard(_ d: Data) throws {
        var m = Bytes(d), open = false
        if d.starts(with: [0xFD, 0x53, 0x4D, 0x42]) {
            guard let unseal, try m.int(44) as UInt64 == session else { throw Far.Wrong.closed }
            let box = try AES.GCM.SealedBox(nonce: .init(data: m.part(20, 12)), ciphertext: m.part(52, d.count - 52), tag: m.part(4, 16))
            m = Bytes(try AES.GCM.open(box, using: unseal, authenticating: m.part(20, 32)))
            open = true
        }
        while true { // several answers can come as one
            guard try m.part(0, 4) == Data([0xFE, 0x53, 0x4D, 0x42]) else { throw Far.Wrong.noSMB }
            let next = Int(try m.int(20) as UInt32)
            try one(open, next == 0 ? m : Bytes(try m.part(0, next)))
            if next == 0 { break }
            m = Bytes(try m.part(next, m.count - next))
        }
        while credits > 0, !later.isEmpty, over == nil {
            let n = later.count
            later.removeFirst()()
            if later.count >= n { break } // it still has to wait
        }

        func one(_ open: Bool, _ m: Bytes) throws {
            let status: UInt32 = try m.int(8), command: UInt16 = try m.int(12), id: UInt64 = try m.int(24)
            credits += Int(try m.int(14) as UInt16)
            if id == .max || status == 0x103 { return } // news nobody has asked for, or "I am at it"
            guard waiting[id] != nil else { return }
            if signature != nil || seal != nil, !open { // nobody may put in a word
                guard seal == nil, let signature, (try m.int(16) as UInt32) & 8 != 0, try m.part(48, 16) == signature(m.d) else { throw Far.Wrong.closed }
            }
            if hashing, !(command == 1 && status == 0) { past = Data(SHA512.hash(data: past + m.d)) }
            waiting.removeValue(forKey: id)?(.success(Answer(status: status, tree: try m.int(36), session: try m.int(40), all: m)))
        }
    }

    // MARK: signing in

    private func hello(_ speak: [UInt16], named: Bool) async throws {
        var b = Data()
        b.add(UInt16(36)); b.add(UInt16(speak.count)); b.add(UInt16(named ? 2 : 1)); b.add(UInt16(0)); b.add(UInt32(0x44)); b.append(.random(16))
        let newest = speak.contains(0x0311), at = (64 + 36 + speak.count * 2 + 7) / 8 * 8
        b.add(UInt32(newest ? at : 0)); b.add(UInt16(newest ? 2 : 0)); b.add(UInt16(0))
        for s in speak { b.add(s) }
        if newest {
            b.append(Data(count: at - 64 - b.count))
            b.add(UInt16(1)); b.add(UInt16(38)); b.add(UInt32(0)); b.add(UInt16(1)); b.add(UInt16(32)); b.add(UInt16(1)); b.append(.random(32)); b.append(Data(count: 2)) // SHA-512
            b.add(UInt16(2)); b.add(UInt16(4)); b.add(UInt32(0)); b.add(UInt16(1)); b.add(UInt16(2)) // AES-128-GCM
        }
        let a = try await ask(0, b), m = a.all
        guard a.status == 0 else { throw Far.Wrong.noSMB }
        let d: UInt16 = try m.int(64 + 4), can: UInt32 = try m.int(64 + 24)
        guard speak.contains(d) else { throw Far.Wrong.noSMB }
        var gcm = false
        if d == 0x0311 {
            var p = Int(try m.int(64 + 60) as UInt32)
            for _ in 0..<(try m.int(64 + 6) as UInt16) {
                let kind: UInt16 = try m.int(p), n = Int(try m.int(p + 2) as UInt16)
                if kind == 2, n >= 4 { gcm = try m.int(p + 10) as UInt16 == 2 }
                p = (p + 8 + n + 7) / 8 * 8
            }
        }
        let most = Int(try m.int(64 + 32) as UInt32)
        guard most >= 4096 else { throw Far.Wrong.noSMB }
        q.sync { (dialect, canSeal, large, self.most) = (d, gcm, d > 0x0202 && can & 4 != 0, most) }
    }

    private func login(_ who: String, _ password: String) async throws {
        let named = !who.isEmpty, no = named ? Far.Wrong.badLogin : .noGuest
        let parts = who.split(separator: #"\"#, maxSplits: 1).map(String.init) // DOMAIN\name
        let ntlm = NTLM(user: named ? parts.last ?? "" : "Guest", domain: parts.count == 2 ? parts[0] : "", password: named ? password : "")
        func setup(_ token: Data) async throws -> Answer {
            var b = Data()
            b.add(UInt16(25)); b.append(contentsOf: [0, named ? 2 : 1]); b.add(UInt32(0)); b.add(UInt32(0)); b.add(UInt16(88)); b.add(UInt16(token.count)); b.add(UInt64(0)); b.append(token)
            let a = try await ask(1, b)
            switch a.status {
            case 0, 0xC0000016: return a
            case 0xC0000022, 0xC0000064, 0xC000006A, 0xC000006D...0xC0000072, 0xC000015B, 0xC0000224, 0xC0000234: throw no
            default: throw Self.wrong(a.status)
            }
        }
        let first = try await setup(DER.begin(ntlm.hello))
        guard first.status != 0 else { throw no }
        q.sync { session = first.session }
        let said = try first.part(Int(first.all.int(64 + 4) as UInt16), Int(first.all.int(64 + 6) as UInt16))
        guard let challenge = DER.token(said), let (token, key) = try? ntlm.answer(challenge) else { throw Far.Wrong.noSMB }
        let last = try await setup(DER.go(token, NTLM.seal(key, over: DER.ways)))
        guard last.status == 0 else { throw no }
        let flags: UInt16 = try last.all.int(64 + 2)
        if flags & 3 != 0 { // a guest, or nobody: they have nothing to sign with
            if named { throw no }
            q.sync { hashing = false }
            return
        }
        let new = dialect == 0x0311, past = q.sync { hashing = false; return self.past }
        let sign: (Data) -> Data
        if dialect < 0x0300 { sign = { Data(HMAC<SHA256>.authenticationCode(for: $0.unsigned, using: .init(data: key)).prefix(16)) } } else {
            let k = Crypt.derive(key, new ? "SMBSigningKey" : "SMB2AESCMAC", new ? past : Data("SmbSign\0".utf8))
            sign = { Crypt.cmac(k, $0.unsigned) }
        }
        // the server proves that it knows the password, too
        if try new || (last.all.int(16) as UInt32) & 8 != 0 { guard try last.part(48, 16) == sign(last.all.d) else { throw Far.Wrong.badLogin } }
        q.sync {
            signature = sign
            if new, canSeal { (seal, unseal) = (.init(data: Crypt.derive(key, "SMBC2SCipherKey", past)), .init(data: Crypt.derive(key, "SMBS2CCipherKey", past))) }
        }
        if dialect < 0x0311, dialect >= 0x0300, flags & 4 != 0 { throw Far.Wrong.noSMB } // it wants everything encrypted, in the older way that isn't here
    }
    /// for the tests
    var spoken: (dialect: UInt16, sealed: Bool, signed: Bool) { q.sync { (dialect, seal != nil, signature != nil) } }

    // MARK: what can be asked

    static func wrong(_ status: UInt32) -> Far.Wrong {
        switch status {
        case 0xC0000022, 0xC00000CA: .notAllowed
        case 0xC000000F, 0xC0000033, 0xC0000034, 0xC0000039, 0xC000003A, 0xC000003B, 0xC0000056, 0xC00000BA, 0xC00000BE, 0xC00000CC, 0xC0000103: .gone
        case 0xC0000043, 0xC0000054: .busy
        case 0xC00000C9, 0xC0000128, 0xC0000203, 0xC000035C: .closed
        default: .other(String(format: "0x%08X", status))
        }
    }
    private struct File { let tree: UInt32, id: Data, size: Int64, folder: Bool }

    private func tree(_ share: String) async throws -> UInt32 {
        if let t = q.sync(execute: { trees[share.lowercased()] }) { return t }
        let p = Data(utf16: #"\\\#(host)\\#(share)"#)
        var b = Data()
        b.add(UInt16(9)); b.add(UInt16(0)); b.add(UInt16(72)); b.add(UInt16(p.count)); b.append(p)
        let a = try await ask(3, b)
        guard a.status == 0 else { throw Self.wrong(a.status) }
        q.sync { trees[share.lowercased()] = a.tree }
        return a.tree
    }
    private func file(_ tree: UInt32, _ name: String, access: UInt32, how: UInt32) async throws -> File {
        let n = Data(utf16: name)
        guard n.count < 32768 else { throw Far.Wrong.gone }
        var b = Data()
        b.add(UInt16(57)); b.add(UInt16(0)); b.add(UInt32(2)); b.add(UInt64(0)); b.add(UInt64(0)); b.add(access); b.add(UInt32(0)); b.add(UInt32(7)); b.add(UInt32(1)); b.add(how) // 1: only if it is there
        b.add(UInt16(120)); b.add(UInt16(n.count)); b.add(UInt32(0)); b.add(UInt32(0)); b.append(n.isEmpty ? Data(count: 1) : n)
        let a = try await ask(5, b, tree: tree)
        guard a.status == 0 else { throw Self.wrong(a.status) }
        return File(tree: tree, id: try a.part(64 + 64, 16), size: Int64(clamping: try a.all.int(64 + 48) as UInt64), folder: (try a.all.int(64 + 56) as UInt32) & 0x10 != 0)
    }
    private func close(_ f: File) {
        var b = Data()
        b.add(UInt16(24)); b.add(UInt16(0)); b.add(UInt32(0)); b.append(f.id)
        q.async { [b] in self.send(6, b, f.tree, 1) { _ in } }
    }
    /// nil: that is after the end
    private func read(_ f: File, _ at: Int64, _ n: Int) async throws -> Data? {
        var b = Data()
        b.add(UInt16(49)); b.append(contentsOf: [80, 0]); b.add(UInt32(n)); b.add(UInt64(at)); b.append(f.id); b.append(Data(count: 17))
        let a = try await ask(8, b, tree: f.tree, charge: (n - 1) / 65536 + 1)
        if a.status == 0xC0000011 { return nil }
        guard a.status == 0 || a.status == 0x80000005 else { throw Self.wrong(a.status) }
        let got = Int(try a.all.int(64 + 4) as UInt32)
        guard got <= n else { throw Far.Wrong.other("") }
        return try a.part(Int(a.all.int(64 + 2) as UInt8), got)
    }
    /// "/Media/House/a.txt" is the shared folder and what is in it, as the server writes it.
    private static func split(_ path: String) throws -> (share: String, rest: String) {
        let p = path.split(separator: "/").map(String.init)
        guard let share = p.first else { return ("", "") }
        guard !p.contains(".."), !p.contains("."), !share.contains(#"\"#), share.uppercased() != "IPC$" else { throw Far.Wrong.gone }
        return (share, p.dropFirst().map(their).joined(separator: #"\"#))
    }
    // Macs write names Windows doesn't have, such as "a:b", with other signs instead
    private static let odd = Set(#""*:<>?|\"#.unicodeScalars)
    private static func their(_ s: String) -> String { String(String.UnicodeScalarView(s.unicodeScalars.map { odd.contains($0) ? Unicode.Scalar($0.value + 0xF000)! : $0 })) }
    private static func ours(_ s: String) -> String { String(String.UnicodeScalarView(s.unicodeScalars.map { $0.value > 0xF000 && $0.value < 0xF080 && odd.contains(Unicode.Scalar($0.value - 0xF000)!) ? Unicode.Scalar($0.value - 0xF000)! : $0 })) }

    func home() async throws -> String { "/" }

    func list(_ path: String) async throws -> [Far.Entry] {
        let (share, rest) = try Self.split(path)
        if share.isEmpty { return Far.sorted(try await shares()) }
        let f = try await file(try await tree(share), rest, access: 0x100081, how: 1)
        defer { close(f) }
        var out: [Far.Entry] = []
        while true {
            var b = Data()
            b.add(UInt16(33)); b.append(contentsOf: [1, 0]); b.add(UInt32(0)); b.append(f.id); b.add(UInt16(96)); b.add(UInt16(2)); b.add(UInt32(65536)); b.append(Data(utf16: "*"))
            let a = try await ask(14, b, tree: f.tree)
            if a.status == 0x80000006 { break }
            guard a.status == 0 else { throw Self.wrong(a.status) }
            let l = Bytes(try a.part(Int(a.all.int(64 + 2) as UInt16), Int(a.all.int(64 + 4) as UInt32)))
            var at = 0
            while true {
                let next = Int(try l.int(at) as UInt32), flags: UInt32 = try l.int(at + 56), name = Self.ours(try l.part(at + 64, Int(l.int(at + 60) as UInt32)).utf16)
                if name != ".", name != "..", !name.isEmpty, !name.contains("/") {
                    let folder = flags & 0x10 != 0, time = Int64(clamping: try l.int(at + 24) as UInt64) / 10_000_000 - 11_644_473_600
                    out.append(.init(name: name, folder: folder, size: folder ? 0 : Int64(clamping: try l.int(at + 40) as UInt64), time: max(0, time)))
                }
                if next == 0 { break }
                at += next
            }
            if out.count > 200_000 { break }
        }
        return Far.sorted(out)
    }

    /// Fetches a file. Several parts are asked for at once, or a long way to the server would make it slow.
    func fetch(_ path: String, to: URL, at report: @escaping @Sendable (Int64) -> Void) async throws {
        let (share, rest) = try Self.split(path)
        guard !rest.isEmpty else { throw Far.Wrong.gone }
        let f = try await file(try await tree(share), rest, access: 0x100081, how: 0x40)
        defer { close(f) }
        try FileManager.default.createDirectory(at: to.deletingLastPathComponent(), withIntermediateDirectories: true)
        FileManager.default.createFile(atPath: to.path(percentEncoded: false), contents: nil)
        let out = try FileHandle(forWritingTo: to)
        defer { try? out.close() }
        let piece = large ? min(most, 1 << 20, max(1, q.sync { credits } / 2) * 65536) : min(most, 65536)
        var next: Int64 = 0, under: [(at: Int64, answer: Task<Data?, Error>)] = [], told = Date.distantPast
        defer { for u in under { u.answer.cancel() } }
        while next < f.size || !under.isEmpty {
            try Task.checkCancellation()
            while next < f.size, under.count < 4 { let (at, n) = (next, Int(min(Int64(piece), f.size - next))); under.append((at, Task { try await self.read(f, at, n) })); next += Int64(n) }
            var (at, answer) = under.removeFirst()
            let last = min(at + Int64(piece), f.size)
            while at < last { // a server may send less than it was asked for
                guard let d = try await answer.value, !d.isEmpty else { throw Far.Wrong.other("the file was changed while it came") }
                at += Int64(d.count)
                try out.write(contentsOf: d)
                if at < last { let (a, n) = (at, Int(last - at)); answer = Task { try await self.read(f, a, n) } }
            }
            if -told.timeIntervalSinceNow > 0.1 { told = .now; report(at) }
        }
    }

    /// The names of what is shared. They come over a pipe, in a much older language (DCE/RPC, "srvsvc").
    private func shares() async throws -> [Far.Entry] {
        let f: File
        do { f = try await file(try await tree("IPC$"), "srvsvc", access: 0x12019F, how: 0) } catch Far.Wrong.gone { throw Far.Wrong.notAllowed }
        defer { close(f) }
        func call(_ kind: UInt8, _ body: Data) async throws -> Data {
            var r = Data([5, 0, kind, 3, 0x10, 0, 0, 0])
            r.add(UInt16(16 + body.count)); r.add(UInt16(0)); r.add(UInt32(1)); r.append(body)
            var b = Data()
            b.add(UInt16(57)); b.add(UInt16(0)); b.add(UInt32(0x11C017)); b.append(f.id); b.add(UInt32(120)); b.add(UInt32(r.count)); b.add(UInt32(0)); b.add(UInt32(0)); b.add(UInt32(0)); b.add(UInt32(65536)); b.add(UInt32(1)); b.add(UInt32(0)); b.append(r)
            let a = try await ask(11, b, tree: f.tree)
            guard a.status == 0 || a.status == 0x80000005 else { throw Self.wrong(a.status) }
            var got = Bytes(try a.part(Int(a.all.int(64 + 32) as UInt32), Int(a.all.int(64 + 36) as UInt32))), out = Data()
            while true { // it can come in pieces
                while true { // and those in pieces, too
                    if got.count >= 16, got.count >= Int(try got.int(8) as UInt16) { break }
                    guard let more = try await read(f, 0, 65536), !more.isEmpty else { throw Far.Wrong.other("") }
                    got = Bytes(got.d + more)
                }
                let n = Int(try got.int(8) as UInt16), flags: UInt8 = try got.int(3), answers: UInt8 = try got.int(2)
                guard answers == (kind == 11 ? 12 : 2) else { throw Far.Wrong.notAllowed }
                if kind == 0 { out.append(try got.part(24, n - 24)) }
                got = Bytes(try got.part(n, got.count - n))
                if flags & 2 != 0 || out.count > 8 << 20 { return out }
            }
        }
        var bind = Data()
        bind.add(UInt16(4280)); bind.add(UInt16(4280)); bind.add(UInt32(0)); bind.append(contentsOf: [1, 0, 0, 0, 0, 0, 1, 0])
        bind.append(contentsOf: [0xC8, 0x4F, 0x32, 0x4B, 0x70, 0x16, 0xD3, 0x01, 0x12, 0x78, 0x5A, 0x47, 0xBF, 0x6E, 0xE1, 0x88, 3, 0, 0, 0])
        bind.append(contentsOf: [0x04, 0x5D, 0x88, 0x8A, 0xEB, 0x1C, 0xC9, 0x11, 0x9F, 0xE8, 0x08, 0x00, 0x2B, 0x10, 0x48, 0x60, 2, 0, 0, 0])
        _ = try await call(11, bind)
        let name = Data(utf16: #"\\\#(host)"# + "\0")
        var s = Data()
        s.add(UInt32(0x20000)); s.add(UInt32(name.count / 2)); s.add(UInt32(0)); s.add(UInt32(name.count / 2)); s.append(name); s.append(Data(count: (4 - name.count % 4) % 4))
        s.add(UInt32(1)); s.add(UInt32(1)); s.add(UInt32(0x20004)); s.add(UInt32(0)); s.add(UInt32(0)); s.add(UInt32.max); s.add(UInt32(0))
        var list = Data()
        list.add(UInt32(s.count)); list.add(UInt16(0)); list.add(UInt16(15)); list.append(s)
        let a = Bytes(try await call(0, list)), n = Int(try a.int(12) as UInt32)
        guard n > 0, try a.int(16) as UInt32 != 0 else { return [] }
        guard n < 10_000 else { throw Far.Wrong.other("") }
        var at = 24 + n * 12, out: [Far.Entry] = []
        func word() throws -> String {
            let n = Int(try a.int(at + 8) as UInt32) * 2, s = try a.part(at + 12, n).utf16
            at = (at + 12 + n + 3) / 4 * 4
            return s.hasSuffix("\0") ? String(s.dropLast()) : s
        }
        for i in 0..<n {
            let p = 24 + i * 12, kind: UInt32 = try a.int(p + 4)
            let name = try a.int(p) as UInt32 == 0 ? "" : try word()
            if try a.int(p + 8) as UInt32 != 0 { _ = try word() }
            if kind == 0, !name.isEmpty, !name.hasSuffix("$"), !name.contains("/") { out.append(.init(name: name, folder: true, size: 0, time: 0)) } // the others are printers, or for the server itself
        }
        return out
    }
}

/// Bytes from the server. Nothing is read behind their end, whatever a length in them says.
struct Bytes: Sendable {
    let d: Data
    init(_ d: Data) { self.d = d.startIndex == 0 ? d : Data(d) }
    var count: Int { d.count }
    func part(_ at: Int, _ n: Int) throws -> Data {
        guard at >= 0, n >= 0, at <= d.count, n <= d.count - at else { throw Far.Wrong.other("") }
        return d.subdata(in: at..<at + n)
    }
    func int<T: FixedWidthInteger>(_ at: Int) throws -> T { try part(at, MemoryLayout<T>.size).reversed().reduce(0) { $0 << 8 | T(truncatingIfNeeded: $1) } }
}
extension Data {
    mutating func add<T: FixedWidthInteger>(_ v: T) { Swift.withUnsafeBytes(of: v.littleEndian) { append(contentsOf: $0) } }
    init(utf16 s: String) { self.init(); for c in s.utf16 { self.add(c) } }
    static func random(_ n: Int) -> Data { Data((0..<n).map { _ in UInt8.random(in: 0...255) }) } // from the system's generator, which is made for keys
    var utf16: String { String(decoding: stride(from: startIndex, to: endIndex - 1, by: 2).map { UInt16(self[$0]) | UInt16(self[$0 + 1]) << 8 }, as: UTF16.self) }
    /// a message as it is signed: with nothing where the signature goes
    fileprivate var unsigned: Data { var m = self; m.replaceSubrange(48..<64, with: Data(count: 16)); return m }
}

/// What Apple's CryptoKit doesn't have, because nothing new should be built on it
enum Crypt {
    static func md5(_ key: Data, _ d: Data) -> Data { Data(HMAC<Insecure.MD5>.authenticationCode(for: d, using: .init(data: key))) }
    static func cipher(_ algorithm: Int, _ options: Int, _ key: Data, _ d: Data) -> Data {
        var out = Data(count: d.count + 16), n = 0
        let size = out.count
        let s = out.withUnsafeMutableBytes { o in d.withUnsafeBytes { i in key.withUnsafeBytes { k in CCCrypt(CCOperation(kCCEncrypt), CCAlgorithm(algorithm), CCOptions(options), k.baseAddress, key.count, nil, i.baseAddress, d.count, o.baseAddress, size, &n) } } }
        return s == kCCSuccess ? out.prefix(n) : Data()
    }
    static func rc4(_ key: Data, _ d: Data) -> Data { cipher(kCCAlgorithmRC4, 0, key, d) }
    /// AES-CMAC (RFC 4493)
    static func cmac(_ key: Data, _ m: Data) -> Data {
        func twice(_ b: [UInt8]) -> [UInt8] { (0..<16).map { (b[$0] << 1) ^ ($0 < 15 ? b[$0 + 1] >> 7 : (b[0] >> 7) * 0x87) } }
        let one = twice([UInt8](cipher(kCCAlgorithmAES, kCCOptionECBMode, key, Data(count: 16)))), whole = !m.isEmpty && m.count % 16 == 0, k = whole ? one : twice(one)
        var p = m
        if !whole { p.append(0x80); p.append(Data(count: (16 - p.count % 16) % 16)) }
        for i in 0..<16 { p[p.endIndex - 16 + i] ^= k[i] }
        return Data(cipher(kCCAlgorithmAES, 0, key, p).suffix(16))
    }
    /// The keys for signing and encrypting come out of the one of the login (SP 800-108).
    static func derive(_ key: Data, _ label: String, _ context: Data) -> Data {
        Data(HMAC<SHA256>.authenticationCode(for: Data([0, 0, 0, 1]) + Data(label.utf8) + Data([0, 0]) + context + Data([0, 0, 0, 128]), using: .init(data: key)).prefix(16))
    }
    static func md4(_ d: Data) -> Data {
        var m = [UInt8](d) + [0x80 as UInt8]
        m += [UInt8](repeating: 0, count: (120 - m.count % 64) % 64)
        for i in 0..<8 { m.append(UInt8(truncatingIfNeeded: (UInt64(d.count) * 8) >> (UInt64(i) * 8))) }
        var s: [UInt32] = [0x67452301, 0xEFCDAB89, 0x98BADCFE, 0x10325476]
        let order = [Array(0..<16), [0, 4, 8, 12, 1, 5, 9, 13, 2, 6, 10, 14, 3, 7, 11, 15], [0, 8, 4, 12, 2, 10, 6, 14, 1, 9, 5, 13, 3, 11, 7, 15]], turn: [[UInt32]] = [[3, 7, 11, 19], [3, 5, 9, 13], [3, 9, 11, 15]]
        for at in stride(from: 0, to: m.count, by: 64) {
            let x = (0..<16).map { i in (0..<4).reduce(UInt32(0)) { $0 | UInt32(m[at + i * 4 + $1]) << (UInt32($1) * 8) } }
            var (a, b, c, d) = (s[0], s[1], s[2], s[3])
            for r in 0..<3 {
                for i in 0..<16 {
                    let f = r == 0 ? b & c | ~b & d : r == 1 ? b & c | b & d | c & d : b ^ c ^ d
                    let t = a &+ f &+ x[order[r][i]] &+ [0, 0x5A827999, 0x6ED9EBA1][r], n = turn[r][i % 4]
                    (a, b, c, d) = (d, t << n | t >> (32 - n), b, c)
                }
            }
            s = [s[0] &+ a, s[1] &+ b, s[2] &+ c, s[3] &+ d]
        }
        var out = Data()
        for v in s { out.add(v) }
        return out
    }
}

/// How one signs in with a name and a password without sending it (NTLM version 2, MS-NLMP).
struct NTLM {
    let user: String, domain: String, password: String
    private static let mark = Data("NTLMSSP\0".utf8), flags: UInt32 = 0xE2888235 & ~0x20
    var hello: Data { var m = Self.mark; m.add(UInt32(1)); m.add(Self.flags); m.append(Data(count: 16)); m.append(Self.version); return m }
    private static let version = Data([10, 0, 0, 0, 0, 0, 0, 15])

    /// What is made from the password: the server has the same.
    var key: Data {
        let upper = user.unicodeScalars.map { $0.properties.uppercaseMapping.unicodeScalars.count == 1 ? $0.properties.uppercaseMapping : String($0) }.joined()
        return Crypt.md5(Crypt.md4(Data(utf16: password.precomposedStringWithCanonicalMapping)), Data(utf16: upper + domain))
    }
    /// The answer to what the server wants to know, and the key both have from then on. `mine` and `fresh` are only given by the tests.
    func answer(_ challenge: Data, mine: Data = .random(8), fresh: Data = .random(16)) throws -> (Data, Data) {
        let c = Bytes(challenge)
        guard try c.part(0, 8) == Self.mark, try c.int(8) as UInt32 == 2 else { throw Far.Wrong.noSMB }
        let theirs: UInt32 = try c.int(20), about = Bytes(try c.part(Int(c.int(44) as UInt32), Int(c.int(40) as UInt16)))
        var time = Data(), info = Data(), at = 0
        time.add(UInt64((Date.now.timeIntervalSince1970 + 11_644_473_600) * 10_000_000))
        while at + 4 <= about.count {
            let kind: UInt16 = try about.int(at), n = Int(try about.int(at + 2) as UInt16)
            if kind == 0 { break }
            if kind == 7, n == 8 { time = try about.part(at + 4, 8) }
            if kind != 6 { info.append(try about.part(at, 4 + n)) }
            at += 4 + n
        }
        info.add(UInt16(6)); info.add(UInt16(4)); info.add(UInt32(2)); info.add(UInt32(0)) // 2: there is a seal over all three messages (below)
        let rest = Data([1, 1, 0, 0, 0, 0, 0, 0]) + time + mine + Data(count: 4) + info + Data(count: 4), k = key
        let proof = Crypt.md5(k, try c.part(24, 8) + rest), base = Crypt.md5(k, proof), exchange = theirs & 0x4000_0000 != 0
        var m = Self.mark, load = Data()
        m.add(UInt32(3))
        for p in [Data(count: 24), proof + rest, Data(utf16: domain), Data(utf16: user), Data(), exchange ? Crypt.rc4(base, fresh) : Data()] { m.add(UInt16(p.count)); m.add(UInt16(p.count)); m.add(UInt32(88 + load.count)); load.append(p) }
        m.add(Self.flags & (theirs | 0x0200_0000)); m.append(Self.version)
        let shared = exchange ? fresh : base
        return (m + Crypt.md5(shared, hello + challenge + m + Data(count: 16) + load) + load, shared)
    }
}

extension NTLM {
    /// A seal over the ways to sign in that were offered, so that nobody can take one away
    static func seal(_ key: Data, over d: Data) -> Data {
        func made(_ what: String) -> Data { Data(Insecure.MD5.hash(data: key + Data("session key to client-to-server \(what) key magic constant\0".utf8))) }
        return Data([1, 0, 0, 0]) + Crypt.rc4(made("sealing"), Crypt.md5(made("signing"), Data(count: 4) + d).prefix(8)) + Data(count: 4)
    }
}

/// The wrapping around it (SPNEGO), as little of it as is needed
enum DER {
    private static func pack(_ tag: UInt8, _ d: Data) -> Data {
        Data([tag] + (d.count < 128 ? [UInt8(d.count)] : d.count < 256 ? [0x81, UInt8(d.count)] : [0x82, UInt8(d.count >> 8), UInt8(d.count & 255)])) + d
    }
    static func begin(_ token: Data) -> Data {
        pack(0x60, Data([0x06, 0x06, 0x2B, 0x06, 0x01, 0x05, 0x05, 0x02]) + pack(0xA0, pack(0x30, pack(0xA0, ways) + pack(0xA2, pack(0x04, token)))))
    }
    /// The ways to sign in that are offered: only NTLM
    static let ways = pack(0x30, Data([0x06, 0x0A, 0x2B, 0x06, 0x01, 0x04, 0x01, 0x82, 0x37, 0x02, 0x02, 0x0A]))
    static func go(_ token: Data, _ seal: Data) -> Data { pack(0xA1, pack(0x30, pack(0xA2, pack(0x04, token)) + pack(0xA3, pack(0x04, seal)))) }
    static func token(_ d: Data) -> Data? {
        if d.starts(with: Data("NTLMSSP\0".utf8)) { return d }
        return [0xA1, 0x30, 0xA2, 0x04].reduce(d as Data?) { d, tag in d.flatMap { inside($0, tag) } }
    }
    /// What is in the first element with that tag
    private static func inside(_ d: Data, _ tag: UInt8) -> Data? {
        let b = Bytes(d)
        var at = 0
        while let t: UInt8 = try? b.int(at), let l: UInt8 = try? b.int(at + 1) {
            var n = Int(l)
            at += 2
            if l > 127 {
                guard l < 0x84, let more = try? b.part(at, Int(l & 127)) else { return nil }
                n = more.reduce(0) { $0 << 8 | Int($1) }
                at += more.count
            }
            guard let in_ = try? b.part(at, n) else { return nil }
            if t == tag { return in_ }
            at += n
        }
        return nil
    }
}
