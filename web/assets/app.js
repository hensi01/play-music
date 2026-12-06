import { api, endpoints, artworkUrl, getToken, setToken, readAppConfig, applyPhoneMask, bindPhoneMask, phoneMask, formatPhoneDisplay, isValidPhoneForCountry, COUNTRIES, resolveCountrySlug, detectCountryFromPhone, getGuestCountry, setGuestCountry, getAppMode, getHostCountry, getCountryUrls, tokenUserId, tokenExpiry, isChatGPTBrowser, TOKEN_KEY, RERENDER_EVENT, UNAUTHORIZED_EVENT, PLAYLISTS_CHANGED_EVENT, decodeBase64URL } from './api.js'
import { el } from './dom.js'
import { fmtDuration, fmtDurationLong, pluralize } from './format.js'
import * as player from './player.js'
// admin.js is imported with the build version so the service worker (which
// caches by URL) never serves a stale copy after a redeploy.
const { renderAdmin, clearPendingAPIKey } = await import(`./admin.js?v=${readAppConfig().version}`)

const root = document.getElementById('app')

function greeting() {
  const h = new Date().getHours()
  if (h < 6) return 'Boa madrugada'
  if (h < 12) return 'Bom dia'
  if (h < 18) return 'Boa tarde'
  return 'Boa noite'
}

function spinner(text = 'Carregando…') {
  return el('div', { class: 'spinner-wrap' }, el('div', { class: 'spinner' }), text)
}

function emptyState(msg, hint) {
  return el('div', { class: 'empty-state' }, el('p', {}, msg), hint ? el('p', {}, hint) : null)
}

// renderError replaces the page content with the failure message. Every page
// renderer reports through it, so a failed fetch looks the same everywhere.
function renderError(container, err) {
  container.innerHTML = ''
  container.append(emptyState(err.message))
}

let toastTimer
let toastEl = null
function showToast(message) {
  if (!toastEl) {
    toastEl = el('div', { class: 'app-toast', role: 'status', 'aria-live': 'polite' })
    document.body.append(toastEl)
  }
  toastEl.textContent = message
  toastEl.classList.add('visible')
  window.clearTimeout(toastTimer)
  toastTimer = window.setTimeout(() => toastEl.classList.remove('visible'), 2200)
}

const icons = {
  bell: '<svg width="22" height="22" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M18 8a6 6 0 0 0-12 0c0 7-3 7-3 9h18c0-2-3-2-3-9"/><path d="M10 20a2 2 0 0 0 4 0"/></svg>',
  home: '<svg width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="m3 9 9-7 9 7v11a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2z"/><polyline points="9 22 9 12 15 12 15 22"/></svg>',
  search: '<svg width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><circle cx="11" cy="11" r="8"/><path d="m21 21-4.3-4.3"/></svg>',
  library: '<svg width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="m16 6 4 14"/><path d="M12 6v14"/><path d="M8 8v12"/><path d="M4 4v16"/></svg>',
  heart: '<svg width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M19 14c1.49-1.46 3-3.21 3-5.5A5.5 5.5 0 0 0 16.5 3c-1.76 0-3 .5-4.5 2-1.5-1.5-2.74-2-4.5-2A5.5 5.5 0 0 0 2 8.5c0 2.3 1.5 4.05 3 5.5l7 7Z"/></svg>',
  link: '<svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M10 13a5 5 0 0 0 7.1 0l3-3a5 5 0 0 0-7.1-7.1l-1.7 1.7"/><path d="M14 11a5 5 0 0 0-7.1 0l-3 3a5 5 0 0 0 7.1 7.1l1.7-1.7"/></svg>',
  download: '<svg width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M12 3v12m-5-5 5 5 5-5M4 17v3h16v-3"/></svg>',
  clock: '<svg width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><circle cx="12" cy="12" r="10"/><polyline points="12 6 12 12 16 14"/></svg>',
  music: '<svg width="26" height="26" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M9 18V5l12-2v13"/><circle cx="6" cy="18" r="3"/><circle cx="18" cy="16" r="3"/></svg>',
  settings: '<svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M12.22 2h-.44a2 2 0 0 0-2 2v.18a2 2 0 0 1-1 1.73l-.43.25a2 2 0 0 1-2 0l-.15-.08a2 2 0 0 0-2.73.73l-.22.38a2 2 0 0 0 .73 2.73l.15.1a2 2 0 0 1 1 1.72v.51a2 2 0 0 1-1 1.74l-.15.09a2 2 0 0 0-.73 2.73l.22.38a2 2 0 0 0 2.73.73l.15-.08a2 2 0 0 1 2 0l.43.25a2 2 0 0 1 1 1.73V20a2 2 0 0 0 2 2h.44a2 2 0 0 0 2-2v-.18a2 2 0 0 1 1-1.73l.43-.25a2 2 0 0 1 2 0l.15.08a2 2 0 0 0 2.73-.73l.22-.39a2 2 0 0 0-.73-2.73l-.15-.08a2 2 0 0 1-1-1.74v-.5a2 2 0 0 1 1-1.74l.15-.09a2 2 0 0 0 .73-2.73l-.22-.38a2 2 0 0 0-2.73-.73l-.15.08a2 2 0 0 1-2 0l-.43-.25a2 2 0 0 1-1-1.73V4a2 2 0 0 0-2-2z"/><circle cx="12" cy="12" r="3"/></svg>',
  logout: '<svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M9 21H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h4"/><polyline points="16 17 21 12 16 7"/><line x1="21" x2="9" y1="12" y2="12"/></svg>',
  list: '<svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M8 6h13"/><path d="M8 12h13"/><path d="M8 18h13"/><path d="M3 6h.01"/><path d="M3 12h.01"/><path d="M3 18h.01"/></svg>',
  play: '<svg width="20" height="20" viewBox="0 0 24 24" fill="currentColor"><polygon points="6 3 20 12 6 21 6 3"/></svg>',
  pause: '<svg width="20" height="20" viewBox="0 0 24 24" fill="currentColor"><rect x="6" y="4" width="4" height="16" rx="1"/><rect x="14" y="4" width="4" height="16" rx="1"/></svg>',
  playSmall: '<svg width="16" height="16" viewBox="0 0 24 24" fill="currentColor"><polygon points="6 3 20 12 6 21 6 3"/></svg>',
  prev: '<svg width="20" height="20" viewBox="0 0 24 24" fill="currentColor"><polygon points="19 20 9 12 19 4 19 20"/><rect x="5" y="4" width="2.5" height="16" rx="1"/></svg>',
  next: '<svg width="20" height="20" viewBox="0 0 24 24" fill="currentColor"><polygon points="5 4 15 12 5 20 5 4"/><rect x="16.5" y="4" width="2.5" height="16" rx="1"/></svg>',
  rewind5: '<svg width="18" height="18" viewBox="0 0 24 24" fill="currentColor"><path d="M11.99 2C7.5 2 3.85 4.86 2.55 8.86H5.1c.98-2.68 3.57-4.61 6.55-4.61 3.87 0 7 3.13 7 7s-3.13 7-7 7c-2.98 0-5.57-1.93-6.55-4.61H2.55C3.85 19.14 7.5 22 11.99 22c5.52 0 10-4.48 10-10s-4.48-10-10-10z"/><text x="12" y="15.5" font-size="11" font-weight="700" text-anchor="middle" fill="currentColor" stroke="none">5</text></svg>',
  forward5: '<svg width="18" height="18" viewBox="0 0 24 24" fill="currentColor"><g transform="scale(-1,1) translate(-24,0)"><path d="M11.99 2C7.5 2 3.85 4.86 2.55 8.86H5.1c.98-2.68 3.57-4.61 6.55-4.61 3.87 0 7 3.13 7 7s-3.13 7-7 7c-2.98 0-5.57-1.93-6.55-4.61H2.55C3.85 19.14 7.5 22 11.99 22c5.52 0 10-4.48 10-10s-4.48-10-10-10z"/><text x="12" y="15.5" font-size="11" font-weight="700" text-anchor="middle" fill="currentColor" stroke="none">5</text></g></svg>',
  shuffle: '<svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M2 18h1.4c1.3 0 2.5-.6 3.3-1.7l6.1-8.6c.8-1.1 2-1.7 3.3-1.7H22"/><path d="m18 2 4 4-4 4"/><path d="M2 6h1.9c1.5 0 2.9.9 3.6 2.2"/><path d="M22 18h-5.9c-1.3 0-2.6-.7-3.3-1.8l-.5-.8"/><path d="m18 14 4 4-4 4"/></svg>',
  repeat: '<svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="m17 2 4 4-4 4"/><path d="M3 11v-1a4 4 0 0 1 4-4h14"/><path d="m7 22-4-4 4-4"/><path d="M21 13v1a4 4 0 0 1-4 4H3"/></svg>',
  volume: '<svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><polygon points="11 5 6 9 2 9 2 15 6 15 11 19 11 5"/><path d="M15.54 8.46a5 5 0 0 1 0 7.07"/><path d="M19.07 4.93a10 10 0 0 1 0 14.14"/></svg>',
  volumeX: '<svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><polygon points="11 5 6 9 2 9 2 15 6 15 11 19 11 5"/><line x1="22" x2="16" y1="9" y2="15"/><line x1="16" x2="22" y1="9" y2="15"/></svg>',
  max: '<svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M8 3H5a2 2 0 0 0-2 2v3"/><path d="M21 8V5a2 2 0 0 0-2-2h-3"/><path d="M3 16v3a2 2 0 0 0 2 2h3"/><path d="M16 21h3a2 2 0 0 0 2-2v-3"/></svg>',
  chevronDown: '<svg width="26" height="26" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="m6 9 6 6 6-6"/></svg>',
  arrowLeft: '<svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="m12 19-7-7 7-7"/><path d="M19 12H5"/></svg>',
  trash: '<svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M3 6h18"/><path d="M19 6v14c0 1-1 2-2 2H7c-1 0-2-1-2-2V6"/><path d="M8 6V4c0-1 1-2 2-2h4c1 0 2 1 2 2v2"/></svg>',
  plus: '<svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M5 12h14"/><path d="M12 5v14"/></svg>',
  menu: '<svg width="22" height="22" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><line x1="4" x2="20" y1="12" y2="12"/><line x1="4" x2="20" y1="6" y2="6"/><line x1="4" x2="20" y1="18" y2="18"/></svg>',
  x: '<svg width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M18 6 6 18"/><path d="m6 6 12 12"/></svg>',
}

function icon(name) {
  const wrap = document.createElement('span')
  wrap.innerHTML = icons[name] || ''
  const node = wrap.firstChild
  if (node) node.dataset.icon = name
  return node
}

let auth = { user: null, loading: true }
let notificationGate = { userId: null, status: 'optional' }
let notificationGateSeq = 0

let leavingLoginPath = false
let sessionEpoch = 0
function setAuth(patch) {
  const previousId = auth.user?.id || null
  const nextId = Object.hasOwn(patch, 'user') ? (patch.user?.id || null) : previousId
  if (previousId !== nextId) {
    clearPendingAPIKey()
    window.__pmPlatform.dismissInstall?.()
    sessionEpoch++
    playlistsCache = []
    libData = null
    libLoading = false
    searchSeq++
    searchResults = null
    searchQuery = ''
    player.clearSession()
  }
  if (Object.hasOwn(patch, 'user') && patch.user) {
    guestLoginOpen = false
  }
  auth = { ...auth, ...patch }
  if (previousId !== nextId) { notificationGateSeq++; notificationGate = { userId: nextId, status: 'optional' } }
  render()
  if (previousId !== nextId && nextId && !leavingLoginPath) {
    const epoch = sessionEpoch
    void loadPlaylists()
    void reconcilePushSubscription(nextId).finally(() => {
      if (sessionEpoch === epoch) void refreshPushStatus(nextId)
    })
  }
}

window.addEventListener('storage', (event) => {
  if ((event.key !== TOKEN_KEY && event.key !== null) || !auth.user) return
  if (tokenUserId() === auth.user.id) return
  setAuth({ user: null, loading: false })
})

async function refreshAuth() {
  const token = getToken()
  if (!token) {
    setAuth({ loading: false, user: null })
    return
  }
  const exp = tokenExpiry(token)
  if (exp !== null && exp <= Date.now()) {
    setToken(null)
    setAuth({ user: null, loading: false })
    return
  }
  try {
    const user = await endpoints.me()
    setAuth({ user, loading: false })
  } catch {
    setAuth({ user: null, loading: false })
  }
}

async function doLogin(mode, credential, password, country = 'br') {
  const body = mode === 'client' ? { phone: credential, country } : { username: credential, password }
  const endpoint = mode === 'admin' ? '/auth/admin/login' : '/auth/login'
  const res = await api.fetch(endpoint, {
    method: 'POST',
    anonymous: true,
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(body),
  })
  const { token, ...user } = res
  setToken(token)
  setAuth({ user, loading: false })
}

function doLogout() {
  draftPhone = ''
  guestLoginOpen = false
  setToken(null)
  setAuth({ user: null })
  if (getAppMode() === 'main') {
    window.location.assign('/admin/login')
    return
  }
  navigate('/')
}

window.addEventListener(UNAUTHORIZED_EVENT, () => {
  if (auth.user) setAuth({ user: null })
})

