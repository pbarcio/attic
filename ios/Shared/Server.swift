import Foundation
import LocalAuthentication

/// An Attic somebody is signed in to. The key is not in here: it lies in the keychain, under the id.
struct Account: Codable, Hashable, Identifiable, Sendable {
    var id = UUID().uuidString
    var address: URL
    var person: String
    var host: String { address.host() ?? address.absoluteString }
    /// The same after somebody was signed out and has signed in again
    var who: String { "\(address.absoluteString) \(person)" }
}

/// The accounts, for the app and its two helpers (sharing from other apps, and Apple's Files).
enum Accounts {
    static let group = Bundle.main.object(forInfoDictionaryKey: "AppGroup") as? String ?? ""
    static let defaults = UserDefaults(suiteName: group) ?? .standard
    static var folder: URL { FileManager.default.containerURL(forSecurityApplicationGroupIdentifier: group) ?? .applicationSupportDirectory }

    static var all: [Account] {
        get { (defaults.data(forKey: "accounts")).flatMap { try? JSONDecoder().decode([Account].self, from: $0) } ?? [] }
        set { defaults.set(try? JSONEncoder().encode(newValue), forKey: "accounts") }
    }
    static var current: Account? {
        get { let id = defaults.string(forKey: "account"), all = all; return all.first { $0.id == id } ?? all.first }
        set { defaults.set(newValue?.id, forKey: "account") }
    }
    static func add(_ a: Account, key: String) throws {
        try Keychain.set(key, for: a.id)
        all.append(a)
        current = a
    }
    /// The name of the key that shows who holds the device (Presence.swift)
    static func presence(_ a: Account) -> String { "presence-\(a.id)" }
    static func remove(_ a: Account) {
        Keychain.remove(a.id)
        Keychain.remove(presence(a))
        all.removeAll { $0.id == a.id }
    }
}

enum Keychain {
    struct Refused: LocalizedError { let status: OSStatus; var errorDescription: String? { "The keychain didn’t take it (\(status))." } }
    private static func query(_ name: String) -> [CFString: Any] {
        var q: [CFString: Any] = [kSecClass: kSecClassGenericPassword, kSecAttrService: "attic", kSecAttrAccount: name, kSecUseDataProtectionKeychain: true]
        if let g = Bundle.main.object(forInfoDictionaryKey: "SharedKeychain") as? String, !g.hasPrefix(".") { q[kSecAttrAccessGroup] = g }
        return q
    }
    static func set(_ value: String, for name: String) throws { try set(Data(value.utf8), for: name) }
    static func set(_ value: Data, for name: String) throws {
        remove(name)
        var q = query(name)
        q[kSecValueData] = value
        q[kSecAttrAccessible] = kSecAttrAccessibleAfterFirstUnlockThisDeviceOnly // it stays on this device, and isn't in its backups
        let s = SecItemAdd(q as CFDictionary, nil)
        if s != errSecSuccess { throw Refused(status: s) }
    }
    /// For what only comes out again after Face ID, Touch ID or the code of the device, if it has any of them.
    static func lock(_ value: Data, for name: String) throws {
        remove(name)
        var q = query(name)
        q[kSecValueData] = value
        if LAContext().canEvaluatePolicy(.deviceOwnerAuthentication, error: nil) { q[kSecAttrAccessControl] = SecAccessControlCreateWithFlags(nil, kSecAttrAccessibleWhenUnlockedThisDeviceOnly, .userPresence, nil) } else { q[kSecAttrAccessible] = kSecAttrAccessibleWhenUnlockedThisDeviceOnly }
        let s = SecItemAdd(q as CFDictionary, nil)
        if s != errSecSuccess { throw Refused(status: s) }
    }
    static func data(_ name: String, _ by: LAContext? = nil) -> Data? {
        var q = query(name), out: CFTypeRef?
        if let by { q[kSecUseAuthenticationContext] = by }
        q[kSecReturnData] = true
        return SecItemCopyMatching(q as CFDictionary, &out) == errSecSuccess ? out as? Data : nil
    }
    static func get(_ name: String) -> String? { data(name).flatMap { String(data: $0, encoding: .utf8) } }
    static func remove(_ name: String) { SecItemDelete(query(name) as CFDictionary) }
}

/// Something the server said no to, in the words of the website (Words.json is made from them).
struct Trouble: LocalizedError, Equatable {
    var code: String
    var status = 0
    var name: String?
    static let words: [String: String] = Bundle.main.url(forResource: "Words", withExtension: "json").flatMap { try? Data(contentsOf: $0) }.flatMap { try? JSONDecoder().decode([String: String].self, from: $0) } ?? [:]
    var errorDescription: String? { Self.words[code] ?? "Something went wrong." }
    static func of(_ e: Error) -> Trouble {
        if let t = e as? Trouble { return t }
        if e is CancellationError || (e as? URLError)?.code == .cancelled { return Trouble(code: "cancelled") }
        if e is URLError { return Trouble(code: "offline") }
        return Trouble(code: "trouble")
    }
}

/// The connection to one Attic: every question goes through here.
struct Server: Sendable, Hashable {
    let account: Account
    let key: String

    init(account: Account, key: String) { self.account = account; self.key = key }
    init?(_ a: Account?) {
        guard let a, let k = Keychain.get(a.id) else { return nil }
        self.init(account: a, key: k)
    }

