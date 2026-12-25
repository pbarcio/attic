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
    var kind: Kind? // nil: SFTP with a key, from before there was anything else
    var login: Login?
    enum Kind: String, Codable { case smb, sftp; var port: Int { self == .smb ? 445 : 22 } }
    enum Login: String, Codable { case password, key, guest }

    var over: Kind { kind ?? .sftp }
    var by: Login { login ?? .key }
    var place: String {
        let p = port == over.port ? "" : ":\(port)"
        return over == .smb ? "smb://\(host)\(p) · \(by == .guest ? "as a guest" : user)" : "\(user)@\(host)\(p)"
    }
    /// What somebody types or pastes: 192.168.1.10, smb://sam@nas/Media, \\\\nas\\Media, sftp://sam@nas:2222. nil: that is none.
    mutating func read(_ typed: String) -> Bool {
        var t = typed.trimmingCharacters(in: .whitespacesAndNewlines)
        if t.hasPrefix(#"\\"#) { t = "smb://" + t.dropFirst(2).replacingOccurrences(of: #"\"#, with: "/"); kind = .smb }
        if let r = t.range(of: "://") {
            switch t[..<r.lowerBound].lowercased() { case "smb", "cifs": kind = .smb; case "sftp", "ssh": kind = .sftp; default: return false }
            t = String(t[r.upperBound...])
        }
        if let i = t.firstIndex(of: "/") { let rest = t[t.index(after: i)...]; if !rest.isEmpty { dir = "/" + (rest.removingPercentEncoding ?? String(rest)) }; t = String(t[..<i]) }
        if let i = t.lastIndex(of: "@") { user = String(t[..<i]).removingPercentEncoding ?? ""; t = String(t[t.index(after: i)...]) }
        if t.hasPrefix("["), let i = t.firstIndex(of: "]") { // an address of version 6 has colons of its own
            if t[t.index(after: i)...].hasPrefix(":"), let p = Int(t[t.index(i, offsetBy: 2)...]) { port = p }
            t = String(t[t.index(after: t.startIndex)..<i])
        } else if t.filter({ $0 == ":" }).count == 1, let i = t.firstIndex(of: ":") { guard let p = Int(t[t.index(after: i)...]) else { return false }; port = p; t = String(t[..<i]) }
        host = t
        return !t.isEmpty && t.count < 256 && !t.contains { $0.isWhitespace || "\\?#%\"<>".contains($0) } && (1...65535).contains(port)
    }
    /// The password only ever goes to the server it was typed in for.
    func same(_ r: Remote) -> Bool { (over, by, host.lowercased(), port, user) == (r.over, r.by, r.host.lowercased(), r.port, r.user) }
}

/// The password for a server. It stays on this device, and comes out only after Face ID, Touch ID or the code.
enum RemotePassword {
    private static func name(_ id: UUID) -> String { "server-\(id.uuidString)-password" }
    static func set(_ s: String, _ id: UUID) throws { try Keychain.lock(Data(s.utf8), for: name(id)) }
    static func get(_ id: UUID, _ context: LAContext?) throws -> String {
        guard let d = Keychain.data(name(id), context), let s = String(data: d, encoding: .utf8) else { throw Trouble(code: "needpassword") }
        return s
    }
    static func remove(_ id: UUID) { Keychain.remove(name(id)) }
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
    private(set) var open: [UUID: any FarSide] = [:]
    /// Face ID of a moment ago still counts: nobody wants to be asked again right after "Yes, that's my server"
    @ObservationIgnored private var opened: [UUID: (by: LAContext, at: Date)] = [:]
    init() { list = UserDefaults.standard.data(forKey: "servers").flatMap { try? JSONDecoder().decode([Remote].self, from: $0) } ?? [] }
    subscript(_ id: UUID) -> Remote? { list.first { $0.id == id } }
    func set(_ r: Remote) { if let i = list.firstIndex(where: { $0.id == r.id }) { list[i] = r } else { list.append(r) } }
    func remove(_ r: Remote) { shut(r.id); RemoteKey.remove(r.id); RemotePassword.remove(r.id); list.removeAll { $0.id == r.id } }
    func shut(_ id: UUID) { opened[id] = nil; open.removeValue(forKey: id)?.close() }
    func shutAll() { opened = [:]; for id in open.keys { shut(id) } }

