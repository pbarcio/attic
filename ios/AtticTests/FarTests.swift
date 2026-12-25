import CryptoKit
import XCTest
@testable import Attic

/// The servers the phone connects to by itself
final class FarTests: XCTestCase {
    private func hex(_ d: Data) -> String { d.map { String(format: "%02x", $0) }.joined() }
    private func bytes(_ s: String) -> Data { Data(stride(from: 0, to: s.count, by: 2).map { UInt8(s.dropFirst($0).prefix(2), radix: 16)! }) }

    func testCiphers() { // each against what its paper gives as an example
        XCTAssertEqual(hex(Crypt.md4(Data())), "31d6cfe0d16ae931b73c59d7e0c089c0")
        XCTAssertEqual(hex(Crypt.md4(Data("message digest".utf8))), "d9130a8164549fe818874806e1c7014b")
        XCTAssertEqual(hex(Crypt.md4(Data(String(repeating: "1234567890", count: 8).utf8))), "e33b4ddc9c38f2199c3e7b164fcc0536")
        XCTAssertEqual(hex(NTLM(user: "User", domain: "Domain", password: "Password").key), "0c868a403bfd7a93a3001ef22ef02e3f")
        XCTAssertEqual(hex(Crypt.rc4(Data("Key".utf8), Data("Plaintext".utf8))), "bbf316e8d940af0ad3")
        let k = bytes("2b7e151628aed2a6abf7158809cf4f3c"), m = bytes("6bc1bee22e409f96e93d7e117393172aae2d8a571e03ac9c9eb76fac45af8e5130c81c46a35ce411")
        XCTAssertEqual(hex(Crypt.cmac(k, Data())), "bb1d6929e95937287fa37d129b756746")
        XCTAssertEqual(hex(Crypt.cmac(k, m.prefix(16))), "070a16b46b4d4144f79bdd9dd04a287c")
        XCTAssertEqual(hex(Crypt.cmac(k, m)), "dfa66747de9ae63030ca32611497c827")
        let past = bytes("0dd13628cc3ed218ef9df9772d436d0887ab9814bfae63a80aa845f36909db7928622dddad522d9751640a459762c5a9d6bb084cbb3ce6bdadef5d5bce3c6c01")
        XCTAssertEqual(hex(Crypt.derive(bytes("270e1ba896585eeb7af3472d3b4c75a7"), "SMBSigningKey", past)), "73fe7a9a77bef0bde49c650d8ccb5f76")
    }
    func testAddresses() {
        func read(_ s: String) -> Remote? { var r = Remote(name: "", host: "", port: 445, user: "", kind: .smb, login: .password); return r.read(s) ? r : nil }
        XCTAssertEqual(read(" 192.168.1.10 ")?.place, "smb://192.168.1.10 · ")
        let a = read("smb://sam@nas.home/Media/My%20Films"), b = read(#"\\nas\Media\Films"#), c = read("sftp://sam@nas:2222/srv"), d = read("[fe80::1]:4450"), e = read("fe80::1")
        XCTAssertEqual([a?.host, a?.user, a?.dir], ["nas.home", "sam", "/Media/My Films"])
        XCTAssertEqual([b?.host, b?.dir], ["nas", "/Media/Films"])
        XCTAssertEqual([c?.host, c?.user, c?.dir, c?.kind?.rawValue], ["nas", "sam", "/srv", "sftp"])
        XCTAssertEqual(c?.port, 2222)
        XCTAssertEqual(d?.host, "fe80::1"); XCTAssertEqual(d?.port, 4450); XCTAssertEqual(e?.host, "fe80::1")
        for s in ["", "https://nas", "a b", "nas:x", "nas:99999", "nas?x", "smb://"] { XCTAssertNil(read(s), s) }
    }
    func testPasswordStaysWithItsServer() {
        let r = Remote(name: "NAS", host: "nas", port: 445, user: "sam", kind: .smb, login: .password)
        func other(_ f: (inout Remote) -> Void) -> Bool { var x = r; f(&x); return r.same(x) }
        XCTAssertTrue(other { $0.name = "x"; $0.dir = "/Media"; $0.host = "NAS" })
        XCTAssertFalse(other { $0.host = "evil" }); XCTAssertFalse(other { $0.port = 446 }); XCTAssertFalse(other { $0.kind = .sftp }); XCTAssertFalse(other { $0.user = "root" }); XCTAssertFalse(other { $0.login = .guest })
    }
    func testFromBefore() throws { // what an older version of the app has kept
        let r = try JSONDecoder().decode(Remote.self, from: Data(#"{"id":"6B1E3F6E-55F1-4B0B-9C0E-0E7C4F0F2A11","name":"NAS","host":"nas","port":22,"user":"sam","dir":"/srv","mark":"SHA256:x"}"#.utf8))
        XCTAssertEqual(r.over, .sftp); XCTAssertEqual(r.by, .key); XCTAssertEqual(r.place, "sam@nas")
    }
    /// Whatever a server answers, the app doesn't fall over.
    func testNonsense() {
        let ntlm = NTLM(user: "sam", domain: "", password: "x"), mark = Data("NTLMSSP\0".utf8) + Data([2, 0, 0, 0])
        for i in 0..<20_000 {
            let d = Data.random(Int.random(in: 0..<200))
            _ = DER.token(Data([0xA1]) + d)
            _ = DER.token(d)
            _ = try? ntlm.answer(i % 2 == 0 ? d : mark + d)
            _ = try? (Bytes(d).int(Int.random(in: -300..<300)) as UInt64)
            _ = d.utf16
        }
        XCTAssertThrowsError(try Bytes(Data(count: 4)).part(2, .max)); XCTAssertThrowsError(try Bytes(Data(count: 4)).part(.max, 2)); XCTAssertThrowsError(try Bytes(Data(count: 4)).part(-1, 2))
    }

    /// A real server with shared folders: tools/samba, SMB=address:port, SMB_SUM=the SHA-256 of its big.bin.
    func testSharedFolders() async throws {
        let env = ProcessInfo.processInfo.environment
        guard let at = env["SMB"]?.split(separator: ":"), let host = at.first.map(String.init), let port = at.last.flatMap({ Int($0) }) else { throw XCTSkip("no server") }
        let user = "sam smith", word = "correct horse ü"
        for (speak, sealed) in [([0x0202], false), ([0x0210], false), ([0x0300], false), ([0x0302], false), ([0x0202, 0x0210, 0x0300, 0x0302, 0x0311], true)] as [([UInt16], Bool)] {
            let s = try await SMB.open(host: host, port: port, user: user, password: word, speak: speak), spoken = s.spoken
            XCTAssertEqual(spoken.dialect, speak.last); XCTAssertEqual(spoken.sealed, sealed); XCTAssertTrue(spoken.signed)
            let top = try await s.list("/").map(\.name)
            XCTAssertEqual(top, ["Media", "Private"])
            let media = try await s.list("/media")
            XCTAssertEqual(media.map(\.name), ["deep", "Füße & Hände", "big.bin"])
            XCTAssertEqual(media.map(\.folder), [true, true, false]); XCTAssertEqual(media.last?.size, 60_000_000); XCTAssertLessThan(abs(Double(media.last!.time) - Date.now.timeIntervalSince1970), 40 * 86400)
            let hands = try await s.list("/Media/Füße & Hände").map(\.name), mine = try await s.list("/Private").map(\.name)
            XCTAssertEqual(hands, ["ä.txt", "two words.txt"]); XCTAssertEqual(mine, ["note.txt"])
            let small = try Scratch.room("a.txt"), big = try Scratch.room("big.bin"), began = Date.now
            try await s.fetch("/Media/Füße & Hände/ä.txt", to: small) { _ in }
            XCTAssertEqual(try String(contentsOf: small, encoding: .utf8), "one\n")
            try await s.fetch("/Media/big.bin", to: big) { _ in }
            print("SMB \(String(speak.last!, radix: 16)): 60 MB in \(String(format: "%.1f", -began.timeIntervalSinceNow)) s")
            let sum = hex(Data(CryptoKit.SHA256.hash(data: try Data(contentsOf: big, options: .mappedIfSafe))))
            XCTAssertEqual(sum, env["SMB_SUM"])
            try? FileManager.default.removeItem(at: big.deletingLastPathComponent())
            for p in ["/Media/none", "/None", "/Media/big.bin/x", "/IPC$", "/Media/../Private"] { await no(.gone, p) { _ = try await s.list(p) } }
            await no(.gone, "a folder as a file") { try await s.fetch("/Media/deep", to: small) { _ in } }
            let several = try await withThrowingTaskGroup(of: Int.self) { g in for _ in 0..<30 { g.addTask { try await s.list("/Media/deep/er").count } }; return try await g.reduce(0, +) }
            XCTAssertEqual(several, 30)
            s.close()
            await no(.closed, "after the end") { _ = try await s.list("/") }
            await no(.badLogin, "wrong password") { _ = try await SMB.open(host: host, port: port, user: user, password: "wrong", speak: speak) }
            await no(.badLogin, "nobody by that name") { _ = try await SMB.open(host: host, port: port, user: "nobody here", password: "wrong", speak: speak) } // this server takes them for a guest
            let g = try await SMB.open(host: host, port: port, user: "", password: "", speak: speak)
            let seen = try await g.list("/Media/deep").map(\.name)
            XCTAssertEqual(seen, ["er"]); XCTAssertFalse(g.spoken.signed)
            await no(.notAllowed, "a guest in there") { _ = try await g.list("/Private") }
            g.close()
        }
        await no(.noServer, "nobody there") { _ = try await SMB.open(host: host, port: 4, user: user, password: word) }
        if let other = env["NOT_SMB"].flatMap({ Int($0) }) { await no(.noSMB, "something else") { _ = try await SMB.open(host: host, port: other, user: user, password: word) } }
    }
    private func no(_ w: Far.Wrong, _ what: String, _ f: () async throws -> Void) async { do { try await f(); XCTFail("\(what): it went well") } catch { XCTAssertEqual(error as? Far.Wrong, w, what) } }
}
