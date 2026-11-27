// PWA: service worker registration, manifest link and native installation prompt.

const { test, expect } = require('playwright/test')
const { trackConsole, expectClean, stubArtwork, stubStream } = require('./helpers')
const { mockActivatedPush, tokenFor } = require('./push-fixture.cjs')
const { TOKEN_KEY } = require('./client-keys')

const userId = 'activation-client'

async function mockAccount(page, activationRequired) {
  await page.addInitScript(({ key, token }) => localStorage.setItem(key, token), { key: TOKEN_KEY, token: tokenFor(userId) })
  await page.route('**/api/**', (route) => {
    const path = new URL(route.request().url()).pathname
    if (path === '/api/me') return route.fulfill({ json: { id: userId, name: 'Cliente', activationRequired: activationRequired() } })
    if (path === '/api/home') {
      const song = { id: 'tenth-song', title: 'Décima música', artist: 'Artista', duration: 30, format: 'wav' }
      return route.fulfill({ json: { sections: [{ title: 'Músicas', songs: [song] }] } })
    }
    if (path === '/api/recommendations') return route.fulfill({ json: { songs: [], artists: [], tastes: [] } })
    if (path === '/api/ads') return route.fulfill({ json: { ads: [] } })
    return route.fulfill({ json: [] })
  })
}

