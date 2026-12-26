import BackgroundTasks
import PhotosUI
import SwiftUI
import UniformTypeIdentifiers
import VisionKit

/// What is on its way into Attic. One after the other; a broken connection is waited for.
@MainActor @Observable final class Uploads {
    struct Source { var file: URL, name: String, ours: Bool } // ours: a copy that is deleted afterwards
    enum State: Equatable { case waits, runs, done, asks, bad(String) }
    @MainActor @Observable final class Job: Identifiable {
        let id = UUID(), source: Source, to: Place, server: Server, size: Int64 // server: whose Attic it goes to, also when somebody looks at another one meanwhile
        var how = "ask"
        var sent: Int64 = 0
        var state = State.waits
        init(_ s: Source, to p: Place, on a: Server) { source = s; to = p; server = a; size = Int64((try? s.file.resourceValues(forKeys: [.fileSizeKey]).fileSize) ?? 0) }
    }
    private(set) var jobs: [Job] = []
    /// While pictures are copied out of the photo library
    var preparing = 0
    @ObservationIgnored weak var model: AppModel?
    @ObservationIgnored private var running: Task<Void, Never>?

    var open: [Job] { jobs.filter { $0.state != .done } }
    var asking: Job? { jobs.first { $0.state == .asks } }
    var part: Double { let all = jobs.reduce(0) { $0 + max($1.size, 1) }; return all == 0 ? 0 : Double(jobs.reduce(0) { $0 + ($1.state == .done ? max($1.size, 1) : $1.sent) }) / Double(all) }

    func add(_ s: [Source], to: Place) {
        guard let server = model?.server else { return }
        if jobs.allSatisfy({ $0.state == .done }) { jobs = [] }
        jobs += s.map { Job($0, to: to, on: server) }
        remember()
        go()
    }
    func answer(_ j: Job, _ how: String?, all: Bool) {
        for x in all ? jobs.filter({ $0.state == .asks || $0.state == .waits }) : [j] {
            if let how { x.how = how; if x.state == .asks { x.state = .waits } } else if x.state == .asks { drop(x) }
        }
        go()
    }
    func again() { for j in jobs { if case .bad = j.state { j.state = .waits; j.sent = 0 } }; go() }
    func clear() { running?.cancel(); running = nil; for j in jobs { tidy(j) }; jobs = []; remember() }
    /// Somebody signs out: nothing of theirs stays on the device.
    func forget(_ a: Account) {
        stop(a)
        for j in jobs where j.server.account.who == a.who { tidy(j) }
        for l in later where l.who == a.who { try? FileManager.default.removeItem(at: l.url.deletingLastPathComponent()) }
        jobs.removeAll { $0.server.account.who == a.who }
        later.removeAll { $0.who == a.who }
        remember()
        go()
    }
    /// Somebody was signed out from elsewhere: it goes on when they are back.
    func park(_ a: Account) {
        stop(a)
        later += jobs.filter { $0.server.account.who == a.who }.compactMap(Left.init)
        jobs.removeAll { $0.server.account.who == a.who }
        remember()
        go()
    }
    private func stop(_ a: Account) { if jobs.contains(where: { $0.state == .runs && $0.server.account.who == a.who }) { running?.cancel(); running = nil } }
    private func drop(_ j: Job) { tidy(j); jobs.removeAll { $0.id == j.id }; remember() }
    private func tidy(_ j: Job) { if j.source.ours { try? FileManager.default.removeItem(at: j.source.file.deletingLastPathComponent()) } }

    // MARK: when iOS closes the app in the middle of it

