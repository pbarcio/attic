import CryptoKit
import LocalAuthentication
import NIOSSH
import SwiftUI

/// A server the phone connects to by itself, without Attic in between.
struct Remote: Codable, Identifiable, Hashable {
    var id = UUID()
    var name: String
    var host: String
    var port = 22
    var user: String
    var dir = ""
    var mark = ""
    var used: Date?
    var place: String { "\(user)@\(host)\(port == 22 ? "" : ":\(port)")" }
}

/// The key for a server. It is made in the Secure Enclave of this device where there is one: then not even the app can read it.
enum RemoteKey {
    private static func name(_ id: UUID) -> String { "server-\(id.uuidString)" }
    static func make(_ id: UUID) throws {
        if SecureEnclave.isAvailable {
            var flags: SecAccessControlCreateFlags = .privateKeyUsage
            if LAContext().canEvaluatePolicy(.deviceOwnerAuthentication, error: nil) { flags.insert(.userPresence) }
            if let c = SecAccessControlCreateWithFlags(nil, kSecAttrAccessibleWhenUnlockedThisDeviceOnly, flags, nil), let k = try? SecureEnclave.P256.Signing.PrivateKey(accessControl: c) { return try Keychain.set(Data([1]) + k.dataRepresentation, for: name(id)) }
        }
        try Keychain.set(Data([2]) + Curve25519.Signing.PrivateKey().rawRepresentation, for: name(id))
    }
    static func get(_ id: UUID, _ context: LAContext? = nil) throws -> NIOSSHPrivateKey {
        guard let d = Keychain.data(name(id)), let kind = d.first else { throw Trouble(code: "nokey") }
        return kind == 1 ? NIOSSHPrivateKey(secureEnclaveP256Key: try .init(dataRepresentation: d.dropFirst(), authenticationContext: context)) : NIOSSHPrivateKey(ed25519Key: try .init(rawRepresentation: d.dropFirst()))
    }
    static func remove(_ id: UUID) { Keychain.remove(name(id)) }
    /// What goes into authorized_keys. What stands in front makes the server allow nothing but reading, whoever has the key.
    static func line(_ id: UUID, alone: Bool = false) -> String {
        guard let k = try? get(id) else { return "" }
        return "\(alone ? "" : "restrict,command=\"internal-sftp -R\" ")\(String(openSSHPublicKey: k.publicKey)) attic-phone"
    }
}

@MainActor @Observable final class Remotes {
    static let shared = Remotes()
    var list: [Remote] { didSet { UserDefaults.standard.set(try? JSONEncoder().encode(list), forKey: "servers") } }
    private(set) var open: [UUID: SFTP] = [:]
    /// Face ID of a moment ago still counts: nobody wants to be asked again right after "Yes, that's my server"
    @ObservationIgnored private var opened: [UUID: (by: LAContext, at: Date)] = [:]
    init() { list = UserDefaults.standard.data(forKey: "servers").flatMap { try? JSONDecoder().decode([Remote].self, from: $0) } ?? [] }
    subscript(_ id: UUID) -> Remote? { list.first { $0.id == id } }
    func set(_ r: Remote) { if let i = list.firstIndex(where: { $0.id == r.id }) { list[i] = r } else { list.append(r) } }
    func remove(_ r: Remote) { shut(r.id); RemoteKey.remove(r.id); list.removeAll { $0.id == r.id } }
    func shut(_ id: UUID) { opened[id] = nil; open.removeValue(forKey: id)?.close() }
    func shutAll() { opened = [:]; for id in open.keys { shut(id) } }

    /// The connection; asks for Face ID when there is none yet.
    func session(_ id: UUID) async throws -> SFTP {
        if let s = open[id], s.isOpen { return s }
        guard var r = self[id] else { throw SFTP.Wrong.gone }
        var c = LAContext()
        if let o = opened[id], Date.now.timeIntervalSince(o.at) < 60 { c = o.by } else if c.canEvaluatePolicy(.deviceOwnerAuthentication, error: nil) {
            do { _ = try await c.evaluatePolicy(.deviceOwnerAuthentication, localizedReason: "Open \(r.name)") } catch { throw Trouble(code: "cancelled") }
            opened[id] = (c, .now)
        }
        let s = try await SFTP.open(host: r.host, port: r.port, user: r.user, key: try RemoteKey.get(id, c), known: r.mark)
        open[id] = s
        r.used = .now
        if r.dir.isEmpty { r.dir = try await s.home() }
        set(r)
        return s
    }
}

