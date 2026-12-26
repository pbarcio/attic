import AuthenticationServices
import AVFoundation
import CryptoKit
import SwiftUI

/// What the picture on the website, or the link beside it, says.
struct Pairing: Identifiable {
    let id = UUID()
    let address: URL, code: String
    init?(_ c: URLComponents) {
        let q = Dictionary((c.queryItems ?? []).map { ($0.name, $0.value ?? "") }, uniquingKeysWith: { a, _ in a })
        guard c.scheme == "attic", c.host == "pair", let a = q["server"].flatMap(Door.address), let code = q["code"], !code.isEmpty else { return nil }
        (address, self.code) = (a, code)
    }
}

/// Getting in. The app never sees a passkey: the website asks for it, and gives the app a code of its own.
enum Door {
    static func address(_ typed: String) -> URL? {
        var s = typed.trimmingCharacters(in: .whitespacesAndNewlines)
        if !s.contains("://") { s = "https://" + s }
        guard var c = URLComponents(string: s), ["https", "http"].contains(c.scheme?.lowercased()), let host = c.host, !host.isEmpty else { return nil }
        (c.path, c.query, c.fragment, c.user, c.password) = ("", nil, nil, nil, nil)
        return c.url
    }
    /// Where to look for what somebody has typed. A machine at home, such as 192.168.1.10, has no https, and most likely the port Attic comes with.
    static func addresses(_ typed: String) -> [URL] {
        guard let a = address(typed) else { return [] }
        guard !typed.contains("://"), let host = a.host(), home(host), var c = URLComponents(url: a, resolvingAgainstBaseURL: false) else { return [a] }
        c.scheme = "http"
        if c.port != nil { return [c.url, a].compactMap { $0 } }
        let plain = c.url
        c.port = 8080
        return [c.url, plain, a].compactMap { $0 }
    }
    /// Only what iOS lets an app reach without https: addresses in numbers, names without a dot, and .local.
    static func home(_ host: String) -> Bool {
        let n = host.split(separator: ".", omittingEmptySubsequences: false).map { UInt8($0) }
        if n.count == 4, let a = n[0], let b = n[1], n[2] != nil, n[3] != nil { return a == 10 || a == 192 && b == 168 || a == 172 && (16...31).contains(b) || a == 100 && (64...127).contains(b) || a == 169 && b == 254 }
        return !host.contains(".") && !host.contains(":") || host.lowercased().hasSuffix(".local")
    }
    /// The first of them where an Attic answers.
    static func find(_ all: [URL]) async throws -> URL {
        var first: Error?
        var waited = 0
        for a in all {
            while true {
                do { _ = try await look(a); return a } catch {
                    if Task.isCancelled || error is Old || error is New { throw error }
                    first = first ?? error
                    // the first time iOS asks whether the app may talk to devices at home, and says "offline" until somebody has answered
                    guard a.scheme == "http", (error as? NoAttic)?.offline == true, waited < 10 else { break }
                    waited += 1
                    try await Task.sleep(for: .seconds(1.5))
                }
            }
        }
        throw first ?? NoAttic(host: "")
    }
    struct NoAttic: LocalizedError { let host: String; var offline = false; var errorDescription: String? { "There is no Attic at \(host), or it can’t be reached from here. If it is only open at home or over a VPN, connect to that first." } }
    struct Old: LocalizedError { var errorDescription: String? { "This Attic is too old for the app. Whoever runs it can update it." } }
    struct New: LocalizedError { var errorDescription: String? { "This Attic is newer than the app. Please update the app." } }

    static func look(_ address: URL) async throws -> Status {
        let s: Status
        do {
            let (data, answer) = try await Server.session.data(for: URLRequest(url: Server.url(address, "/api/status"), timeoutInterval: 10))
            try Server.check(data, answer)
            s = try JSONDecoder().decode(Status.self, from: data)
        } catch { if Task.isCancelled { throw error }; throw NoAttic(host: address.host() ?? "", offline: (error as? URLError)?.code == .notConnectedToInternet) }
        guard let speaks = s.app else { throw Old() }
        if speaks > 1 { throw New() }
        return s
    }
    @MainActor static var device: String { UIDevice.current.userInterfaceIdiom == .pad ? "iPad" : "iPhone" }

