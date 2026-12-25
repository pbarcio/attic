import SwiftUI

/// What a new link is for: things of one's own, or files others are asked for.
struct ShareDraft: Identifiable {
    let id = UUID()
    var items: [Item] = []
    var request: Place?
}

struct Link: Decodable, Identifiable, Sendable, Hashable {
    struct Thing: Decodable, Sendable, Hashable { var space: String, path: String, name: String, folder: Bool, gone: Bool }
    var id: Int64, kind: String, title: String, message: String, link: String, password: Bool, expires: Int64, maxViews: Int, views: Int, downloads: Int, notify: Bool, off: Bool, created: Int64, seen: Int64, over: Bool
    var to: Place?, files: Int?, bytes: Int64?, items: [Thing]?, maxFiles: Int64?, maxBytes: Int64?
    var symbol: String { kind == "request" ? "tray.and.arrow.down" : kind == "sealed" ? "lock" : "link" }
    var facts: String {
        var f: [String] = []
        if off { f.append("Paused") } else if over { f.append("Ended") } else if expires > 0 { f.append("until \(Say.exact(expires))") }
        if kind == "request" { f.append("\(Say.many(files ?? 0, "file")) came") } else { f.append(maxViews > 0 ? "opened \(views) of \(maxViews) times" : "opened \(Say.many(views, "time"))") }
        if password { f.append("password") }
        return f.joined(separator: " · ")
    }
}
struct NewLink: Encodable {
    var kind: String, title: String, message: String, items: [Place]?, to: Place?, password: String?, expires: Int64, views: Int, notify: Bool
}

struct ShareView: View {
    @Environment(AppModel.self) private var model
    @Environment(\.dismiss) private var dismiss
    let draft: ShareDraft
    @State private var days = 7
    @State private var title = ""
    @State private var message = ""
    @State private var locked = false
    @State private var password = ""
    @State private var limited = false
    @State private var views = 10
    @State private var notify = true
    @State private var busy = false
    @State private var link: String?
    @State private var id: Int64 = 0
    @State private var wrong: String?
    private var asks: Bool { draft.request != nil }
    var body: some View {
        NavigationStack {
            Group { if let link { made(link) } else { form } }
                .canvas().navigationTitle(link != nil ? "The link" : asks ? "Ask for files" : "Share a link").navigationBarTitleDisplayMode(.inline)
                .toolbar { ToolbarItem(placement: .cancellationAction) { Button(link == nil ? "Cancel" : "Done") { dismiss() } } }
        }
        .presentationDetents([.large])
    }
    private var form: some View {
        Form {
            Section {
                if let to = draft.request {
                    Label("They land in “\(to.name)”", systemImage: "folder").foregroundStyle(Color.muted)
                } else {
                    ForEach(draft.items.prefix(4)) { ItemRow(item: $0, place: true) }
                    if draft.items.count > 4 { Text("and \(draft.items.count - 4) more").foregroundStyle(Color.muted) }
                }
                TextField(asks ? "What is it about?" : "Title (else the name)", text: $title)
                TextField("A few words for whoever opens it", text: $message, axis: .vertical).lineLimit(1...4)
            }.listRowBackground(Color.panel)
            Section {
                Picker("Stops working after", selection: $days) { Text("1 day").tag(1); Text("7 days").tag(7); Text("30 days").tag(30); Text("Never").tag(0) }.tint(Color.accentText)
                Toggle("Password", isOn: $locked.animation())
                if locked { TextField("Password", text: $password).autocorrectionDisabled().textInputAutocapitalization(.never) }
                if !asks {
                    Toggle("View limit", isOn: $limited.animation())
                    if limited { Stepper("\(views) views", value: $views, in: 1...1000) }
                }
                Toggle(asks ? "Tell me when something comes" : "Tell me when it’s opened", isOn: $notify)
            } footer: { Text(asks ? "Whoever has the link can put files in, and sees nothing of what is there." : "Whoever has the link sees these things and nothing else.").font(.jakarta(12.5)) }.listRowBackground(Color.panel)
            if let wrong { Text(wrong).foregroundStyle(Color.bad).listRowBackground(Color.panel) }
            Button { make() } label: { Label(busy ? "One moment …" : "Create link", systemImage: "link").frame(maxWidth: .infinity) }.buttonStyle(PrimaryPill()).disabled(busy || (locked && password.isEmpty) || (asks && title.isEmpty)).listRowBackground(Color.clear).listRowInsets(EdgeInsets())
        }
        .font(.jakarta(15)).tint(Color.accent)
    }
    private func made(_ link: String) -> some View {
        ScrollView {
            VStack(spacing: 18) {
                QR(id: id)
                Text(link).font(.jakarta(14, .semibold)).foregroundStyle(Color.accentText).multilineTextAlignment(.center).textSelection(.enabled)
                if locked { Text("The password isn’t in the link. Send it some other way.").font(.jakarta(13.5)).foregroundStyle(Color.muted).multilineTextAlignment(.center) }
                ShareLink(item: URL(string: link)!) { Label("Send it", systemImage: "square.and.arrow.up").frame(maxWidth: .infinity) }.buttonStyle(PrimaryPill())
                Button { UIPasteboard.general.string = link; model.toast("Copied") } label: { Label("Copy", systemImage: "doc.on.doc").frame(maxWidth: .infinity) }.buttonStyle(GlassPill())
            }.padding(26).frame(maxWidth: 460).frame(maxWidth: .infinity)
        }
    }
    private func make() {
        guard let s = model.server else { return }
        busy = true
        wrong = nil
        Task {
            defer { busy = false }
            struct Made: Decodable { var id: Int64, link: String }
            do {
                let m: Made = try await s.send("POST", "/api/shares", NewLink(kind: asks ? "request" : "files", title: title, message: message, items: asks ? nil : draft.items.map(\.place), to: draft.request, password: locked ? password : nil, expires: days == 0 ? 0 : Int64(Date.now.timeIntervalSince1970) + Int64(days) * 86400, views: limited && !asks ? views : 0, notify: notify))
                id = m.id
                withAnimation { link = m.link }
                UINotificationFeedbackGenerator().notificationOccurred(.success)
                model.changed()
            } catch { let t = Trouble.of(error); if t.code == "signin" { dismiss(); model.oops(error) } else { wrong = t.localizedDescription } }
        }
    }
}

