// Runs the real Windows app with a temporary login and looks at the real screen through it.
//   node scripts/check-windows.mjs dist/Deskbuoy-Windows [folder for the pictures]
// It moves the mouse, so do not use the PC meanwhile.
import { spawn, spawnSync } from 'node:child_process'
import fs from 'node:fs'
import os from 'node:os'
import path from 'node:path'

const folder = path.resolve(process.argv[2]), pictures = process.argv[3], bin = path.join(folder, 'Deskbuoy.exe')
const home = fs.mkdtempSync(path.join(os.tmpdir(), 'deskbuoy-')), port = 8790, base = `http://127.0.0.1:${port}`
const env = { ...process.env, DESKBUOY_HOME: home, PORT: port, DESKBUOY_SHOW_WINDOW: 1, DESKBUOY_FAKE_LINK: '{"kind":"on","url":"https://my-desk.example.ts.net"}' }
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
