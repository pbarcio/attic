import FileProvider
import os
import UniformTypeIdentifiers

/// For looking at what Files asks for: log stream --predicate 'subsystem == "attic.files"'. No names, only the ids from the store.
let journal = Logger(subsystem: "attic.files", category: "calls")

/// Attic in Apple's Files app, and in every app that opens or saves files. One of these runs for each Attic somebody is signed in to.
@objc(AtticFilesProvider) final class Provider: NSObject, NSFileProviderReplicatedExtension, NSFileProviderThumbnailing, @unchecked Sendable {
    private let domain: NSFileProviderDomain
    private let store: Store?
    private var account: Account? { Accounts.all.first { $0.id == domain.identifier.rawValue } }

    required init(domain: NSFileProviderDomain) {
        self.domain = domain
        store = try? Store(Accounts.folder.appending(path: "files-\(domain.identifier.rawValue).db"))
        super.init()
    }
    func invalidate() {}

    /// Runs f, says how it went in the words Files understands, and can be stopped.
    private func work(_ progress: Progress = Progress(totalUnitCount: 100), _ f: @escaping @Sendable (Server, Store) async throws -> Void, _ wrong: @escaping @Sendable (Error) -> Void) -> Progress {
        guard let store else { wrong(NSFileProviderError(.cannotSynchronize)); return progress }
        guard let server = Server(account) else { wrong(NSFileProviderError(.notAuthenticated)); return progress }
        let t = Task { do { try await f(server, store) } catch { wrong(Self.said(error)) } }
        progress.cancellationHandler = { t.cancel() }
        return progress
    }
    static func said(_ e: Error) -> Error {
        if (e as NSError).domain == NSFileProviderErrorDomain || (e as NSError).domain == NSCocoaErrorDomain { return e }
        return switch Trouble.of(e).code {
        case "cancelled": CocoaError(.userCancelled)
        case "signin": NSFileProviderError(.notAuthenticated)
        case "offline": NSFileProviderError(.serverUnreachable)
        case "gone": NSFileProviderError(.noSuchItem)
        case "quota", "full": NSFileProviderError(.insufficientQuota)
        case "exists": CocoaError(.fileWriteFileExists)
        case "name": CocoaError(.fileWriteInvalidFileName)
        case "looks", "owner": CocoaError(.fileWriteNoPermission)
        default: NSFileProviderError(.cannotSynchronize)
        }
    }

    // MARK: looking

    func item(for id: NSFileProviderItemIdentifier, request: NSFileProviderRequest, completionHandler done: @escaping (NSFileProviderItem?, Error?) -> Void) -> Progress {
        if id == .rootContainer { done(Top(name: domain.displayName), nil) } else {
            do { if let r = try store?.row(id.rawValue) { done(Thing(r), nil) } else { done(nil, NSFileProviderError(.noSuchItem)) } } catch { done(nil, Self.said(error)) }
        }
        return Progress()
    }
    func enumerator(for id: NSFileProviderItemIdentifier, request: NSFileProviderRequest) throws -> NSFileProviderEnumerator {
        journal.debug("enumerator \(id.rawValue, privacy: .public)")
        guard let store else { throw NSFileProviderError(.cannotSynchronize) }
        guard let server = Server(account) else { throw NSFileProviderError(.notAuthenticated) }
        if id == .trashContainer { throw NSFileProviderError(.noSuchItem) } // Attic's trash is in the app
        if id != .workingSet, id != .rootContainer, try store.row(id.rawValue) == nil { throw NSFileProviderError(.noSuchItem) }
        if id != .workingSet, let r = try store.row(id.rawValue), r.folder, store.due(r.id) { look(r, server, store) }
        return Listing(id: id, domain: domain, server: server, store: store)
    }
    /// Files keeps what it knows of a folder, and nobody tells it when something changes on the server. So it is looked up whenever somebody opens the folder.
    private func look(_ r: Store.Row, _ server: Server, _ store: Store) {
        Task {
            guard let was = try? store.last(), (try? await Listing.refresh(r, server, store)) != nil, let now = try? store.last(), now != was else { return }
            NSFileProviderManager(for: domain)?.signalEnumerator(for: .workingSet) { _ in }
        }
    }
    func fetchContents(for id: NSFileProviderItemIdentifier, version: NSFileProviderItemVersion?, request: NSFileProviderRequest, completionHandler done: @escaping (URL?, NSFileProviderItem?, Error?) -> Void) -> Progress {
        let p = Progress(totalUnitCount: 100), domain = domain
        return work(p) { server, store in
            guard let r = try store.row(id.rawValue), !r.folder else { throw NSFileProviderError(.noSuchItem) }
            guard let to = try NSFileProviderManager(for: domain)?.temporaryDirectoryURL().appending(path: UUID().uuidString) else { throw NSFileProviderError(.cannotSynchronize) }
            try await server.fetch(server.request("GET", "/api/raw", r.place.query), to: to) { n, _ in p.completedUnitCount = min(99, n * 100 / max(1, r.size)) }
            done(to, Thing(r), nil)
        } _: { done(nil, nil, $0) }
    }
    func fetchThumbnails(for ids: [NSFileProviderItemIdentifier], requestedSize: CGSize, perThumbnailCompletionHandler each: @escaping (NSFileProviderItemIdentifier, Data?, Error?) -> Void, completionHandler done: @escaping (Error?) -> Void) -> Progress {
        let p = Progress(totalUnitCount: Int64(ids.count))
        return work(p) { server, store in
            for id in ids {
                try Task.checkCancellation()
                if let r = try store.row(id.rawValue), Kind.hasPicture(Item(space: r.space, path: r.path, name: r.name, folder: r.folder)), let (d, a) = try? await Server.session.data(for: server.request("GET", "/api/thumb", r.place.query)), (a as? HTTPURLResponse)?.statusCode == 200 { each(id, d, nil) } else { each(id, nil, nil) }
                p.completedUnitCount += 1
            }
            done(nil)
        } _: { done($0) }
    }

