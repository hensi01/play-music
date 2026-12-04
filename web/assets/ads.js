import { adLanguage, tIn } from './i18n.js'

function createInstanceId() {
  return globalThis.crypto?.randomUUID?.()
    || `${Date.now().toString(36)}-${Math.random().toString(36).slice(2)}-${Math.random().toString(36).slice(2)}`
}

// AD_SKIP_AFTER is how long the overlay waits before offering a way out. The
// counter keeps running; skipping only releases the user, it does not shorten
// the creative's accounting — the impression was already sent.
export const AD_SKIP_AFTER = 5

// Advertisement playback is owned by the app, not by a cross-origin iframe.
// The server normalizes embedUrl to the partner's origin, so the API calls go
// back to the same origin the embed came from.
//
// `onEvent(type)` is called after the partner accepted an impression/click, so
// the app can mirror the counter locally for the admin panel.
//
// `opts.count=false` suppresses both events, for the admin preview: checking a
// creative must never inflate the advertiser's numbers.
export function showAd(ad, onDone, onPlaybackState = () => {}, onEvent = () => {}, opts = {}) {
  const count = opts.count !== false
  const embed = new URL(ad.embedUrl)
  // A direct image is its own creative: the URL is the file, there is no
  // partner lookup to make. Everything else comes from the /embed/<id> page,
  // whose id the partner API is asked about.
  const directImage = ad.kind === 'image'
  const id = directImage ? String(ad.id || embed.pathname.split('/').pop()) : embed.pathname.split('/').pop()
  // One id per playback. The caller may supply it so its own bookkeeping (the
  // local counter mirror) uses the same value the partner receives.
  const instanceId = ad.instanceId || createInstanceId()
  // The advertiser chose the creative's language; fall back to the interface.
  const lang = ad.language ? adLanguage(ad.language) : null
  const say = (key, params) => tIn(lang || adLanguage(), key, params)

  const overlay = document.createElement('section')
  overlay.className = 'ad-overlay'
  overlay.dataset.adState = 'loading'
  overlay.setAttribute('aria-label', say('ad.sponsored'))
  const slot = document.createElement('div'); slot.className = 'ad-media'
  const status = document.createElement('p'); status.setAttribute('role', 'status')
  const button = document.createElement('button'); button.className = 'btn-primary'; button.type = 'button'; button.hidden = true; button.disabled = true
  const skip = document.createElement('button'); skip.className = 'ad-skip'; skip.type = 'button'; skip.hidden = true
  const destination = document.createElement('div'); destination.className = 'ad-destination'
  overlay.append(slot, status, button, skip, destination)
  document.body.append(overlay)

  let media, timer, mediaTimeout, running = false, ended = false, elapsed = 0, anchor = 0
  let destroyed = false, loading = false, ready = false, impressed = false, mediaGeneration = 0
  // mediaDuration is what the file actually reports; 0 while unknown (an image
  // never reports one). It lets the overlay finish honestly instead of holding
  // the last frame of a short video for the configured remainder.
  let mediaDuration = 0

  const event = (type) => {
    if (!count) return Promise.resolve()
    // A direct image has no partner record to report to: our own counter is the
    // only one, so the local mirror is written directly.
    if (directImage) {
      try { onEvent(type) } catch { /* counter mirroring must not break playback */ }
      return Promise.resolve()
    }
    return fetch(`${embed.origin}/api/v1/events`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ adId: id, type, instanceId }),
      keepalive: true,
    }).then((res) => {
      if (res.ok) { try { onEvent(type) } catch { /* counter mirroring must not break playback */ } }
    }).catch(() => {})
  }

  const impression = () => { if (!impressed) { impressed = true; void event('impression') } }

  // playLength is the configured duration, capped by the real media length when
  // the file is shorter: a 10 s video with duration 30 must not freeze for 20 s.
  const playLength = () => (mediaDuration > 0 ? Math.min(ad.duration, mediaDuration) : ad.duration)

  const time = () => elapsed + (running ? (performance.now() - anchor) / 1000 : 0)

  const update = () => {
    const spent = time()
    const left = Math.max(0, Math.ceil(playLength() - spent))
    status.textContent = say('ad.secondsLeft', { n: left })
    if (spent >= AD_SKIP_AFTER) {
      skip.hidden = false
      if (spent < playLength()) skip.textContent = say('ad.skipIn', { n: left })
      else skip.textContent = say('ad.skip')
    }
    if (spent >= playLength()) { cleanup(); onDone() }
  }

  const startClock = () => {
    if (running || destroyed) return
    running = true
    button.hidden = true
    onPlaybackState(true)
    anchor = performance.now()
    update()
    if (!destroyed) timer = setInterval(update, 250)
  }
  const stopClock = () => {
    if (running) elapsed += (performance.now() - anchor) / 1000
    running = false
    onPlaybackState(false)
    clearInterval(timer)
  }
  const fail = () => {
    if (destroyed) return
    clearTimeout(mediaTimeout)
    stopClock()
    overlay.dataset.adState = 'error'
    status.textContent = say('ad.failed')
    button.textContent = say('ad.retry')
    button.disabled = false
    button.hidden = false
    // A broken creative must never become a wall. The retry is the primary
    // action, but the skip control is always there as the way out.
    skip.hidden = false
    skip.textContent = say('ad.skip')
  }
  const isPlayable = (node) => node?.tagName === 'VIDEO' || node?.tagName === 'AUDIO'
  const isVideoReady = (node) => node.tagName !== 'VIDEO' || node.readyState >= 2 || ended
  const revealReadyMedia = (node) => {
    clearTimeout(mediaTimeout)
    ready = true
    button.disabled = false
    button.hidden = true
    overlay.dataset.adState = 'ready'
    node.style.opacity = '1'
    impression()
    startClock()
  }
  const cleanup = () => {
    destroyed = true
    mediaGeneration++
    clearTimeout(mediaTimeout)
    clearInterval(timer)
    document.removeEventListener('keydown', onKey)
    if (isPlayable(media)) { media.pause(); media.removeAttribute('src'); media.load() }
    overlay.remove()
  }
  const retryPlayback = () => {
    if (!media) { void load(); return }
    if (!ready && !isPlayable(media)) return
    if (isPlayable(media) && !ended) {
      const generation = mediaGeneration
      media.play().catch(() => { if (!destroyed && generation === mediaGeneration) fail() })
    } else startClock()
  }
  button.onclick = () => { button.hidden = true; retryPlayback() }
  // Skipping ends this creative the same way finishing does: the gate opens and
  // playback continues. No event is sent — an abandoned view is not a click.
  skip.onclick = () => { if (destroyed) return; cleanup(); onDone() }
  // Escape is the keyboard equivalent of the skip button, and it is honoured
  // only when the button is actually offered (after AD_SKIP_AFTER or on error),
  // so it can never shorten a creative that is still counting.
  const onKey = (e) => {
    if (e.key !== 'Escape' || skip.hidden) return
    e.preventDefault()
    skip.click()
  }
  document.addEventListener('keydown', onKey)

  async function load() {
    if (loading || destroyed) return
    loading = true
    button.disabled = true
    button.hidden = true
    overlay.dataset.adState = 'loading'
    status.textContent = say('ad.loading')
    try {
      let data
      if (directImage) {
        if (embed.protocol !== 'https:') throw new Error(say('ad.mediaInvalid'))
        data = { id, kind: 'image', mediaUrl: embed.href, altText: ad.name || '' }
      } else {
        const response = await fetch(`${embed.origin}/api/v1/ads/${encodeURIComponent(id)}`, { signal: AbortSignal.timeout(15000) })
        if (!response.ok) throw new Error(say('ad.unavailable'))
        data = await response.json()
      }
      if (destroyed) return
      if (!['image', 'video', 'audio'].includes(data.kind) || !data.mediaUrl || data.id !== id) throw new Error(say('ad.invalid'))
      // The partner is authoritative about the creative's language: the admin
      // may have configured it while our default was Portuguese.
      const creativeLang = data.language ? adLanguage(data.language) : (lang || adLanguage())
      const sayAd = (key, params) => tIn(creativeLang, key, params)
      overlay.setAttribute('aria-label', sayAd('ad.sponsored'))
      skip.textContent = sayAd('ad.skipIn', { n: AD_SKIP_AFTER })
      const mediaURL = new URL(data.mediaUrl)
      if (mediaURL.protocol !== 'https:') throw new Error(sayAd('ad.mediaInvalid'))
      destination.replaceChildren()
      if (data.destinationUrl) {
        const target = new URL(data.destinationUrl)
        if (target.protocol === 'https:') {
          const link = document.createElement('a')
          link.href = target.href
          link.target = '_blank'
          link.rel = 'noopener noreferrer'
          link.textContent = sayAd('ad.learnMore')
          link.onclick = () => void event('click')
          destination.append(link)
        }
      }
      media = document.createElement(data.kind === 'image' ? 'img' : data.kind)
      const current = media, generation = ++mediaGeneration
      const mediaFail = () => {
        if (generation !== mediaGeneration || destroyed) return
        mediaGeneration++
        if (isPlayable(current)) { current.pause(); current.removeAttribute('src'); current.load() }
        media = null
        ready = false
        fail()
      }
      media.alt = data.altText || sayAd('ad.alt')
      current.addEventListener('error', mediaFail)
      mediaTimeout = setTimeout(mediaFail, 15000)
      if (data.kind === 'image') {
        current.addEventListener('load', () => {
          if (generation !== mediaGeneration || destroyed) return
          revealReadyMedia(current)
        }, { once: true })
      } else {
        // Explicit inline attributes before inserting/setting src prevent iOS Safari
        // from detaching video playback into native fullscreen or dropping frames.
        current.controls = false
        current.disablePictureInPicture = true
        current.disableRemotePlayback = true
        current.playsInline = true
        current.setAttribute('playsinline', '')
        current.setAttribute('webkit-playsinline', '')
        current.setAttribute('x-webkit-airplay', 'deny')
        current.preload = 'auto'
        if (data.kind === 'video') current.style.opacity = '0'
        // durationchange fires once the file reports its length; keeping the
        // smallest reported value avoids a bogus Infinity from live streams.
        const noteDuration = () => {
          if (generation !== mediaGeneration) return
          const d = current.duration
          if (Number.isFinite(d) && d > 0) mediaDuration = d
        }
        current.addEventListener('loadedmetadata', noteDuration)
        current.addEventListener('durationchange', noteDuration)
        const maybeStart = () => {
          if (generation !== mediaGeneration || destroyed) return
          if ((!current.paused || ended) && isVideoReady(current)) revealReadyMedia(current)
        }
        current.addEventListener('playing', maybeStart)
        current.addEventListener('loadeddata', maybeStart)
        current.addEventListener('canplay', maybeStart)
        const waitForMedia = () => {
          if (generation !== mediaGeneration || destroyed) return
          stopClock()
          // Rearm, never stack: an idle buffering creative gets a fresh window,
          // but a creative that keeps stalling must eventually fail.
          clearTimeout(mediaTimeout)
          mediaTimeout = setTimeout(mediaFail, 15000)
        }
        current.addEventListener('waiting', waitForMedia)
        current.addEventListener('stalled', () => { if (current.readyState < 3) waitForMedia() })
        current.addEventListener('ended', () => {
          if (generation !== mediaGeneration || destroyed) return
          ended = true
          maybeStart()
        })
      }
      if (data.kind === 'audio') {
        const badge = document.createElement('div')
        badge.className = 'ad-audio-label'
        badge.textContent = ad.name || say('ad.sponsored')
        slot.replaceChildren(current, badge)
      } else {
        slot.replaceChildren(current)
      }
      current.src = mediaURL.href
      if (isPlayable(current)) {
        current.play().catch(() => {
          if (destroyed || generation !== mediaGeneration) return
          // Autoplay blocked is not a broken creative: the button is already
          // the way out, so report an error that the user can clear with a tap.
          clearTimeout(mediaTimeout)
          ready = true
          fail()
        })
      }
    } catch { fail() } finally { loading = false }
  }

  skip.textContent = say('ad.skipIn', { n: AD_SKIP_AFTER })
  void load()
  return { cleanup }
}
