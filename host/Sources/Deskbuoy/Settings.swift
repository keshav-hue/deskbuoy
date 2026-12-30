import Foundation

/// Choices that must survive a restart. None of them are secret.
struct Settings: Codable {
    var linkOn = false
    var name = "my-desk"
    var setupDone = false
    var signedIn = false
    /// Identifies the installed build, to notice updates.
    var build = ""
    /// Who signed it. macOS keeps permissions as long as this stays the same.
    var signer = ""
    /// Send video straight to the browser when the networks allow it.
    var direct = true
    /// Let the viewer send and get files.
    var files = false
    /// Set just before the app restarts itself, so the window comes back.
    var openWindow = false

    init() {}

    /// Missing values keep their defaults, so settings saved by another version still work.
    init(from decoder: Decoder) throws {
        let saved = try decoder.container(keyedBy: CodingKeys.self)
        linkOn = try saved.decodeIfPresent(Bool.self, forKey: .linkOn) ?? linkOn
        name = try saved.decodeIfPresent(String.self, forKey: .name) ?? name
        setupDone = try saved.decodeIfPresent(Bool.self, forKey: .setupDone) ?? setupDone
        signedIn = try saved.decodeIfPresent(Bool.self, forKey: .signedIn) ?? signedIn
        openWindow = try saved.decodeIfPresent(Bool.self, forKey: .openWindow) ?? openWindow
        build = try saved.decodeIfPresent(String.self, forKey: .build) ?? build
        direct = try saved.decodeIfPresent(Bool.self, forKey: .direct) ?? direct
        files = try saved.decodeIfPresent(Bool.self, forKey: .files) ?? files
        signer = try saved.decodeIfPresent(String.self, forKey: .signer) ?? signer
    }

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
