const { test, expect } = require('playwright/test')
const { readFileSync } = require('node:fs')
const { join } = require('node:path')
const { stubArtwork, stubStream } = require('./helpers')

const songs = [1, 2, 3].map((n) => ({ id: `ad-track-${n}`, title: `Faixa ${n}`, artist: 'Teste', duration: 30, format: 'wav' }))
const image = readFileSync(join(__dirname, '../../web/assets/favicon-32.png'))
const audio = readFileSync(join(__dirname, '../fixtures/silence-30s.wav'))
// Minimal 1s 16x16 H.264/AAC MP4 so Chromium decodes a real video frame locally.
const video = Buffer.from(
  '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AAQAAAAEAAAABAAAAAQAAABkc3RjbwAAAAAAAAAVAAAK7AAACxkAAAspAAALOQAAC08AAAthAAALcQAAC4EAAAulAAALtQAAC8UAAAvbAAAL7QAAC/0AAAwfAAAMMQAADEEAAAxRAAAMZwAADHkAAAyVAAAAGnNncGQBAAAAcm9sbAAAAAIAAAAB//8AAAAcc2JncAAAAAByb2xsAAAAAQAAABcAAAABAAAAYnVkdGEAAABabWV0YQAAAAAAAAAhaGRscgAAAAAAAAAAbWRpcmFwcGwAAAAAAAAAAAAAAAAtaWxzdAAAACWpdG9vAAAAHWRhdGEAAAABAAAAAExhdmY2My4xNi4xMDAAAAAIZnJlZQAABIdtZGF0AAACrgYF//+q3EXpvebZSLeWLNgg2SPu73gyNjQgLSBjb3JlIDE2NSByMzIyMyAwNDgwY2IwIC0gSC4yNjQvTVBFRy00IEFWQyBjb2RlYyAtIENvcHlsZWZ0IDIwMDMtMjAyNSAtIGh0dHA6Ly93d3cudmlkZW9sYW4ub3JnL3gyNjQuaHRtbCAtIG9wdGlvbnM6IGNhYmFjPTEgcmVmPTMgZGVibG9jaz0xOjA6MCBhbmFseXNlPTB4MzoweDExMyBtZT1oZXggc3VibWU9NyBwc3k9MSBwc3lfcmQ9MS4wMDowLjAwIG1peGVkX3JlZj0xIG1lX3JhbmdlPTE2IGNocm9tYV9tZT0xIHRyZWxsaXM9MSA4eDhkY3Q9MSBjcW09MCBkZWFkem9uZT0yMSwxMSBmYXN0X3Bza2lwPTEgY2hyb21hX3FwX29mZnNldD0tMiB0aHJlYWRzPTEgbG9va2FoZWFkX3RocmVhZHM9MSBzbGljZWRfdGhyZWFkcz0wIG5yPTAgZGVjaW1hdGU9MSBpbnRlcmxhY2VkPTAgYmx1cmF5X2NvbXBhdD0wIGNvbnN0cmFpbmVkX2ludHJhPTAgYmZyYW1lcz0zIGJfcHlyYW1pZD0yIGJfYWRhcHQ9MSBiX2JpYXM9MCBkaXJlY3Q9MSB3ZWlnaHRiPTEgb3Blbl9nb3A9MCB3ZWlnaHRwPTIga2V5aW50PTI1MCBrZXlpbnRfbWluPTI1IHNjZW5lY3V0PTQwIGludHJhX3JlZnJlc2g9MCByY19sb29rYWhlYWQ9NDAgcmM9Y3JmIG1idHJlZT0xIGNyZj0yMy4wIHFjb21wPTAuNjAgcXBtaW49MCBxcG1heD02OSBxcHN0ZXA9NCBpcF9yYXRpbz0xLjQwIGFxPTE6MS4wMACAAAAAFGWIhAA7//7jq/gU0a+hz2HMTbJT3gIATGF2YzYzLjI0LjEwMAAAAEAOAAAACEGaJGxDv/7gAAAACEGeQniF/8GBAAAgBwAAAAgBnmF0Qr/EgAAAIAcAAAAIAZ5jakK/xIEAACAHAAAADkGaaEmoQWiZTAh3//7hAAAgBwAAAApBnoZFESwv/8GBAAAgBwAAAAgBnqV0Qr/EgQAAIAcAAAAIAZ6nakK/xIAAACAHAAAADkGarEmoQWyZTAh3//7gAAAACkGeykUVLC//wYEAACAHAAAACAGe6XRCv8SAAAAgBwAAAAgBnutqQr/EgAAAIAcAAAAOQZrwSahBbJlMCG///uEAACAHAAAACkGfDkUVLC//wYEAACAHAAAACAGfLXRCv8SBAAAgBwAAAAgBny9qQr/EgAAAAA5BmzRJqEFsmUwIZ//+4AAAIAcAAAAKQZ9SRRUsL//BgQAAIAcAAAAIAZ9xdEK/xIAAACAHAAAACAGfc2pCv8SAAAAgBwAAAA5Bm3hJqEFsmUwIV//+wQAAIAcAAAAKQZ+WRRUsL//BgAAAIAcAAAAIAZ+1dEK/xIEAAAAIAZ+3akK/xIEAACAHAAAgBwAAIAc=',
  'base64',
)
const adHost = 'https://ads.nuvexaia.online'

