import SwiftUI
import WebKit

/// The pages, as a tree.
struct DocsView: View {
    @Environment(AppModel.self) private var model
    struct Entry: Decodable, Sendable { var space: String, path: String, folder: Bool?, beside: Bool?, icon: String?, time: Int64?, pos: Int64?, by: String?, look: Bool? }
    @MainActor final class Node: Identifiable { let id: String, space: String, key: String; var path: String?, icon = "", pos: Int64 = 0, by = "", look = false, kids: [Node] = []; init(_ s: String, _ k: String) { (space, key, id) = (s, k, "\(s)/\(k)") }; var title: String { (key as NSString).lastPathComponent } }
    @State private var roots: [Node]?
    @State private var wrong: String?
    @State private var open: Set<String> = Set(UserDefaults.standard.stringArray(forKey: "tree") ?? [])
    var body: some View {
        List {
            if let roots {
                if roots.allSatisfy(\.kids.isEmpty) { EmptyNote(symbol: "doc.text", title: "No pages yet", text: "Notes, plans, recipes: everything with more words than a file name.", again: nil).listRowBackground(Color.clear); Button { model.newPage() } label: { Label("Write the first one", systemImage: "square.and.pencil") }.buttonStyle(PrimaryPill()).frame(maxWidth: .infinity).listRowBackground(Color.clear) }
                ForEach(roots.filter { !$0.kids.isEmpty }) { r in Section { ForEach(shown(r, 0), id: \.0.id) { n, depth in row(n, depth) } } header: { Text(r.space == "mine" ? "My pages" : r.by.isEmpty ? "Shared" : "From \(r.by)").font(.jakarta(12.5, .bold)) } }
            } else if let wrong { EmptyNote(symbol: "wifi.exclamationmark", title: wrong, text: Away.hint, again: { Task { await load() } }).listRowBackground(Color.clear) } else { ProgressView().frame(maxWidth: .infinity).listRowBackground(Color.clear) }
        }
        .canvas().navigationTitle("Documents").refreshable { await load() }
        .toolbar { ToolbarItem(placement: .primaryAction) { Button("New page", systemImage: "square.and.pencil") { model.newPage() } } }
        .task(id: model.changes) { await load() }
        .onChange(of: open) { UserDefaults.standard.set(Array(open), forKey: "tree") }
    }
    private func shown(_ n: Node, _ depth: Int) -> [(Node, Int)] { n.kids.flatMap { k in [(k, depth)] + (open.contains(k.id) ? shown(k, depth + 1) : []) } }
    private func row(_ n: Node, _ depth: Int) -> some View {
        HStack(spacing: 10) {
            Button { if let p = n.path { model.go(.page(Place(space: n.space, path: p))) } else { flip(n) } } label: {
                HStack(spacing: 11) {
                    if n.icon.isEmpty { Image(systemName: n.path == nil ? "folder" : "doc.text").foregroundStyle(Color.accentText).frame(width: 24) } else { Text(n.icon).frame(width: 24) }
                    Text(n.title).font(.jakarta(15, .semibold)).foregroundStyle(Color.strong).lineLimit(2)
                    Spacer(minLength: 0)
                }.contentShape(Rectangle())
            }.buttonStyle(.plain)
            if !n.kids.isEmpty { Button { flip(n) } label: { Image(systemName: "chevron.right").font(.system(size: 13, weight: .bold)).foregroundStyle(Color.dim).rotationEffect(.degrees(open.contains(n.id) ? 90 : 0)).frame(width: 36, height: 34).contentShape(Rectangle()) }.buttonStyle(.plain).accessibilityLabel(open.contains(n.id) ? "Fold" : "Unfold") }
        }
        .padding(.leading, CGFloat(min(depth, 6)) * 18).listRowBackground(Color.panel).listRowSeparatorTint(Color.line)
        .contextMenu {
            if !n.look { Button("New page below it", systemImage: "square.and.pencil") { model.newPage(Place(space: n.space, path: n.key)) } }
            if let p = n.path, n.by.isEmpty { Button("Share", systemImage: "link") { model.sharing = ShareDraft(items: [Item(space: n.space, path: p, name: (p as NSString).lastPathComponent)]) } }
        }
    }
    private func flip(_ n: Node) { withAnimation(.snappy) { if open.remove(n.id) == nil { open.insert(n.id) } } }
    private func load() async {
        do { try await model.look("/api/pages", fresh: roots == nil) { (l: Items<Entry>) in show(l.items) } } catch { let t = Trouble.of(error); if t.code == "signin" { model.oops(error) } else if t.code != "cancelled" { wrong = t.localizedDescription } }
    }
    private func show(_ items: [Entry]) {
        var all: [String: Node] = [:]
        func at(_ space: String, _ key: String) -> Node { let id = "\(space)/\(key)"; if let n = all[id] { return n }; let n = Node(space, key); all[id] = n; return n }
        var tops = ["mine", "shared"].map { at($0, "Documents") }
        for i in items {
            let page = i.folder != true, n = at(i.space, page ? String(i.path.dropLast(3)) : i.path)
            if let p = i.pos { n.pos = p }
            if page { n.path = i.path; n.icon = i.icon ?? "" }
            if let by = i.by { // each thing somebody shares stands by itself, with whose it is above it
                (n.by, n.look) = (by, i.look ?? false)
                let top = at(i.space, "Documents")
                if top.by.isEmpty { top.by = by; tops.append(top) }
            }
        }
        for n in Array(all.values) where n.key != "Documents" {
            var k = n
            while true { // folders on the way that nobody named
                let up = (k.key as NSString).deletingLastPathComponent, had = all["\(k.space)/\(up)"] != nil, parent = at(k.space, up)
                if !parent.kids.contains(where: { $0 === k }) { parent.kids.append(k) }
                if had || up.isEmpty { break }
                k = parent
            }
        }
        for n in all.values { n.kids.sort { ($0.pos == 0 ? .max : $0.pos, $0.title.lowercased()) < ($1.pos == 0 ? .max : $1.pos, $1.title.lowercased()) } }
        roots = Array(tops.prefix(2)) + tops.dropFirst(2).sorted { ($0.by.lowercased(), $0.space) < ($1.by.lowercased(), $1.space) }
        wrong = nil
    }
}

