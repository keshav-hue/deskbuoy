<img src="docs/icon.png" width="96" alt="">

# Deskbuoy

**Free, open-source remote desktop for Mac. Control your Mac from any web browser, on a phone, tablet or computer,
with no app to install there.**

Deskbuoy is one small Mac app with a simple web page. It works on new devices with live video, and on old phones that
other remote desktop apps no longer support.

[![Checks](https://github.com/keshav-hue/deskbuoy/actions/workflows/check.yml/badge.svg)](https://github.com/keshav-hue/deskbuoy/actions/workflows/check.yml)
[![Release](https://img.shields.io/github/v/release/keshav-hue/deskbuoy)](https://github.com/keshav-hue/deskbuoy/releases/latest)
[![License: MIT](https://img.shields.io/badge/license-MIT-blue)](LICENSE)

**[Download](https://github.com/keshav-hue/deskbuoy/releases/latest)** · [Install](#install) · [Using it](#using-it) · [Security](#security) · [Compare](#how-it-compares) · [Questions](#questions)

<img src="docs/window.png" width="400" alt="The Deskbuoy window on the Mac, with a QR code, the link, one-time codes and settings">

## What it does

| | |
|---|---|
| **See and control** | Tap, scroll, drag, right-click, type and use shortcuts. Lock and unlock the Mac |
| **Live video** | Up to 30 pictures a second, sent straight between the Mac and your device when the networks allow it |
| **Sound** | Hear what the Mac plays |
| **Clipboard and files** | Copy and paste text and exchange files, in both directions |
| **Several screens** | Switch between the Mac's screens |
| **Full screen** | Hide the address bar, or open it from an icon on your Home Screen |
| **Works anywhere** | Over Wi-Fi or mobile data, without changing your router |
| **Safe login** | A password plus one-time codes on paper. No authenticator app needed |
| **One app** | Tailscale is built in. It starts at login and recovers from crashes |

> **Early version.** It has been tried on few devices so far, the oldest with iOS 12. Please
> [report](../../issues/new/choose) what works and what does not.

## What you need

- A Mac with Apple Silicon and macOS 14 or later
- A [Tailscale](https://tailscale.com) account, free for personal use. You can create it during setup
- Any device with a web browser

## Install

### Download

1. Get `Deskbuoy.zip` from the [latest release](https://github.com/keshav-hue/deskbuoy/releases/latest), unzip it and move
   Deskbuoy to **Applications**.
2. Open it. **macOS will block it**, because it is not notarized: that needs a paid Apple Developer account.
3. If you trust it, go to System Settings > Privacy & Security, scroll down and choose **Open Anyway**.

Being careful here is right: this app can control your whole Mac. The download is built by GitHub from the code in
this repository, and each release lists its checksum. If you prefer, build it yourself:

### Or build it yourself

You need Apple's command line tools (`xcode-select --install`) and [Go](https://go.dev/dl).

```sh
git clone https://github.com/keshav-hue/deskbuoy.git
cd deskbuoy
scripts/install.sh
```

### Set it up

Deskbuoy guides you through it:

1. **Choose a password** and save your 20 one-time codes.
2. **Sign in to Tailscale** in your browser and allow public links (Funnel).
3. **Allow two macOS permissions:** Screen & System Audio Recording, and System & App Protection Override
   (called Accessibility before macOS 27).
4. **Scan the QR code** or open the link on your other device, and log in.

## Using it

<img src="docs/page.png" width="560" alt="The Deskbuoy page on a phone held sideways, showing a sample screen and the buttons">

With a mouse and keyboard, click and type as usual. With touch:

| Do this | What happens |
|---|---|
| Tap / double tap | Click / double click |
| Hold, then lift | Right click |
| Hold, then move | Drag |
| One finger | Scroll |
| Two fingers | Zoom and move the view |

| Button | What it does |
|---|---|
| **Keys** | Opens the keyboard, ⌘ ⇧ ⌥ ⌃, esc, tab, arrows, **Lock Mac**, **Clipboard** and **Files**. Swipe the row for more |
| **Clipboard** | **Get from Mac** fetches the Mac's text. **Paste on Mac** pastes yours |
| **Files** | **Send to Mac** saves to Downloads > Deskbuoy. **Get from Mac** opens a window on the Mac's screen, where you choose the file. Up to 500 MB each. Switch files on in the Deskbuoy window first |
| **Sound** | Plays the Mac's sound. Needs a direct connection |
| **Full screen** | Hides the address bar |
| **Screen 1** | Shows the next screen, if the Mac has several |
| **Sharper** | More detail, more data |

**No full screen on your iPhone?** Safari on many iPhones does not offer it to web pages. Open **Share**, choose **Add to Home
Screen** and start Deskbuoy from there. It then has no address bar.

The top line shows how you are connected and the network delay. **Direct** is live video. **Relay** means the networks
block a direct connection, so the screen arrives as pictures through Tailscale. Deskbuoy switches by itself.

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
- Clipboard text is sent only when you press a button on the page, never by itself. The Mac's clipboard cannot be read
  while the Mac is locked.
- File transfer is off until you switch it on in the Deskbuoy window, and does not work while the Mac is locked. Received
  files never replace others and are marked as downloads, so macOS warns before opening a program. A file leaves the
  Mac only after someone chooses it in a window on the Mac's screen. Its link works for 10 minutes, or until logout.
- For direct video, your Mac and your device ask an address server (Cloudflare STUN) for their internet address and tell
  it to each other. The server never gets the picture, which is encrypted between your two devices. You can switch
  direct video off in the Deskbuoy window.
- No independent security review has been done.

The menu bar icon always shows while Deskbuoy runs and becomes an eye while someone is viewing. There is no hidden
mode, and none will be added. Use it only on a Mac that is yours.

To report a security problem, see [SECURITY.md](SECURITY.md).

## How it compares

| | Deskbuoy | [Chrome Remote Desktop](https://support.google.com/chrome/answer/1649523) | [RustDesk](https://github.com/rustdesk/rustdesk) | [TailRemote](https://github.com/LewisOrton/tailremote) | [Apple Screen Sharing](https://support.apple.com/guide/mac-help/share-the-screen-of-another-mac-mh14066/mac) |
|---|---|---|---|---|---|
| On the viewing device | Any browser | Browser on a computer, app on a phone | App, web version in preview | Browser | Another Mac |
| Away from home | Yes, nothing to set up there | Yes | Yes | The device needs Tailscale or a VPN | See Apple's page |
| License | MIT, open source | See its page | AGPL-3.0, open source | AGPL-3.0, open source | Part of macOS |
| Copy and paste | Text | See its page | Yes | Yes | See Apple's page |
| Files | Yes, up to 500 MB each | See its page | Yes | Yes | See Apple's page |
| Can also control | Only Macs | Mac, Windows, Linux | Mac, Windows, Linux and more | Mac, Windows, Linux | Only Macs |

Taken from each project's own pages in December 2026. **Choose another one** if you want to
control Windows or Linux, or need something that has been tested for years. Corrections are welcome.

## How it works

```
login, pictures, control:  Browser ──HTTPS──► Tailscale Funnel ──► Deskbuoy
live video, control:       Browser ◄══ WebRTC, straight between the two ══► Deskbuoy
```

- Live video is H.264, encoded by the Mac's hardware at up to 30 pictures a second. Its quality follows the connection.
- The page is written in ES5 JavaScript, so iOS 12 can read it.
- Sound is Opus, encoded by macOS.
- Without a direct connection, only changed parts of the screen are sent, as JPEG images over a WebSocket: first
  quickly, then sharper. A still screen sends no pictures.
- At most three updates are on their way at once, so a slow connection does not build up a long delay.
  Over mobile data, tests on an old phone reached about 4 to 6 full pictures a second.

| Folder | Contents |
|---|---|
| `host/` | The Mac app and web page, in Swift, without outside dependencies |
| `link/` | The network helper, in Go: Tailscale and WebRTC |
| `scripts/` | Building, installing and checking |

## Questions

**Can I control my Mac from an Android phone or tablet?** Yes, through its browser. Any device with a web browser can try.

**Does it work with an old iPhone or iPad?** The page is made for browsers as old as Safari on iOS 12.

**Do I need to open ports on my router?** No.

**Does the other device need Tailscale or an account?** No. Only a browser, your password and a code.

**Is it free?** Deskbuoy is. It also needs a Tailscale account, whose [Personal plan](https://tailscale.com/pricing) is free
for non-commercial use.

**Is there a Windows or Linux version?** No. The computer you control must be a Mac.

**Why does it say Relay?** Some mobile and office networks block direct connections. Try Wi-Fi, or another network.

**macOS asks about devices on the local network. Why?** For direct video when both devices are on the same network.
If you decline, everything else still works.

**macOS asks whether Deskbuoy may paste. Why?** Newer versions of macOS ask before an app reads the clipboard. You can press
Allow from your device.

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
