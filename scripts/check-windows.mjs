// Runs the real Windows app with a temporary login and looks at the real screen through it.
//   node scripts/check-windows.mjs dist/Deskbuoy-Windows [folder for the pictures]
// It moves the mouse, so do not use the PC meanwhile.
import { spawn, spawnSync } from 'node:child_process'
import fs from 'node:fs'
import os from 'node:os'
import path from 'node:path'

const folder = path.resolve(process.argv[2]), pictures = process.argv[3], bin = path.join(folder, 'Deskbuoy.exe')
const home = fs.mkdtempSync(path.join(os.tmpdir(), 'deskbuoy-')), port = 8790, base = `http://127.0.0.1:${port}`
const env = { ...process.env, DESKBUOY_HOME: home, PORT: port, DESKBUOY_SHOW_WINDOW: 1, DESKBUOY_FAKE_FILES: home + '\\inbox', DESKBUOY_FAKE_LINK: '{"kind":"on","url":"https://my-desk.example.ts.net"}' }
const sleep = ms => new Promise(r => setTimeout(r, ms)), password = 'correct horse battery'
let failed = 0
const ok = (name, good, note = '') => { if (!good) failed++; console.log(good ? 'PASS' : 'FAIL', name, note) }
const until = async (test, ms = 10000) => { for (let i = 0; i < ms / 100; i++) { if (await test()) return true; await sleep(100) } return false }
const programs = () => spawnSync('tasklist', { encoding: 'utf8' }).stdout.split('\n').filter(l => /^Deskbuoy/.test(l)).length
const mouse = () => spawnSync('powershell', ['-NoProfile', '-Command', 'Add-Type -AssemblyName System.Windows.Forms; $p=[System.Windows.Forms.Cursor]::Position; "$($p.X),$($p.Y)"'], { encoding: 'utf8' }).stdout.trim()

// First as a new user: type a password into the window. The keys go to whatever is in front.
{
  const fresh = fs.mkdtempSync(path.join(os.tmpdir(), 'deskbuoy-')), first = spawn(bin, [], { env: { ...env, DESKBUOY_HOME: fresh } })
  await sleep(12000)
  // Clicks into the first field, types and takes pictures before and after.
  const shots = pictures ? path.resolve(pictures) : ''
  if (shots) fs.mkdirSync(shots, { recursive: true })
  const script = `
Add-Type -AssemblyName System.Windows.Forms, System.Drawing
Add-Type -Namespace U -Name M -MemberDefinition '[DllImport("user32.dll")] public static extern void mouse_event(int f, int x, int y, int d, int e); [DllImport("user32.dll")] public static extern bool SetProcessDPIAware();'
[U.M]::SetProcessDPIAware() | Out-Null
$b = [System.Windows.Forms.Screen]::PrimaryScreen.Bounds
function shot($n) { if ('${shots}') { $i = New-Object System.Drawing.Bitmap $b.Width, $b.Height; [System.Drawing.Graphics]::FromImage($i).CopyFromScreen(0, 0, 0, 0, $i.Size); $i.Save('${shots}\\setup-' + $n + '.png') } }
$height = [Math]::Min(720, [Math]::Floor($b.Height * 0.85))
[System.Windows.Forms.Cursor]::Position = New-Object System.Drawing.Point ([int]($b.Width / 2)), ([int](($b.Height - $height) / 2 + 257))
[U.M]::mouse_event(2, 0, 0, 0, 0); [U.M]::mouse_event(4, 0, 0, 0, 0)
Start-Sleep -Milliseconds 500
[System.Windows.Forms.SendKeys]::SendWait('${password}{TAB}${password}'); Start-Sleep 1; shot 1
[System.Windows.Forms.SendKeys]::SendWait('{ENTER}'); Start-Sleep 5; shot 2`
  const typing = spawnSync('powershell', ['-NoProfile', '-EncodedCommand', Buffer.from(script, 'utf16le').toString('base64')], { encoding: 'utf8' })
  if (typing.stderr) console.log(typing.stderr.slice(0, 1500))
  ok('a login can be created in the window', await until(() => fs.existsSync(fresh + '/auth.json'), 15000))
  const key = 'HKCU\\Software\\Microsoft\\Windows\\CurrentVersion\\Run'
  ok('app will start at sign-in', await until(() => spawnSync('reg', ['query', key, '/v', 'Deskbuoy'], { encoding: 'utf8' }).stdout.includes('Deskbuoy.exe" -background'), 3000))
  if (process.env.CI) spawnSync('reg', ['delete', key, '/v', 'Deskbuoy', '/f'])
  first.kill(); await until(() => programs() === 0)
}
const setup = spawnSync(bin, ['setup'], { encoding: 'utf8', input: `${password}\n${password}\n`, env })
const codes = (setup.stdout || '').match(/\w{5}-\w{5}/g) || []
ok('login created', codes.length === 20, setup.stderr)
fs.writeFileSync(home + '/settings.json', '{"linkOn":true,"setupDone":true}')
const app = spawn(bin, [], { env })
let ended = false; app.on('exit', () => { ended = true })
ok('app starts', await until(() => fetch(base + '/').then(r => r.ok, () => false)))
const page = await (await fetch(base + '/')).text()
ok('login page speaks of a PC', /PC/.test(page) && !/\bMac\b/.test(page))
const login = await fetch(base + '/login', { method: 'POST', headers: { 'X-Deskbuoy': '1', 'X-Forwarded-For': '1.1.1.1' }, body: `password=${encodeURIComponent(password)}&code=${codes[0]}` })
const cookie = (login.headers.get('set-cookie') || '').split(';')[0]
ok('login works', login.status === 200 && cookie.startsWith('sa_local='), login.status)
await sleep(5000) // let the window appear

