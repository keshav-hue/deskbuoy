// Checks the server and login. Build first, then:  node scripts/check.mjs
// Uses a temporary login folder and its own ports, so the real login is never touched.
// For the Windows version:  node scripts/check.mjs path/to/its/program
import { spawn, spawnSync } from 'node:child_process'
import fs from 'node:fs'
import net from 'node:net'
import os from 'node:os'
import path from 'node:path'

const other = process.argv[2]  // the Windows version, which can also be checked on a Mac
const bin = other ? path.resolve(other) : path.resolve(import.meta.dirname, '../host/.build/release/Deskbuoy')
const onWindows = process.platform === 'win32'
const password = 'correct horse & battery+100% é'
const sleep = ms => new Promise(r => setTimeout(r, ms))
let failed = 0
const ok = (name, good, note = '') => { if (!good) failed++; console.log(good ? 'PASS' : 'FAIL', name, good ? '' : note) }
const servers = []

function setup(home, pw = password, again = pw, command = 'setup') {
  if (other) {
    const r = spawnSync(bin, [command], { encoding: 'utf8', input: `${pw}\n${again}\n`, env: { ...process.env, DESKBUOY_HOME: home } })
    return { status: r.status, out: r.stdout, codes: r.stdout.match(/\b[2-9A-Z]{5}-[2-9A-Z]{5}\b/g) || [] }
  }
  const script = `set timeout 5
spawn $env(BIN) ${command}
expect "Type yes" {send "yes\\r"; exp_continue} "Password: " {} timeout {exit 9}
send -- "$env(PW)\\r"
expect "again: " {send -- "$env(PW2)\\r"; exp_continue} eof {} timeout {exit 9}
exit [lindex [wait] 3]`
  const r = spawnSync('/usr/bin/expect', ['-c', script], { encoding: 'utf8', env: { ...process.env, BIN: bin, PW: pw, PW2: again, DESKBUOY_HOME: home } })
  return { status: r.status, out: r.stdout, codes: [...r.stdout.matchAll(/\b([2-9A-Z]{5}-[2-9A-Z]{5})\b/g)].map(m => m[1]) }
}
const newHome = () => fs.mkdtempSync(path.join(os.tmpdir(), 'deskbuoy-'))
async function start(port, home, env = {}) {
  const p = spawn(bin, { env: { ...process.env, PORT: port, DESKBUOY_HOME: home, DESKBUOY_FAKE: 1, ...env } })
  p.log = ''
  p.stdout.on('data', d => p.log += d); p.stderr.on('data', d => p.log += d)
  servers.push(p)
  for (let i = 0; i < 100 && !p.log.includes('Ready'); i++) await sleep(100)
  if (!p.log.includes('Ready')) throw new Error('server did not start: ' + p.log)
  return p
}
function raw(port, text, wait = 6000) {
  return new Promise(resolve => {
    const s = net.connect(port, '127.0.0.1'), t = Date.now()
    let data = Buffer.alloc(0), over = false
    const end = closed => { if (over) return; over = true; clearTimeout(timer); s.destroy(); const str = data.toString('latin1'); resolve({ data, text: str, status: +str.slice(9, 12), closed, ms: Date.now() - t }) }
    const timer = setTimeout(() => end(false), wait)
    s.on('connect', () => s.write(text)); s.on('data', d => { data = Buffer.concat([data, d]) })
    s.on('error', () => {}); s.on('close', () => end(true))
  })
}
const host = 'mac.example.ts.net'
const req = (port, method, url, headers = {}, body = '') => raw(port,
  `${method} ${url} HTTP/1.1\r\n` + Object.entries({ Host: host, ...(body ? { 'Content-Length': Buffer.byteLength(body) } : {}), ...headers }).map(([k, v]) => `${k}: ${v}\r\n`).join('') + '\r\n' + body)
const login = (port, pw, code, extra = {}) => req(port, 'POST', '/login', { 'X-Deskbuoy': 1, Origin: 'https://' + host, ...extra }, `password=${encodeURIComponent(pw)}&code=${encodeURIComponent(code)}`)
const cookieOf = r => (r.text.match(/Set-Cookie: ([^;]+)/) || [])[1]
const wsHead = { Upgrade: 'websocket', Connection: 'Upgrade', 'Sec-WebSocket-Version': 13, 'Sec-WebSocket-Key': 'dGhlIHNhbXBsZSBub25jZQ==' }
const msg = t => {
  const b = Buffer.from(t), head = b.length < 126 ? [0x81, 0x80 | b.length] : [0x81, 0xfe, b.length >> 8, b.length & 255]
  return Buffer.concat([Buffer.from([...head, 0, 0, 0, 0]), b])
}
function ws(port, cookie, origin = 'https://' + host) {
  const s = net.connect(port, '127.0.0.1'); s.buf = Buffer.alloc(0); s.gone = false
  s.on('data', d => { s.buf = Buffer.concat([s.buf, d]) }); s.on('error', () => {}); s.on('close', () => { s.gone = true })
  s.write('GET /ws HTTP/1.1\r\n' + Object.entries({ Host: host, Origin: origin, Cookie: cookie, ...wsHead }).map(([k, v]) => `${k}: ${v}\r\n`).join('') + '\r\n')
  s.kicked = () => s.gone && s.buf.subarray(-4).equals(Buffer.from([0x88, 2, 0x0f, 0xa1]))
  return s
}