struct RemotesView: View {
    @Environment(AppModel.self) private var model
    @State private var remotes = Remotes.shared
    @State private var editing: Remote?
    @State private var key: Remote?
    @State private var asked: Remote?
    var body: some View {
        List {
            if remotes.list.isEmpty {
                VStack(spacing: 4) {
                    EmptyNote(symbol: "server.rack", title: "Grab a file from your server", text: "The app looks into another server over SFTP, shows what is there, and copies files into Attic. It only reads.")
                    Button { add() } label: { Label("Add server", systemImage: "plus") }.buttonStyle(PrimaryPill())
                }.frame(maxWidth: .infinity).listRowBackground(Color.clear)
            } else {
                Section {
                    ForEach(remotes.list) { r in
                        NavigationLink(value: Route.remote(r.id, "")) {
                            HStack(spacing: 13) {
                                Image(systemName: "server.rack").font(.system(size: 16, weight: .medium)).foregroundStyle(.white).frame(width: 40, height: 40).background(RoundedRectangle(cornerRadius: 11, style: .continuous).fill(LinearGradient(colors: Kind.code.colors, startPoint: .topLeading, endPoint: .bottomTrailing)))
                                VStack(alignment: .leading, spacing: 2) { Text(r.name).font(.jakarta(15, .semibold)).foregroundStyle(Color.strong); Text(r.place).font(.jakarta(12.5)).foregroundStyle(Color.muted).lineLimit(1).truncationMode(.middle) }
                                Spacer()
                                if remotes.open[r.id]?.isOpen == true { Badge("Open", .good) } else if r.mark.isEmpty { Badge("New", .warn) }
                            }
                        }
                        .listRowBackground(Color.panel).listRowSeparatorTint(Color.line)
                        .contextMenu {
                            Button("Change", systemImage: "gearshape") { editing = r }
                            Button("Show the key", systemImage: "key") { key = r }
                            if remotes.open[r.id] != nil { Button("Close it", systemImage: "lock") { remotes.shut(r.id) } }
                            Button("Remove", systemImage: "trash", role: .destructive) { asked = r }
                        }
                        .swipeActions { Button("Remove", systemImage: "trash", role: .destructive) { asked = r }; Button("Change", systemImage: "gearshape") { editing = r } }
                    }
                } footer: { DirectNote().padding(.top, 14) }
            }
        }
        .canvas().navigationTitle("Servers")
        .toolbar { if !remotes.list.isEmpty { ToolbarItem(placement: .primaryAction) { Button("Add server", systemImage: "plus") { add() } } } }
        .sheet(item: $editing) { r in { let new = remotes[r.id] == nil; return RemoteEdit(remote: r, new: new) { remotes.shut($0.id); remotes.set($0); if new { key = $0 } } }() }
        .sheet(item: $key) { r in RemoteKeyView(remote: r) { model.go(.remote(r.id, "")) } }
        .confirmationDialog("Remove “\(asked?.name ?? "")”?", isPresented: Binding { asked != nil } set: { if !$0 { asked = nil } }, titleVisibility: .visible, presenting: asked) { r in Button("Remove it", role: .destructive) { remotes.remove(r) } } message: { _ in Text("The app forgets the server and its key. Nothing changes on the server itself; you can take the line out of authorized_keys there.") }
    }
    private func add() { editing = Remote(name: "", host: "", user: "") }
}
struct Badge: View {
    let text: LocalizedStringKey, color: Color
    init(_ t: LocalizedStringKey, _ c: Color) { (text, color) = (t, c) }
    var body: some View { Text(text).font(.jakarta(11.5, .bold)).foregroundStyle(color).padding(.horizontal, 9).padding(.vertical, 4).background(Capsule().fill(color.opacity(0.14))) }
}
private struct DirectNote: View {
    var body: some View {
        Label { Text("This \(Door.device) connects directly. The key never leaves it.") } icon: { Image(systemName: "lock") }
            .font(.jakarta(13.5)).foregroundStyle(Color.soft).padding(14).frame(maxWidth: .infinity, alignment: .leading).background(RoundedRectangle(cornerRadius: 14, style: .continuous).fill(Color.accent.opacity(0.12))).listRowInsets(EdgeInsets())
    }
}

