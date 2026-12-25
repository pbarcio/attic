import Foundation

/// A server the phone looks into by itself, over SFTP or in its shared folders. It only reads: there is no word for writing in here.
protocol FarSide: AnyObject, Sendable {
    var isOpen: Bool { get }
    /// Where the login begins
    func home() async throws -> String
    func list(_ path: String) async throws -> [Far.Entry]
    func fetch(_ path: String, to: URL, at report: @escaping @Sendable (Int64) -> Void) async throws
    func close()
}

enum Far {
    struct Entry: Hashable, Sendable { var name: String, folder: Bool, size: Int64, time: Int64 }
    enum Wrong: LocalizedError, Equatable {
        case noServer, noLogin, badLogin, noGuest, noSFTP, noSMB, stranger(String), closed, notAllowed, gone, busy, other(String)
        var errorDescription: String? {
            switch self {
            case .noServer: "The server doesn’t answer. If it is only there at home or over a VPN, connect to that first."
            case .noLogin: "The server doesn’t take the key."
            case .badLogin: Trouble(code: "badlogin").localizedDescription
            case .noGuest: Trouble(code: "noguest").localizedDescription
            case .noSFTP: "The server has SSH, but no SFTP."
            case .noSMB: "Something answers there, but it doesn’t share folders in a way Attic can use. It needs version 2 or 3 of SMB."
            case .stranger: "The server shows another fingerprint than before."
            case .closed: "The connection has ended."
            case .notAllowed: "The login on that server may not look in there."
            case .gone: "It isn’t there any more."
            case .busy: "Another program on the server has that file open."
            case .other(let s): s.isEmpty ? "The server said no." : "The server said: \(s)"
            }
        }
    }
    static func join(_ a: String, _ b: String) -> String { a.hasSuffix("/") ? a + b : a + "/" + b }
    static func sorted(_ l: [Entry]) -> [Entry] { l.sorted { $0.folder != $1.folder ? $0.folder : $0.name.localizedStandardCompare($1.name) == .orderedAscending } }
}