    /// No cookies, nothing kept on the disk: the key goes along with every question, and pictures have a place of their own.
    static let session: URLSession = {
        let c = URLSessionConfiguration.ephemeral
        c.httpShouldSetCookies = false
        c.httpCookieStorage = nil
        c.urlCache = nil
        c.requestCachePolicy = .reloadIgnoringLocalCacheData
        c.timeoutIntervalForRequest = 25
        c.timeoutIntervalForResource = 24 * 3600
        c.httpMaximumConnectionsPerHost = 5
        return URLSession(configuration: c, delegate: SameHost(), delegateQueue: nil)
    }()

    static func url(_ address: URL, _ path: String, _ query: [(String, String)] = []) -> URL {
        var c = URLComponents(url: address, resolvingAgainstBaseURL: false)!
        c.percentEncodedPath = path
        // "+" and ";" mean something in an address: everything but letters and digits is written out
        if !query.isEmpty { c.percentEncodedQuery = query.map { "\($0.0)=\($0.1.addingPercentEncoding(withAllowedCharacters: .alphanumerics.union(CharacterSet(charactersIn: "-._~"))) ?? "")" }.joined(separator: "&") }
        return c.url!
    }
    func request(_ method: String, _ path: String, _ query: [(String, String)] = []) -> URLRequest {
        var r = URLRequest(url: Self.url(account.address, path, query))
        r.httpMethod = method
        r.setValue("Bearer \(key)", forHTTPHeaderField: "Authorization")
        return r
    }
    static func check(_ data: Data, _ answer: URLResponse) throws {
        guard let h = answer as? HTTPURLResponse else { throw Trouble(code: "offline") }
        if (200..<300).contains(h.statusCode) { return }
        struct Said: Decodable { var error: String?; var name: String? }
        guard let s = try? JSONDecoder().decode(Said.self, from: data), let code = s.error else { throw Trouble(code: [502, 503, 504].contains(h.statusCode) ? "offline" : "trouble", status: h.statusCode) } // a proxy without the server behind it
        throw Trouble(code: code, status: h.statusCode, name: s.name)
    }
    func ask<T: Decodable>(_ r: URLRequest) async throws -> T {
        let (data, answer) = try await Self.session.data(for: r)
        try Self.check(data, answer)
        return try JSONDecoder().decode(T.self, from: data)
    }
    func get<T: Decodable>(_ path: String, _ query: [(String, String)] = []) async throws -> T { try await ask(request("GET", path, query)) }
    @discardableResult func send<T: Decodable>(_ method: String, _ path: String, _ body: some Encodable) async throws -> T {
        var r = request(method, path)
        r.setValue("application/json", forHTTPHeaderField: "Content-Type")
        r.httpBody = try JSONEncoder().encode(body)
        return try await ask(r)
    }
    /// For questions whose answer says nothing.
    func tell(_ method: String, _ path: String, _ body: some Encodable = Nothing()) async throws { let _: Nothing = try await send(method, path, body) }

    /// A file, onto this device. at(done, all) hears how far it is.
    func fetch(_ r: URLRequest, to: URL, at: (@Sendable (Int64, Int64) -> Void)? = nil) async throws {
        let watch = at.map(Watcher.init)
        let (tmp, answer) = try await Self.session.download(for: r, delegate: watch)
        defer { try? FileManager.default.removeItem(at: tmp) }
        if let h = answer as? HTTPURLResponse, !(200..<300).contains(h.statusCode) { try Self.check((try? Data(contentsOf: tmp)) ?? Data(), answer) }
        try FileManager.default.createDirectory(at: to.deletingLastPathComponent(), withIntermediateDirectories: true)
        _ = try? FileManager.default.removeItem(at: to)
        try FileManager.default.moveItem(at: tmp, to: to)
    }
}

struct Nothing: Codable { init() {}; init(from: Decoder) throws {} ; func encode(to e: Encoder) throws { _ = e.container(keyedBy: K.self) }; private enum K: CodingKey {} }

/// Sends the key nowhere else: a redirect to another address isn't followed.
private final class SameHost: NSObject, URLSessionTaskDelegate, @unchecked Sendable {
    func urlSession(_: URLSession, task: URLSessionTask, willPerformHTTPRedirection _: HTTPURLResponse, newRequest r: URLRequest) async -> URLRequest? {
        guard let was = task.originalRequest?.url, let now = r.url, was.host() == now.host(), was.scheme == now.scheme, was.port == now.port else { return nil }
        return r
    }
}

final class Watcher: NSObject, URLSessionDownloadDelegate, @unchecked Sendable {
    let at: @Sendable (Int64, Int64) -> Void
    init(_ at: @escaping @Sendable (Int64, Int64) -> Void) { self.at = at }
    func urlSession(_: URLSession, downloadTask _: URLSessionDownloadTask, didFinishDownloadingTo _: URL) {}
    func urlSession(_: URLSession, downloadTask _: URLSessionDownloadTask, didWriteData _: Int64, totalBytesWritten n: Int64, totalBytesExpectedToWrite all: Int64) { at(n, all) }
    func urlSession(_: URLSession, task _: URLSessionTask, didSendBodyData _: Int64, totalBytesSent n: Int64, totalBytesExpectedToSend all: Int64) { at(n, all) }
}
