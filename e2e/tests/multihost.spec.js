// Multi-host UI flows: main domain country selector + admin login vs
// isolated country subdomains (Spanish MX, clean URLs without /mx prefix).

const { test, expect } = require('playwright/test')
const { createStaticServer } = require('../static-server')
const { trackConsole, expectClean, USER_PLACEHOLDER } = require('./helpers')

test.use({ serviceWorkers: 'block' })

let server
let port

test.beforeAll(async () => {
  server = createStaticServer({
    multiHost: true,
    countryUrlsForPort: (p) => ({
      br: `http://br.localhost:${p}`,
      mx: `http://mx.localhost:${p}`,
      co: `http://co.localhost:${p}`,
    }),
  })
  await new Promise((resolve) => server.listen(0, '0.0.0.0', resolve))
  port = server.address().port
})

test.afterAll(async () => {
  if (server) await new Promise((resolve) => server.close(resolve))
})

test('domínio principal exibe seletor de países e isola admin em /admin/login', async ({ page }) => {
  const testInfo = test.info()
  const clean = trackConsole(page)

  await page.route('**/auth/admin/login', (route) =>
    route.fulfill({ json: { token: 'admin-tok', id: 'adm-1', username: 'admin', name: 'Admin', isAdmin: true } }),
  )
  await page.route('**/api/**', (route) => {
    const pathname = new URL(route.request().url()).pathname
    if (pathname === '/api/me') return route.fulfill({ json: { id: 'adm-1', username: 'admin', name: 'Admin', isAdmin: true } })
    if (pathname === '/api/admin/users') return route.fulfill({ json: [] })
    if (pathname === '/api/admin/categories') return route.fulfill({ json: [] })
    if (pathname === '/api/settings') return route.fulfill({ json: { appName: 'Mi Ritmo', version: 'test', libraryName: 'Mi Ritmo', audioExtensions: ['mp3'] } })
    return route.fulfill({ json: [] })
  })

  await page.goto(`http://localhost:${port}/`)
  await expect(page.locator('.country-selector-card')).toHaveCount(3)
  await expect(page.locator('.country-selector-card').nth(0)).toHaveAttribute('href', `http://br.localhost:${port}`)
  await expect(page.locator('.country-selector-card').nth(1)).toHaveAttribute('href', `http://mx.localhost:${port}`)
  await expect(page.locator('.country-selector-card').nth(2)).toHaveAttribute('href', `http://co.localhost:${port}`)
  await expect(page.locator('.login-form')).toHaveCount(0)
  await expect(page.locator('a[href="/#/admin"]')).toHaveCount(0)

  await page.goto(`http://localhost:${port}/admin/login`)
  await page.getByPlaceholder(USER_PLACEHOLDER).fill('admin')
  await page.getByPlaceholder('Senha').fill('secret')
  await page.getByRole('button', { name: 'Entrar no painel' }).click()

  await expect(page.locator('.page-title')).toHaveText('Administração')
  await expect(page.locator('.sidebar-nav .nav-link')).toHaveCount(2) // Administração + Países
  await expect(page.locator('.sidebar-nav .nav-link', { hasText: 'Sua Biblioteca' })).toHaveCount(0)

  expectClean(testInfo, clean)
})

test('subdomínio de país (MX) usa URL limpa, idioma espanhol, login /login e oculta admin', async ({ page }) => {
  const testInfo = test.info()
  const clean = trackConsole(page)
  const seenRequests = []

  await page.addInitScript(() => {
    Object.defineProperty(navigator, 'clipboard', {
      value: { writeText: async (value) => { window.__copiedSongLink = value } },
    })
    window.alert = () => {}
  })

  await page.route('**/auth/login', (route) => {
    const req = route.request()
    seenRequests.push({ url: req.url(), body: req.postDataJSON(), countryHeader: req.headers()['x-country'] })
    return route.fulfill({
      json: { token: 'mx-tok', id: 'u-mx', name: 'MX User', phone: '+52 55 1234 5678', country: 'mx', isAdmin: false },
    })
  })
  await page.route('**/api/**', (route) => {
    const req = route.request()
    const pathname = new URL(req.url()).pathname
    seenRequests.push({ url: req.url(), countryHeader: req.headers()['x-country'] })
    if (pathname === '/api/me') {
      return route.fulfill({ json: { id: 'u-mx', name: 'MX User', phone: '+52 55 1234 5678', country: 'mx', isAdmin: false } })
    }
    if (pathname === '/api/home') {
      return route.fulfill({
        json: { sections: [{ title: 'Recientes', songs: [{ id: 'song-123', title: 'Canción MX', artist: 'Artista MX', format: 'mp3', duration: 30 }] }] },
      })
    }
    if (pathname === '/api/songs/song-123') {
      return route.fulfill({ json: { id: 'song-123', title: 'Canción MX', artist: 'Artista MX', format: 'mp3', duration: 30 } })
    }
    if (pathname === '/api/songs') {
      return route.fulfill({ json: [{ id: 'song-123', title: 'Canción MX', artist: 'Artista MX', format: 'mp3', duration: 30 }] })
    }
    if (pathname === '/api/recommendations') return route.fulfill({ json: { songs: [], artists: [], tastes: [] } })
    if (pathname === '/api/ads') return route.fulfill({ json: { frequency: 0, ads: [] } })
    return route.fulfill({ json: [] })
  })

  await page.goto(`http://mx.localhost:${port}/`)
  await expect(page.locator('html')).toHaveAttribute('lang', 'es')
  await expect(page).toHaveTitle('Mi Ritmo — música por categorías en México')
  expect(new URL(page.url()).pathname).toBe('/')
  await expect(page.locator('.sidebar-nav')).toContainText('Inicio')
  await expect(page.locator('.sidebar-nav')).toContainText('Tu biblioteca')
  await expect(page.locator('.sidebar-nav', { hasText: 'Administração' })).toHaveCount(0)

  // Guest /api/home sent X-Country: mx.
  expect(seenRequests.some((r) => r.url.includes('/api/home') && r.countryHeader === 'mx')).toBe(true)

  // /login sends country="mx" and returns cleanly to /.
  await page.goto(`http://mx.localhost:${port}/login`)
  await expect(page.locator('.phone-dial-prefix')).toHaveText('+52')
  await page.locator('.phone-input-field').fill('5512345678')
  await page.locator('.login-submit').click()
  await page.waitForURL(`http://mx.localhost:${port}/`)
  expect(seenRequests.some((r) => r.url.includes('/auth/login') && r.body?.country === 'mx')).toBe(true)

  // Canonical song page uses /song/<id> without /mx prefix and copies clean subdomain URL.
  await page.goto(`http://mx.localhost:${port}/song/song-123`)
  await expect(page.locator('.detail-title')).toHaveText('Canción MX')
  await page.getByRole('button', { name: 'Copiar enlace' }).click()
  expect(await page.evaluate(() => window.__copiedSongLink)).toBe(`http://mx.localhost:${port}/song/song-123`)

  // Leaving detail route collapses pathname back to / (not /mx) and restores Spanish title.
  await page.locator('button:visible', { hasText: 'Inicio' }).first().click()
  await expect.poll(() => new URL(page.url()).pathname).toBe('/')
  await expect(page).toHaveTitle('Mi Ritmo — música por categorías en México')

  // #/admin on a country subdomain must never open admin UI.
  await page.evaluate(() => { window.location.hash = '#/admin' })
  await expect.poll(() => new URL(page.url()).hash).not.toContain('/admin')

  expectClean(testInfo, clean)
})