async function basics() {
  const home = newHome()
  ok('short password refused', setup(home, 'short').status === 1 && !fs.existsSync(home + '/auth.json'))
  ok('mismatched password refused', setup(home, password, password + 'x').status === 1 && !fs.existsSync(home + '/auth.json'))
  const none = spawnSync(bin, { env: { ...process.env, PORT: 8795, DESKBUOY_HOME: home, ...(other ? { DESKBUOY_FAKE: 1 } : {}) }, timeout: 5000 })
  ok('will not start without a login', none.status === 1)
  const { codes } = setup(home)
  const saved = fs.readFileSync(home + '/auth.json', 'utf8')
  ok('20 different codes', new Set(codes).size === 20, codes.length)
  ok('login file is private', onWindows || (fs.statSync(home + '/auth.json').mode & 0o777) === 0o600)
  ok('no password or code saved', !saved.includes('horse') && !codes.some(c => saved.includes(c) || saved.includes(c.replace('-', ''))))

  const port = 8791; let server = await start(port, home)
  const from = ip => ({ 'X-Forwarded-For': ip })
  const [front, session, noWs, odd, trav, big, chunk, badPct, noHeader, evil, badHost, empty] = await Promise.all([
    req(port, 'GET', '/'), req(port, 'GET', '/session'), req(port, 'GET', '/ws', { ...wsHead, Origin: 'https://' + host }),
    req(port, 'GET', '?'), req(port, 'GET', '/../../etc/passwd'),
    req(port, 'POST', '/login', { 'X-Deskbuoy': 1 }, 'a'.repeat(5000)), req(port, 'POST', '/login', { 'Transfer-Encoding': 'chunked' }),
    req(port, 'POST', '/login', { 'X-Deskbuoy': 1 }, 'password=%zz&code=%'), req(port, 'POST', '/login', {}, 'password=a&code=b'),
    req(port, 'POST', '/login', { 'X-Deskbuoy': 1, Origin: 'https://evil.example' }, 'password=a&code=b'),
    req(port, 'GET', '/', { Host: "x'; script-src *" }), raw(port, '\r\n\r\n')])
  ok('visitor sees only the login page', front.status === 200 && front.text.includes('One-time code') && !front.text.includes('id="screen"'))
  ok('visitor has no session', session.status === 401)
  ok('visitor cannot open the live connection', noWs.status === 401)
  ok('odd path', odd.status === (other ? 400 : 404)); ok('path traversal', trav.status === 404)
  ok('large body refused', big.status === 413); ok('chunked body refused', chunk.status === 413)
  ok('broken encoding refused', badPct.status === 400, badPct.status)
  ok('login from another site refused', noHeader.status === 403 && evil.status === 403)
  ok('odd host refused', badHost.status === 400); ok('empty request', empty.status === 400)

  const a = await login(port, 'wrong password here', codes[0], from('1.1.1.1'))
  const b = await login(port, password, 'AAAAA-AAAAA', from('1.1.1.2'))
  ok('wrong password or code refused', a.status === 401 && b.status === 401)
  ok('both errors look the same', a.text.split('\r\n\r\n')[1] === b.text.split('\r\n\r\n')[1])
  const good = await login(port, password, codes[0].toLowerCase().replace('-', ' '), from('1.1.1.3'))
  const cookie = cookieOf(good)
  ok('right login works, code survived the wrong password', good.status === 200 && /^__Host-sa=[0-9a-f]{64}$/.test(cookie), good.status)
  ok('cookie is protected', ['Path=/', 'HttpOnly', 'SameSite=Lax', 'Secure'].every(x => good.text.match(/Set-Cookie: (.*)\r/)[1].split('; ').includes(x)))
  ok('code cannot be reused', (await login(port, password, codes[0], from('1.1.1.4'))).status === 401)
  const race = await Promise.all([1, 2, 3].map(i => login(port, password, codes[1], from('2.2.2.' + i))))
  ok('same code at the same moment works once', race.filter(r => r.status === 200).length === 1)
  ok('logged in page', (await req(port, 'GET', '/', { Cookie: cookie })).text.includes('id="screen"'))

  const foreign = ws(port, cookie, 'https://evil.example'); await sleep(300)
  ok('live connection from another site refused', foreign.buf.includes('403'))
  const live = ws(port, cookie); await sleep(300)
  ok('live connection opens', live.buf.includes('s3pPLMBiTxaQ9kYGzzhZRbK+xOo='))
  live.write(msg('ping:5')); live.write(msg('nope')); live.write(msg('ready')); await sleep(200)
  ok('ping answered', live.buf.includes('ping:5'))
  ok('nothing is sent until asked', updates(live).length === 0)
  const bad = [Buffer.from([0x81, 1, 65]), Buffer.from([0x81, 0xff, 0, 0, 0, 0, 0, 0, 0, 0])].map(x => { const s = ws(port, cookie); setTimeout(() => s.write(x), 300); return s })
  await sleep(700)
  ok('malformed messages dropped', bad.every(s => s.gone))
  await req(port, 'POST', '/logout', { 'X-Deskbuoy': 1, Cookie: cookie }); await sleep(200)
  ok('logout cuts the live connection', live.kicked())
  ok('old cookie stops working', (await req(port, 'GET', '/session', { Cookie: cookie })).status === 401)

  const tries = []; for (let i = 0; i < 4; i++) tries.push((await login(port, 'nope nope nope', 'x', { 'X-Forwarded-For': `9.9.9.${i}, 3.3.3.3` })).status)
  ok('repeated guesses slowed, faked address ignored', tries.join() === '401,401,401,429', tries)
  ok('others can still log in meanwhile', (await login(port, password, codes[2], from('4.4.4.4'))).status === 200)

  const c2 = cookieOf(await login(port, password, codes[3], from('5.5.5.5'))), l2 = ws(port, c2); await sleep(300)
  spawnSync(bin, ['logout-all'], { env: { ...process.env, DESKBUOY_HOME: home } })
  for (let i = 0; i < 35 && !l2.gone; i++) await sleep(200)
  ok('logout-all cuts every device', l2.kicked())
  server.kill(); await sleep(300); server = await start(port, home)
  ok('used codes stay used after a restart', (await login(port, password, codes[3], from('6.6.6.6'))).status === 401)
  const fresh = spawnSync(bin, ['codes'], { encoding: 'utf8', env: { ...process.env, DESKBUOY_HOME: home } }).stdout.match(/\w{5}-\w{5}/g)
  ok('new codes replace old ones', (await login(port, password, codes[5], from('7.7.7.7'))).status === 401 && (await login(port, password, fresh[0], from('8.8.8.8'))).status === 200)
  const next = 'another long password 42', before = cookieOf(await login(port, password, fresh[1], from('10.0.0.1')))
  ok('password change works', setup(home, next, next, 'password').status === 0)
  const [oldPw, newPw] = [await login(port, password, fresh[2], from('10.0.0.2')), await login(port, next, fresh[2], from('10.0.0.3'))]
  ok('only the new password works, codes are kept', oldPw.status === 401 && newPw.status === 200)
  await sleep(5500)
  ok('password change logs devices out', (await req(port, 'GET', '/session', { Cookie: before })).status === 401 && (await req(port, 'GET', '/session', { Cookie: cookieOf(newPw) })).status === 200)
}