extension AppModel {
    func newPage(_ dir: Place = Place(space: "mine", path: "Documents")) {
        guard let server else { return }
        struct Q: Encodable { var space: String, dir: String, title: String, text: String }
        act {
            let p: OnePath = try await server.send("POST", "/api/pages", Q(space: dir.space, dir: dir.path, title: "Untitled", text: ""))
            self.changed()
            self.go(.page(Place(space: dir.space, path: p.path)), in: .docs)
        }
    }
}

/// A page, in the website's own editor: tables, pictures, diagrams and history are the same everywhere.
struct PageView: View {
    let place: Place
    @Environment(AppModel.self) private var model
    @State private var old: String?
    var body: some View {
        Group {
            if let old, model.away { PageText(text: old, place: place).navigationTitle(String(place.name.dropLast(3))).navigationBarTitleDisplayMode(.inline) } else { WebPage(to: "page/\(place.space)/\(place.path)", title: String(place.name.dropLast(3)), page: true) }
        }
        .task(id: "\(place) \(model.away)") { await remember() }
    }
    /// The text of the page stays here for when there is no connection.
    private func remember() async {
        guard let s = model.server else { return }
        if old == nil { old = (model.kept.whatever(place.space + "/" + place.path) ?? Last.data(s, "/api/raw", place.query)).flatMap { String(data: $0, encoding: .utf8) } }
        if model.away { return }
        var r = s.request("GET", "/api/raw", place.query)
        r.timeoutInterval = 12
        do {
            let (d, a) = try await Server.session.data(for: r)
            try Server.check(d, a)
            if d.count < 2_000_000 { Last.keep(d, s, "/api/raw", place.query); old = String(data: d, encoding: .utf8) }
        } catch { if Trouble.of(error).code == "offline" { model.away = true } }
    }
}

