const { test, expect } = require('playwright/test')
const { registerCliente, expectNoOverflow, stubArtwork, stubStream } = require('./helpers')
const { TOKEN_KEY } = require('./client-keys')
const { tokenFor } = require('./push-fixture.cjs')
test.use({ serviceWorkers: 'block' })

test('navegação responsiva mantém acesso ao catálogo e ao player', async ({ page }, testInfo) => {
  const song = { id: 'song-1', title: 'Música teste', artist: 'Banda', duration: 90 }
  await page.route('**/api/**', async route => {
    const path = new URL(route.request().url()).pathname
    if (path === '/api/register') return route.fulfill({ json: { token: 'test-token', id: 'u1', name: 'Cliente', isAdmin: false } })
    if (path === '/api/home') return route.fulfill({ json: { sections: [{ title: 'Músicas', songs: [song] }] } })
    if (path === '/api/recommendations') return route.fulfill({ json: { songs: [song], artists: [], tastes: [] } })
    return route.fulfill({ json: [] })
  })
  await registerCliente(page)
  await expect(page.getByText('Música teste').first()).toBeVisible()
  if (testInfo.project.name === 'mobile') {
    await expect(page.getByRole('navigation', { name: 'Navegação principal' })).toBeVisible()
    await page.getByRole('navigation', { name: 'Navegação principal' }).getByRole('button', { name: 'Para você' }).click()
    await expect(page.locator('.page-title')).toHaveText('Para você')
    await page.getByText('Música teste').first().click()
    await expect(page.locator('.bottom-bar')).toBeVisible()
    for (const width of [812, 640]) {
      await page.setViewportSize({ width, height: 360 })
      await expect(page.getByRole('navigation', { name: 'Navegação principal' })).toBeVisible()
      const layout = await page.evaluate(() => {
        const bar = document.querySelector('.bottom-bar').getBoundingClientRect()
        const controls = document.querySelector('.player-controls').getBoundingClientRect()
        const nav = document.querySelector('.mobile-nav').getBoundingClientRect()
        return { bottom: bar.bottom, controlsBottom: controls.bottom, navTop: nav.top }
      })
      expect(layout.controlsBottom).toBeLessThanOrEqual(layout.navTop)
      expect(layout.bottom).toBeLessThanOrEqual(layout.navTop + 1)
    }
  } else {
    await expect(page.locator('.sidebar')).toBeVisible()
    await expect(page.getByRole('navigation', { name: 'Navegação principal' })).toBeHidden()
  }
  const metrics = await page.evaluate(() => ({ main: document.querySelector('.main-area').getBoundingClientRect().height }))
  await expectNoOverflow(page)
  expect(metrics.main).toBeGreaterThan(150)
})

test('o player mantém o usuário acessível quando o menu lateral precisa rolar', async ({ page }, testInfo) => {
  const mobile = testInfo.project.name === 'mobile'
  await page.setViewportSize(mobile ? { width: 375, height: 460 } : { width: 1440, height: 540 })
  const user = { id: 'layout-admin', name: 'Admin de teste', username: 'admin', isAdmin: true }
  await page.addInitScript(({ key, token }) => localStorage.setItem(key, token), { key: TOKEN_KEY, token: tokenFor(user.id) })
  await page.route('**/api/**', (route) => {
    const path = new URL(route.request().url()).pathname
    if (path === '/api/me') return route.fulfill({ json: user })
    if (path === '/api/home') return route.fulfill({ json: { sections: [{ title: 'Músicas', songs: [{ id: 'layout-track', title: 'Faixa de teste', duration: 30, format: 'wav' }] }] } })
    if (path === '/api/playlists') return route.fulfill({ json: Array.from({ length: 20 }, (_, i) => ({ id: String(i), name: `Playlist ${i + 1}` })) })
    return route.fulfill({ json: [] })
  })
  await stubArtwork(page)
  await stubStream(page)
  await page.goto('/')
  await page.locator('.card-play').first().click()
  const player = page.locator('.bottom-bar')
  await expect(player).toBeVisible()

  if (mobile) await page.getByRole('button', { name: 'Abrir menu' }).click()
  const sidebar = page.locator(mobile ? '.mobile-sidebar' : '.sidebar')
  const userFooter = sidebar.locator('.sidebar-footer')
  const accountButton = sidebar.getByRole('button', { name: 'Configurações' })
  await expect(userFooter).toBeInViewport({ ratio: 0.99 })
  await accountButton.click({ trial: true })
  if (!mobile) {
    const { y, height } = await userFooter.boundingBox()
    expect(y + height).toBeLessThanOrEqual((await player.boundingBox()).y)
  }

  const lastPlaylist = sidebar.getByRole('button', { name: 'Playlist 20', exact: true })
  await lastPlaylist.scrollIntoViewIfNeeded()
  await expect(lastPlaylist).toBeInViewport({ ratio: 0.99 })
  await expect(userFooter).toBeInViewport({ ratio: 0.99 })
  await accountButton.click({ trial: true })
})