// Reads the server's WebSocket messages and returns the screen updates.
function updates(s) {
  const out = []; let at = s.buf.indexOf('\r\n\r\n') + 4
  while (at + 2 <= s.buf.length) {
    const op = s.buf[at] & 15; let n = s.buf[at + 1], head = 2
    if (n === 126) { if (at + 4 > s.buf.length) break; n = s.buf.readUInt16BE(at + 2); head = 4 }
    else if (n === 127) { if (at + 10 > s.buf.length) break; n = Number(s.buf.readBigUInt64BE(at + 2)); head = 10 }
    if (at + head + n > s.buf.length) break
    const b = s.buf.subarray(at + head, at + head + n); at += head + n
    if (op !== 2) continue
    const u = { width: b.readUInt16BE(0), height: b.readUInt16BE(2), bytes: n, parts: [] }; let q = 5
    for (let i = 0; i < b[4]; i++) { const len = b.readUInt32BE(q + 8); u.parts.push({ x: b.readUInt16BE(q), y: b.readUInt16BE(q + 2), w: b.readUInt16BE(q + 4), h: b.readUInt16BE(q + 6), jpeg: b[q + 12] === 0xff && b[q + 13] === 0xd8 && b[q + 12 + len - 1] === 0xd9 }); q += 12 + len }
    u.whole = q === n; out.push(u)
  }
  return out
}

