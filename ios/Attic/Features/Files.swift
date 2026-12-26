import SwiftUI

/// What can be done with a thing, wherever it stands.
struct ItemMenu: View {
    @Environment(AppModel.self) private var model
    @Environment(Kept.self) private var kept
    let item: Item
    let more: (ItemAction) -> Void
    var body: some View {
        if !item.place.far { Button("Share", systemImage: "link") { model.sharing = ShareDraft(items: [item]) } }
        if !item.folder { Button("Send a copy", systemImage: "square.and.arrow.up") { more(.send(item)) } }
        Button(kept.has(item) ? "Remove from this device" : "Keep on this device", systemImage: kept.has(item) ? "xmark.circle" : "arrow.down.circle") { kept.flip(item) }
        Button(item.star ? "No favorite any more" : "Favorite", systemImage: item.star ? "star.slash" : "star") {
            model.act { struct Q: Encodable { var space: String, path: String, on: Bool }; try await model.server?.tell("POST", "/api/favorites", Q(space: item.space, path: item.path, on: !item.star)); model.changed() }
        }
        Divider()
        if item.free {
            Button("Rename", systemImage: "pencil") { more(.rename(item)) }
            Button("Move", systemImage: "folder") { more(.move([item])) }
        }
        if !item.folder, !item.look { Button(item.versions > 0 ? "Earlier versions (\(item.versions))" : "Earlier versions", systemImage: "clock.arrow.circlepath") { model.go(.versions(item)) } }
        if item.free {
            Button("Copy", systemImage: "doc.on.doc") { model.act { let _: Paths = try await model.server!.send("POST", "/api/copy", Things(items: [item.place], to: item.place.up)); model.changed() } }
            Divider()
            Button("Throw away", systemImage: "trash", role: .destructive) { model.trash([item]) }
        } else {
            let to = item.isPage ? Place(space: "mine", path: "Documents") : .mine
            Button(item.isPage ? "Copy to my documents" : "Copy to my files", systemImage: "doc.on.doc") {
                model.act { let _: Paths = try await model.server!.send("POST", "/api/copy", Things(items: [item.place], to: to)); model.changed(); model.toast("“\(Say.brief(item.title))” is in \(item.isPage ? "your documents" : "My files")") }
            }
            if item.root {
                Divider()
                Button("Leave", systemImage: "rectangle.portrait.and.arrow.right", role: .destructive) { more(.leave(item)) }
            }
        }
    }
}
enum ItemAction: Identifiable {
    case rename(Item), move([Item]), send(Item), leave(Item)
    var id: String { switch self { case .rename(let i): "r\(i.id)"; case .move(let l): "m\(l.map(\.id))"; case .send(let i): "s\(i.id)"; case .leave(let i): "l\(i.id)" } }
}

extension AppModel {
    func trash(_ items: [Item]) {
        guard let server else { return }
        act {
            let gone: IDs = try await server.send("POST", "/api/trash", Things(items: items.map(\.place)))
            self.changed()
            self.toast(items.count == 1 ? "“\(Say.brief(items[0].title))” is in the trash" : "\(Say.many(items.count, "thing")) are in the trash", undo: {
                self.act { try await server.tell("POST", "/api/trash/restore", gone); self.changed() }
            })
        }
    }
}

