import SwiftUI
import UniformTypeIdentifiers

/// "Attic" in the share menu of every other app: takes files, pictures, films, links and text.
@objc(ShareController) final class ShareController: UIViewController {
    override func viewDidLoad() {
        super.viewDidLoad()
        Look.setUp()
        let box = Incoming(), end: @MainActor () -> Void = { [weak self] in box.stop(); self?.extensionContext?.completeRequest(returningItems: nil) }
        let look = Accounts.defaults.string(forKey: "appearance").flatMap(Appearance.init) ?? .light
        let page = UIHostingController(rootView: ShareSheet(box: box, end: end).font(.jakarta(15)).foregroundStyle(Color.ink).tint(Color.accentText).preferredColorScheme(look.scheme))
        overrideUserInterfaceStyle = look == .system ? .unspecified : look == .dark ? .dark : .light
        isModalInPresentation = true // half an upload isn't swiped away by accident
        addChild(page)
        page.view.frame = view.bounds
        page.view.autoresizingMask = [.flexibleWidth, .flexibleHeight]
        view.addSubview(page.view)
        page.didMove(toParent: self)
        box.take((extensionContext?.inputItems ?? []).compactMap { $0 as? NSExtensionItem })
    }
}

@MainActor @Observable final class Incoming {
    struct Thing: Identifiable { let id = UUID(); var file: URL, name: String, folder: String?, size: Int64, sent: Int64 = 0, done = false }
    enum Stage: Equatable { case choosing, running, done, bad(String) }
    var things: [Thing] = []
    private(set) var preparing = 0
    private(set) var missed = 0
    private(set) var stage = Stage.choosing
    /// Everything is text or a link: that becomes a page in Documents.
    private(set) var pages = false
    /// The address, if it is a link that came. It can become a page, or a short link.
    private(set) var address: URL?
    private(set) var short: String?
    var account = Accounts.current { didSet { place = remembered() } }
    var place = Place.mine
    @ObservationIgnored private var running: Task<Void, Never>?

    var part: Double { Double(things.reduce(0) { $0 + ($1.done ? max(1, $1.size) : $1.sent) }) / Double(max(1, things.reduce(0) { $0 + max(1, $1.size) })) }
    private var slot: String { "share-\(pages ? "page" : "file")-\(account?.id ?? "")" }
    private func remembered() -> Place { Accounts.defaults.data(forKey: slot).flatMap { try? JSONDecoder().decode(Place.self, from: $0) } ?? (pages ? Place(space: "mine", path: "Documents") : .mine) }

    func take(_ items: [NSExtensionItem]) {
        let all = items.flatMap { i in (i.attachments ?? []).map { ($0, i.attributedContentText?.string ?? i.attributedTitle?.string) } }
        pages = !all.isEmpty && all.allSatisfy { Self.isText($0.0) }
        place = remembered()
        preparing = all.count
        Task {
            var linked = false
            for (p, title) in all {
                do {
                    if Self.isText(p) { // Safari gives the address and the title apart, some apps the address once more as text
                        if address == nil, all.count <= 2, p.hasItemConformingToTypeIdentifier(UTType.url.identifier), let u = try? await p.loadItem(forTypeIdentifier: UTType.url.identifier) as? URL, u.scheme?.hasPrefix("http") == true { address = u }
                        if let t = try await Self.page(p, title, after: linked) { things.append(t); linked = true }
                    } else { things += try await Self.files(p) }
                } catch { missed += 1 }
                preparing -= 1
            }
        }
    }
    nonisolated static func isText(_ p: NSItemProvider) -> Bool {
        if p.hasItemConformingToTypeIdentifier(UTType.fileURL.identifier) { return false }
        return p.hasItemConformingToTypeIdentifier(UTType.url.identifier) || p.registeredContentTypes.allSatisfy { $0.conforms(to: .text) } && !p.registeredContentTypes.isEmpty && p.suggestedName == nil
    }
    private static func page(_ p: NSItemProvider, _ title: String?, after: Bool) async throws -> Thing? {
        var name = title?.trimmingCharacters(in: .whitespacesAndNewlines) ?? "", text: String
        if p.hasItemConformingToTypeIdentifier(UTType.url.identifier), let u = try await p.loadItem(forTypeIdentifier: UTType.url.identifier) as? URL {
            if name.isEmpty || name == u.absoluteString { name = u.host() ?? "Link" }
            text = "[\(name.replacingOccurrences(of: "[", with: "(").replacingOccurrences(of: "]", with: ")").replacingOccurrences(of: "\n", with: " "))](\(u.absoluteString.replacingOccurrences(of: ")", with: "%29").replacingOccurrences(of: "(", with: "%28")))\n"
        } else {
            let got = try await p.loadItem(forTypeIdentifier: UTType.plainText.identifier)
            guard let s = got as? String ?? (got as? NSAttributedString)?.string ?? (got as? Data).flatMap({ String(data: $0, encoding: .utf8) }) ?? (got as? URL).flatMap({ try? String(contentsOf: $0, encoding: .utf8) }), !s.isEmpty else { throw Trouble(code: "trouble") }
            if after { return nil }
            text = s
            name = s.split(whereSeparator: \.isNewline).first.map(String.init) ?? ""
        }
        name = String(name.split(whereSeparator: \.isNewline).first ?? "").replacingOccurrences(of: "\\", with: "-").replacingOccurrences(of: "/", with: "-").trimmingCharacters(in: CharacterSet(charactersIn: ". #*>-").union(.whitespaces))
        let to = try Scratch.room("\(name.isEmpty ? "Note" : String(name.prefix(80)).trimmingCharacters(in: .whitespaces)).md")
        try Data(text.utf8).write(to: to)
        return thing(to)
    }
    nonisolated private static func thing(_ u: URL, folder: String? = nil) -> Thing { Thing(file: u, name: u.lastPathComponent, folder: folder, size: Int64((try? u.resourceValues(forKeys: [.fileSizeKey]).fileSize) ?? 0)) }