    // MARK: changing

    func createItem(basedOn item: NSFileProviderItem, fields: NSFileProviderItemFields, contents: URL?, options: NSFileProviderCreateItemOptions, request: NSFileProviderRequest, completionHandler done: @escaping (NSFileProviderItem?, NSFileProviderItemFields, Bool, Error?) -> Void) -> Progress {
        let p = Progress(totalUnitCount: 100), name = item.filename, folder = item.contentType?.conforms(to: .directory) ?? false, up = item.parentItemIdentifier.rawValue, may = options.contains(.mayAlreadyExist)
        if item.contentType?.conforms(to: .symbolicLink) == true { done(nil, [], false, NSFileProviderError(.cannotSynchronize)); return p }
        return work(p) { server, store in
            guard let parent = try store.row(up) else { throw NSFileProviderError(.noSuchItem) }
            if folder {
                do {
                    let made: OnePath = try await server.send("POST", "/api/folders", NewOne(space: parent.space, path: parent.path, name: name))
                    return done(Thing(try store.added(.init(id: UUID().uuidString, parent: parent.id, space: parent.space, path: made.path, name: (made.path as NSString).lastPathComponent, folder: true, size: 0, time: Int64(Date.now.timeIntervalSince1970)))), [], false, nil)
                } catch let t as Trouble where t.code == "exists" {
                    try await Listing.refresh(parent, server, store)
                    guard let there = try store.row(parent.place.into(name)) else { throw t }
                    if may, there.folder { return done(Thing(there), [], false, nil) }
                    throw NSError.fileProviderErrorForCollision(with: Thing(there))
                }
            }
            let file = try contents ?? Self.nothing()
            var how = "ask"
            if may { // from before Files lost its memory: what is the same is the same
                try await Listing.refresh(parent, server, store)
                if let there = try store.row(parent.place.into(name)), !there.folder, there.size == Self.facts(file).size { return done(Thing(there), [], false, nil) }
                how = "both"
            }
            let path: String
            do { path = try await server.upload(file, as: name, to: parent.place, how: how) { n in p.completedUnitCount = min(99, n * 100 / max(1, Self.facts(file).size)) } } catch let t as Trouble where t.code == "exists" {
                try await Listing.refresh(parent, server, store)
                guard let there = try store.row(parent.place.into(name)) else { throw t }
                throw NSError.fileProviderErrorForCollision(with: Thing(there)) // Files finds another name
            }
            done(Thing(try store.added(Self.row(path, parent, file))), [], false, nil)
        } _: { done(nil, [], false, $0) }
    }
    func modifyItem(_ item: NSFileProviderItem, baseVersion: NSFileProviderItemVersion, changedFields: NSFileProviderItemFields, contents: URL?, options: NSFileProviderModifyItemOptions, request: NSFileProviderRequest, completionHandler done: @escaping (NSFileProviderItem?, NSFileProviderItemFields, Bool, Error?) -> Void) -> Progress {
        let p = Progress(totalUnitCount: 100), id = item.itemIdentifier.rawValue, name = item.filename, up = item.parentItemIdentifier.rawValue
        return work(p) { server, store in
            guard var r = try store.row(id) else { throw NSFileProviderError(.noSuchItem) }
            if changedFields.contains(.filename) || changedFields.contains(.parentItemIdentifier) {
                guard let parent = try store.row(up) else { throw NSFileProviderError(.noSuchItem) }
                if parent.id != r.parent || name != r.name {
                    do {
                        let to: Paths = try await server.send("POST", "/api/move", Things(items: [r.place], to: parent.place, name: name))
                        guard let path = to.paths.first else { throw Trouble(code: "trouble") }
                        r = try store.moved(r, to: parent, path: path)
                    } catch let t as Trouble where t.code == "exists" {
                        try await Listing.refresh(parent, server, store)
                        guard let there = try store.row(parent.place.into(name)) else { throw t }
                        throw NSError.fileProviderErrorForCollision(with: Thing(there))
                    }
                }
            }
            if changedFields.contains(.contents), let contents, let parent = try store.row(r.parent) { // the one before stays, as an older version
                let path = try await server.upload(contents, as: r.name, to: parent.place, how: "replace") { n in p.completedUnitCount = min(99, n * 100 / max(1, Self.facts(contents).size)) }
                r = try store.added(Self.row(path, parent, contents))
            }
            done(Thing(r), [], false, nil)
        } _: { done(nil, [], false, $0) }
    }
    /// It goes into Attic's trash: from there it can be brought back.
    func deleteItem(identifier id: NSFileProviderItemIdentifier, baseVersion: NSFileProviderItemVersion, options: NSFileProviderDeleteItemOptions, request: NSFileProviderRequest, completionHandler done: @escaping (Error?) -> Void) -> Progress {
        work { server, store in
            guard let r = try store.row(id.rawValue) else { return done(nil) }
            do { try await server.tell("POST", "/api/trash", Things(items: [r.place])) } catch let t as Trouble where t.code == "gone" {}
            try store.removed(r)
            done(nil)
        } _: { done($0) }
    }