function parseHash() {
  const raw = window.location.hash.replace(/^#/, '')
  // Canonical pages are real paths (/br/album/<id>) so search engines and AI
  // crawlers get server-rendered content. When the address bar carries one and
  // there is no hash yet, derive the in-app route from the path; after the
  // first in-app navigation the hash takes over.
  if (!raw) return { path: routePathFromLocation(), params: new URLSearchParams(window.location.search) }
  const [pathPart, queryPart] = raw.split('?')
  const params = new URLSearchParams(queryPart || '')
  return { path: pathPart || '/', params }
}

const CANONICAL_KINDS = new Set(['song', 'album', 'artist', 'category'])

// canonicalDetailPattern matches a server-rendered detail path. It is the only
// shape of URL where leaving the page must rewrite the address bar.
const canonicalDetailPattern = /^\/[a-zA-Z]{2}\/(song|album|artist|category)\/[^/]+\/?$/
const hostDetailPattern = /^\/(song|album|artist|category)\/[^/]+\/?$/

function isCanonicalDetailPath(pathname) {
  return (getHostCountry() ? hostDetailPattern : canonicalDetailPattern).test(pathname)
}

function homePathForCountry() {
  if (getHostCountry()) return '/'
  const country = COUNTRIES[selectedCountry] ? selectedCountry : 'br'
  return `/${country}`
}

// canonicalPathFor returns the public path of a detail route, or null for a
// browser-only route. Detail pages are real URLs (/br/song/<id> in legacy mode,
// /song/<id> on country subdomains) so a shared or refreshed link gets the
// server-rendered head; the app keeps them in the address bar without reloading.
function canonicalPathFor(to) {
  const match = String(to || '').match(/^\/(song|album|artist|category)\/([^/?#]+)(\?[^#]*)?$/)
  if (!match) return null
  if (getHostCountry()) {
    return `/${match[1]}/${match[2]}${match[3] || ''}`
  }
  const country = COUNTRIES[selectedCountry] ? selectedCountry : 'br'
  return `/${country}/${match[1]}/${match[2]}${match[3] || ''}`
}

// routePathFromLocation maps a public path to the equivalent hash route.
// /mx/album/<id> -> /album/<id>; /br -> /; anything else -> /.
function routePathFromLocation() {
  let segments = String(window.location.pathname || '').split('/').filter(Boolean)
  if (segments.length && resolveCountrySlug(segments[0])) segments = segments.slice(1)
  if (segments.length === 2 && CANONICAL_KINDS.has(segments[0]) && segments[1]) {
    return `/${segments[0]}/${segments[1]}`
  }
  return '/'
}

// setDocumentTitle keeps the tab title in step with the server-rendered head
// after an in-app navigation. The crawler-facing <title> is always the one the
// server sent with the URL; this only stops the tab from going stale.
function setDocumentTitle(title) {
  const base = 'Mi Ritmo'
  if (!title) {
    if (getAppMode() === 'main') {
      document.title = `${base} — Escolha seu país`
      return
    }
    const country = COUNTRIES[selectedCountry] || COUNTRIES.br
    if (country.lang === 'es') {
      document.title = `${base} — música por categorías en ${country.name}`
      return
    }
    document.title = `${base} — player de música por categorias`
    return
  }
  document.title = `${title} | ${base}`
}

function navigate(to) {
  const canonical = canonicalPathFor(to)
  if (canonical) {
    // Real path, no reload: playback keeps running and the address bar holds
    // the URL the server rendered and a crawler indexed.
    window.history.pushState({}, '', canonical)
    render()
    return
  }
  // Leaving a server-rendered detail page for a browser-only route: collapse
  // the path back to the catalogue root so the address bar (and a refreshed
  // page) land on the canonical home instead of a detail path with a hash. The
  // detail's own query (?from=...) belongs to that page, so it is dropped too.
  if (isCanonicalDetailPath(window.location.pathname)) {
    window.history.replaceState({}, '', homePathForCountry())
  }
  window.location.hash = to
}

function trackRow(song, index, opts = {}) {
  const { onPlay, onQueue, compactActions } = opts
  const isCurrent = player.getPlayerState().current?.id === song.id

  const numCell = el(
    'div',
    { class: 'track-number' },
    el('span', { class: 'track-num-text' }, String((index ?? 0) + 1)),
    onPlay
      ? el(
          'button',
          { class: 'track-play-btn', 'aria-label': 'Tocar', onclick: () => onPlay(song, index ?? 0) },
          icon('playSmall'),
        )
      : null,
  )

  const likeBtn = el(
    'button',
    {
      class: `track-like ${song.liked ? 'liked' : ''}`,
      'data-song-id': song.id,
      'aria-label': song.liked ? 'Descurtir' : 'Curtir',
      'aria-pressed': song.liked,
      onclick: () => toggleLike(song.id, likeBtn),
    },
    icon('heart'),
  )

  const shareBtn = compactActions ? null : el(
    'button',
    { class: 'track-add track-share', 'aria-label': 'Copiar link da música', onclick: (e) => { e.stopPropagation(); copySongLink(song.id) } },
    icon('link'),
  )

  const addBtn = compactActions ? null : el(
    'button',
    { class: 'track-add', 'aria-label': 'Adicionar à playlist', title: 'Adicionar à playlist', onclick: (e) => { e.stopPropagation(); openPlaylistPicker(song) } },
    icon('plus'),
  )

  const mobileAddBtn = el('button', { class: 'track-mobile-add', type: 'button', 'aria-label': 'Adicionar à playlist', title: 'Adicionar à playlist', onclick: (e) => { e.stopPropagation(); openPlaylistPicker(song) } }, icon('plus'))

  const queueBtn = onQueue
    ? el(
        'button',
        {
          class: 'track-add track-queue',
          'aria-label': `Adicionar ${song.title} à fila`,
          title: 'Adicionar à fila',
          onclick: (e) => {
            e.stopPropagation()
            onQueue(song)
          },
        },
        icon('list'),
      )
    : null

  const downloadBtn = downloadButton(song)
  const moreToggle = el('button', {
    class: 'track-more-toggle',
    type: 'button',
    'aria-label': `Mais opções para ${song.title}`,
    'aria-expanded': 'false',
    onclick: () => toggleTrackMore(moreActions, moreToggle),
  }, 'Mais')
  const moreMenu = el('div', { class: 'track-more-menu', 'aria-label': 'Ações da música' })
  const moreActions = el('div', { class: 'track-more' }, moreToggle, moreMenu)
  // Absent actions are dropped here rather than by a null check in the loop, so
  // the menu only ever holds buttons.
  const options = [
    [queueBtn, 'Adicionar à fila'],
    [addBtn, 'Adicionar à playlist'],
    [shareBtn, 'Copiar link da música'],
    [downloadBtn, 'Baixar música'],
  ].filter(([button]) => button)
  for (const [button, label] of options) {
    button.classList.add('track-more-option')
    button.append(el('span', { class: 'track-action-label' }, label))
    button.addEventListener('click', () => closeTrackMore(moreActions))
    moreMenu.append(button)
  }

  return el(
    'div',
    { class: `track-row${isCurrent ? ' playing' : ''}`, 'data-song-id': song.id },
    numCell,
      el(onPlay ? 'button' : 'div', {
        class: 'track-main',
        type: onPlay ? 'button' : undefined,
        'aria-label': onPlay ? `Tocar ${song.title}` : undefined,
        onclick: onPlay ? () => onPlay(song, index ?? 0) : undefined,
      },
      el('img', { class: 'track-art', src: artworkUrl(song.id, 48), alt: '', loading: 'lazy' }),
      el(
        'div',
        { class: 'track-info' },
        el('p', { class: 'track-title' }, song.title),
        el('p', { class: 'track-artist' }, song.artist || 'Desconhecido'),
      ),
    ),
    el('div', { class: 'track-actions' }, likeBtn, mobileAddBtn, moreActions, el('span', { class: 'track-duration' }, fmtDuration(song.duration))),
  )
}

function closeTrackMore(menu) {
  menu.classList.remove('open')
  menu.querySelector('.track-more-toggle')?.setAttribute('aria-expanded', 'false')
}

function toggleTrackMore(menu, toggle) {
  const shouldOpen = !menu.classList.contains('open')
  document.querySelectorAll('.track-more.open').forEach(closeTrackMore)
  if (!shouldOpen) return
  menu.classList.add('open')
  toggle.setAttribute('aria-expanded', 'true')
}

document.addEventListener('pointerdown', (event) => {
  if (event.target.closest?.('.track-more')) return
  document.querySelectorAll('.track-more.open').forEach(closeTrackMore)
})

document.addEventListener('keydown', (event) => {
  if (event.key !== 'Escape') return
  const menu = document.querySelector('.track-more.open')
  if (!menu) return
  const toggle = menu.querySelector('.track-more-toggle')
  closeTrackMore(menu)
  toggle?.focus()
})

function requireClientAccount(message, mode = 'client') {
  if (auth.user) return false
  if (message) showToast(message)
  openLoginScreen(mode)
  return true
}

function downloadButton(song) {
  return el('button', { class: 'download-button', 'aria-label': 'Baixar música', title: 'Baixar música', onclick: async (e) => {
    e.stopPropagation()
    if (requireClientAccount('Entre com sua conta para baixar músicas.')) return
    const btn = e.currentTarget
    btn.disabled = true
    try {
      const result = await endpoints.download(song.id)
      const link = el('a', { href: result.url, download: '', rel: 'noreferrer' })
      document.body.append(link); link.click(); link.remove()
    } catch (err) { alert(`Não foi possível baixar a música: ${err.message}`) }
    finally { btn.disabled = false }
  } }, icon('download'))
}

async function copySongLink(songId) {
  // Copy the server-rendered URL, not the hash route: the canonical path is
  // what a crawler indexes and what a recipient's preview card describes.
  const prefix = getHostCountry() ? '' : `/${COUNTRIES[selectedCountry] ? selectedCountry : 'br'}`
  const link = `${window.location.origin}${prefix}/song/${encodeURIComponent(songId)}`
  try {
    await navigator.clipboard.writeText(link)
    alert('Link copiado.')
  } catch {
    window.prompt('Copie o link da música:', link)
  }
}

function openPlaylistPicker(song) {
  if (requireClientAccount('Entre com sua conta para adicionar músicas a playlists.')) return
  const overlay = el(
    'div',
    { class: 'modal-overlay', onclick: (e) => { if (e.target === overlay) overlay.remove() } },
    el(
      'div',
      { class: 'modal' },
      el('h3', {}, 'Adicionar à playlist'),
      el('p', { class: 'modal-sub' }, `${song.title}${song.artist ? ` — ${song.artist}` : ''}`),
      playlistsCache.length === 0
        ? el('p', { class: 'modal-empty' }, 'Nenhuma playlist ainda.')
        : playlistsCache.map((pl) =>
            el(
              'button',
              {
                class: 'modal-item',
                onclick: async () => {
                  try {
                    await endpoints.addPlaylistTracks(pl.id, [song.id])
                    alert(`Adicionada à playlist “${pl.name}”.`)
                    void loadPlaylists()
                  } catch (err) {
                    alert(err.message)
                  }
                  overlay.remove()
                },
              },
              pl.name,
            ),
          ),
      el(
        'button',
        {
          class: 'modal-item new',
          onclick: async () => {
            overlay.remove()
            const name = window.prompt('Nome da nova playlist:')
            if (!name?.trim()) return
            try {
              await endpoints.createPlaylist(name.trim(), [song.id])
              window.dispatchEvent(new Event(PLAYLISTS_CHANGED_EVENT))
              alert('Playlist criada com a música.')
            } catch (err) {
              alert(err.message)
            }
          },
        },
        'Nova playlist',
      ),
      el('button', { class: 'modal-close', onclick: () => overlay.remove() }, 'Cancelar'),
    ),
  )
  document.body.append(overlay)
}

async function toggleLike(songId, btn) {
  if (requireClientAccount('Entre com sua conta para curtir músicas.')) return
  const wasLiked = btn.classList.contains('liked')
  btn.classList.toggle('liked', !wasLiked)
  const isCurrent = () => player.getPlayerState().current?.id === songId
  try {
    if (!wasLiked) await endpoints.like(songId)
    else await endpoints.unlike(songId)
  } catch (err) {
    btn.classList.toggle('liked', wasLiked)
    if (isCurrent()) player.setLiked(wasLiked)
    console.error('Falha ao alternar curtida:', err)
    return
  }
  if (isCurrent()) player.setLiked(!wasLiked)
}

function card({ image, title, subtitle, onClick, onPlay }) {
  return el(
    'div',
    {
      class: 'card',
      role: onClick && !onPlay ? 'button' : undefined,
      tabindex: onClick && !onPlay ? '0' : undefined,
      onclick: onClick,
      onkeydown: onClick && !onPlay ? (event) => {
        if (event.key === 'Enter' || event.key === ' ') {
          event.preventDefault()
          onClick(event)
        }
      } : undefined,
    },
    el(
      'div',
      { class: 'card-image-wrap square' },
      el('img', { class: 'card-image', src: image, alt: '', loading: 'lazy' }),
      onPlay
        ? el(
            'button',
            { class: 'card-play', 'aria-label': 'Tocar', onclick: (e) => { e.stopPropagation(); onPlay() } },
            icon('playSmall'),
          )
        : null,
    ),
    el('p', { class: 'card-title' }, title),
    el('p', { class: 'card-subtitle' }, subtitle),
  )
}

function section(title, children) {
  return el(
    'section',
    { class: 'section' },
    el('h2', { class: 'section-title' }, title),
    el('div', { class: 'card-row' }, ...children),
  )
}

function songCard(song, onPlay) {
  return card({
    image: artworkUrl(song.id, 300),
    title: song.title,
    subtitle: song.artist || 'Desconhecido',
    onClick: onPlay,
    onPlay,
  })
}

function categoryCard(c) {
  return card({
    image: artworkUrl(c.id, 300),
    title: c.name,
    subtitle: pluralize(c.songCount ?? 0, 'música', 'músicas'),
    onClick: () => navigate(`/category/${c.id}`),
  })
}

// albumReturnPaths is where an album page's "Voltar" may lead. An album card
// passes its own screen, and renderAlbum refuses anything not in this set, so a
// new caller must add itself here rather than silently landing on /library.
const albumReturnPaths = new Set(['/library', '/', '/search', '/liked'])

function albumCard(album, from) {
  const details = [album.artist, album.year > 0 ? album.year : null].filter(Boolean).join(' • ')
  return card({
    image: artworkUrl(album.id, 300),
    title: album.name,
    subtitle: [details, pluralize(album.songCount ?? 0, 'música', 'músicas')].filter(Boolean).join(' • '),
    onClick: () => navigate(`/album/${encodeURIComponent(album.id)}?from=${encodeURIComponent(from)}`),
  })
}

async function toggleAlbumLike(album, button) {
  if (requireClientAccount('Entre com sua conta para curtir álbuns.')) return
  const next = !album.liked
  button.disabled = true
  try {
    if (next) await endpoints.likeAlbum(album.id)
    else await endpoints.unlikeAlbum(album.id)
    album.liked = next
    button.classList.toggle('liked', next)
    button.setAttribute('aria-pressed', String(next))
    button.setAttribute('aria-label', next ? 'Remover álbum dos salvos' : 'Salvar álbum')
    button.replaceChildren(icon('heart'), document.createTextNode(next ? 'Salvo' : 'Salvar álbum'))
    showToast(next ? 'Álbum salvo na biblioteca' : 'Álbum removido da biblioteca')
  } catch (err) {
    showToast(err.message || 'Não foi possível salvar o álbum')
  } finally {
    button.disabled = false
  }
}

const pages = {
  '/': renderHome,
  '/search': renderSearch,
  '/library': renderLibrary,
  '/artists': renderArtists,
  '/artist/:id': renderArtistById,
  '/recommendations': renderRecommendations,
  '/recommended-artist/:name': renderArtist,
  '/liked': renderLiked,
  '/history': renderHistory,
  '/downloads': renderDownloads,
  '/queue': renderQueue,
  '/settings': renderSettings,
  '/admin': renderAdminPage,
  '/category/:id': renderCategory,
  '/album/:id': renderAlbum,
  '/playlist/:id': renderPlaylist,
  '/song/:id': renderSong,
}

async function renderAdminPage(container) {
  if (getAppMode() === 'country') {
    navigate('/')
    return
  }
  if (!auth.user) {
    window.location.assign('/admin/login')
    return
  }
  if (!auth.user.isAdmin) {
    navigate('/')
    return
  }
  container.innerHTML = ''
  container.append(renderAdmin())
}

function matchRoute(path) {
  for (const [pattern, fn] of Object.entries(pages)) {
    if (!pattern.includes(':')) {
      if (pattern === path) return { fn, params: {} }
      continue
    }
    const patParts = pattern.split('/')
    const pathParts = path.split('/')
    if (patParts.length !== pathParts.length) continue
    const params = {}
    let ok = true
    for (let i = 0; i < patParts.length; i++) {
      if (patParts[i].startsWith(':')) params[patParts[i].slice(1)] = decodeURIComponent(pathParts[i])
      else if (patParts[i] !== pathParts[i]) { ok = false; break }
    }
    if (ok) return { fn, params }
  }
  return { fn: renderHome, params: {} }
}

function guestAuthNotice(container, feature) {
  container.innerHTML = ''
  const country = COUNTRIES[selectedCountry] || COUNTRIES.br
  container.append(
    el(
      'div',
      { class: 'page-padding' },
      el('h1', { class: 'page-title' }, feature),
      el(
        'div',
        { class: 'empty-state guest-auth-cta' },
        el('p', {}, `${feature} fica disponível quando você entra com seu telefone (${country.name} ${country.dial}).`),
        el('p', {}, 'Você já pode ouvir todas as músicas do catálogo sem criar conta.'),
        el(
          'div',
          { class: 'guest-auth-actions' },
          el('button', { class: 'btn-primary', type: 'button', onclick: () => openLoginScreen('client') }, 'Entrar'),
          el('button', { class: 'btn-secondary', type: 'button', onclick: () => openLoginScreen('register') }, 'Criar conta'),
          el('button', { class: 'btn-secondary', type: 'button', onclick: () => navigate('/') }, 'Explorar músicas'),
        ),
      ),
    ),
  )
}

async function renderHome(container) {
  container.innerHTML = ''
  container.append(el('div', { class: 'page-padding' }, el('h1', { class: 'page-title' }, greeting())))
  try {
    const [home, rec, albums, artists, allSongs] = await Promise.all([
      endpoints.home(),
      endpoints.recommendations().catch(() => ({ songs: [], artists: [], tastes: [] })),
      endpoints.albums().catch(() => []),
      endpoints.artists().catch(() => []),
      endpoints.songs().catch(() => []),
    ])
    const artistCoverMap = buildArtistCoverMap(allSongs)
    const sectionsEl = []
    if (rec.songs?.length) sectionsEl.push(section('Para você', rec.songs.slice(0, 10).map((song) => songCard(song, () => player.playContext(rec.songs, rec.songs.indexOf(song))))))
    if (artists.length) sectionsEl.push(section('Artistas', artists.slice(0, 14).map((a) => artistCard(a, artistCoverMap.get(a.id)))))
    if (rec.artists?.length) sectionsEl.push(section('Artistas para você', rec.artists.slice(0, 10).map((a) => card({ image: artworkUrl(a.songId, 300), title: a.name, subtitle: 'Artista', onClick: () => navigate(`/recommended-artist/${encodeURIComponent(a.name)}`) }))))
    if (albums.length) sectionsEl.push(section('Álbuns', albums.slice(0, 12).map((album) => albumCard(album, '/'))))
    for (const s of home.sections ?? []) {
      const songs = s.songs ?? []
      if (songs.length > 0) {
        const cards = songs.map((song) =>
          songCard(song, () => player.playContext(songs, songs.indexOf(song))),
        )
        sectionsEl.push(section(s.title, cards))
      }
    }
    const myPlaylists = playlistsCache ?? []
    if (myPlaylists.length > 0) {
      sectionsEl.push(
        section(
          'Playlists',
          myPlaylists.map((p) =>
            card({ image: artworkUrl(p.id, 300), title: p.name, subtitle: pluralize(p.songCount, 'música', 'músicas'), onClick: () => navigate(`/playlist/${p.id}`) }),
          ),
        ),
      )
    }
    container.append(...sectionsEl)
    if (sectionsEl.length === 0) {
      container.append(
        emptyState(
          'Sua biblioteca está vazia.',
          'O administrador precisa adicionar músicas ao catálogo.',
        ),
      )
    }
  } catch (err) {
    renderError(container, err)
  }
}

async function renderRecommendations(container) {
  container.innerHTML = ''
  container.append(spinner())
  try {
    const rec = await endpoints.recommendations()
    const page = el('div', { class: 'page-padding' }, el('h1', { class: 'page-title' }, 'Para você'))
    if (rec.tastes?.length) page.append(el('p', { class: 'detail-meta' }, `Seus gostos: ${rec.tastes.join(' • ')}`))
    if (rec.songs?.length) page.append(section(rec.personalized ? 'Músicas para você' : 'Comece a ouvir', rec.songs.map((song) => songCard(song, () => player.playContext(rec.songs, rec.songs.indexOf(song))))))
    if (rec.artists?.length) page.append(section('Artistas para você', rec.artists.map((artist) => card({ image: artworkUrl(artist.songId, 300), title: artist.name, subtitle: 'Artista', onClick: () => navigate(`/recommended-artist/${encodeURIComponent(artist.name)}`) }))))
    if (!rec.songs?.length) page.append(emptyState('Ainda não há músicas no catálogo.'))
    container.innerHTML = ''
    container.append(page)
  } catch (err) { renderError(container, err) }
}

function buildArtistCoverMap(songs = []) {
  const map = new Map()
  for (const song of songs) {
    if (song?.artistId && !map.has(song.artistId)) {
      map.set(song.artistId, song.id)
    }
  }
  return map
}

function artistCard(artist, coverSongId) {
  return card({
    image: artworkUrl(coverSongId || artist.id, 300),
    title: artist.name,
    subtitle: pluralize(artist.songCount ?? 0, 'música', 'músicas'),
    onClick: () => navigate(`/artist/${encodeURIComponent(artist.id)}`),
  })
}

async function renderArtists(container) {
  container.innerHTML = ''
  container.append(el('div', { class: 'page-padding' }, el('h1', { class: 'page-title' }, 'Artistas'), spinner()))
  try {
    const [artists, allSongs] = await Promise.all([
      endpoints.artists(),
      endpoints.songs().catch(() => []),
    ])
    const coverMap = buildArtistCoverMap(allSongs)
    const grid = el('div', { class: 'card-wrap' })
    const filterInput = el('input', {
      type: 'search',
      class: 'search-input',
      placeholder: 'Filtrar artistas...',
      oninput: (e) => renderGrid(e.target.value),
    })

    function renderGrid(query = '') {
      const q = query.trim().toLocaleLowerCase()
      const filtered = artists.filter((a) => !q || (a.name || '').toLocaleLowerCase().includes(q))
      grid.innerHTML = ''
      if (filtered.length === 0) {
        grid.append(emptyState('Nenhum artista encontrado.'))
        return
      }
      for (const a of filtered) {
        grid.append(artistCard(a, coverMap.get(a.id)))
      }
    }

    renderGrid('')
    container.innerHTML = ''
    container.append(
      el('div', { class: 'page-padding' },
        el('h1', { class: 'page-title' }, 'Artistas'),
        el('div', { class: 'search-bar', style: 'margin-bottom:18px' },
          el('div', { class: 'search-input-wrap' }, el('span', { class: 'search-icon', html: icons.search }), filterInput),
        ),
        grid,
      ),
    )
  } catch (err) { renderError(container, err) }
}

async function renderArtistById(container, params) {
  container.innerHTML = ''
  container.append(spinner())
  try {
    const detail = await endpoints.artist(params.id)
    if (!container.isConnected) return
    setDocumentTitle(detail.name)
    const songs = detail.songs ?? detail.topSongs ?? []
    const duration = songs.reduce((total, song) => total + (Number(song.duration) || 0), 0)
    const coverId = songs[0]?.id || detail.id
    const meta = [
      pluralize(songs.length, 'música', 'músicas'),
      duration > 0 ? fmtDurationLong(duration) : null,
    ].filter(Boolean).join(' • ')

    const header = el(
      'div',
      { class: 'detail-header horizontal artist-detail-header' },
      el('img', { class: 'detail-art', src: artworkUrl(coverId, 480), alt: detail.name, loading: 'lazy' }),
      el(
        'div',
        { class: 'detail-info' },
        el('p', { class: 'detail-type' }, 'Artista'),
        el('h1', { class: 'detail-title' }, detail.name),
        el('p', { class: 'detail-meta' }, meta),
        el(
          'div',
          { class: 'detail-actions' },
          el(
            'button',
            { class: 'btn-accent', disabled: songs.length === 0, onclick: () => player.playContext(songs, 0) },
            icon('play'),
            'Tocar tudo',
          ),
          el(
            'button',
            {
              class: 'btn-secondary',
              disabled: songs.length === 0,
              onclick: () => playShuffle(songs),
            },
            icon('shuffle'),
            'Aleatório',
          ),
        ),
      ),
    )

    const content = el('div', { class: 'detail-content' })
    content.append(el('h2', { class: 'section-title' }, 'Todas as músicas'))
    if (songs.length === 0) {
      content.append(emptyState('Este artista ainda não tem músicas cadastradas.'))
    } else {
      const rows = songs.map((song, i) =>
        trackRow(song, i, { onPlay: (_s, index) => player.playContext(songs, index) }),
      )
      content.append(el('div', { class: 'track-list' }, ...rows))
    }
    content.append(
      el('button', { class: 'back-link', onclick: () => navigate('/artists') }, icon('arrowLeft'), 'Voltar para artistas'),
    )

    container.innerHTML = ''
    container.append(el('div', { class: 'page' }, header, content))
  } catch (err) { renderError(container, err) }
}

async function renderArtist(container, params) {
  container.innerHTML = ''
  container.append(spinner())
  try {
    const allSongs = await endpoints.songs()
    const songs = allSongs.filter((song) => (song.artist || '').trim().toLocaleLowerCase() === params.name.trim().toLocaleLowerCase())
    const header = el(
      'div',
      { class: 'detail-header horizontal artist-detail-header' },
      el('img', { class: 'detail-art', src: artworkUrl(songs[0]?.id || '', 480), alt: params.name, loading: 'lazy' }),
      el(
        'div',
        { class: 'detail-info' },
        el('p', { class: 'detail-type' }, 'Artista'),
        el('h1', { class: 'detail-title' }, params.name),
        el('p', { class: 'detail-meta' }, pluralize(songs.length, 'música', 'músicas')),
        el(
          'div',
          { class: 'detail-actions' },
          el(
            'button',
            { class: 'btn-accent', disabled: songs.length === 0, onclick: () => player.playContext(songs, 0) },
            icon('play'),
            'Tocar tudo',
          ),
        ),
      ),
    )
    const content = el('div', { class: 'detail-content' })
    if (songs.length) content.append(el('div', { class: 'track-list' }, ...songs.map((song, i) => trackRow(song, i, { onPlay: (_song, index) => player.playContext(songs, index) }))))
    else content.append(emptyState('Nenhuma música disponível.'))
    container.innerHTML = ''
    container.append(el('div', { class: 'page' }, header, content))
  } catch (err) { renderError(container, err) }
}

let searchSeq = 0
let searchResults = null
let searchQuery = ''
let searchType = 'all'

// runSearch updates only the results node: calling render() here would destroy
// the input mid-typing.
async function runSearch(q, resultsEl) {
  searchQuery = q
  const seq = ++searchSeq
  if (!q.trim()) {
    searchResults = null
    resultsEl.innerHTML = ''
    return
  }
  resultsEl.innerHTML = ''
  resultsEl.append(spinner())
  let results = null
  try {
    results = await endpoints.search(q, searchType)
  } catch {
    results = null
  }
  if (seq !== searchSeq) return
  searchResults = results
  renderSearchResults(resultsEl, results)
}

function renderSearchResults(container, results) {
  container.innerHTML = ''
  if (!results) {
    // An empty search field used to render an empty page. The hint tells the
    // listener what this screen can find instead of leaving a blank canvas.
    container.append(
      el('div', { class: 'search-hint' },
        el('p', { class: 'search-hint-title' }, 'Comece a digitar para buscar.'),
        el('p', { class: 'search-hint-text' }, 'Músicas, álbuns, artistas, categorias e playlists do catálogo.'),
      ),
    )
    return
  }
  const songs = results.songs ?? []
  const cats = results.categories ?? []
  const pls = results.playlists ?? []
  const all = searchType === 'all'
  if ((all || searchType === 'songs') && songs.length > 0) {
    const rows = songs.map((s, i) =>
      trackRow(s, i, { onPlay: (_song, idx) => player.playContext(songs, idx) }),
    )
    container.append(
      el('div', {},
        el('h2', { class: 'section-title' }, 'Músicas'),
        el('div', { class: 'track-list' }, ...rows),
      ),
    )
  }
  if ((all || searchType === 'categories') && cats.length > 0) {
    container.append(
      section(
        'Categorias',
        cats.map((c) => categoryCard(c)),
      ),
    )
  }
  if ((all || searchType === 'playlists') && pls.length > 0) {
    container.append(
      section(
        'Playlists',
        pls.map((p) =>
          card({ image: artworkUrl(p.id, 300), title: p.name, subtitle: p.owner, onClick: () => navigate(`/playlist/${p.id}`) }),
        ),
      ),
    )
  }
  const albums = results.albums ?? []
  if ((all || searchType === 'albums') && albums.length > 0) {
    container.append(section('Álbuns', albums.map((album) => albumCard(album, '/search'))))
  }
  const artists = results.artists ?? []
  if (all && artists.length > 0) {
    container.append(section('Artistas', artists.map((a) => artistCard(a))))
  }
  const total =
    (all || searchType === 'songs' ? songs.length : 0) +
    (all || searchType === 'categories' ? cats.length : 0) +
    (all || searchType === 'playlists' ? pls.length : 0) +
    (all || searchType === 'albums' ? albums.length : 0) +
    (all ? artists.length : 0)
  if (total === 0) {
    container.append(el('p', { class: 'empty-state' }, `Nada encontrado para “${searchQuery}”.`))
  }
}

const searchTypes = [
  { id: 'all', label: 'Tudo' },
  { id: 'songs', label: 'Músicas' },
  { id: 'albums', label: 'Álbuns' },
  { id: 'categories', label: 'Categorias' },
  { id: 'playlists', label: 'Playlists' },
]

async function renderSearch(container) {
  container.innerHTML = ''
  const initial = searchQuery || ''
  const resultsEl = el('div', { id: 'search-results' })

  const input = el('input', { class: 'search-input', placeholder: 'O que você quer ouvir?', value: initial })
  let debounce
  input.addEventListener('input', (e) => {
    window.clearTimeout(debounce)
    debounce = window.setTimeout(() => runSearch(e.target.value, resultsEl), 300)
  })

  const typeSelect = el(
    'select',
    {
      class: 'search-type-select',
      'aria-label': 'Tipo de pesquisa',
      onchange: (e) => { searchType = e.target.value; runSearch(input.value, resultsEl) },
    },
    ...searchTypes.map((t) => el('option', { value: t.id }, t.label)),
  )
  typeSelect.value = searchTypes.some((t) => t.id === searchType) ? searchType : 'all'

  const page = el(
    'div',
    { class: 'page-padding' },
    el('div', { class: 'search-bar' },
      el('div', { class: 'search-input-wrap' }, el('span', { class: 'search-icon', html: icons.search }), input),
      typeSelect,
    ),
    resultsEl,
  )
  container.append(page)

  if (initial) {
    if (searchResults && searchQuery === initial) renderSearchResults(resultsEl, searchResults)
    else void runSearch(initial, resultsEl)
  } else {
    searchQuery = ''
    renderSearchResults(resultsEl, null)
  }
}

let libTab = 'songs'
let libData = null
let libLoading = false

async function loadLibrary() {
  if (libLoading) return
  libLoading = true
  const epoch = sessionEpoch
  const [s, p, c, a, ar] = await Promise.allSettled([
    endpoints.songs(),
    auth.user ? endpoints.playlists() : Promise.resolve([]),
    endpoints.categories(),
    endpoints.albums(),
    endpoints.artists(),
  ])
  if (epoch !== sessionEpoch) return
  libData = {
    songs: s.status === 'fulfilled' ? s.value : [],
    playlists: p.status === 'fulfilled' ? p.value : [],
    categories: c.status === 'fulfilled' ? c.value : [],
    albums: a.status === 'fulfilled' ? a.value : [],
    artists: ar.status === 'fulfilled' ? ar.value : [],
  }
  libLoading = false
  render()
}

async function renderLibrary(container) {
  container.innerHTML = ''
  if (!libData) {
    container.append(el('div', { class: 'page-padding' }, el('h1', { class: 'page-title' }, 'Sua Biblioteca'), spinner()))
    void loadLibrary()
    return
  }
  const tabs = [
    { id: 'songs', label: 'Músicas' },
    { id: 'artists', label: 'Artistas' },
    { id: 'albums', label: 'Álbuns' },
    { id: 'categories', label: 'Categorias' },
    { id: 'playlists', label: 'Playlists' },
  ]
  const tabsEl = el(
    'div',
    { class: 'tabs' },
    ...tabs.map((t) =>
      el('button', { class: `tab-btn ${libTab === t.id ? 'active' : ''}`, onclick: () => { libTab = t.id; render() } }, t.label),
    ),
  )
  const page = el('div', { class: 'page-padding' }, el('h1', { class: 'page-title' }, 'Sua Biblioteca'), tabsEl)
  const wrap = el('div', { class: 'card-wrap' })
  page.append(wrap)
  container.append(page)

  if (libTab === 'songs') {
    if (libData.songs.length === 0) {
      wrap.append(emptyState('Nenhuma música na biblioteca.'))
      return
    }
    const rows = libData.songs.map((s, i) =>
      trackRow(s, i, { onPlay: (_song, idx) => player.playContext(libData.songs, idx) }),
    )
    page.append(el('div', { class: 'track-list' }, ...rows))
  } else if (libTab === 'artists') {
    if (!libData.artists || libData.artists.length === 0) {
      wrap.append(emptyState('Nenhum artista disponível.'))
      return
    }
    const coverMap = buildArtistCoverMap(libData.songs)
    for (const artist of libData.artists) wrap.append(artistCard(artist, coverMap.get(artist.id)))
  } else if (libTab === 'albums') {
    if (libData.albums.length === 0) {
      wrap.append(emptyState('Nenhum álbum disponível.'))
      return
    }
    for (const album of libData.albums) wrap.append(albumCard(album, '/library'))
  } else if (libTab === 'categories') {
    if (libData.categories.length === 0) {
      wrap.append(emptyState('Nenhuma categoria ainda.'))
      return
    }
    for (const c of libData.categories) {
      wrap.append(categoryCard(c))
    }
  } else if (!auth.user) {
    wrap.append(
      el(
        'div',
        { class: 'empty-state guest-auth-cta' },
        el('p', {}, 'Entre com sua conta para criar e acessar suas playlists.'),
        el(
          'div',
          { class: 'guest-auth-actions' },
          el('button', { class: 'btn-primary', type: 'button', onclick: () => openLoginScreen('client') }, 'Entrar'),
          el('button', { class: 'btn-secondary', type: 'button', onclick: () => openLoginScreen('register') }, 'Criar conta'),
        ),
      ),
    )
  } else {
    if (libData.playlists.length === 0) {
      wrap.append(emptyState('Nenhuma playlist criada.'))
      return
    }
    for (const p of libData.playlists) {
      wrap.append(card({ image: artworkUrl(p.id, 300), title: p.name, subtitle: pluralize(p.songCount, 'música', 'músicas'), onClick: () => navigate(`/playlist/${p.id}`) }))
    }
  }
}

async function renderSong(container, params) {
  container.innerHTML = ''
  container.append(spinner())
  try {
    const song = await endpoints.song(params.id)
    if (!container.isConnected) return
    setDocumentTitle(song.artist ? `${song.title} — ${song.artist}` : song.title)
    const header = el('div', { class: 'detail-header horizontal' },
      el('img', { class: 'detail-art', src: artworkUrl(song.id, 480), alt: '', loading: 'lazy' }),
      el('div', { class: 'detail-info' },
        el('p', { class: 'detail-type' }, 'Música'),
        el('h1', { class: 'detail-title' }, song.title),
        el('p', { class: 'detail-meta' }, song.artist || 'Desconhecido'),
        el('div', { class: 'detail-actions' },
          el('button', { class: 'btn-accent', onclick: () => player.playContext([song], 0) }, icon('play'), 'Tocar'),
          el('button', { class: 'btn-secondary', onclick: () => copySongLink(song.id) }, 'Copiar link'),
        ),
      ),
    )
    container.innerHTML = ''
    container.append(el('div', { class: 'page' }, header))
  } catch (err) { renderError(container, err) }
}

async function renderCategory(container, params) {
  container.innerHTML = ''
  container.append(spinner())
  try {
    const cat = await endpoints.category(params.id)
    if (!container.isConnected) return
    setDocumentTitle(cat.name)
    const songs = cat.songs ?? []

    const header = el(
      'div',
      { class: 'detail-header horizontal artist-detail-header' },
      el('img', { class: 'detail-art', src: artworkUrl(cat.id, 480), alt: '', loading: 'lazy' }),
      el(
        'div',
        { class: 'detail-info' },
        el('p', { class: 'detail-type' }, 'Categoria'),
        el('h1', { class: 'detail-title' }, cat.name),
        el('p', { class: 'detail-meta' }, pluralize(songs.length, 'música', 'músicas')),
        el(
          'div',
          { class: 'detail-actions' },
          el(
            'button',
            { class: 'btn-accent', disabled: songs.length === 0, onclick: () => player.playContext(songs, 0) },
            icon('play'),
            'Tocar',
          ),
          el('button', { class: 'btn-icon-lg', 'aria-label': 'Aleatório', onclick: () => playShuffle(songs) }, icon('shuffle')),
        ),
      ),
    )

    const content = el('div', { class: 'detail-content' })
    if (songs.length === 0) {
      content.append(emptyState('Esta categoria ainda não tem músicas.'))
    } else {
      const rows = songs.map((s, i) =>
        trackRow(s, i, { onPlay: (_song, idx) => player.playContext(songs, idx) }),
      )
      content.append(el('div', { class: 'track-list' }, ...rows))
    }
    content.append(
      el('button', { class: 'back-link', onclick: () => navigate('/library') }, icon('arrowLeft'), 'Voltar para a biblioteca'),
    )

    container.innerHTML = ''
    container.append(el('div', { class: 'page' }, header, content))
  } catch (err) { renderError(container, err) }
}

async function renderAlbum(container, params) {
  container.innerHTML = ''
  container.append(spinner())
  const { params: query } = parseHash()
  const requestedReturn = query.get('from')
  const returnTo = albumReturnPaths.has(requestedReturn) ? requestedReturn : '/library'
  try {
    const album = await endpoints.album(params.id)
    if (!container.isConnected) return
    setDocumentTitle(album.artist ? `${album.name} — ${album.artist}` : album.name)
    const songs = album.songs ?? []
    const duration = album.duration || songs.reduce((total, song) => total + (Number(song.duration) || 0), 0)
    const meta = [
      album.artist || 'Artista desconhecido',
      album.year > 0 ? album.year : null,
      pluralize(songs.length, 'música', 'músicas'),
      fmtDurationLong(duration),
    ].filter(Boolean).join(' • ')
    const header = el(
      'div',
      { class: 'detail-header horizontal album-detail-header' },
      el('img', { class: 'detail-art', src: artworkUrl(album.id, 480), alt: `Capa do álbum ${album.name}`, loading: 'lazy' }),
      el(
        'div',
        { class: 'detail-info' },
        el('p', { class: 'detail-type' }, 'Álbum'),
        el('h1', { class: 'detail-title' }, album.name),
        el('p', { class: 'detail-meta' }, meta),
        album.artist
          ? el('button', {
              class: 'album-artist-link',
              onclick: () => navigate(`/recommended-artist/${encodeURIComponent(album.artist)}`),
            }, `Ver artista: ${album.artist}`)
          : null,
        el(
          'div',
          { class: 'detail-actions' },
          el(
            'button',
            { class: 'btn-accent', disabled: songs.length === 0, onclick: () => player.playContext(songs, 0) },
            icon('play'),
            'Tocar álbum',
          ),
          el(
            'button',
            {
              class: 'btn-secondary',
              disabled: songs.length === 0,
              'aria-label': 'Tocar álbum aleatoriamente',
              onclick: () => playShuffle(songs),
            },
            icon('shuffle'),
            'Aleatório',
          ),
          el(
            'button',
            {
              class: `btn-secondary album-save${album.liked ? ' liked' : ''}`,
              'aria-label': album.liked ? 'Remover álbum dos salvos' : 'Salvar álbum',
              'aria-pressed': String(!!album.liked),
              onclick: (event) => toggleAlbumLike(album, event.currentTarget),
            },
            icon('heart'),
            album.liked ? 'Salvo' : 'Salvar álbum',
          ),
        ),
      ),
    )

    const content = el('div', { class: 'detail-content album-detail-content' })
    content.append(el('h2', { class: 'section-title album-tracks-title' }, 'Faixas'))
    if (songs.length === 0) {
      content.append(emptyState('Este álbum ainda não tem músicas disponíveis.'))
    } else {
      const rows = songs.map((song, index) => trackRow(song, index, {
        onPlay: (_selected, selectedIndex) => player.playContext(songs, selectedIndex),
        compactActions: true,
        onQueue: (selected) => {
          player.addToQueue(selected)
          showToast(`“${selected.title}” adicionada à fila`)
        },
      }))
      content.append(el('div', { class: 'track-list album-track-list' }, ...rows))
    }
    content.append(el('button', { class: 'back-link', onclick: () => navigate(returnTo) }, icon('arrowLeft'), 'Voltar'))
    container.innerHTML = ''
    container.append(el('div', { class: 'page' }, header, content))
  } catch (err) { renderError(container, err) }
}

function playShuffle(songs) {
  const shuffled = [...songs]
  for (let i = shuffled.length - 1; i > 0; i--) {
    const j = Math.floor(Math.random() * (i + 1))
    const current = shuffled[i]
    shuffled[i] = shuffled[j]
    shuffled[j] = current
  }
  player.playContext(shuffled, 0)
}

async function renderPlaylist(container, params) {
  if (!auth.user) return guestAuthNotice(container, 'Playlists')
  container.innerHTML = ''
  container.append(spinner())
  try {
    const playlist = await endpoints.playlist(params.id)
    const songs = (playlist.songs ?? []).map((ps) => ps.song)

    const header = el(
      'div',
      { class: 'detail-header horizontal artist-detail-header' },
      el('img', { class: 'detail-art', src: artworkUrl(playlist.id, 320), alt: '', loading: 'lazy' }),
      el(
        'div',
        { class: 'detail-info' },
        el('p', { class: 'detail-type' }, 'Playlist'),
        el('h1', { class: 'detail-title' }, playlist.name),
        playlist.comment ? el('p', { class: 'detail-meta' }, playlist.comment) : null,
        el('p', { class: 'detail-meta' }, `${playlist.owner} • ${pluralize(playlist.songCount, 'música', 'músicas')} • ${fmtDurationLong(playlist.duration)}`),
        el(
          'div',
          { class: 'detail-actions' },
          el(
            'button',
            { class: 'btn-accent', disabled: songs.length === 0, onclick: () => player.playContext(songs, 0) },
            icon('play'),
            'Tocar',
          ),
        ),
      ),
    )

    const content = el('div', { class: 'detail-content' })
    if ((playlist.songs ?? []).length === 0) {
      content.append(
        emptyState(
          'Esta playlist está vazia.',
          'Crie uma playlist pela página de Configurações e adicione músicas.',
        ),
      )
    } else {
      const rows = playlist.songs.map((ps, i) => {
        const removeBtn = el(
          'button',
          { class: 'remove-track-btn', 'aria-label': 'Remover da playlist', onclick: () => removePlaylistTrack(playlist.id, ps.entryId) },
          icon('trash'),
        )
        return el(
          'div',
          { class: 'playlist-track-row' },
          el('div', { style: 'flex:1;min-width:0' }, trackRow(ps.song, i, { onPlay: (_song, idx) => player.playContext(songs, idx) })),
          removeBtn,
        )
      })
      content.append(el('div', { class: 'track-list' }, ...rows))
    }
    content.append(
      el('button', { class: 'back-link', onclick: () => navigate('/library') }, icon('arrowLeft'), 'Voltar para a biblioteca'),
    )

    container.innerHTML = ''
    container.append(el('div', { class: 'page' }, header, content))
  } catch (err) { renderError(container, err) }
}

async function removePlaylistTrack(id, entryId) {
  try {
    await endpoints.removePlaylistTrack(id, entryId)
    render()
  } catch (err) {
    alert(err.message)
  }
}

async function renderLiked(container) {
  if (!auth.user) return guestAuthNotice(container, 'Curtidas')
  container.innerHTML = ''
  container.append(spinner())
  try {
    const [songs, albums] = await Promise.all([endpoints.liked(), endpoints.likedAlbums()])
    const header = el(
      'div',
      { class: 'detail-header' },
      el('div', { class: 'detail-art-icon' }, '♥'),
      el(
        'div',
        { class: 'detail-info' },
        el('p', { class: 'detail-type' }, 'Playlist'),
        el('h1', { class: 'detail-title' }, 'Curtidas'),
        el('p', { class: 'detail-meta' }, `${pluralize(songs.length, 'música', 'músicas')} • ${pluralize(albums.length, 'álbum salvo', 'álbuns salvos')}`),
        el(
          'div',
          { class: 'detail-actions' },
          el(
            'button',
            { class: 'btn-accent', disabled: songs.length === 0, onclick: () => player.playContext(songs, 0) },
            icon('play'),
            'Tocar',
          ),
        ),
      ),
    )
    const content = el('div', { class: 'detail-content' })
    if (songs.length === 0 && albums.length === 0) {
      content.append(emptyState('Nenhuma música curtida ainda.', 'Toque no coração de uma música para salvá-la aqui.'))
    } else {
      if (songs.length) {
        content.append(el('h2', { class: 'section-title liked-section-title' }, 'Músicas'))
        const rows = songs.map((s, i) => trackRow(s, i, { onPlay: (_song, idx) => player.playContext(songs, idx) }))
        content.append(el('div', { class: 'track-list' }, ...rows))
      }
      if (albums.length) {
        content.append(el('h2', { class: 'section-title liked-section-title' }, 'Álbuns'))
        content.append(el('div', { class: 'card-wrap' }, ...albums.map((album) => albumCard(album, '/liked'))))
      }
    }
    container.innerHTML = ''
    container.append(el('div', { class: 'page' }, header, content))
  } catch (err) { renderError(container, err) }
}

async function renderHistory(container) {
  if (!auth.user) return guestAuthNotice(container, 'Histórico')
  container.innerHTML = ''
  container.append(spinner())
  try {
    const songs = await endpoints.history()
    const page = el(
      'div',
      { class: 'page-padding' },
      el('h1', { class: 'page-title' }, 'Histórico'),
      el('p', { class: 'detail-meta' }, 'Músicas que você tocou recentemente'),
    )
    if (songs.length === 0) {
      page.append(emptyState('Nenhuma música tocada ainda.'))
    } else {
      const rows = songs.map((s, i) => trackRow(s, i, { onPlay: (_song, idx) => player.playContext(songs, idx) }))
      page.append(el('div', { class: 'track-list' }, ...rows))
    }
    container.innerHTML = ''
    container.append(el('div', { class: 'page' }, page))
  } catch (err) { renderError(container, err) }
}

async function renderDownloads(container) {
  if (!auth.user) return guestAuthNotice(container, 'Downloads')
  container.innerHTML = ''
  container.append(spinner())
  try {
    const entries = await endpoints.downloads()
    const page = el('div', { class: 'page-padding' }, el('h1', { class: 'page-title' }, 'Downloads'), el('p', { class: 'detail-meta' }, 'Downloads iniciados nesta conta'))
    if (!entries.length) page.append(emptyState('Nenhum download iniciado ainda.'))
    else page.append(el('div', { class: 'track-list' }, ...entries.map(entry => el('div', { class: 'download-history-row' },
      el('div', {}, el('p', { class: 'track-title' }, entry.title), el('p', { class: 'track-artist' }, `${entry.artist || 'Desconhecido'} · ${new Date(entry.downloadedAt).toLocaleString(COUNTRIES[selectedCountry]?.locale || 'pt-BR')}`)), entry.id ? downloadButton(entry) : el('span', { class: 'track-artist' }, 'Indisponível')))))
    container.innerHTML = ''; container.append(el('div', { class: 'page' }, page))
  } catch (err) { renderError(container, err) }
}

// currentMarker is the accent bar that marks the playing row in the queue page
// and in the queue panel; both build it, so it lives here.
function currentMarker() {
  return el('span', { class: 'queue-current-marker' }, el('span', { style: 'display:block;width:4px;height:12px;border-radius:2px;background:var(--accent)' }))
}

function queueRow(song, index, currentIndex, queue) {
  const row = trackRow(song, index, { onPlay: (_song, idx) => player.playContext(queue, idx) })
  if (index !== currentIndex) return row
  return el('div', { class: 'queue-track-wrap' }, currentMarker(), row)
}

function renderQueue(container) {
  const { queue, currentIndex } = player.getPlayerState()
  const page = el(
    'div',
    { class: 'page-padding' },
    el('h1', { class: 'page-title' }, 'Fila'),
    el('p', { class: 'detail-meta' }, 'Próximas músicas na reprodução'),
  )
  if (queue.length === 0) {
    page.append(emptyState('A fila está vazia. Toque uma música para começar.'))
  } else {
    const rows = queue.map((s, i) => queueRow(s, i, currentIndex, queue))
    page.append(el('div', { class: 'track-list' }, ...rows))
  }
  container.innerHTML = ''
  container.append(el('div', { class: 'page' }, page))
}

async function pushServiceWorker() {
  let timer
  try {
    return await Promise.race([
      navigator.serviceWorker.ready,
      new Promise((_, reject) => { timer = setTimeout(() => reject(new Error('O aplicativo não ficou pronto. Atualize a página e tente novamente.')), 8000) }),
    ])
  } finally { clearTimeout(timer) }
}

function supportsPushNotifications() {
  return window.isSecureContext === true && 'serviceWorker' in navigator &&
    'PushManager' in window && 'Notification' in window && !!navigator.locks
}


function pushSubscriptionUsesVapidKey(subscription, expectedKey) {
  const currentKey = subscription?.options?.applicationServerKey
  if (!currentKey) return true
  const currentBytes = new Uint8Array(currentKey)
  return currentBytes.length === expectedKey.length && currentBytes.every((byte, index) => byte === expectedKey[index])
}

let pushOperation = Promise.resolve()
function queuePushOperation(action) {
  const next = pushOperation.catch(() => undefined).then(() =>
    navigator.locks ? navigator.locks.request('pm-push-device', action) : action())
  pushOperation = next.catch(() => undefined)
  return next
}
// Both keys are per browser profile; the e2e fixture writes the same names.
const PUSH_OWNER_KEY = 'pm_push_owner'
function pushStateKey(userId) { return `pm_push_state:${userId}` }
function readPushState(userId) {
  try { return JSON.parse(localStorage.getItem(pushStateKey(userId)) || 'null') || { enabled: false } }
  catch { return { enabled: false } }
}
function writePushState(userId, state) { localStorage.setItem(pushStateKey(userId), JSON.stringify(state)) }
function ensurePushAccount(userId) {
  if (auth.user?.id !== userId || tokenUserId() !== userId) {
    throw new Error('A conta mudou. Entre novamente para concluir a operação.')
  }
}

async function pushRequest(path, method = 'GET', body) {
  const controller = new AbortController()
  const timer = setTimeout(() => controller.abort(), 8000)
  try {
    return await api.fetch(path, { method, signal: controller.signal, ...(body === undefined ? {} : { headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) }) })
  } finally { clearTimeout(timer) }
}
async function removePushEndpoint(endpoint) {
  await pushRequest('/api/push/subscriptions', 'DELETE', { endpoint })
}

// removePushEndpoints drops every endpoint recorded for this account and re-pins
// the account after each delete: recording them may have happened under another
// account, and the endpoint list is read again from storage each time.
async function removePushEndpoints(userId, ...endpoints) {
  for (const endpoint of new Set(endpoints.filter(Boolean))) {
    await removePushEndpoint(endpoint)
    ensurePushAccount(userId)
  }
}
async function reconcilePushSubscription(userId) {
  return queuePushOperation(async () => {
    let state = readPushState(userId)
    if (!navigator.locks && state.enabled) return
    if (!('serviceWorker' in navigator) || !('Notification' in window)) return
    try {
      const registration = await pushServiceWorker()
      const current = await registration.pushManager.getSubscription()
      ensurePushAccount(userId)
      state = readPushState(userId)
      if (!state.enabled) {
        await removePushEndpoints(userId, state.endpoint, state.pendingEndpoint)
        ensurePushAccount(userId)
        writePushState(userId, { enabled: false })
        return
      }
      if (Notification.permission !== 'granted' || !current) {
        await removePushEndpoints(userId, state.endpoint, state.pendingEndpoint)
        ensurePushAccount(userId)
        state = readPushState(userId)
        if (state.enabled) {
          writePushState(userId, { enabled: false })
        }
        return
      }
      if (current.endpoint === state.endpoint && !state.pendingEndpoint) return
      // Save both endpoints before any request; failures are retried on next login.
      state.pendingEndpoint = current.endpoint
      writePushState(userId, state)
      if (state.endpoint && state.endpoint !== current.endpoint) {
        await removePushEndpoint(state.endpoint)
        ensurePushAccount(userId)
      }
      if (!readPushState(userId).enabled) return
      await pushRequest('/api/push/subscriptions', 'POST', current.toJSON())
      ensurePushAccount(userId)
      state = readPushState(userId)
      if (state.enabled) writePushState(userId, { enabled: true, endpoint: current.endpoint })
    } catch { /* Keep the pending state for retry; do not request permission. */ }
  })
}

async function refreshPushStatus(userId) {
  if (auth.user?.id !== userId) return
  const seq = ++notificationGateSeq
  let allowed = false
  try {
    ensurePushAccount(userId)
    if (supportsPushNotifications() && Notification.permission === 'granted') {
      const state = readPushState(userId)
      if (state.enabled && state.endpoint && !state.pendingEndpoint) {
        const registration = await pushServiceWorker()
        const subscription = await registration.pushManager.getSubscription()
        ensurePushAccount(userId)
        if (subscription && subscription.endpoint === state.endpoint) {
          const result = await pushRequest('/api/push/status', 'POST', { endpoint: subscription.endpoint })
          ensurePushAccount(userId)
          allowed = result.active === true && Notification.permission === 'granted' && readPushState(userId).enabled === true
        }
      }
    }
  } catch { /* Push notifications are optional. */ }
  if (seq !== notificationGateSeq || auth.user?.id !== userId) return
  const nextStatus = allowed ? 'allowed' : 'optional'
  const changed = notificationGate.status !== nextStatus
  notificationGate = { userId, status: nextStatus }
  if (changed && parseHash().path === '/settings') render()
}
function installButton() {
  if (window.__pmPlatform.isInstalled()) return null
  return el('button', { class: 'install-app-btn', type: 'button', onclick: () => window.__pmPlatform.install?.() }, 'Instalar aplicativo')
}

document.addEventListener('visibilitychange', () => {
  if (document.visibilityState !== 'visible' || !auth.user) return
  void refreshPushStatus(auth.user.id)
})
window.addEventListener('appinstalled', () => render())
window.matchMedia('(display-mode: standalone)').addEventListener?.('change', () => {
  if (auth.user) void refreshPushStatus(auth.user.id)
})

function notificationSettingsCard() {
  const userId = auth.user?.id
  const pushState = readPushState(userId)
  const active = notificationGate.userId === userId && notificationGate.status === 'allowed' && supportsPushNotifications() && Notification.permission === 'granted' && pushState.enabled === true && !!pushState.endpoint && !pushState.pendingEndpoint
  const status = el('p', { class: 'settings-text', role: 'status', 'aria-live': 'polite' }, active ? 'As notificações opcionais estão ativadas neste dispositivo.' : 'Opcional: ative para receber avisos e novidades neste dispositivo.')
  const enable = el('button', { class: 'btn-accent', type: 'button' }, 'Ativar notificações')
  const disable = el('button', { class: 'btn-secondary', type: 'button' }, 'Desativar notificações')
  if (!supportsPushNotifications() || isChatGPTBrowser()) {
    status.textContent = window.__pmPlatform.isIOS()
      ? 'Opcional: no iPhone ou iPad, adicione o app à Tela de Início pelo Safari para ativar notificações.'
      : 'As notificações opcionais não estão disponíveis neste navegador.'
    enable.disabled = true; disable.disabled = true
  }
  let config = null
  if (!enable.disabled && !active) {
    enable.disabled = true
    endpoints.pushConfig({ signal: AbortSignal.timeout(8000) }).then(value => { config = value; enable.disabled = false; if (!value.enabled) status.textContent = 'Notificações indisponíveis. Toque para tentar novamente.' }).catch(() => { enable.disabled = false; status.textContent = 'Não foi possível verificar as notificações. Toque para tentar novamente.' })
  }
  enable.addEventListener('click', async () => {
    const intent = `${Date.now()}-${Math.random()}`
    let pushServiceRegistrationFailed = false
    try {
      ensurePushAccount(userId)
      if (!config?.enabled) {
        config = await endpoints.pushConfig({ signal: AbortSignal.timeout(8000) })
        ensurePushAccount(userId)
        status.textContent = config.enabled ? 'Tudo pronto. Toque novamente para permitir.' : 'Notificações indisponíveis. Tente novamente em instantes.'
        return
      }
      writePushState(userId, { ...readPushState(userId), enabled: true, intent })
      // This call must remain directly in the user's click for iOS.
      const permission = await Notification.requestPermission()
      ensurePushAccount(userId)
      if (readPushState(userId).intent !== intent || !readPushState(userId).enabled) return
      if (permission !== 'granted') { writePushState(userId, { ...readPushState(userId), enabled: false }); throw new Error('Permissão não concedida. Verifique as configurações do navegador.') }
      await queuePushOperation(async () => {
        ensurePushAccount(userId)
        if (!readPushState(userId).enabled || readPushState(userId).intent !== intent) return
        const reg = await pushServiceWorker()
        const applicationServerKey = decodeBase64URL(config.publicKey)
        let sub = await reg.pushManager.getSubscription()
        ensurePushAccount(userId)
        if (!readPushState(userId).enabled) return
        if (sub && !pushSubscriptionUsesVapidKey(sub, applicationServerKey)) {
          const oldEndpoint = sub.endpoint
          await sub.unsubscribe()
          ensurePushAccount(userId)
          sub = null
          await removePushEndpoint(oldEndpoint)
          ensurePushAccount(userId)
        }
        if (!sub) {
          try {
            sub = await reg.pushManager.subscribe({ userVisibleOnly: true, applicationServerKey })
          } catch (err) {
            pushServiceRegistrationFailed = true
            throw err
          }
        }
        ensurePushAccount(userId)
        let next = readPushState(userId)
        // Record the endpoint even if opt-out arrived while subscribe was in flight.
        next.pendingEndpoint = sub.endpoint
        writePushState(userId, next)
        if (!next.enabled) return
        if (next.endpoint && next.endpoint !== sub.endpoint) { await removePushEndpoint(next.endpoint); ensurePushAccount(userId) }
        if (!readPushState(userId).enabled) return
        await pushRequest('/api/push/subscriptions', 'POST', sub.toJSON())
        ensurePushAccount(userId)
        next = readPushState(userId)
        if (next.enabled) writePushState(userId, { enabled: true, endpoint: sub.endpoint })
      })
      status.textContent = readPushState(userId).enabled ? 'Notificações ativadas neste dispositivo.' : 'Cancelamento em andamento.'
      void refreshPushStatus(userId)
    } catch (err) {
      if (pushServiceRegistrationFailed) {
        await queuePushOperation(async () => {
          const state = readPushState(userId)
          if (state.intent !== intent) return
          writePushState(userId, { ...state, enabled: false, intent: '' })
          if (!state.endpoint && !state.pendingEndpoint) localStorage.removeItem(PUSH_OWNER_KEY)
        }).catch(() => undefined)
        status.textContent = 'O navegador não conseguiu se conectar ao serviço de notificações. Verifique sua conexão e tente novamente mais tarde.'
      } else {
        status.textContent = err.message || 'Não foi possível ativar notificações.'
      }
    }
  })
  disable.addEventListener('click', async () => {
    try {
      ensurePushAccount(userId)
      // Record opt-out synchronously, before waiting for any earlier network call.
      writePushState(userId, { ...readPushState(userId), enabled: false, intent: '' })
      void refreshPushStatus(userId)
      await queuePushOperation(async () => {
        ensurePushAccount(userId)
        const state = readPushState(userId)
        const reg = await pushServiceWorker()
        const sub = await reg.pushManager.getSubscription()
        ensurePushAccount(userId)
        await removePushEndpoints(userId, state.endpoint, state.pendingEndpoint, sub?.endpoint)
        ensurePushAccount(userId)
        writePushState(userId, { enabled: false })
      })
      status.textContent = 'Notificações desativadas neste dispositivo.'
    } catch (err) { status.textContent = err.message || 'Não foi possível desativar notificações. Tente novamente.' }
  })
  return el('section', { class: 'settings-card' }, el('h2', {}, 'Notificações'), status, el('div', { class: 'settings-actions' }, active ? null : enable, disable))
}

async function renderSettings(container) {
  if (!auth.user) return guestAuthNotice(container, 'Minha Conta')
  container.innerHTML = ''
  container.append(spinner())
  let settings = null
  try {
    settings = await endpoints.settings()
  } catch {
    /* ignore */
  }

  if (!auth.user?.isAdmin) {
    const phoneCard = el(
      'section',
      { class: 'settings-card' },
      el('h2', {}, 'Conta'),
      el('p', { class: 'settings-text' },
        'Telefone: ',
        el('strong', {}, formatPhoneDisplay(auth.user?.phone ?? '', auth.user?.country)),
      ),
    )
    const playlistsCard = el('section', { class: 'settings-card' }, el('h2', {}, 'Playlists'))
    const pl = playlistsCache ?? []
    if (pl.length === 0) {
      playlistsCard.append(el('p', { class: 'settings-text' }, 'Nenhuma playlist ainda.'))
    } else {
      const list = el('div', { class: 'settings-playlists' })
      for (const p of pl) {
        list.append(
          el(
            'button',
            { class: 'settings-playlist-item', onclick: () => navigate(`/playlist/${p.id}`) },
            icon('list'),
            el('span', { style: 'flex:1;min-width:0;text-align:left' }, p.name),
            el('span', { style: 'color:var(--faint);font-size:12px' }, pluralize(p.songCount, 'música', 'músicas')),
          ),
        )
      }
      playlistsCard.append(list)
    }
    playlistsCard.append(
      el(
        'div',
        { class: 'settings-actions' },
        el('button', { class: 'btn-accent', onclick: () => createPlaylist() }, icon('plus'), 'Nova playlist'),
        el('button', { class: 'btn-secondary', onclick: doLogout }, icon('logout'), 'Sair'),
      ),
    )
    container.innerHTML = ''
    container.append(
      el('div', { class: 'settings-page' },
        el('h1', { class: 'page-title' }, 'Minha Conta'),
        phoneCard,
        notificationSettingsCard(),
        playlistsCard,
      ),
    )
    return
  }

  const accountCard = el(
    'section',
    { class: 'settings-card' },
    el('h2', {}, 'Conta'),
    el('p', { class: 'settings-text' },
      'Conectado como ',
      el('strong', {}, auth.user?.name ?? ''),
      ` (${auth.user?.username ? '@' + auth.user.username : (auth.user?.phone ? formatPhoneDisplay(auth.user.phone, auth.user.country) : '')})`,
    ),
    el(
      'div',
      { class: 'settings-actions' },
      el('button', { class: 'btn-accent', onclick: () => createPlaylist() }, icon('plus'), 'Nova playlist'),
      el('button', { class: 'btn-secondary', onclick: doLogout }, icon('logout'), 'Sair'),
    ),
  )

  const serverCard = el('section', { class: 'settings-card' }, el('h2', {}, 'Servidor'))
  if (!settings) {
    serverCard.append(spinner())
  } else {
    serverCard.append(
      el(
        'dl',
        { class: 'settings-dl' },
        el('div', {}, el('dt', { class: 'settings-dt' }, 'Servidor'), el('dd', { class: 'settings-dd' }, settings.appName)),
        el('div', {}, el('dt', { class: 'settings-dt' }, 'Versão'), el('dd', { class: 'settings-dd' }, settings.version)),
        el('div', {}, el('dt', { class: 'settings-dt' }, 'Biblioteca'), el('dd', { class: 'settings-dd' }, settings.libraryName)),
      ),
    )
  }

  container.innerHTML = ''
  container.append(
    el('div', { class: 'settings-page' },
      el('h1', { class: 'page-title' }, 'Configurações'),
      accountCard,
      notificationSettingsCard(),
      serverCard,
    ),
  )
}

async function createPlaylist() {
  const name = window.prompt('Nome da nova playlist:')
  if (!name?.trim()) return
  try {
    await endpoints.createPlaylist(name.trim(), [])
    window.dispatchEvent(new Event(PLAYLISTS_CHANGED_EVENT))
    render()
  } catch (err) {
    alert(err.message)
  }
}

let loginMode = 'client' // client, register
let guestLoginOpen = false
const hostCountry = getHostCountry()
let selectedCountry = hostCountry || resolveCountrySlug(window.location.pathname, window.location.hash) || getGuestCountry() || 'br'
setGuestCountry(selectedCountry)
let draftPhone = ''

if (!hostCountry && getAppMode() !== 'main' && !window.__pmPlatform.onAdminLogin() && ['/', '/index.html'].includes(window.location.pathname)) {
  window.history.replaceState({}, '', `/${selectedCountry}${window.location.search}${window.location.hash}`)
}

function openLoginScreen(mode = 'client') {
  if (player.getPlayerState().fullScreen) {
    player.setFullScreen(false)
  }
  loginMode = mode === 'register' ? 'register' : 'client'
  guestLoginOpen = true
  menuOpen = false
  render()
}

// loginPathCountry reports the country of a /<country>/login or
// /<country>/register URL (or /login, /register on a country subdomain).
function loginPathCountry() {
  const segments = String(window.location.pathname || '').split('/').filter(Boolean)
  const hc = getHostCountry()
  if (hc) {
    if (segments.length === 1 && ['login', 'register'].includes(segments[0].toLowerCase())) {
      return hc
    }
    return null
  }
  if (segments.length !== 2) return null
  if (!['login', 'register'].includes(segments[1].toLowerCase())) return null
  return resolveCountrySlug(segments[0])
}

const LOGIN_COPY = {
  pt: {
    loginSubtitle: 'Entre com seu telefone para curtidas e playlists',
    registerSubtitle: 'Crie sua conta gratuita',
    submitLogin: 'Entrar',
    submitRegister: 'Criar conta',
    switchToRegister: 'Criar conta',
    switchToLogin: 'Já tenho conta · Entrar',
    backToPlayer: '← Ouvir músicas sem conta',
    emptyPhone: 'Informe seu telefone.',
    invalidPhone: (c) => `Formato esperado (${c.name}): ${c.dial} ${c.placeholder}`,
    formatHint: (c) => `Formato ${c.name} (${c.dial}): ${c.placeholder}`,
    wait: 'Aguarde…',
    loginErr: 'Erro ao entrar',
  },
  es: {
    loginSubtitle: 'Ingresa con tu teléfono para tus me gusta y playlists',
    registerSubtitle: 'Crea tu cuenta gratuita',
    submitLogin: 'Entrar',
    submitRegister: 'Crear cuenta',
    switchToRegister: 'Crear cuenta',
    switchToLogin: 'Ya tengo cuenta · Entrar',
    backToPlayer: '← Escuchar música sin cuenta',
    emptyPhone: 'Ingresa tu número de teléfono.',
    invalidPhone: (c) => `Formato esperado (${c.name}): ${c.dial} ${c.placeholder}`,
    formatHint: (c) => `Formato ${c.name} (${c.dial}): ${c.placeholder}`,
    wait: 'Espera…',
    loginErr: 'Error al iniciar sesión',
  },
}

function renderLogin(container) {
  const slugCountry = resolveCountrySlug(window.location.pathname, window.location.hash)
  if (slugCountry) {
    selectedCountry = slugCountry
    setGuestCountry(selectedCountry)
  }
  const country = COUNTRIES[selectedCountry] || COUNTRIES.br
  const copy = LOGIN_COPY[country.lang] || LOGIN_COPY.pt
  setDocumentTitle(null)

  const phoneInput = el('input', {
    class: 'form-input phone-input-field',
    type: 'tel',
    inputmode: 'numeric',
    placeholder: country.placeholder,
    value: draftPhone ? phoneMask(draftPhone, country.code) : '',
    autofocus: true,
    autocomplete: 'tel-national',
    required: true,
  })
  // The catalog country is fixed by the page URL. A pasted number from another
  // country no longer switches the page: stripping the dial code would bind
  // the account to the wrong catalog, so the input stays masked for this page.
  bindPhoneMask(phoneInput, () => country.code)
  phoneInput.addEventListener('input', () => {
    draftPhone = phoneInput.value
  })

  const phoneGroup = el(
    'div',
    { class: 'phone-input-group' },
    el('span', { class: 'phone-dial-prefix', title: getHostCountry() ? country.name : `${country.name} (/${country.slug})` }, country.dial),
    phoneInput,
  )
  const maskHint = el('p', { class: 'phone-mask-hint' }, copy.formatHint(country))

  const errorEl = el('p', { class: 'login-error' })
  const submitBtn = el('button', { class: 'login-submit', type: 'submit' }, loginMode === 'register' ? copy.submitRegister : copy.submitLogin)
  const switchBtn = el('button', {
    class: 'login-mode-link',
    type: 'button',
    onclick: () => {
      loginMode = loginMode === 'client' ? 'register' : 'client'
      if (loginPathCountry()) {
        const nextSeg = loginMode === 'register' ? 'register' : 'login'
        window.history.replaceState({}, '', getHostCountry() ? `/${nextSeg}` : `/${selectedCountry}/${nextSeg}`)
      }
      render()
    },
  }, loginMode === 'client' ? copy.switchToRegister : copy.switchToLogin)

  const form = el(
    'form',
    {
      class: 'login-form',
      onsubmit: async (e) => {
        e.preventDefault()
        errorEl.textContent = ''
        if (!phoneInput.value.trim()) {
          errorEl.textContent = copy.emptyPhone
          return
        }
        if (!isValidPhoneForCountry(phoneInput.value, country.code)) {
          errorEl.textContent = copy.invalidPhone(country)
          return
        }
        submitBtn.disabled = true
        switchBtn.disabled = true
        submitBtn.textContent = copy.wait
        try {
          if (loginMode === 'client') await doLogin('client', phoneInput.value.trim(), undefined, country.code)
          else if (loginMode === 'register') {
            const user = await endpoints.register(phoneInput.value.trim(), country.code)
            setToken(user.token)
            setAuth({ user, loading: false })
          }
          draftPhone = ''
          // setAuth() already called render(), which performs a single
          // window.location.replace(...) when on a /login or /register path.
          if (loginPathCountry()) return
          if (!parseHash().path.startsWith('/song/')) navigate('/')
        } catch (err) {
          errorEl.textContent = err instanceof Error ? err.message : copy.loginErr
        } finally {
          submitBtn.disabled = false
          switchBtn.disabled = false
          submitBtn.textContent = loginMode === 'register' ? copy.submitRegister : copy.submitLogin
        }
      },
    },
    phoneGroup,
    maskHint,
    errorEl,
    submitBtn,
    switchBtn,
  )

  const guestBackBtn = el(
    'button',
    {
      class: 'login-guest-link',
      type: 'button',
      onclick: () => {
        guestLoginOpen = false
        if (loginPathCountry()) {
          // Country login pages are real paths; leave the page instead of a
          // no-op hash navigation.
          window.location.assign(getHostCountry() ? '/' : `/${selectedCountry}/`)
          return
        }
        const { path } = parseHash()
        if (path === '/login' || path === '/register') navigate('/')
        else render()
      },
    },
    copy.backToPlayer,
  )

  container.innerHTML = ''
  container.append(
    el(
      'div',
      { class: 'login-screen' },
      el(
        'div',
        { class: 'login-box' },
        el(
          'div',
          { class: 'login-brand' },
          icon('music'),
          el('h1', {}, 'Mi Ritmo'),
          el('p', {}, loginMode === 'register' ? copy.registerSubtitle : copy.loginSubtitle),
        ),
        form,
        guestBackBtn,
      ),
    ),
  )
}

function renderAdminLogin(container) {
  const usernameInput = el('input', { class: 'form-input', type: 'text', name: 'username', placeholder: 'Usuário ou e-mail', autofocus: true, autocomplete: 'username', required: true })
  const passwordInput = el('input', { class: 'form-input', type: 'password', name: 'password', placeholder: 'Senha', autocomplete: 'current-password', required: true })
  const errorEl = el('p', { class: 'login-error', role: 'alert', 'aria-live': 'polite' })
  const submitBtn = el('button', { class: 'login-submit', type: 'submit' }, 'Entrar no painel')
  const form = el('form', {
    class: 'login-form admin-login-form',
    onsubmit: async (event) => {
      event.preventDefault()
      errorEl.textContent = ''
      if (!usernameInput.value.trim() || !passwordInput.value) {
        errorEl.textContent = 'Informe seu usuário e senha.'
        return
      }
      submitBtn.disabled = true
      submitBtn.textContent = 'Verificando…'
      try {
        await doLogin('admin', usernameInput.value.trim(), passwordInput.value)
        window.location.replace('/#/admin')
      } catch (err) {
        errorEl.textContent = err instanceof Error ? err.message : 'Não foi possível entrar.'
      } finally {
        submitBtn.disabled = false
        submitBtn.textContent = 'Entrar no painel'
      }
    },
  }, usernameInput, passwordInput, errorEl, submitBtn)

  container.innerHTML = ''
  container.append(el('div', { class: 'login-screen admin-login-screen' },
    el('div', { class: 'login-box admin-login-box' },
      el('div', { class: 'login-brand' }, icon('settings'), el('h1', {}, 'Painel administrativo'), el('p', {}, 'Acesso restrito à equipe autorizada')),
      form,
      el('a', { class: 'login-admin-link admin-login-back', href: '/' }, 'Voltar ao acesso dos clientes'),
    ),
  ))
}

function renderCountrySelector(container) {
  document.documentElement.lang = 'pt-BR'
  document.title = 'Mi Ritmo — Escolha seu país'
  const countryUrls = getCountryUrls()
  const cards = Object.values(COUNTRIES)
    .filter((c) => Boolean(countryUrls[c.code]))
    .map((c) => el(
      'a',
      { class: 'country-selector-card', href: countryUrls[c.code] },
      el('div', {},
        el('p', { class: 'country-selector-name' }, c.name),
        el('p', { class: 'country-selector-meta' }, `${c.lang === 'es' ? 'Español' : 'Português'} · ${c.dial}`),
      ),
      icon('next'),
    ))

  container.innerHTML = ''
  container.append(
    el('div', { class: 'login-screen' },
      el('div', { class: 'login-box' },
        el('div', { class: 'login-brand' },
          icon('music'),
          el('h1', {}, 'Mi Ritmo'),
          el('p', {}, 'Escolha o catálogo do seu país para ouvir música grátis'),
        ),
        el('div', { class: 'country-selector-list' }, ...cards),
        auth.user?.isAdmin
          ? el('a', { class: 'login-admin-link', href: '/#/admin' }, 'Abrir painel administrativo')
          : null,
      ),
    ),
  )
}

let playlistsCache = []
let menuOpen = false

function clearCountryScopedState() {
  sessionEpoch++
  libData = null
  libLoading = false
  playlistsCache = []
  searchSeq++
  searchResults = null
  player.clearSession()
}

async function loadPlaylists() {
  if (!getToken() || !auth.user) return
  const epoch = sessionEpoch
  let result = []
  try { result = (await endpoints.playlists()) ?? [] } catch { /* show an empty list */ }
  if (epoch !== sessionEpoch) return
  playlistsCache = result
  if (auth.user) render()
}

function sidebarContent(onNavigate) {
  const { path } = parseHash()
  const isActive = (p) => (p === '/' ? path === '/' : path.startsWith(p))

  const nav = (to, label, ic) =>
    el(
      'button',
      { class: `nav-link ${isActive(to) ? 'active' : ''}`, onclick: () => { onNavigate?.(); navigate(to) } },
      icon(ic),
      label,
    )

  const isMainMode = getAppMode() === 'main'
  const isCountryMode = getAppMode() === 'country'

  return el(
    'div',
    { class: 'sidebar-content' },
    el(
      'div',
      { class: 'sidebar-header' },
      el('span', { class: 'sidebar-brand' }, icon('music'), 'Mi Ritmo'),
      el('button', { class: 'sidebar-close', 'aria-label': 'Fechar', onclick: onNavigate }, icon('x')),
    ),
    el(
      'div',
      { class: 'sidebar-scroll' },
      isMainMode
        ? el(
            'nav',
            { class: 'sidebar-nav' },
            auth.user?.isAdmin ? nav('/admin', 'Administração', 'settings') : null,
            el('a', { class: 'nav-link', href: '/' }, icon('home'), 'Países'),
          )
        : el(
            'nav',
            { class: 'sidebar-nav' },
            nav('/', 'Início', 'home'),
            nav('/search', 'Buscar', 'search'),
            nav('/library', 'Sua Biblioteca', 'library'),
            nav('/artists', 'Artistas', 'music'),
            nav('/recommendations', 'Para você', 'heart'),
            nav('/liked', 'Curtidas', 'heart'),
            nav('/history', 'Histórico', 'clock'),
            nav('/downloads', 'Downloads', 'download'),
            auth.user?.isAdmin && !isCountryMode ? nav('/admin', 'Administração', 'settings') : null,
          ),
      isMainMode ? null : el('div', { class: 'sidebar-playlists-label' }, el('span', {}, 'Playlists'), el('span', { html: icons.list })),
      isMainMode
        ? null
        : el(
            'div',
            { class: 'sidebar-playlists' },
            !auth.user
              ? el('p', { class: 'playlists-empty' }, 'Entre para criar playlists')
              : (playlistsCache ?? []).length === 0
                ? el('p', { class: 'playlists-empty' }, 'Nenhuma playlist ainda')
                : playlistsCache.map((pl) =>
                    el(
                      'button',
                      { class: `playlist-link ${path === `/playlist/${pl.id}` ? 'active' : ''}`, onclick: () => { onNavigate?.(); navigate(`/playlist/${pl.id}`) } },
                      pl.name,
                    ),
                  ),
          ),
    ),
    el(
      'div',
      { class: 'sidebar-footer' },
      auth.user
        ? el(
            'div',
            { class: 'sidebar-user' },
            el('div', { class: 'sidebar-user-info' },
              el('p', { class: 'sidebar-user-name' }, auth.user?.name ?? auth.user?.username ?? ''),
              el('p', { class: 'sidebar-user-handle' }, auth.user?.username ? `@${auth.user.username}` : (auth.user?.phone ? formatPhoneDisplay(auth.user.phone, auth.user.country) : '')),
            ),
            el('div', { style: 'display:flex;gap:4px' },
              el('button', { class: 'icon-btn', 'aria-label': 'Configurações', onclick: () => { onNavigate?.(); navigate('/settings') } }, icon('settings')),
              el('button', { class: 'icon-btn', 'aria-label': 'Sair', onclick: () => { onNavigate?.(); doLogout() } }, icon('logout')),
            ),
          )
        : el(
            'div',
            { class: 'sidebar-guest' },
            el(
              'div',
              { class: 'sidebar-guest-actions' },
              el('button', { class: 'btn-primary', type: 'button', onclick: () => { onNavigate?.(); openLoginScreen('client') } }, 'Entrar'),
              el('button', { class: 'btn-secondary', type: 'button', onclick: () => { onNavigate?.(); openLoginScreen('register') } }, 'Criar conta'),
            ),
          ),
    ),
  )
}

function mobileNavigation() {
  const { path } = parseHash()
  const destinations = getAppMode() === 'main'
    ? [['/admin', 'Administração', 'settings'], ['/settings', 'Configurações', 'settings']]
    : [
        ['/', 'Início', 'home'], ['/search', 'Buscar', 'search'],
        ['/library', 'Biblioteca', 'library'], ['/recommendations', 'Para você', 'heart'],
      ]
  return el('nav', { class: 'mobile-nav', 'aria-label': 'Navegação principal' },
    ...destinations.map(([to, label, ic]) => el('button', {
      class: `mobile-nav-item ${path === to ? 'active' : ''}`,
      'aria-current': path === to ? 'page' : null,
      onclick: () => navigate(to),
    }, icon(ic), el('span', {}, label))),
  )
}

// playerProgress clamps the raw timeupdate value to the track length, which is
// unknown (0) until the browser reports a duration.
function playerProgress() {
  const { current, progress, duration } = player.getPlayerState()
  const total = player.resolveDuration(duration, current?.duration ?? 0)
  const position = Number.isFinite(progress) ? Math.min(Math.max(progress, 0), total) : 0
  return { total, position, percent: total > 0 ? (position / total) * 100 : 0 }
}

// progressTrack builds the seekable bar; the returned refs let updateBarInPlace
// move it without re-rendering the player.
function progressTrack(refs) {
  const { total, position, percent } = playerProgress()
  const fill = el('div', { class: 'progress-fill', style: `width:${percent}%` })
  const cur = el('span', { class: 'progress-time' }, fmtDuration(position))
  const dur = el('span', { class: 'progress-time' }, fmtDuration(total))
  const track = el(
    'div',
    { class: 'progress-track', role: 'slider', 'aria-valuemin': 0, 'aria-valuemax': total, 'aria-valuenow': position },
    fill,
  )
  refs.fill = fill
  refs.cur = cur
  refs.dur = dur
  refs.track = track
  return { track, fill, cur, dur }
}

function bottomBar(refs) {
  const { current, playing, volume, shuffle, repeat } = player.getPlayerState()
  if (!current) return null

  const { track, cur: curTime, dur: durTime } = progressTrack(refs)

  const likeBtn = el(
    'button',
    { class: `icon-btn ${current.liked ? 'liked' : ''}`, style: current.liked ? 'color:var(--accent)' : '', 'aria-label': current.liked ? 'Descurtir' : 'Curtir', 'aria-pressed': current.liked ? 'true' : 'false', onclick: (e) => { e.stopPropagation(); toggleLikeCurrent() } },
    icon('heart'),
  )

  const volIcon = el('span', { class: 'vol-icon' }, volume === 0 ? icon('volumeX') : icon('volume'))
  refs.volIcon = volIcon
  const volInput = el('input', {
    class: 'volume-slider',
    type: 'range',
    min: 0,
    max: 1,
    step: 0.01,
    value: volume,
    'aria-label': 'Volume',
    oninput: (e) => player.setVolume(parseFloat(e.target.value)),
  })
  refs.volInput = volInput

  const openFullscreen = () => {
    fullscreenReturnTarget = document.activeElement
    player.setFullScreen(true)
    scheduleFullscreenFocus(true)
  }

  return el(
    'div',
    { class: 'bottom-bar' },
    el(
      'div',
      { class: 'now-playing' },
      el('button', { class: 'now-playing-open', type: 'button', 'aria-label': `Abrir player: ${current.title}`, onclick: openFullscreen },
        el('img', { class: 'now-playing-art', src: artworkUrl(current.id, 64), alt: '' }),
        el('div', { class: 'now-playing-info' },
          el('p', { class: 'now-playing-title' }, current.title),
          el('p', { class: 'now-playing-artist' }, current.artist || 'Desconhecido'),
        ),
      ),
      likeBtn,
      downloadButton(current),
    ),
    el(
      'div',
      { class: 'player-controls' },
      el(
        'div',
        { class: 'player-buttons' },
        el('button', { class: `player-btn ${shuffle ? 'active' : ''}`, 'aria-label': 'Aleatório', 'aria-pressed': shuffle ? 'true' : 'false', onclick: player.toggleShuffle }, icon('shuffle')),
        el('button', { class: 'player-btn', 'aria-label': 'Anterior', onclick: player.prev }, icon('prev')),
        el('button', { class: 'player-btn', 'aria-label': 'Retroceder 5 segundos', onclick: () => player.seekBy(-5) }, icon('rewind5')),
        el('button', { class: 'player-btn-main', 'aria-label': playing ? 'Pausar' : 'Tocar', 'aria-pressed': playing ? 'true' : 'false', onclick: player.togglePlay }, playing ? icon('pause') : icon('play')),
        el('button', { class: 'player-btn', 'aria-label': 'Avançar 5 segundos', onclick: () => player.seekBy(5) }, icon('forward5')),
        el('button', { class: 'player-btn', 'aria-label': 'Próxima', onclick: player.next }, icon('next')),
        el('button', { class: `player-btn ${repeat ? 'active' : ''}`, 'aria-label': 'Repetir', 'aria-pressed': repeat ? 'true' : 'false', onclick: player.toggleRepeat }, icon('repeat')),
      ),
      el(
        'div',
        { class: 'player-progress' },
        curTime,
        track,
        durTime,
      ),
    ),
    el(
      'div',
      { class: 'player-volume' },
      volIcon,
      volInput,
      el('button', { class: 'icon-btn', 'aria-label': 'Fila', onclick: () => navigate('/queue') }, icon('list')),
      el('button', { class: 'icon-btn', 'aria-label': 'Tela cheia', onclick: openFullscreen }, icon('max')),
    ),
  )
}

let seekDrag = null

function seekToClientX(clientX, track) {
  if (!track) return
  const rect = track.getBoundingClientRect()
  if (rect.width === 0) return
  const { total } = playerProgress()
  if (total === 0) return
  const ratio = Math.min(Math.max((clientX - rect.left) / rect.width, 0), 1)
  player.seek(ratio * total)
  updateBarInPlace()
}

document.addEventListener('pointerdown', (e) => {
  if (e.pointerType === 'mouse' && e.button !== 0) return
  const track = e.target.closest && e.target.closest('.progress-track')
  if (!track) return
  seekDrag = { pointerId: e.pointerId, track }
  track.classList.add('dragging')
  seekToClientX(e.clientX, track)
  try {
    track.setPointerCapture(e.pointerId)
  } catch {
    /* not supported */
  }
  e.preventDefault()
})

document.addEventListener('pointermove', (e) => {
  if (seekDrag && e.pointerId === seekDrag.pointerId) seekToClientX(e.clientX, seekDrag.track)
})

function endSeekDrag(e) {
  if (!seekDrag || e.pointerId !== seekDrag.pointerId) return
  seekToClientX(e.clientX, seekDrag.track)
  seekDrag.track.classList.remove('dragging')
  seekDrag = null
}

document.addEventListener('pointerup', endSeekDrag)
document.addEventListener('pointercancel', endSeekDrag)

async function toggleLikeCurrent() {
  if (requireClientAccount('Entre com sua conta para curtir músicas.')) return
  const state = player.getPlayerState()
  if (!state.current) return
  const wasLiked = state.current.liked
  const next = !wasLiked
  player.setLiked(next)
  try {
    if (next) await endpoints.like(state.current.id)
    else await endpoints.unlike(state.current.id)
  } catch (err) {
    player.setLiked(wasLiked)
    console.error('Falha ao alternar curtida:', err)
  }
  refreshPlayerBar()
}

let fullscreenReturnTarget = null
let fullscreenFocusRequest = 0

function focusFullscreenDialog(preferredLabel) {
  const dialog = document.querySelector('.fullscreen-player[role="dialog"]')
  if (!dialog) return false
  const buttons = [...dialog.querySelectorAll('button:not([disabled])')]
  const target = (preferredLabel === 'fullscreen-main' && dialog.querySelector('.fullscreen-btn-main'))
    || buttons.find((button) => button.getAttribute('aria-label') === preferredLabel)
    || dialog.querySelector('button[aria-label="Fechar"]')
    || dialog
  target.focus()
  return true
}

function scheduleFullscreenFocus(opening, preferredLabel = null) {
  const request = ++fullscreenFocusRequest
  let frames = 30
  const attempt = () => {
    if (request !== fullscreenFocusRequest) return
    if (player.getPlayerState().fullScreen !== opening) return
    if (opening) {
      if (focusFullscreenDialog(preferredLabel || 'Fechar')) return
    } else {
      const target = (fullscreenReturnTarget?.isConnected && fullscreenReturnTarget)
        || document.querySelector('.now-playing-open')
      if (target) {
        target.focus()
        fullscreenReturnTarget = null
        return
      }
    }
    if (frames-- > 0) requestAnimationFrame(attempt)
  }
  requestAnimationFrame(attempt)
}

function closeFullscreen() {
  player.setFullScreen(false)
  scheduleFullscreenFocus(false)
}

function fullscreenPlayer(refs) {
  const { current, playing, shuffle, repeat } = player.getPlayerState()
  if (!current) return null

  const { track, cur: curTime, dur: durTime } = progressTrack(refs)

  return el(
    'div',
    { class: 'fullscreen-player', role: 'dialog', 'aria-modal': 'true', 'aria-label': 'Player de música', tabindex: '-1' },
    el(
      'div',
      { class: 'fullscreen-top' },
        el('button', { class: 'icon-btn', 'aria-label': 'Fechar', onclick: closeFullscreen }, icon('chevronDown')),
        el(
          'div',
          { class: 'fullscreen-actions' },
          downloadButton(current),
          el('button', { class: 'icon-btn', 'aria-label': 'Fila', onclick: () => { closeFullscreen(); navigate('/queue') } }, icon('list')),
        ),
    ),
    el(
      'div',
      { class: 'fullscreen-content' },
      el('img', { class: 'fullscreen-art', src: artworkUrl(current.id, 640), alt: 'Capa da música' }),
      el(
        'div',
        { class: 'fullscreen-track-info' },
        el('div', { style: 'min-width:0' },
          el('h2', { class: 'fullscreen-title' }, current.title),
          el('p', { class: 'fullscreen-artist' }, current.artist || 'Desconhecido'),
        ),
        el(
          'button',
          { class: `btn-icon-lg ${current.liked ? 'liked' : ''}`, 'aria-label': current.liked ? 'Descurtir' : 'Curtir', 'aria-pressed': current.liked ? 'true' : 'false', onclick: toggleLikeCurrent },
          icon('heart'),
        ),
      ),
      el(
        'div',
        { class: 'player-progress' },
        curTime,
        track,
        durTime,
      ),
      el(
        'div',
        { class: 'fullscreen-transport' },
        // The transport row carries only the playback controls, so the play
        // button is the exact centre of it. Shuffle and repeat live on their
        // own centred row underneath: they change how the queue is read, not
        // what is playing right now.
        el(
          'div',
          { class: 'fullscreen-buttons' },
          el('button', { class: 'player-btn', 'aria-label': 'Anterior', onclick: player.prev }, icon('prev')),
          el('button', { class: 'player-btn', 'aria-label': 'Retroceder 5 segundos', onclick: () => player.seekBy(-5) }, icon('rewind5')),
          el('button', { class: `fullscreen-btn-main ${playing ? 'is-playing' : ''}`, 'aria-label': playing ? 'Pausar' : 'Tocar', 'aria-pressed': playing ? 'true' : 'false', onclick: player.togglePlay }, playing ? icon('pause') : icon('play')),
          el('button', { class: 'player-btn', 'aria-label': 'Avançar 5 segundos', onclick: () => player.seekBy(5) }, icon('forward5')),
          el('button', { class: 'player-btn', 'aria-label': 'Próxima', onclick: player.next }, icon('next')),
        ),
        el(
          'div',
          { class: 'fullscreen-extras' },
          el('button', { class: `player-btn ${shuffle ? 'active' : ''}`, 'aria-label': 'Aleatório', 'aria-pressed': shuffle ? 'true' : 'false', onclick: player.toggleShuffle }, icon('shuffle')),
          el('button', { class: `player-btn ${repeat ? 'active' : ''}`, 'aria-label': 'Repetir', 'aria-pressed': repeat ? 'true' : 'false', onclick: player.toggleRepeat }, icon('repeat')),
        ),
      ),
    ),
  )
}

// ---------- Notification inbox ----------
function notificationInbox() {
  let requestSeq = 0
  const panel = el('section', { class: 'notification-inbox', 'aria-label': 'Notificações', hidden: true })
  const content = el('div', { class: 'notification-inbox-list', 'aria-live': 'polite' })
  const button = el('button', { class: 'icon-btn notification-bell', type: 'button', 'aria-label': 'Notificações', 'aria-expanded': 'false' }, icon('bell'))
  button.addEventListener('click', async () => {
    const sequence = ++requestSeq
    const opening = panel.hidden
    panel.hidden = !opening
    button.setAttribute('aria-expanded', String(opening))
    if (!opening) return
    const owner = auth.user?.id
    content.replaceChildren(el('p', { class: 'settings-text' }, 'Carregando notificações…'))
    try {
      const items = await api.get('/api/notifications')
      if (sequence !== requestSeq || !panel.isConnected || auth.user?.id !== owner || panel.hidden) return
      content.replaceChildren()
      if (!items.length) content.append(el('p', { class: 'settings-text' }, 'Nenhuma notificação por enquanto.'))
      for (const item of items) {
        const card = el('article', { class: 'notification-inbox-item' }, el('strong', {}, item.title), el('p', {}, item.body), el('time', { datetime: item.publishedAt }, new Date(item.publishedAt).toLocaleString()))
        try {
          const target = new URL(item.url, window.location.origin)
          const safeLocal = item.url.startsWith('/') && !item.url.startsWith('//') && !item.url.includes('\\') && target.origin === window.location.origin
          const safeExternal = target.protocol === 'https:' && !target.username && !target.password
          if (item.url !== '/' && (safeLocal || (safeExternal && /^https:\/\//i.test(item.url)))) card.append(el('a', { href: target.href, target: '_blank', rel: 'noopener noreferrer' }, 'Abrir link'))
        } catch { /* Invalid links are not displayed. */ }
        content.append(card)
      }
    } catch (error) {
      if (sequence === requestSeq && panel.isConnected && auth.user?.id === owner && !panel.hidden) content.replaceChildren(el('p', { class: 'settings-text' }, error.message || 'Não foi possível carregar as notificações.'))
    }
  })
  panel.append(el('div', { class: 'notification-inbox-heading' }, el('h2', {}, 'Notificações'), el('button', { class: 'icon-btn', type: 'button', 'aria-label': 'Fechar notificações', onclick: () => { requestSeq++; panel.hidden = true; button.setAttribute('aria-expanded', 'false'); button.focus() } }, icon('x'))), content)
  panel.addEventListener('keydown', event => { if (event.key === 'Escape') { requestSeq++; panel.hidden = true; button.setAttribute('aria-expanded', 'false'); button.focus() } })
  return el('div', { class: 'notification-inbox-wrap' }, button, panel)
}

// ---------- Render ----------

// accountCountrySlug is the catalog country of the signed-in client, or null
// for guests and admins. A logged-in client is locked to this country: the URL
// never changes it, matching the server, which ignores X-Country/?country= for
// authenticated requests.
function accountCountrySlug() {
  if (!auth.user || auth.user.isAdmin) return null
  const code = auth.user.country || detectCountryFromPhone(auth.user.phone || '')
  return COUNTRIES[code] ? code : null
}

function render() {
  const activeHostCountry = getHostCountry()
  const mode = getAppMode()
  if (activeHostCountry) {
    selectedCountry = activeHostCountry
    setGuestCountry(activeHostCountry)
  }

  // Keep the UI on the account country while signed in, and make the address
  // bar agree so a shared link cannot pull the client into another catalog.
  const lockedCountry = accountCountrySlug()
  if (lockedCountry && !activeHostCountry) {
    if (selectedCountry !== lockedCountry) {
      selectedCountry = lockedCountry
      libData = null
      libLoading = false
      searchResults = null
    }
    setGuestCountry(lockedCountry)
    const expectedPath = `/${lockedCountry}`
    const canonicalRest = canonicalDetailPattern.exec(window.location.pathname)
    if (loginPathCountry() || /^\/(br|mx|co)\/?$/.test(window.location.pathname) || canonicalRest) {
      const target = canonicalRest ? `/${lockedCountry}${canonicalRest[0].replace(/^\/[^/]+/, '')}` : expectedPath
      if (window.location.pathname.replace(/\/$/, '') !== target.replace(/\/$/, '')) {
        window.history.replaceState({}, '', target + window.location.search + window.location.hash)
      }
    }
  }
  const interfaceCountry = COUNTRIES[selectedCountry] || COUNTRIES.br
  document.documentElement.lang = interfaceCountry.lang === 'es' ? 'es' : 'pt-BR'
  if (auth.loading) {
    root.innerHTML = ''
    root.append(el('div', { class: 'loading-screen' }, icon('music'), 'Carregando…'))
    return
  }

  if (window.__pmPlatform.onAdminLogin()) {
    if (auth.user?.isAdmin) {
      window.location.replace('/#/admin')
      return
    }
    renderAdminLogin(root)
    return
  }

  const currentRoute = parseHash().path
  if (mode === 'main') {
    if (currentRoute === '/admin' || currentRoute === '/settings') {
      if (!auth.user) {
        window.location.assign('/admin/login')
        return
      }
      if (!auth.user.isAdmin) {
        renderCountrySelector(root)
        return
      }
    } else {
      renderCountrySelector(root)
      return
    }
  }

  if (mode === 'country' && currentRoute === '/admin') {
    navigate('/')
    return
  }

  const pathCountry = loginPathCountry()
  if (pathCountry && (auth.user || !guestLoginOpen)) {
    selectedCountry = pathCountry
    setGuestCountry(selectedCountry)
  }
  const onLoginPath = Boolean(pathCountry)
  if (onLoginPath) {
    if (auth.user) {
      // Signed-in users are locked to their account country; redirect once
      // without letting concurrent render() calls abort the navigation.
      if (!leavingLoginPath) {
        leavingLoginPath = true
        window.location.replace(activeHostCountry ? '/' : `/${selectedCountry}/`)
      }
      return
    }
    const segs = String(window.location.pathname || '').split('/').filter(Boolean)
    const modeSeg = activeHostCountry ? segs[0] : segs[1]
    loginMode = modeSeg?.toLowerCase() === 'register' ? 'register' : 'client'
    renderLogin(root)
    return
  }
  if (!auth.user && (guestLoginOpen || currentRoute === '/login' || currentRoute === '/register')) {
    if (!guestLoginOpen) {
      loginMode = currentRoute === '/register' ? 'register' : 'client'
      guestLoginOpen = true
    }
    renderLogin(root)
    return
  }

  if (auth.user && (currentRoute === '/login' || currentRoute === '/register')) {
    navigate('/')
    return
  }

  const onNavigate = () => {
    menuOpen = false
    render()
  }

  const pageEl = el('div', { class: 'page' })
  barHost = el('div')
  fullHost = el('div')

  const app = el(
    'div',
    { class: 'app-shell' },
    el(
      'div',
      { class: 'app-body' },
      el('aside', { class: 'sidebar' }, sidebarContent(onNavigate)),
      el(
        'main',
        { class: 'main-area' },
        el(
          'div',
          { class: 'mobile-topbar' },
          el('button', { class: 'icon-btn topbar-menu', 'aria-label': 'Abrir menu', onclick: () => { menuOpen = true; render() } }, icon('menu')),
          el('span', {}, icon('music'), 'Mi Ritmo'),
          auth.user ? installButton() : null,
          auth.user
            ? notificationInbox()
            : el('button', { class: 'mobile-login-btn', type: 'button', onclick: () => openLoginScreen('client') }, 'Entrar'),
        ),
        pageEl,
      ),
    ),
    barHost,
    mobileNavigation(),
    fullHost,
  )

  root.innerHTML = ''
  root.append(app)

  if (menuOpen) {
    root.append(
      el(
        'div',
        { class: 'mobile-overlay open' },
        el('div', { class: 'mobile-overlay-backdrop', onclick: onNavigate }),
        el('aside', { class: 'mobile-sidebar' }, sidebarContent(onNavigate)),
      ),
    )
  }

  const { path, params } = parseHash()
  const { fn, params: routeParams } = matchRoute(path)
  // Detail renderers set their own title once the catalogue answers; every
  // other screen falls back to the catalogue title.
  if (path.startsWith('/admin')) setDocumentTitle('Administração')
  else if (!/^\/(song|album|artist|category)\/[^/]+$/.test(path)) setDocumentTitle(null)
  void fn(pageEl, routeParams)

  renderPlayerBar()
}

let barKey = null
let barRefs = null
// Hosts for the bottom bar and the fullscreen player, owned by render().
let barHost = null
let fullHost = null

function structuralKey() {
  const s = player.getPlayerState()
  return [s.fullScreen, s.current?.id ?? '', s.playing, s.shuffle, s.repeat, s.current?.liked ?? false].join('|')
}

function renderPlayerBar() {
  if (!barHost || !fullHost) return
  const { fullScreen } = player.getPlayerState()
  barHost.innerHTML = ''
  fullHost.innerHTML = ''
  barRefs = { fill: null, cur: null, dur: null, volIcon: null, volInput: null }
  const bar = fullScreen ? fullscreenPlayer(barRefs) : bottomBar(barRefs)
  if (bar) (fullScreen ? fullHost : barHost).append(bar)
  barKey = structuralKey()
  updateBarInPlace()
}

function updateBarInPlace() {
  if (!barRefs) return
  const s = player.getPlayerState()
  const { total, position, percent } = playerProgress()
  if (barRefs.fill) barRefs.fill.style.width = `${percent}%`
  if (barRefs.cur) barRefs.cur.textContent = fmtDuration(position)
  if (barRefs.dur) barRefs.dur.textContent = fmtDuration(total)
  if (barRefs.track) {
    barRefs.track.setAttribute('aria-valuemax', String(Math.round(total)))
    barRefs.track.setAttribute('aria-valuenow', String(Math.round(position)))
  }
  if (barRefs.volIcon) {
    const want = s.volume === 0 ? 'volumeX' : 'volume'
    const cur = barRefs.volIcon.firstElementChild?.dataset?.icon ?? ''
    if (cur !== want) {
      barRefs.volIcon.innerHTML = icons[want]
      const svg = barRefs.volIcon.firstElementChild
      if (svg) svg.dataset.icon = want
    }
  }
  if (barRefs.volInput && Math.abs(parseFloat(barRefs.volInput.value) - s.volume) > 0.005) {
    barRefs.volInput.value = String(s.volume)
  }
}

let barRenderTimer = null
function refreshPlayerBar() {
  const key = structuralKey()
  if (key !== barKey) {
    if (barRenderTimer) return
    const activeElement = document.activeElement
    const activeDialogLabel = player.getPlayerState().fullScreen && activeElement?.closest('.fullscreen-player')
      ? (activeElement.classList.contains('fullscreen-btn-main') ? 'fullscreen-main' : activeElement.getAttribute('aria-label'))
      : null
    barRenderTimer = setTimeout(() => {
      barRenderTimer = null
      renderPlayerBar()
      if (activeDialogLabel) focusFullscreenDialog(activeDialogLabel)
    }, 50)
    return
  }
  updateBarInPlace()
  syncPagePlayerState()
}

let lastPageStateKey = null

function syncPagePlayerState() {
  const s = player.getPlayerState()
  const key = `${s.current?.id ?? ''}|${s.currentIndex}|${s.current?.liked ?? false}`
  if (key === lastPageStateKey) return
  lastPageStateKey = key

  const currentId = s.current?.id

  const list = document.querySelector('.track-list')
  if (list && currentId) {
    const oldWrap = list.querySelector('.queue-track-wrap')
    if (oldWrap) {
      const row = oldWrap.querySelector('.track-row')
      if (row) oldWrap.replaceWith(row)
    }
    const target = list.querySelector(`.track-row[data-song-id="${CSS.escape(currentId)}"]`)
    if (target && !target.closest('.queue-track-wrap')) {
      // Substitui a linha pelo wrapper e move a linha para dentro depois
      // (anexar primeiro moveria a linha e o replaceWith falharia).
      const wrap = el('div', { class: 'queue-track-wrap' }, currentMarker())
      target.replaceWith(wrap)
      wrap.append(target)
    }
  }

  const likedById = new Map()
  for (const q of s.queue) likedById.set(q.id, q.liked)
  if (s.current) likedById.set(s.current.id, s.current.liked)
  document.querySelectorAll('.track-row').forEach((row) => {
    const id = row.dataset.songId
    if (!id) return
    row.classList.toggle('playing', id === currentId)
    const liked = likedById.get(id)
    if (liked === undefined) return
    const isLiked = !!liked
    const likeBtn = row.querySelector('.track-like')
    if (!likeBtn) return
    likeBtn.classList.toggle('liked', isLiked)
    likeBtn.setAttribute('aria-label', isLiked ? 'Descurtir' : 'Curtir')
    likeBtn.setAttribute('aria-pressed', String(isLiked))
  })
}

player.subscribe(refreshPlayerBar)

document.addEventListener('keydown', (e) => {
  const dialog = document.querySelector('.fullscreen-player[role="dialog"]')
  if (dialog && e.key === 'Escape') {
    e.preventDefault()
    closeFullscreen()
    return
  }
  if (dialog && e.key === 'Tab') {
    const focusable = [...dialog.querySelectorAll('button:not([disabled])')]
    if (focusable.length) {
      const first = focusable[0]
      const last = focusable[focusable.length - 1]
      if (e.shiftKey && (document.activeElement === first || !dialog.contains(document.activeElement))) {
        e.preventDefault()
        last.focus()
      } else if (!e.shiftKey && (document.activeElement === last || !dialog.contains(document.activeElement))) {
        e.preventDefault()
        first.focus()
      }
    } else {
      e.preventDefault()
      dialog.focus()
    }
    return
  }
  if (e.altKey || e.ctrlKey || e.metaKey) return
  if (e.key === 'Escape' && menuOpen) {
    menuOpen = false
    render()
    return
  }
  const t = e.target
  // Elementos interativos têm atalhos nativos próprios (espaço/arrows ativam
  // botões e links). Sem esta exclusão, Espaço num botão focado dispararia o
  // clique nativo E o toggle do player — duplo-disparo.
  if (t && (t.tagName === 'INPUT' || t.tagName === 'TEXTAREA' || t.tagName === 'SELECT' || t.tagName === 'BUTTON' || t.tagName === 'A' || t.isContentEditable)) return
  const s = player.getPlayerState()
  if (!s.current) return
  switch (e.key) {
    case 'ArrowLeft':
      e.preventDefault()
      player.seekBy(-5)
      break
    case 'ArrowRight':
      e.preventDefault()
      player.seekBy(5)
      break
    case 'ArrowUp':
      e.preventDefault()
      player.setVolume(Math.min(1, s.volume + 0.1))
      break
    case 'ArrowDown':
      e.preventDefault()
      player.setVolume(Math.max(0, s.volume - 0.1))
      break
    case ' ':
      e.preventDefault()
      player.togglePlay()
      break
  }
})

window.addEventListener('popstate', () => {
  const nextCountry = getHostCountry() || resolveCountrySlug(window.location.pathname, window.location.hash) || getGuestCountry() || 'br'
  const changed = selectedCountry !== nextCountry
  selectedCountry = nextCountry
  setGuestCountry(selectedCountry)
  if (changed) clearCountryScopedState()
  render()
  if (auth.user && changed) void loadPlaylists()
})
window.addEventListener('hashchange', render)
window.addEventListener(RERENDER_EVENT, render)
window.addEventListener(PLAYLISTS_CHANGED_EVENT, () => {
  if (auth.user) void loadPlaylists()
})

void refreshAuth()