/// The windows that belong to the menu: renaming, moving, sending.
struct Actions: ViewModifier {
    @Environment(AppModel.self) private var model
    @Binding var action: ItemAction?
    @State private var name = ""
    @State private var renaming: Item?
    @State private var moving: [Item]?
    @State private var sending: URL?
    @State private var leaving: Item?
    func body(content: Content) -> some View {
        content
            .onChange(of: action?.id) {
                switch action {
                case .rename(let i): name = i.title; renaming = i
                case .move(let l): moving = l
                case .send(let i): model.act { model.toast("Getting “\(Say.brief(i.name))” …"); sending = try await model.kept.local(i) }
                case .leave(let i): leaving = i
                case nil: return
                }
                action = nil
            }
            .modifier(Leaving(item: $leaving))
            .alert("Rename", isPresented: Binding { renaming != nil } set: { if !$0 { renaming = nil } }, presenting: renaming) { i in
                TextField("Name", text: $name).autocorrectionDisabled()
                Button("Cancel", role: .cancel) {}
                Button("Rename") {
                    let new = i.isPage ? name + ".md" : name
                    if new != i.name, !name.isEmpty { model.act { let _: Paths = try await model.server!.send("POST", "/api/move", Things(items: [i.place], to: i.place.up, name: new)); model.changed() } }
                }
            }
            .sheet(isPresented: Binding { moving != nil } set: { if !$0 { moving = nil } }) {
                if let list = moving {
                    PickFolder(title: list.count == 1 ? "Move “\(Say.brief(list[0].title, 24))”" : "Move \(Say.many(list.count, "thing"))", yes: "Move here", from: list[0].place.up, not: Set(list.filter(\.folder).map(\.id))) { to in
                        model.act { let _: Paths = try await model.server!.send("POST", "/api/move", Things(items: list.map(\.place), to: to)); model.changed(); model.toast("Moved to \(Say.brief(to.name))") }
                    }
                }
            }
            .sheet(isPresented: Binding { sending != nil } set: { if !$0 { sending = nil } }) { if let u = sending { ShareSheet(items: [u]).presentationDetents([.medium, .large]) } }
    }
}

/// Asks before something others share goes off one's own list.
struct Leaving: ViewModifier {
    @Environment(AppModel.self) private var model
    @Binding var item: Item?
    func body(content: Content) -> some View {
        content.alert("Leave “\(Say.brief(item?.title ?? ""))”?", isPresented: Binding { item != nil } set: { if !$0 { item = nil } }, presenting: item) { i in
            Button("Cancel", role: .cancel) {}
            Button("Leave", role: .destructive) { model.act {
                try await model.server!.tell("DELETE", "/api/with/\(i.space.dropFirst(5))") // "with-7"
                model.changed()
                model.toast("“\(Say.brief(i.title))” isn’t in your list any more")
            } }
        } message: { i in Text("You don’t see it any more, until \(i.by.isEmpty ? "its owner" : i.by) shares it with you again. Nothing in it is deleted.") }
    }
}

struct ShareSheet: UIViewControllerRepresentable {
    let items: [Any]
    func makeUIViewController(context: Context) -> UIActivityViewController { UIActivityViewController(activityItems: items, applicationActivities: nil) }
    func updateUIViewController(_: UIActivityViewController, context: Context) {}
}

enum Order: String, CaseIterable { case name = "Name", time = "Newest first", size = "Largest first" }

