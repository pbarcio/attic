import AuthenticationServices
import CryptoKit
import LocalAuthentication
import SwiftUI

/// What can't be undone asks who is there. The website asks for the passkey; here a key in the Secure Enclave signs a question of the server,
/// and it only does so after Face ID, Touch ID or the code. The server knows its public half since somebody signed in. So a stolen key of the
/// app alone deletes nothing for good.
@MainActor enum Presence {
    private struct Half: Encodable { var key: Data }
    private struct Question: Decodable { var challenge: String }
    private struct Answer: Encodable { var challenge: String, signature: Data }
    private static let signs = "Attic: it is me. " // the same as appSigns in phone.go
    #if targetEnvironment(simulator)
    private static let uses: SecAccessControlCreateFlags = .privateKeyUsage // a simulator can't make the other kind: there only the question below stands in front of it
    #else
    private static let uses: SecAccessControlCreateFlags = [.privateKeyUsage, .userPresence]
    #endif

    /// Right after signing in, or after the passkey: the server takes a new key only then. A device without a code has none, and goes through the website.
    static func make(_ server: Server) async {
        guard SecureEnclave.isAvailable, LAContext().canEvaluatePolicy(.deviceOwnerAuthentication, error: nil),
              let only = SecAccessControlCreateWithFlags(nil, kSecAttrAccessibleWhenUnlockedThisDeviceOnly, uses, nil),
              let k = try? SecureEnclave.P256.Signing.PrivateKey(accessControl: only),
              (try? await server.tell("POST", "/api/app/presence", Half(key: k.publicKey.x963Representation))) != nil, Accounts.all.contains(server.account) else { return }
        try? Keychain.set(k.dataRepresentation, for: Accounts.presence(server.account))
    }

    /// Does it, and shows who is there if the server wants to know. For some minutes after that it doesn't ask again.
    static func sure(_ server: Server, _ why: String, _ web: WebAuthenticationSession, _ f: () async throws -> Void) async throws {
        do { return try await f() } catch let t as Trouble where t.code == "confirm" {}
        try await again(server, why, web)
        try await f()
    }
    /// Shows it. A page of the website in the app counts as shown then, too.
    static func again(_ server: Server, _ why: String, _ web: WebAuthenticationSession) async throws {
        if try await !face(server, why) {
            try await Door.again(server, web)
            await make(server) // from now on without the website
        }
    }

    /// false: there is no such key, or the server doesn't know it. Then the passkey is the way.
    private static func face(_ server: Server, _ why: String) async throws -> Bool {
        let c = LAContext()
        guard let kept = Keychain.data(Accounts.presence(server.account)), c.canEvaluatePolicy(.deviceOwnerAuthentication, error: nil) else { return false }
        do {
            let q: Question = try await server.send("POST", "/api/app/prove", Nothing())
            _ = try await c.evaluatePolicy(.deviceOwnerAuthentication, localizedReason: why)
            let k = try SecureEnclave.P256.Signing.PrivateKey(dataRepresentation: kept, authenticationContext: c)
            try await server.tell("POST", "/api/app/prove", Answer(challenge: q.challenge, signature: try k.signature(for: Data((signs + q.challenge).utf8)).derRepresentation))
            return true
        } catch let e as LAError where [.userCancel, .appCancel, .systemCancel].contains(e.code) { throw Trouble(code: "cancelled") }
        catch let t as Trouble where !["confirm", "gone"].contains(t.code) { throw t }
        catch let e as URLError { throw e }
        catch { return false }
    }
}