async function setup(page, sections, frequency, { kind = 'image', duration = 2, ads, events } = {}) {
  const media = {
    image: { path: '/test.png', contentType: 'image/png', body: image },
    video: { path: '/test.mp4', contentType: 'video/mp4', body: video },
    audio: { path: '/test.wav', contentType: 'audio/wav', body: audio },
  }[kind]
  // `ads` overrides the single default creative and `events` collects the local
  // impression/click mirror (POST /api/ads/events) so a test can assert it.
  const creatives = ads || [{ name: 'Teste', embedUrl: `${adHost}/embed/test`, duration }]
  await page.route('**/api/**', (route) => {
    const path = new URL(route.request().url()).pathname
    switch (path) {
      case '/api/home': return route.fulfill({ json: { sections } })
      case '/api/recommendations': return route.fulfill({ json: { songs: [] } })
      case '/api/ads': return route.fulfill({ json: { frequency, ads: frequency > 0 ? creatives : [] } })
      case '/api/ads/events':
        if (events) events.push(route.request().postDataJSON())
        return route.fulfill({ status: 204 })
      default: return route.fulfill({ json: [] })
    }
  })
  await stubArtwork(page)
  await stubStream(page)
  await page.route(`${adHost}/**`, (route) => {
    const headers = { 'Access-Control-Allow-Origin': '*', 'Access-Control-Allow-Headers': 'Content-Type' }
    const path = new URL(route.request().url()).pathname
    // Any /api/v1/ads/<id> resolves to the fixture media, so a two-creative
    // rotation can point at /embed/test and /embed/test-2.
    const ad = /^\/api\/v1\/ads\/([\w-]+)$/.exec(path)
    if (ad) return route.fulfill({ headers, json: { id: ad[1], kind, mediaUrl: `${adHost}${media.path}` } })
    if (path === media.path) return route.fulfill({ headers, contentType: media.contentType, body: media.body })
    return route.fulfill({ headers, status: 204 })
  })
  await page.goto('/')
  await page.locator('.card-play').first().click()
}

function currentTrack(page) {
  return page.evaluate(() => window.__player.getState().current?.id)
}

function finishTrack(page) {
  return page.evaluate(() => window.__player.audio.dispatchEvent(new Event('ended')))
}

test('um avanço manual e um encerramento automático respeitam a frequência de anúncios', async ({ page }) => {
  await setup(page, [{ title: 'Fila de teste', songs }], 2)
  await page.getByRole('button', { name: 'Próxima', exact: true }).click()
  await expect.poll(() => currentTrack(page)).toBe(songs[1].id)
  await expect(page.locator('.ad-overlay')).toHaveCount(0)

  await finishTrack(page)
  await expect(page.locator('.ad-overlay img')).toBeVisible()
  expect(await currentTrack(page)).toBe(songs[1].id)
  await expect.poll(() => currentTrack(page)).toBe(songs[2].id)
})