    struct Ask: Encodable { var code: String, verifier: String, name: String }
    struct Key: Decodable { var key: String, name: String }
    @MainActor static func key(_ address: URL, code: String, verifier: String = "") async throws -> (Account, String) {
        var r = URLRequest(url: Server.url(address, "/api/app/key"))
        r.httpMethod = "POST"
        r.setValue("application/json", forHTTPHeaderField: "Content-Type")
        r.httpBody = try JSONEncoder().encode(Ask(code: code, verifier: verifier, name: device))
        let (data, answer) = try await Server.session.data(for: r)
        try Server.check(data, answer)
        let k = try JSONDecoder().decode(Key.self, from: data)
        return (Account(address: address, person: k.name), k.key)
    }

    static func random() -> String { Data((0..<32).map { _ in UInt8.random(in: 0...255) }).base64URL }
    /// Through the website: it opens, somebody signs in there as always, and it says yes.
    @MainActor static func web(_ address: URL, _ session: WebAuthenticationSession) async throws -> (Account, String) {
        _ = try await look(address)
        let (code, verifier) = try await yes(address, session)
        return try await key(address, code: code, verifier: verifier)
    }
    /// The app is in already, and the server wants to know that it is still the same person: the website asks for the passkey.
    @MainActor static func again(_ server: Server, _ session: WebAuthenticationSession) async throws {
        let (code, verifier) = try await yes(server.account.address, session, "/again")
        try await server.tell("POST", "/api/app/key", Ask(code: code, verifier: verifier, name: device))
    }
    @MainActor private static func yes(_ address: URL, _ session: WebAuthenticationSession, _ more: String = "") async throws -> (String, String) {
        let verifier = random(), state = random(), challenge = Data(SHA256.hash(data: Data(verifier.utf8))).base64URL
        var c = URLComponents(url: address, resolvingAgainstBaseURL: false)!
        c.path = "/"
        c.fragment = "/app/\(challenge)/\(state)/\(device)\(more)"
        let back: URL
        do { back = try await session.authenticate(using: c.url!, callbackURLScheme: "attic", preferredBrowserSession: .shared) } catch let e as ASWebAuthenticationSessionError where e.code == .canceledLogin { throw Trouble(code: "cancelled") }
        let q = Dictionary((URLComponents(url: back, resolvingAgainstBaseURL: false)?.queryItems ?? []).map { ($0.name, $0.value ?? "") }, uniquingKeysWith: { a, _ in a })
        guard q["state"] == state, let code = q["code"] else { throw Trouble(code: q["error"] ?? "again") }
        return (code, verifier)
    }
}
extension Data { var base64URL: String { base64EncodedString().replacingOccurrences(of: "+", with: "-").replacingOccurrences(of: "/", with: "_").replacingOccurrences(of: "=", with: "") } }

struct SignInView: View {
    @Environment(AppModel.self) private var model
    @Environment(\.webAuthenticationSession) private var web
    /// As a sheet, for one more Attic
    var more = false
    @Environment(\.dismiss) private var dismiss
    @State private var typed = ""
    @State private var wrong: String?
    @State private var busy = false
    @State private var scanning = false
    @FocusState private var focus: Bool

