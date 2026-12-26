import FileProvider
import SwiftUI

struct MoreView: View {
    @Environment(AppModel.self) private var model
    @State private var adding = false
    var body: some View {
        List {
            Section {
                ForEach(Accounts.all) { a in
                    Button { if a.id != model.account?.id { model.use(a); model.tab = .home } } label: {
                        HStack(spacing: 13) {
                            Text(String(a.person.prefix(1)).uppercased()).font(.jakarta(17, .heavy)).foregroundStyle(.white).frame(width: 42, height: 42).background(Circle().fill(.brand))
                            VStack(alignment: .leading, spacing: 2) { Text(a.person).font(.jakarta(16, .bold)).foregroundStyle(Color.strong); Text(a.host).font(.jakarta(12.5)).foregroundStyle(Color.muted).lineLimit(1).truncationMode(.middle) }
                            Spacer()
                            if a.id == model.account?.id { Image(systemName: "checkmark").font(.system(size: 14, weight: .bold)).foregroundStyle(Color.accentText).accessibilityLabel("In use") }
                        }.contentShape(Rectangle())
                    }.buttonStyle(.plain)
                }
                Button { adding = true } label: { Label("Another Attic", systemImage: "plus").font(.jakarta(15, .semibold)).foregroundStyle(Color.accentText) }
            }.listRowBackground(Color.panel).listRowSeparatorTint(Color.line)
            Section { line("On this device", "arrow.down.circle", .kept); line("To do", "checklist", .web("todo", "To do")); line("Shares", "link", .shares); line("Favorites", "star", .favorites); line("Trash", "trash", .trash); line("Activity", "waveform.path.ecg", .web("activity", "Activity")) }
            Section {
                if model.me?.role == "owner" { line("This server", "server.rack", .web("system", "This server")); line("People", "person.2", .web("people", "People")) }
                line("Account", "person.crop.circle", .web("account", "Account"))
            }
            Section { line("Settings", "gearshape", .settings); line("Help", "lightbulb", .web("help", "Help")) }
        }
        .canvas().navigationTitle("More").sheet(isPresented: $adding) { SignInView(more: true) }
    }
    private func line(_ name: String, _ symbol: String, _ r: Route) -> some View {
        NavigationLink(value: r) { Label { Text(name).font(.jakarta(15.5, .semibold)).foregroundStyle(Color.strong) } icon: { Image(systemName: symbol).foregroundStyle(Color.accentText) } }.listRowBackground(Color.panel).listRowSeparatorTint(Color.line)
    }
}

struct SettingsView: View {
    @Environment(AppModel.self) private var model
    @Environment(Lock.self) private var lock
    @Environment(Kept.self) private var kept
    @State private var out = false
    @State private var inFiles = Files.on
    var body: some View {
        @Bindable var model = model
        Form {
            Section("Look") { Picker("Appearance", selection: $model.appearance) { ForEach(Appearance.allCases) { Text($0.label).tag($0) } }.pickerStyle(.segmented).listRowBackground(Color.panel) }
            Section {
                Toggle("Ask for \(Lock.name)", isOn: Binding { lock.on } set: { v in Task { if await Owner.ask(v ? "Lock Attic" : "Turn off the lock") { lock.on = v } } })
            } footer: { Text("When the app is opened, and after a minute in the background.").font(.jakarta(12.5)) }.listRowBackground(Color.panel)
            Section {
                Toggle("Show in the Files app", isOn: $inFiles).onChange(of: inFiles) { Files.on = inFiles; Files.domains() }
            } footer: { Text("Then Attic stands beside iCloud Drive in Files, and in every app that opens or saves files. The lock doesn’t count there.").font(.jakarta(12.5)) }.listRowBackground(Color.panel)
            Section("Room") { LabeledContent("Kept on this device", value: Say.size(kept.size)); Button("Forget what was looked at") { Last.forget(); model.toast("Done") } }.listRowBackground(Color.panel)
            if let a = model.account {
                Section { Button("Sign out of \(a.host)", role: .destructive) { out = true } } footer: { Text("Attic \(Bundle.main.object(forInfoDictionaryKey: "CFBundleShortVersionString") as? String ?? "") (\(Bundle.main.object(forInfoDictionaryKey: "CFBundleVersion") as? String ?? ""))").font(.jakarta(12.5)) }.listRowBackground(Color.panel)
            }
        }
        .font(.jakarta(15)).tint(Color.accent).canvas().navigationTitle("Settings").navigationBarTitleDisplayMode(.inline)
        .confirmationDialog("Sign out?", isPresented: $out, titleVisibility: .visible) { Button("Sign out", role: .destructive) { if let a = model.account { Task { await model.signOut(a) } } } } message: { Text("What is kept on this device goes away here. In Attic it stays.") }
    }
}

/// Attic in Apple's Files app: one place there for each Attic somebody is signed in to.
@MainActor enum Files {
    static var on: Bool { get { Accounts.defaults.object(forKey: "files") as? Bool ?? true } set { Accounts.defaults.set(newValue, forKey: "files") } }
    static func domains() {
        let want = on ? Accounts.all : []
        Task {
            guard let have = try? await NSFileProviderManager.domains() else { return }
            for d in have where !want.contains(where: { $0.id == d.identifier.rawValue }) {
                _ = try? await NSFileProviderManager.remove(d, mode: .removeAll)
                for e in ["", "-wal", "-shm"] { try? FileManager.default.removeItem(at: Accounts.folder.appending(path: "files-\(d.identifier.rawValue).db\(e)")) }
            }
            for a in want {
                let name = want.filter { $0.host == a.host }.count > 1 ? "\(a.person), \(a.host)" : a.host
                if have.first(where: { $0.identifier.rawValue == a.id })?.displayName != name { try? await NSFileProviderManager.add(NSFileProviderDomain(identifier: .init(a.id), displayName: name)) }
            }
        }
    }
    /// Something has changed here: Files looks, too.
    static func changed(_ a: Account) { if on { NSFileProviderManager(for: NSFileProviderDomain(identifier: .init(a.id), displayName: ""))?.signalEnumerator(for: .workingSet) { _ in } } }
}