    /// What isn't through yet. Only what is a copy of ours: other apps' files can't be read again.
    private struct Left: Codable {
        var who: String, file: String, name: String, to: Place, how: String
        @MainActor init?(_ j: Job) {
            guard j.source.ours, j.state != .done else { return nil }
            (who, file, name, to, how) = (j.server.account.who, "\(j.source.file.deletingLastPathComponent().lastPathComponent)/\(j.source.file.lastPathComponent)", j.source.name, j.to, j.how)
        }
        var url: URL { URL.temporaryDirectory.appending(path: file) }
    }
    @ObservationIgnored private var later: [Left] = [] // of people who aren't signed in at the moment
    @ObservationIgnored private var looked = false
    private func remember() {
        let left = later + jobs.compactMap(Left.init)
        UserDefaults.standard.set(left.isEmpty ? nil : try? JSONEncoder().encode(left), forKey: "uploads")
    }
    /// Goes on with it. The server still has the part that came through.
    func goOn() {
        if !looked {
            looked = true
            later = UserDefaults.standard.data(forKey: "uploads").flatMap { try? JSONDecoder().decode([Left].self, from: $0) } ?? []
            // copies nobody waits for any more: the app was closed before they were in the list
            let wanted = Set(later.map { $0.url.deletingLastPathComponent().lastPathComponent }), tmp = URL.temporaryDirectory
            for n in (try? FileManager.default.contentsOfDirectory(atPath: tmp.path(percentEncoded: false))) ?? [] where n.hasPrefix("up-") && !wanted.contains(n) { try? FileManager.default.removeItem(at: tmp.appending(path: n)) }
        }
        let people = Accounts.all, all = later
        later = []
        for l in all where FileManager.default.fileExists(atPath: l.url.path(percentEncoded: false)) { // else iOS needed the room
            guard let s = Server(people.first { $0.who == l.who }) else { later.append(l); continue }
            let j = Job(Source(file: l.url, name: l.name, ours: true), to: l.to, on: s)
            j.how = l.how
            jobs.append(j)
        }
        remember()
        go()
    }

    // MARK: when the app is left

