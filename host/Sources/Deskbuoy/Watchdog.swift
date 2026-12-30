import Foundation

/// Quits the program if part of it freezes. macOS then starts it again.
enum Watchdog {
    static func watch(_ queues: [DispatchQueue]) {
        let thread = Thread {
            while true {
                Thread.sleep(forTimeInterval: 10)
                for queue in queues {
                    let answered = DispatchSemaphore(value: 0)
                    queue.async { answered.signal() }
                    if answered.wait(timeout: .now() + 20) == .timedOut {
                        log("\(queue.label) froze. Restarting")
                        _exit(1)
                    }
                }
            }
        }
        thread.name = "deskbuoy.watchdog"
        thread.start()
    }
}