async function viewing() {
  const home = newHome(), { codes } = setup(home), port = 8793
  const server = await start(port, home), cookie = cookieOf(await login(port, password, codes[0]))
  const a = ws(port, cookie); await sleep(300); a.write(msg('view:fast')); await sleep(1500)
  let u = updates(a)
  ok('first update is the full screen', u[0]?.width === 1024 && u[0].height === 640 && u[0].parts[0].w === 1024 && u[0].parts[0].h === 640, JSON.stringify(u[0]))
  ok('updates are well formed', u.every(x => x.whole && x.parts.length > 0 && x.parts.every(p => p.jpeg)))
  ok('stops at 3 when the phone does not keep up', u.length === 3, u.length)
  ok('later updates are only the changed part', u[1].bytes < u[0].bytes / 4, `${u[0].bytes} then ${u[1].bytes}`)
  let seen = 0, last = Date.now(), quiet = 0
  const t = setInterval(() => { const n = updates(a).length; if (n > seen) { last = Date.now(); for (; seen < n; seen++) a.write(msg('ready')) } quiet = Math.max(quiet, Date.now() - last) }, 50)
  await sleep(7000); clearInterval(t); u = updates(a)
  ok('keeps going when the phone keeps up', u.length > 15, u.length)
  ok('settled screen is sent again sharper', u.slice(1).filter(x => x.parts.some(p => p.w === 1024 && p.h >= 128 && p.y > 0)).length >= 3, JSON.stringify(u.map(x => x.parts.map(p => [p.x, p.y, p.w, p.h]))))
  ok('still screen sends nothing', quiet > 1200, quiet)
  const before = u.length; for (let i = 0; i < 3; i++) a.write(msg('ready')); a.write(msg('view:sharp')); await sleep(800)
  ok('sharper mode sends a bigger full screen', updates(a).slice(before).some(x => x.width === 1600 && x.parts[0].w === 1600))
  const b = ws(port, cookie); await sleep(300); b.write(msg('view:fast')); await sleep(700)
  ok('newest viewer takes over', a.gone && a.buf.subarray(-4).equals(Buffer.from([0x88, 2, 0x0f, 0xa2])) && updates(b).length > 0)
  await req(port, 'POST', '/logout', { 'X-Deskbuoy': 1, Cookie: cookie }); await sleep(300)
  ok('logout stops the picture', b.kicked() && server.log.includes('Viewing stopped'))
}

async function control() {
  const home = newHome(), { codes } = setup(home), port = 8798
  const server = await start(port, home), cookie = cookieOf(await login(port, password, codes[0]))
  const events = () => server.log.split('\n').filter(l => l.includes('EVENT')).map(l => l.replace(/^.*EVENT /, ''))
  const a = ws(port, cookie); await sleep(300)
  const run = async (...m) => { const n = events().length; m.forEach(x => a.write(msg(x))); await sleep(350); return events().slice(n) }
  ok('no control before viewing', (await run('click:5000:5000:left:1:-')).length === 0)
  a.write(msg('view:fast')); await sleep(400)
  const c = await run('click:0:0:left:2:cs')
  ok('double click with keys held', c.length === 3 && /^1 at 0,0 /.test(c[1]) && c[1].endsWith('count 2') && c[1].includes('flags ' + (0x100000 | 0x20000)) && c[2].startsWith('2 '), c)
  ok('right click', (await run('click:5000:5000:right:1:-')).map(e => e.split(' ')[0]).join() === '5,3,4')
  ok('drag', (await run('down:100:100:1:-', 'drag:200:200', 'up:300:300')).map(e => e.split(' ')[0]).join() === '5,1,6,2')
  ok('drag without a press ignored', (await run('drag:200:200', 'up:1:1')).length === 0)
  const sc = await run('scroll:5000:5000:-7:40'); ok('scroll', sc.at(-1).endsWith('scroll -7,40'), sc)
  const typed = (await run('text:-:aZ1:@ é😀')).filter(e => e.startsWith('10 ')).map(e => JSON.parse(e.replace(/^.*text /, '').replace(/\\u\{(\w+)\}/g, (_, h) => String.fromCodePoint(parseInt(h, 16))))).join('')
  ok('typing gives the right characters', typed === 'aZ1:@ é😀', typed)
  const cmd = await run('text:c:c'); ok('command shortcut uses the real key', cmd.length === 2 && cmd[0].includes('flags ' + 0x100000 + (other ? ' key c ' : ' key 8 ')), cmd)
  ok('special keys', (await run('key:return:-', 'key:left:-')).filter(e => e.startsWith('10 ')).map(e => e.match(/key (\w+)/)[1]).join() === (other ? 'return,left' : '36,123'))
  ok('page is told control is allowed', a.buf.includes('control:on'))
  ok('lock button', (await run('lock')).join() === 'lock' && a.buf.includes('locked'))
  const bad = await run('click:10001:0:left:1:-', 'click:-1:0:left:1:-', 'click:1:1:middle:1:-', 'click:1:1:left:9:-', 'click:1:1:left:1:z', 'click:1', 'scroll:1:1:99999999999:1', 'scroll:1:1:-2147483648:1', 'key:power:-', 'key', 'text:c', 'text', ':', '')
  ok('malformed commands ignored', bad.length === 0 && !a.gone && server.exitCode === null, bad)
  const n = events().length; a.write(msg('down:100:100:1:-')); await sleep(200); a.destroy(); await sleep(400)
  ok('button let go when the phone disappears', events().slice(n).map(e => e.split(' ')[0]).join() === '5,1,2')
  const b = ws(port, cookie), d = ws(port, cookie); await sleep(300); b.write(msg('view:fast')); await sleep(300)
  const m = events().length; d.write(msg('click:1:1:left:1:-')); d.write(msg('lock')); await sleep(300)
  ok('only the viewing device can control', events().length === m)
  await req(port, 'POST', '/logout', { 'X-Deskbuoy': 1, Cookie: cookie })
  b.write(msg('click:1:1:left:1:-')); await sleep(300)
  ok('no control after logout', events().length === m)
}

