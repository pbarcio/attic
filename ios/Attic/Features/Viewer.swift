import AVKit
import QuickLook
import SwiftUI

struct Viewing: Identifiable { let id = UUID(); var item: Item; var list: [Item]; var remote: URL? }

/// One file, over everything: pictures, films, documents. Swiping leads to what stands beside it.
struct ViewerView: View {
    @Environment(AppModel.self) private var model
    @Environment(\.dismiss) private var dismiss
    let viewing: Viewing
    @State private var now: String = ""
    @State private var action: ItemAction?
    private var list: [Item] { viewing.list.contains(viewing.item) ? viewing.list : [viewing.item] }
    private var item: Item { list.first { $0.id == now } ?? viewing.item }
    var body: some View {
        NavigationStack {
            TabView(selection: $now) {
                ForEach(list) { i in FileView(item: i, shown: i.id == now, ready: viewing.remote).tag(i.id).ignoresSafeArea(edges: .bottom) }
            }
            .tabViewStyle(.page(indexDisplayMode: .never)).ignoresSafeArea(edges: .bottom).background(Color.canvas.ignoresSafeArea())
            .navigationTitle(item.title).navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) { Button("Close", systemImage: "xmark") { dismiss() } }
                if viewing.remote == nil {
                    if !item.place.far { ToolbarItem(placement: .primaryAction) { Button("Share a link", systemImage: "link") { let i = item; dismiss(); model.sharing = ShareDraft(items: [i]) } } }
                    ToolbarItem(placement: .primaryAction) { Button("Send a copy", systemImage: "square.and.arrow.up") { action = .send(item) } }
                } else if let u = viewing.remote { ToolbarItem(placement: .primaryAction) { ShareLink(item: u) } }
            }
            .modifier(Actions(action: $action))
        }
        .onAppear { if now.isEmpty { now = viewing.item.id } }
        .onDisappear { if let u = viewing.remote { Scratch.clear(u) } } // from another server: only here to be looked at
    }
}

private struct FileView: View {
    @Environment(AppModel.self) private var model
    let item: Item, shown: Bool, ready: URL?
    @State private var file: URL?
    @State private var player: AVPlayer?
    @State private var stream: Stream?
    @State private var part = 0.0
    @State private var wrong: String?
    @State private var picture: UIImage?
    var body: some View {
        ZStack {
            if let player { VideoPlayer(player: player).ignoresSafeArea(edges: .bottom) } else if let file, QLPreviewController.canPreview(file as NSURL) { Preview(file: file) } else if file != nil {
                EmptyNote(symbol: "doc", title: "There is no preview for this kind of file", text: "“Send a copy” opens it in another app.")
            } else if let wrong { EmptyNote(symbol: "exclamationmark.triangle", title: wrong, again: { self.wrong = nil; Task { await load() } }) } else {
                if let picture { Image(uiImage: picture).resizable().scaledToFit() }
                VStack(spacing: 14) {
                    if picture == nil { Tile(item: item, size: 84) }
                    GradientBar(value: part).frame(width: 180)
                    Text("\(Say.size(Int64(part * Double(item.size)))) of \(Say.size(item.size))").font(.jakarta(13, .semibold)).monospacedDigit().foregroundStyle(Color.muted)
                }
                .padding(22).background { if picture != nil { RoundedRectangle(cornerRadius: 18, style: .continuous).fill(.regularMaterial) } }
            }
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .task(id: shown) { if shown { await load() } else { player?.pause() } }
        .onDisappear { player?.pause() }
    }
    private func load() async {
        if file != nil || player != nil { return }
        if let ready { file = ready; return }
        let kind = Kind(item)
        if kind == .video || kind == .audio, Stream.plays(item.name) {
            try? AVAudioSession.sharedInstance().setCategory(.playback)
            if let here = model.kept.find(item) { player = AVPlayer(url: here) } else if let s = model.server { let st = Stream(server: s, item: item); stream = st; player = AVPlayer(playerItem: AVPlayerItem(asset: st.asset)) }
            player?.play()
            return
        }
        if kind == .image, let s = model.server, model.kept.find(item) == nil { Task { picture = await Pictures.shared.get(s, item, large: true) } }
        do { file = try await model.kept.local(item) { n, all in Task { @MainActor in part = Double(n) / Double(max(1, all > 0 ? all : item.size)) } } } catch { let t = Trouble.of(error); if t.code == "signin" { model.oops(error) }; if t.code != "cancelled" { wrong = t.localizedDescription } }
    }
}

private struct Preview: UIViewControllerRepresentable {
    let file: URL
    func makeCoordinator() -> Source { Source(file) }
    func makeUIViewController(context: Context) -> QLPreviewController { let v = QLPreviewController(); v.dataSource = context.coordinator; return v }
    func updateUIViewController(_: QLPreviewController, context: Context) {}
    @MainActor final class Source: NSObject, @preconcurrency QLPreviewControllerDataSource {
        let file: URL
        init(_ f: URL) { file = f }
        func numberOfPreviewItems(in _: QLPreviewController) -> Int { 1 }
        func previewController(_: QLPreviewController, previewItemAt _: Int) -> any QLPreviewItem { file as NSURL }
    }
}

/// A film or a song plays while it comes. The player asks for parts of the file, and they are fetched with the key of the app:
/// the key never stands in an address.
final class Stream: NSObject, AVAssetResourceLoaderDelegate, URLSessionDataDelegate, @unchecked Sendable {
    let asset: AVURLAsset
    private let server: Server, item: Item, queue = DispatchQueue(label: "stream")
    private var session: URLSession!
    private var asked: [Int: AVAssetResourceLoadingRequest] = [:] // by task

