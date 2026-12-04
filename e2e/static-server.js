// Minimal static host for the e2e suite. It serves web/assets the way the Go
// server's asset handler does (index.html with the __ASSET_VERSION__ and
// __FRONTEND_BASEURL__ placeholders substituted) and nothing else: every /api
// and /auth call is answered by the Playwright routes in the specs.
//
// Why this exists: the e2e suites for the player and ads only need the static
// shell. Booting the Go binary would require a live PostgreSQL, and in this
// repository the only configured DATABASE_URL points at production.
const http = require('node:http')
const { readFileSync, existsSync, statSync } = require('node:fs')
const { join, extname, normalize } = require('node:path')

const root = join(__dirname, '..', 'web', 'assets')
const port = Number(process.env.PM_STATIC_PORT || 4555)
const version = process.env.PM_ASSET_VERSION || 'dev'

const types = {
  '.html': 'text/html; charset=utf-8',
  '.js': 'text/javascript; charset=utf-8',
  '.css': 'text/css; charset=utf-8',
  '.json': 'application/json; charset=utf-8',
  '.webmanifest': 'application/manifest+json',
  '.woff2': 'font/woff2',
  '.png': 'image/png',
  '.svg': 'image/svg+xml',
  '.wav': 'audio/wav',
}

function render(name, body) {
  if (name !== 'index.html') return body
  return body
    .replaceAll('__SEO_LANG__', 'pt-BR')
    .replaceAll('__ASSET_VERSION__', version)
    .replaceAll('__FRONTEND_BASEURL__', "''")
}

http.createServer((req, res) => {
  const url = new URL(req.url, 'http://localhost')
  let name = decodeURIComponent(url.pathname)
  if (name === '/' || name === '') name = '/index.html'
  let file = join(root, normalize(name))
  // SPAs route in the browser: /admin/login and /mx/... are index.html plus a
  // client-side route, exactly as the Go server's asset handler serves them.
  if (!extname(name) || !existsSync(file)) file = join(root, 'index.html')
  if (!file.startsWith(root) || !existsSync(file) || !statSync(file).isFile()) {
    res.writeHead(404, { 'Content-Type': 'text/plain' })
    res.end('not found')
    return
  }
  const body = readFileSync(file)
  const rendered = render(file.slice(root.length + 1).replaceAll('\\', '/'), body.toString('binary'))
  res.writeHead(200, { 'Content-Type': types[extname(file)] || 'application/octet-stream' })
  res.end(Buffer.from(rendered, 'binary'))
}).listen(port, () => {
  console.log(`static shell on http://localhost:${port}`)
})
