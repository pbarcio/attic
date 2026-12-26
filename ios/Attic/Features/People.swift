import SwiftUI

/// Sharing a thing of one's own with people who live on the same Attic. It stays where it is, and they find it in Shared.
struct PeopleForm: View {
    @Environment(AppModel.self) private var model
    @Environment(\.dismiss) private var dismiss
    enum May: Hashable { case no, look, change }
    let item: Item
    @State private var around: Around?
    @State private var may: [Int64: May] = [:]
    @State private var wrong: String?
    @State private var busy = false
    @State private var asked = false
    private var now: Own? { around?.mine.first { $0.path == item.path } }
    private var was: [Member] { now?.people ?? [] }
    private var name: String { Say.brief(item.title) }
    private var list: [Said.Person] { (around?.people ?? []).compactMap { p in switch may[p.id] ?? .no { case .no: nil; case .look: .init(id: p.id, change: false); case .change: .init(id: p.id, change: true) } } }
    struct Said: Encodable { struct Person: Encodable, Hashable { var id: Int64, change: Bool }; var space: String, path: String, people: [Person] }
    private struct Answer: Decodable { var people: [Member] }

    var body: some View {
        Form {
            Section { ItemRow(item: item, place: true) }.listRowBackground(Color.panel)
            if let around {
                if around.people.isEmpty { nobody } else { form(around) }
            } else if let wrong {
                EmptyNote(symbol: "person.2", title: wrong, again: { self.wrong = nil; Task { await load() } }).listRowBackground(Color.clear)
            } else { ProgressView().frame(maxWidth: .infinity).listRowBackground(Color.clear) }
        }
        .font(.jakarta(15)).tint(Color.accent).task { await load() }
    }
    @ViewBuilder private var nobody: some View {
        let owner = model.me?.role == "owner"
        EmptyNote(symbol: "person.2", title: "Nobody else lives here yet", text: owner ? "Invite somebody, and you can share things with them that nobody else sees." : "Whoever looks after this server can invite people. For everybody else there is the link.").listRowBackground(Color.clear)
        if owner { Button { dismiss(); model.go(.web("people", "People")) } label: { Label("Invite somebody", systemImage: "person.badge.plus").frame(maxWidth: .infinity) }.buttonStyle(PrimaryPill()).listRowBackground(Color.clear).listRowInsets(EdgeInsets()) }
    }
    @ViewBuilder private func form(_ around: Around) -> some View {
        Section {
            ForEach(around.people) { p in
                let through = around.mine.first { $0.path != item.path && Place.holds($0.path, item.path) && $0.people.contains { $0.id == p.id } }
                HStack(spacing: 12) {
                    Text(String(p.name.prefix(1)).uppercased()).font(.jakarta(15, .heavy)).foregroundStyle(.white).frame(width: 36, height: 36).background(Circle().fill(.brand)).accessibilityHidden(true)
                    VStack(alignment: .leading, spacing: 2) {
                        Text(p.name).font(.jakarta(15, .semibold)).foregroundStyle(Color.strong).lineLimit(2)
                        if let through { Text("Sees it already, in “\(Say.brief(through.item.title, 24))”").font(.jakarta(12.5)).foregroundStyle(Color.muted) }
                    }
                    Spacer(minLength: 0)
                    Picker("What \(p.name) may do", selection: Binding { may[p.id] ?? .no } set: { may[p.id] = $0 }) {
                        Text(through == nil ? "Not shared" : "Nothing more").tag(May.no)
                        Text("Can look").tag(May.look)
                        Text("Can change it").tag(May.change)
                    }.pickerStyle(.menu).labelsHidden().fixedSize().padding(.trailing, -8).tint((may[p.id] ?? .no) == .no ? Color.muted : Color.accentText)
                }
            }
        } footer: {
            Text("They find it in Shared. Where it is in your files, and what is beside it, they don’t see.\n\(item.folder || item.name.lowercased().hasSuffix(".md") ? "Who can change it can also add to it, and throw away what is in it. " : "")It stays yours, and takes up your room.").font(.jakarta(12.5))
        }.listRowBackground(Color.panel)
        if let wrong { Text(wrong).foregroundStyle(Color.bad).listRowBackground(Color.panel) }
        Button { save(list) } label: { Label(busy ? "One moment …" : was.isEmpty ? "Share it" : "Save", systemImage: was.isEmpty ? "person.2" : "checkmark").frame(maxWidth: .infinity) }
            .buttonStyle(PrimaryPill()).disabled(busy || (list.isEmpty && was.isEmpty)).listRowBackground(Color.clear).listRowInsets(EdgeInsets())
        if !was.isEmpty {
            Section {
                Button("Stop sharing", role: .destructive) { asked = true }.foregroundStyle(Color.bad).frame(maxWidth: .infinity).disabled(busy)
                    .confirmationDialog("Stop sharing “\(name)”?", isPresented: $asked, titleVisibility: .visible) { Button("Stop sharing", role: .destructive) { save([]) } } message: { Text(Own.ends(was)) }
            }.listRowBackground(Color.panel)
        }
    }
    private func load() async {
        guard let s = model.server else { return }
        do {
            let a: Around = try await s.get("/api/with")
            around = a
            for m in was { may[m.id] = m.change ? .change : .look }
        } catch {
            let t = Trouble.of(error)
            if t.code == "signin" { dismiss(); model.oops(error) } else if t.code != "cancelled" { wrong = t.code == "gone" ? "This Attic can’t do that yet. It needs an update." : t.localizedDescription }
        }
    }
    private func save(_ people: [Said.Person]) {
        guard let s = model.server else { return }
        busy = true
        wrong = nil
        Task {
            defer { busy = false }
            do {
                let a: Answer = try await s.send("PUT", "/api/with", Said(space: item.space, path: item.path, people: people))
                UINotificationFeedbackGenerator().notificationOccurred(.success)
                model.toast(a.people.isEmpty ? "“\(name)” isn’t shared with anybody any more" : "“\(name)” is shared with \(Say.names(a.people.map(\.name)))")
                model.changed()
                dismiss()
            } catch { let t = Trouble.of(error); if t.code == "signin" { dismiss(); model.oops(error) } else { wrong = t.localizedDescription } }
        }
    }
}

