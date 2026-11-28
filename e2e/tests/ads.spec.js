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

async function setup(page, sections, frequency, { kind = 'image', duration = 2 } = {}) {
  const media = {
    image: { path: '/test.png', contentType: 'image/png', body: image },
    video: { path: '/test.mp4', contentType: 'video/mp4', body: video },
    audio: { path: '/test.wav', contentType: 'audio/wav', body: audio },
  }[kind]
  await page.route('**/api/**', (route) => {
    switch (new URL(route.request().url()).pathname) {
      case '/api/home': return route.fulfill({ json: { sections } })
      case '/api/recommendations': return route.fulfill({ json: { songs: [] } })
      case '/api/ads': return route.fulfill({ json: { frequency, ads: [{ name: 'Teste', embedUrl: `${adHost}/embed/test`, duration }] } })
      default: return route.fulfill({ json: [] })
    }
  })
  await stubArtwork(page)
  await stubStream(page)
  await page.route(`${adHost}/**`, (route) => {
    const headers = { 'Access-Control-Allow-Origin': '*', 'Access-Control-Allow-Headers': 'Content-Type' }
    const path = new URL(route.request().url()).pathname
    if (path === '/api/v1/ads/test') return route.fulfill({ headers, json: { id: 'test', kind, mediaUrl: `${adHost}${media.path}` } })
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
