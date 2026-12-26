import SwiftUI

/// What is shared: things of one's own, or a place for files others are asked for. people: with those who live here, not with a link.
struct ShareDraft: Identifiable {
    let id = UUID()
    var items: [Item] = []
    var request: Place?
    var people = false
    /// Only one thing of one's own can be shared with people
    var both: Bool { request == nil && items.count == 1 && items[0].space == "mine" }
}

struct Link: Decodable, Identifiable, Sendable, Hashable {
    struct Thing: Decodable, Sendable, Hashable { var space: String, path: String, name: String, folder: Bool, gone: Bool }
    var id: Int64, kind: String, title: String, message: String, link: String, password: Bool, expires: Int64, maxViews: Int, views: Int, downloads: Int, notify: Bool, off: Bool, created: Int64, seen: Int64, over: Bool
    var to: Place?, files: Int?, bytes: Int64?, items: [Thing]?, maxFiles: Int64?, maxBytes: Int64?, comments: Bool?, writing: Bool?
    var pages: Bool { comments == true || writing == true || (items ?? []).contains { $0.path.lowercased().hasSuffix(".md") } }
    var symbol: String { kind == "request" ? "tray.and.arrow.down" : kind == "sealed" ? "lock" : "link" }
    var facts: String {
        var f: [String] = []
        if off { f.append("Paused") } else if over { f.append("Ended") } else if expires > 0 { f.append("until \(Say.exact(expires))") }
        if kind == "request" { f.append("\(Say.many(files ?? 0, "file")) came") } else { f.append(maxViews > 0 ? "opened \(views) of \(maxViews) times" : "opened \(Say.many(views, "time"))") }
        if password { f.append("password") }
        if writing == true { f.append("others can write") }
        if kind == "sealed" { f.append("the whole link is only where it was made") }
        return f.joined(separator: " · ")
    }
}
struct NewLink: Encodable {
    var kind: String, title: String, message: String, items: [Place]?, to: Place?, password: String?, expires: Int64, views: Int, notify: Bool, comments: Bool?, writing: Bool? // nil: not said, for servers that don't know it yet
}