    /// From iOS 26 on it may finish what it has begun, and shows on the lock screen how far it is. Before that it gets half a minute.
    @ObservationIgnored private var task: AnyObject?
    private func stay() {
        guard #available(iOS 26, *), task == nil, let app = Bundle.main.bundleIdentifier, jobs.filter({ $0.state != .done }).reduce(0, { $0 + $1.size }) > 8_000_000 else { return }
        let id = "\(app).upload.\(UUID().uuidString)", s = BGTaskScheduler.shared
        guard s.register(forTaskWithIdentifier: id, using: .main, launchHandler: { [weak self] t in MainActor.assumeIsolated { self?.stays(t) } }) else { return }
        let r = BGContinuedProcessingTaskRequest(identifier: id, title: "Uploading to Attic", subtitle: left)
        r.strategy = .fail // no room for it now: then it is as it was before
        try? s.submit(r)
    }
    private func stays(_ t: BGTask) {
        guard #available(iOS 26, *), let t = t as? BGContinuedProcessingTask, running != nil else { return t.setTaskCompleted(success: true) }
        task = t
        t.progress.totalUnitCount = 1000
        t.expirationHandler = { [weak self] in Task { @MainActor in if self?.task === t { self?.task = nil; t.setTaskCompleted(success: false) } } } // it goes on when the app is opened
        Task { while task === t { t.progress.completedUnitCount = Int64(part * 1000); t.updateTitle("Uploading to Attic", subtitle: left); try? await Task.sleep(for: .seconds(1)) } }
    }
    private func stayed(_ ok: Bool) { if #available(iOS 26, *), let t = task as? BGContinuedProcessingTask { task = nil; t.setTaskCompleted(success: ok) } }
    private var left: String { "\(Say.size(jobs.reduce(0) { $0 + ($1.state == .done ? $1.size : $1.sent) })) of \(Say.size(jobs.reduce(0) { $0 + $1.size }))\(jobs.count > 1 ? ", \(jobs.count) files" : "")" }

    private func go() {
        guard running == nil, jobs.contains(where: { $0.state == .waits }) else { return }
        // some more seconds when the app is left; what isn't through then goes on when it is opened again
        let app = UIApplication.shared, more = app.beginBackgroundTask()
        app.isIdleTimerDisabled = true
        defer { stay() }
        running = Task {
            var some = false
            while let j = jobs.first(where: { $0.state == .waits }), !Task.isCancelled {
                j.state = .runs
                do {
                    _ = try await j.server.upload(j.source.file, as: j.source.name, to: j.to, how: j.how) { n in Task { @MainActor in if j.state == .runs { j.sent = max(j.sent, min(n, j.size)) } } }
                    j.sent = j.size
                    j.state = .done
                    tidy(j)
                    remember()
                    some = true
                    if model?.server == j.server { model?.changed() }
                } catch {
                    let t = Trouble.of(error)
                    if Task.isCancelled { break }
                    if t.code == "signin", model?.server == j.server { j.state = .waits; model?.oops(error); break }
                    j.state = t.code == "exists" ? .asks : .bad(error is Trouble || t.code == "offline" ? t.localizedDescription : error.localizedDescription)
                }
            }
            app.endBackgroundTask(more)
            if Task.isCancelled, running != nil { return } // somebody signed out, and what is left has begun anew
            running = nil
            stayed(open.isEmpty)
            app.isIdleTimerDisabled = false
            if some, open.isEmpty, !jobs.isEmpty { let n = jobs.count; model?.toast(n == 1 ? "“\(Say.brief(jobs[0].source.name))” is in your attic" : "\(n) files are in your attic"); try? await Task.sleep(for: .seconds(2)); if open.isEmpty { jobs = [] } }
        }
    }
}

/// How far the uploads are, over the menu at the bottom of every page.
struct UploadsBar: View {
    @Environment(Uploads.self) private var up
    @State private var whole = false
    var body: some View {
        if up.preparing > 0 || !up.jobs.isEmpty {
            Button { whole = true } label: {
                HStack(spacing: 12) {
                    icon.frame(width: 26)
                    VStack(alignment: .leading, spacing: 5) {
                        Text(said).font(.jakarta(13.5, .bold)).foregroundStyle(Color.strong).lineLimit(1).truncationMode(.middle)
                        if up.preparing == 0 { GradientBar(value: up.part, height: 5) }
                    }
                    Text("\(Int(up.part * 100)) %").font(.jakarta(12.5, .semibold)).monospacedDigit().foregroundStyle(Color.muted).opacity(up.preparing > 0 ? 0 : 1)
                }
                .padding(.horizontal, 15).padding(.vertical, 11).card(16).padding(.horizontal, 12).padding(.bottom, 8)
            }
            .buttonStyle(.plain).transition(.move(edge: .bottom).combined(with: .opacity))
            .sheet(isPresented: $whole) { UploadsSheet() }
            .alert("There is something with that name", isPresented: Binding { up.asking != nil && !whole } set: { _ in }, presenting: up.asking) { j in Answers(job: j) } message: { j in Text("“\(j.source.name)” is in “\(j.to.name)” already.") }
        }
    }
    @ViewBuilder private var icon: some View {
        if bad > 0 { Image(systemName: "exclamationmark.triangle.fill").foregroundStyle(Color.bad) } else if up.open.isEmpty, up.preparing == 0 { Image(systemName: "checkmark.circle.fill").foregroundStyle(Color.good) } else { ProgressView() }
    }
    private var bad: Int { up.jobs.filter { if case .bad = $0.state { true } else { false } }.count }
    private var said: String {
        if up.preparing > 0 { return "Getting \(Say.many(up.preparing, "photo")) ready …" }
        if bad > 0, up.jobs.allSatisfy({ $0.state != .runs && $0.state != .waits }) { return "\(Say.many(bad, "file")) didn’t arrive" }
        if up.open.isEmpty { return "All there" }
        let done = up.jobs.filter { $0.state == .done }.count
        return up.jobs.count == 1 ? "Uploading \(up.jobs[0].source.name)" : "Uploading \(min(done + 1, up.jobs.count)) of \(up.jobs.count)"
    }
}
private struct Answers: View {
    @Environment(Uploads.self) private var up
    let job: Uploads.Job
    var body: some View {
        Button("Keep both") { up.answer(job, "both", all: false) }
        Button("Replace it") { up.answer(job, "replace", all: false) }
        if up.jobs.filter({ $0.state == .asks || $0.state == .waits }).count > 1 { Button("Keep both, for all") { up.answer(job, "both", all: true) }; Button("Replace all") { up.answer(job, "replace", all: true) } }
        Button("Skip it", role: .cancel) { up.answer(job, nil, all: false) }
    }
}
struct UploadsSheet: View {
    @Environment(Uploads.self) private var up
    @Environment(\.dismiss) private var dismiss
    var body: some View {
        NavigationStack {
            List(up.jobs) { j in
                VStack(alignment: .leading, spacing: 6) {
                    HStack { Text(j.source.name).font(.jakarta(14.5, .semibold)).foregroundStyle(Color.strong).lineLimit(1).truncationMode(.middle); Spacer(); state(j) }
                    if j.state == .runs || j.state == .waits { GradientBar(value: Double(j.sent) / Double(max(1, j.size)), height: 5) }
                    if case .bad(let w) = j.state { Text(w).font(.jakarta(12.5)).foregroundStyle(Color.bad) }
                    if j.state == .asks { Text("There is something with that name already.").font(.jakarta(12.5)).foregroundStyle(Color.warn); HStack { Answers(job: j) }.buttonStyle(GlassPill(large: false)) }
                }.listRowBackground(Color.panel)
            }
            .canvas().navigationTitle("Uploads").navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) { Button("Close") { dismiss() } }
                ToolbarItem(placement: .primaryAction) { if up.jobs.contains(where: { if case .bad = $0.state { true } else { false } }) { Button("Try again") { up.again() } } else { Button("Stop all", role: .destructive) { up.clear(); dismiss() } } }
            }
        }.presentationDetents([.medium, .large])
    }
    @ViewBuilder private func state(_ j: Uploads.Job) -> some View {
        switch j.state {
        case .done: Image(systemName: "checkmark").foregroundStyle(Color.good).accessibilityLabel("There")
        case .runs: Text("\(Say.size(j.sent)) of \(Say.size(j.size))").font(.jakarta(12.5)).monospacedDigit().foregroundStyle(Color.muted)
        default: Text(Say.size(j.size)).font(.jakarta(12.5)).foregroundStyle(Color.muted)
        }
    }
}