    var body: some View {
        ScrollView {
            VStack(spacing: 0) {
                Image("Logo").resizable().frame(width: 118, height: 118).clipShape(RoundedRectangle(cornerRadius: 27, style: .continuous)).padding(.top, more ? 30 : 64).padding(.bottom, 24).accessibilityHidden(true)
                Text("Your files,\non your server").font(.jakarta(31, .heavy, relativeTo: .largeTitle)).tracking(-0.9).foregroundStyle(Color.strong)
                Text("Attic connects to a server you or somebody you know runs.").font(.jakarta(15.5)).foregroundStyle(Color.muted).padding(.top, 10).padding(.bottom, 30)
                VStack(alignment: .leading, spacing: 12) {
                    if let said = wrong ?? model.ended { Label(said, systemImage: "exclamationmark.triangle").font(.jakarta(14, .medium)).foregroundStyle(Color.bad).fixedSize(horizontal: false, vertical: true) }
                    Text("Server address").font(.jakarta(14, .bold)).foregroundStyle(Color.strong)
                    TextField("attic.example.com or 192.168.1.10", text: $typed).font(.jakarta(16)).textContentType(.URL).keyboardType(.URL).textInputAutocapitalization(.never).autocorrectionDisabled().submitLabel(.go).focused($focus).onSubmit(connect).multilineTextAlignment(.leading)
                        .padding(.horizontal, 15).frame(minHeight: 50).background(RoundedRectangle(cornerRadius: 13, style: .continuous).fill(Color.panel)).overlay(RoundedRectangle(cornerRadius: 13, style: .continuous).strokeBorder(focus ? Color.accent : .line, lineWidth: focus ? 2 : 1))
                    Button(action: connect) { ZStack { Text("Connect").opacity(busy ? 0 : 1); if busy { ProgressView().tint(.white) } }.frame(maxWidth: .infinity) }.buttonStyle(PrimaryPill()).disabled(busy || typed.isEmpty)
                    Button { scanning = true } label: { Label("Scan the picture instead", systemImage: "qrcode.viewfinder").frame(maxWidth: .infinity) }.buttonStyle(GlassPill())
                    Text("The picture is on the website of your Attic: Account, “Connect a phone”.").font(.jakarta(13)).foregroundStyle(Color.dim).multilineTextAlignment(.center).frame(maxWidth: .infinity)
                }
            }
            .multilineTextAlignment(.center).padding(.horizontal, 28).padding(.bottom, 40).frame(maxWidth: 460).frame(maxWidth: .infinity)
        }
        .scrollDismissesKeyboard(.interactively)
        .background(LinearGradient(colors: [Color.accent.opacity(0.14), .canvas], startPoint: .top, endPoint: .center).background(Color.canvas).ignoresSafeArea())
        .sheet(isPresented: $scanning) {
            ScanView { c in scanning = false; model.pairing = c }
        }
    }
    private func connect() {
        let all = Door.addresses(typed)
        guard !all.isEmpty else { wrong = "That address doesn’t work."; return }
        focus = false
        busy = true
        wrong = nil
        Task {
            defer { busy = false }
            do {
                let (a, key) = try await Door.web(try await Door.find(all), web)
                try model.signedIn(a, key: key)
                if more { dismiss() }
            } catch { let t = Trouble.of(error); if t.code != "cancelled" { wrong = error is Trouble ? t.localizedDescription : error.localizedDescription } }
        }
    }
}

/// A link or a picture says "connect". Somebody could send such a link to get at what is put in later, so the name of the server is shown first.
struct PairView: View {
    @Environment(AppModel.self) private var model
    @Environment(\.dismiss) private var dismiss
    let pairing: Pairing
    @State private var busy = false
    @State private var wrong: String?
    var body: some View {
        VStack(spacing: 14) {
            Image("Logo").resizable().frame(width: 84, height: 84).clipShape(RoundedRectangle(cornerRadius: 20, style: .continuous))
            Text("Connect to \(pairing.address.host() ?? "")?").font(.jakarta(22, .heavy)).foregroundStyle(Color.strong)
            Text("Only if you know this server: what you put into the app goes there.").font(.jakarta(15)).foregroundStyle(Color.muted)
            if let wrong { Text(wrong).font(.jakarta(14, .medium)).foregroundStyle(Color.bad) }
            Button { busy = true; Task { await connect() } } label: { ZStack { Text("Connect").opacity(busy ? 0 : 1); if busy { ProgressView().tint(.white) } }.frame(maxWidth: .infinity) }.buttonStyle(PrimaryPill()).disabled(busy).padding(.top, 8)
            Button { dismiss() } label: { Text("Not now").frame(maxWidth: .infinity) }.buttonStyle(GlassPill())
        }
        .multilineTextAlignment(.center).padding(28).frame(maxWidth: 460).presentationDetents([.medium, .large]).background(Color.canvas)
    }
    private func connect() async {
        defer { busy = false }
        do {
            _ = try await Door.find([pairing.address])
            let (a, key) = try await Door.key(pairing.address, code: pairing.code)
            try model.signedIn(a, key: key)
            dismiss()
        } catch { let t = Trouble.of(error); wrong = error is Trouble ? (t.code == "pass" ? "The picture doesn’t work any more. Make a new one on the website." : t.localizedDescription) : error.localizedDescription }
    }
}

