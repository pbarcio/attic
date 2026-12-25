import CryptoKit
import Foundation
import NIOCore
import NIOSSH
import NIOTransportServices

/// Looking into a server over SFTP, straight from the phone. It only reads: there is no word for writing in here.
final class SFTP: @unchecked Sendable {
    struct Entry: Hashable, Sendable { var name: String, folder: Bool, size: Int64, time: Int64 }
    enum Wrong: LocalizedError, Equatable {
        case noServer, noLogin, noSFTP, stranger(String), closed, notAllowed, gone, other(String)
        var errorDescription: String? {
            switch self {
            case .noServer: "The server doesn’t answer. If it is only there at home or over a VPN, connect to that first."
            case .noLogin: "The server doesn’t take the key."
            case .noSFTP: "The server has SSH, but no SFTP."
            case .stranger: "The server shows another fingerprint than before."
            case .closed: "The connection has ended."
            case .notAllowed: "The login on that server may not look in there."
            case .gone: "It isn’t there any more."
            case .other(let s): s.isEmpty ? "The server said no." : "The server said: \(s)"
            }
        }
    }
    private static let group = NIOTSEventLoopGroup(loopCount: 1, defaultQoS: .userInitiated)
    private let connection: Channel, channel: Channel, talk: Talk

    /// known: the fingerprint of before; "": this is the first time, and stranger(…) says what it is.
    static func open(host: String, port: Int, user: String, key: NIOSSHPrivateKey, known: String) async throws -> SFTP {
        let auth = Auth(user: user, key: key), door = HostKey(known: known), talk = Talk()
        let ssh = NIOLoopBoundBox<NIOSSHHandler?>.makeEmptyBox(valueType: NIOSSHHandler.self, eventLoop: group.any())
        let connection: Channel
        do {
            connection = try await NIOTSConnectionBootstrap(group: ssh.eventLoop).connectTimeout(.seconds(15)).channelInitializer { c in
                c.eventLoop.makeCompletedFuture {
                    let h = NIOSSHHandler(role: .client(.init(userAuthDelegate: auth, serverAuthDelegate: door)), allocator: c.allocator, inboundChildChannelInitializer: nil)
                    ssh.value = h
                    try c.pipeline.syncOperations.addHandlers(h, Closer())
                }
            }.connect(host: host, port: port).get()
        } catch { throw Wrong.noServer }
        do {
            let made = connection.eventLoop.makePromise(of: Channel.self)
            connection.closeFuture.whenComplete { _ in made.fail(Wrong.closed) } // a door that stays shut only shows by that
            connection.eventLoop.execute {
                ssh.value!.createChannel(made, channelType: .session) { child, _ in child.eventLoop.makeCompletedFuture { try child.pipeline.syncOperations.addHandler(talk) } }
            }
            let late = connection.eventLoop.scheduleTask(in: .seconds(25)) { connection.close(promise: nil) }
            defer { late.cancel() }
            let channel = try await made.futureResult.get()
            let s = SFTP(connection, channel, talk)
            try await channel.triggerUserOutboundEvent(SSHChannelRequestEvent.SubsystemRequest(subsystem: "sftp", wantReply: true)).get()
            try await talk.ready(channel).get()
            return s
        } catch {
            connection.close(promise: nil)
            if let mark = door.stranger { throw Wrong.stranger(mark) }
            if auth.refused { throw Wrong.noLogin }
            throw error as? Wrong ?? .noServer
        }
    }
    private init(_ c: Channel, _ s: Channel, _ t: Talk) { (connection, channel, talk) = (c, s, t) }
    deinit { connection.close(promise: nil) }
    func close() { connection.close(promise: nil) }
    var isOpen: Bool { channel.isActive }

    // MARK: what can be asked