    /// What an app gives, as it is and with its own name. A folder comes with all that is in it.
    nonisolated private static func files(_ p: NSItemProvider) async throws -> [Thing] {
        let types = p.registeredContentTypes.filter { !$0.conforms(to: .url) }
        guard let type = types.first(where: { !$0.conforms(to: .package) }) ?? types.first else { throw Trouble(code: "trouble") }
        let name = p.suggestedName
        do {
            return try await withCheckedThrowingContinuation { c in
                _ = p.loadFileRepresentation(forTypeIdentifier: type.identifier) { u, e in // the file is gone when this ends
                    c.resume(with: Result {
                        guard let u else { throw e ?? Trouble(code: "trouble") }
                        let to = try Scratch.room(whole(name, u.lastPathComponent, type))
                        try FileManager.default.copyItem(at: u, to: to)
                        guard (try? to.resourceValues(forKeys: [.isDirectoryKey]).isDirectory) == true else { return [thing(to)] }
                        var all: [Thing] = []
                        let top = to.deletingLastPathComponent().resolvingSymlinksInPath().path(percentEncoded: false)
                        for case let f as URL in FileManager.default.enumerator(at: to, includingPropertiesForKeys: [.isRegularFileKey], options: .skipsHiddenFiles) ?? .init() where (try? f.resourceValues(forKeys: [.isRegularFileKey]).isRegularFile) == true {
                            let up = f.deletingLastPathComponent().resolvingSymlinksInPath().path(percentEncoded: false)
                            all.append(thing(f, folder: up.dropFirst(top.count).trimmingCharacters(in: CharacterSet(charactersIn: "/"))))
                        }
                        return all
                    })
                }
            }
        } catch { // a screenshot, for one, has no file
            let d: Data = try await withCheckedThrowingContinuation { c in _ = p.loadDataRepresentation(forTypeIdentifier: type.identifier) { d, e in c.resume(with: Result { if let d { return d }; throw e ?? Trouble(code: "trouble") }) } }
            let to = try Scratch.room(whole(name, "", type))
            try d.write(to: to)
            return [thing(to)]
        }
    }
    nonisolated static func whole(_ suggested: String?, _ file: String, _ type: UTType) -> String {
        guard var n = suggested, !n.isEmpty else { return file.isEmpty ? "From another app\(type.preferredFilenameExtension.map { ".\($0)" } ?? "")" : file }
        let end = (file as NSString).pathExtension.isEmpty ? type.preferredFilenameExtension ?? "" : (file as NSString).pathExtension
        if !end.isEmpty, Kind.ending(n) != end.lowercased(), UTType(filenameExtension: Kind.ending(n))?.conforms(to: type) != true { n += ".\(end)" }
        return n
    }