    private func face(_ r: Remote) async throws -> LAContext {
        var c = LAContext()
        if let o = opened[r.id], Date.now.timeIntervalSince(o.at) < 60 { c = o.by } else if c.canEvaluatePolicy(.deviceOwnerAuthentication, error: nil) {
            do { _ = try await c.evaluatePolicy(.deviceOwnerAuthentication, localizedReason: "Open \(r.name)") } catch { throw Trouble(code: "cancelled") }
            opened[r.id] = (c, .now)
        }
        return c
    }
    private func dial(_ r: Remote, _ password: String) async throws -> any FarSide {
        r.over == .smb ? try await SMB.open(host: r.host, port: r.port, user: r.by == .guest ? "" : r.user, password: password) : try await SFTP.open(host: r.host, port: r.port, user: r.user, by: .password(password), known: r.mark)
    }
    /// The connection; asks for Face ID when there is none yet.
    func session(_ id: UUID) async throws -> any FarSide {
        if let s = open[id], s.isOpen { return s }
        guard var r = self[id] else { throw Far.Wrong.gone }
        let c = try await face(r), s: any FarSide = switch r.by {
        case .key: try await SFTP.open(host: r.host, port: r.port, user: r.user, by: .key(try RemoteKey.get(id, c)), known: r.mark)
        case .password: try await dial(r, try RemotePassword.get(id, c))
        case .guest: try await dial(r, "")
        }
        open[id] = s
        r.used = .now
        if r.dir.isEmpty { r.dir = try await s.home() }
        set(r)
        return s
    }
    /// Connects with what was just typed in, and only keeps it if that works. password nil: the one from before.
    func connect(_ new: Remote, _ password: String?) async throws {
        var r = new, word = password ?? ""
        if r.by == .password, password == nil {
            guard let old = self[r.id], old.same(r) else { throw Trouble(code: "needpassword") }
            word = try RemotePassword.get(r.id, try await face(old))
        }
        let s = try await dial(r, word)
        do {
            let home = try await s.home()
            if r.dir.isEmpty { r.dir = home } else { _ = try await s.list(r.dir) }
            if r.by == .password { if password != nil { try RemotePassword.set(word, r.id) } } else { RemotePassword.remove(r.id) }
        } catch { s.close(); throw error }
        RemoteKey.remove(r.id)
        open.removeValue(forKey: r.id)?.close()
        open[r.id] = s
        r.used = .now
        set(r)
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
                    EmptyNote(symbol: "server.rack", title: "Grab a file from your server", text: "The app looks into the shared folders of a server, a NAS or a computer, or connects over SFTP, and copies files into Attic. It only reads.")
                    Button { add() } label: { Label("Connect to a server", systemImage: "plus") }.buttonStyle(PrimaryPill())
                }.frame(maxWidth: .infinity).listRowBackground(Color.clear)
            } else {
                Section {
                    ForEach(remotes.list) { r in
                        NavigationLink(value: Route.remote(r.id, "")) {
                            HStack(spacing: 13) {
                                Image(systemName: "server.rack").font(.system(size: 16, weight: .medium)).foregroundStyle(.white).frame(width: 40, height: 40).background(RoundedRectangle(cornerRadius: 11, style: .continuous).fill(LinearGradient(colors: Kind.code.colors, startPoint: .topLeading, endPoint: .bottomTrailing)))
                                VStack(alignment: .leading, spacing: 2) { Text(r.name).font(.jakarta(15, .semibold)).foregroundStyle(Color.strong); Text(r.place).font(.jakarta(12.5)).foregroundStyle(Color.muted).lineLimit(1).truncationMode(.middle) }
                                Spacer()
                                if remotes.open[r.id]?.isOpen == true { Badge("Open", .good) } else if r.used == nil { Badge("New", .warn) }
                            }
                        }
                        .listRowBackground(Color.panel).listRowSeparatorTint(Color.line)
                        .contextMenu {
                            Button("Change", systemImage: "gearshape") { editing = r }
                            if r.by == .key { Button("Show the key", systemImage: "key") { key = r } }
                            if remotes.open[r.id] != nil { Button("Close it", systemImage: "lock") { remotes.shut(r.id) } }
                            Button("Remove", systemImage: "trash", role: .destructive) { asked = r }
                        }
                        .swipeActions { Button("Remove", systemImage: "trash", role: .destructive) { asked = r }; Button("Change", systemImage: "gearshape") { editing = r } }
                    }
                } footer: { DirectNote().padding(.top, 14) }
            }
        }
        .canvas().navigationTitle("Servers")
        .toolbar { if !remotes.list.isEmpty { ToolbarItem(placement: .primaryAction) { Button("Connect to a server", systemImage: "plus") { add() } } } }
        .sheet(item: $editing) { r in { let new = remotes[r.id] == nil; return RemoteEdit(remote: r, new: new) { if $0.by == .key { if new || r.by != .key { key = $0 } } else { model.go(.remote($0.id, "")) } } }() }
        .sheet(item: $key) { r in RemoteKeyView(remote: r) { model.go(.remote(r.id, "")) } }
        .confirmationDialog("Remove “\(asked?.name ?? "")”?", isPresented: Binding { asked != nil } set: { if !$0 { asked = nil } }, titleVisibility: .visible, presenting: asked) { r in Button("Remove it", role: .destructive) { remotes.remove(r) } } message: { r in Text(r.by == .key ? "The app forgets the server and its key. Nothing changes on the server itself; you can take the line out of authorized_keys there." : "The app forgets the server\(r.by == .password ? " and its password" : ""). Nothing changes on the server itself.") }
    }
    private func add() { editing = Remote(name: "", host: "", port: 445, user: "", kind: .smb, login: .password) }
}
struct Badge: View {
    let text: LocalizedStringKey, color: Color
    init(_ t: LocalizedStringKey, _ c: Color) { (text, color) = (t, c) }
    var body: some View { Text(text).font(.jakarta(11.5, .bold)).foregroundStyle(color).padding(.horizontal, 9).padding(.vertical, 4).background(Capsule().fill(color.opacity(0.14))) }
}
private struct DirectNote: View {
    var body: some View {
        Label { Text("This \(Door.device) connects directly. Passwords and keys never leave it.") } icon: { Image(systemName: "lock") }
            .font(.jakarta(13.5)).foregroundStyle(Color.soft).padding(14).frame(maxWidth: .infinity, alignment: .leading).background(RoundedRectangle(cornerRadius: 14, style: .continuous).fill(Color.accent.opacity(0.12))).listRowInsets(EdgeInsets())
    }
}