    private func ask(_ type: UInt8, _ write: @escaping @Sendable (inout ByteBuffer) -> Void) -> EventLoopFuture<Answer> { talk.ask(channel, type, write) }
    private func handle(_ type: UInt8, _ path: String) async throws -> ByteBuffer {
        var a = try await ask(type) { b in b.write(ssh: path); if type == 3 { b.writeInteger(UInt32(1)); b.writeInteger(UInt32(0)) } }.get() // 3: open for reading
        guard a.type == 102, let h = a.body.readSSH() else { throw a.wrong }
        return h
    }
    private func close(_ h: ByteBuffer) { _ = ask(4) { $0.write(ssh: h) } }

    /// Where the login begins
    func home() async throws -> String {
        var a = try await ask(16) { $0.write(ssh: ".") }.get()
        guard a.type == 104, a.body.readInteger(as: UInt32.self) ?? 0 > 0, let s = a.body.readSSH() else { throw a.wrong }
        return String(buffer: s)
    }
    func list(_ path: String) async throws -> [Entry] {
        let h = try await handle(11, path)
        defer { close(h) }
        var out: [Entry] = [], links: [Int] = []
        while true {
            var a = try await ask(12) { $0.write(ssh: h) }.get()
            if a.type == 101, a.code == 1 { break } // the end
            guard a.type == 104, let n = a.body.readInteger(as: UInt32.self) else { throw a.wrong }
            for _ in 0..<n {
                guard let name = a.body.readSSH(), a.body.readSSH() != nil, let f = Facts(&a.body) else { throw Wrong.other("") }
                let s = String(buffer: name)
                if s == "." || s == ".." { continue }
                if f.link { links.append(out.count) } else if !f.folder && !f.file { continue } // sockets and the like
                out.append(Entry(name: s, folder: f.folder, size: f.size, time: f.time))
            }
        }
        var lost: Set<Int> = []
        for i in links.prefix(500) { // what a link leads to
            let link = SFTP.join(path, out[i].name)
            var a = try await ask(17) { $0.write(ssh: link) }.get()
            if a.type == 105, let f = Facts(&a.body), f.folder || f.file { out[i] = Entry(name: out[i].name, folder: f.folder, size: f.size, time: f.time) } else { lost.insert(i) }
        }
        return out.enumerated().filter { !lost.contains($0.offset) }.map(\.element).sorted { $0.folder != $1.folder ? $0.folder : $0.name.localizedStandardCompare($1.name) == .orderedAscending }
    }
    static func join(_ a: String, _ b: String) -> String { a.hasSuffix("/") ? a + b : a + "/" + b }

    /// Fetches a file. Many parts are asked for at once, or a long way to the server would make it slow.
    func fetch(_ path: String, to: URL, at report: @escaping @Sendable (Int64) -> Void) async throws {
        let h = try await handle(3, path)
        defer { close(h) }
        try FileManager.default.createDirectory(at: to.deletingLastPathComponent(), withIntermediateDirectories: true)
        FileManager.default.createFile(atPath: to.path(percentEncoded: false), contents: nil)
        let out = try FileHandle(forWritingTo: to)
        defer { try? out.close() }
        let piece = 32 << 10
        @Sendable func read(_ at: UInt64, _ n: Int) -> EventLoopFuture<Answer> { ask(5) { b in b.write(ssh: h); b.writeInteger(at); b.writeInteger(UInt32(n)) } }
        var next: UInt64 = 0, under: [(at: UInt64, answer: EventLoopFuture<Answer>)] = [], end = false, told = Date.distantPast
        while !end || !under.isEmpty {
            if Task.isCancelled { throw CancellationError() }
            while !end, under.count < 32 { under.append((next, read(next, piece))); next += UInt64(piece) }
            var (at, answer) = under.removeFirst()
            let last = at + UInt64(piece)
            while at < last { // a server may send less than it was asked for
                var a = try await answer.get()
                if a.type == 101, a.code == 1 { end = true; break }
                guard a.type == 103, var d = a.body.readSSH(), d.readableBytes > 0 else { throw a.wrong }
                if end { throw Wrong.other("") } // something after the end: it was changed while it came
                at += UInt64(d.readableBytes)
                try out.write(contentsOf: d.readData(length: d.readableBytes)!)
                if at < last { answer = read(at, Int(last - at)) }
            }
            if -told.timeIntervalSinceNow > 0.1 { told = .now; report(Int64(at)) }
        }
    }
}