    private struct NewOne: Encodable { var space: String, path: String, name: String }
    private static func facts(_ f: URL) -> (size: Int64, time: Int64) {
        let a = try? FileManager.default.attributesOfItem(atPath: f.path(percentEncoded: false))
        return ((a?[.size] as? Int64) ?? 0, Int64((a?[.modificationDate] as? Date ?? .now).timeIntervalSince1970))
    }
    private static func row(_ path: String, _ parent: Store.Row, _ f: URL) -> Store.Row { let a = facts(f); return .init(id: UUID().uuidString, parent: parent.id, space: parent.space, path: path, name: (path as NSString).lastPathComponent, folder: false, size: a.size, time: a.time) }
    private static func nothing() throws -> URL { let u = try Scratch.room("empty"); try Data().write(to: u); return u }
}

/// The top: "My files" and "Shared"
final class Top: NSObject, NSFileProviderItem {
    let filename: String
    init(name: String) { filename = name }
    let itemIdentifier = NSFileProviderItemIdentifier.rootContainer, parentItemIdentifier = NSFileProviderItemIdentifier.rootContainer
    let contentType = UTType.folder, capabilities: NSFileProviderItemCapabilities = .allowsContentEnumerating
    let itemVersion = NSFileProviderItemVersion(contentVersion: Data([1]), metadataVersion: Data([1]))
}
final class Thing: NSObject, NSFileProviderItem {
    private let r: Store.Row
    init(_ r: Store.Row) { self.r = r }
    var itemIdentifier: NSFileProviderItemIdentifier { .init(r.id) }
    var parentItemIdentifier: NSFileProviderItemIdentifier { r.parent.isEmpty ? .rootContainer : .init(r.parent) }
    var filename: String { r.name }
    var contentType: UTType { r.folder ? .folder : Kind.type(r.name) }
    var documentSize: NSNumber? { r.folder ? nil : NSNumber(value: r.size) }
    var contentModificationDate: Date? { r.time > 0 ? Date(timeIntervalSince1970: Double(r.time)) : nil }
    var creationDate: Date? { contentModificationDate }
    var capabilities: NSFileProviderItemCapabilities {
        if r.parent.isEmpty { return [.allowsContentEnumerating, .allowsAddingSubItems] }
        if r.look { return r.folder ? .allowsContentEnumerating : [.allowsReading, .allowsEvicting] }
        if r.parent == "shared", r.place.far { return r.folder ? [.allowsContentEnumerating, .allowsAddingSubItems] : [.allowsReading, .allowsEvicting] } // it stays where its owner has it
        return r.folder ? [.allowsContentEnumerating, .allowsAddingSubItems, .allowsRenaming, .allowsReparenting, .allowsDeleting] : [.allowsReading, .allowsWriting, .allowsRenaming, .allowsReparenting, .allowsDeleting, .allowsEvicting]
    }
    var itemVersion: NSFileProviderItemVersion { .init(contentVersion: Data("\(r.size) \(r.time)".utf8), metadataVersion: Data("\(r.parent) \(r.name)\(r.look ? " look" : "")".utf8)) }
}