/// Everything one can say about a link that is there. What isn't said is taken away, but for the last three.
struct LinkSaid: Encodable {
    var title: String, message: String, expires: Int64, views: Int, notify: Bool, off: Bool, maxFiles: Int64, maxBytes: Int64, password: String?, comments: Bool?, writing: Bool?
    init(_ l: Link) { (title, message, expires, views, notify, off, maxFiles, maxBytes) = (l.title, l.message, l.expires, l.maxViews, l.notify, l.off, l.maxFiles ?? 0, l.maxBytes ?? 0) }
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
    @State private var comments = false
    @State private var writing = false
    @State private var busy = false
    @State private var link: String?
    @State private var id: Int64 = 0
    @State private var short = false
    @State private var wrong: String?
    @State private var people = false
    private var asks: Bool { draft.request != nil }
    private var pages: Bool { !asks && draft.items.contains { !$0.folder && $0.path.lowercased().hasSuffix(".md") } }
    var body: some View {
        NavigationStack {
            VStack(spacing: 0) {
                if draft.both, link == nil { Picker("How", selection: $people) { Text("With a link").tag(false); Text("With people here").tag(true) }.pickerStyle(.segmented).padding(.horizontal, 20).padding(.top, 10).padding(.bottom, 2) }
                if let link { made(link) } else if people { PeopleForm(item: draft.items[0]) } else { form }
            }
                .canvas().navigationTitle(link != nil ? "The link" : asks ? "Ask for files" : "Share").navigationBarTitleDisplayMode(.inline)
                .toolbar { ToolbarItem(placement: .cancellationAction) { Button(link == nil ? "Cancel" : "Done") { dismiss() } } }
        }
        .presentationDetents([.large]).onAppear { people = draft.people && draft.both }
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
            if pages {
                Section {
                    Toggle("Comments", isOn: $comments)
                    Toggle("Writing", isOn: $writing)
                } footer: { Text("Comments: whoever has the link can say something about the page. They don’t see what you say among yourselves.\nWriting: they can change the page, at the same moment as you. What was there before stays in the history.").font(.jakarta(12.5)) }.listRowBackground(Color.panel)
            }
            if let wrong { Text(wrong).foregroundStyle(Color.bad).listRowBackground(Color.panel) }
            Button { make() } label: { Label(busy ? "One moment …" : "Create link", systemImage: "link").frame(maxWidth: .infinity) }.buttonStyle(PrimaryPill()).disabled(busy || (locked && password.isEmpty) || (asks && title.isEmpty)).listRowBackground(Color.clear).listRowInsets(EdgeInsets())
        }
        .font(.jakarta(15)).tint(Color.accent)
    }
    private func made(_ link: String) -> some View {
        ScrollView {
            VStack(spacing: 18) {
                QR(id: id, of: short ? "shorts" : "shares")
                Text(link).font(.jakarta(14, .semibold)).foregroundStyle(Color.accentText).multilineTextAlignment(.center).textSelection(.enabled)
                if locked { Text("The password isn’t in the link. Send it some other way.").font(.jakarta(13.5)).foregroundStyle(Color.muted).multilineTextAlignment(.center) }
                ShareLink(item: URL(string: link)!) { Label("Send it", systemImage: "square.and.arrow.up").frame(maxWidth: .infinity) }.buttonStyle(PrimaryPill())
                Button { UIPasteboard.general.string = link; model.toast("Copied") } label: { Label("Copy", systemImage: "doc.on.doc").frame(maxWidth: .infinity) }.buttonStyle(GlassPill())
                if !short { Button { shorten(link) } label: { Label("Make it shorter", systemImage: "scissors").frame(maxWidth: .infinity) }.buttonStyle(GlassPill()).disabled(busy) }
            }.padding(26).frame(maxWidth: 460).frame(maxWidth: .infinity)
        }
    }
    private func shorten(_ long: String) {
        guard let s = model.server else { return }
        busy = true
        Task {
            defer { busy = false }
            do {
                let m: ShortMade = try await s.send("POST", "/api/shorts", ShortSaid(url: long, title: ""))
                (id, short) = (m.id, true)
                withAnimation { link = m.link }
                UIPasteboard.general.string = m.link
                model.toast("The short link is copied")
                model.changed()
            } catch { model.oops(error) }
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
                let m: Made = try await s.send("POST", "/api/shares", NewLink(kind: asks ? "request" : "files", title: title, message: message, items: asks ? nil : draft.items.map(\.place), to: draft.request, password: locked ? password : nil, expires: days == 0 ? 0 : Int64(Date.now.timeIntervalSince1970) + Int64(days) * 86400, views: limited && !asks ? views : 0, notify: notify, comments: pages && comments ? true : nil, writing: pages && writing ? true : nil))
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
    var of = "shares"
    @State private var picture: UIImage?
    var body: some View {
        ZStack { RoundedRectangle(cornerRadius: 18, style: .continuous).fill(.white); if let picture { Image(uiImage: picture).interpolation(.none).resizable().scaledToFit().padding(10) } }
            .frame(width: 220, height: 220).overlay(RoundedRectangle(cornerRadius: 18, style: .continuous).strokeBorder(Color.line)).accessibilityLabel("The link as a picture to scan")
            .task(id: "\(of) \(id)") { if let s = model.server, let (d, _) = try? await Server.session.data(for: s.request("GET", "/api/\(of)/\(id)/qr")) { picture = UIImage(data: d) } }
    }
}

struct SharesView: View {
    @Environment(AppModel.self) private var model
    @State private var list: [Link]?
    @State private var wrong: String?
    @State private var asked: Link?
    @State private var shown: Link?
    @State private var shorts: [Short] = []
    @State private var change: ShortDraft?
    @State private var drop: Short?
    @State private var scan: Short?
    @State private var around: Around?
    @State private var edited: Link?
    @State private var stopped: Own?
    @State private var left: Item?
    private var more: Bool { !shorts.isEmpty || around.map { !$0.mine.isEmpty || !$0.with.isEmpty } ?? false }
    var body: some View {
        List {
            if let list, !list.isEmpty {
                Section { ForEach(list) { l in
                    HStack(spacing: 13) {
                        Image(systemName: l.symbol).font(.system(size: 16, weight: .semibold)).foregroundStyle(l.off || l.over ? Color.dim : Color.accentText).frame(width: 40, height: 40).background(RoundedRectangle(cornerRadius: 11, style: .continuous).fill((l.off || l.over ? Color.dim : .accent).opacity(0.12)))
                        VStack(alignment: .leading, spacing: 2) { Text(l.title).font(.jakarta(15, .semibold)).foregroundStyle(Color.strong).lineLimit(2); Text(l.facts).font(.jakarta(12.5)).foregroundStyle(l.over ? Color.warn : Color.muted).lineLimit(2) }
                        Spacer(minLength: 0)
                        Menu { menu(l) } label: { Image(systemName: "ellipsis").foregroundStyle(Color.muted).frame(width: 36, height: 40).contentShape(Rectangle()) }.accessibilityLabel("What to do with \(l.title)")
                    }
                    .listRowBackground(Color.panel).listRowSeparatorTint(Color.line).contextMenu { menu(l) }
                    .swipeActions { Button("Delete", systemImage: "trash", role: .destructive) { asked = l } }
                } } header: { if more { Text("Links").font(.jakarta(13, .bold)).foregroundStyle(Color.muted).textCase(nil) } }
            } else if list != nil { if !more { EmptyNote(symbol: "link", title: "Nothing is shared", text: "Choose “Share” in the menu of a file or folder. Or ask somebody for files: they get a link and put them in.").listRowBackground(Color.clear) } } else if let wrong { EmptyNote(symbol: "wifi.exclamationmark", title: wrong, again: { Task { await load() } }).listRowBackground(Color.clear) } else { ProgressView().frame(maxWidth: .infinity).listRowBackground(Color.clear) }
            if let around { AroundRows(around: around, stop: { stopped = $0 }, leave: { left = $0 }) }
            if !shorts.isEmpty { Section { ForEach(shorts) { row($0) } } header: { Text("Short links").font(.jakarta(13, .bold)).foregroundStyle(Color.muted).textCase(nil) } }
        }
        .canvas().navigationTitle("Shares").navigationBarTitleDisplayMode(.inline).refreshable { await load() }.task(id: model.changes) { await load() }
        .toolbar { ToolbarItem(placement: .primaryAction) { Menu("New link", systemImage: "plus") {
            Button("Short link", systemImage: "link") { change = ShortDraft() }
            Button("Ask for files", systemImage: "tray.and.arrow.down") { model.sharing = ShareDraft(request: .mine) }
        } } }
        .sheet(item: $change) { ShortView(draft: $0) }
        .sheet(item: $edited) { LinkView(link: $0) }
        .modifier(Leaving(item: $left))
        .confirmationDialog("Stop sharing “\(Say.brief(stopped?.item.title ?? ""))”?", isPresented: Binding { stopped != nil } set: { if !$0 { stopped = nil } }, titleVisibility: .visible, presenting: stopped) { o in
            Button("Stop sharing", role: .destructive) { model.act { try await model.server!.tell("DELETE", "/api/with/\(o.id)"); model.changed(); model.toast("“\(Say.brief(o.item.title))” isn’t shared with anybody any more") } }
        } message: { o in Text(Own.ends(o.people)) }
        .sheet(item: $scan) { x in VStack(spacing: 16) { QR(id: x.id, of: "shorts"); Text(x.address).font(.jakarta(17, .heavy)).foregroundStyle(Color.strong).textSelection(.enabled) }.padding(28).presentationDetents([.medium]) }
        .confirmationDialog("Delete this short link?", isPresented: Binding { drop != nil } set: { if !$0 { drop = nil } }, titleVisibility: .visible, presenting: drop) { x in
            Button("Delete it", role: .destructive) { model.act { try await model.server!.tell("DELETE", "/api/shorts/\(x.id)"); await load() } }
        } message: { _ in Text("It stops working at once, also where it is printed. Where it leads stays as it is.") }
        .confirmationDialog("Delete this link?", isPresented: Binding { asked != nil } set: { if !$0 { asked = nil } }, titleVisibility: .visible, presenting: asked) { l in
            Button("Delete it", role: .destructive) { model.act { try await model.server!.tell("DELETE", "/api/shares/\(l.id)"); await load() } }
        } message: { _ in Text("It stops working at once. The files stay.") }
        .sheet(item: $shown) { l in VStack(spacing: 16) { QR(id: l.id); Text(l.link).font(.jakarta(13.5, .semibold)).multilineTextAlignment(.center).textSelection(.enabled) }.padding(28).presentationDetents([.medium]) }
    }
    @ViewBuilder private func menu(_ l: Link) -> some View {
        if l.kind != "sealed" { // the key of a sealed one is only in the link itself
            if let u = URL(string: l.link) { ShareLink(item: u) { Label("Send it", systemImage: "square.and.arrow.up") } }
            Button("Copy the link", systemImage: "doc.on.doc") { UIPasteboard.general.string = l.link; model.toast("Copied") }
            Button("Picture to scan", systemImage: "qrcode") { shown = l }
        }
        Button("Change", systemImage: "pencil") { edited = l }
        if let to = l.to { Button("Its folder", systemImage: "folder") { model.go(.folder(to)) } }
        if l.pages, l.kind == "files" {
            if let on = l.comments { Toggle("Others can comment", systemImage: "text.bubble", isOn: Binding { on } set: { put(l, comments: $0, says: $0 ? "Whoever has the link can comment now" : "Nobody comments with this link any more") }) }
            if let on = l.writing { Toggle("Others can write", systemImage: "square.and.pencil", isOn: Binding { on } set: { put(l, writing: $0, says: $0 ? "Whoever has the link can write now" : "Nobody writes with this link any more") }) }
        }
        Button(l.off ? "Turn it on again" : "Pause it", systemImage: l.off ? "play" : "pause") { put(l, off: !l.off, says: l.off ? "The link works again" : "The link is paused") }
        Divider()
        Button("Delete it", systemImage: "trash", role: .destructive) { asked = l }
    }
    private func put(_ l: Link, off: Bool? = nil, comments: Bool? = nil, writing: Bool? = nil, says: String) {
        var q = LinkSaid(l)
        (q.off, q.comments, q.writing) = (off ?? l.off, comments, writing)
        model.act { [q] in
            try await model.server!.tell("PUT", "/api/shares/\(l.id)", q)
            await load()
            model.toast(says)
        }
    }
    private func row(_ x: Short) -> some View {
        HStack(spacing: 13) {
            Image(systemName: "link").font(.system(size: 16, weight: .semibold)).foregroundStyle(x.over ? Color.dim : Color.accentText).frame(width: 40, height: 40).background(RoundedRectangle(cornerRadius: 11, style: .continuous).fill((x.over ? Color.dim : .accent).opacity(0.12)))
            VStack(alignment: .leading, spacing: 2) {
                Text(x.address).font(.jakarta(15, .semibold)).foregroundStyle(Color.strong).lineLimit(1).truncationMode(.head)
                Text(x.title.isEmpty ? x.leads : x.title).font(.jakarta(12.5)).foregroundStyle(Color.muted).lineLimit(1)
                Text(x.facts).font(.jakarta(12.5)).foregroundStyle(x.over ? Color.warn : Color.muted).lineLimit(1)
            }
            Spacer(minLength: 0)
            Menu { menu(x) } label: { Image(systemName: "ellipsis").foregroundStyle(Color.muted).frame(width: 36, height: 40).contentShape(Rectangle()) }.accessibilityLabel("What to do with \(x.address)")
        }
        .listRowBackground(Color.panel).listRowSeparatorTint(Color.line).contextMenu { menu(x) }
        .swipeActions { Button("Delete", systemImage: "trash", role: .destructive) { drop = x } }
    }
    @ViewBuilder private func menu(_ x: Short) -> some View {
        if !x.over {
            if let u = URL(string: x.link) { ShareLink(item: u) { Label("Send it", systemImage: "square.and.arrow.up") } }
            Button("Copy the link", systemImage: "doc.on.doc") { UIPasteboard.general.string = x.link; model.toast("Copied") }
            Button("Picture to scan", systemImage: "qrcode") { scan = x }
        }
        Button("Change", systemImage: "pencil") { change = ShortDraft(old: x) }
        Button(x.off ? "Turn it on again" : "Pause it", systemImage: x.off ? "play" : "pause") { model.act { try await model.server!.tell("PUT", "/api/shorts/\(x.id)", ShortSaid(url: x.url, title: x.title, expires: x.expires, off: !x.off)); await load() } }
        Divider()
        Button("Delete it", systemImage: "trash", role: .destructive) { drop = x }
    }
    private func load() async {
        guard let s = model.server else { return }
        if let x: Items<Short> = try? await s.get("/api/shorts") { shorts = x.items } // an older server, or the demo, has none
        if let a: Around = try? await s.get("/api/with") { around = a } // the same here
        do { list = try await (s.get("/api/shares") as Items<Link>).items } catch { let t = Trouble.of(error); if t.code == "signin" { model.oops(error) } else if t.code != "cancelled" { wrong = t.localizedDescription } }
    }
}

/// A short address that leads to a long one.
struct Short: Decodable, Identifiable, Sendable, Hashable {
    var id: Int64, url: String, title: String, expires: Int64, off: Bool, opens: Int, seen: Int64, link: String, over: Bool
    var address: String { link.replacing(/^https?:\/\//, with: "") }
    var leads: String { url.replacing(/^https?:\/\/(www\.)?/, with: "") }
    var facts: String {
        var f = [opens == 0 ? "not opened yet" : "opened \(Say.many(opens, "time"))"]
        if off { f.insert("Paused", at: 0) } else if over { f.insert("Ended", at: 0) } else if expires > 0 { f.append("until \(Say.exact(expires))") }
        return f.joined(separator: " · ")
    }
}
struct ShortDraft: Identifiable { let id = UUID(); var old: Short? }

struct ShortView: View {
    @Environment(AppModel.self) private var model
    @Environment(\.dismiss) private var dismiss
    let draft: ShortDraft
    @State private var url = ""
    @State private var name = ""
    @State private var title = ""
    @State private var ends = false
    @State private var day = Date.now.addingTimeInterval(30 * 86400)
    @State private var busy = false
    @State private var wrong: String?
    @State private var made: ShortMade?
    var body: some View {
        NavigationStack {
            Group { if let made { done(made) } else { form } }
                .canvas().navigationTitle(made != nil ? "The short link" : draft.old?.address ?? "Short link").navigationBarTitleDisplayMode(.inline)
                .toolbar { ToolbarItem(placement: .cancellationAction) { Button(made == nil ? "Cancel" : "Done") { dismiss() } } }
        }
        .presentationDetents([.large])
        .onAppear { if let x = draft.old { (url, title, ends) = (x.url, x.title, x.expires > 0); if ends { day = Date(timeIntervalSince1970: Double(x.expires)) } } }
    }
    private var form: some View {
        Form {
            Section {
                TextField("Where it leads", text: $url, prompt: Text("https://…"), axis: .vertical).lineLimit(1...4).keyboardType(.URL).textContentType(.URL).autocorrectionDisabled().textInputAutocapitalization(.never).accessibilityLabel("Where it leads")
                if draft.old == nil, url.isEmpty { PasteButton(payloadType: URL.self) { u in Task { @MainActor in url = u.first?.absoluteString ?? url } }.labelStyle(.titleAndIcon).buttonBorderShape(.capsule) }
            } footer: { Text(draft.old == nil ? "A short address that leads there. Short addresses can be guessed, so don’t use one for a secret." : "The short address stays the same, wherever it leads.").font(.jakarta(12.5)) }.listRowBackground(Color.panel)
            Section {
                if draft.old == nil { TextField("A name of your own (else random)", text: $name).autocorrectionDisabled().textInputAutocapitalization(.never) }
                TextField("A note for you", text: $title)
                Toggle("Stops working", isOn: $ends.animation())
                if ends { DatePicker("After", selection: $day, in: Date.now..., displayedComponents: .date) }
            }.listRowBackground(Color.panel)
            if let wrong { Text(wrong).foregroundStyle(Color.bad).listRowBackground(Color.panel) }
            Button { save() } label: { Label(busy ? "One moment …" : draft.old == nil ? "Make it short" : "Save", systemImage: draft.old == nil ? "link" : "checkmark").frame(maxWidth: .infinity) }.buttonStyle(PrimaryPill()).disabled(busy || url.isEmpty).listRowBackground(Color.clear).listRowInsets(EdgeInsets())
        }
        .font(.jakarta(15)).tint(Color.accent)
    }
    private func done(_ m: ShortMade) -> some View {
        ScrollView {
            VStack(spacing: 18) {
                QR(id: m.id, of: "shorts")
                Text(m.link.replacing(/^https?:\/\//, with: "")).font(.jakarta(20, .heavy)).foregroundStyle(Color.accentText).multilineTextAlignment(.center).textSelection(.enabled)
                if let u = URL(string: m.link) { ShareLink(item: u) { Label("Send it", systemImage: "square.and.arrow.up").frame(maxWidth: .infinity) }.buttonStyle(PrimaryPill()) }
                Button { UIPasteboard.general.string = m.link; model.toast("Copied") } label: { Label("Copy", systemImage: "doc.on.doc").frame(maxWidth: .infinity) }.buttonStyle(GlassPill())
            }.padding(26).frame(maxWidth: 460).frame(maxWidth: .infinity)
        }
    }
    private func save() {
        guard let s = model.server else { return }
        busy = true
        wrong = nil
        let until = ends ? Int64((Calendar.current.date(bySettingHour: 23, minute: 59, second: 59, of: day) ?? day).timeIntervalSince1970) : 0
        Task {
            defer { busy = false }
            do {
                if let x = draft.old {
                    try await s.tell("PUT", "/api/shorts/\(x.id)", ShortSaid(url: url, title: title, expires: until))
                    model.toast("Saved")
                    dismiss()
                } else {
                    let m: ShortMade = try await s.send("POST", "/api/shorts", ShortSaid(url: url, title: title, name: name.isEmpty ? nil : name, expires: until))
                    withAnimation { made = m }
                    UINotificationFeedbackGenerator().notificationOccurred(.success)
                }
                model.changed()
            } catch { let t = Trouble.of(error); if t.code == "signin" { dismiss(); model.oops(error) } else { wrong = t.localizedDescription } }
        }
    }
}