struct Answer: Sendable {
    var type: UInt8, body: ByteBuffer
    /// of an answer that says how it went
    var code: UInt32? { type == 101 ? body.getInteger(at: body.readerIndex) : nil }
    var wrong: SFTP.Wrong {
        var b = body
        guard type == 101, let c = b.readInteger(as: UInt32.self) else { return .other("") }
        return switch c { case 2: .gone; case 3: .notAllowed; case 6, 7: .closed; default: .other(b.readSSH().map { String(buffer: $0) } ?? "") }
    }
}
private struct Facts {
    var folder = false, file = true, link = false, size: Int64 = 0, time: Int64 = 0
    init?(_ b: inout ByteBuffer) {
        guard let flags = b.readInteger(as: UInt32.self) else { return nil }
        if flags & 1 != 0 { guard let n = b.readInteger(as: UInt64.self) else { return nil }; size = Int64(clamping: n) }
        if flags & 2 != 0 { guard b.readInteger(as: UInt64.self) != nil else { return nil } }
        if flags & 4 != 0 { guard let m = b.readInteger(as: UInt32.self) else { return nil }; (folder, file, link) = (m & 0o170000 == 0o040000, m & 0o170000 == 0o100000, m & 0o170000 == 0o120000) }
        if flags & 8 != 0 { guard b.readInteger(as: UInt32.self) != nil, let t = b.readInteger(as: UInt32.self) else { return nil }; time = Int64(t) }
        if flags & 0x8000_0000 != 0 { guard let n = b.readInteger(as: UInt32.self) else { return nil }; for _ in 0..<n { guard b.readSSH() != nil, b.readSSH() != nil else { return nil } } }
    }
}
extension ByteBuffer {
    mutating func write(ssh s: String) { writeInteger(UInt32(s.utf8.count)); writeString(s) }
    mutating func write(ssh b: ByteBuffer) { writeInteger(UInt32(b.readableBytes)); writeImmutableBuffer(b) }
    mutating func readSSH() -> ByteBuffer? { guard let n = readInteger(as: UInt32.self) else { return nil }; return readSlice(length: Int(n)) }
}

/// Questions and answers on one channel. Each has a number, and answers may come in any order.
private final class Talk: ChannelDuplexHandler, @unchecked Sendable {
    typealias InboundIn = SSHChannelData
    typealias OutboundIn = ByteBuffer
    typealias OutboundOut = SSHChannelData
    private var got = ByteBuffer(), waiting: [UInt32: EventLoopPromise<Answer>] = [:], number: UInt32 = 0
    private var started: EventLoopPromise<Void>?, over: SFTP.Wrong?