test.describe('PWA', () => {
  test('sw.js registra e manifest link existe', async ({ page }) => {
    const testInfo = test.info()
    const clean = trackConsole(page)
    await page.goto('/')
    const manifest = page.locator('link[rel="manifest"]')
    await expect(manifest).toHaveCount(1)
    await expect(manifest).toHaveAttribute('href', /manifest/)

    // Registration happens on window load; the controller may not be set on
    // the very first visit.
    await expect
      .poll(
        () =>
          page.evaluate(async () => {
            if (!('serviceWorker' in navigator)) return false
            const regs = await navigator.serviceWorker.getRegistrations()
            return regs.length > 0 && regs.some((r) => r.active || r.installing || r.waiting)
          }),
        { timeout: 15000 },
      )
      .toBe(true)
    expectClean(testInfo, clean)
  })

  test('instalação voluntária abre a confirmação nativa apenas ao clicar', async ({ page }) => {
    const testInfo = test.info()
    const clean = trackConsole(page)
    await page.addInitScript(() => {
      window.__nativePwaPromptCalls = 0
      window.addEventListener('load', () => setTimeout(() => {
        const event = new Event('beforeinstallprompt', { cancelable: true })
        event.prompt = () => {
          window.__nativePwaPromptCalls++
          return Promise.resolve()
        }
        event.userChoice = Promise.resolve({ outcome: 'accepted' })
        window.dispatchEvent(event)
      }, 0))
    })
    await mockAccount(page, () => false)
    await stubArtwork(page)
    await page.clock.install()
    await page.goto('/')
    const installButton = page.locator('.install-app-btn:visible').first()
    await expect(installButton).toBeVisible()
    await page.clock.runFor(1700)
    const overlay = page.locator('.pwa-overlay')
    await expect(overlay).toHaveCount(0)
    expect(await page.evaluate(() => window.__nativePwaPromptCalls)).toBe(0)
    await installButton.click()
    await expect.poll(() => page.evaluate(() => window.__nativePwaPromptCalls)).toBe(1)
    await expect(overlay).toHaveCount(0)
    expectClean(testInfo, clean)
  })

  test('a décima escuta para o player e a ativação libera o acesso', async ({ page }) => {
    let required = false
    let pushActive = false
    await mockAccount(page, () => required)
    await mockActivatedPush(page, userId)
    await stubArtwork(page)
    await stubStream(page)
    await page.route('**/api/me/listens', (route) => {
      expect(route.request().postDataJSON().songId).toBe('tenth-song')
      required = true
      return route.fulfill({ status: 204 })
    })
    await page.route('**/api/push/status', (route) => route.fulfill({ json: { active: pushActive } }))
    await page.route('**/api/push/config', (route) => route.fulfill({ json: { enabled: true, publicKey: 'AA' } }))
    await page.route('**/api/push/subscriptions', (route) => {
      pushActive = true
      return route.fulfill({ status: 201, json: {} })
    })
    await page.addInitScript(() => {
      window.addEventListener('beforeinstallprompt', (event) => event.stopImmediatePropagation())
      Object.defineProperty(navigator, 'standalone', { configurable: true, get: () => window.__testInstalled === true })
    })
    await page.goto('/')
    await expect(page.locator('.notification-gate')).toHaveCount(0)
    await page.locator('.card-play').first().click()
    await page.waitForFunction(() => window.__player?.audio.currentTime > 0)
    await page.evaluate(() => { window.__player.audio.playbackRate = 4 })
    await expect(page.getByRole('heading', { name: 'Instale o Mi Ritmo' })).toBeVisible()
    await expect.poll(() => page.evaluate(() => window.__player.audio.paused)).toBe(true)
    await expect(page.locator('.bottom-bar')).toHaveCount(0)

    await page.getByRole('button', { name: 'Instalar aplicativo' }).click()
    await expect(page.getByRole('status')).toContainText('navegador compatível')
    await page.evaluate(() => {
      window.__testInstalled = true
      document.dispatchEvent(new Event('visibilitychange'))
    })
    await expect(page.getByRole('heading', { name: 'Ative as notificações' })).toBeVisible()
    await expect(page.locator('.app-shell')).toHaveCount(0)
    await page.getByRole('button', { name: 'Ativar notificações' }).click()
    await expect(page.locator('.app-shell')).toBeVisible()
  })

  test('usuário com os dois requisitos ativos continua ouvindo na décima escuta', async ({ page }) => {
    let required = false
    await mockAccount(page, () => required)
    await mockActivatedPush(page, userId)
    await stubArtwork(page)
    await stubStream(page)
    await page.addInitScript(() => {
      Object.defineProperty(navigator, 'standalone', { configurable: true, value: true })
    })
    await page.route('**/api/push/status', (route) => route.fulfill({ json: { active: true } }))
    await page.route('**/api/me/listens', (route) => {
      required = true
      return route.fulfill({ status: 204 })
    })
    await page.goto('/')
    await page.locator('.card-play').first().click()
    await page.waitForFunction(() => window.__player?.audio.currentTime > 0)
    await page.evaluate(() => { window.__player.audio.playbackRate = 4 })
    await page.waitForResponse((response) => required && new URL(response.url()).pathname === '/api/me')
    await expect(page.locator('.notification-gate')).toHaveCount(0)
    expect(await page.evaluate(() => window.__player.audio.paused)).toBe(false)
  })

  test('bloqueio do servidor atualiza a sessão e orienta quando push é incompatível', async ({ page }) => {
    await mockAccount(page, () => false)
    await stubArtwork(page)
    await page.addInitScript(() => {
      Object.defineProperty(navigator, 'standalone', { configurable: true, value: true })
      Object.defineProperty(window, 'isSecureContext', { configurable: true, value: false })
    })
    await page.route('**/api/settings', (route) => route.fulfill({
      status: 428, json: { error: 'Ative as notificações para usar o aplicativo' },
    }))
    await page.goto('/')
    await expect(page.locator('.app-shell')).toBeVisible()
    await page.evaluate(async () => {
      const { endpoints } = await import('/api.js')
      await endpoints.settings().catch(() => undefined)
    })
    await expect(page.getByRole('heading', { name: 'Ative as notificações' })).toBeVisible()
    await expect(page.getByRole('status')).toContainText('navegador compatível')
    await expect(page.getByRole('button', { name: 'Ativar notificações' })).toBeDisabled()
    await expect(page.locator('.app-shell')).toHaveCount(0)
  })
})
