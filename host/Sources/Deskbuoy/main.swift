import CoreGraphics
import Foundation
import IOKit.pwr_mgt

// Login, a live view of the screen, and mouse and keyboard control.

setvbuf(stdout, nil, _IOLBF, 0)
// When running by itself, output goes to a log file. Start it over once it passes 1 MB.
var output = stat()
if fstat(1, &output) == 0, output.st_mode & S_IFMT == S_IFREG, output.st_size > 1_000_000 { ftruncate(1, 0) }
umask(0o077)
signal(SIGPIPE, SIG_IGN)

func fail(_ message: String) -> Never {
    FileHandle.standardError.write(Data((message + "\n").utf8))
    exit(1)
}

if CommandLine.arguments.count > 1 {
    do { try Commands.run(CommandLine.arguments[1]) } catch { fail("\(error)") }
    exit(0)
}

// A double-click hands over to the background copy, which macOS keeps running.
let isApp = Bundle.main.bundleIdentifier != nil
if isApp, !LoginItem.isBackgroundCopy { LoginItem.handOver() }

if !isApp, !AuthStore.exists { fail("No login yet. Run this first:  swift run -c release Deskbuoy setup") }
if AuthStore.exists {
    do { _ = try AuthStore.load() } catch { log("The login file cannot be read, so nobody can log in. Run setup again. (\(error))") }
}

func page(_ name: String, _ kind: String = "html") -> Data {
    // Inside the installed app first, then the build folder.
    let installed = Bundle.main.url(forResource: name, withExtension: kind, subdirectory: "web")
    guard let url = installed ?? Bundle.module.url(forResource: name, withExtension: kind, subdirectory: "web"),
          let data = try? Data(contentsOf: url) else { fail("web/\(name).\(kind) is missing from the build") }
    return data
}

let fake = ProcessInfo.processInfo.environment["DESKBUOY_FAKE"] == "1"
Displays.fake = fake
if !fake, !CGPreflightScreenCaptureAccess() {
    log("Screen Recording permission is missing. Allow \(isApp ? "Deskbuoy" : "Terminal") in System Settings > Privacy & Security > Screen & System Audio Recording")
    if !isApp { CGRequestScreenCaptureAccess() }
}
if !fake, !InputControl.allowed {
    log("Control permission is missing. Allow \(isApp ? "Deskbuoy" : "Terminal") in System Settings > Privacy & Security > System & App Protection Override (Accessibility before macOS 27)")
    if !isApp { CGRequestPostEventAccess() }
}

// Keep the Mac from falling asleep on its own while this runs. Closing the lid still puts it to sleep.
var awake = IOPMAssertionID(0)
IOPMAssertionCreateWithName(
    kIOPMAssertionTypePreventUserIdleSystemSleep as CFString, IOPMAssertionLevel(kIOPMAssertionLevelOn),
    "Deskbuoy is running" as CFString, &awake)

let port = UInt16(ProcessInfo.processInfo.environment["PORT"] ?? "") ?? 8797
var server: Server?
func startServer(onViewing: ((Bool) -> Void)? = nil) {
    do {
        let new = try Server(port: port, home: page("index"), login: page("login"), icon: page("icon", "png"), feed: ScreenFeed(fake: fake), input: InputControl(record: fake), clipboard: Clipboard(fake: fake), fake: fake)
        new.onViewing = onViewing
        new.start()
        Watchdog.watch(new.queues)
        if fake, let delay = Double(ProcessInfo.processInfo.environment["DESKBUOY_FREEZE_AFTER"] ?? "") {
            new.queues[0].asyncAfter(deadline: .now() + delay) { sleep(600) }  // only for testing the watchdog
        }
        server = new
    } catch {
        fail("Could not start: \(error)")
    }
}

// The installed app has a menu bar icon and a window. Started from Terminal, there is only the server.
if !isApp {
    startServer()
    dispatchMain()
}
var menuBar: MenuBarApp?
menuBar = MenuBarApp(port: port, fake: fake) { startServer { menuBar?.viewingChanged($0) } }
menuBar!.run()