private struct RemoteEdit: View {
    @Environment(\.dismiss) private var dismiss
    @State var remote: Remote
    let new: Bool
    let done: (Remote) -> Void
    init(remote: Remote, new: Bool, done: @escaping (Remote) -> Void) { _remote = State(initialValue: remote); (self.new, self.done) = (new, done) }
    @State private var port = ""
    @State private var wrong: String?
    var body: some View {
        NavigationStack {
            Form {
                Section {
                    TextField("Address: 192.168.1.10 or a name", text: $remote.host).textContentType(.URL).keyboardType(.URL)
                    TextField("Port (else 22)", text: $port).keyboardType(.numberPad)
                    TextField("Login", text: $remote.user).textContentType(.username)
                } footer: { Text("Every server with SSH has SFTP. The app only ever reads there.").font(.jakarta(12.5)) }.listRowBackground(Color.panel)
                Section { TextField("Name, such as Home server", text: $remote.name).textInputAutocapitalization(.sentences); TextField("Folder to begin in (else where the login begins)", text: $remote.dir) }.listRowBackground(Color.panel)
                if let wrong { Text(wrong).foregroundStyle(Color.bad).listRowBackground(Color.panel) }
            }
            .font(.jakarta(15)).autocorrectionDisabled().textInputAutocapitalization(.never).canvas().navigationTitle(new ? "Add a server" : remote.name).navigationBarTitleDisplayMode(.inline)
            .toolbar { ToolbarItem(placement: .cancellationAction) { Button("Cancel") { dismiss() } }; ToolbarItem(placement: .confirmationAction) { Button(new ? "Go on" : "Save") { save() }.disabled(remote.host.isEmpty || remote.user.isEmpty) } }
        }
        .onAppear { if port.isEmpty, remote.port != 22 { port = String(remote.port) } }
    }
    private func save() {
        var r = remote
        r.host = r.host.trimmingCharacters(in: .whitespaces)
        r.user = r.user.trimmingCharacters(in: .whitespaces)
        if r.name.isEmpty { r.name = r.host }
        r.port = Int(port) ?? 22
        guard (1...65535).contains(r.port), !r.host.contains("/") else { wrong = "That address doesn’t work."; return }
        do { if new { try RemoteKey.make(r.id) }; dismiss(); done(r) } catch { wrong = error.localizedDescription }
    }
}

private struct RemoteKeyView: View {
    @Environment(AppModel.self) private var model
    @Environment(\.dismiss) private var dismiss
    let remote: Remote
    let connect: () -> Void
    @State private var alone = false
    var body: some View {
        NavigationStack {
            ScrollView {
                VStack(alignment: .leading, spacing: 16) {
                    Text("The app has made a key for this server. Add this line at the end of the file ~/.ssh/authorized_keys of “\(remote.user)” on \(remote.host):")
                    let line = RemoteKey.line(remote.id, alone: alone)
                    Text(line).font(.system(size: 12.5, design: .monospaced)).foregroundStyle(Color.strong).textSelection(.enabled).padding(14).frame(maxWidth: .infinity, alignment: .leading).card(12)
                    HStack { Button { UIPasteboard.general.string = line; model.toast("Copied") } label: { Label("Copy", systemImage: "doc.on.doc").frame(maxWidth: .infinity) }.buttonStyle(GlassPill()); ShareLink(item: line) { Label("Send it", systemImage: "square.and.arrow.up").frame(maxWidth: .infinity) }.buttonStyle(GlassPill()) }
                    Text(alone ? "With the key alone the server allows everything the login may do. The app still only reads." : "With this line the server itself allows nothing but reading files with this key: no commands, no changes. The other half never leaves this \(Door.device).").font(.jakarta(13.5)).foregroundStyle(Color.muted)
                    Toggle("The server doesn’t know what is in front of the key (small routers, some NAS systems)", isOn: $alone).font(.jakarta(13.5)).tint(Color.accent)
                    Text("With this key the app can read whatever this login can read. If you only want to reach some folders, make a user on the server that may read just those. Don’t use root if you can avoid it.").font(.jakarta(13.5)).foregroundStyle(Color.muted)
                    Button { dismiss(); connect() } label: { Text("It’s there. Connect").frame(maxWidth: .infinity) }.buttonStyle(PrimaryPill())
                }.padding(22)
            }
            .canvas().navigationTitle("Put the key on the server").navigationBarTitleDisplayMode(.inline).toolbar { ToolbarItem(placement: .cancellationAction) { Button("Later") { dismiss() } } }
        }
    }
}