/// On the page "Shares": what one shares with people here, and what they share.
struct AroundRows: View {
    @Environment(AppModel.self) private var model
    let around: Around
    let stop: (Own) -> Void, leave: (Item) -> Void
    var body: some View {
        if !around.mine.isEmpty {
            Section { ForEach(around.mine) { o in
                row(o.item, o.gone ? "It is gone" : o.facts, dim: o.gone, open: o.gone ? nil : { open(o.item) }) {
                    if !o.gone {
                        Button("Open", systemImage: "arrow.up.forward") { open(o.item) }
                        Button("Its folder", systemImage: "folder") { model.go(.folder(o.item.place.up)) }
                        Button("Change who sees it", systemImage: "person.2") { model.sharing = ShareDraft(items: [o.item], people: true) }
                        Divider()
                    }
                    Button("Stop sharing", systemImage: "xmark", role: .destructive) { stop(o) }
                }
            } } header: { head("With people here") }
        }
        if !around.with.isEmpty {
            Section { ForEach(around.with) { i in
                row(i, "From \(Say.brief(i.by, 24)) · you can \(i.look ? "look at it" : "change it")", open: { open(i) }) {
                    Button("Open", systemImage: "arrow.up.forward") { open(i) }
                    Divider()
                    Button("Leave", systemImage: "rectangle.portrait.and.arrow.right", role: .destructive) { leave(i) }
                }
            } } header: { head("Shared with you") }
        }
    }
    private func open(_ i: Item) { model.open(i) }
    private func head(_ t: String) -> some View { Text(t).font(.jakarta(13, .bold)).foregroundStyle(Color.muted).textCase(nil) }
    private func row(_ i: Item, _ said: String, dim: Bool = false, open: (() -> Void)?, @ViewBuilder menu: @escaping () -> some View) -> some View {
        HStack(spacing: 4) {
            Button { open?() } label: { ItemRow(item: i, said: said, lines: 2) }.buttonStyle(.plain).disabled(open == nil).opacity(dim ? 0.6 : 1)
            Menu { menu() } label: { Image(systemName: "ellipsis").foregroundStyle(Color.muted).frame(width: 36, height: 40).contentShape(Rectangle()) }.accessibilityLabel("What to do with \(i.title)")
        }
        .listRowBackground(Color.panel).listRowSeparatorTint(Color.line).contextMenu { menu() }
    }
}

