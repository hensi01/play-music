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
const multiHost = process.env.PM_MULTIHOST === '1'
const countryUrls = (() => {
  try { return JSON.parse(process.env.PM_COUNTRY_URLS || '{}') } catch { return {} }
})()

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

function createStaticServer(options = {}) {
  const multiHost = options.multiHost ?? (process.env.PM_MULTIHOST === '1')
  const staticVersion = options.version ?? version
  let activePort = options.port ?? port

  const resolveCountryUrls = () => {
    if (typeof options.countryUrlsForPort === 'function') {
      return options.countryUrlsForPort(activePort)
    }
    if (options.countryUrls) return options.countryUrls
    return countryUrls
  }

  const hostConfig = (req) => {
    if (!multiHost) return { mode: 'legacy', country: '', countries: {}, lang: 'pt-BR' }
    const urls = resolveCountryUrls()
    const host = String(req.headers.host || '').toLowerCase()
    for (const [code, raw] of Object.entries(urls)) {
      try {
        if (new URL(raw).host.toLowerCase() === host) {
          return {
            mode: 'country',
            country: code,
            countries: {},
            lang: code === 'mx' || code === 'co' ? 'es' : 'pt-BR',
          }
        }
      } catch { /* ignore */ }
    }
    return { mode: 'main', country: '', countries: urls, lang: 'pt-BR' }
  }

  const renderFile = (name, body, req) => {
    if (name !== 'index.html') return body
    const cfg = hostConfig(req)
    return body
      .replaceAll('__SEO_LANG__', cfg.lang)
      .replaceAll('__ASSET_VERSION__', staticVersion)
      .replaceAll('__FRONTEND_BASEURL__', "''")
      .replaceAll('__APP_MODE__', JSON.stringify(cfg.mode))
      .replaceAll('__APP_COUNTRY__', JSON.stringify(cfg.country))
      .replaceAll('__APP_COUNTRIES__', JSON.stringify(cfg.countries))
  }

  const server = http.createServer((req, res) => {
    const addr = server.address()
    if (addr && typeof addr === 'object' && addr.port) activePort = addr.port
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
    const rendered = renderFile(file.slice(root.length + 1).replaceAll('\\', '/'), body.toString('binary'), req)
    res.writeHead(200, { 'Content-Type': types[extname(file)] || 'application/octet-stream' })
    res.end(Buffer.from(rendered, 'binary'))
  })

  return server
}

if (require.main === module) {
  createStaticServer().listen(port, () => {
    console.log(`static shell on http://localhost:${port}`)
  })
}

module.exports = { createStaticServer }