test('uma faixa avulsa conta para o anúncio antes da próxima seleção', async ({ page }) => {
  await setup(page, songs.slice(0, 2).map((song) => ({ title: song.title, songs: [song] })), 1)
  await finishTrack(page)
  await expect.poll(() => page.evaluate(() => window.__player.getState().playing)).toBe(false)
  await expect(page.locator('.ad-overlay')).toHaveCount(0)

  await page.locator('.card-play').nth(1).click()
  await expect(page.locator('.ad-overlay img')).toBeVisible()
  expect(await currentTrack(page)).toBe(songs[0].id)
  await expect.poll(() => currentTrack(page)).toBe(songs[1].id)
})

test('anúncio em vídeo aplica atributos inline e fica visível após o primeiro quadro', async ({ page }) => {
  await setup(page, [{ title: 'Fila de teste', songs }], 1, { kind: 'video', duration: 2 })
  await page.getByRole('button', { name: 'Próxima', exact: true }).click()

  const overlay = page.locator('.ad-overlay')
  const videoEl = overlay.locator('video')
  await expect(overlay).toHaveAttribute('data-ad-state', 'ready')
  await expect(videoEl).toBeVisible()
  await expect(videoEl).toHaveAttribute('playsinline', '')
  await expect(videoEl).toHaveAttribute('webkit-playsinline', '')
  await expect(videoEl).toHaveCSS('opacity', '1')
  const box = await videoEl.boundingBox()
  expect(box.width).toBeGreaterThan(0)
  expect(box.height).toBeGreaterThan(0)
  await expect.poll(() => currentTrack(page)).toBe(songs[1].id)
})

test('anúncio em áudio exibe rótulo visível na tela', async ({ page }) => {
  await setup(page, [{ title: 'Fila de teste', songs }], 1, { kind: 'audio', duration: 2 })
  await page.getByRole('button', { name: 'Próxima', exact: true }).click()

  const overlay = page.locator('.ad-overlay')
  await expect(overlay).toHaveAttribute('data-ad-state', 'ready')
  await expect(overlay.locator('.ad-audio-label')).toHaveText('Teste')
  await expect(overlay.locator('.ad-audio-label')).toBeVisible()
  await expect.poll(() => currentTrack(page)).toBe(songs[1].id)
})

// frequency 0 is the server's "never configured" value. It must never be read
// as the old implicit "one ad per song".
test('frequência zero não interrompe a reprodução', async ({ page }) => {
  await setup(page, [{ title: 'Fila de teste', songs }], 0)
  await page.getByRole('button', { name: 'Próxima', exact: true }).click()
  await expect.poll(() => currentTrack(page)).toBe(songs[1].id)
  await finishTrack(page)
  await expect(page.locator('.ad-overlay')).toHaveCount(0)
  await expect.poll(() => currentTrack(page)).toBe(songs[2].id)
})

// A configuration that cannot be read used to trap the listener behind a retry
// gate. The gate must open and playback must continue.
test('falha ao carregar a configuração não trava a reprodução', async ({ page }) => {
  await page.route('**/api/**', (route) => {
    const path = new URL(route.request().url()).pathname
    if (path === '/api/home') return route.fulfill({ json: { sections: [{ title: 'Fila de teste', songs }] } })
    if (path === '/api/recommendations') return route.fulfill({ json: { songs: [] } })
    if (path === '/api/ads') return route.fulfill({ status: 500, json: { error: 'offline' } })
    return route.fulfill({ json: [] })
  })
  await stubArtwork(page)
  await stubStream(page)
  await page.goto('/')
  await page.locator('.card-play').first().click()
  await page.getByRole('button', { name: 'Próxima', exact: true }).click()

  // The next song starts even though /api/ads failed.
  await expect.poll(() => currentTrack(page)).toBe(songs[1].id)
  await expect(page.locator('.ad-overlay')).toHaveCount(0)
  await expect(page.locator('.player-notice')).toBeVisible()
})

// The overlay must always offer a way out after a few seconds: a full-screen
// ad with no skip control is an accessibility trap.
test('o anúncio pode ser pulado depois de alguns segundos', async ({ page }) => {
  await setup(page, [{ title: 'Fila de teste', songs }], 1, { kind: 'image', duration: 60 })
  await page.getByRole('button', { name: 'Próxima', exact: true }).click()

  const overlay = page.locator('.ad-overlay')
  const skip = overlay.locator('.ad-skip')
  await expect(overlay).toHaveAttribute('data-ad-state', 'ready')
  // AD_SKIP_AFTER is 5 s, so the control appears on its own; the assertion waits
  // past the default timeout instead of racing the countdown.
  await expect(skip).toBeVisible({ timeout: 15_000 })
  await expect(skip).toHaveText(/Pular/)
  await skip.click()
  await expect(overlay).toHaveCount(0)
  await expect.poll(() => currentTrack(page)).toBe(songs[1].id)
})