struct WebPage: View {
    @Environment(AppModel.self) private var model
    @Environment(\.webAuthenticationSession) private var session
    let to: String, title: String
    var page = false
    @State private var wrong: String?
    @State private var loading = true
    @State private var now = ""
    var body: some View {
        ZStack {
            if let s = model.server, wrong == nil { Web(server: s, to: to, loading: $loading, wrong: $wrong, title: $now) { model.leave($0) } sure: { try await Presence.again(s, "Show that it is you", session) } failed: { model.oops($0) }.ignoresSafeArea(.container, edges: .bottom).id(s) }
            if let wrong { EmptyNote(symbol: "wifi.exclamationmark", title: wrong, text: Away.hint, again: { self.wrong = nil; loading = true }) } else if loading { ProgressView().frame(maxWidth: .infinity, maxHeight: .infinity).background(Color.canvas) }
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity).background(Color.canvas.ignoresSafeArea())
        .navigationTitle(now.isEmpty ? title : now).navigationBarTitleDisplayMode(.inline)
        .onDisappear { if page { model.changed() } else { Task { await model.refreshMe() } } }
    }
}

extension AppModel {
    /// The website wants to go somewhere the app has a page of its own for.
    func leave(_ to: String) {
        let parts = to.split(separator: "?")[0].split(separator: "/").map { $0.removingPercentEncoding ?? String($0) }
        guard let first = parts.first else { return go(.recent) }
        let place = parts.count > 1 ? Place(space: parts[1], path: parts.dropFirst(2).joined(separator: "/")) : .mine
        switch first {
        case "files": go(.folder(place))
        case "page": go(.page(place))
        case "shares": go(.shares)
        case "docs": paths[.docs] = []; tab = .docs
        case "trash": go(.trash)
        case "favorites": go(.favorites)
        default: go(.web(to, ["system": "This server", "todo": "To do"][first] ?? first.capitalized))
        }
    }
}

/// Without the bar iOS puts over the keyboard: the editor has one of its own there.
private final class Quiet: WKWebView { override var inputAccessoryView: UIView? { nil } }

struct Web: UIViewRepresentable {
    let server: Server, to: String
    @Binding var loading: Bool
    @Binding var wrong: String?
    @Binding var title: String
    let leave: @MainActor (String) -> Void, sure: @MainActor () async throws -> Void, failed: @MainActor (Error) -> Void

    func makeCoordinator() -> Hears { Hears(self) }
    func makeUIView(context: Context) -> WKWebView {
        let c = WKWebViewConfiguration()
        c.websiteDataStore = .nonPersistent() // its session is gone with it
        c.allowsInlineMediaPlayback = true
        c.userContentController.add(context.coordinator, name: "paper") // with this the website offers a PDF
        c.userContentController.addScriptMessageHandler(context.coordinator, contentWorld: .page, name: "sure") // and with this it asks who is there
        let v = Quiet(frame: .zero, configuration: c)
        v.isOpaque = false
        v.backgroundColor = UIColor(named: "Canvas")
        v.scrollView.backgroundColor = UIColor(named: "Canvas")
        v.scrollView.keyboardDismissMode = .interactive
        v.navigationDelegate = context.coordinator
        v.uiDelegate = context.coordinator
        #if DEBUG
        v.isInspectable = true
        #endif
        context.coordinator.watch(v)
        var r = server.request("GET", "/api/app/page", [("to", to)])
        r.timeoutInterval = 15
        v.load(r)
        return v
    }
    func updateUIView(_: WKWebView, context: Context) { context.coordinator.web = self } // the first one is from before there was a window, and the question who is there needs one
    static func dismantleUIView(_ v: WKWebView, coordinator: Hears) { coordinator.stop(); v.stopLoading(); v.configuration.userContentController.removeAllScriptMessageHandlers() }

