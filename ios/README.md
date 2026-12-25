# Attic for iPhone and iPad

SwiftUI, for iOS 17 and later. The project file isn't in git; [XcodeGen](https://github.com/yonaskolb/XcodeGen) makes it:

    brew install xcodegen
    cd ios
    xcodegen generate
    open Attic.xcodeproj

To run it on your own device, change `BUNDLE_ID` in `project.yml` to something of your own and choose your team in Xcode. The app group and the keychain group follow from it.

| Folder | What it is |
|---|---|
| `Attic` | the app |
| `AtticShare` | "Attic" in the share menu of other apps |
| `AtticFiles` | Attic in Apple's Files app |
| `Shared` | the connection to the server, uploads, the look: for all three |
| `AtticTests` | unit tests |
| `AtticUITests` | walks through the app in a simulator |

`Shared/Words.json` has the website's words for what can go wrong. It is made from `web/lib.js`:

    WRITE=1 go test ./internal/app -run TestWordsOfTheApp

## Tests

The walks need a demo server (`DEMO=on`, see `web/help/running.md`) and a key for it:

    TEST_RUNNER_SERVER=http://localhost:8080 TEST_RUNNER_KEY=atticapp_… \
      xcodebuild test -project Attic.xcodeproj -scheme Attic -destination 'platform=iOS Simulator,name=iPhone 18 Pro' CODE_SIGN_IDENTITY=-

## A release

`sh scripts/release.sh <build>` makes an archive and sends nothing anywhere. With `export` it is signed, with `upload` it goes to App Store Connect.