// Now a real browser: how long from moving the mouse until the change is visible, and are the colors right?
const chrome = ['C:/Program Files/Google/Chrome/Application/chrome.exe', 'C:/Program Files (x86)/Microsoft/Edge/Application/msedge.exe'].find(f => fs.existsSync(f))
const probe = `(async () => {
  const sleep = ms => new Promise(r => setTimeout(r, ms)), video = document.getElementById('video'), pictures = document.getElementById('screen')
  const shown = () => video.hidden ? pictures : video
  const small = document.createElement('canvas').getContext('2d', { willReadFrequently: true })
  small.canvas.width = small.canvas.height = 24
  const look = (fx, fy) => { const e = shown(), w = e.videoWidth || e.width, h = e.videoHeight || e.height; small.drawImage(e, fx * w - 4, fy * h - 4, 24, 24, 0, 0, 24, 24); return small.getImageData(0, 0, 24, 24).data }
  const point = (fx, fy) => { const r = shown().getBoundingClientRect(); document.getElementById('stage').dispatchEvent(new WheelEvent('wheel', { clientX: r.left + fx * r.width, clientY: r.top + fy * r.height, deltaY: 1, bubbles: true, cancelable: true })) }
  const color = () => { const d = look(0.02, 0.88), c = [0, 0, 0]; for (let i = 0; i < d.length; i++) if (i % 4 < 3) c[i % 4] += d[i] / 576; return c.map(Math.round) }
  const measure = async () => {
    const times = []
    for (let i = 0; i < 16; i++) {
      point(0.62, 0.3); await sleep(700)
      const before = look(0.62, 0.6), start = performance.now()
      point(0.62, 0.6)
      while (performance.now() - start < 2000) {
        await new Promise(r => requestAnimationFrame(r))
        const now = look(0.62, 0.6); let sum = 0; for (let k = 0; k < now.length; k++) sum += Math.abs(now[k] - before[k])
        if (sum / now.length > 3) { times.push(performance.now() - start); break }
      }
    }
    times.sort((a, b) => a - b)
    return { seen: times.length, middle: Math.round(times[times.length >> 1]), slowest: Math.round(times[times.length - 1]) }
  }
  const out = { mode: video.hidden ? 'pictures' : 'direct', color: color(), size: (shown().videoWidth || shown().width) + ' x ' + (shown().videoHeight || shown().height), delay: await measure() }
  if (!video.hidden) {
    const count = () => video.getVideoPlaybackQuality().totalVideoFrames, first = count(), start = performance.now()
    while (performance.now() - start < 3000) { point(0.3 + Math.random() / 3, 0.5); await sleep(15) }
    out.rate = Math.round((count() - first) / 3)
  }
  if (!video.hidden) {
    const button = document.getElementById('sound'), audio = document.getElementById('audio')
    out.sound = { button: !button.hidden }
    if (!button.hidden) { button.click(); await sleep(2500); out.sound.playing = !audio.paused && audio.currentTime > 0; out.sound.seconds = Math.round(audio.currentTime * 10) / 10 }
  }
  out.status = document.getElementById('status').textContent
  return JSON.stringify(out)
})()`
async function browse(code, direct) {
  fs.writeFileSync(home + '/settings.json', JSON.stringify({ linkOn: true, setupDone: true, direct }))
  const debug = 9300 + (direct ? 1 : 0), dir = fs.mkdtempSync(path.join(os.tmpdir(), 'chrome-'))
  const c = spawn(chrome, ['--headless=new', '--autoplay-policy=no-user-gesture-required', '--no-first-run', '--disable-background-networking', `--user-data-dir=${dir}`, `--remote-debugging-port=${debug}`, '--window-size=1200,900', base], { stdio: 'ignore' })
  try {
    let target
    await until(async () => { try { target = (await (await fetch(`http://127.0.0.1:${debug}/json`)).json()).find(t => t.type === 'page' && t.url.startsWith('http')); return target } catch { return false } }, 20000)
    const cdp = new WebSocket(target.webSocketDebuggerUrl); await new Promise(r => { cdp.onopen = r })
    let id = 0; const wait = {}
    cdp.onmessage = m => { const d = JSON.parse(m.data); wait[d.id]?.(d.result?.result?.value ?? JSON.stringify(d.result || d.error)) }
    const run = expression => new Promise(r => { wait[++id] = r; cdp.send(JSON.stringify({ id, method: 'Runtime.evaluate', params: { expression, awaitPromise: true } })) })
    await until(async () => await run(`document.readyState === 'complete' && !!document.getElementById('submit')`) === true, 20000)
    await run(`document.getElementById('password').value='${password}';document.getElementById('code').value='${code}';document.getElementById('submit').click()`)
    await until(async () => await run(`!!document.getElementById('screen')`) === true)
    if (direct) await until(async () => await run(`!document.getElementById('video').hidden`) === true, 12000)
    await sleep(2500)
    return JSON.parse(await run(probe))
  } catch (e) { return { problem: String(e) } } finally { c.kill(); await sleep(1000) }
}
const viaPictures = await browse(codes[1], false), viaVideo = await browse(codes[2], true)
console.log('pictures:', JSON.stringify(viaPictures)); console.log('direct:  ', JSON.stringify(viaVideo))
ok('browser shows pictures', viaPictures.mode === 'pictures' && viaPictures.delay.seen > 12)
ok('browser gets direct video', viaVideo.mode === 'direct' && viaVideo.delay.seen > 12)
ok('colors are the same in both', !!viaVideo.color && viaVideo.color.every((c, i) => Math.abs(c - viaPictures.color[i]) < 12))