/// The plus: everything that puts something in.
struct AddMenu<L: View>: View {
    @Environment(AppModel.self) private var model
    let to: Place
    @ViewBuilder var label: () -> L
    @State private var photos = false
    @State private var picked: [PhotosPickerItem] = []
    @State private var files = false
    @State private var scan = false
    @State private var camera = false
    @State private var naming = false
    @State private var name = ""
    var body: some View {
        Menu {
            Button("Photos", systemImage: "photo.on.rectangle") { photos = true }
            Button("Files", systemImage: "doc") { files = true }
            if VNDocumentCameraViewController.isSupported { Button("Scan a document", systemImage: "doc.viewfinder") { scan = true } }
            if UIImagePickerController.isSourceTypeAvailable(.camera) { Button("Take a photo", systemImage: "camera") { camera = true } }
            Divider()
            Button("New folder", systemImage: "folder.badge.plus") { name = ""; naming = true }
            Button("New page", systemImage: "square.and.pencil") { model.newPage() }
            if !to.far { Button("Ask others for files", systemImage: "tray.and.arrow.down") { model.sharing = ShareDraft(request: to) } }
        } label: { label() }
        .accessibilityLabel("Add")
        .photosPicker(isPresented: $photos, selection: $picked, matching: .any(of: [.images, .videos]), preferredItemEncoding: .current)
        .onChange(of: picked) { let p = picked; picked = []; if !p.isEmpty { take(p) } }
        .fileImporter(isPresented: $files, allowedContentTypes: [.item], allowsMultipleSelection: true) { r in
            switch r { case .success(let u): model.uploads.add(u.map { .init(file: $0, name: $0.lastPathComponent, ours: false) }, to: to); case .failure(let e): model.oops(e) }
        }
        .fullScreenCover(isPresented: $scan) { Scanner { pages in scan = false; if let pages { keep(pages) } }.ignoresSafeArea() }
        .fullScreenCover(isPresented: $camera) { Snapshot { u in camera = false; if let u { model.uploads.add([.init(file: u, name: u.lastPathComponent, ours: true)], to: to) } }.ignoresSafeArea() }
        .alert("New folder", isPresented: $naming) {
            TextField("Name", text: $name)
            Button("Cancel", role: .cancel) {}
            Button("Make it") { model.act { let _: OnePath = try await model.server!.send("POST", "/api/folders", NewFolder(space: to.space, path: to.path, name: name)); model.changed() } }
        }
    }
    private func take(_ p: [PhotosPickerItem]) {
        let up = model.uploads, to = to
        up.preparing += p.count
        Task {
            for i in p {
                do { if let f = try await i.loadTransferable(type: Photo.self) { up.add([.init(file: f.file, name: f.file.lastPathComponent, ours: true)], to: to) } } catch { model.oops(error) }
                up.preparing -= 1
            }
        }
    }
    private func keep(_ pdf: Data) {
        let f = DateFormatter()
        f.dateFormat = "yyyy-MM-dd HH.mm.ss"
        model.act { let u = try Scratch.room("Scan \(f.string(from: .now)).pdf"); try pdf.write(to: u); model.uploads.add([.init(file: u, name: u.lastPathComponent, ours: true)], to: to) }
    }
}
extension AddMenu where L == Image { init(to: Place) { self.init(to: to) { Image(systemName: "plus") } } }