/// Things under each other or side by side, with everything one can do with them.
struct Listing: View {
    @Environment(AppModel.self) private var model
    let items: [Item]
    var place = false
    let reload: () async -> Void
    @AppStorage("grid") private var grid = false
    @State private var action: ItemAction?
    @State private var chosen: Set<String> = []
    @Environment(\.editMode) private var edit
    @Environment(\.horizontalSizeClass) private var width
    private var picked: [Item] { items.filter { chosen.contains($0.id) } }
    var body: some View {
        Group {
            if grid, edit?.wrappedValue.isEditing != true {
                ScrollView {
                    LazyVGrid(columns: [GridItem(.adaptive(minimum: width == .regular ? 215 : 150, maximum: width == .regular ? 320 : 230), spacing: 14, alignment: .top)], spacing: 18) {
                        ForEach(items) { i in
                            Button { model.open(i, in: items) } label: { GridCell(item: i) }.buttonStyle(.plain).contextMenu { ItemMenu(item: i) { action = $0 } }
                        }
                    }
                    .padding(16)
                }
            } else {
                List(selection: $chosen) {
                    ForEach(items) { i in
                        HStack(spacing: 4) {
                            Button { model.open(i, in: items) } label: { ItemRow(item: i, place: place) }.buttonStyle(.plain)
                            if edit?.wrappedValue.isEditing != true {
                                Menu { ItemMenu(item: i) { action = $0 } } label: { Image(systemName: "ellipsis").foregroundStyle(Color.muted).frame(width: 36, height: 40).contentShape(Rectangle()) }.accessibilityLabel("What to do with \(i.title)")
                            }
                        }
                        .listRowBackground(Color.panel).listRowSeparatorTint(Color.line).listRowInsets(EdgeInsets(top: 6, leading: 14, bottom: 6, trailing: 8))
                        .alignmentGuide(.listRowSeparatorLeading) { _ in 53 }
                        .contextMenu { ItemMenu(item: i) { action = $0 } }
                        .swipeActions(edge: .trailing) {
                            if i.free { Button("Throw away", systemImage: "trash", role: .destructive) { model.trash([i]) } }
                            if !i.place.far { Button("Share", systemImage: "link") { model.sharing = ShareDraft(items: [i]) }.tint(Color.accent) }
                        }
                    }
                }
                .listStyle(.insetGrouped)
            }
        }
        .canvas()
        .refreshable { await reload() }
        .modifier(Actions(action: $action))
        .toolbar {
            if edit?.wrappedValue.isEditing == true {
                ToolbarItemGroup(placement: .bottomBar) {
                    Button("Share", systemImage: "link") { model.sharing = ShareDraft(items: picked); stop() }.disabled(chosen.isEmpty || picked.contains(where: \.place.far))
                    Spacer()
                    Button("Move", systemImage: "folder") { action = .move(picked); stop() }.disabled(chosen.isEmpty || !picked.allSatisfy(\.free))
                    Spacer()
                    Text(chosen.isEmpty ? "Choose something" : "\(chosen.count) chosen").font(.jakarta(13, .semibold))
                    Spacer()
                    Button("Keep on this device", systemImage: "arrow.down.circle") { for i in picked where !model.kept.has(i) { model.kept.flip(i) }; stop() }.disabled(chosen.isEmpty)
                    Spacer()
                    Button("Throw away", systemImage: "trash", role: .destructive) { model.trash(picked); stop() }.disabled(chosen.isEmpty || !picked.allSatisfy(\.free))
                }
            }
        }
    }
    private func stop() { chosen = []; edit?.wrappedValue = .inactive }
}

struct FilesHome: View {
    @Environment(AppModel.self) private var model
    var body: some View {
        List {
            Section {
                place(.mine, "My files", "folder", "Only you see these")
                place(.shared, "Shared", "person.2", "Everybody who lives here sees these")
            }
            Section {
                line("Favorites", "star", .favorites); line("Recent", "clock", .recent); line("On this device", "arrow.down.circle", .kept); line("Trash", "trash", .trash)
            }
            if let m = model.me {
                Section { VStack(alignment: .leading, spacing: 8) {
                    HStack { Text("\(Say.size(m.used)) used"); Spacer(); Text("\(Say.size(max(0, m.quota > 0 ? m.quota - m.used : m.free))) free") }.font(.jakarta(13, .medium)).foregroundStyle(Color.muted)
                    GradientBar(value: Double(m.used) / Double(max(1, m.quota > 0 ? m.quota : m.used + m.free)))
                }.padding(.vertical, 6).listRowBackground(Color.panel) }
            }
        }
        .listStyle(.insetGrouped).canvas().navigationTitle("Files").toolbar { ToolbarItem(placement: .primaryAction) { AddMenu(to: .mine) } }
    }
    private func place(_ p: Place, _ name: String, _ symbol: String, _ said: String) -> some View {
        NavigationLink(value: Route.folder(p)) {
            HStack(spacing: 13) {
                Image(systemName: symbol).font(.system(size: 18, weight: .medium)).foregroundStyle(.white).frame(width: 42, height: 42).background(RoundedRectangle(cornerRadius: 12, style: .continuous).fill(LinearGradient(colors: Kind.folder.colors, startPoint: .topLeading, endPoint: .bottomTrailing)))
                VStack(alignment: .leading, spacing: 2) { Text(name).font(.jakarta(16, .bold)).foregroundStyle(Color.strong); Text(said).font(.jakarta(12.5)).foregroundStyle(Color.muted) }
            }.padding(.vertical, 4)
        }.listRowBackground(Color.panel).listRowSeparatorTint(Color.line)
    }
    private func line(_ name: String, _ symbol: String, _ r: Route) -> some View {
        NavigationLink(value: r) { Label { Text(name).font(.jakarta(15.5, .semibold)).foregroundStyle(Color.strong) } icon: { Image(systemName: symbol).foregroundStyle(Color.accentText) } }.listRowBackground(Color.panel).listRowSeparatorTint(Color.line)
    }
}

