import Foundation

/// Choices that must survive a restart. None of them are secret.
struct Settings: Codable, Equatable {
    var linkOn = false
    var name = "my-desk"
    var setupDone = false
    var signedIn = false
    /// Identifies the installed build, to notice updates.
    var build = ""
    /// Set just before the app restarts itself, so the window comes back.
    var openWindow = false

    private static var file: URL { AuthStore.folder.appendingPathComponent("settings.json") }

    static func load() -> Settings {
        guard let data = try? Data(contentsOf: file) else { return Settings() }
        return (try? JSONDecoder().decode(Settings.self, from: data)) ?? Settings()
    }

    static func change(_ edit: (inout Settings) -> Void) {
        var settings = load()
        edit(&settings)
        do {
            try FileManager.default.createDirectory(
                at: AuthStore.folder, withIntermediateDirectories: true, attributes: [.posixPermissions: 0o700])
            try JSONEncoder().encode(settings).write(to: file, options: .atomic)
        } catch { log("Could not save settings: \(error)") }
    }
}