// Stands in for the network helper: answers every offer, says it is connected and writes down what it gets.
const helperCode = `#!${process.execPath}
const fs = require('fs'), log = process.env.DESKBUOY_HOME + '/helper.log'
const say = t => fs.appendFileSync(log, t + ' ' + process.pid + '\\n')
const send = (k, t) => { const b = Buffer.from(t), h = Buffer.alloc(5); h.writeUInt32BE(b.length + 1); h[4] = k.charCodeAt(0); process.stdout.write(Buffer.concat([h, b])) }
let buf = Buffer.alloc(0)
say('start')
process.stdin.on('data', d => { buf = Buffer.concat([buf, d]); while (buf.length >= 5) { const n = buf.readUInt32BE(0); if (buf.length < 4 + n) break; const k = String.fromCharCode(buf[4]), c = buf.subarray(5, 4 + n); buf = buf.subarray(4 + n)
  if (k === 'A') say('sound')
  if (k === 'V') say('video' + (c.subarray(8, 12).equals(Buffer.from([0, 0, 0, 1])) ? '' : '-bad') + (c[12] % 32 === 7 ? '-full' : ''))
  if (k === 'S') { const s = JSON.parse(c); say('signal'); if (s.type === 'offer') { send('S', '{"type":"answer","sdp":"x"}'); if (s.sdp !== 'slow') send('C', '') } if (s.crash) process.exit(1); if (s.input) send('I', s.input); if (s.garbage) process.stdout.write(Buffer.alloc(64, 255)); if (s.key) send('K', '') } } })
process.stdin.on('end', () => process.exit())
`

async function direct() {
  const home = newHome(), { codes } = setup(home), port = 8799, helper = home + '/helper.cjs'
  fs.writeFileSync(helper, helperCode, { mode: 0o700 })
  // macOS can take seconds to check a new program the first time it runs. Get that over with.
  spawnSync(helper, { input: '', env: { ...process.env, DESKBUOY_HOME: home } }); fs.rmSync(home + '/helper.log', { force: true })
  const server = await start(port, home, { DESKBUOY_LINK: helper }), cookie = cookieOf(await login(port, password, codes[0]))
  const lines = () => { try { return fs.readFileSync(home + '/helper.log', 'utf8').split('\n').filter(Boolean) } catch { return [] } }
  const running = () => [...new Set(lines().map(l => +l.split(' ')[1]))].filter(p => { try { process.kill(p, 0); return true } catch { return false } })
  const until = async (test, ms = 3000) => { for (let i = 0; i < ms / 50; i++) { if (test()) return true; await sleep(50) } return false }
  const count = (s, t) => s.buf.toString('latin1').split(t).length - 1
  const events = () => server.log.split('EVENT').length - 1
  const offer = msg('rtc:{"type":"offer","sdp":"x"}')
  const open = async view => { const s = ws(port, cookie); await sleep(250); if (view) { s.write(msg('view:fast')); await sleep(250) } return s }

  const early = await open(false); early.write(offer); await sleep(400)
  ok('direct video needs an active viewer', lines().length === 0 && count(early, 'direct:off') === 1)
  const a = await open(true); a.write(msg('hello')); a.write(offer)
  ok('page is told it may try direct video', await until(() => count(a, 'direct:try:') === 1))
  ok('direct video starts', await until(() => count(a, 'direct:on') === 1 && count(a, 'rtc:{"type":"answer"') === 1))
  ok('video is sent, starting with a complete picture', await until(() => lines().some(l => l.startsWith('video'))) && lines().find(l => l.startsWith('video')).startsWith('video-full') && !lines().some(l => l.includes('bad')))
  const pictures = updates(a).length; await sleep(1500)
  ok('pictures stop meanwhile', updates(a).length === pictures)
  ok('no sound unless asked', !lines().some(l => l.startsWith('sound')))
  if (!other) {
  a.write(msg('sound:on')); ok('sound is sent when asked', await until(() => lines().filter(l => l.startsWith('sound')).length > 20))
  a.write(msg('sound:off')); await sleep(400); const quiet = lines().filter(l => l.startsWith('sound')).length; await sleep(400)
  ok('and stops again', lines().filter(l => l.startsWith('sound')).length === quiet)
  }
  let n = events(); a.write(msg('rtc:{"input":"click:1:1:left:1:-"}'))
  ok('control works over the direct connection', await until(() => events() === n + 3))
  a.write(msg('rtc:{"crash":1}'))
  ok('pictures return when direct video fails', await until(() => count(a, 'direct:off') === 1 && updates(a).length > pictures))
  a.write(offer); await until(() => count(a, 'direct:on') === 2); a.write(msg('rtc:{"garbage":1}'))
  ok('nonsense from the helper ends only direct video', await until(() => count(a, 'direct:off') === 2) && !a.gone && server.exitCode === null)
  a.write(offer); a.write(offer); a.write(offer); await sleep(700)
  ok('only one helper per viewer', running().length === 1, running().length)
  const b = await open(true)
  ok('a new viewer ends the old direct video', await until(() => a.gone && running().length === 0))
  b.write(offer); await until(() => running().length === 1)
  b.write(msg('rtcstop')); ok('the page can stop it', await until(() => running().length === 0))
  b.write(offer); await until(() => count(b, 'direct:on') === 2)
  await req(port, 'POST', '/logout', { 'X-Deskbuoy': 1, Cookie: cookie })
  ok('logout ends direct video at once', await until(() => running().length === 0, 500))
  n = events(); b.write(msg('rtc:{"input":"click:1:1:left:1:-"}')); await sleep(300)
  ok('no control after that', events() === n)
  const again = cookieOf(await login(port, password, codes[1])), c = ws(port, again); await sleep(250)
  c.write(msg('view:fast')); await sleep(200); c.write(offer); await until(() => running().length === 1)
  fs.writeFileSync(home + '/settings.json', '{"direct":false}')
  ok('switching it off ends it', await until(() => running().length === 0, 7000))
  c.write(offer); await sleep(400); ok('and keeps it off', running().length === 0)
  fs.writeFileSync(home + '/settings.json', '{"direct":true}'); c.write(offer); await until(() => running().length === 1)
  server.kill('SIGKILL'); ok('helper never outlives the server', await until(() => running().length === 0))
}