const messages = [], updates = []
const ws = new WebSocket(base.replace('http', 'ws') + '/ws', { headers: { Cookie: cookie, Origin: base } })
ws.binaryType = 'arraybuffer'
let gone = false; ws.onclose = () => { gone = true }
ws.onmessage = e => { if (typeof e.data === 'string') messages.push(e.data); else { updates.push(Buffer.from(e.data)); ws.send('ready') } }
await new Promise((r, j) => { ws.onopen = r; ws.onerror = j })
const started = Date.now()
ws.send('view:sharp')
ok('picture of the real screen arrives', await until(() => updates.length > 0), `${Date.now() - started} ms`)
const first = updates[0] || Buffer.alloc(20)
ok('picture has the right form', first.readUInt16BE(0) > 600 && first[17] === 0xff && first[18] === 0xd8, `${first.readUInt16BE(0)} x ${first.readUInt16BE(2)}, ${first.length} bytes`)
await sleep(3000)
if (pictures) {
  fs.mkdirSync(pictures, { recursive: true })
  updates.forEach((u, i) => { let at = 5; for (let p = 0; p < u[4]; p++) { const n = u.readUInt32BE(at + 8); if (i < 12) fs.writeFileSync(`${pictures}/${String(i).padStart(2, '0')}-${p}-at-${u.readUInt16BE(at)}-${u.readUInt16BE(at + 2)}.jpg`, u.subarray(at + 12, at + 12 + n)); at += 12 + n } })
}
const before = updates.length
ws.send('click:0:10000:right:1:-'); await sleep(600)
const corner = mouse(); ok('mouse follows', /^0,\d{3,}$/.test(corner), corner)
ws.send('key:esc:-'); await sleep(600)
ok('changes on the screen arrive', updates.length > before, updates.length - before)
ws.send('text:w:r'); await sleep(2500) // Windows+R opens the Run box
ws.send('text:-:cmd /c echo Grüße 😀 1:@ "%TIME%" > "' + home + '\\typed.txt"'); await sleep(1500); ws.send('key:return:-')
ok('shortcuts, typing and Return work', await until(() => fs.existsSync(home + '/typed.txt') && fs.statSync(home + '/typed.txt').size > 10))
const shell = command => spawnSync('powershell', ['-NoProfile', '-Command', '[Console]::OutputEncoding=[Text.Encoding]::UTF8; ' + command], { encoding: 'utf8' }).stdout.trim()
ok('page is told about the screens', messages.some(m => /^screens:\d+:0$/.test(m)), messages.find(m => m.startsWith('screens')))
ws.send('clipset:Grüße 😀\nzweite Zeile')
ok('text reaches the Windows clipboard', await until(() => messages.includes('clipset')) && /^Grüße 😀\r\nzweite Zeile$/.test(shell('Get-Clipboard -Raw')), JSON.stringify(shell('Get-Clipboard -Raw')))
shell("Set-Clipboard -Value ('from the PC ' + [char]0xE4)")
ws.send('clipget'); ok('text comes back from the Windows clipboard', await until(() => messages.includes('clip:from the PC ä')), messages.filter(m => m.startsWith('clip')).join())
const inbox = home + '\\inbox', send = (name, body) => fetch(base + '/upload?name=' + encodeURIComponent(name), { method: 'POST', headers: { 'X-Deskbuoy': '1', Cookie: cookie }, body })
const content = Buffer.from(Array.from({ length: 3000000 }, (_, i) => i * 7 % 251))
ok('files are refused while switched off', (await send('a.bin', content).catch(() => ({ status: 403 }))).status === 403)
fs.writeFileSync(home + '/settings.json', '{"linkOn":true,"setupDone":true,"files":true}')
const sent = await send('Bild ä.bin', content)
ok('file arrives and is marked as a download', sent.status === 200 && fs.readFileSync(inbox + '/Bild ä.bin').equals(content) && fs.readFileSync(inbox + '/Bild ä.bin:Zone.Identifier', 'utf8').includes('ZoneId=3'), sent.status)
ok('nothing is replaced', await (await send('Bild ä.bin', Buffer.from('x'))).text() === 'Bild ä 2.bin')
const shot = name => { if (pictures) shell(`Add-Type -AssemblyName System.Windows.Forms, System.Drawing; $b = [System.Windows.Forms.Screen]::PrimaryScreen.Bounds; $i = New-Object System.Drawing.Bitmap $b.Width, $b.Height; [System.Drawing.Graphics]::FromImage($i).CopyFromScreen(0, 0, 0, 0, $i.Size); $i.Save('${path.resolve(pictures)}\\${name}.png')`) }
// Waits until the window for choosing a file is really in front, and says how long that took.
const front = () => shell(`Add-Type -Namespace U -Name F -MemberDefinition '[DllImport("user32.dll", CharSet = CharSet.Unicode)] public static extern int GetWindowText(IntPtr w, System.Text.StringBuilder t, int n); [DllImport("user32.dll")] public static extern IntPtr GetForegroundWindow();'; $s = [Diagnostics.Stopwatch]::StartNew(); $t = New-Object System.Text.StringBuilder 200; while ($s.Elapsed.TotalSeconds -lt 20) { [U.F]::GetWindowText([U.F]::GetForegroundWindow(), $t, 200) | Out-Null; if ($t.ToString() -like 'Choose a file*') { "$([int]$s.ElapsedMilliseconds) ms"; exit }; Start-Sleep -Milliseconds 50 }; "never, but: $t"`)
for (let round = 1; round <= 3; round++) {
  const seen = messages.length, asked = Date.now()
  ws.send('filepick')
  const opened = front(), total = Date.now() - asked
  await sleep(500)
  ws.send('text:-:' + inbox + '\\Bild ä.bin'); await sleep(1000); shot('picker-' + round); ws.send('key:return:-')
  const answer = () => messages.slice(seen).find(m => m.startsWith('file:'))
  await until(() => !!answer())
  const offer = (answer() || '').split(':')
  const got = offer[1] === 'ready' ? Buffer.from(await (await fetch(base + '/download/' + offer[2])).arrayBuffer()) : Buffer.alloc(0)
  ok('file chosen in the window is sent, round ' + round, got.equals(content), `in front: ${opened.endsWith(' ms') ? 'after at most ' + total + ' ms' : opened}`)
}
if (process.env.CI) {
  // Locks the machine, so never on a PC someone uses.
  ws.send('lock')
  const locked = await until(() => messages.includes('locked') || messages.includes('lockfailed'), 8000)
  ok('lock is answered', locked, messages.filter(m => m.startsWith('lock')).join())
  if (messages.includes('locked')) ok('page is told about the lock screen', await until(() => messages.includes('problem:locked')))
}
await fetch(base + '/logout', { method: 'POST', headers: { 'X-Deskbuoy': '1', Cookie: cookie } })
ok('logout ends the view', await until(() => gone))

ok('app still runs', !ended && programs() === 2, programs())
app.kill()
ok('helper ends with the app', await until(() => programs() === 0), programs())
console.log(fs.readFileSync(home + '/log.txt', 'utf8'))
console.log(failed ? `${failed} FAILED` : 'All checks passed')
process.exit(failed ? 1 : 0)
