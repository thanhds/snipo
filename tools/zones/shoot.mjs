// Chụp các trang công khai bằng Edge không cửa sổ, hồ sơ tạm, kèm toạ độ mọi phần tử đang thấy được, để chấm bộ dò vùng.
//
//	node tools/zones/shoot.mjs <thư mục ra> [địa chỉ trang ...]
//
// Không ghi địa chỉ nào thì chụp danh sách bên dưới. Mỗi trang chụp cả giao diện sáng lẫn tối. Trang nào chặn trình duyệt tự
// động thì chỉ ra trang chờ, bỏ ảnh đó đi.
import { spawn } from 'node:child_process'
import { mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'

const [, , out, ...urls] = process.argv
if (!out) throw new Error('thiếu thư mục ra')
mkdirSync(out, { recursive: true })
const pages = urls.length ? urls : [
  'https://vscode.dev/', 'https://play.grafana.org/', 'https://dashboard-template.nuxt.dev/',
  'https://ui.shadcn.com/examples/dashboard', 'https://ui.shadcn.com/examples/tasks',
  'https://github.com/golang/go', 'https://github.com/golang/go/issues', 'https://preview.tabler.io/',
  'https://adminlte.io/themes/v4/', 'https://coreui.io/demos/bootstrap/latest/free/',
  'https://element-plus.org/en-US/component/card.html', 'https://ant.design/components/table',
  'https://en.wikipedia.org/wiki/Screenshot', 'https://vnexpress.net/', 'https://tuoitre.vn/',
  'https://tailwindcss.com/docs/box-shadow', 'https://developer.mozilla.org/en-US/docs/Web/CSS/box-shadow',
  'https://vuejs.org/guide/introduction.html', 'https://learn.microsoft.com/en-us/windows/win32/winauto/entry-uiauto-win32',
  'https://excalidraw.com/',
]
const jobs = pages.flatMap(url => [false, true].map(dark => ({
  url, dark, name: url.replace(/^https?:\/\//, '').replace(/[^a-z0-9]+/gi, '-').replace(/-$/, '') + (dark ? '-dark' : ''),
})))
const dir = mkdtempSync(join(tmpdir(), 'zones-edge-'))
const edge = spawn('C:/Program Files (x86)/Microsoft/Edge/Application/msedge.exe', [
  '--headless=new', '--remote-debugging-port=0', `--user-data-dir=${dir}`, '--no-first-run', '--no-default-browser-check',
  '--disable-extensions', '--disable-sync', '--mute-audio', '--hide-scrollbars=false', '--force-device-scale-factor=1', 'about:blank',
], { stdio: 'ignore' })
let ws
for (let i = 0; i < 150 && !ws; i++) { // Edge ghi cổng ra file này khi đã sẵn sàng
  await new Promise(r => setTimeout(r, 200))
  try { const [port, path] = readFileSync(join(dir, 'DevToolsActivePort'), 'utf8').split('\n'); if (path) ws = 'ws://127.0.0.1:' + port + path.trim() } catch {}
}
if (!ws) { edge.kill(); throw new Error('Edge không mở được') }
const sock = new WebSocket(ws)
await new Promise(r => sock.onopen = r)
let id = 0
const waiting = new Map()
sock.onmessage = e => { const m = JSON.parse(e.data); if (m.id && waiting.has(m.id)) { const [ok, no] = waiting.get(m.id); waiting.delete(m.id); m.error ? no(new Error(m.error.message)) : ok(m.result) } }
const send = (method, params = {}, sessionId) => new Promise((ok, no) => { waiting.set(++id, [ok, no]); sock.send(JSON.stringify({ id, method, params, sessionId })) })
const sleep = ms => new Promise(r => setTimeout(r, ms))

const collect = `(() => {
  const out = [], W = innerWidth, H = innerHeight
  const walk = (root, clip) => {
    for (const e of root.children) {
      const s = getComputedStyle(e)
      if (s.display === 'none') continue
      const b = e.getBoundingClientRect()
      const r = [Math.max(b.left, clip[0]), Math.max(b.top, clip[1]), Math.min(b.right, clip[2]), Math.min(b.bottom, clip[3])]
      let inner = clip
      if (s.position === 'fixed') { r[0] = Math.max(b.left, 0); r[1] = Math.max(b.top, 0); r[2] = Math.min(b.right, W); r[3] = Math.min(b.bottom, H); inner = [0, 0, W, H] }
      if (s.overflowX !== 'visible' || s.overflowY !== 'visible') inner = r
      const w = r[2] - r[0], h = r[3] - r[1]
      if (w >= 40 && h >= 20 && s.visibility === 'visible' && +s.opacity > 0.05) {
        let seen = 0
        for (const fx of [.1, .5, .9]) for (const fy of [.1, .5, .9]) {
          const t = document.elementFromPoint(r[0] + w * fx, r[1] + h * fy)
          if (t && (e === t || e.contains(t))) seen++
        }
        if (seen >= 8) out.push([Math.round(r[0]), Math.round(r[1]), Math.round(r[2]), Math.round(r[3])])
      }
      if (e.tagName !== 'svg') walk(e, inner)
      if (e.shadowRoot) walk(e.shadowRoot, inner)
    }
  }
  walk(document, [0, 0, W, H])
  return JSON.stringify(out)
})()`

async function shoot(j) {
  const { targetId } = await send('Target.createTarget', { url: 'about:blank' })
  const { sessionId: s } = await send('Target.attachToTarget', { targetId, flatten: true })
  try {
    await send('Emulation.setDeviceMetricsOverride', { width: 1904, height: 940, deviceScaleFactor: 1, mobile: false }, s)
    await send('Emulation.setEmulatedMedia', { features: [{ name: 'prefers-color-scheme', value: j.dark ? 'dark' : 'light' }, { name: 'prefers-reduced-motion', value: 'reduce' }] }, s)
    await send('Page.enable', {}, s)
    await send('Page.navigate', { url: j.url }, s)
    await sleep(9000)
    const boxes = (await send('Runtime.evaluate', { expression: collect, returnByValue: true }, s)).result.value
    const { data } = await send('Page.captureScreenshot', { format: 'png' }, s)
    writeFileSync(join(out, j.name + '.png'), Buffer.from(data, 'base64'))
    writeFileSync(join(out, j.name + '.json'), boxes)
    console.log(j.name, JSON.parse(boxes).length, 'phần tử')
  } catch (e) { console.log(j.name, 'HỎNG', e.message) }
  await send('Target.closeTarget', { targetId }).catch(() => {})
}
await Promise.all(Array.from({ length: 6 }, async () => { for (let j; (j = jobs.shift());) await Promise.race([shoot(j), sleep(30000)]) }))
await send('Browser.close').catch(() => {})
await new Promise(r => { edge.on('exit', r); setTimeout(r, 3000) })
for (let i = 0; i < 10; i++) { try { rmSync(dir, { recursive: true, force: true }); break } catch { await sleep(500) } }
process.exit(0)