/// Asks what Apple's Files asks: the address, and who is coming. It connects at once, and only what works is kept.
struct RemoteEdit: View {
    @Environment(\.dismiss) private var dismiss
    @State var remote: Remote
    let new: Bool, why: String?, done: (Remote) -> Void
    init(remote: Remote, new: Bool, why: String? = nil, done: @escaping (Remote) -> Void) { _remote = State(initialValue: remote); _wrong = State(initialValue: why); _over = State(initialValue: remote.over); _by = State(initialValue: remote.by); (self.new, self.why, self.done) = (new, why, done) }
    @State private var over: Remote.Kind
    @State private var by: Remote.Login
    @State private var address = ""
    @State private var port = ""
    @State private var password = ""
    @State private var wrong: String?
    @State private var busy: Task<Void, Never>?
    @State private var stranger: Stranger?
    private struct Stranger: Identifiable { let id: String }
    private enum Field { case address, user, password }
    @FocusState private var focus: Field?
    private var asBefore: Bool { !new && remote.by == .password && by == .password && remote.over == over }

    var body: some View {
        NavigationStack {
            Form {
                if let wrong { Label(wrong, systemImage: "exclamationmark.triangle.fill").font(.jakarta(14, .semibold)).foregroundStyle(Color.bad).listRowBackground(Color.bad.opacity(0.12)) }
                Section {
                    TextField("192.168.1.10", text: $address).textContentType(.URL).keyboardType(.URL).focused($focus, equals: .address).submitLabel(.next).onSubmit { focus = .user }.accessibilityLabel("Address")
                } header: { head("Address") } footer: { if new { foot("As in Apple’s Files: 192.168.1.10, a name, or smb://nas") } }.listRowBackground(Color.panel)
                Section {
                    Picker("Connect over", selection: $over) { Text("Shared folders").tag(Remote.Kind.smb); Text("SFTP").tag(Remote.Kind.sftp) }.pickerStyle(.segmented)
                    Picker("Sign in with", selection: $by) {
                        Text(over == .smb ? "Name and password" : "Password").tag(Remote.Login.password)
                        if over == .smb { Text("Guest").tag(Remote.Login.guest) } else { Text("Key").tag(Remote.Login.key) }
                    }.pickerStyle(.segmented)
                    if by != .guest { TextField("Name", text: $remote.user).focused($focus, equals: .user).submitLabel(.next).onSubmit { focus = .password } }
                    if by == .password { SecureField(asBefore ? "Password: as it was" : "Password", text: $password).focused($focus, equals: .password).submitLabel(.go).onSubmit { save() } }
                } header: { head("Sign in") } footer: { foot(hint) }.listRowBackground(Color.panel)
                Section {
                    DisclosureGroup("More") {
                        TextField("Name in the list, such as Home server", text: $remote.name).textInputAutocapitalization(.sentences)
                        TextField(over == .smb ? "Folder to begin in (else all of them)" : "Folder to begin in (else where the login begins)", text: $remote.dir)
                        TextField("Port (else \(String(over.port)))", text: $port).keyboardType(.numberPad)
                    }.tint(Color.accentText)
                }.listRowBackground(Color.panel)
            }
            .font(.jakarta(15)).autocorrectionDisabled().textInputAutocapitalization(.never).disabled(busy != nil).canvas().navigationTitle(new ? "Connect to a server" : remote.name).navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) { Button("Cancel") { busy?.cancel(); dismiss() } }
                ToolbarItem(placement: .confirmationAction) { if busy != nil { ProgressView() } else { Button(by == .key ? "Go on" : "Connect") { save() }.disabled(address.trimmingCharacters(in: .whitespaces).isEmpty) } }
            }
            .sheet(item: $stranger) { m in FingerprintView(host: remote.host, port: remote.port, known: new ? "" : remote.mark, mark: m.id) { remote.mark = m.id; stranger = nil; save() } }
        }
        .onAppear {
            address = remote.host
            if remote.port != remote.over.port { port = String(remote.port) }
            if remote.dir == "/" { remote.dir = "" }
            if remote.name == remote.host { remote.name = "" }
            if new { focus = .address } else if why != nil { focus = .password }
        }
        .onChange(of: over) { by = over == .smb && by == .key || over == .sftp && by == .guest ? .password : by }
        .onChange(of: address) { // what is typed says which one is meant
            let a = address.lowercased()
            if a.hasPrefix("smb:") || a.hasPrefix(#"\\"#) { over = .smb } else if a.hasPrefix("sftp:") || a.hasPrefix("ssh:") { over = .sftp }
            var typed = Remote(name: "", host: "", user: "")
            if a.contains("@"), typed.read(address), !typed.user.isEmpty { remote.user = typed.user }
        }
        .interactiveDismissDisabled(busy != nil)
    }
    private func head(_ s: String) -> some View { Text(s).font(.jakarta(13, .bold)).foregroundStyle(Color.muted).textCase(nil) }
    private func foot(_ s: String) -> some View { Text(s).font(.jakarta(12.5)).foregroundStyle(Color.muted) }
    private var hint: String {
        switch (by, over) {
        case (.guest, _): "You see what the server shows to everybody in your network."
        case (.key, _): "The app makes a key, and you put a line with it on the server. Then no password is stored here."
        case (_, .smb): "The name and password of a user on that server. They stay on this \(Door.device), and the app only reads there."
        default: "The login you use for SSH. It stays on this \(Door.device), and the app only reads there."
        }
    }
    private func save() {
        guard busy == nil else { return }
        var r = remote
        (r.kind, r.login) = (over, by)
        r.port = port.isEmpty ? over.port : Int(port) ?? 0
        let typed = r.port
        let named = r.user
        guard r.read(address) else { wrong = "That address doesn’t work."; focus = .address; return }
        if r.kind != over { over = r.over; r.login = by } // it stood in the address
        if r.port == typed, port.isEmpty { r.port = r.over.port }
        if !named.isEmpty { r.user = named } // the field has the last word; what stood in the address is in it already
        if by == .guest { r.user = "" }
        r.user = r.user.trimmingCharacters(in: .whitespaces)
        r.dir = r.dir.trimmingCharacters(in: .whitespaces)
        if r.over == .smb, !r.dir.isEmpty, !r.dir.hasPrefix("/") { r.dir = "/" + r.dir }
        if r.name.isEmpty { r.name = r.host }
        if by != .guest, r.user.isEmpty { focus = .user; return }
        if remote.host.lowercased() != r.host.lowercased() || remote.port != r.port, remote.over == .sftp, !new { r.mark = "" } // another server has another fingerprint
        wrong = nil
        if by == .key {
            do { if new || remote.by != .key { try RemoteKey.make(r.id) }; RemotePassword.remove(r.id); Remotes.shared.shut(r.id); Remotes.shared.set(r); dismiss(); done(r) } catch { wrong = error.localizedDescription }
            return
        }
        if password.isEmpty, !(Remotes.shared[r.id].map { $0.same(r) } ?? false), by == .password { wrong = Trouble(code: "needpassword").localizedDescription; focus = .password; return }
        busy = Task {
            defer { busy = nil }
            do {
                try await Remotes.shared.connect(r, password.isEmpty ? nil : password)
                if !password.isEmpty { (password, focus) = ("", nil); try? await Task.sleep(for: .milliseconds(120)) } // it is kept already; iOS would ask to keep it once more
                dismiss()
                done(r)
            } catch Far.Wrong.stranger(let mark) { (remote, address, port) = (r, r.host, r.port == r.over.port ? "" : String(r.port)); stranger = Stranger(id: mark) } catch {
                if error is CancellationError || Trouble.of(error).code == "cancelled" { return }
                wrong = error.localizedDescription
                if error as? Far.Wrong == .badLogin { focus = .password }
            }
        }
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
    @State private var items: [Far.Entry]?
    @State private var wrong: String?
    @State private var stranger: String?
    @State private var showKey = false
    @State private var signIn = false
    @State private var editing: Remote?
    @State private var busy: [String: Double] = [:]
    @State private var copying: Far.Entry?
    @State private var tasks: [String: Task<Void, Never>] = [:]
    private var here: String { path.isEmpty ? remotes[id]?.dir ?? "" : path }
    var body: some View {
        List {
            if let items {
                if items.isEmpty { Text("Nothing in here").foregroundStyle(Color.muted).listRowBackground(Color.panel) }
                Section { ForEach(items, id: \.name) { row($0) } } header: { if path.isEmpty { HStack(spacing: 8) { Badge("Connected", .good); Badge("Read only", .accentText) }.textCase(nil).padding(.bottom, 6) } }
            } else if let wrong {
                EmptyNote(symbol: "server.rack", title: wrong, again: { Task { await load() } }).listRowBackground(Color.clear)
                if signIn, let r = remotes[id] { Button("Sign in there") { editing = r }.buttonStyle(GlassPill()).frame(maxWidth: .infinity).listRowBackground(Color.clear) }
                if showKey { Button("Show the key again") { keyShown = true }.buttonStyle(GlassPill()).frame(maxWidth: .infinity).listRowBackground(Color.clear) }
            } else { ProgressView().frame(maxWidth: .infinity).listRowBackground(Color.clear) }
        }
        .canvas().navigationTitle(path.isEmpty ? remotes[id]?.name ?? "" : (path as NSString).lastPathComponent).navigationBarTitleDisplayMode(path.isEmpty ? .large : .inline)
        .refreshable { await load() }.task { if items == nil { await load() } }
        .toolbar { if path.isEmpty, items != nil { ToolbarItem(placement: .primaryAction) { Button("Close it", systemImage: "lock") { remotes.shut(id); model.paths[model.tab] = [] } } } }
        .sheet(item: $editing) { r in { var n = r; if n.by == .guest { n.login = .password }; return RemoteEdit(remote: n, new: false) { _ in Task { await load() } } }() }
        .sheet(isPresented: $keyShown) { if let r = remotes[id] { RemoteKeyView(remote: r) { Task { await load() } } } }
        .sheet(item: Binding { stranger.map(Mark.init) } set: { stranger = $0?.id }) { m in
            FingerprintView(host: remotes[id]?.host ?? "", port: remotes[id]?.port ?? 22, known: remotes[id]?.mark ?? "", mark: m.id) { stranger = nil; if var r = remotes[id] { r.mark = m.id; remotes.set(r) }; Task { await load() } }
        }
        .sheet(isPresented: Binding { copying != nil } set: { if !$0 { copying = nil } }) { if let e = copying { PickFolder(title: "Copy into Attic", yes: "Copy it here") { to in get(e) { u in model.uploads.add([.init(file: u, name: e.name, ours: true)], to: to) } } } }
    }
    @State private var keyShown = false
    private struct Mark: Identifiable { let id: String }

    @ViewBuilder private func row(_ e: Far.Entry) -> some View {
        let i = Item(space: "far", path: e.name, name: e.name, folder: e.folder, size: e.size, time: e.time)
        Group {
            if e.folder { NavigationLink(value: Route.remote(id, Far.join(here, e.name))) { ItemRow(item: i, far: true) } } else {
                HStack(spacing: 4) {
                    Button { look(e) } label: { ItemRow(item: i, said: busy[e.name].map { "\(Int($0 * 100)) % of \(Say.size(e.size))" }, far: true) }.buttonStyle(.plain)
                    if busy[e.name] != nil { Button { tasks[e.name]?.cancel() } label: { Badge("Stop", .accentText) }.buttonStyle(.plain) } else {
                        Menu { actions(e) } label: { Image(systemName: "ellipsis").foregroundStyle(Color.muted).frame(width: 36, height: 40).contentShape(Rectangle()) }.accessibilityLabel("What to do with \(e.name)")
                    }
                }.contextMenu { actions(e) }
            }
        }.listRowBackground(Color.panel).listRowSeparatorTint(Color.line)
    }
    @ViewBuilder private func actions(_ e: Far.Entry) -> some View {
        Button("Copy into Attic", systemImage: "tray.and.arrow.down") { copying = e }
        Button("Look at it", systemImage: "eye") { look(e) }
        Button("Send a copy", systemImage: "square.and.arrow.up") { get(e) { u in
            guard let top = Front.window?.rootViewController else { return Scratch.clear(u) }
            let s = UIActivityViewController(activityItems: [u], applicationActivities: nil)
            s.completionWithItemsHandler = { _, _, _, _ in Scratch.clear(u) }
            s.popoverPresentationController?.sourceView = top.view
            s.popoverPresentationController?.sourceRect = CGRect(x: top.view.bounds.midX, y: 90, width: 1, height: 1)
            top.present(s, animated: true)
        } }
    }
    private func look(_ e: Far.Entry) { get(e) { model.viewing = Viewing(item: Item(space: "far", path: e.name, name: e.name, size: e.size, time: e.time), list: [], remote: $0) } }
    private func get(_ e: Far.Entry, then: @escaping @MainActor (URL) -> Void) {
        guard busy[e.name] == nil else { return }
        busy[e.name] = 0
        let path = Far.join(here, e.name)
        tasks[e.name] = Task {
            defer { busy[e.name] = nil; tasks[e.name] = nil }
            do {
                let s = try await remotes.session(id), to = try Scratch.room(e.name)
                do { try await s.fetch(path, to: to) { n in Task { @MainActor in if busy[e.name] != nil { busy[e.name] = min(1, Double(n) / Double(max(1, e.size))) } } } } catch { Scratch.clear(to); throw error }
                then(to)
            } catch { if !(error is CancellationError) { model.oops(error) } }
        }
    }
    private func load() async {
        do {
            let s = try await remotes.session(id)
            items = try await s.list(here)
            (wrong, showKey, signIn) = (nil, false, false)
        } catch Far.Wrong.stranger(let mark) { stranger = mark; wrong = remotes[id]?.mark.isEmpty == true ? "Not connected yet" : Far.Wrong.stranger("").localizedDescription } catch {
            if error is CancellationError { return }
            items = nil
            let w = error as? Far.Wrong, guest = remotes[id]?.by == .guest
            showKey = w == .noLogin
            signIn = w == .badLogin || w == .noGuest || w == .notAllowed && guest || Trouble.of(error).code == "needpassword"
            if w == .notAllowed, guest { wrong = "Guests can’t look in there. Somebody with a name and a password may be able to."; return }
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
