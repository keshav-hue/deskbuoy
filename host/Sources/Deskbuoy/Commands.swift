import Foundation

/// Commands typed on the Mac: setup, codes, password, logout-all, stop.
enum Commands {
    static func run(_ name: String) throws {
        switch name {
        case "setup": try setup()
        case "codes": try newCodes()
        case "password":
            _ = try AuthStore.load()
            try AuthStore.changePassword(askNew())
            print("Password changed. Every device was logged out. Your codes still work.")
        case "stop": LoginItem.remove()
        case "logout-all":
            try AuthStore.update { $0.epoch += 1 }
            print("Every device will be logged out within 5 seconds.")
        default:
            throw AuthError(description: "Unknown command. Use: setup, codes, password, logout-all, stop, or nothing to start the server.")
        }
    }

    private static func setup() throws {
        if AuthStore.exists {
            print("A login already exists. Continuing replaces the password and all codes, and logs every device out.")
            print("Type yes to continue: ", terminator: "")
            fflush(stdout)
            guard readLine() == "yes" else { throw AuthError(description: "Nothing was changed.") }
        }
        print("Choose a password of at least \(AuthStore.minPassword) characters. Four or five random words work well.")
        print("Do not reuse your Mac password. Nothing appears while you type.")
        let password = try askNew()
        let codes = try AuthStore.create(password: password)
        show(codes)
    }

    private static func askNew() throws -> String {
        let password = try ask("Password: ")
        guard password.count >= AuthStore.minPassword, password.utf8.count <= AuthStore.maxPassword else {
            throw AuthError(description: "It must have at least \(AuthStore.minPassword) characters. Nothing was changed.")
        }
        guard try ask("Same password again: ") == password else {
            throw AuthError(description: "The passwords did not match. Nothing was changed.")
        }
        return password
    }

    private static func newCodes() throws {
        let codes = try AuthStore.replaceCodes()
        print("All older codes have stopped working.")
        show(codes)
    }

    private static func show(_ codes: [String]) {
        print("\nWrite these down and keep them with you, away from the phone. They are shown only once.")
        print("Each one works for a single login.\n")
        for (i, code) in codes.enumerated() {
            print(String(format: "%2d.  ", i + 1) + AuthStore.display(code))
        }
        print("")
    }

    private static func ask(_ prompt: String) throws -> String {
        var buffer = [CChar](repeating: 0, count: 1024)
        guard readpassphrase(prompt, &buffer, buffer.count, RPP_REQUIRE_TTY) != nil else {
            throw AuthError(description: "Run this in a Terminal window.")
        }
        defer { memset_s(&buffer, buffer.count, 0, buffer.count) }
        return String(cString: buffer)
    }
}