    static func plays(_ name: String) -> Bool { ["mp4", "m4v", "mov", "mp3", "m4a", "aac", "wav", "flac"].contains(Kind.ending(name)) }
    init(server: Server, item: Item) {
        (self.server, self.item) = (server, item)
        asset = AVURLAsset(url: URL(string: "attic-stream://file/a.\(Kind.ending(item.name))")!)
        super.init()
        let q = OperationQueue()
        q.underlyingQueue = queue
        let c = URLSessionConfiguration.ephemeral
        c.urlCache = nil
        session = URLSession(configuration: c, delegate: Forwarder(self), delegateQueue: q)
        asset.resourceLoader.setDelegate(self, queue: queue)
    }
    deinit { session.invalidateAndCancel() }

    func resourceLoader(_: AVAssetResourceLoader, shouldWaitForLoadingOfRequestedResource l: AVAssetResourceLoadingRequest) -> Bool {
        if let i = l.contentInformationRequest {
            i.contentType = Kind.type(item.name).identifier
            i.contentLength = item.size
            i.isByteRangeAccessSupported = true
        }
        guard let d = l.dataRequest, item.size > 0 else { l.finishLoading(); return true }
        let end = d.requestsAllDataToEndOfResource ? item.size - 1 : min(item.size, d.requestedOffset + Int64(d.requestedLength)) - 1
        guard d.currentOffset <= end else { l.finishLoading(); return true }
        var r = server.request("GET", "/api/raw", item.place.query)
        r.setValue("bytes=\(d.currentOffset)-\(end)", forHTTPHeaderField: "Range")
        let t = session.dataTask(with: r)
        asked[t.taskIdentifier] = l
        t.resume()
        return true
    }
    func resourceLoader(_: AVAssetResourceLoader, didCancel l: AVAssetResourceLoadingRequest) {
        guard let id = asked.first(where: { $0.value === l })?.key else { return }
        asked[id] = nil
        session.getAllTasks { $0.first { $0.taskIdentifier == id }?.cancel() }
    }
    fileprivate func answer(_ t: Int, _ r: URLResponse) -> Bool {
        if (r as? HTTPURLResponse)?.statusCode == 206 { return true }
        asked.removeValue(forKey: t)?.finishLoading(with: Trouble(code: "gone"))
        return false
    }
    fileprivate func data(_ t: Int, _ d: Data) { asked[t]?.dataRequest?.respond(with: d) }
    fileprivate func done(_ t: Int, _ e: Error?) { if let l = asked.removeValue(forKey: t) { if let e { l.finishLoading(with: e) } else { l.finishLoading() } } }
    /// The session holds on to its delegate, and shouldn't hold on to the stream.
    private final class Forwarder: NSObject, URLSessionDataDelegate, @unchecked Sendable {
        weak var to: Stream?
        init(_ s: Stream) { to = s }
        func urlSession(_: URLSession, dataTask t: URLSessionDataTask, didReceive r: URLResponse, completionHandler f: @escaping (URLSession.ResponseDisposition) -> Void) { f(to?.answer(t.taskIdentifier, r) == true ? .allow : .cancel) }
        func urlSession(_: URLSession, dataTask t: URLSessionDataTask, didReceive d: Data) { to?.data(t.taskIdentifier, d) }
        func urlSession(_: URLSession, task t: URLSessionTask, didCompleteWithError e: Error?) { to?.done(t.taskIdentifier, e) }
        func urlSession(_: URLSession, task _: URLSessionTask, willPerformHTTPRedirection _: HTTPURLResponse, newRequest _: URLRequest, completionHandler f: @escaping (URLRequest?) -> Void) { f(nil) }
    }
}
