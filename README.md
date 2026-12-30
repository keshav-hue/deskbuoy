<img src="docs/icon.png" width="96" alt="">

# Deskbuoy

**See and control your Mac from any device with a web browser. Nothing to install on the other device.**

Use a phone, a tablet, another computer or a borrowed device. Deskbuoy is one free Mac app with a simple web page,
made so that even old phones that other remote desktop apps no longer support can open it.

<img src="docs/window.png" width="440" alt="The Deskbuoy window with a QR code, the link, one-time codes and password settings">

- **Works away from home**, over mobile data, without changing your router
- **See, tap, scroll, drag and type**, and lock or unlock the Mac
- **Password plus one-time codes** you print or write down, so no authenticator app is needed
- **Tailscale is built in.** You sign in once in your browser
- **Starts at login and recovers from crashes**

> **Early version.** The page needs only a browser with JavaScript and WebSockets, and has controls for touch, mouse
> and keyboard. So far it has been tried on few devices, the oldest with iOS 12. Please [report](../../issues)
> what works and what does not.

## What you need

- A Mac with Apple Silicon and macOS 14 or later
- A free [Tailscale](https://tailscale.com) account, which you can create during setup
- Any device with a web browser

## Install

### Build it yourself (recommended)

You need Apple's command line tools (`xcode-select --install`) and [Go](https://go.dev/dl).

```sh
git clone https://github.com/keshav-hue/deskbuoy.git
cd deskbuoy
scripts/install.sh
```

### Or download it

1. Get `Deskbuoy.zip` from [Releases](../../releases), unzip it and move Deskbuoy to **Applications**.
2. Open it. **macOS will block it**, because it is not notarized: that needs a paid Apple Developer account.
3. If you trust it, go to System Settings > Privacy & Security, scroll down and choose **Open Anyway**.

Being careful here is right: this app can control your whole Mac. The download is built by GitHub from the code
in this repository, and each release lists its checksum.

### Set it up

Deskbuoy guides you through it:

1. **Choose a password** and save your 20 one-time codes.
2. **Sign in to Tailscale** in your browser and allow public links (Funnel).
3. **Allow two macOS permissions:** Screen & System Audio Recording, and System & App Protection Override
   (called Accessibility before macOS 27).
4. **Scan the QR code** or open the link on your other device, and log in.

## Using it

With a mouse and keyboard, click and type as usual. With touch:

| Do this | What happens |
|---|---|
| Tap / double tap | Click / double click |
| Hold, then lift | Right click |
| Hold, then move | Drag |
| One finger | Scroll |
| Two fingers | Zoom and move the view |
| **Keys** | Keyboard, ⌘ ⇧ ⌥ ⌃, esc, tab, arrows and **Lock Mac** |
| **Sharper** | More detail, more data |

Hold the phone upright to type. **Tap Lock Mac before you log out:** logging out of the page does not lock the Mac.

## Before you rely on it

- [ ] The Mac is plugged in with the lid open. Closing the lid puts it to sleep.
- [ ] It has internet that stays with it, not a phone hotspot you take along.
- [ ] Automatic macOS updates are off, because they restart the Mac.
- [ ] Key expiry is disabled for this device on Tailscale's [devices page](https://login.tailscale.com/admin/machines).
      Otherwise the link stops when the sign-in ends, usually after 180 days.
- [ ] Your password and codes are with you, not only on the phone.
- [ ] You have restarted the Mac once and logged in from the phone afterwards.

**What it cannot survive:** the Mac being off, asleep or offline, and an unplanned restart. With FileVault on, someone
must enter the password at the Mac before anything can run. For a planned restart from away, use
`sudo fdesetup authrestart` in Terminal, and try it at home first.

## Security

Deskbuoy puts a login page for your Mac on the public internet. Please understand this before using it.

- Visitors without a login see only the login page.
- A login needs the password and an unused one-time code. Only slow, salted hashes are stored.
- Repeated wrong logins from one address wait longer each time, up to 5 minutes.
- Logins end after 10 minutes without use, after 8 hours, or when Deskbuoy restarts.
- New codes and a new password need Touch ID or your Mac password.
- The connection is encrypted between the phone and your Mac. Tailscale passes it on without being able to read it.
- The public address contains the device name you choose, and appears in public certificate lists.
- No independent security review has been done.

The menu bar icon always shows while Deskbuoy runs and becomes an eye while someone is viewing. There is no hidden
mode, and none will be added. Use it only on a Mac that is yours.

To report a security problem, see [SECURITY.md](SECURITY.md).

## How it works

```
Phone browser ──HTTPS──► Tailscale Funnel ──► DeskbuoyLink ──► Deskbuoy
                                              (Go, built-in     (Swift: login, screen,
                                               Tailscale)        mouse and keyboard)
```

- The page is written in ES5 JavaScript, so iOS 12 can read it.
- Only changed parts of the screen are sent, as JPEG images over a WebSocket: first quickly, then sharper.
  A still screen sends no pictures.
- At most three updates are on their way at once, so a slow connection does not build up a long delay.
  Over mobile data, tests on an old phone reached about 4 to 6 full pictures a second.

| Folder | Contents |
|---|---|
| `host/` | The Mac app and web page, in Swift, without outside dependencies |
| `link/` | The Tailscale helper, in Go |
| `scripts/` | Building, installing and checking |

## Updating and removing

**Update:** run `git pull` and `scripts/install.sh`, or choose **Quit and Stop** in the menu and replace the app with the
new download. Permissions are kept, see below. The built-in Tailscale only gets security fixes when
Deskbuoy is updated, so check for new versions now and then.

**Permissions after an update:** macOS keeps them as long as Deskbuoy is signed with the same certificate. If you build
it yourself, `install.sh` makes a certificate on your Mac the first time and keeps it in
`~/Library/Application Support/Deskbuoy Signing`. Do not share that folder: a program signed with it could use
Deskbuoy's permissions. Downloads are signed with this project's own certificate. You are asked again if you delete
that folder, or switch between building and downloading. Neither is an Apple certificate, so the first-open warning stays.

**Remove:** run `scripts/uninstall.sh`, or choose **Quit and Stop** and delete the app. Your login and the Tailscale device key stay in
`~/Library/Application Support/Deskbuoy` until you delete that folder.

**Problems?** Look in `~/Library/Logs/Deskbuoy.log`. Remove your address before sharing it.

## License

[MIT](LICENSE). Included software is listed in [THIRD_PARTY_LICENSES](THIRD_PARTY_LICENSES). Deskbuoy is not
affiliated with Tailscale or Apple. The idea of capturing the screen and sending it to a thin web client was inspired
by [TailRemote](https://github.com/LewisOrton/tailremote); no code was taken from it.