struct FolderView: View {
    @Environment(AppModel.self) private var model
    let place: Place
    @State private var items: [Item]?
    @State private var look = false
    @State private var wrong: String?
    @AppStorage("grid") private var grid = false
    @AppStorage("order") private var order = Order.name
    @State private var edit: EditMode = .inactive
    var body: some View {
        Group {
            if let items {
                if items.isEmpty {
                    ScrollView { EmptyNote(symbol: "folder", title: "Nothing in here yet", text: look ? "" : "The plus at the top puts something in.").padding(.top, 60) }.refreshable { await load() }.canvas()
                } else { Listing(items: sorted(items), reload: load) }
            } else if let wrong { ScrollView { EmptyNote(symbol: "wifi.exclamationmark", title: wrong, text: Away.hint + (model.kept.chosen.isEmpty ? "" : " What you keep on this device is there all the same, under More."), again: { Task { await load() } }).padding(.top, 60) }.canvas() } else { ProgressView().frame(maxWidth: .infinity, maxHeight: .infinity).background(Color.canvas) }
        }
        .environment(\.editMode, $edit)
        .navigationTitle(place.name).navigationBarTitleDisplayMode(place.path.isEmpty ? .large : .inline)
        .toolbar {
            if !look { ToolbarItem(placement: .primaryAction) { AddMenu(to: place) } }
            ToolbarItem(placement: .primaryAction) {
                if edit.isEditing { Button("Done") { edit = .inactive }.font(.jakarta(15, .bold)) } else {
                    Menu {
                        Button("Choose several", systemImage: "checkmark.circle") { edit = .active }
                        Picker("Look", selection: $grid) { Label("List", systemImage: "list.bullet").tag(false); Label("Pictures", systemImage: "square.grid.2x2").tag(true) }
                        Picker("Order", selection: $order) { ForEach(Order.allCases, id: \.self) { Text($0.rawValue).tag($0) } }
                    } label: { Image(systemName: "ellipsis.circle") }.accessibilityLabel("Look and order")
                }
            }
        }
        .toolbar(edit.isEditing ? .hidden : .automatic, for: .tabBar)
        .task(id: model.changes) { await load() }
        .dropDestination(for: URL.self) { urls, _ in if look { return false }; model.uploads.add(urls.filter(\.isFileURL).map { .init(file: $0, name: $0.lastPathComponent, ours: false) }, to: place); return true }
    }
    private func load() async {
        do { try await model.look("/api/files", place.query, fresh: items == nil) { (l: Inside) in items = l.items; look = l.look ?? false; wrong = nil } } catch {
            let t = Trouble.of(error)
            if t.code == "cancelled" { return }
            if t.code == "signin" { model.oops(error) } else if items == nil || t.code == "gone" { items = nil; wrong = t.localizedDescription } else { model.oops(error) }
        }
    }
    private func sorted(_ l: [Item]) -> [Item] {
        l.sorted { a, b in
            if a.folder != b.folder { return a.folder }
            return switch order { case .time where a.time != b.time: a.time > b.time; case .size where a.size != b.size && !a.folder: a.size > b.size; default: a.name.localizedStandardCompare(b.name) == .orderedAscending }
        }
    }
}

