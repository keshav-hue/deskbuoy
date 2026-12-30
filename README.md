<img src="docs/icon.png" width="96" alt="">

# Deskbuoy

**Free, open-source remote desktop for Mac and Windows. Control your computer from any web browser, on a phone, tablet
or another computer, with no app to install there.**

Deskbuoy is one small app with a simple web page. It works on new devices with live video, and on old phones that
other remote desktop apps no longer support.

[![Checks](https://github.com/keshav-hue/deskbuoy/actions/workflows/check.yml/badge.svg)](https://github.com/keshav-hue/deskbuoy/actions/workflows/check.yml)
[![Windows](https://github.com/keshav-hue/deskbuoy/actions/workflows/windows.yml/badge.svg)](https://github.com/keshav-hue/deskbuoy/actions/workflows/windows.yml)
[![Release](https://img.shields.io/github/v/release/keshav-hue/deskbuoy)](https://github.com/keshav-hue/deskbuoy/releases/latest)
[![License: MIT](https://img.shields.io/badge/license-MIT-blue)](LICENSE)

**[Download](https://github.com/keshav-hue/deskbuoy/releases/latest)** · [Install](#install) · [Using it](#using-it) · [Security](#security) · [Compare](#how-it-compares) · [Questions](#questions)

<img src="docs/window.png" width="400" alt="The Deskbuoy window on the Mac, with a QR code, the link, one-time codes and settings">

## What it does

| | | Mac | Windows |
|---|---|---|---|
| **See and control** | Tap, scroll, drag, right-click, type and use shortcuts | Yes | Yes |
| **Live video** | Sent straight between the two devices when the networks allow it | Yes | Yes |
| **Full screen** | Hide the address bar, or open it from an icon on your Home Screen | Yes | Yes |
| **Works anywhere** | Over Wi-Fi or mobile data, without changing your router | Yes | Yes |
| **Safe login** | A password plus one-time codes on paper. No authenticator app needed | Yes | Yes |
| **One app** | Tailscale is built in, and it starts when you sign in | Yes | Yes |
| **Unlock from away** | Use the lock screen from your device | Yes | **No**, see [below](#windows-do-not-lock-it) |
| **Sound** | Hear what the computer plays | Yes | Yes |
| **Clipboard and files** | Copy and paste text and exchange files, in both directions | Yes | Yes |
| **Several screens** | Switch between screens. Not yet tried with a real second screen, so please report how it goes | Yes | Yes |

> **Early version.** It has been tried on few devices so far, the oldest with iOS 12. The Windows version is new. Please
> [report](../../issues/new/choose) what works and what does not.

## What you need

- A Mac with Apple Silicon and macOS 14 or later, or a 64-bit PC with Windows 10 or 11
- A [Tailscale](https://tailscale.com) account, free for personal use. You can create it during setup
- Any device with a web browser

## Install

### Download for Mac

1. Get `Deskbuoy.zip` from the [latest release](https://github.com/keshav-hue/deskbuoy/releases/latest), unzip it and move
   Deskbuoy to **Applications**.
2. Open it. **macOS will block it**, because it is not notarized: that needs a paid Apple Developer account.
3. If you trust it, go to System Settings > Privacy & Security, scroll down and choose **Open Anyway**.

### Download for Windows

1. Get `Deskbuoy-Windows.zip` from the [latest release](https://github.com/keshav-hue/deskbuoy/releases/latest). Right-click
   it, choose **Extract All** and pick a folder where it can stay. Keep both programs in it together.
2. Open **Deskbuoy**. **Windows may say "Windows protected your PC"**, because the app is not signed with a paid
   certificate. If you trust it, choose **More info**, then **Run anyway**. Some PCs with Smart App Control do not
   offer that. Please do not switch your protection off for Deskbuoy.
3. If the firewall asks about DeskbuoyLink, you can choose **Cancel**. The link works without it.

Being careful here is right: this app can control your whole computer. The downloads are built by GitHub from the code
in this repository, and each release lists their checksums. If you prefer, build it yourself:

### Or build it yourself

For Mac, you need Apple's command line tools (`xcode-select --install`) and [Go](https://go.dev/dl).

```sh
git clone https://github.com/keshav-hue/deskbuoy.git
cd deskbuoy
scripts/install.sh
```

For Windows, you need only Go. Run `scripts/windows.sh` on a Mac, on Linux or in Git Bash. The app is then in
`dist/Deskbuoy-Windows`.

### Set it up

Deskbuoy guides you through it:

1. **Choose a password** and save your 20 one-time codes.
2. **Sign in to Tailscale** in your browser and allow public links (Funnel).
3. **Mac only: allow two permissions:** Screen & System Audio Recording, and System & App Protection Override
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
| **Keys** | Opens the keyboard, ⌘ ⇧ ⌥ ⌃ (on Windows Ctrl, ⇧, Alt and the Windows key), esc, tab and arrows. Swipe the row for more |
| **Clipboard** | **Get from Mac** (or PC) fetches the computer's text. **Paste on Mac** (or PC) pastes yours |
| **Files** | **Send to Mac** (or PC) saves to Downloads > Deskbuoy. **Get from Mac** (or PC) opens a window on the computer's screen, where you choose the file. Up to 500 MB each. The button appears once files are switched on in the Deskbuoy window |
| **Sound** | Plays the computer's sound. Needs a direct connection |
| **Full screen** | Hides the address bar |
| **Screen 1** | Shows the next screen, if the computer has several |
| **Sharper** | More detail, more data |
| **Lock** | Locks the computer. On Windows, read [this](#windows-do-not-lock-it) first |

**No full screen on your iPhone?** Safari on many iPhones does not offer it to web pages. Open **Share**, choose **Add to Home
Screen** and start Deskbuoy from there. It then has no address bar.

The top line shows how you are connected and the network delay. **Direct** is live video. **Relay** means the networks
block a direct connection, so the screen arrives as pictures through Tailscale. Deskbuoy switches by itself.

Hold the phone upright to type. **On a Mac, tap Lock before you log out:** logging out of the page does not lock the Mac.

### Windows: do not lock it

Windows shows its lock screen and its questions for an administrator only to someone at the PC. So with Deskbuoy you
**cannot unlock a locked PC**, and after a restart someone has to sign in there first. The page tells you when that is
the reason you see nothing.

- Do not lock the PC before you leave, and switch off a screen saver that asks for a sign-in.
- Anyone who can walk up to it can then use it. Leave it in a safe place.
- Windows also ignores Deskbuoy's mouse and keyboard in programs that run as administrator.

## Before you rely on it

- [ ] The computer is plugged in with the lid open. Closing the lid usually puts it to sleep.
- [ ] It has internet that stays with it, not a phone hotspot you take along.
- [ ] Automatic system updates are off or paused, because they restart the computer.
- [ ] Key expiry is disabled for this device on Tailscale's [devices page](https://login.tailscale.com/admin/machines).
      Otherwise the link stops when the sign-in ends, usually after 180 days.
- [ ] Your password and codes are with you, not only on the phone.
- [ ] You have restarted the computer once, signed in to it and logged in from the phone afterwards.

**What it cannot survive:** the computer being off, asleep or offline, and an unplanned restart. On a Mac with FileVault,
someone must enter the password at the Mac before anything can run. For a planned restart from away, use
`sudo fdesetup authrestart` in Terminal, and try it at home first.

## Security

Deskbuoy puts a login page for your computer on the public internet. Please understand this before using it.

- Visitors without a login see only the login page.
- A login needs the password and an unused one-time code. Only slow, salted hashes are stored.
- Repeated wrong logins from one address wait longer each time, up to 5 minutes.
- Logins end after 10 minutes without use, after 8 hours, or when Deskbuoy restarts.
- On a Mac, new codes and a new password need Touch ID or your Mac password. On Windows they need only someone at the
  PC: they are refused while a device is viewing, and viewers see the Deskbuoy window as a black box.
- The connection is encrypted between the phone and your computer. Tailscale passes it on without being able to read it.
- The public address contains the device name you choose, and appears in public certificate lists.
- Clipboard text is sent only when you press a button on the page, never by itself. The clipboard cannot be read
  while the computer is locked.
- File transfer is off until you switch it on in the Deskbuoy window, and does not work while the computer is locked.
  Received files never replace others and are marked as downloads, so the system warns before opening a program. A file
  leaves the computer only after someone chooses it in a window on its screen. Its link works for 10 minutes, or until logout.
- For direct video, your computer and your device ask an address server (Cloudflare STUN) for their internet address and tell
  it to each other. The server never gets the picture, which is encrypted between your two devices. You can switch
  direct video off in the Deskbuoy window.
- No independent security review has been done.

On a Mac, the menu bar icon always shows while Deskbuoy runs and becomes an eye while someone is viewing. On Windows, the
icon is next to the clock, where Windows may tuck it behind the arrow, and says so when you point at it. There is no
hidden mode, and none will be added. Use it only on a computer that is yours.

To report a security problem, see [SECURITY.md](SECURITY.md).

## How it compares

| | Deskbuoy | [Chrome Remote Desktop](https://support.google.com/chrome/answer/1649523) | [RustDesk](https://github.com/rustdesk/rustdesk) | [TailRemote](https://github.com/LewisOrton/tailremote) | [Apple Screen Sharing](https://support.apple.com/guide/mac-help/share-the-screen-of-another-mac-mh14066/mac) |
|---|---|---|---|---|---|
| On the viewing device | Any browser | Browser on a computer, app on a phone | App, web version in preview | Browser | Another Mac |
| Away from home | Yes, nothing to set up there | Yes | Yes | The device needs Tailscale or a VPN | See Apple's page |
| License | MIT, open source | See its page | AGPL-3.0, open source | AGPL-3.0, open source | Part of macOS |
| Copy and paste | Text | See its page | Yes | Yes | See Apple's page |
| Files | Yes, up to 500 MB each | See its page | Yes | Yes | See Apple's page |
| Can control | Mac, Windows | Mac, Windows, Linux | Mac, Windows, Linux and more | Mac, Windows, Linux | Only Macs |

Taken from each project's own pages in December 2026. **Choose another one** if you want to
control Linux, unlock a Windows PC, or need something that has been tested for years. Corrections are welcome.

## How it works

```
login, pictures, control:  Browser ──HTTPS──► Tailscale Funnel ──► Deskbuoy
live video, control:       Browser ◄══ WebRTC, straight between the two ══► Deskbuoy
```

- Live video is H.264, encoded by the Mac's hardware or by the encoder in Windows, at about 30 pictures a second. Its quality follows the connection.
- The page is written in ES5 JavaScript, so iOS 12 can read it.
- Sound is Opus, encoded by macOS or, on Windows, by [Pion](https://github.com/pion/opus).
- Without a direct connection, only changed parts of the screen are sent, as JPEG images over a WebSocket: first
  quickly, then sharper. A still screen sends no pictures.
- At most three updates are on their way at once, so a slow connection does not build up a long delay.
  Over mobile data, tests on an old phone reached about 4 to 6 full pictures a second.

| Folder | Contents |
|---|---|
| `windows/` | The Windows app, in Go. It uses the same web page |
| `host/` | The Mac app and web page, in Swift, without outside dependencies |
| `link/` | The network helper, in Go: Tailscale and WebRTC |
| `scripts/` | Building, installing and checking |

## Questions

**Can I control my Mac or PC from an Android phone or tablet?** Yes, through its browser. Any device with a web browser can try.

**Does it work with an old iPhone or iPad?** The page is made for browsers as old as Safari on iOS 12.

**Do I need to open ports on my router?** No.

**Does the other device need Tailscale or an account?** No. Only a browser, your password and a code.

**Is it free?** Deskbuoy is. It also needs a Tailscale account, whose [Personal plan](https://tailscale.com/pricing) is free
for non-commercial use.

**Is there a Linux version?** No. The computer you control must be a Mac or a Windows PC.

**Can I unlock my Windows PC from my phone?** No, see [Windows: do not lock it](#windows-do-not-lock-it). A Mac can be
unlocked.

**Why does it say Relay?** Some mobile and office networks block direct connections. Try Wi-Fi, or another network.

**macOS asks about devices on the local network. Why?** For direct video when both devices are on the same network.
If you decline, everything else still works.

**macOS asks whether Deskbuoy may paste. Why?** Newer versions of macOS ask before an app reads the clipboard. You can press
Allow from your device.

## Updating and removing

**Windows:** to update, right-click the icon next to the clock, choose **Quit** and replace both programs with the new ones.
Your login is kept. To remove it, switch off **Start Deskbuoy when I sign in**, sign out of Tailscale, quit and delete
the folder. Settings and the log (`log.txt`) are in `%LOCALAPPDATA%\Deskbuoy`. If you forget your password, quit, delete
`auth.json` there and start again.

**Update on a Mac:** run `git pull` and `scripts/install.sh`, or choose **Quit and Stop** in the menu and replace the app with the
new download. Permissions are kept, see below. The built-in Tailscale only gets security fixes when
Deskbuoy is updated, so check for new versions now and then.

**Permissions after an update:** macOS keeps them as long as Deskbuoy is signed with the same certificate. If you build
it yourself, `install.sh` makes a certificate on your Mac the first time and keeps it in
`~/Library/Application Support/Deskbuoy Signing`. Do not share that folder: a program signed with it could use
Deskbuoy's permissions. Downloads are signed with this project's own certificate. You are asked again if you delete
that folder, or switch between building and downloading. Neither is an Apple certificate, so the first-open warning stays.

**Remove from a Mac:** run `scripts/uninstall.sh`, or choose **Quit and Stop** and delete the app. Your login and the Tailscale device key stay in
`~/Library/Application Support/Deskbuoy` until you delete that folder.

**Problems on a Mac?** Look in `~/Library/Logs/Deskbuoy.log`. Remove your address before sharing it.

## License

[MIT](LICENSE). Included software is listed in [THIRD_PARTY_LICENSES](THIRD_PARTY_LICENSES). Deskbuoy is not
affiliated with Tailscale, Apple or Microsoft. The idea of capturing the screen and sending it to a thin web client was inspired
by [TailRemote](https://github.com/LewisOrton/tailremote); no code was taken from it.
