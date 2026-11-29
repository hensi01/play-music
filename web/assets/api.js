const AUTH_HEADER = 'X-ND-Authorization'
const PUSH_UNAVAILABLE_HEADER = 'X-Mi-Ritmo-Push-Unavailable'
const GUEST_COUNTRY_KEY = 'pm_guest_country'
export const TOKEN_KEY = 'pm_token'

// UI events other modules dispatch on window. They live here so a typo cannot
// silently stop a listener from firing.
export const RERENDER_EVENT = 'pm:rerender'
export const UNAUTHORIZED_EVENT = 'pm:unauthorized'
export const PLAYLISTS_CHANGED_EVENT = 'pm:playlists-changed'
export const QUALIFIED_LISTEN_EVENT = 'pm:qualified-listen'
export const ACTIVATION_REQUIRED_EVENT = 'pm:activation-required'

// The ChatGPT/Codex preview browser cannot grant notification permission, so the
// server lets it skip the push gate.
export function isChatGPTBrowser() {
  if (typeof window === 'undefined' || typeof navigator === 'undefined') return false
  return new URLSearchParams(window.location?.search || '').get('chatgpt') === '1' ||
    /ChatGPT|Codex Browser/i.test(navigator.userAgent || '')
}

export function getToken() {
  return localStorage.getItem(TOKEN_KEY)
}

export function setToken(token) {
  if (token) localStorage.setItem(TOKEN_KEY, token)
  else localStorage.removeItem(TOKEN_KEY)
}

// decodeBase64URL decodes the URL-safe base64 alphabet JWTs and VAPID keys use.
export function decodeBase64URL(value) {
  const padded = value.replace(/-/g, '+').replace(/_/g, '/').padEnd(Math.ceil(value.length / 4) * 4, '=')
  return Uint8Array.from(atob(padded), (c) => c.charCodeAt(0))
}

// jwtClaims decodes a JWT payload without verifying it: the server verifies
// every request, this is only for local UI decisions.
function jwtClaims(token) {
  const payload = (token || '').split('.')[1]
  if (!payload) return null
  try {
    return JSON.parse(new TextDecoder().decode(decodeBase64URL(payload)))
  } catch {
    return null
  }
}

// tokenUserId is the `uid` claim of the current token, or null.
export function tokenUserId() {
  return jwtClaims(getToken())?.uid || null
}

// tokenExpiry is the `exp` claim in milliseconds, or null when absent.
export function tokenExpiry(token) {
  const exp = jwtClaims(token)?.exp
  return typeof exp === 'number' ? exp * 1000 : null
}

// Resolves a path against the configured API base URL (see window.__APP_CONFIG__).
function resolve(path) {
  const base = (readAppConfig().baseURL || '').replace(/\/+$/, '')
  return base + path
}

// errorMessage is the server's `error` field, or fallback when the body is not
// JSON. Every failed response reports through it.
async function errorMessage(res, fallback) {
  try {
    const body = await res.json()
    if (body?.error) return body.error
  } catch {
    /* not json */
  }
  return fallback
}

export function getGuestCountry() {
  if (typeof window === 'undefined') return 'br'
  const slug = resolveCountrySlug(window.location?.pathname, window.location?.hash)
  if (slug) return slug
  try {
    const saved = localStorage.getItem(GUEST_COUNTRY_KEY)
    if (saved && COUNTRIES[saved]) return saved
  } catch {
    /* ignore storage failures */
  }
  return 'br'
}

export function setGuestCountry(code) {
  if (!COUNTRIES[code]) return
  try {
    localStorage.setItem(GUEST_COUNTRY_KEY, code)
  } catch {
    /* ignore storage failures */
  }
}

async function apiFetch(path, options = {}) {
  const token = options.anonymous ? null : getToken()
  const headers = new Headers(options.headers)
  if (token) headers.set(AUTH_HEADER, `Bearer ${token}`)
  headers.set('X-Country', getGuestCountry())
  if (isChatGPTBrowser()) headers.set(PUSH_UNAVAILABLE_HEADER, '1')

  const { anonymous, ...fetchOptions } = options
  const res = await fetch(resolve(path), { ...fetchOptions, headers })

  const refreshed = res.headers.get(AUTH_HEADER)
  if (refreshed && token === getToken()) setToken(refreshed)

  if (res.status === 401) {
    if (token && !anonymous && token === getToken()) {
      setToken(null)
      window.dispatchEvent(new Event(UNAUTHORIZED_EVENT))
    }
    throw new Error(await errorMessage(res, 'Não autenticado'))
  }

  if (!res.ok) throw new Error(await errorMessage(res, `HTTP ${res.status}`))

  if (res.status === 204) return undefined
  return res.json()
}