/// Favorites, and what is new.
struct ListView: View {
    @Environment(AppModel.self) private var model
    let title: LocalizedStringKey, address: String, symbol: String, nothing: String, text: String
    @State private var items: [Item]?
    @State private var wrong: String?
    var body: some View {
        Group {
            if let items, !items.isEmpty { Listing(items: items, place: true, reload: load) } else {
                ScrollView { Group { if items != nil { EmptyNote(symbol: symbol, title: nothing, text: text) } else if let wrong { EmptyNote(symbol: "wifi.exclamationmark", title: wrong, text: Away.hint, again: { Task { await load() } }) } else { ProgressView() } }.padding(.top, 60).frame(maxWidth: .infinity) }.canvas()
            }
        }
        .navigationTitle(title).navigationBarTitleDisplayMode(.inline).task(id: model.changes) { await load() }
    }
    private func load() async {
        do { try await model.look(address, fresh: items == nil) { (l: Items<Item>) in items = l.items } } catch { let t = Trouble.of(error); if t.code == "signin" { model.oops(error) } else if t.code != "cancelled" { wrong = t.localizedDescription } }
    }
}

struct VersionsView: View {
    @Environment(AppModel.self) private var model
    @Environment(\.dismiss) private var dismiss
    struct Version: Decodable, Identifiable, Sendable { var id: String, size: Int64, time: Int64, at: Int64, by: String }
    let item: Item
    @State private var list: [Version]?
    @State private var asked: Version?
    var body: some View {
        List {
            if let list {
                if list.isEmpty { Text("There are none. One is kept whenever this file is replaced.").foregroundStyle(Color.muted).listRowBackground(Color.panel) }
                ForEach(list) { v in
                    HStack { VStack(alignment: .leading, spacing: 2) { Text(Say.exact(v.time)).font(.jakarta(15, .semibold)).foregroundStyle(Color.strong); Text("\(Say.size(v.size)) · replaced \(Say.when(v.at).lowercased())\(v.by.isEmpty ? "" : " by \(v.by)")").font(.jakarta(12.5)).foregroundStyle(Color.muted) }; Spacer(); Button("Bring back") { asked = v }.buttonStyle(GlassPill(large: false)) }.listRowBackground(Color.panel)
                }
            } else { ProgressView().listRowBackground(Color.panel) }
        }
        .canvas().navigationTitle("Earlier versions").navigationBarTitleDisplayMode(.inline)
        .task { do { list = try await (model.server!.get("/api/versions", item.place.query) as Items<Version>).items } catch { model.oops(error) } }
        .confirmationDialog("Bring this version back?", isPresented: Binding { asked != nil } set: { if !$0 { asked = nil } }, titleVisibility: .visible, presenting: asked) { v in
            Button("Bring it back") { model.act { try await model.server!.tell("POST", "/api/versions/\(v.id)/restore"); model.changed(); model.toast("It is back. What was there is an earlier version now."); dismiss() } }
        } message: { _ in Text("What is there now becomes an earlier version. Nothing is lost.") }
    }
}

