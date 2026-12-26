import SwiftUI

/// Where a page of the app leads.
enum Route: Hashable {
    case folder(Place), page(Place), shares, trash, favorites, recent, kept, settings, versions(Item), keptIn(Item)
    case web(String, String) // a page of the website, and its title
    case remote(UUID, String) // a folder on a server the phone connects to itself
}
enum TabName: String, Hashable { case home, files, docs, servers, more }

@MainActor @Observable final class AppModel {
    private(set) var account: Account?
    private(set) var server: Server?
    var me: Me?
    var tab: TabName = .home
    var paths: [TabName: [Route]] = [:]
    /// Goes up when something has changed: what is on the screen reads its list again.
    private(set) var changes = 0
    var viewing: Viewing?
    var sharing: ShareDraft?
    var pairing: Pairing?
    var ended: String?
    /// The server didn't answer the last time
    var away = false
    let uploads = Uploads()
    let kept = Kept()
    @ObservationIgnored private let toaster = Toaster()
    @ObservationIgnored private var toastEnd: Task<Void, Never>?

    var appearance: Appearance { didSet { Accounts.defaults.set(appearance.rawValue, forKey: "appearance") } }

    init() {
        appearance = Accounts.defaults.string(forKey: "appearance").flatMap(Appearance.init) ?? .light
        #if DEBUG
        Debugging.start()
        if let t = UserDefaults.standard.string(forKey: "tab").flatMap(TabName.init) { tab = t }
        #endif
        use(Accounts.current)
        uploads.model = self
        kept.model = self
        Files.domains()
        uploads.goOn()
        #if DEBUG
        Task { Debugging.go(self) }
        #endif
    }

    func use(_ a: Account?) {
        account = a
        server = Server(a)
        if a != nil, server == nil { Accounts.remove(a!); account = nil } // the key is gone (another device's backup)
        Accounts.current = account
        me = nil
        away = false
        paths = [:]
        kept.use(server)
        Task { await refreshMe() }
    }
    func signedIn(_ a: Account, key: String) throws {
        for old in Accounts.all where old.address == a.address && old.person == a.person { Accounts.remove(old) } // once more to the same Attic
        try Accounts.add(a, key: key)
        ended = nil
        use(a)
        if let server { Task { await Presence.make(server) } }
        Files.domains()
        uploads.goOn()
    }
    /// tell: also the server, so that the key is worth nothing any more
    func signOut(_ a: Account, tell: Bool = true) async {
        if tell, let s = Server(a) { try? await s.tell("POST", "/api/signout") }
        if tell { uploads.forget(a) } else { uploads.park(a) }
        kept.forget(a)
        Last.forget()
        Accounts.remove(a)
        Files.domains()
        if account?.id == a.id { use(Accounts.current) }
    }

    func refreshMe() async {
        guard let server else { return }
        do {
            let m: Me = try await server.get("/api/me")
            guard server == self.server else { return }
            me = m
            if let i = Accounts.all.firstIndex(where: { $0.id == account?.id }), !m.name.isEmpty, Accounts.all[i].person != m.name { Accounts.all[i].person = m.name } // it can be changed on the page "Account"
        } catch { if Trouble.of(error).code == "signin" { oops(error) } }
    }
    func back() { changes += 1; Task { await refreshMe(); await kept.refresh() }; if let account { Files.changed(account) } }
    func changed() { changes += 1; Task { await refreshMe() }; if let account { Files.changed(account) } }

    // MARK: saying something

    func toast(_ text: String, bad: Bool = false, undo: (@MainActor () -> Void)? = nil) {
        toastEnd?.cancel()
        toaster.show(ToastView(text: text, bad: bad, undo: undo.map { f in { [weak self] in self?.toaster.hide(); f() } }).environment(\.colorScheme, .dark), said: text, above: uploads.jobs.isEmpty && uploads.preparing == 0 ? 66 : 130) // not over the uploads
        toastEnd = Task { try? await Task.sleep(for: .seconds(undo != nil || bad ? 7 : 3.5)); if !Task.isCancelled { toaster.hide() } }
    }
    func oops(_ e: Error) {
        let t = Trouble.of(e)
        if t.code == "cancelled" { return }
        if t.code == "signin", let a = account { // signed out from the website, or not used for half a year
            Task { await signOut(a, tell: false) }
            ended = "This device was signed out of \(a.host). Please sign in again."
            return
        }
        toast(e is Trouble || e is URLError ? t.localizedDescription : e.localizedDescription, bad: true)
    }
    /// For buttons: does it, and says when it didn't work.
    func act(_ f: @escaping @MainActor () async throws -> Void) { Task { do { try await f() } catch { oops(error) } } }

    // MARK: going somewhere

    func go(_ r: Route, in t: TabName? = nil) {
        let t = t ?? tab
        if t != tab { tab = t }
        paths[t, default: []].append(r)
    }
    func path(_ t: TabName) -> Binding<[Route]> { Binding { self.paths[t] ?? [] } set: { self.paths[t] = $0 } }

    /// Opens a thing: a folder or a page in the app, everything else in the viewer. list: what stands beside it.
    func open(_ i: Item, in list: [Item] = []) {
        if i.folder { go(.folder(i.place)) } else if i.isPage { go(.page(i.place)) } else {
            viewing = Viewing(item: i, list: list.filter { !$0.folder && !$0.isPage })
            if let server { Task { try? await server.tell("POST", "/api/opened", i.place) } }
        }
    }
    func opened(_ url: URL) {
        guard url.scheme == "attic", let c = URLComponents(url: url, resolvingAgainstBaseURL: false) else { return }
        if url.host() == "pair" { pairing = Pairing(c) }
    }
}

struct ToastView: View {
    let text: String, bad: Bool
    let undo: (() -> Void)?
    var body: some View {
        HStack(spacing: 14) {
            Text(text).font(.jakarta(14, .semibold)).foregroundStyle(.white).lineLimit(4).multilineTextAlignment(.leading).fixedSize(horizontal: false, vertical: true)
            if let undo { Button("Undo", action: undo).font(.jakarta(14, .bold)).foregroundStyle(Color(red: 165/255, green: 180/255, blue: 252/255)) }
        }
        .padding(.horizontal, 18).padding(.vertical, 13)
        .background(RoundedRectangle(cornerRadius: 14, style: .continuous).fill(bad ? Color(red: 153/255, green: 27/255, blue: 27/255) : Color(red: 11/255, green: 16/255, blue: 32/255)))
        .frame(maxWidth: min(520, (Front.window?.bounds.width ?? 390) - 32))
        .padding(6)
    }
}
