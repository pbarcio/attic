import XCTest

/// Goes through the app like somebody with a finger. It needs a demo server (DEMO=on) and a key for it:
/// TEST_RUNNER_SERVER=http://localhost:8497 TEST_RUNNER_KEY=atticapp_… xcodebuild test -only-testing:AtticUITests …
@MainActor final class Walk: XCTestCase {
    let app = XCUIApplication(), env = ProcessInfo.processInfo.environment
    override func setUp() async throws { continueAfterFailure = false }
    private func start(_ more: [String] = [], signedIn: Bool = true, server: String? = nil) {
        app.launchArguments = (signedIn ? ["-server", server ?? env["SERVER"] ?? "", "-key", env["KEY"] ?? ""] : ["-signout", "YES"]) + more
        app.launch()
    }
    private func shot(_ name: String) { let a = XCTAttachment(screenshot: XCUIScreen.main.screenshot()); a.name = name; a.lifetime = .keepAlways; add(a); if let d = env["SHOTS"] { try? XCUIScreen.main.screenshot().pngRepresentation.write(to: URL(filePath: "\(d)/\(name).png")) } }
    @discardableResult private func wait(_ e: XCUIElement, _ s: Double = 10, line: UInt = #line) -> XCUIElement { let there = e.waitForExistence(timeout: s); if !there { shot("failed") }; XCTAssertTrue(there, "\(e) isn’t there", line: line); return e }
    private func button(_ s: String) -> XCUIElement { app.buttons[s].firstMatch }
    private func text(_ s: String) -> XCUIElement { app.staticTexts.matching(NSPredicate(format: "label CONTAINS %@", s)).firstMatch }

    func testSignIn() {
        start(signedIn: false)
        shot("s-start")
        let f = wait(app.textFields.firstMatch)
        f.tap()
        f.typeText(env["SERVER"] ?? "")
        button("Connect").tap()
        let system = XCUIApplication(bundleIdentifier: "com.apple.springboard")
        wait(system.buttons["Continue"].firstMatch).tap()
        let web = app.webViews.firstMatch
        if web.buttons["Open the demo"].firstMatch.waitForExistence(timeout: 12) { web.buttons["Open the demo"].firstMatch.tap() } // else Safari is signed in from the last time
        wait(web.buttons["Connect"].firstMatch, 20)
        shot("s-web")
        web.buttons["Connect"].firstMatch.tap()
        wait(text("GO ON WHERE YOU WERE"), 15)
        shot("s-in")
    }

    /// A server at home that has no address of its own: found by what somebody types, and opened with a name and a password.
    func testAtHome() throws {
        guard let word = env["PASSWORD"], !word.isEmpty else { throw XCTSkip("only with a server at home (scratch/athome.sh)") }
        start(signedIn: false)
        let f = wait(app.textFields.firstMatch)
        f.tap()
        f.typeText("localhost:8497")
        shot("h-typed")
        button("Connect").tap()
        let system = XCUIApplication(bundleIdentifier: "com.apple.springboard")
        wait(system.buttons["Continue"].firstMatch, 20).tap()
        let web = app.webViews.firstMatch
        let name = wait(web.textFields.firstMatch, 20)
        shot("h-door")
        name.tap()
        name.typeText("Sam Example")
        web.secureTextFields.firstMatch.tap()
        web.secureTextFields.firstMatch.typeText(word)
        web.buttons["Sign in"].firstMatch.tap()
        let connect = web.buttons["Connect"].firstMatch
        for n in 0..<8 where !connect.exists || !connect.isHittable { // iOS asks whether to save the password, sometimes where no test can find it
            if let a = [app, system].first(where: { $0.buttons["Not Now"].exists }) { a.buttons["Not Now"].tap() } else if n > 3 { app.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.69)).tap() }
            sleep(1)
        }
        wait(connect, 20)
        shot("h-web")
        web.buttons["Connect"].firstMatch.tap()
        wait(text("Letter"), 20)
        shot("h-in")
        button("Files").tap()
        wait(text("My files")).tap()
        wait(text("Letter"))
        shot("h-files")
        button("More").tap()
        wait(text("Account")).tap()
        sleep(3)
        shot("h-account")
    }

    func testFiles() {
        start(["-tab", "files", "-upload", env["UPLOAD"] ?? ""])
        wait(text("in your attic"), 40)
        shot("f-up")
        wait(text("My files")).tap()
        wait(button("What to do with House"))
        button("Add").tap()
        wait(button("New folder")).tap()
        wait(app.alerts.textFields.firstMatch).typeText("Taxes")
        app.alerts.buttons["Make it"].tap()
        wait(button("What to do with Taxes")).tap()
        wait(button("Rename"))
        shot("f-menu")
        button("Rename").tap()
        wait(app.alerts.textFields.firstMatch).typeText(" 2026")
        app.alerts.buttons["Rename"].tap()
        wait(button("What to do with Taxes 2026")).tap()
        wait(button("Throw away")).tap()
        wait(text("is in the trash"))
        shot("f-trash")
        app.buttons["Undo"].firstMatch.tap()
        wait(button("What to do with Taxes 2026")).tap()
        wait(button("Move")).tap()
        wait(button("Move here"))
        shot("f-move")
        app.cells.staticTexts["House"].firstMatch.tap()
        wait(app.navigationBars["House"].firstMatch)
        button("Move here").tap()
        wait(text("Moved to House"))
        XCTAssertFalse(button("What to do with Taxes 2026").exists)
    }

    func testKeepAndLook() {
        start(["-go", "files/mine/House"])
        wait(button("What to do with Lease 2026.pdf")).tap()
        if button("Remove from this device").waitForExistence(timeout: 2) { button("Remove from this device").tap(); sleep(1); button("What to do with Lease 2026.pdf").tap() } // from the last time
        wait(button("Keep on this device")).tap()
        wait(text("is coming onto this device"))
        wait(app.images["On this device"].firstMatch, 10)
        text("Lease 2026.pdf").tap()
        wait(button("Close"))
        sleep(2)
        shot("k-view")
        button("Close").tap()
        tab("More").tap()
        wait(text("On this device")).tap()
        wait(text("Lease 2026.pdf"))
        shot("k-kept")
    }

    /// At the bottom on an iPhone, at the top on an iPad
    private func tab(_ name: String) -> XCUIElement { let b = app.tabBars.buttons[name].firstMatch; return b.exists || UIDevice.current.userInterfaceIdiom == .phone ? b : app.buttons[name].firstMatch }
    /// On the iPad the simulator hides the keyboard for a moment after typing, and the window goes down and up again with it.
    private func still(_ e: XCUIElement) -> XCUIElement {
        var last = CGRect.zero, n = 0
        for _ in 0..<40 where n < 8 { let f = e.frame; n = f == last ? n + 1 : 0; last = f; usleep(150_000) }
        return e
    }
    func testLink() {
        start(["-share", "mine/House/Lease 2026.pdf"])
        wait(app.switches["Password"].firstMatch).switches.firstMatch.tap()
        wait(app.textFields["Password"].firstMatch).tap()
        app.textFields["Password"].firstMatch.typeText("sesame")
        still(button("Create link")).tap()
        wait(text("The password isn’t in the link"))
        sleep(1)
        shot("l-made")
        button("Done").tap()
        tab("More").tap()
        wait(text("Shares")).tap()
        wait(button("What to do with Lease 2026.pdf")).tap()
        wait(button("Pause it")).tap()
        wait(text("Paused"))
        shot("l-list")
    }

    func testPage() {
        start(["-tab", "docs"])
        wait(text("House"))
        if !text("Garden").waitForExistence(timeout: 2) { text("House").tap() } // the tree stays as it was
        wait(text("Garden")).tap()
        let web = app.webViews.firstMatch
        wait(web.staticTexts["This year"].firstMatch, 20).tap()
        sleep(1)
        shot("d-write")
        web.links["watering"].firstMatch.tap()
        sleep(3)
        shot("d-link")
        app.navigationBars.buttons.element(boundBy: 0).tap()
        wait(button("New page")).tap()
        wait(app.navigationBars["Untitled"].firstMatch, 15)
        sleep(2)
        shot("d-new")
    }

    /// The menu of a long page ends above the bar at the bottom, or can be moved up to there.
    func testMenu() {
        let made = api("POST", "/api/pages", ["space": "mine", "dir": "Documents/House", "title": "Long menu", "text": "# One\n\nText\n\n# Two\n\nText\n\n# Three\n\nText\n"])
        guard let path = made["path"] as? String else { return XCTFail("no page: \(made)") }
        start(["-tab", "docs", "-go", "page/mine/\(path)"])
        let web = app.webViews.firstMatch
        wait(web.buttons["More"].firstMatch, 20).tap()
        let last = wait(web.descendants(matching: .any).matching(NSPredicate(format: "label == 'Move to trash'")).firstMatch), bar = button("Servers").frame
        sleep(1)
        shot("p-menu")
        XCTAssertLessThan(last.frame.maxY, bar.minY, "under the bar")
        last.tap()
        XCTAssertTrue(web.staticTexts["Moved to the trash"].firstMatch.waitForExistence(timeout: 6) || !app.navigationBars["Long menu"].exists)
        shot("p-gone")
    }

    /// Somebody else writes on the same page in a browser meanwhile: PAGE is the page, and in its last line they say "computer 1", "computer 2", …
    func testTogether() throws {
        guard let path = env["PAGE"] else { throw XCTSkip("nobody else is there") }
        start(["-tab", "docs", "-go", "page/mine/\(path)"])
        let web = app.webViews.firstMatch
        wait(web.staticTexts["For the phone"].firstMatch, 20)
        sleep(2)
        web.staticTexts["For the phone"].firstMatch.tap()
        sleep(1)
        for i in 1...(Int(env["PHRASES"] ?? "") ?? 6) {
            let words = " phone \(i), and some more words."
            if env["SLOW"] == nil { app.typeText(words) } else { for x in words { app.typeText(String(x)); usleep(60_000) } } // SLOW: about as fast as somebody types
            if i == 3 { shot("w-writes") }
        }
        wait(web.staticTexts.matching(NSPredicate(format: "label CONTAINS 'computer 12'")).firstMatch, 40)
        shot("w-both")
        web.buttons.matching(NSPredicate(format: "label BEGINSWITH 'Here too'")).firstMatch.tap()
        sleep(1)
        shot("w-who")
        XCUIDevice.shared.press(.home) // away for a moment, and what was written meanwhile is there afterwards
        sleep(8)
        app.activate()
        wait(web.staticTexts.matching(NSPredicate(format: "label CONTAINS 'computer 24'")).firstMatch, 40)
        shot("w-back")
    }

    /// A page as a PDF and as a Word file. Look at both afterwards: they are in the app's tmp/up-…
    func testPaper() {
        let rows = (1...30).map { "| Bolt \($0) | \($0 * 3) mm |" }.joined(separator: "\n"), more = (1...6).map { "## Part \($0)\n\n" + String(repeating: "What there is to say about it, in so many words that it goes over the end of the line. ", count: 14) }.joined(separator: "\n\n")
        let made = api("POST", "/api/pages", ["space": "mine", "dir": "Documents/House", "title": "Workshop", "text": "# First\n\nSee [part 4](#part-4) and <https://example.com/bolts>.\n\n| What | Size |\n| --- | --- |\n\(rows)\n\n\(more)\n"])
        guard let path = made["path"] as? String else { return XCTFail("no page: \(made)") }
        start(["-go", "page/mine/\(path)"])
        let web = app.webViews.firstMatch
        for (kind, press, name) in [("PDF or paper", "Go on", "x-pdf"), ("Word", "Save as Word", "x-word")] {
            wait(web.buttons["More"].firstMatch, 20).tap()
            wait(web.descendants(matching: .any).matching(NSPredicate(format: "label BEGINSWITH 'Save as PDF'")).firstMatch).tap()
            wait(web.descendants(matching: .any).matching(NSPredicate(format: "label == %@", kind)).firstMatch).tap()
            shot(name + "-ask")
            web.buttons[press].firstMatch.tap()
            let sheet = app.otherElements["ActivityListView"].firstMatch
            wait(sheet, 25)
            sleep(2)
            shot(name)
            if app.buttons["header.closeButton"].firstMatch.exists { app.buttons["header.closeButton"].firstMatch.tap() } else { app.coordinate(withNormalizedOffset: .init(dx: 0.5, dy: app.frame.width > 600 ? 0.9 : 0.08)).tap() } // beside it
            sleep(1)
            shot(name + "-after")
            XCTAssertFalse(sheet.exists)
        }
    }

    /// The key for a server opens with Face ID or the passcode; a simulator takes any passcode
    func passcode() {
        let home = XCUIApplication(bundleIdentifier: "com.apple.springboard"), field = home.secureTextFields.firstMatch
        guard field.waitForExistence(timeout: 8) else { return }
        field.tap()
        field.typeText("1\n")
    }

    func testServer() {
        start(signedIn: false) // nothing is left of uploads from the last time
        app.terminate()
        start(["-tab", "servers", "-remote", env["REMOTE"] ?? ""])
        wait(text("Test server")).tap()
        passcode()
        wait(text("Is this your server?"), 20)
        shot("r-mark")
        button("Yes, that’s my server").tap()
        wait(text("manuals"), 15)
        shot("r-home")
        text("manuals").tap()
        wait(text("Manual 1.txt"))
        shot("r-list")
        text("Manual 1.txt").tap()
        wait(button("Close"))
        sleep(2)
        shot("r-look")
        button("Close").tap()
        wait(button("What to do with Film.mp4")).tap()
        wait(button("Copy into Attic")).tap()
        wait(button("Copy it here")).tap()
        wait(text("is in your attic"), 60)
        shot("r-up")
    }

    /// Shared folders and SFTP with a password, as somebody types them in: tools/samba on localhost:4450 and an SSH server on localhost:2222
    /// iOS may offer to keep a password. Its window lies over the app.
    func notNow() {
        for a in [app, XCUIApplication(bundleIdentifier: "com.apple.springboard")] where a.buttons["Not Now"].waitForExistence(timeout: 2) { a.buttons["Not Now"].tap(); print("iOS asked to save the password") }
    }
    func testConnect() {
        start(["-tab", "servers", "-noremotes", "YES"])
        wait(button("Connect to a server")).tap()
        let address = app.textFields["Address"], name = app.textFields["Name"], password = app.secureTextFields.firstMatch
        wait(address).tap()
        address.typeText("smb://localhost:4450")
        shot("c-form")
        name.tap(); name.typeText("sam smith")
        password.tap(); password.typeText("wrong")
        button("Connect").tap()
        wait(text("doesn’t take that name"), 20)
        shot("c-wrong")
        password.tap(); password.typeText("correct horse ü")
        button("Connect").tap()
        wait(text("Media"), 20)
        notNow()
        shot("c-shares")
        text("Media").tap()
        sleep(3)
        shot("c-media")
        wait(text("Füße & Hände")).tap()
        wait(text("two words.txt")).tap()
        wait(button("Close"))
        sleep(2)
        shot("c-look")
        button("Close").tap()
        wait(button("What to do with two words.txt")).tap()
        wait(button("Copy into Attic")).tap()
        wait(button("Copy it here")).tap()
        for _ in 0..<40 where !text("is in your attic").exists { // it may ask, if it is there from the last time
            if button("Keep both").exists { button("Keep both").tap() }
            usleep(300_000)
        }
        wait(text("is in your attic"), 20)
        // opened again: Face ID or the code first
        app.terminate()
        start(["-tab", "servers"])
        shot("c-list")
        wait(text("localhost")).tap()
        passcode()
        wait(text("Media"), 20)
        app.navigationBars.buttons.element(boundBy: 0).tap()
        // as a guest
        wait(button("Connect to a server")).tap()
        wait(address).tap()
        address.typeText("localhost:4450")
        button("Guest").tap()
        shot("c-guest")
        button("Connect").tap()
        wait(text("Private"), 20).tap()
        wait(text("Guests can’t look in there"), 20)
        shot("c-guest-no")
        XCTAssertTrue(button("Sign in there").exists)
        app.navigationBars.buttons.element(boundBy: 0).tap()
        wait(text("Media"))
        app.navigationBars.buttons.element(boundBy: 0).tap()
        // SFTP
        wait(button("Connect to a server")).tap()
        wait(address).tap()
        address.typeText("sftp://sam@localhost:2222")
        password.tap(); password.typeText("correct horse")
        shot("c-sftp")
        button("Connect").tap()
        wait(text("Is this your server?"), 20)
        shot("c-mark")
        button("Yes, that’s my server").tap()
        wait(text("manuals"), 20)
        shot("c-sftp-in")
    }

    func testLock() {
        start(["-tab", "more"])
        wait(text("Settings")).tap()
        let lock = app.switches.matching(NSPredicate(format: "label BEGINSWITH 'Ask for'")).firstMatch
        wait(lock).switches.firstMatch.tap()
        passcode()
        sleep(1)
        XCTAssertEqual(lock.value as? String, "1")
        shot("o-on")
        app.terminate()
        start(["-tab", "files"])
        sleep(2)
        shot("o-ask")
        XCTAssertTrue(text("Attic is locked").exists)
        passcode()
        wait(text("Only you see these"))
        XCTAssertFalse(text("Attic is locked").exists)
        // off again, which also asks
        tab("More").tap()
        wait(text("Settings")).tap()
        wait(lock).switches.firstMatch.tap()
        passcode()
        sleep(1)
        XCTAssertEqual(lock.value as? String, "0")
    }

    /// The trash: one thing back, one thing gone for good, then all of it
    func testTrash() {
        for n in ["Trash one.txt", "Trash two.txt", "Trash three.txt", "Trash four.txt"] { api("PUT", "/api/raw?space=mine&path=\(n.replacingOccurrences(of: " ", with: "%20"))&how=replace"); api("POST", "/api/trash", ["items": [["space": "mine", "path": n]]]) }
        start(["-tab", "more"])
        wait(text("Trash")).tap()
        let row = { (n: String) in self.app.cells.containing(NSPredicate(format: "label CONTAINS %@", n)).firstMatch }
        wait(row("Trash one.txt")).buttons["Bring back"].tap()
        wait(text("“Trash one.txt” is back"))
        shot("t-list")
        row("Trash two.txt").swipeLeft()
        wait(button("Delete")).tap()
        wait(text("Nobody can bring “Trash two.txt” back"))
        sleep(1)
        shot("t-one")
        wait(button("Delete for good")).tap()
        wait(text("“Trash two.txt” is deleted for good"))
        XCTAssertFalse(row("Trash two.txt").exists)
        row("Trash three.txt").press(forDuration: 1.2)
        sleep(1)
        shot("t-menu")
        wait(button("Delete for good")).tap()
        wait(text("Nobody can bring “Trash three.txt” back"))
        wait(button("Delete for good")).tap()
        wait(text("“Trash three.txt” is deleted for good"))
        wait(button("Empty the trash")).tap()
        wait(text("will be deleted for good"))
        sleep(1)
        shot("t-ask")
        wait(button("Delete for good")).tap()
        wait(text("What you delete stays here for 30 days"))
        shot("t-empty")
        XCTAssertTrue(names("").contains("Trash one.txt"))
    }

    /// What can't be undone, on a server that isn't a demo: the first time it goes through the website, from then on Face ID or the code is enough.
    /// RECOVERY is a recovery code for it; whoever runs this lets the sign-in of the app get old after each deletion.
    func testForGood() throws {
        guard let code = env["RECOVERY"], !code.isEmpty else { throw XCTSkip("only with a server that isn't a demo") }
        for n in ["one.txt", "two.txt", "three.txt"] { api("PUT", "/api/raw?space=mine&path=\(n)&how=replace"); api("POST", "/api/trash", ["items": [["space": "mine", "path": n]]]) }
        let left = { ((self.api("GET", "/api/trash")["items"] as? [[String: Any]]) ?? []).compactMap { $0["name"] as? String }.sorted() }
        XCTAssertEqual(left(), ["one.txt", "three.txt", "two.txt"])
        start(["-tab", "more"])
        wait(text("Trash")).tap()
        let home = XCUIApplication(bundleIdentifier: "com.apple.springboard"), web = app.webViews.firstMatch
        let drop = { (n: String) in
            self.wait(self.app.cells.containing(NSPredicate(format: "label CONTAINS %@", n)).firstMatch).swipeLeft()
            self.wait(self.button("Delete")).tap()
            self.wait(self.button("Delete for good")).tap()
        }
        drop("one.txt")
        wait(home.buttons["Continue"].firstMatch).tap()
        if web.links["Use your recovery code"].firstMatch.waitForExistence(timeout: 10) {
            web.links["Use your recovery code"].firstMatch.tap()
            wait(web.textFields.firstMatch).tap()
            web.textFields.firstMatch.typeText(code)
            web.buttons["Sign in"].firstMatch.tap()
            wait(web.buttons["I have put it away"].firstMatch).tap()
        }
        wait(web.staticTexts["Is it you?"].firstMatch, 15)
        shot("p-web")
        web.buttons["Yes, it’s me"].firstMatch.tap()
        wait(text("“one.txt” is deleted for good"), 15)
        shot("p-one")
        XCTAssertEqual(left(), ["three.txt", "two.txt"])
        sleep(6)

        drop("two.txt")
        XCTAssertFalse(home.buttons["Continue"].firstMatch.waitForExistence(timeout: 2), "It went through the website again")
        shot("p-face")
        passcode()
        wait(text("“two.txt” is deleted for good"), 15)
        XCTAssertEqual(left(), ["three.txt"])
        sleep(6)

        drop("three.txt")
        wait(home.buttons["Cancel"].firstMatch).tap()
        wait(text("Nothing was deleted"))
        shot("p-not")
        XCTAssertEqual(left(), ["three.txt"], "It is gone, although nobody showed who they are")
    }

    /// Two things with one name: it asks, and nothing gets lost
    func testTwice() {
        for n in names("") where n.hasPrefix("note") { api("POST", "/api/trash", ["items": [["space": "mine", "path": n]]]) }
        start(["-tab", "files", "-upload", "/tmp/note.txt"])
        wait(text("in your attic"), 20)
        app.terminate()
        start(["-tab", "files", "-upload", "/tmp/note.txt"])
        wait(text("There is something with that name"), 20)
        shot("u-ask")
        button("Keep both").tap()
        wait(text("in your attic"), 20)
        XCTAssertEqual(Set(names("").filter { $0.hasPrefix("note") }), ["note.txt", "note (2).txt"])
    }

    /// iOS closes the app in the middle of an upload: it goes on by itself the next time
    func testGoesOn() {
        for n in names("") where n.hasPrefix("film") || n.hasPrefix("holiday") { api("POST", "/api/trash", ["items": [["space": "mine", "path": n]]]) }
        start(["-tab", "files", "-copy", "/tmp/film.mp4", "-slow", "YES"])
        wait(text("Uploading film.mp4"), 5)
        sleep(1)
        shot("g-off")
        app.terminate()
        XCTAssertFalse(names("").contains("film.mp4"), "It was too fast for this test")
        start(["-tab", "files"])
        wait(text("in your attic"), 40)
        shot("g-on")
        XCTAssertTrue(names("").contains("film.mp4"))
    }

    /// Signing out ends an upload, and takes what was to be sent off the device
    func testSignOut() {
        testSignIn() // with a key of its own: this one ends
        app.terminate()
        app.launchArguments = ["-tab", "more", "-copy", "/tmp/film.mp4", "-slow", "YES"]
        app.launch()
        wait(text("Uploading film.mp4"), 5)
        wait(text("Settings")).tap()
        let out = app.buttons.matching(NSPredicate(format: "label BEGINSWITH 'Sign out of'")).firstMatch
        sleep(1) // while the page comes in, a tap on it does nothing
        for _ in 0..<4 where !out.isHittable { app.swipeUp() }
        out.tap()
        wait(button("Sign out")).tap()
        wait(button("Connect"), 15)
        XCTAssertFalse(text("Uploading").exists)
        shot("o-out")
    }

    /// Without a connection the lists stay, and a page can be read
    func testAway() {
        start(["-tab", "files", "-go", "files/mine/House"])
        wait(text("Lease 2026.pdf"))
        app.terminate()
        start(["-tab", "docs", "-go", "page/mine/Documents/House/Garden.md"])
        wait(app.webViews.firstMatch.staticTexts["This year"].firstMatch, 20)
        app.terminate()
        let nobody = "http://localhost:9"
        start(["-tab", "files", "-go", "files/mine/House"], server: nobody)
        wait(text("The server can’t be reached"), 20)
        XCTAssertTrue(text("Lease 2026.pdf").exists)
        app.terminate()
        start(["-tab", "docs", "-go", "page/mine/Documents/House/Garden.md"], server: nobody)
        wait(text("Without a connection a page can only be read"), 20)
        XCTAssertTrue(text("Two more raised beds").exists)
        shot("n-page")
        button("Try again").tap()
        sleep(1)
        XCTAssertTrue(text("The server can’t be reached").exists)
    }

    func testFilm() {
        for n in names("") where n.hasPrefix("film") { api("POST", "/api/trash", ["items": [["space": "mine", "path": n]]]) }
        start(["-tab", "files", "-upload", "/tmp/film.mp4"])
        wait(text("in your attic"), 40)
        wait(text("My files")).tap()
        wait(text("film.mp4")).tap()
        sleep(4)
        shot("v-one")
        sleep(3)
        shot("v-two")
        button("Close").tap()
    }

    /// Attic in Apple's Files
    func testFilesApp() {
        start(["-tab", "files"])
        sleep(4)
        let f = XCUIApplication(bundleIdentifier: "com.apple.DocumentsApp")
        f.launch()
        let browse = f.tabBars.buttons["Browse"].firstMatch
        if browse.waitForExistence(timeout: 6) { browse.tap(); sleep(1) }
        let attic = f.cells["DOC.sidebar.item.Attic"].firstMatch
        if !attic.waitForExistence(timeout: 3) { browse.tap() } // it opens where it was the last time
        shot("a-first")
        wait(attic, 6).tap()
        let on = f.buttons["Turn On"].firstMatch
        if on.waitForExistence(timeout: 4) { on.tap(); sleep(2); if !f.staticTexts["My files"].exists, attic.exists { attic.tap() } }
        sleep(4)
        shot("a-top")
        wait(f.staticTexts["My files"].firstMatch, 15).tap()
        sleep(4)
        shot("a-mine")
        // something new from the website is there when the folder is opened
        api("POST", "/api/folders", ["space": "mine", "path": "", "name": "From the web"])
        f.buttons["Back"].firstMatch.tap()
        wait(f.staticTexts["My files"].firstMatch, 15).tap()
        XCTAssertTrue(f.cells["From the web, Folder"].firstMatch.waitForExistence(timeout: 25), "Files hears nothing of a new folder")
        shot("a-web")
        // a file comes when it is opened
        f.cells["House, Folder"].firstMatch.tap()
        sleep(3)
        shot("a-house")
        let lease = f.cells.matching(NSPredicate(format: "identifier BEGINSWITH 'Lease'")).firstMatch
        wait(lease).tap()
        sleep(6)
        shot("a-open")
        f.activate() // Preview has it now
        sleep(2)
        shot("a-back")
        // a second one of it: Files sends a file
        lease.press(forDuration: 1.2)
        wait(f.buttons["Duplicate"].firstMatch).tap()
        sleep(6)
        shot("a-twice")
        XCTAssertTrue(names("House").contains("Lease 2026 2.pdf"), "No second lease: \(names("House"))")
        api("POST", "/api/trash", ["items": [["space": "mine", "path": "House/Lease 2026 2.pdf"]]])
        // a new folder, another name, and away with it
        f.buttons["More"].firstMatch.tap()
        wait(f.buttons["New Folder"].firstMatch).tap()
        sleep(1)
        f.typeText("Made in Files\n")
        sleep(5)
        shot("a-made")
        XCTAssertTrue(names("House").contains("Made in Files"), "The server has no “Made in Files”: \(names("House"))")
        f.cells["Made in Files, Folder"].firstMatch.press(forDuration: 1.2)
        wait(f.buttons["Rename"].firstMatch).tap()
        sleep(1)
        f.typeText(" 2\n")
        sleep(5)
        shot("a-named")
        XCTAssertTrue(names("House").contains { $0.hasPrefix("Made in Files") && $0.hasSuffix("2") } || names("House").contains("2"), "No other name: \(names("House"))")
        let made = f.cells.matching(NSPredicate(format: "identifier CONTAINS '2, Folder'")).firstMatch
        wait(made).press(forDuration: 1.2)
        shot("a-menu")
        wait(f.buttons.matching(NSPredicate(format: "label BEGINSWITH 'Delete'")).firstMatch).tap()
        sleep(1)
        shot("a-sure")
        let sure = f.buttons.matching(NSPredicate(format: "label BEGINSWITH 'Delete'")).firstMatch
        if sure.exists { sure.tap() }
        sleep(5)
        shot("a-gone")
        XCTAssertFalse(names("House").contains { $0.hasPrefix("Made in Files") }, "Still there: \(names("House"))")
        api("POST", "/api/trash", ["items": [["space": "mine", "path": "From the web"]]])
    }
    /// The same as somebody on the website
    @discardableResult private func api(_ method: String, _ path: String, _ body: [String: Any]? = nil) -> [String: Any] {
        var r = URLRequest(url: URL(string: (env["SERVER"] ?? "") + path)!)
        r.httpMethod = method
        r.setValue("Bearer \(env["KEY"] ?? "")", forHTTPHeaderField: "Authorization")
        r.setValue("application/json", forHTTPHeaderField: "Content-Type")
        r.httpBody = body.flatMap { try? JSONSerialization.data(withJSONObject: $0) }
        let e = expectation(description: path), box = Box()
        URLSession.shared.dataTask(with: r) { d, _, _ in box.said = d.flatMap { try? JSONSerialization.jsonObject(with: $0) as? [String: Any] } ?? [:]; e.fulfill() }.resume()
        wait(for: [e], timeout: 15)
        return box.said
    }
    private final class Box: @unchecked Sendable { var said: [String: Any] = [:] }
    private func names(_ folder: String) -> [String] { (api("GET", "/api/files?space=mine&path=\(folder)")["items"] as? [[String: Any]] ?? []).compactMap { $0["name"] as? String } }

    /// Photos -> Share -> Attic
    func testShare() {
        start(["-tab", "files"])
        let p = XCUIApplication(bundleIdentifier: "com.apple.mobileslideshow")
        p.terminate()
        p.launch()
        let go = p.buttons["Continue"].firstMatch
        if go.waitForExistence(timeout: 4) { go.tap(); sleep(1) }
        let back = p.buttons["BackButton"].firstMatch // it opens where it was the last time
        if back.exists { back.tap(); sleep(2) }
        p.images.matching(NSPredicate(format: "label BEGINSWITH 'Photo,'")).element(boundBy: 1).tap()
        sleep(2)
        let share = p.buttons["Share"].firstMatch
        if share.waitForExistence(timeout: 5) { share.tap() }
        wait(p.cells.matching(NSPredicate(format: "label == 'Attic'")).firstMatch).tap()
        sleep(4)
        shot("s-first")
        if !p.buttons["Where to: Photos"].firstMatch.exists { // it remembers the last place
            p.buttons.matching(NSPredicate(format: "label BEGINSWITH 'Where to'")).firstMatch.tap()
            wait(p.staticTexts["Photos"].firstMatch).tap()
            sleep(1)
            shot("s-where")
            wait(p.buttons["Here"].firstMatch).tap()
            sleep(1)
        }
        p.buttons["Put it there"].firstMatch.tap()
        wait(p.staticTexts["It’s in your attic"].firstMatch, 30)
        shot("s-done")
        XCTAssertTrue(names("Photos").contains { $0.hasPrefix("IMG_") }, "Not on the server: \(names("Photos"))")
    }
    /// A link from Safari becomes a page in the documents.
    func testShareLink() {
        start(["-tab", "files"])
        let s = XCUIApplication(bundleIdentifier: "com.apple.mobilesafari")
        s.open(URL(string: "https://example.com")!)
        sleep(4)
        shot("l-safari")
        let share = s.buttons["ShareButton"].firstMatch
        if !share.waitForExistence(timeout: 3) { s.buttons["MoreMenuButton"].firstMatch.tap(); sleep(1); shot("l-more") }
        if share.exists { share.tap() } else { wait(s.buttons["Share"].firstMatch).tap() }
        sleep(2)
        shot("l-share")
        wait(s.cells.matching(NSPredicate(format: "label == 'Attic'")).firstMatch).tap()
        sleep(4)
        shot("l-first")
        s.buttons["Put it there"].firstMatch.tap()
        sleep(3) // the sheet is gone sooner than this test can look
        XCTAssertTrue(names("Documents").contains("Example Domain.md"), "No page: \(names("Documents"))")
        api("POST", "/api/trash", ["items": [["space": "mine", "path": "Documents/Example Domain.md"]]])
    }
    /// A page whose link lets others write on it, and that taken back in the list.
    func testShareWriting() {
        api("POST", "/api/pages", ["space": "mine", "dir": "Documents", "title": "Together", "text": "Words\n"])
        start(["-share", "mine/Documents/Together.md"])
        let writing = app.switches["Writing"].firstMatch, make = button("Create link")
        for _ in 0..<4 where !writing.isHittable { app.swipeUp() }
        wait(writing)
        XCTAssertEqual(writing.value as? String, "0")
        writing.switches.firstMatch.tap()
        XCTAssertEqual(writing.value as? String, "1")
        shot("w-new")
        for _ in 0..<4 where !make.isHittable { app.swipeUp() }
        make.tap()
        wait(button("Copy"))
        shot("w-made")
        button("Done").tap()
        let mine = { (self.api("GET", "/api/shares")["items"] as? [[String: Any]] ?? []).first { $0["title"] as? String == "Together" } }
        XCTAssertEqual(mine()?["writing"] as? Bool, true)
        XCTAssertEqual(mine()?["comments"] as? Bool, false)
        start(["-tab", "more"])
        wait(text("Shares")).tap()
        wait(text("others can write"))
        shot("w-list")
        wait(button("What to do with Together")).tap()
        sleep(1)
        shot("w-menu")
        wait(app.buttons["Others can write"].firstMatch).tap()
        wait(text("Nobody writes with this link any more"))
        shot("w-off")
        XCTAssertEqual(mine()?["writing"] as? Bool, false)
        XCTAssertFalse(text("others can write").exists)
    }
    /// Short links. A demo has none, so this needs a server that isn't one.
    /// What somebody else shares: Kim lives on the demo server, too, and shares a folder to change, one to look at, and pages.
    func testFromOthers() throws {
        let there = api("GET", "/api/files?space=shared&with=1")["items"] as? [[String: Any]] ?? []
        try XCTSkipUnless(there.contains { $0["by"] as? String == "Kim Example" }, "nobody else shares anything")
        start(["-tab", "files"])
        wait(text("Shared")).tap()
        wait(text("Papers"))
        shot("o-shared")
        text("House").tap()
        wait(text("Plan of the rooms"))
        shot("o-house")
        wait(button("What to do with Plan of the rooms.txt")).tap()
        wait(app.buttons["Rename"].firstMatch)
        XCTAssertFalse(app.buttons["Share a link"].exists, "what belongs to somebody else has no links")
        shot("o-menu")
        app.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.08)).tap()
        sleep(1)
        app.navigationBars.buttons.firstMatch.tap()
        wait(text("Papers")).tap()
        wait(text("Contract"))
        shot("o-look")
        wait(button("What to do with Contract.txt")).tap()
        wait(app.buttons["Copy to my files"].firstMatch)
        XCTAssertFalse(app.buttons["Rename"].exists)
        XCTAssertFalse(app.buttons["Throw away"].exists)
        shot("o-look-menu")
        app.buttons["Copy to my files"].firstMatch.tap()
        wait(text("is in My files"))
        shot("o-copied")
        start(["-tab", "docs"])
        for _ in 0..<5 where !text("From Kim").exists { app.swipeUp() }
        wait(text("From Kim"))
        shot("o-docs")
    }
    /// Sharing with people on the same Attic: scratch/house.sh makes a server where Kim and Alex live, too, and Kim shares something.
    func testPeople() throws {
        let around = { self.api("GET", "/api/with") }, mine = { (around()["mine"] as? [[String: Any]] ?? []) }
        try XCTSkipUnless((around()["people"] as? [Any])?.isEmpty == false, "nobody else lives there")
        func may(_ path: String) -> [String: Bool] { Dictionary(uniqueKeysWithValues: (mine().first { $0["path"] as? String == path }?["people"] as? [[String: Any]] ?? []).map { ($0["name"] as! String, $0["change"] as! Bool) }) }
        func choose(_ name: String, _ what: String) { wait(app.buttons.matching(NSPredicate(format: "label CONTAINS %@", "What \(name)")).firstMatch).tap(); wait(button(what)).tap(); sleep(1) }
        for x in mine() { api("DELETE", "/api/with/\(x["id"]!)") }
        api("POST", "/api/folders", ["space": "mine", "path": "House", "name": "Garden"])
        start(["-share", "mine/House"])
        wait(button("With people here"))
        shot("q-link")
        button("With people here").tap()
        wait(text("They find it in Shared"))
        sleep(1)
        shot("q-people")
        XCTAssertFalse(button("Share it").isEnabled)
        choose("Kim Example", "Can change it")
        choose("Alex", "Can look")
        shot("q-chosen")
        button("Share it").tap()
        wait(text("“House” is shared with"))
        shot("q-shared")
        XCTAssertEqual(may("House"), ["Kim Example": true, "Alex Example-Longname": false])
        // something inside it: they see it already
        start(["-share", "mine/House/Garden"])
        wait(button("With people here")).tap()
        wait(text("Sees it already, in “House”"))
        sleep(1)
        shot("q-inside")
        button("Cancel").tap()

        wait(tab("More")).tap()
        wait(text("Shares")).tap()
        wait(text("With people here"))
        sleep(1)
        shot("q-list")
        wait(button("What to do with House")).tap() // the first is one's own
        sleep(1)
        shot("q-menu")
        wait(button("Change who sees it")).tap()
        wait(text("They find it in Shared"))
        sleep(1)
        choose("Kim Example", "Can look")
        choose("Alex", "Not shared")
        shot("q-again")
        button("Save").tap()
        wait(text("“House” is shared with Kim Example"))
        wait(text("With Kim Example · can look"))
        XCTAssertEqual(may("House"), ["Kim Example": false])
        wait(button("What to do with House")).tap()
        wait(button("Stop sharing")).tap()
        wait(text("doesn’t see it any more"))
        sleep(1)
        shot("q-stop")
        app.buttons.matching(identifier: "Stop sharing").allElementsBoundByIndex.last!.tap()
        wait(text("isn’t shared with anybody any more"))
        XCTAssertEqual(may("House"), [:])
        // and leaving what somebody else shares
        let papers = button("What to do with Papers")
        for _ in 0..<4 where !papers.isHittable { app.swipeUp() }
        papers.tap()
        wait(button("Leave")).tap()
        wait(text("until Kim Example shares it with you again"))
        shot("q-leave")
        app.alerts.buttons["Leave"].firstMatch.tap()
        wait(text("isn’t in your list any more"))
        XCTAssertTrue(papers.waitForNonExistence(timeout: 8))
        shot("q-left")
        XCTAssertFalse((around()["with"] as? [[String: Any]] ?? []).contains { $0["name"] as? String == "Papers" })
    }
    /// Alone on an Attic (scratch/simreal.sh): the way to invite somebody is right there.
    func testAlone() throws {
        let people = api("GET", "/api/with")["people"] as? [Any]
        try XCTSkipUnless(people?.isEmpty == true, "somebody else lives there, or a demo")
        start(["-tab", "files"])
        wait(text("My files")).tap()
        wait(button("What to do with House")).tap()
        wait(button("Share")).tap()
        wait(button("With people here")).tap()
        wait(text("Nobody else lives here yet"))
        sleep(1)
        shot("n-nobody")
        button("Invite somebody").tap()
        wait(app.webViews.buttons["Invite"].firstMatch, 20)
        sleep(1)
        shot("n-people")
        app.navigationBars.buttons.firstMatch.tap()
        wait(text("House"))
    }
    /// A link that is there already gets another title, a password, an end and a limit.
    func testChange() {
        for x in api("GET", "/api/shares")["items"] as? [[String: Any]] ?? [] { api("DELETE", "/api/shares/\(x["id"]!)") }
        let id = api("POST", "/api/shares", ["kind": "files", "title": "Lease", "message": "", "items": [["space": "mine", "path": "House/Lease 2026.pdf"]], "expires": 0, "views": 0, "notify": false])["id"]!
        api("POST", "/api/shares", ["kind": "request", "title": "Photos of the wedding", "message": "", "to": ["space": "mine", "path": "House"], "expires": 0, "notify": true, "maxBytes": 5_000_000_000, "maxFiles": 20])
        let now = { (t: String) in (self.api("GET", "/api/shares")["items"] as? [[String: Any]] ?? []).first { $0["title"] as? String == t } ?? [:] }
        start(["-tab", "more"])
        wait(text("Shares")).tap()
        wait(button("What to do with Lease")).tap()
        sleep(1)
        shot("c-menu")
        wait(button("Change")).tap()
        let title = wait(app.textFields["Title"].firstMatch)
        XCTAssertEqual(title.value as? String, "Lease")
        title.coordinate(withNormalizedOffset: CGVector(dx: 0.99, dy: 0.5)).tap()
        title.typeText(" of the house")
        for s in ["Stops working", "Password", "View limit"] { wait(app.switches[s].firstMatch).switches.firstMatch.tap() }
        let secret = wait(app.textFields.matching(NSPredicate(format: "placeholderValue == 'Password'")).firstMatch)
        secret.tap()
        secret.typeText("sesame")
        shot("c-form")
        for _ in 0..<4 where !button("Save").isHittable { app.swipeUp() }
        shot("c-below")
        button("Save").tap()
        wait(text("Saved"))
        shot("c-saved")
        let l = now("Lease of the house")
        XCTAssertEqual(l["id"] as? Int, id as? Int)
        XCTAssertEqual(l["password"] as? Bool, true)
        XCTAssertEqual(l["maxViews"] as? Int, 10)
        let days = ((l["expires"] as? Double ?? 0) - Date.now.timeIntervalSince1970) / 86400
        XCTAssertTrue(days > 6 && days < 8.1, "\(days) days")
        // once more: the password stays as it was, and it doesn't end any more
        wait(button("What to do with Lease of the house")).tap()
        wait(button("Change")).tap()
        wait(app.switches["Stops working"].firstMatch).switches.firstMatch.tap()
        shot("c-again")
        for _ in 0..<4 where !button("Save").isHittable { app.swipeUp() }
        button("Save").tap()
        wait(text("Saved"))
        XCTAssertEqual(now("Lease of the house")["password"] as? Bool, true)
        XCTAssertEqual(now("Lease of the house")["expires"] as? Int, 0)
        // asking for files has other limits
        sleep(4)
        wait(button("What to do with Photos of the wedding")).tap()
        wait(button("Change")).tap()
        wait(app.textFields["GB"].firstMatch)
        shot("c-request")
        for _ in 0..<4 where !button("Save").isHittable { app.swipeUp() }
        button("Save").tap()
        wait(text("Saved"))
        XCTAssertEqual(now("Photos of the wedding")["maxBytes"] as? Int, 5_000_000_000)
        XCTAssertEqual(now("Photos of the wedding")["maxFiles"] as? Int, 20)
    }
    /// The pages for whoever looks after the server, and one's own account. What is important asks who is there: the website first, Face ID from then on.
    func testOwner() throws {
        guard let code = env["RECOVERY"], !code.isEmpty else { throw XCTSkip("only with a server that isn't a demo") }
        start(["-tab", "more"])
        let home = XCUIApplication(bundleIdentifier: "com.apple.springboard"), page = app.webViews.firstMatch
        let has = { (s: String) in page.descendants(matching: .any).matching(NSPredicate(format: "label CONTAINS %@", s)).firstMatch }
        let back = { self.app.navigationBars.buttons.firstMatch.tap(); sleep(1) }
        wait(text("This server"))
        shot("a-more")
        text("This server").tap()
        wait(has("Your files are only as safe as your backup"), 20)
        sleep(1)
        shot("a-server")
        for _ in 0..<5 where !has("Set it up").isHittable { app.swipeUp() }
        has("Set it up").tap()
        wait(app.navigationBars["Backup"].firstMatch)
        sleep(2)
        shot("a-backup")
        back()
        shot("a-back")
        wait(app.navigationBars["This server"].firstMatch)
        XCTAssertTrue(has("Your files are only as safe as your backup").exists)
        back()
        text("People").tap()
        wait(has("Invite"), 20)
        sleep(1)
        shot("a-people")
        page.buttons["Invite"].firstMatch.tap()
        let name = wait(page.textFields.firstMatch)
        name.tap()
        name.typeText("Robin")
        shot("a-ask")
        page.buttons["Make the invitation"].firstMatch.tap()
        sleep(2)
        shot("a-asked")
        wait(home.buttons["Continue"].firstMatch).tap()
        let web = app.webViews.element(boundBy: app.webViews.count - 1)
        sleep(3)
        shot("a-door")
        if web.links["Use your recovery code"].firstMatch.waitForExistence(timeout: 10) {
            web.links["Use your recovery code"].firstMatch.tap()
            sleep(1)
            let f = app.webViews.textFields.matching(NSPredicate(format: "label != 'Name' AND label != 'Room in GB'")).firstMatch
            f.tap()
            f.typeText(code)
            app.webViews.buttons["Sign in"].firstMatch.tap()
            wait(app.webViews.buttons["I have put it away"].firstMatch).tap()
        }
        wait(app.webViews.buttons["Yes, it’s me"].firstMatch, 15).tap()
        wait(has("It works once, for a week"), 15)
        sleep(1)
        shot("a-invited")
        page.buttons["Done"].firstMatch.tap()
        wait(has("Robin"))
        back()
        text("Account").tap()
        wait(has("Signing in"), 20)
        sleep(1)
        shot("a-account")
        XCTAssertFalse(page.buttons["Dark"].exists, "the app has that itself")
        // from now on without the website, if the server has forgotten in the meantime (house.sh makes it forget)
        page.buttons["New code"].firstMatch.tap()
        XCTAssertFalse(home.buttons["Continue"].firstMatch.waitForExistence(timeout: 2), "It went through the website again")
        shot("a-face")
        passcode()
        wait(has("It is shown only now"), 15)
        sleep(1)
        shot("a-code")
        page.buttons["I have put it away"].firstMatch.tap()
        for i in 1...4 { app.swipeUp(); sleep(1); shot("a-account\(i)") }
        XCTAssertTrue(has("This device").exists)
    }
    /// The backup as a page in the app: the kit goes wherever somebody wants it, and what is lost comes back.
    func testBackup() throws {
        try XCTSkipIf(api("PUT", "/api/backup", ["kind": "folder", "hour": 3])["key"] == nil, "a demo, or it has to be asked who is there (FRESH=1 scratch/house.sh)")
        start(["-tab", "more"])
        let page = app.webViews.firstMatch, has = { (s: String) in page.descendants(matching: .any).matching(NSPredicate(format: "label CONTAINS %@", s)).firstMatch }
        wait(text("This server")).tap()
        wait(has("You haven’t saved the recovery kit"), 20)
        sleep(1)
        shot("b-server")
        has("Have a look").tap()
        wait(app.navigationBars["Backup"].firstMatch)
        wait(has("Everything is backed up"), 20)
        sleep(1)
        shot("b-overview")
        page.buttons["Save it"].firstMatch.tap()
        wait(page.buttons["Save the kit"].firstMatch)
        sleep(1)
        shot("b-kit")
        page.buttons["Save the kit"].firstMatch.tap()
        wait(app.otherElements["ActivityListView"].firstMatch)
        sleep(2)
        shot("b-sheet")
        XCTAssertTrue(app.descendants(matching: .any).matching(NSPredicate(format: "label CONTAINS 'Attic backup kit'")).firstMatch.exists)
        app.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.1)).tap()
        sleep(1)
        let saved = page.buttons["I’ve saved it"].firstMatch
        if app.otherElements["ActivityListView"].firstMatch.exists { app.buttons["Close"].firstMatch.tap(); sleep(1) }
        wait(saved).tap()
        XCTAssertTrue(has("You haven’t saved the recovery kit").waitForNonExistence(timeout: 8))
        for _ in 0..<4 where !has("Back up now").isHittable { app.swipeUp() }
        shot("b-saved")
        has("Back up now").tap()
        sleep(3)
        shot("b-now")
        // a file of that day comes back
        let day = page.links.matching(NSPredicate(format: "label CONTAINS ', 20'")).firstMatch
        for _ in 0..<4 where !day.isHittable { app.swipeUp() }
        wait(day).tap()
        wait(has("House"))
        sleep(1)
        shot("b-day")
    }
    /// Words that are in a file, and the list of what is to do.
    func testInside() {
        api("POST", "/api/pages", ["space": "mine", "dir": "Documents", "title": "Weekend", "text": "- [ ] Sweep the chimney\n- [x] Buy firewood\n"])
        start(["-tab", "home"])
        wait(text("To do")).tap()
        wait(app.webViews.staticTexts.matching(NSPredicate(format: "label CONTAINS 'Sweep the chimney'")).firstMatch, 20)
        shot("i-todo")
        start(["-tab", "home"])
        let f = wait(app.searchFields.firstMatch)
        f.tap()
        f.typeText("greenhouse")
        wait(text("In your files"), 20)
        shot("i-found")
    }
    func testShort() throws {
        try XCTSkipIf((api("GET", "/api/shorts")["items"] as? [Any]) == nil, "a demo")
        start(["-tab", "more"])
        wait(text("Shares")).tap()
        wait(button("New link")).tap()
        wait(button("Short link")).tap()
        let to = wait(app.textFields["Where it leads"].firstMatch)
        to.tap()
        to.typeText("https://www.example.org/a/very/long/address?with=much&behind=it")
        app.textFields["A name of your own (else random)"].firstMatch.tap()
        app.textFields["A name of your own (else random)"].firstMatch.typeText("soup")
        shot("k-new")
        button("Make it short").tap()
        wait(text("/soup"))
        sleep(1)
        shot("k-made")
        button("Done").tap()
        let more = button("What to do with localhost:8497/soup")
        wait(more).tap()
        wait(button("Change")).tap()
        let old = wait(app.textFields["Where it leads"].firstMatch)
        XCTAssertEqual(old.value as? String, "https://www.example.org/a/very/long/address?with=much&behind=it")
        app.textFields["A note for you"].firstMatch.tap()
        app.textFields["A note for you"].firstMatch.typeText("Winter soup")
        button("Save").tap()
        wait(text("Winter soup"))
        wait(more).tap()
        wait(button("Pause it")).tap()
        wait(text("Paused"))
        shot("k-list")
        wait(more).tap()
        wait(button("Delete it")).tap()
        wait(app.buttons["Delete it"].firstMatch).tap()
        XCTAssertTrue(more.waitForNonExistence(timeout: 8))
        // a share made shorter
        start(["-share", "mine/House/Lease 2026.pdf"])
        wait(button("Create link")).tap()
        wait(button("Make it shorter")).tap()
        XCTAssertTrue(button("Make it shorter").waitForNonExistence(timeout: 8))
        sleep(1)
        shot("k-share")
        // and out of Safari
        let s = XCUIApplication(bundleIdentifier: "com.apple.mobilesafari")
        s.open(URL(string: "https://example.com")!)
        sleep(4)
        let share = s.buttons["ShareButton"].firstMatch
        if !share.waitForExistence(timeout: 3) { s.buttons["MoreMenuButton"].firstMatch.tap(); sleep(1) }
        if share.exists { share.tap() } else { wait(s.buttons["Share"].firstMatch).tap() }
        sleep(2)
        wait(s.cells.matching(NSPredicate(format: "label == 'Attic'")).firstMatch).tap()
        sleep(4)
        shot("k-safari")
        s.buttons["Make a short link"].firstMatch.tap()
        sleep(1)
        shot("k-copied")
        sleep(3)
        let all = api("GET", "/api/shorts")["items"] as? [[String: Any]] ?? []
        XCTAssertTrue(all.contains { ($0["url"] as? String)?.hasPrefix("https://example.com") == true && $0["title"] as? String == "Example Domain" }, "\(all)")
    }

    /// Another app changes a file: the new one arrives, and the one before stays as an older version.
    func testMarkup() {
        start(["-tab", "files"])
        let p = XCUIApplication(bundleIdentifier: "com.apple.Preview")
        p.terminate() // else it still has its pens out from the last time
        sleep(3)
        let f = XCUIApplication(bundleIdentifier: "com.apple.DocumentsApp")
        f.launch()
        let browse = f.tabBars.buttons["Browse"].firstMatch
        if browse.waitForExistence(timeout: 6) { browse.tap(); sleep(1) }
        let attic = f.cells["DOC.sidebar.item.Attic"].firstMatch
        for _ in 0..<4 where !attic.waitForExistence(timeout: 2) { browse.tap() }
        wait(attic, 6).tap()
        wait(f.staticTexts["My files"].firstMatch, 15).tap()
        sleep(3)
        f.cells["House, Folder"].firstMatch.tap()
        sleep(3)
        wait(f.cells.matching(NSPredicate(format: "identifier BEGINSWITH 'Lease'")).firstMatch).tap()
        sleep(6)
        shot("m-open")
        let was = size("House", "Lease 2026.pdf")
        wait(p.buttons["Markup"].firstMatch, 6).tap()
        sleep(2)
        shot("m-pens")
        let page = p.scrollViews["PDFScrollView"].firstMatch
        page.coordinate(withNormalizedOffset: .init(dx: 0.3, dy: 0.7)).press(forDuration: 0.05, thenDragTo: page.coordinate(withNormalizedOffset: .init(dx: 0.7, dy: 0.76)))
        sleep(1)
        shot("m-drawn")
        f.activate()
        sleep(8)
        shot("m-back")
        XCTAssertNotEqual(size("House", "Lease 2026.pdf"), was, "What was drawn isn’t on the server")
        let before = api("GET", "/api/versions?space=mine&path=House/Lease%202026.pdf")["items"] as? [[String: Any]] ?? []
        XCTAssertTrue(before.contains { $0["size"] as? Int == was }, "The one before is gone: \(before)")
    }
    private func size(_ folder: String, _ name: String) -> Int { (api("GET", "/api/files?space=mine&path=\(folder)")["items"] as? [[String: Any]] ?? []).first { $0["name"] as? String == name }?["size"] as? Int ?? 0 }
    /// Signed in twice: each one has its own place in Files.
    func testBoth() {
        testSignIn()
        app.terminate()
        start(["-both", "YES", "-tab", "more"])
        sleep(3)
        shot("b-more")
        let f = XCUIApplication(bundleIdentifier: "com.apple.DocumentsApp")
        f.terminate()
        f.launch()
        let browse = f.tabBars.buttons["Browse"].firstMatch
        if browse.waitForExistence(timeout: 6) { browse.tap(); sleep(1); browse.tap(); sleep(1); browse.tap() }
        sleep(3)
        shot("b-files")
        let all = f.cells.matching(NSPredicate(format: "identifier == 'DOC.sidebar.item.Attic'"))
        XCTAssertEqual(all.count, 2)
        for i in 0..<2 {
            all.element(boundBy: i).tap()
            wait(f.staticTexts["My files"].firstMatch, 15)
            shot("b-in-\(i)")
            browse.tap()
            sleep(1)
            if !all.firstMatch.exists { browse.tap(); sleep(1) }
        }
    }
}