private struct QR: View {
    @Environment(AppModel.self) private var model
    let id: Int64
    @State private var picture: UIImage?
    var body: some View {
        ZStack { RoundedRectangle(cornerRadius: 18, style: .continuous).fill(.white); if let picture { Image(uiImage: picture).interpolation(.none).resizable().scaledToFit().padding(10) } }
            .frame(width: 220, height: 220).overlay(RoundedRectangle(cornerRadius: 18, style: .continuous).strokeBorder(Color.line)).accessibilityLabel("The link as a picture to scan")
            .task { if let s = model.server, let (d, _) = try? await Server.session.data(for: s.request("GET", "/api/shares/\(id)/qr")) { picture = UIImage(data: d) } }
    }
}

struct SharesView: View {
    @Environment(AppModel.self) private var model
    @State private var list: [Link]?
    @State private var wrong: String?
    @State private var asked: Link?
    @State private var shown: Link?
    var body: some View {
        List {
            if let list, !list.isEmpty {
                ForEach(list) { l in
                    HStack(spacing: 13) {
                        Image(systemName: l.symbol).font(.system(size: 16, weight: .semibold)).foregroundStyle(l.off || l.over ? Color.dim : Color.accentText).frame(width: 40, height: 40).background(RoundedRectangle(cornerRadius: 11, style: .continuous).fill((l.off || l.over ? Color.dim : .accent).opacity(0.12)))
                        VStack(alignment: .leading, spacing: 2) { Text(l.title).font(.jakarta(15, .semibold)).foregroundStyle(Color.strong).lineLimit(2); Text(l.facts).font(.jakarta(12.5)).foregroundStyle(l.over ? Color.warn : Color.muted).lineLimit(2) }
                        Spacer(minLength: 0)
                        Menu { menu(l) } label: { Image(systemName: "ellipsis").foregroundStyle(Color.muted).frame(width: 36, height: 40).contentShape(Rectangle()) }.accessibilityLabel("What to do with \(l.title)")
                    }
                    .listRowBackground(Color.panel).listRowSeparatorTint(Color.line).contextMenu { menu(l) }
                    .swipeActions { Button("Delete", systemImage: "trash", role: .destructive) { asked = l } }
                }
            } else if list != nil { EmptyNote(symbol: "link", title: "No links yet", text: "“Share a link” in the menu of a file or folder makes one.").listRowBackground(Color.clear) } else if let wrong { EmptyNote(symbol: "wifi.exclamationmark", title: wrong, again: { Task { await load() } }).listRowBackground(Color.clear) } else { ProgressView().frame(maxWidth: .infinity).listRowBackground(Color.clear) }
        }
        .canvas().navigationTitle("Shares").navigationBarTitleDisplayMode(.inline).refreshable { await load() }.task(id: model.changes) { await load() }
        .toolbar { ToolbarItem(placement: .primaryAction) { Button("Ask for files", systemImage: "tray.and.arrow.down") { model.sharing = ShareDraft(request: .mine) } } }
        .confirmationDialog("Delete this link?", isPresented: Binding { asked != nil } set: { if !$0 { asked = nil } }, titleVisibility: .visible, presenting: asked) { l in
            Button("Delete it", role: .destructive) { model.act { try await model.server!.tell("DELETE", "/api/shares/\(l.id)"); await load() } }
        } message: { _ in Text("It stops working at once. The files stay.") }
        .sheet(item: $shown) { l in VStack(spacing: 16) { QR(id: l.id); Text(l.link).font(.jakarta(13.5, .semibold)).multilineTextAlignment(.center).textSelection(.enabled) }.padding(28).presentationDetents([.medium]) }
    }
    @ViewBuilder private func menu(_ l: Link) -> some View {
        if let u = URL(string: l.link) { ShareLink(item: u) { Label("Send it", systemImage: "square.and.arrow.up") } }
        Button("Copy the link", systemImage: "doc.on.doc") { UIPasteboard.general.string = l.link; model.toast("Copied") }
        Button("Picture to scan", systemImage: "qrcode") { shown = l }
        if let to = l.to { Button("Its folder", systemImage: "folder") { model.go(.folder(to)) } }
        Button(l.off ? "Turn it on again" : "Pause it", systemImage: l.off ? "play" : "pause") { model.act {
                struct Q: Encodable { var title: String, message: String, expires: Int64, views: Int, notify: Bool, off: Bool, maxFiles: Int64, maxBytes: Int64 } // all of it: what isn't said is taken away
                try await model.server!.tell("PUT", "/api/shares/\(l.id)", Q(title: l.title, message: l.message, expires: l.expires, views: l.maxViews, notify: l.notify, off: !l.off, maxFiles: l.maxFiles ?? 0, maxBytes: l.maxBytes ?? 0))
                await load()
            } }
        Divider()
        Button("Delete it", systemImage: "trash", role: .destructive) { asked = l }
    }
    private func load() async {
        guard let s = model.server else { return }
        do { list = try await (s.get("/api/shares") as Items<Link>).items } catch { let t = Trouble.of(error); if t.code == "signin" { model.oops(error) } else if t.code != "cancelled" { wrong = t.localizedDescription } }
    }
}