async function clipboardAndScreens() {
  // Both logins first: creating one pauses every check that is running.
  const home = newHome(), { codes } = setup(home), home2 = newHome(), second = setup(home2), port = 8800
  const server = await start(port, home), cookie = cookieOf(await login(port, password, codes[0]))
  const text = s => s.buf.toString('utf8'), count = (s, t) => text(s).split(t).length - 1
  const until = async (test, ms = 3000) => { for (let i = 0; i < ms / 50; i++) { if (test()) return true; await sleep(50) } return false }
  const events = () => server.log.split('\n').filter(l => l.includes('EVENT')).map(l => l.replace(/^.*EVENT /, ''))
  const early = ws(port, cookie); await sleep(300); early.write(msg('clipset:nope')); early.write(msg('clipget')); early.write(msg('screen:1')); await sleep(400)
  ok('clipboard and screens need an active viewer', count(early, 'clip') === 0 && count(early, 'screens:') === 0)
  const a = ws(port, cookie); await sleep(250); a.write(msg('view:fast')); await sleep(300)
  a.write(msg('clipget')); ok('empty clipboard is reported', await until(() => count(a, 'clipnone') === 1))
  const long = 'Grüße: 100 % 😀\nzweite Zeile ' + 'x'.repeat(3000)
  a.write(msg('clipset:' + long)); await until(() => count(a, 'clipset') === 1); a.write(msg('clipget'))
  ok('clipboard text survives the round trip', await until(() => count(a, 'clip:' + long) === 1))
  ok('clipboard text is never logged', !server.log.includes('zweite'))
  early.write(msg('clipget')); await sleep(300); ok('only the viewing device gets the clipboard', count(early, 'clip:') === 0)

  ok('page is told about both screens', count(a, 'screens:2:0') === 1)
  const ready = setInterval(() => a.write(msg('ready')), 60)
  const click = async () => { const n = events().length; a.write(msg('click:10000:10000:left:1:-')); await sleep(300); return events()[n] }
  ok('clicks go to the first screen', (await click()).startsWith('5 at 1679,1049 '))
  a.write(msg('screen:1'))
  ok('second screen is shown in its own shape', await until(() => updates(a).some(u => u.width === 512 && u.height === 1024)) && count(a, 'screens:2:1') === 1)
  ok('clicks follow the screen', (await click()).startsWith('5 at 2679,1799 '))
  for (const bad of ['screen:2', 'screen:-1', 'screen:x', 'screen:99999999999999999999', 'screen:']) a.write(msg(bad))
  await sleep(300); ok('unknown screens ignored', (await click()).startsWith('5 at 2679,1799 ') && server.exitCode === null)
  clearInterval(ready)
  const b = ws(port, cookie); await sleep(250); b.write(msg('view:fast'))
  ok('a new viewer starts on the main screen', await until(() => count(b, 'screens:2:0') === 1))
  await req(port, 'POST', '/logout', { 'X-Deskbuoy': 1, Cookie: cookie }); b.write(msg('clipget')); await sleep(300)
  ok('no clipboard after logout', count(b, 'clip:') === 0)

  await start(8801, home2, { DESKBUOY_FAKE_LOCKED: 1 })
  const c = ws(8801, cookieOf(await login(8801, password, second.codes[0]))); await sleep(250); c.write(msg('view:fast')); await sleep(200)
  c.write(msg('clipset:secret text')); await sleep(200); c.write(msg('clipget'))
  ok('a locked Mac does not give its clipboard', await until(() => count(c, 'cliplocked') === 1) && count(c, 'clip:') === 0)
}