    func ready(_ c: Channel) -> EventLoopFuture<Void> {
        c.eventLoop.flatSubmit { if let o = self.over { return c.eventLoop.makeFailedFuture(o) }; let p = self.started ?? c.eventLoop.makePromise(); self.started = p; return p.futureResult }
    }
    func ask(_ c: Channel, _ type: UInt8, _ write: @escaping @Sendable (inout ByteBuffer) -> Void) -> EventLoopFuture<Answer> {
        let p = c.eventLoop.makePromise(of: Answer.self)
        c.eventLoop.execute {
            if let o = self.over { return p.fail(o) }
            self.number &+= 1
            self.waiting[self.number] = p
            var body = c.allocator.buffer(capacity: 64)
            write(&body)
            var b = c.allocator.buffer(capacity: body.readableBytes + 9)
            b.writeInteger(UInt32(body.readableBytes + 5))
            b.writeInteger(type)
            b.writeInteger(self.number)
            b.writeBuffer(&body)
            c.writeAndFlush(b, promise: nil)
        }
        return p.futureResult
    }
    func handlerAdded(context c: ChannelHandlerContext) { if started == nil { started = c.eventLoop.makePromise() }; _ = c.channel.setOption(.allowRemoteHalfClosure, value: true) }
    func write(context c: ChannelHandlerContext, data: NIOAny, promise: EventLoopPromise<Void>?) { c.write(wrapOutboundOut(SSHChannelData(type: .channel, data: .byteBuffer(unwrapOutboundIn(data)))), promise: promise) }
    func userInboundEventTriggered(context c: ChannelHandlerContext, event: Any) {
        if event is ChannelSuccessEvent { // SFTP is there: say which language we speak (the third, which all know)
            var b = c.channel.allocator.buffer(capacity: 9)
            b.writeInteger(UInt32(5)); b.writeInteger(UInt8(1)); b.writeInteger(UInt32(3))
            c.writeAndFlush(wrapOutboundOut(SSHChannelData(type: .channel, data: .byteBuffer(b))), promise: nil)
        } else if event is ChannelFailureEvent { end(.noSFTP); c.close(promise: nil) } else { c.fireUserInboundEventTriggered(event) }
    }
    func channelRead(context c: ChannelHandlerContext, data: NIOAny) {
        let d = unwrapInboundIn(data)
        guard d.type == .channel, case .byteBuffer(var b) = d.data else { return }
        got.writeBuffer(&b)
        while let n = got.getInteger(at: got.readerIndex, as: UInt32.self) {
            if n < 1 || n > 1 << 20 { end(.noSFTP); c.close(promise: nil); return } // a server that says hello in words
            guard got.readableBytes >= 4 + Int(n) else { break }
            got.moveReaderIndex(forwardBy: 4)
            var p = got.readSlice(length: Int(n))!
            let type = p.readInteger(as: UInt8.self)!
            if type == 2 { started?.succeed(); continue }
            if let id = p.readInteger(as: UInt32.self) { waiting.removeValue(forKey: id)?.succeed(Answer(type: type, body: p)) }
        }
        got.discardReadBytes()
    }
    func channelInactive(context c: ChannelHandlerContext) { end(.closed); c.fireChannelInactive() }
    func errorCaught(context c: ChannelHandlerContext, error: Error) { end(.closed); c.close(promise: nil) }
    private func end(_ w: SFTP.Wrong) {
        if over == nil { over = w }
        started?.fail(w)
        for p in waiting.values { p.fail(w) }
        waiting = [:]
    }
}
private final class Closer: ChannelInboundHandler, Sendable {
    typealias InboundIn = Any
    func errorCaught(context: ChannelHandlerContext, error: Error) { context.close(promise: nil) }
}
private final class Auth: NIOSSHClientUserAuthenticationDelegate, @unchecked Sendable {
    let user: String, key: NIOSSHPrivateKey
    private var tried = false
    private(set) var refused = false
    init(user: String, key: NIOSSHPrivateKey) { (self.user, self.key) = (user, key) }
    func nextAuthenticationType(availableMethods m: NIOSSHAvailableUserAuthenticationMethods, nextChallengePromise p: EventLoopPromise<NIOSSHUserAuthenticationOffer?>) {
        if tried || !m.contains(.publicKey) { refused = true; return p.succeed(nil) }
        tried = true
        p.succeed(.init(username: user, serviceName: "", offer: .privateKey(.init(privateKey: key))))
    }
}
private final class HostKey: NIOSSHClientServerAuthenticationDelegate, @unchecked Sendable {
    let known: String
    private(set) var stranger: String?
    init(known: String) { self.known = known }
    func validateHostKey(hostKey k: NIOSSHPublicKey, validationCompletePromise p: EventLoopPromise<Void>) {
        let mark = SFTP.mark(k)
        if mark == known { p.succeed() } else { stranger = mark; p.fail(SFTP.Wrong.stranger(mark)) }
    }
}
extension SFTP {
    /// As ssh-keygen -l shows it
    static func mark(_ k: NIOSSHPublicKey) -> String {
        let blob = String(openSSHPublicKey: k).split(separator: " ").dropFirst().first.flatMap { Data(base64Encoded: String($0)) } ?? Data()
        return "SHA256:" + Data(SHA256.hash(data: blob)).base64EncodedString().replacingOccurrences(of: "=", with: "")
    }
}