    @MainActor final class Hears: NSObject, WKNavigationDelegate, WKUIDelegate, WKDownloadDelegate, WKScriptMessageHandler, WKScriptMessageHandlerWithReply {
        var web: Web
        private var seen: [NSKeyValueObservation] = [], file: URL?, here = "", left = (to: "", at: Date.distantPast)
        init(_ w: Web) { web = w }
        func stop() { seen = [] }
        /// The first word of where the website is: a page stays in this window, everything else has one of its own in the app.
        private var home: String { String(web.to.prefix { $0 != "/" && $0 != "?" }) }
        func watch(_ v: WKWebView) {
            seen = [v.observe(\.url) { [weak self] v, _ in MainActor.assumeIsolated { self?.moved(v) } },
                    v.observe(\.title) { [weak self] v, _ in MainActor.assumeIsolated { if let t = v.title, !t.isEmpty, t != "Attic" { self?.web.title = t.replacingOccurrences(of: " · Attic", with: "") } } }]
        }
        /// Where a link leads, if the app has a page of its own for that
        private func elsewhere(_ u: URL?) -> String? {
            guard let f = u?.fragment(percentEncoded: true), f.hasPrefix("/"), u?.host() == web.server.account.address.host() else { return nil }
            let to = String(f.dropFirst())
            return to.prefix { $0 != "/" && $0 != "?" } == home ? nil : to
        }
        /// Most links are stopped before they lead anywhere (decidePolicyFor). What the website does by itself is only seen when it has happened: then it goes back to where it was.
        private func moved(_ v: WKWebView) {
            guard let to = elsewhere(v.url) else { if let f = v.url?.fragment(percentEncoded: true) { here = f }; return }
            v.callAsyncJavaScript("location.replace('#' + to)", arguments: ["to": here.isEmpty ? "/" + web.to : here], in: nil, in: .defaultClient)
            leave(to)
        }
        /// One tap can come by twice: before it leads somewhere, and after.
        private func leave(_ to: String) {
            defer { left = (to, .now) }
            if to != left.to || left.at.timeIntervalSinceNow < -1.5 { web.leave(to) }
        }
        func webView(_: WKWebView, didFinish _: WKNavigation!) { web.loading = false }
        func webView(_: WKWebView, didFail _: WKNavigation!, withError e: Error) { fail(e) }
        func webView(_: WKWebView, didFailProvisionalNavigation _: WKNavigation!, withError e: Error) { fail(e) }
        func webViewWebContentProcessDidTerminate(_: WKWebView) { web.wrong = "The page has stopped." }
        private func fail(_ e: Error) { let n = e as NSError; if n.code != NSURLErrorCancelled, n.code != 102 { web.wrong = Trouble(code: "offline").localizedDescription } }