async function files() {
  const home = newHome(), { codes } = setup(home), home2 = newHome(), second = setup(home2), port = 8802
  const inbox = home + '/inbox', pick = home + '/Zeugnis – ä.pdf', content = Buffer.from(Array.from({ length: 900000 }, (_, i) => i * 7 % 251))
  fs.writeFileSync(pick, content); fs.writeFileSync(home + '/settings.json', '{"files":true}')
  const server = await start(port, home, { DESKBUOY_FAKE_FILES: inbox, DESKBUOY_FAKE_PICK: pick }), cookie = cookieOf(await login(port, password, codes[0]))
  const until = async (test, ms = 3000) => { for (let i = 0; i < ms / 50; i++) { if (test()) return true; await sleep(50) } return false }
  const list = () => { try { return fs.readdirSync(inbox).sort() } catch { return [] } }
  const send = (name, body, headers = {}, p = port) => raw(p, Buffer.concat([Buffer.from(`POST /upload?name=${encodeURIComponent(name)} HTTP/1.1\r\n` + Object.entries({ Host: host, 'X-Deskbuoy': 1, Cookie: cookie, 'Content-Length': body.length, ...headers }).map(([k, v]) => `${k}: ${v}\r\n`).join('') + '\r\n'), body]))
  const small = Buffer.from('hello')

  ok('visitors cannot send files', (await send('a.txt', small, { Cookie: 'x=1' })).status === 401)
  ok('other websites cannot send files', (await send('a.txt', small, { 'X-Deskbuoy': 0 })).status === 403 && (await send('a.txt', small, { Origin: 'https://evil.example' })).status === 403)
  ok('nothing was written', list().length === 0)
  const first = await send('Foto 1.bin', content)
  ok('file arrives unchanged', first.status === 200 && fs.readFileSync(inbox + '/Foto 1.bin').equals(content), first.status)
  ok('file is marked as a download', spawnSync('/usr/bin/xattr', ['-p', 'com.apple.quarantine', inbox + '/Foto 1.bin'], { encoding: 'utf8' }).stdout.includes('Deskbuoy'))
  ok('file cannot be run or read by others', (fs.statSync(inbox + '/Foto 1.bin').mode & 0o177) === 0)
  await send('Foto 1.bin', small)
  ok('nothing is ever replaced', fs.readFileSync(inbox + '/Foto 1.bin').equals(content) && fs.readFileSync(inbox + '/Foto 1 2.bin').equals(small))
  const names = ['../../evil.txt', '/etc/evil2', '..', '.zshrc', 'a\\b\\win.txt', 'x\n\r\0y.txt', 'gnp\u202Efdp.exe', '', 'l'.repeat(900) + '.txt', '....//....//up.txt']
  const answers = []; for (const n of names) answers.push((await send(n, small)).status)
  ok('dangerous names become plain names', answers.every(a => a === 200) && list().every(n => !n.startsWith('.') && !/[\/\\\u202e\n\r]/.test(n) && Buffer.byteLength(n) < 255) && !fs.existsSync(home + '/evil.txt') && ['evil.txt', 'evil2', 'zshrc', 'win.txt', 'up.txt'].every(n => list().includes(n)), JSON.stringify([answers, list()]))
  fs.symlinkSync(home + '/auth.json', inbox + '/link.txt'); await send('link.txt', small)
  ok('links are not followed', !fs.readFileSync(home + '/auth.json').equals(small) && list().includes('link 2.txt'))
  const sizes = []; for (const h of [{ 'Content-Length': 600000000 }, { 'Content-Length': -5 }, { 'Content-Length': 'x' }, { 'Content-Length': 0 }, { 'Transfer-Encoding': 'chunked' }]) sizes.push((await send('z', small, h)).status)
  ok('bad sizes refused', sizes.join() === '413,411,411,411,411', sizes)
  const before = list().length, half = net.connect(port, '127.0.0.1').on('error', () => {})
  half.write(`POST /upload?name=half.bin HTTP/1.1\r\nHost: ${host}\r\nX-Deskbuoy: 1\r\nCookie: ${cookie}\r\nContent-Length: 1000\r\n\r\nabc`)
  ok('unfinished file is hidden', await until(() => list().some(n => n.endsWith('.part')))); half.destroy()
  ok('and removed when the connection breaks', await until(() => list().length === before))

  const a = ws(port, cookie); await sleep(250); a.write(msg('filepick')); await sleep(200)
  ok('getting files needs an active viewer', !a.buf.includes('file:'))
  a.write(msg('view:fast')); a.write(msg('filepick'))
  ok('chosen file is offered', await until(() => a.buf.includes('file:ready:')))
  const [, key, size, name] = a.buf.toString('utf8').match(/file:ready:([0-9a-f]{48}):(\d+):(.*?\.pdf)/)
  const got = await req(port, 'GET', '/download/' + key), body = got.data.subarray(got.data.indexOf('\r\n\r\n') + 4)
  ok('file is sent unchanged', +size === content.length && name === 'Zeugnis – ä.pdf' && body.equals(content), body.length)
  ok('browser saves it instead of opening it', /Content-Disposition: attachment; filename\*=UTF-8''Zeugnis%20/.test(got.text) && got.text.includes('nosniff'))
  ok('wrong links do not work', (await req(port, 'GET', '/download/' + key.replace(/^./, c => c === '0' ? '1' : '0'))).status === 404 && (await req(port, 'GET', '/download/../auth.json')).status === 404 && (await req(port, 'GET', '/download/')).status === 404)
  ok('file names are not logged', !server.log.includes('Zeugnis') && !server.log.includes('Foto'))
  const slow = net.connect(port, '127.0.0.1').on('error', () => {}); let cut = false; slow.on('close', () => { cut = true })
  slow.write(`POST /upload?name=slow.bin HTTP/1.1\r\nHost: ${host}\r\nX-Deskbuoy: 1\r\nCookie: ${cookie}\r\nContent-Length: 1000\r\n\r\nabc`); await sleep(300)
  await req(port, 'POST', '/logout', { 'X-Deskbuoy': 1, Cookie: cookie })
  ok('links end with the login', (await req(port, 'GET', '/download/' + key)).status === 404)
  ok('logout stops a running upload', await until(() => cut && !list().some(n => n.endsWith('.part')), 7000))
  const again = cookieOf(await login(port, password, codes[1])); fs.writeFileSync(home + '/settings.json', '{"files":false}')
  const b = ws(port, again); await sleep(250); b.write(msg('view:fast')); b.write(msg('filepick'))
  ok('off means off', await until(() => b.buf.includes('files:off') && b.buf.includes('file:off')) && (await send('no.txt', small, { Cookie: again })).status === 403)

  fs.writeFileSync(home2 + '/settings.json', '{"files":true}')
  await start(8803, home2, { DESKBUOY_FAKE_FILES: home2 + '/inbox', DESKBUOY_FAKE_PICK: pick, DESKBUOY_FAKE_LOCKED: 1 })
  const locked = cookieOf(await login(8803, password, second.codes[0])), c = ws(8803, locked); await sleep(250); c.write(msg('view:fast')); c.write(msg('filepick'))
  ok('no files while the Mac is locked', await until(() => c.buf.includes('file:locked')) && (await send('no.txt', small, { Cookie: locked }, 8803)).status === 403)
}

