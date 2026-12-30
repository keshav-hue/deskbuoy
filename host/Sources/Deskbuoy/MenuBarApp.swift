import AppKit
import SwiftUI

/// The menu bar icon and window of the installed app. The server keeps running without them.
final class MenuBarApp: NSObject, NSApplicationDelegate, NSWindowDelegate, NSMenuDelegate {
    private let model: AppModel
    private let snapshots: String?
    private var item: NSStatusItem?
    private var window: NSWindow?
    private var timer: Timer?
    private let status = NSMenuItem(title: "", action: nil, keyEquivalent: "")

    private let startServer: () -> Void
    private var serverStarted = false

    /// `startServer` runs once, as soon as a login exists.
    init(port: UInt16, fake: Bool, startServer: @escaping () -> Void) {
        self.startServer = startServer
        model = AppModel(port: port, fake: fake)
        snapshots = fake ? ProcessInfo.processInfo.environment["DESKBUOY_SNAPSHOTS"] : nil
    }

    func run() -> Never {
        // After a crash, macOS can ask whether to reopen windows. Nobody is there to answer.
        UserDefaults.standard.register(defaults: ["ApplePersistenceIgnoreState": true, "NSQuitAlwaysKeepsWindows": false])
        // The server comes first, so no window problem can keep the phone out.
        model.onLoginCreated = { [weak self] in self?.loginReady() }
        if AuthStore.exists { loginReady() }

        let app = NSApplication.shared
        app.setActivationPolicy(.accessory)
        app.delegate = self
        withExtendedLifetime(self) { app.run() }
        exit(0)
    }

    func viewingChanged(_ viewing: Bool) {
        DispatchQueue.main.async { [self] in
            model.viewing = viewing
            showIcon()
        }
    }