struct TrashView: View {
    @Environment(AppModel.self) private var model
    @Environment(\.webAuthenticationSession) private var web
    struct Gone: Decodable, Identifiable, Sendable { var id: String, space: String, path: String, name: String, folder: Bool, size: Int64, at: Int64, by: String, until: Int64 }
    private struct Drop: Encodable { var ids: [String]?; var all: Bool? }
    @State private var list: [Gone]?
    @State private var asked: String?
    @State private var empty = false
    @State private var busy = false
    var body: some View {
        List {
            if let list, !list.isEmpty {
                Section {
                    ForEach(list) { g in
                        HStack(spacing: 4) {
                            ItemRow(item: Item(space: g.space, path: g.path, name: g.name, folder: g.folder, size: g.size), said: "\(Say.size(g.size)) · \(Say.many(max(0, Int((Double(g.until) - Date.now.timeIntervalSince1970) / 86400) + 1), "day")) left\(g.space == "shared" && !g.by.isEmpty ? " · \(g.by)" : "")", far: true)
                            Button("Bring back") { back(g) }.buttonStyle(GlassPill(large: false))
                        }
                        .listRowBackground(Color.panel).listRowSeparatorTint(Color.line)
                        .swipeActions { Button("Delete", systemImage: "trash") { asked = g.id }.tint(.red) } // (as .destructive the line would leave, and its question with it)
                        .contextMenu { Button("Bring back", systemImage: "arrow.uturn.backward") { back(g) }; Button("Delete for good", systemImage: "trash", role: .destructive) { asked = g.id } }
                        .confirmationDialog("Delete it for good?", isPresented: Binding { asked == g.id } set: { if !$0, asked == g.id { asked = nil } }, titleVisibility: .visible) {
                            Button("Delete for good", role: .destructive) { drop(Drop(ids: [g.id]), "“\(Say.brief(g.name))” is deleted for good") }
                        } message: { Text("Nobody can bring “\(Say.brief(g.name))” back.") }
                    }
                } header: {
                    HStack {
                        Text("\(Say.many(list.count, "thing")) · \(Say.size(list.reduce(0) { $0 + $1.size }))").font(.jakarta(14, .semibold)).foregroundStyle(Color.muted)
                        Spacer()
                        Button { empty = true } label: { ZStack { Label("Empty the trash", systemImage: "trash").opacity(busy ? 0 : 1); if busy { ProgressView() } } }.buttonStyle(GlassPill(large: false)).disabled(busy)
                            .confirmationDialog("Empty the trash?", isPresented: $empty, titleVisibility: .visible) {
                                Button("Delete for good", role: .destructive) { drop(Drop(all: true), "The trash is empty") }
                            } message: { Text("\(Say.many(list.count, "thing")) will be deleted for good\(list.contains { $0.space == "shared" } ? ", also what others threw away in Shared" : ""). Nobody can bring that back.") }
                    }
                    .textCase(nil).padding(.bottom, 8)
                } footer: { Text("Everything here is deleted for good after 30 days. To delete one thing now, swipe it to the left.").font(.jakarta(12.5)) }
            } else if list != nil { EmptyNote(symbol: "trash", title: "The trash is empty", text: "What you delete stays here for 30 days.").listRowBackground(Color.clear) } else { ProgressView().frame(maxWidth: .infinity).listRowBackground(Color.clear) }
        }
        .canvas().navigationTitle("Trash").navigationBarTitleDisplayMode(.inline).refreshable { await load() }.task(id: model.changes) { await load() }
    }
    private func load() async { do { list = try await (model.server!.get("/api/trash") as Items<Gone>).items } catch { model.oops(error) } }
    private func back(_ g: Gone) { model.act { try await model.server!.tell("POST", "/api/trash/restore", IDs(ids: [g.id])); model.changed(); model.toast("“\(Say.brief(g.name))” is back") } }
    private func drop(_ what: Drop, _ said: String) {
        guard let server = model.server else { return }
        busy = true
        model.act {
            defer { busy = false }
            do { try await Presence.sure(server, "Delete it for good", web) { try await server.tell("DELETE", "/api/trash", what) } } catch let t as Trouble where t.code == "cancelled" { return model.toast("Nothing was deleted") }
            model.changed()
            model.toast(said)
        }
    }
}