async function timing() {
  const home = newHome(), { codes } = setup(home), port = 8792
  const server = await start(port, home, { DESKBUOY_IDLE_SECONDS: 8 })
  const [c1, c2] = [cookieOf(await login(port, password, codes[0], { 'X-Forwarded-For': '1' })), cookieOf(await login(port, password, codes[1], { 'X-Forwarded-For': '2' }))]
  const idle = ws(port, c1), busy = ws(port, c2)
  const t = setInterval(() => { idle.write(msg('ping:1')); busy.write(msg('active')) }, 1000)
  const stalled = raw(port, 'GET / HT', 18000)
  await sleep(16000); clearInterval(t)
  ok('inactive device logged out', idle.kicked()); ok('active device stays', !busy.gone)
  ok('stalled request dropped', (await stalled).closed)
  const many = Array.from({ length: 80 }, () => net.connect(port, '127.0.0.1').on('error', () => {}))
  await sleep(800); ok('connection limit', many.filter(s => !s.destroyed && !s.readableEnded).length <= 64)
  many.forEach(s => s.destroy()); await sleep(500)
  ok('recovers after the limit', (await req(port, 'GET', '/')).status === 200 && server.exitCode === null)
}

// The Windows version does not have the clipboard, sound, several screens and files yet.
// The stand-in helper is a script, which Windows cannot start. scripts/check-windows.mjs uses the real one.
const parts = other ? [basics, viewing, control, ...(onWindows ? [] : [direct]), timing] : [basics, viewing, control, direct, clipboardAndScreens, files, timing]
try { await Promise.all(parts.map(part => part())) } catch (e) { failed++; console.log('FAIL', e) }
servers.forEach(s => s.kill())
console.log(failed ? `${failed} FAILED` : 'All checks passed')
process.exit(failed ? 1 : 0)
