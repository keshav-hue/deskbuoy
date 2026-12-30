import AppKit
import Security

/// Lets macOS start Deskbuoy at login and start it again if it stops.
enum LoginItem {
    static let label = Bundle.main.bundleIdentifier ?? "deskbuoy.host"
    private static let library = FileManager.default.urls(for: .libraryDirectory, in: .userDomainMask)[0]
    static let file = library.appendingPathComponent("LaunchAgents/\(label).plist")
    private static var logFile: String {
        library.appendingPathComponent("Logs/\(label == "deskbuoy.host" ? "Deskbuoy" : label).log").path
    }
    private static let domain = "gui/\(getuid())"
    static let openWindow = Notification.Name("\(label).open")

    /// True when macOS started this copy as the background program, not a double-click.
    static var isBackgroundCopy: Bool { ProcessInfo.processInfo.environment["XPC_SERVICE_NAME"] == label }

    /// Called when the app is opened by hand. Hands over to the background copy, then quits.
    static func handOver() -> Never {
        let path = Bundle.main.bundlePath
        // From these places the app can disappear, so starting at login would break.
        if path.contains("/AppTranslocation/") || path.contains("/Downloads/") || path.hasPrefix("/Volumes/") {
            tell("Move Deskbuoy to your Applications folder first", "Then open it from there.")
            exit(0)
        }
        Settings.change { $0.openWindow = true }
        let wanted = plist()
        let running = launchctl("print", "\(domain)/\(label)")
        let old = Settings.load(), new = identity()
        if !old.build.isEmpty, old.signer != new.signer {
            // Permissions belong to the old signer. Clear them, or they look on but do nothing.
            for service in ["ScreenCapture", "Accessibility", "PostEvent"] { run("/usr/bin/tccutil", ["reset", service, label]) }
        }
        if old.build != new.build || old.signer != new.signer {
            Settings.change { ($0.build, $0.signer) = (new.build, new.signer) }
        }
        if running, old.build == new.build, NSDictionary(contentsOf: file) == wanted as NSDictionary {
            // Show the window of the copy that is already running, or start it if it is not.
            DistributedNotificationCenter.default().postNotificationName(openWindow, object: nil, userInfo: nil, deliverImmediately: true)
            launchctl("kickstart", "\(domain)/\(label)")
            exit(0)
        }
        do {
            for folder in [file.deletingLastPathComponent().path, (logFile as NSString).deletingLastPathComponent] {
                try FileManager.default.createDirectory(atPath: folder, withIntermediateDirectories: true)
            }
            let data = try PropertyListSerialization.data(fromPropertyList: wanted, format: .xml, options: 0)
            try data.write(to: file, options: .atomic)
        } catch {
            tell("Deskbuoy could not set itself up", error.localizedDescription)
            exit(1)
        }
        if running { launchctl("bootout", "\(domain)/\(label)") }
        // Right after stopping the old copy, macOS can refuse for a moment.
        for _ in 0..<10 where !launchctl("bootstrap", domain, file.path) { usleep(500_000) }
        if !launchctl("print", "\(domain)/\(label)") {
            tell("Deskbuoy could not start in the background", "Restart your Mac and open Deskbuoy again.")
        }
        exit(0)
    }

    /// Stops Deskbuoy and stops it from starting at login.
    static func remove() {
        try? FileManager.default.removeItem(at: file)
        log("Stopped by the user")
        launchctl("bootout", "\(domain)/\(label)")
        exit(0)
    }

    private static func plist() -> [String: Any] {
        // Extra settings are only ever present during the automatic checks.
        let extra = ProcessInfo.processInfo.environment.filter { $0.key.hasPrefix("DESKBUOY_") || $0.key == "PORT" }
        return [
            "Label": label,
            "ProgramArguments": [Bundle.main.executablePath!],
            "RunAtLoad": true,
            "KeepAlive": true,
            "ThrottleInterval": 5,
            "ProcessType": "Interactive",
            "LimitLoadToSessionType": "Aqua",
            "StandardOutPath": logFile,
            "StandardErrorPath": logFile,
            "EnvironmentVariables": extra,
        ]
    }

    /// The exact build, and the rule macOS uses to recognise the app when it has granted permissions.
    private static func identity() -> (build: String, signer: String) {
        var code: SecCode?, file: SecStaticCode?, info: CFDictionary?, rule: SecRequirement?, text: CFString?
        guard SecCodeCopySelf([], &code) == errSecSuccess, let code,
              SecCodeCopyStaticCode(code, [], &file) == errSecSuccess, let file,
              SecCodeCopySigningInformation(file, [], &info) == errSecSuccess,
              let hash = (info as? [String: Any])?[kSecCodeInfoUnique as String] as? Data,
              SecCodeCopyDesignatedRequirement(file, [], &rule) == errSecSuccess, let rule,
              SecRequirementCopyString(rule, [], &text) == errSecSuccess, let text else { return ("unknown", "unknown") }
        return (hash.map { String(format: "%02x", $0) }.joined(), text as String)
    }

    @discardableResult private static func launchctl(_ arguments: String...) -> Bool { run("/bin/launchctl", arguments) }

    @discardableResult private static func run(_ tool: String, _ arguments: [String]) -> Bool {
        let process = Process()
        process.executableURL = URL(fileURLWithPath: tool)
        process.arguments = arguments
        process.standardOutput = FileHandle.nullDevice
        process.standardError = FileHandle.nullDevice
        guard (try? process.run()) != nil else { return false }
        process.waitUntilExit()
        return process.terminationStatus == 0
    }

    private static func tell(_ title: String, _ text: String) {
        let app = NSApplication.shared
        app.setActivationPolicy(.accessory)
        app.activate(ignoringOtherApps: true)
        let alert = NSAlert()
        alert.messageText = title
        alert.informativeText = text
        alert.runModal()
    }
}