export const api = {
  fetch: apiFetch,
  get: (path) => apiFetch(path),
  post: (path, body) =>
    apiFetch(path, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: body === undefined ? undefined : JSON.stringify(body),
    }),
  put: (path, body) =>
    apiFetch(path, {
      method: 'PUT',
      headers: { 'Content-Type': 'application/json' },
      body: body === undefined ? undefined : JSON.stringify(body),
    }),
  del: (path) => apiFetch(path, { method: 'DELETE' }),
  upload: (path, file) => {
    const fd = new FormData()
    fd.append('photo', file)
    return apiFetch(path, { method: 'POST', body: fd })
  },
}

export const endpoints = {
  me: () => api.get('/api/me'),
  register: (phone, country = 'br') => api.post('/api/register', { phone, country }),
  recommendations: () => api.get('/api/recommendations'),
  qualifiedListen: (songId, playId) => api.post('/api/me/listens', { songId, playId }),
  settings: () => api.get('/api/settings'),
  pushConfig: (options) => apiFetch('/api/push/config', options),
  home: () => api.get('/api/home'),
  search: (q, type = 'all') => api.get(`/api/search?q=${encodeURIComponent(q)}&type=${encodeURIComponent(type)}`),
  categories: () => api.get('/api/categories'),
  category: (id) => api.get(`/api/categories/${id}`),

  albums: () => api.get('/api/albums'),
  album: (id) => api.get(`/api/albums/${id}`),
  artists: () => api.get('/api/artists'),
  artist: (id) => api.get(`/api/artists/${encodeURIComponent(id)}`),
  songs: () => api.get('/api/songs'),
  song: (id) => api.get(`/api/songs/${id}`),

  playlists: () => api.get('/api/playlists'),
  playlist: (id) => api.get(`/api/playlists/${id}`),
  createPlaylist: (name, songIds) => api.post('/api/playlists', { name, songIds }),
  addPlaylistTracks: (id, songIds) => api.post(`/api/playlists/${id}/tracks`, { songIds }),
  removePlaylistTrack: (id, entryId) => api.del(`/api/playlists/${id}/tracks/${entryId}`),

  liked: () => api.get('/api/me/liked'),
  likedAlbums: () => api.get('/api/me/liked/albums'),
  like: (id) => api.put(`/api/me/liked/${id}`),
  unlike: (id) => api.del(`/api/me/liked/${id}`),
  downloads: () => api.get('/api/me/downloads'),
  download: (id) => api.post(`/api/songs/${encodeURIComponent(id)}/download`),
  likeAlbum: (id) => api.put(`/api/me/liked/albums/${id}`),
  unlikeAlbum: (id) => api.del(`/api/me/liked/albums/${id}`),
  history: () => api.get('/api/me/history'),
  registerPlay: (id) => api.post(`/api/me/history/${id}`),

  admin: {
    users: () => api.get('/api/admin/users'),
    createUser: (u) => api.post('/api/admin/users', u),
    updateUser: (id, u) => api.put(`/api/admin/users/${id}`, u),
    deleteUser: (id) => api.del(`/api/admin/users/${id}`),
    categories: () => api.get('/api/admin/categories'),
    category: (id) => api.get(`/api/admin/categories/${id}`),
    createCategory: (name) => api.post('/api/admin/categories', { name }),
    updateCategory: (id, body) => api.put(`/api/admin/categories/${id}`, body),
    deleteCategory: (id) => api.del(`/api/admin/categories/${id}`),
    songs: () => api.get('/api/admin/songs'),
    songsPage: (query) => api.get(`/api/admin/songs?${new URLSearchParams(query)}`),
    deleteSong: (id) => api.del(`/api/admin/songs/${encodeURIComponent(id)}`),
    deleteSongs: (songIds) => api.post('/api/admin/songs/bulk-delete', { songIds }),
    artists: () => api.get('/api/admin/artists?includeEmpty=true'),
    deleteArtist: (id) => api.del(`/api/admin/artists/${encodeURIComponent(id)}`),
    playlists: () => api.get('/api/admin/playlists'),
    deletePlaylist: (id) => api.del(`/api/admin/playlists/${encodeURIComponent(id)}`),
    uploadSong: (fd) => apiFetch('/api/admin/songs', { method: 'POST', body: fd }),
    updateSongCountries: (id, countries, global) => api.put(`/api/admin/songs/${encodeURIComponent(id)}/country`, { countries, global }),
    uploadSongPhoto: (id, file) => api.upload(`/api/admin/songs/${id}/photo`, file),
    deleteSongPhoto: (id) => api.del(`/api/admin/songs/${id}/photo`),
    uploadCategoryPhoto: (id, file) => api.upload(`/api/admin/categories/${id}/photo`, file),
    deleteCategoryPhoto: (id) => api.del(`/api/admin/categories/${id}/photo`),
  },
}