/// What lies in a folder, and what has changed since the last time.
final class Listing: NSObject, NSFileProviderEnumerator, @unchecked Sendable {
    private let id: NSFileProviderItemIdentifier, domain: NSFileProviderDomain, server: Server, store: Store
    private var tasks: [Task<Void, Never>] = []
    init(id: NSFileProviderItemIdentifier, domain: NSFileProviderDomain, server: Server, store: Store) { (self.id, self.domain, self.server, self.store) = (id, domain, server, store) }
    func invalidate() { for t in tasks { t.cancel() } }

    /// Asks the server for a folder, and notes what is different.
    static func refresh(_ r: Store.Row, _ server: Server, _ store: Store) async throws {
        for _ in 0..<4 {
            let asked = store.writes
            if try store.sync(r, try await (server.get("/api/files", r.place.query + [("with", "1")]) as Items<Item>).items, asked: asked) { return }
        }
    }
    func enumerateItems(for o: NSFileProviderEnumerationObserver, startingAt page: NSFileProviderPage) {
        journal.debug("items \(self.id.rawValue, privacy: .public)")
        tasks.append(Task {
            do {
                switch id {
                case .rootContainer: o.didEnumerate(Store.roots.map(Thing.init)); o.finishEnumerating(upTo: nil)
                case .workingSet:
                    var from = "", got: [Store.Row]
                    repeat { got = try store.all(after: from, 200); if let l = got.last { from = l.id; o.didEnumerate(got.map(Thing.init)) } } while got.count == 200
                    o.finishEnumerating(upTo: nil)
                default:
                    guard let r = try store.row(id.rawValue) else { throw NSFileProviderError(.noSuchItem) }
                    if !r.folder { o.didEnumerate([Thing(r)]); return o.finishEnumerating(upTo: nil) } // an app has it open and wants to hear of it
                    try await Self.refresh(r, server, store)
                    try store.looks(r.id)
                    let all = try store.children(r.id)
                    for i in stride(from: 0, to: all.count, by: 200) { o.didEnumerate(all[i..<min(all.count, i + 200)].map(Thing.init)) }
                    o.finishEnumerating(upTo: nil)
                }
            } catch { journal.debug("wrong: \(error, privacy: .public)"); o.finishEnumeratingWithError(Provider.said(error)) }
        })
    }
    func currentSyncAnchor(completionHandler done: @escaping (NSFileProviderSyncAnchor?) -> Void) { done((try? store.last()).map { .init(Data("\(store.mark) \($0)".utf8)) }) }
    func enumerateChanges(for o: NSFileProviderChangeObserver, from anchor: NSFileProviderSyncAnchor) {
        journal.debug("changes \(self.id.rawValue, privacy: .public) from \(String(decoding: anchor.rawValue, as: UTF8.self), privacy: .public)")
        tasks.append(Task {
            do {
                let a = String(decoding: anchor.rawValue, as: UTF8.self).split(separator: " ")
                guard a.count == 2, a[0] == store.mark, let n = Int64(a[1]) else { throw NSFileProviderError(.syncAnchorExpired) }
                if id == .rootContainer { return o.finishEnumeratingChanges(upTo: anchor, moreComing: false) } // these two are always the same
                if id == .workingSet { // every folder somebody has looked into, four at a time
                    let all = try store.looked(60)
                    for i in stride(from: 0, to: all.count, by: 4) {
                        try await withThrowingTaskGroup(of: Void.self) { g in
                            for r in all[i..<min(all.count, i + 4)] { g.addTask { [server, store] in do { try await Self.refresh(r, server, store) } catch let t as Trouble where t.code == "gone" {} } } // the folder above says so
                            try await g.waitForAll()
                        }
                    }
                } else if let r = try store.row(id.rawValue) {
                    if r.folder { try await Self.refresh(r, server, store); try store.looks(r.id) } else if let up = try store.row(r.parent) { try await Self.refresh(up, server, store) }
                } else { throw NSFileProviderError(.noSuchItem) }
                guard let c = try store.since(n, in: id == .workingSet ? nil : id.rawValue) else { throw NSFileProviderError(.syncAnchorExpired) }
                journal.debug("changed \(c.now.count), gone \(c.gone.count)")
                for i in stride(from: 0, to: c.now.count, by: 200) { o.didUpdate(c.now[i..<min(c.now.count, i + 200)].map(Thing.init)) }
                if !c.gone.isEmpty { o.didDeleteItems(withIdentifiers: c.gone.map { .init($0) }) }
                o.finishEnumeratingChanges(upTo: .init(Data("\(store.mark) \(c.last)".utf8)), moreComing: false)
            } catch { journal.debug("wrong: \(error, privacy: .public)"); o.finishEnumeratingWithError(Provider.said(error)) }
        })
    }
}