/// A photo or a video as it is in the library, with its own name.
struct Photo: Transferable {
    let file: URL
    static var transferRepresentation: some TransferRepresentation {
        FileRepresentation(importedContentType: .movie) { try take($0) }
        FileRepresentation(importedContentType: .image) { try take($0) }
    }
    private static func take(_ r: ReceivedTransferredFile) throws -> Photo {
        let to = try Scratch.room(r.file.lastPathComponent)
        try FileManager.default.copyItem(at: r.file, to: to)
        return Photo(file: to)
    }
}

/// Paper, as a PDF.
struct Scanner: UIViewControllerRepresentable {
    let done: @MainActor (Data?) -> Void
    func makeCoordinator() -> Hears { Hears(done) }
    func makeUIViewController(context: Context) -> VNDocumentCameraViewController { let v = VNDocumentCameraViewController(); v.delegate = context.coordinator; return v }
    func updateUIViewController(_: VNDocumentCameraViewController, context: Context) {}
    @MainActor final class Hears: NSObject, @preconcurrency VNDocumentCameraViewControllerDelegate {
        let done: @MainActor (Data?) -> Void
        init(_ d: @escaping @MainActor (Data?) -> Void) { done = d }
        func documentCameraViewControllerDidCancel(_: VNDocumentCameraViewController) { done(nil) }
        func documentCameraViewController(_: VNDocumentCameraViewController, didFailWithError _: Error) { done(nil) }
        func documentCameraViewController(_: VNDocumentCameraViewController, didFinishWith scan: VNDocumentCameraScan) {
            let out = NSMutableData(), width: CGFloat = 595 // as wide as a sheet of A4; as high as the paper was
            UIGraphicsBeginPDFContextToData(out, .zero, nil)
            for n in 0..<scan.pageCount {
                autoreleasepool {
                    let i = scan.imageOfPage(at: n), box = CGRect(x: 0, y: 0, width: width, height: width * i.size.height / max(1, i.size.width))
                    UIGraphicsBeginPDFPageWithInfo(box, nil)
                    (i.jpegData(compressionQuality: 0.75).flatMap(UIImage.init) ?? i).draw(in: box) // the picture goes in as a JPEG, or it would be huge
                }
            }
            UIGraphicsEndPDFContext()
            done(scan.pageCount > 0 ? out as Data : nil)
        }
    }
}
struct Snapshot: UIViewControllerRepresentable {
    let done: @MainActor (URL?) -> Void
    func makeCoordinator() -> Hears { Hears(done) }
    func makeUIViewController(context: Context) -> UIImagePickerController {
        let v = UIImagePickerController()
        v.sourceType = .camera
        v.mediaTypes = [UTType.image.identifier, UTType.movie.identifier]
        v.videoQuality = .typeHigh
        v.delegate = context.coordinator
        return v
    }
    func updateUIViewController(_: UIImagePickerController, context: Context) {}
    @MainActor final class Hears: NSObject, UINavigationControllerDelegate, @preconcurrency UIImagePickerControllerDelegate {
        let done: @MainActor (URL?) -> Void
        init(_ d: @escaping @MainActor (URL?) -> Void) { done = d }
        func imagePickerControllerDidCancel(_: UIImagePickerController) { done(nil) }
        func imagePickerController(_: UIImagePickerController, didFinishPickingMediaWithInfo info: [UIImagePickerController.InfoKey: Any]) {
            let f = DateFormatter()
            f.dateFormat = "yyyy-MM-dd HH.mm.ss"
            let name = f.string(from: .now)
            if let film = info[.mediaURL] as? URL, let to = try? Scratch.room("Video \(name).\(film.pathExtension)"), (try? FileManager.default.moveItem(at: film, to: to)) != nil { return done(to) }
            guard let i = info[.originalImage] as? UIImage, let d = i.jpegData(compressionQuality: 0.9), let to = try? Scratch.room("Photo \(name).jpg"), (try? d.write(to: to)) != nil else { return done(nil) }
            done(to)
        }
    }
}