// An image never reports a media length, so the configured duration rules; a
// video shorter than it must end with the file, not freeze on the last frame.
test('vídeo curto termina quando o arquivo termina', async ({ page }) => {
  await setup(page, [{ title: 'Fila de teste', songs }], 1, { kind: 'video', duration: 30 })
  await page.getByRole('button', { name: 'Próxima', exact: true }).click()
  await expect(page.locator('.ad-overlay')).toHaveAttribute('data-ad-state', 'ready')
  // The 1s fixture ends well before the configured 30s.
  await expect.poll(() => currentTrack(page), { timeout: 15_000 }).toBe(songs[1].id)
  await expect(page.locator('.ad-overlay')).toHaveCount(0)
})

// The local counter is what the admin panel shows. It must be written once per
// playback (the server dedupes on instanceId) and carry the creative id.
test('a impressão do anúncio é espelhada no contador local', async ({ page }) => {
  const events = []
  await setup(page, [{ title: 'Fila de teste', songs }], 1, { events })
  await page.getByRole('button', { name: 'Próxima', exact: true }).click()
  await expect.poll(() => currentTrack(page)).toBe(songs[1].id)

  const impressions = events.filter((e) => e.type === 'impression')
  expect(impressions).toHaveLength(1)
  expect(impressions[0].adId).toBe('test')
  // The same instance id the partner received: that is what dedupes a retry.
  expect(impressions[0].instanceId).toBeTruthy()
  expect(events.filter((e) => e.type === 'click')).toHaveLength(0)
})

// A direct image is its own creative: the overlay must not ask the partner for
// a media record, and the local mirror counts under the id the server derived
// from the file address.
test('uma imagem direta dispensa o player do parceiro e conta localmente', async ({ page }) => {
  const events = []
  const ads = [{ name: 'Banner', kind: 'image', id: 'img-0123456789abcdef', embedUrl: `${adHost}/test.png`, duration: 2 }]
  await setup(page, [{ title: 'Fila de teste', songs }], 1, { ads, events })
  const lookups = []
  await page.route(`${adHost}/api/v1/ads/*`, (route) => {
    lookups.push(route.request().url())
    return route.fulfill({ status: 500, json: { error: 'unexpected lookup' } })
  })
  await page.getByRole('button', { name: 'Próxima', exact: true }).click()

  await expect(page.locator('.ad-overlay img')).toBeVisible()
  await expect.poll(() => currentTrack(page)).toBe(songs[1].id)
  expect(lookups).toHaveLength(0)
  const impressions = events.filter((e) => e.type === 'impression')
  expect(impressions).toHaveLength(1)
  expect(impressions[0].adId).toBe('img-0123456789abcdef')
})

// Two active creatives must alternate, not repeat the first one forever.
test('dois anúncios se alternam entre as reproduções', async ({ page }) => {
  const ads = [
    { name: 'Primeiro', embedUrl: `${adHost}/embed/test`, duration: 2 },
    { name: 'Segundo', embedUrl: `${adHost}/embed/test-2`, duration: 2 },
  ]
  const served = []
  await setup(page, [{ title: 'Fila de teste', songs }], 1, { ads })
  // Record which creative the overlay actually fetched, in order.
  await page.route(`${adHost}/api/v1/ads/*`, (route) => {
    served.push(route.request().url().split('/').pop())
    return route.fulfill({
      headers: { 'Access-Control-Allow-Origin': '*' },
      json: { id: route.request().url().split('/').pop(), kind: 'image', mediaUrl: `${adHost}/test.png` },
    })
  })
  await page.getByRole('button', { name: 'Próxima', exact: true }).click()
  await expect.poll(() => currentTrack(page)).toBe(songs[1].id)
  await page.getByRole('button', { name: 'Próxima', exact: true }).click()
  await expect.poll(() => currentTrack(page)).toBe(songs[2].id)
  expect(served).toEqual(['test', 'test-2'])
})