/// Changes a link that is there already.
struct LinkView: View {
    @Environment(AppModel.self) private var model
    @Environment(\.dismiss) private var dismiss
    let link: Link
    @State private var title = ""
    @State private var message = ""
    @State private var ends = false
    @State private var day = Date.now
    @State private var picked = false
    @State private var locked = false
    @State private var password = ""
    @State private var limited = false
    @State private var views = 10
    @State private var notify = false
    @State private var comments = false
    @State private var writing = false
    @State private var room = 50.0
    @State private var files = 1000
    @State private var busy = false
    @State private var wrong: String?
    private var asks: Bool { link.kind == "request" }
    private var past: Bool { link.expires > 0 && Double(link.expires) <= Date.now.timeIntervalSince1970 }
    private var used: Bool { link.maxViews > 0 && link.views >= link.maxViews }
    var body: some View {
        NavigationStack {
            form.canvas().navigationTitle("Change the link").navigationBarTitleDisplayMode(.inline)
                .toolbar { ToolbarItem(placement: .cancellationAction) { Button("Cancel") { dismiss() } } }
        }
        .presentationDetents([.large]).onAppear(perform: fill)
    }
    private var form: some View {
        Form {
            if past || used { Section { Label(past ? "It ended on \(Say.day(link.expires)). With a later day it works again." : "It was opened \(Say.many(link.views, "time")), and more weren’t allowed. With a higher limit it works again.", systemImage: "clock").foregroundStyle(Color.warn) }.listRowBackground(Color.panel) }
            Section {
                LabeledContent("Title") { TextField("Title", text: $title).multilineTextAlignment(.trailing) }
                TextField("A few words for whoever opens it", text: $message, axis: .vertical).lineLimit(1...4)
            }.listRowBackground(Color.panel)
            Section {
                Toggle("Stops working", isOn: $ends.animation())
                if ends { DatePicker("After", selection: Binding { day } set: { day = $0; picked = true }, in: Date.now..., displayedComponents: .date) }
                Toggle("Password", isOn: $locked.animation())
                if locked { TextField("Password", text: $password, prompt: Text(link.password ? "As it was" : "Password")).autocorrectionDisabled().textInputAutocapitalization(.never) }
                if !asks {
                    Toggle("View limit", isOn: $limited.animation())
                    if limited { Stepper(value: $views, in: 1...max(1000, link.maxViews)) { VStack(alignment: .leading, spacing: 2) { Text("\(views) views"); Text("Opened \(Say.many(link.views, "time")) so far").font(.jakarta(12.5)).foregroundStyle(Color.muted) } } }
                }
                Toggle(asks ? "Tell me when something comes" : "Tell me when it’s opened", isOn: $notify)
            } footer: { Text("The link itself stays the same, wherever you have sent it.").font(.jakarta(12.5)) }.listRowBackground(Color.panel)
            if link.pages, link.kind == "files", link.comments != nil || link.writing != nil {
                Section {
                    if link.comments != nil { Toggle("Comments", isOn: $comments) }
                    if link.writing != nil { Toggle("Writing", isOn: $writing) }
                } footer: { Text("Comments: whoever has the link can say something about the page.\nWriting: they can change the page, at the same moment as you.").font(.jakarta(12.5)) }.listRowBackground(Color.panel)
            }
            if asks {
                Section {
                    LabeledContent("At most so many GB") { TextField("GB", value: $room, format: .number).keyboardType(.decimalPad).multilineTextAlignment(.trailing) }
                    LabeledContent("At most so many files") { TextField("Files", value: $files, format: .number).keyboardType(.numberPad).multilineTextAlignment(.trailing) }
                } footer: { Text("\(Say.many(link.files ?? 0, "file")) came so far, \(Say.size(link.bytes ?? 0)).").font(.jakarta(12.5)) }.listRowBackground(Color.panel)
            }
            if let wrong { Text(wrong).foregroundStyle(Color.bad).listRowBackground(Color.panel) }
            Button { save() } label: { Label(busy ? "One moment …" : "Save", systemImage: "checkmark").frame(maxWidth: .infinity) }.buttonStyle(PrimaryPill())
                .disabled(busy || title.trimmingCharacters(in: .whitespaces).isEmpty || (locked && password.isEmpty && !link.password) || (asks && (room <= 0 || files < 1))).listRowBackground(Color.clear).listRowInsets(EdgeInsets())
        }
        .font(.jakarta(15)).tint(Color.accent)
    }
    private func fill() {
        (title, message, ends, locked, limited, notify, comments, writing) = (link.title, link.message, link.expires > 0, link.password, link.maxViews > 0, link.notify, link.comments ?? false, link.writing ?? false)
        day = link.expires > 0 && !past ? Date(timeIntervalSince1970: Double(link.expires)) : .now.addingTimeInterval(7 * 86400)
        if link.maxViews > 0 { views = link.maxViews }
        if let m = link.maxBytes, m > 0 { room = Double(m) / 1e9 }
        if let m = link.maxFiles, m > 0 { files = Int(m) }
    }
    private func save() {
        guard let s = model.server else { return }
        var q = LinkSaid(link)
        (q.title, q.message, q.notify) = (title, message, notify)
        q.expires = !ends ? 0 : link.expires > 0 && !past && !picked ? link.expires : Int64((Calendar.current.date(bySettingHour: 23, minute: 59, second: 59, of: day) ?? day).timeIntervalSince1970)
        q.password = !locked ? (link.password ? "" : nil) : password.isEmpty ? nil : password
        q.views = limited && !asks ? views : 0
        if link.pages, link.kind == "files" { (q.comments, q.writing) = (link.comments == nil ? nil : comments, link.writing == nil ? nil : writing) }
        if asks { (q.maxBytes, q.maxFiles) = (Int64((room * 1e9).rounded()), Int64(files)) }
        busy = true
        wrong = nil
        Task {
            defer { busy = false }
            do {
                try await s.tell("PUT", "/api/shares/\(link.id)", q)
                UINotificationFeedbackGenerator().notificationOccurred(.success)
                model.toast(link.off ? "Saved. The link is still paused." : "Saved")
                model.changed()
                dismiss()
            } catch { let t = Trouble.of(error); if t.code == "signin" { dismiss(); model.oops(error) } else { wrong = t.localizedDescription } }
        }
    }
}