struct ScanView: View {
    @Environment(\.dismiss) private var dismiss
    let found: (Pairing) -> Void
    @State private var other = false
    @State private var allowed: Bool?
    var body: some View {
        NavigationStack {
            Group {
                if allowed == false {
                    VStack { EmptyNote(symbol: "camera", title: "The camera is off for Attic", text: "Turn it on in the Settings, or type the address of your server."); Button("Open the Settings") { UIApplication.shared.open(URL(string: UIApplication.openSettingsURLString)!) }.buttonStyle(GlassPill()) }
                } else if allowed == true {
                    QRCamera { s in if let c = URLComponents(string: s), let p = Pairing(c) { found(p) } else { other = true } }.ignoresSafeArea()
                        .overlay(alignment: .bottom) { Text(other ? "That is another picture. The right one is on the website of your Attic." : "Hold it in front of the picture on the website.").font(.jakarta(14.5, .semibold)).foregroundStyle(.white).multilineTextAlignment(.center).padding(16).background(.black.opacity(0.6), in: .rect(cornerRadius: 14)).padding(24) }
                }
            }
            .frame(maxWidth: .infinity, maxHeight: .infinity).background(Color.canvas)
            .navigationTitle("Scan the picture").navigationBarTitleDisplayMode(.inline).toolbar { ToolbarItem(placement: .cancellationAction) { Button("Cancel") { dismiss() } } }
        }
        .task { allowed = await AVCaptureDevice.requestAccess(for: .video) && AVCaptureDevice.default(for: .video) != nil }
    }
}

struct QRCamera: UIViewControllerRepresentable {
    let found: @MainActor (String) -> Void
    func makeUIViewController(context: Context) -> Camera { Camera(found) }
    func updateUIViewController(_: Camera, context: Context) {}

    final class Camera: UIViewController, @preconcurrency AVCaptureMetadataOutputObjectsDelegate {
        private let session = AVCaptureSession(), queue = DispatchQueue(label: "camera")
        private var layer: AVCaptureVideoPreviewLayer?, last = ""
        private let found: @MainActor (String) -> Void
        init(_ f: @escaping @MainActor (String) -> Void) { found = f; super.init(nibName: nil, bundle: nil) }
        required init?(coder: NSCoder) { nil }
        override func viewDidLoad() {
            super.viewDidLoad()
            guard let d = AVCaptureDevice.default(for: .video), let input = try? AVCaptureDeviceInput(device: d), session.canAddInput(input) else { return }
            session.addInput(input)
            let out = AVCaptureMetadataOutput()
            guard session.canAddOutput(out) else { return }
            session.addOutput(out)
            out.setMetadataObjectsDelegate(self, queue: .main)
            out.metadataObjectTypes = [.qr]
            let l = AVCaptureVideoPreviewLayer(session: session)
            l.videoGravity = .resizeAspectFill
            view.layer.addSublayer(l)
            layer = l
            queue.async { [session] in session.startRunning() }
        }
        override func viewDidLayoutSubviews() { super.viewDidLayoutSubviews(); layer?.frame = view.bounds }
        override func viewWillDisappear(_ a: Bool) { super.viewWillDisappear(a); queue.async { [session] in session.stopRunning() } }
        func metadataOutput(_: AVCaptureMetadataOutput, didOutput objects: [AVMetadataObject], from _: AVCaptureConnection) {
            guard let s = (objects.first as? AVMetadataMachineReadableCodeObject)?.stringValue, s != last else { return }
            last = s
            UIImpactFeedbackGenerator(style: .medium).impactOccurred()
            found(s)
        }
    }
}
