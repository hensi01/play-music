const { test, expect } = require('playwright/test')
const { readFileSync } = require('node:fs')
const { join } = require('node:path')
const { stubArtwork, stubStream } = require('./helpers')

const songs = [1, 2, 3].map((n) => ({ id: `ad-track-${n}`, title: `Faixa ${n}`, artist: 'Teste', duration: 30, format: 'wav' }))
const image = readFileSync(join(__dirname, '../../web/assets/favicon-32.png'))
const adHost = 'https://ads.nuvexaia.online'

async function setup(page, sections, frequency) {
  await page.route('**/api/**', (route) => {
    switch (new URL(route.request().url()).pathname) {
      case '/api/home': return route.fulfill({ json: { sections } })
      case '/api/recommendations': return route.fulfill({ json: { songs: [] } })
      case '/api/ads': return route.fulfill({ json: { frequency, ads: [{ name: 'Teste', embedUrl: `${adHost}/embed/test`, duration: 2 }] } })
      default: return route.fulfill({ json: [] })
    }
  })
  await stubArtwork(page)
  await stubStream(page)
  await page.route(`${adHost}/**`, (route) => {
    const headers = { 'Access-Control-Allow-Origin': '*', 'Access-Control-Allow-Headers': 'Content-Type' }
    const path = new URL(route.request().url()).pathname
    if (path === '/api/v1/ads/test') return route.fulfill({ headers, json: { id: 'test', kind: 'image', mediaUrl: `${adHost}/test.png` } })
    if (path === '/test.png') return route.fulfill({ headers, contentType: 'image/png', body: image })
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