    func applicationDidFinishLaunching(_ notification: Notification) {
        let item = NSStatusBar.system.statusItem(withLength: NSStatusItem.squareLength)
        let menu = NSMenu()
        menu.delegate = self
        menu.addItem(status)
        menu.addItem(.separator())
        menu.addItem(withTitle: "Open Deskbuoy…", action: #selector(open), keyEquivalent: "").target = self
        menu.addItem(withTitle: "Log Out Every Device", action: #selector(logOutAll), keyEquivalent: "").target = self
        menu.addItem(.separator())
        menu.addItem(withTitle: "Quit and Stop…", action: #selector(quit), keyEquivalent: "").target = self
        item.menu = menu
        self.item = item
        showIcon()

        // Copy and paste only work in text fields when an Edit menu exists.
        let main = NSMenu(), holder = NSMenuItem(), edit = NSMenu(title: "Edit")
        edit.addItem(withTitle: "Cut", action: #selector(NSText.cut(_:)), keyEquivalent: "x")
        edit.addItem(withTitle: "Copy", action: #selector(NSText.copy(_:)), keyEquivalent: "c")
        edit.addItem(withTitle: "Paste", action: #selector(NSText.paste(_:)), keyEquivalent: "v")
        edit.addItem(withTitle: "Select All", action: #selector(NSText.selectAll(_:)), keyEquivalent: "a")
        edit.addItem(withTitle: "Close", action: #selector(NSWindow.performClose(_:)), keyEquivalent: "w")
        holder.submenu = edit
        main.addItem(holder)
        NSApp.mainMenu = main

        DistributedNotificationCenter.default().addObserver(self, selector: #selector(open), name: LoginItem.openWindow, object: nil)
        let settings = Settings.load()
        if snapshots == nil, settings.openWindow || !settings.setupDone {
            Settings.change { $0.openWindow = false }
            open()
        }

        if let snapshots { DispatchQueue.main.asyncAfter(deadline: .now() + 1) { self.saveSnapshots(to: snapshots) } }
    }

    /// Opening the app again from Finder shows the window.
    func applicationShouldHandleReopen(_ sender: NSApplication, hasVisibleWindows: Bool) -> Bool {
        open()
        return false
    }

    func menuNeedsUpdate(_ menu: NSMenu) {
        status.title = model.viewing ? "A device is viewing this Mac" : "No device is viewing"
    }

    private func showIcon() {
        let image = NSImage(systemSymbolName: model.viewing ? "eye.fill" : "macbook.and.iphone", accessibilityDescription: "Deskbuoy")
        image?.isTemplate = true
        item?.button?.image = image
        item?.button?.toolTip = model.viewing ? "Deskbuoy: a device is viewing" : "Deskbuoy"
    }

    private func loginReady() {
        guard !serverStarted else { return }
        serverStarted = true
        startServer()
        model.startLink()
    }

    @objc private func quit() {
        NSApp.activate(ignoringOtherApps: true)
        let alert = NSAlert()
        alert.messageText = "Stop Deskbuoy?"
        alert.informativeText = "You will not be able to reach this Mac from your phone until you open Deskbuoy again here."
        alert.addButton(withTitle: "Cancel")
        alert.addButton(withTitle: "Stop Deskbuoy")
        if alert.runModal() == .alertSecondButtonReturn { LoginItem.remove() }
    }

    @objc private func logOutAll() { model.logOutAll() }

    @objc private func open() {
        if window == nil {
            let window = NSWindow(contentViewController: NSHostingController(rootView: RootView(model: model)))
            window.title = "Deskbuoy"
            window.styleMask = [.titled, .closable, .miniaturizable]
            window.isReleasedWhenClosed = false
            window.isRestorable = false
            window.delegate = self
            window.center()
            self.window = window
        }
        model.refresh()
        timer?.invalidate()
        timer = Timer.scheduledTimer(withTimeInterval: 2, repeats: true) { [weak self] _ in self?.model.refresh() }
        NSApp.activate(ignoringOtherApps: true)
        window?.makeKeyAndOrderFront(nil)
        log("Window opened")
    }

    func windowWillClose(_ notification: Notification) {
        timer?.invalidate()
        timer = nil
        model.sheet = nil
        model.message = nil
    }

    /// For the checks: draws the screens to files without showing them.
    private func saveSnapshots(to folder: String) {
        model.refresh()
        DispatchQueue.main.asyncAfter(deadline: .now() + 1) { [self] in
            func picture(_ name: String, setup: Bool = true, _ prepare: (AppModel) -> Void) {
                let model = AppModel(port: 1, fake: true)
                (model.hasLogin, model.canSee, model.canControl, model.codesLeft) = (true, true, true, 20)
                model.setupDone = !setup
                model.signedIn = !setup
                prepare(model)
                save(RootView(model: model), "\(folder)/\(name).png")
            }
            let on = PublicLink.State.on("https://my-desk.example.ts.net", expires: nil)
            let page = URL(string: "https://example.com")!
            picture("1-password") { $0.hasLogin = false }
            save(CodesView(codes: AuthStore.newCodes()) {}, "\(folder)/2-codes.png")
            picture("3-link") { _ in }
            picture("4-signin") { $0.link = .signIn(page) }
            picture("5-approve") { $0.link = .approve(page) }
            picture("6-permissions") { $0.link = on; $0.canControl = false }
            picture("7-done") { $0.link = on }
            picture("main", setup: false) { $0.link = on }
            picture("problems", setup: false) {
                $0.link = .on("https://my-desk.example.ts.net", expires: Date().addingTimeInterval(9.5 * 86400))
                ($0.canControl, $0.codesLeft) = (false, 3)
            }
            log("Snapshots saved")
        }
    }

    private func save<V: View>(_ view: V, _ path: String) {
        let host = NSHostingView(rootView: view.background(Color(nsColor: .windowBackgroundColor)))
        let window = NSWindow(contentRect: CGRect(origin: .zero, size: host.fittingSize), styleMask: .titled, backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.contentView = host
        host.layoutSubtreeIfNeeded()
        guard let picture = host.bitmapImageRepForCachingDisplay(in: host.bounds) else { return }
        host.cacheDisplay(in: host.bounds, to: picture)
        try? picture.representation(using: .png, properties: [:])?.write(to: URL(fileURLWithPath: path))
    }
}