export function artworkUrl(id, size = 300) {
  // <img> cannot send the Authorization header, so the JWT travels as a query
  // parameter (?jwt=). Guests carry ?country= instead.
  const q = new URLSearchParams({ size: String(size) })
  const token = getToken()
  if (token) q.set('jwt', token)
  q.set('country', getGuestCountry())
  if (isChatGPTBrowser()) q.set('pushUnavailable', '1')
  return resolve(`/api/artwork/${id}?${q.toString()}`)
}

export function streamUrl(song) {
  // <audio> cannot send the Authorization header either. The server picks
  // between the stored file and an mp3 transcode from the song's format.
  const q = new URLSearchParams()
  const token = getToken()
  if (token) q.set('jwt', token)
  q.set('country', getGuestCountry())
  if (isChatGPTBrowser()) q.set('pushUnavailable', '1')
  const qs = q.toString()
  return resolve(`/api/stream/${song.id}${qs ? `?${qs}` : ''}`)
}

export const COUNTRIES = {
  br: {
    code: 'br',
    slug: 'br',
    name: 'Brasil',
    dial: '+55',
    placeholder: '(11) 98765-4321',
    maskLabel: '(99) 99999-9999',
    minDigits: 10,
    maxDigits: 11,
    lang: 'pt',
    locale: 'pt-BR',
  },
  mx: {
    code: 'mx',
    slug: 'mx',
    name: 'México',
    dial: '+52',
    placeholder: '55 1234 5678',
    maskLabel: '99 9999 9999',
    minDigits: 10,
    maxDigits: 10,
    lang: 'es',
    locale: 'es-MX',
  },
  co: {
    code: 'co',
    slug: 'co',
    name: 'Colombia',
    dial: '+57',
    placeholder: '300 123 4567',
    maskLabel: '999 999 9999',
    minDigits: 10,
    maxDigits: 10,
    lang: 'es',
    locale: 'es-CO',
  },
  ar: {
    code: 'ar', slug: 'ar', name: 'Argentina', dial: '+54', placeholder: '11 1234 5678',
    maskLabel: '99 9999 9999', minDigits: 10, maxDigits: 10, lang: 'es', locale: 'es-AR',
  },
  cl: {
    code: 'cl', slug: 'cl', name: 'Chile', dial: '+56', placeholder: '9 1234 5678',
    maskLabel: '9 9999 9999', minDigits: 9, maxDigits: 9, lang: 'es', locale: 'es-CL',
  },
  pe: {
    code: 'pe', slug: 'pe', name: 'Perú', dial: '+51', placeholder: '999 999 999',
    maskLabel: '999 999 999', minDigits: 9, maxDigits: 9, lang: 'es', locale: 'es-PE',
  },
}

const COUNTRY_SLUGS = {
  br: 'br',
  brasil: 'br',
  brazil: 'br',
  mx: 'mx',
  mexico: 'mx',
  'méxico': 'mx',
  co: 'co',
  colombia: 'co',
  'colômbia': 'co',
  ar: 'ar',
  argentina: 'ar',
  cl: 'cl',
  chile: 'cl',
  pe: 'pe',
  peru: 'pe',
  'perú': 'pe',
}