// The gate must be visible while the configuration loads: the music stops, so
// the listener needs to see why.
test('o portão de anúncio aparece enquanto a configuração carrega', async ({ page }) => {
  let release
  const held = new Promise((resolve) => { release = resolve })
  await page.route('**/api/**', async (route) => {
    const path = new URL(route.request().url()).pathname
    if (path === '/api/home') return route.fulfill({ json: { sections: [{ title: 'Fila de teste', songs }] } })
    if (path === '/api/recommendations') return route.fulfill({ json: { songs: [] } })
    if (path === '/api/ads') { await held; return route.fulfill({ json: { frequency: 0, ads: [] } }) }
    return route.fulfill({ json: [] })
  })
  await stubArtwork(page)
  await stubStream(page)
  await page.goto('/')
  await page.locator('.card-play').first().click()
  await page.getByRole('button', { name: 'Próxima', exact: true }).click()

  const gate = page.locator('.ad-overlay.ad-gate')
  await expect(gate).toBeVisible()
  await expect(gate).toHaveAttribute('aria-busy', 'true')
  await expect(gate.locator('[role="status"]')).toHaveText('Preparando próxima música…')
  release()
  await expect(gate).toHaveCount(0)
  await expect.poll(() => currentTrack(page)).toBe(songs[1].id)
})

// The interface language comes from <html lang>; /mx and /co are Spanish. The
// ad vocabulary must follow it instead of staying Portuguese-only.
test('o portão de anúncio fala espanhol em /mx', async ({ page }) => {
  let release
  const held = new Promise((resolve) => { release = resolve })
  await page.route('**/api/**', async (route) => {
    const path = new URL(route.request().url()).pathname
    if (path === '/api/home') return route.fulfill({ json: { sections: [{ title: 'Fila de prueba', songs }] } })
    if (path === '/api/recommendations') return route.fulfill({ json: { songs: [] } })
    if (path === '/api/ads') { await held; return route.fulfill({ json: { frequency: 0, ads: [] } }) }
    return route.fulfill({ json: [] })
  })
  await stubArtwork(page)
  await stubStream(page)
  await page.goto('/mx')
  await expect(page.locator('html')).toHaveAttribute('lang', 'es')
  await page.locator('.card-play').first().click()
  await page.getByRole('button', { name: 'Siguiente', exact: true }).click()

  const gate = page.locator('.ad-overlay.ad-gate')
  await expect(gate.locator('[role="status"]')).toHaveText('Preparando la próxima canción…')
  release()
  await expect(gate).toHaveCount(0)
  await expect.poll(() => currentTrack(page)).toBe(songs[1].id)
})

// The gate must not be left open by an ad that fails: the skip control is the
// listener's guaranteed way out of a full-screen overlay.
test('anúncio quebrado oferece saída imediata', async ({ page }) => {
  await page.route('**/api/**', (route) => {
    const path = new URL(route.request().url()).pathname
    if (path === '/api/home') return route.fulfill({ json: { sections: [{ title: 'Fila de teste', songs }] } })
    if (path === '/api/recommendations') return route.fulfill({ json: { songs: [] } })
    if (path === '/api/ads') return route.fulfill({ json: { frequency: 1, ads: [{ name: 'Quebrado', embedUrl: `${adHost}/embed/broken`, duration: 30 }] } })
    return route.fulfill({ json: [] })
  })
  await stubArtwork(page)
  await stubStream(page)
  await page.route(`${adHost}/**`, (route) => route.fulfill({
    headers: { 'Access-Control-Allow-Origin': '*' },
    status: 500,
    json: { error: 'down' },
  }))
  await page.goto('/')
  await page.locator('.card-play').first().click()
  await page.getByRole('button', { name: 'Próxima', exact: true }).click()

  const overlay = page.locator('.ad-overlay')
  await expect(overlay).toHaveAttribute('data-ad-state', 'error')
  // The error state still offers the retry, and the skip is visible right away.
  await expect(overlay.locator('.btn-primary')).toBeVisible()
  const skip = overlay.locator('.ad-skip')
  await expect(skip).toBeVisible()
  await skip.click()
  await expect(overlay).toHaveCount(0)
  await expect.poll(() => currentTrack(page)).toBe(songs[1].id)
})