    func go() {
        guard let account, let server = Server(account) else { return stage = .bad("You were signed out. Open Attic and sign in again.") }
        Accounts.defaults.set(try? JSONEncoder().encode(place), forKey: slot)
        stage = .running
        running = Task {
            do {
                for t in things where !t.done {
                    // never over something that is there: two things with one name both stay
                    _ = try await server.upload(t.file, as: t.name, to: place, how: "both", folder: t.folder) { n in Task { @MainActor in self.set(t.id) { $0.sent = min(max($0.sent, n), $0.size) } } }
                    set(t.id) { $0.done = true }
                    try? FileManager.default.removeItem(at: t.file)
                }
                stage = .done
            } catch { if !Task.isCancelled { stage = .bad(Trouble.of(error).code == "signin" ? "You were signed out. Open Attic and sign in again." : Trouble.of(error).localizedDescription) } }
        }
    }
    /// A short link to the address, copied right away.
    func shorten() {
        guard let account, let server = Server(account), let address else { return }
        stage = .running
        running = Task {
            do {
                let m: ShortMade = try await server.send("POST", "/api/shorts", ShortSaid(url: address.absoluteString, title: things.first.map { String($0.name.dropLast(3)) } ?? ""))
                UIPasteboard.general.string = m.link
                short = m.link.replacing(/^https?:\/\//, with: "")
                stage = .done
            } catch { if !Task.isCancelled { stage = .bad(Trouble.of(error).localizedDescription) } }
        }
    }
    private func set(_ id: UUID, _ f: (inout Thing) -> Void) { if let i = things.firstIndex(where: { $0.id == id }) { f(&things[i]) } }
    func stop() { running?.cancel(); for t in things { try? FileManager.default.removeItem(at: t.file) } }
}

struct ShareSheet: View {
    @Bindable var box: Incoming
    let end: @MainActor () -> Void
    @State private var open = !Owner.asked
    @State private var choosing = false
    var body: some View {
        NavigationStack {
            Group { if !open { closed } else if box.account == nil { note("person.crop.circle", "Sign in first", "Open Attic and connect it to your server. Then this works from every app.") } else { form } }
                .frame(maxWidth: .infinity, maxHeight: .infinity).background(Color.canvas.ignoresSafeArea())
                .navigationTitle("Put into Attic").navigationBarTitleDisplayMode(.inline)
                .toolbar { ToolbarItem(placement: .cancellationAction) { if box.stage != .done { Button(box.stage == .running ? "Stop" : "Cancel", action: end) } } }
        }
    }
    private var closed: some View { VStack { note("lock", "Attic is locked", ""); Button("Unlock") { Task { await unlock() } }.buttonStyle(PrimaryPill()) }.task { await unlock() } }
    private func unlock() async { if await Owner.ask("Open Attic") { open = true } }
    private func note(_ symbol: String, _ title: String, _ text: String) -> some View {
        VStack(spacing: 10) {
            Image(systemName: symbol).font(.system(size: 34, weight: .medium)).foregroundStyle(Color.accentText).frame(width: 76, height: 76).background(Circle().fill(Color.accent.opacity(0.12)))
            Text(title).font(.jakarta(19, .heavy)).foregroundStyle(Color.strong)
            if !text.isEmpty { Text(text).font(.jakarta(14.5)).foregroundStyle(Color.muted) }
        }.multilineTextAlignment(.center).padding(28)
    }
    private var form: some View {
        List {
            Section {
                ForEach(box.things) { t in
                    HStack(spacing: 13) {
                        KindTile(kind: box.pages ? .page : Kind(name: t.name))
                        VStack(alignment: .leading, spacing: 2) { Text(box.pages ? String(t.name.dropLast(3)) : t.name).font(.jakarta(15, .semibold)).foregroundStyle(Color.strong).lineLimit(2).truncationMode(.middle); Text(box.pages ? "A page in your documents" : [t.folder ?? "", Say.size(t.size)].filter { !$0.isEmpty }.joined(separator: " · ")).font(.jakarta(12.5)).foregroundStyle(Color.muted).lineLimit(1) }
                        Spacer()
                        if t.done { Image(systemName: "checkmark").foregroundStyle(Color.good).accessibilityLabel("There") }
                    }
                }.onDelete(perform: box.stage == .choosing && box.things.count > 1 ? { box.things.remove(atOffsets: $0) } : nil)
                if box.preparing > 0 { HStack(spacing: 13) { ProgressView().frame(width: 40, height: 40); Text("Getting \(Say.many(box.preparing, "thing")) ready …").foregroundStyle(Color.muted) } }
                if box.missed > 0 { Text("\(Say.many(box.missed, "thing")) can’t be read by other apps.").font(.jakarta(13)).foregroundStyle(Color.bad) }
            }.listRowBackground(Color.panel).listRowSeparatorTint(Color.line)
            Section {
                if Accounts.all.count > 1 { Picker("Attic", selection: $box.account) { ForEach(Accounts.all) { Text("\($0.person), \($0.host)").tag(Optional($0)) } }.font(.jakarta(15, .semibold)) }
                Button { choosing = true } label: {
                    HStack(spacing: 13) {
                        FolderTile()
                        VStack(alignment: .leading, spacing: 2) { Text(box.place.name).font(.jakarta(15, .semibold)).foregroundStyle(Color.strong); if !box.place.path.isEmpty { Text(Item(space: box.place.space, path: box.place.path, name: "").whereabouts).font(.jakarta(12.5)).foregroundStyle(Color.muted).lineLimit(1).truncationMode(.head) } }
                        Spacer()
                        Text("Change").font(.jakarta(13.5, .semibold)).foregroundStyle(Color.accentText)
                    }.contentShape(Rectangle())
                }.buttonStyle(.plain).accessibilityLabel("Where to: \(box.place.name)")
            } header: { Text("Where to").font(.jakarta(13, .bold)).foregroundStyle(Color.muted).textCase(nil) }.listRowBackground(Color.panel).disabled(box.stage != .choosing)
        }
        .canvas()
        .safeAreaInset(edge: .bottom) { foot.frame(maxWidth: .infinity).padding(16).background(.bar) }
        .sheet(isPresented: $choosing) { PickFolder(title: "Where to?", yes: "Here", from: box.place) { box.place = $0 }.environment(\.server, Server(box.account)).tint(Color.accentText) }
        .onChange(of: box.stage) { if box.stage == .done { Task { try? await Task.sleep(for: .seconds(box.short == nil ? 1.1 : 2.2)); end() } } }
    }
    @ViewBuilder private var foot: some View {
        switch box.stage {
        case .choosing: VStack(spacing: 10) {
            Button { box.go() } label: { Text("Put \(box.things.count == 1 ? "it" : "them") there").frame(maxWidth: .infinity) }.buttonStyle(PrimaryPill()).disabled(box.things.isEmpty || box.preparing > 0).opacity(box.things.isEmpty || box.preparing > 0 ? 0.5 : 1)
            if box.address != nil { Button { box.shorten() } label: { Label("Make a short link", systemImage: "link").frame(maxWidth: .infinity) }.buttonStyle(GlassPill()) }
        }
        case .running:
            VStack(alignment: .leading, spacing: 8) {
                HStack { Text(box.things.count == 1 ? "On its way" : "\(min(box.things.count, box.things.filter(\.done).count + 1)) of \(box.things.count) on its way").font(.jakarta(14, .bold)).foregroundStyle(Color.strong); Spacer(); Text("\(Int(box.part * 100)) %").font(.jakarta(13, .semibold)).monospacedDigit().foregroundStyle(Color.muted) }
                GradientBar(value: box.part)
            }
        case .done where box.short != nil: VStack(spacing: 4) { Label("The short link is copied", systemImage: "checkmark.circle.fill").font(.jakarta(16, .bold)).foregroundStyle(Color.good); Text(box.short ?? "").font(.jakarta(14, .semibold)).foregroundStyle(Color.strong) }.frame(minHeight: 48)
        case .done: Label(box.things.count == 1 ? "It’s in your attic" : "They are in your attic", systemImage: "checkmark.circle.fill").font(.jakarta(16, .bold)).foregroundStyle(Color.good).frame(minHeight: 48)
        case .bad(let w): VStack(spacing: 10) { Text(w).foregroundStyle(Color.bad).multilineTextAlignment(.center); Button { box.go() } label: { Text("Try again").frame(maxWidth: .infinity) }.buttonStyle(PrimaryPill()) }
        }
    }
}
