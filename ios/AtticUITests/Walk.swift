import XCTest

/// Goes through the app like somebody with a finger. It needs a demo server (DEMO=on) and a key for it:
/// TEST_RUNNER_SERVER=http://localhost:8497 TEST_RUNNER_KEY=atticapp_… xcodebuild test -only-testing:AtticUITests …
@MainActor final class Walk: XCTestCase {
    let app = XCUIApplication(), env = ProcessInfo.processInfo.environment
    override func setUp() async throws { continueAfterFailure = false }
    private func start(_ more: [String] = [], signedIn: Bool = true) {
        app.launchArguments = (signedIn ? ["-server", env["SERVER"] ?? "", "-key", env["KEY"] ?? ""] : ["-signout", "YES"]) + more
        app.launch()
    }
    private func shot(_ name: String) { let a = XCTAttachment(screenshot: XCUIScreen.main.screenshot()); a.name = name; a.lifetime = .keepAlways; add(a); if let d = env["SHOTS"] { try? XCUIScreen.main.screenshot().pngRepresentation.write(to: URL(filePath: "\(d)/\(name).png")) } }
    @discardableResult private func wait(_ e: XCUIElement, _ s: Double = 10, line: UInt = #line) -> XCUIElement { XCTAssertTrue(e.waitForExistence(timeout: s), "\(e) isn’t there", line: line); return e }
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
        wait(web.buttons["Open the demo"].firstMatch, 20).tap()
        wait(web.buttons["Connect"].firstMatch, 20)
        shot("s-web")
        web.buttons["Connect"].firstMatch.tap()
        wait(text("GO ON WHERE YOU WERE"), 15)
        shot("s-in")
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
        wait(button("Keep on this device")).tap()
        wait(text("is coming onto this device"))
        wait(app.images["On this device"].firstMatch, 10)
        text("Lease 2026.pdf").tap()
        wait(button("Close"))
        sleep(2)
        shot("k-view")
        button("Close").tap()
        app.tabBars.buttons["More"].firstMatch.tap()
        wait(text("On this device")).tap()
        wait(text("Lease 2026.pdf"))
        shot("k-kept")
    }

    func testLink() {
        start(["-share", "mine/House/Lease 2026.pdf"])
        wait(app.switches["Password"].firstMatch).switches.firstMatch.tap()
        wait(app.textFields["Password"].firstMatch).tap()
        app.textFields["Password"].firstMatch.typeText("sesame")
        button("Create link").tap()
        wait(text("The password isn’t in the link"))
        sleep(1)
        shot("l-made")
        button("Done").tap()
        app.tabBars.buttons["More"].firstMatch.tap()
        wait(text("Shares")).tap()
        wait(button("What to do with Lease 2026.pdf")).tap()
        wait(button("Pause it")).tap()
        wait(text("Paused"))
        shot("l-list")
    }

    func testPage() {
        start(["-tab", "docs"])
        wait(text("House")).tap()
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

    /// The key for a server opens with Face ID or the passcode; a simulator takes any passcode
    func passcode() {
        let home = XCUIApplication(bundleIdentifier: "com.apple.springboard"), field = home.secureTextFields.firstMatch
        guard field.waitForExistence(timeout: 8) else { return }
        field.tap()
        field.typeText("1\n")
    }

    func testServer() {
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
        print("FILESTREE"); print(f.debugDescription)
    }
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
        print("PHOTOSTREE"); print(p.debugDescription)
    }
}