export function resolveCountrySlug(pathname = '', hash = '') {
  const candidates = [pathname, hash.replace(/^#/, '')]
  for (const raw of candidates) {
    const firstSegment = decodeURIComponent(String(raw || '').split('?')[0] || '')
      .replace(/^\/+/, '')
      .split('/')[0]
      ?.trim()
      .toLowerCase()
    if (firstSegment && COUNTRY_SLUGS[firstSegment]) {
      return COUNTRY_SLUGS[firstSegment]
    }
  }
  return null
}

export function detectExplicitCountryPrefix(raw = '') {
  const str = String(raw || '').trim()
  if (str.startsWith('+52')) return 'mx'
  if (str.startsWith('+57')) return 'co'
  if (str.startsWith('+55')) return 'br'
  if (str.startsWith('+54')) return 'ar'
  if (str.startsWith('+56')) return 'cl'
  if (str.startsWith('+51')) return 'pe'
  return null
}

export function detectCountryFromPhone(raw = '') {
  const str = String(raw || '').trim()
  const digits = str.replace(/\D/g, '')
  if (str.startsWith('+52') || (digits.startsWith('52') && digits.length === 12)) return 'mx'
  if (str.startsWith('+57') || (digits.startsWith('57') && digits.length === 12)) return 'co'
  if (str.startsWith('+54') || (digits.startsWith('54') && digits.length === 12)) return 'ar'
  if (str.startsWith('+56') || (digits.startsWith('56') && digits.length === 11)) return 'cl'
  if (str.startsWith('+51') || (digits.startsWith('51') && digits.length === 11)) return 'pe'
  return 'br'
}

function formatBrazilLocal(digits) {
  const d = digits.slice(0, 11)
  if (!d) return ''
  if (d.length <= 2) return `(${d}`
  if (d.length <= 6) return `(${d.slice(0, 2)}) ${d.slice(2)}`
  if (d.length <= 10) return `(${d.slice(0, 2)}) ${d.slice(2, 6)}-${d.slice(6)}`
  return `(${d.slice(0, 2)}) ${d.slice(2, 7)}-${d.slice(7)}`
}

function formatMexicoLocal(digits) {
  const d = digits.slice(0, 10)
  if (d.length <= 2) return d
  if (d.length <= 6) return `${d.slice(0, 2)} ${d.slice(2)}`
  return `${d.slice(0, 2)} ${d.slice(2, 6)} ${d.slice(6)}`
}

function formatColombiaLocal(digits) {
  const d = digits.slice(0, 10)
  if (d.length <= 3) return d
  if (d.length <= 6) return `${d.slice(0, 3)} ${d.slice(3)}`
  return `${d.slice(0, 3)} ${d.slice(3, 6)} ${d.slice(6)}`
}

function formatArgentinaLocal(digits) {
  const d = digits.slice(0, 10)
  if (d.length <= 2) return d
  if (d.length <= 6) return `${d.slice(0, 2)} ${d.slice(2)}`
  return `${d.slice(0, 2)} ${d.slice(2, 6)} ${d.slice(6)}`
}

function formatChileLocal(digits) {
  const d = digits.slice(0, 9)
  if (d.length <= 1) return d
  if (d.length <= 5) return `${d.slice(0, 1)} ${d.slice(1)}`
  return `${d.slice(0, 1)} ${d.slice(1, 5)} ${d.slice(5)}`
}

function formatPeruLocal(digits) {
  const d = digits.slice(0, 9)
  if (d.length <= 3) return d
  if (d.length <= 6) return `${d.slice(0, 3)} ${d.slice(3)}`
  return `${d.slice(0, 3)} ${d.slice(3, 6)} ${d.slice(6)}`
}

function stripCountryDial(raw, countryCode) {
  const str = String(raw || '').trim()
  let digits = str.replace(/\D/g, '')
  const c = COUNTRIES[countryCode] || COUNTRIES.br
  const dial = c.dial.slice(1)
  if ((str.startsWith(`+${dial}`) || digits.length > c.maxDigits) && digits.startsWith(dial)) {
    digits = digits.slice(dial.length)
  }
  return digits
}

// Phone mask: formats input according to country (br, mx, co) or preserves international display.
export function phoneMask(raw, country) {
  const str = String(raw || '')
  const trimmed = str.trim()
  const allDigits = str.replace(/\D/g, '')

  if (!country) {
    if (trimmed.startsWith('+54') || (allDigits.startsWith('54') && allDigits.length === 12)) {
      const local = stripCountryDial(str, 'ar')
      return local ? `+54 ${formatArgentinaLocal(local)}` : '+54'
    }
    if (trimmed.startsWith('+56') || (allDigits.startsWith('56') && allDigits.length === 11)) {
      const local = stripCountryDial(str, 'cl')
      return local ? `+56 ${formatChileLocal(local)}` : '+56'
    }
    if (trimmed.startsWith('+51') || (allDigits.startsWith('51') && allDigits.length === 11)) {
      const local = stripCountryDial(str, 'pe')
      return local ? `+51 ${formatPeruLocal(local)}` : '+51'
    }
    if (trimmed.startsWith('+52') || (allDigits.startsWith('52') && allDigits.length === 12)) {
      const local = stripCountryDial(str, 'mx')
      return local ? `+52 ${formatMexicoLocal(local)}` : '+52'
    }
    if (trimmed.startsWith('+57') || (allDigits.startsWith('57') && allDigits.length === 12)) {
      const local = stripCountryDial(str, 'co')
      return local ? `+57 ${formatColombiaLocal(local)}` : '+57'
    }
    return formatBrazilLocal(stripCountryDial(str, 'br'))
  }

  const local = stripCountryDial(str, country)
  if (country === 'mx') return formatMexicoLocal(local)
  if (country === 'co') return formatColombiaLocal(local)
  if (country === 'ar') return formatArgentinaLocal(local)
  if (country === 'cl') return formatChileLocal(local)
  if (country === 'pe') return formatPeruLocal(local)
  return formatBrazilLocal(local)
}

export function formatPhoneDisplay(raw = '', countryOverride = '') {
  const str = String(raw || '').trim()
  if (!str) return ''
  const country = COUNTRIES[countryOverride] ? countryOverride : detectCountryFromPhone(str)
  const c = COUNTRIES[country] || COUNTRIES.br
  const masked = phoneMask(str, c.code)
  return masked ? `${c.dial} ${masked}` : str
}

export function isValidPhoneForCountry(raw = '', country = 'br') {
  const c = COUNTRIES[country] || COUNTRIES.br
  const local = stripCountryDial(raw, c.code)
  return local.length >= c.minDigits && local.length <= c.maxDigits && !local.startsWith('0')
}

// applyPhoneMask remasks an input on every keystroke, keeping the caret
// anchored to the same digit position (formatting chars shift it otherwise).
export function applyPhoneMask(input, country = 'br') {
  const caret = input.selectionStart ?? input.value.length
  const before = stripCountryDial(input.value.slice(0, caret), country).length
  const next = phoneMask(input.value, country)
  if (input.value !== next) {
    input.value = next
  }
  if (document.activeElement === input) {
    let pos = 0
    let digits = 0
    for (; pos < input.value.length && digits < before; pos++) {
      if (/\d/.test(input.value[pos])) digits++
    }
    input.setSelectionRange(pos, pos)
  }
}

// bindPhoneMask attaches input, paste, change and smart-backspace listeners to
// format phone numbers consistently across login, registration and admin forms.
export function bindPhoneMask(input, getCountry, options = {}) {
  const resolveCountry = () => (typeof getCountry === 'function' ? getCountry() : getCountry) || 'br'

  input.addEventListener('keydown', (e) => {
    if (e.key !== 'Backspace') return
    const start = input.selectionStart ?? 0
    const end = input.selectionEnd ?? 0
    if (start !== end || start <= 0) return
    if (/\d/.test(input.value[start - 1])) return

    let prevDigit = start - 1
    while (prevDigit >= 0 && !/\d/.test(input.value[prevDigit])) {
      prevDigit--
    }
    if (prevDigit < 0) return
    e.preventDefault()
    const edited = input.value.slice(0, prevDigit) + input.value.slice(start)
    const beforeCount = stripCountryDial(edited.slice(0, prevDigit), resolveCountry()).length
    input.value = phoneMask(edited, resolveCountry())
    let pos = 0
    let seen = 0
    for (; pos < input.value.length && seen < beforeCount; pos++) {
      if (/\d/.test(input.value[pos])) seen++
    }
    input.setSelectionRange(pos, pos)
    input.dispatchEvent(new Event('input', { bubbles: true }))
  })

  input.addEventListener('paste', (e) => {
    const pasted = e.clipboardData?.getData('text')
    if (!pasted) return
    e.preventDefault()
    const explicit = detectExplicitCountryPrefix(pasted)
    if (explicit && explicit !== resolveCountry() && typeof options.onCountryChange === 'function') {
      options.onCountryChange(explicit, pasted)
      return
    }
    input.value = phoneMask(pasted, resolveCountry())
    input.setSelectionRange(input.value.length, input.value.length)
    input.dispatchEvent(new Event('input', { bubbles: true }))
  })

  const remask = () => applyPhoneMask(input, resolveCountry())
  input.addEventListener('input', remask)
  input.addEventListener('change', remask)

  if (input.value) {
    applyPhoneMask(input, resolveCountry())
  }
}

// readAppConfig is the app config the shell inlined into index.html.
export function readAppConfig() {
  return window.__APP_CONFIG__ ?? { version: 'dev', baseURL: '' }
}