        func webView(_ v: WKWebView, decidePolicyFor a: WKNavigationAction) async -> WKNavigationActionPolicy {
            guard let u = a.request.url else { return .cancel }
            if a.shouldPerformDownload { return .download }
            if a.targetFrame?.isMainFrame == true, let to = elsewhere(u) { leave(to); return .cancel }
            let ours = u.host() == web.server.account.address.host() && u.port == web.server.account.address.port
            if a.targetFrame?.isMainFrame != false, !ours, ["http", "https", "mailto", "tel"].contains(u.scheme) { await UIApplication.shared.open(u); return .cancel }
            return .allow
        }
        func webView(_: WKWebView, decidePolicyFor r: WKNavigationResponse) async -> WKNavigationResponsePolicy {
            if let h = r.response as? HTTPURLResponse, r.isForMainFrame, h.statusCode >= 400 { web.wrong = Trouble(code: h.statusCode == 401 ? "signin" : "trouble").localizedDescription; return .cancel }
            return r.canShowMIMEType && (r.response as? HTTPURLResponse)?.value(forHTTPHeaderField: "Content-Disposition")?.hasPrefix("attachment") != true ? .allow : .download
        }
        func webView(_ v: WKWebView, createWebViewWith _: WKWebViewConfiguration, for a: WKNavigationAction, windowFeatures _: WKWindowFeatures) -> WKWebView? {
            if let u = a.request.url { if u.host() == web.server.account.address.host(), let f = u.fragment(percentEncoded: true) { web.leave(String(f.dropFirst())) } else if ["http", "https"].contains(u.scheme) { UIApplication.shared.open(u) } }
            return nil
        }
        func webView(_: WKWebView, navigationAction _: WKNavigationAction, didBecome d: WKDownload) { d.delegate = self }
        func webView(_: WKWebView, navigationResponse _: WKNavigationResponse, didBecome d: WKDownload) { d.delegate = self }
        func download(_: WKDownload, decideDestinationUsing _: URLResponse, suggestedFilename n: String) async -> URL? { file = try? Scratch.room(n); return file }
        func downloadDidFinish(_: WKDownload) { if let file { give(file) } }
        private func ours(_ m: WKScriptMessage) -> Bool { m.frameInfo.isMainFrame && m.frameInfo.securityOrigin.host == web.server.account.address.host() }
        /// What the website wants to do is important enough to ask who is there: Face ID here instead of the passkey. It hears yes or no.
        func userContentController(_: WKUserContentController, didReceive m: WKScriptMessage, replyHandler say: @escaping @MainActor @Sendable (Any?, String?) -> Void) {
            guard m.name == "sure", ours(m) else { return say(false, nil) }
            Task {
                do { try await web.sure(); say(true, nil) } catch { web.failed(error); say(false, nil) }
            }
        }
        /// The website has laid a page out for paper: it becomes a PDF here.
        func userContentController(_: WKUserContentController, didReceive m: WKScriptMessage) {
            guard m.name == "paper", ours(m), let v = m.webView, let o = m.body as? [String: Any] else { return }
            let title = String((o["title"] as? String ?? "").prefix(120))
            guard let f = try? Scratch.room((title.isEmpty ? "Page" : title) + ".pdf"), let d = Paper(v, letter: o["paper"] as? String == "letter").pdf(title), (try? d.write(to: f)) != nil else { return web.failed(Trouble(code: "trouble")) }
            give(f)
        }
        private func give(_ file: URL) {
            guard let top = Front.window?.rootViewController else { return }
            let s = UIActivityViewController(activityItems: [file], applicationActivities: nil)
            s.popoverPresentationController?.sourceView = top.view
            s.popoverPresentationController?.sourceRect = CGRect(x: top.view.bounds.midX, y: 80, width: 1, height: 1)
            (top.presentedViewController ?? top).present(s, animated: true)
        }
    }
}

/// What a web view shows, on sheets of paper with their numbers below.
private final class Paper: UIPrintPageRenderer {
    private let sheet: CGRect
    init(_ v: WKWebView, letter: Bool) {
        sheet = CGRect(x: 0, y: 0, width: letter ? 612 : 595.28, height: letter ? 792 : 841.89)
        super.init()
        footerHeight = 24
        addPrintFormatter(v.viewPrintFormatter(), startingAtPageAt: 0)
    }
    override var paperRect: CGRect { sheet }
    override var printableRect: CGRect { sheet.inset(by: UIEdgeInsets(top: 56, left: 54, bottom: 32, right: 54)) }
    override func drawFooterForPage(at i: Int, in r: CGRect) {
        let s = NSAttributedString(string: "\(i + 1) / \(numberOfPages)", attributes: [.font: UIFont(name: "PlusJakartaSans-Medium", size: 9) ?? .systemFont(ofSize: 9), .foregroundColor: UIColor(red: 0.47, green: 0.51, blue: 0.6, alpha: 1)]), n = s.size()
        s.draw(at: CGPoint(x: r.midX - n.width / 2, y: r.maxY - n.height))
    }
    /// Nothing if there is nothing to draw.
    func pdf(_ title: String) -> Data? {
        let n = numberOfPages
        guard n > 0 else { return nil }
        let f = UIGraphicsPDFRendererFormat()
        f.documentInfo = [kCGPDFContextTitle as String: title]
        prepare(forDrawingPages: NSRange(location: 0, length: n))
        return UIGraphicsPDFRenderer(bounds: sheet, format: f).pdfData { c in for i in 0..<n { c.beginPage(); drawPage(at: i, in: sheet) } }
    }
}