struct RemoteFolder: View {
    @Environment(AppModel.self) private var model
    let id: UUID, path: String
    @State private var remotes = Remotes.shared
    @State private var items: [SFTP.Entry]?
    @State private var wrong: String?
    @State private var stranger: String?
    @State private var showKey = false
    @State private var busy: [String: Double] = [:]
    @State private var copying: SFTP.Entry?
    @State private var tasks: [String: Task<Void, Never>] = [:]
    private var here: String { path.isEmpty ? remotes[id]?.dir ?? "" : path }
    var body: some View {
        List {
            if let items {
                if items.isEmpty { Text("Nothing in here").foregroundStyle(Color.muted).listRowBackground(Color.panel) }
                Section { ForEach(items, id: \.name) { row($0) } } header: { if path.isEmpty { HStack(spacing: 8) { Badge("SFTP connected", .good); Badge("Read only", .accentText) }.textCase(nil).padding(.bottom, 6) } }
            } else if let wrong {
                EmptyNote(symbol: "server.rack", title: wrong, again: { Task { await load() } }).listRowBackground(Color.clear)
                if showKey { Button("Show the key again") { keyShown = true }.buttonStyle(GlassPill()).frame(maxWidth: .infinity).listRowBackground(Color.clear) }
            } else { ProgressView().frame(maxWidth: .infinity).listRowBackground(Color.clear) }
        }
        .canvas().navigationTitle(path.isEmpty ? remotes[id]?.name ?? "" : (path as NSString).lastPathComponent).navigationBarTitleDisplayMode(path.isEmpty ? .large : .inline)
        .refreshable { await load() }.task { if items == nil { await load() } }
        .toolbar { if path.isEmpty, items != nil { ToolbarItem(placement: .primaryAction) { Button("Close it", systemImage: "lock") { remotes.shut(id); model.paths[model.tab] = [] } } } }
        .sheet(isPresented: $keyShown) { if let r = remotes[id] { RemoteKeyView(remote: r) { Task { await load() } } } }
        .sheet(item: Binding { stranger.map(Mark.init) } set: { stranger = $0?.id }) { m in
            FingerprintView(host: remotes[id]?.host ?? "", port: remotes[id]?.port ?? 22, known: remotes[id]?.mark ?? "", mark: m.id) { stranger = nil; if var r = remotes[id] { r.mark = m.id; remotes.set(r) }; Task { await load() } }
        }
        .sheet(isPresented: Binding { copying != nil } set: { if !$0 { copying = nil } }) { if let e = copying { PickFolder(title: "Copy into Attic", yes: "Copy it here") { to in get(e) { u in model.uploads.add([.init(file: u, name: e.name, ours: true)], to: to) } } } }
    }
    @State private var keyShown = false
    private struct Mark: Identifiable { let id: String }

    @ViewBuilder private func row(_ e: SFTP.Entry) -> some View {
        let i = Item(space: "far", path: e.name, name: e.name, folder: e.folder, size: e.size, time: e.time)
        Group {
            if e.folder { NavigationLink(value: Route.remote(id, SFTP.join(here, e.name))) { ItemRow(item: i, far: true) } } else {
                HStack(spacing: 4) {
                    Button { look(e) } label: { ItemRow(item: i, said: busy[e.name].map { "\(Int($0 * 100)) % of \(Say.size(e.size))" }, far: true) }.buttonStyle(.plain)
                    if busy[e.name] != nil { Button { tasks[e.name]?.cancel() } label: { Badge("Stop", .accentText) }.buttonStyle(.plain) } else {
                        Menu { actions(e) } label: { Image(systemName: "ellipsis").foregroundStyle(Color.muted).frame(width: 36, height: 40).contentShape(Rectangle()) }.accessibilityLabel("What to do with \(e.name)")
                    }
                }.contextMenu { actions(e) }
            }
        }.listRowBackground(Color.panel).listRowSeparatorTint(Color.line)
    }
    @ViewBuilder private func actions(_ e: SFTP.Entry) -> some View {
        Button("Copy into Attic", systemImage: "tray.and.arrow.down") { copying = e }
        Button("Look at it", systemImage: "eye") { look(e) }
        Button("Send a copy", systemImage: "square.and.arrow.up") { get(e) { u in
            guard let top = Front.window?.rootViewController else { return }
            let s = UIActivityViewController(activityItems: [u], applicationActivities: nil)
            s.popoverPresentationController?.sourceView = top.view
            s.popoverPresentationController?.sourceRect = CGRect(x: top.view.bounds.midX, y: 90, width: 1, height: 1)
            top.present(s, animated: true)
        } }
    }
    private func look(_ e: SFTP.Entry) { get(e) { model.viewing = Viewing(item: Item(space: "far", path: e.name, name: e.name, size: e.size, time: e.time), list: [], remote: $0) } }
    private func get(_ e: SFTP.Entry, then: @escaping @MainActor (URL) -> Void) {
        guard busy[e.name] == nil else { return }
        busy[e.name] = 0
        let path = SFTP.join(here, e.name)
        tasks[e.name] = Task {
            defer { busy[e.name] = nil; tasks[e.name] = nil }
            do {
                let s = try await remotes.session(id), to = try Scratch.room(e.name)
                do { try await s.fetch(path, to: to) { n in Task { @MainActor in if busy[e.name] != nil { busy[e.name] = min(1, Double(n) / Double(max(1, e.size))) } } } } catch { try? FileManager.default.removeItem(at: to.deletingLastPathComponent()); throw error }
                then(to)
            } catch { if !(error is CancellationError) { model.oops(error) } }
        }
    }
    private func load() async {
        do {
            let s = try await remotes.session(id)
            items = try await s.list(here)
            (wrong, showKey) = (nil, false)
        } catch SFTP.Wrong.stranger(let mark) { stranger = mark; wrong = remotes[id]?.mark.isEmpty == true ? "Not connected yet" : SFTP.Wrong.stranger("").localizedDescription } catch {
            if error is CancellationError { return }
            items = nil
            showKey = error as? SFTP.Wrong == .noLogin
            wrong = Trouble.of(error).code == "cancelled" ? "It’s closed" : error.localizedDescription
        }
    }
}

private struct FingerprintView: View {
    @Environment(\.dismiss) private var dismiss
    let host: String, port: Int, known: String, mark: String
    let yes: () -> Void
    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 14) {
                Text(known.isEmpty ? "Is this your server?" : "This is not the server it was").font(.jakarta(21, .heavy)).foregroundStyle(Color.strong)
                Text(known.isEmpty ? "\(host) answers with this fingerprint. If you want to be sure that nobody is in between, compare it with what the server says itself:" : "\(host) shows another fingerprint than before. If you have set the server up again, that is why. If you haven’t, somebody may be pretending to be your server: don’t go on.").foregroundStyle(known.isEmpty ? Color.soft : Color.bad)
                VStack(alignment: .leading, spacing: 8) {
                    if !known.isEmpty { Text("Before").font(.jakarta(12, .bold)).foregroundStyle(Color.muted); code(known); Text("Now").font(.jakarta(12, .bold)).foregroundStyle(Color.muted) }
                    code(mark)
                }.padding(14).frame(maxWidth: .infinity, alignment: .leading).card(12)
                Text("On the server:").font(.jakarta(13)).foregroundStyle(Color.muted)
                code("ssh-keyscan \(port == 22 ? "" : "-p \(port) ")localhost | ssh-keygen -lf -")
                Button(action: yes) { Text(known.isEmpty ? "Yes, that’s my server" : "I know why. Trust the new one").frame(maxWidth: .infinity) }.buttonStyle(PrimaryPill()).padding(.top, 8)
                Button { dismiss() } label: { Text("Stop").frame(maxWidth: .infinity) }.buttonStyle(GlassPill())
            }.padding(24)
        }.background(Color.canvas.ignoresSafeArea()).presentationDetents([.medium, .large])
    }
    private func code(_ s: String) -> some View { Text(s).font(.system(size: 13, design: .monospaced)).foregroundStyle(Color.strong).textSelection(.enabled) }
}
