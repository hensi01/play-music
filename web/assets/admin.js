import { api, endpoints, artworkUrl, applyPhoneMask, bindPhoneMask, phoneMask, formatPhoneDisplay, isValidPhoneForCountry, COUNTRIES, detectCountryFromPhone, tokenUserId, withCountry, RERENDER_EVENT, PLAYLISTS_CHANGED_EVENT } from './api.js'
import { el } from './dom.js'
import { fmtDuration, fmtMB, pluralize } from './format.js'
import { showAd } from './ads.js'

let pendingAPIKey = null
let apiKeyCreating = false
let apiKeyMessage = ''
let apiKeySession = 0
export function clearPendingAPIKey() { pendingAPIKey = null; apiKeyCreating = false; apiKeyMessage = ''; apiKeySession++ }

let adminTab = 'users'
let adminState = { categories: [] }
let adminRefreshSeq = 0
let adSaving = false
let adSavePending = null

// Country filter of each admin section, keyed by tab. The listings use ""
// (every country); ads always target exactly one country, notifications can
// target all of them. The choice survives a tab switch.
const ALL_COUNTRIES = 'all'
const adminCountry = {
  users: '',
  categories: '',
  songs: '',
  artists: '',
  playlists: '',
  notifications: ALL_COUNTRIES,
  ads: storedAdminCountry('ads', 'br'),
}

// setAdminCountry remembers the admin's country choice across reloads. Ads are
// picked per country, and having to reselect the catalog after every refresh
// was a recurring source of "I edited the wrong country".
function setAdminCountry(tab, value) {
  adminCountry[tab] = value
  try { localStorage.setItem(`pm.admin.country.${tab}`, value) } catch { /* storage may be unavailable */ }
}

function storedAdminCountry(tab, fallback) {
  try {
    const saved = localStorage.getItem(`pm.admin.country.${tab}`)
    if (saved && (saved === ALL_COUNTRIES || COUNTRIES[saved])) return saved
  } catch { /* storage may be unavailable */ }
  return fallback
}

// countryFilterSelect is the country drop-down every admin section carries.
// `allLabel` adds the "every country" choice used by the listings and by
// notifications; without it the select forces one catalog (ads).
function countryFilterSelect(tab, { allLabel = 'Todos os países', pinned, onchange } = {}) {
  const options = Object.values(COUNTRIES).map((c) => el('option', { value: c.code }, `${c.name} (${c.dial})`))
  if (allLabel) options.unshift(el('option', { value: ALL_COUNTRIES }, allLabel))
  const select = el('select', { class: 'form-input admin-country-filter', 'aria-label': 'Filtrar por país' }, ...options)
  select.value = pinned ?? adminCountry[tab]
  if (!select.value) select.value = allLabel ? ALL_COUNTRIES : 'br'
  select.addEventListener('change', () => {
    if (pinned === undefined) setAdminCountry(tab, select.value)
    if (onchange) onchange(select.value)
    else refreshApp()
  })
  return select
}

// listingCountry turns the select value into the API parameter: "all" means
// "do not filter", so it is sent as an empty string.
function listingCountry(tab) {
  const value = adminCountry[tab]
  return value === ALL_COUNTRIES ? '' : value
}

function isAdminRefreshCurrent(seq) {
  return seq === adminRefreshSeq
}

export function renderAdmin() {
  const page = document.createElement('div')
  page.className = 'page-padding'
  const songsView = { page: 1, sort: 'createdAt', order: 'desc', country: '', selected: new Map(), deleting: false, message: '' }
  const deleteViews = {
    artists: { pendingId: null, error: '' },
    playlists: { pendingId: null, error: '' },
  }

  const tabs = el(
    'div',
    { class: 'tabs' },
    el('button', { class: `tab-btn ${adminTab === 'users' ? 'active' : ''}`, onclick: () => { adminTab = 'users'; refresh() } }, 'Usuários'),
    el('button', { class: `tab-btn ${adminTab === 'categories' ? 'active' : ''}`, onclick: () => { adminTab = 'categories'; refresh() } }, 'Categorias'),
    el('button', { class: `tab-btn ${adminTab === 'songs' ? 'active' : ''}`, onclick: () => { adminTab = 'songs'; refresh() } }, 'Músicas'),
    el('button', { class: `tab-btn ${adminTab === 'artists' ? 'active' : ''}`, onclick: () => { adminTab = 'artists'; refresh() } }, 'Artistas'),
    el('button', { class: `tab-btn ${adminTab === 'playlists' ? 'active' : ''}`, onclick: () => { adminTab = 'playlists'; refresh() } }, 'Playlists'),
    el('button', { class: `tab-btn ${adminTab === 'notifications' ? 'active' : ''}`, onclick: () => { adminTab = 'notifications'; refresh() } }, 'Notificações'),
    el('button', { class: `tab-btn ${adminTab === 'ads' ? 'active' : ''}`, onclick: () => { adminTab = 'ads'; refresh() } }, 'Anúncios'),
    el('button', { class: `tab-btn ${adminTab === 'api-keys' ? 'active' : ''}`, onclick: () => { adminTab = 'api-keys'; refresh() } }, 'Chaves API'),
  )
  page.append(el('h1', { class: 'page-title' }, 'Administração'), tabs)

  const wrap = document.createElement('div')
  page.append(wrap)

  async function refresh() {
    const names = ['users', 'categories', 'songs', 'artists', 'playlists', 'notifications', 'ads', 'api-keys']
    tabs.querySelectorAll('button').forEach((tab, index) => {
      const selected = names[index] === adminTab
      tab.classList.toggle('active', selected)
      tab.setAttribute('aria-pressed', String(selected))
    })
    const seq = ++adminRefreshSeq
    wrap.innerHTML = ''
    wrap.className = ''
    if (adminTab === 'users') await renderUsers(wrap, seq)
    else if (adminTab === 'categories') await renderCategories(wrap, seq)
    else if (adminTab === 'songs') await renderSongs(wrap, seq, songsView, refresh)
    else if (adminTab === 'artists' || adminTab === 'playlists') await renderCatalogList(wrap, seq, adminTab, deleteViews[adminTab], refresh)
    else if (adminTab === 'notifications') renderNotifications(wrap)
    else if (adminTab === 'ads') await renderAds(wrap, seq)
    else if (adminTab === 'api-keys') renderAPIKeys(wrap)
  }
  refresh()
  return page
}

async function renderAds(wrap, seq) {
  wrap.className = 'admin-section admin-ads'
  if (adSavePending) { try { await adSavePending } catch { /* show current saved configuration */ } }
  if (!isAdminRefreshCurrent(seq)) return
  // Ads are configured one country at a time: the player only downloads the
  // catalog of its own country, so a shared list would leak the wrong creatives.
  const country = adminCountry.ads
  // Ads are never "all countries": switching the select must persist the new
  // choice, so it writes adminCountry.ads itself instead of relying on the
  // generic listing behaviour.
  const countrySelect = countryFilterSelect('ads', {
    allLabel: null,
    pinned: country,
    onchange: (value) => { setAdminCountry('ads', value); refreshApp() },
  })
  let config
  try {
    config = await endpoints.admin.ads(country)
  } catch (err) {
    if (isAdminRefreshCurrent(seq)) wrap.append(countrySelect, el('p', { role: 'alert' }, err.message))
    return
  }
  if (!isAdminRefreshCurrent(seq)) return
  let editing = -1
  const status = el('p', { role: 'status' })
  // frequency 0 is the server's "never configured" value. The field stays empty
  // so an untouched country cannot silently become "an ad per song".
  const frequency = el('input', {
    class: 'form-input', type: 'number', min: '0', max: '100',
    value: config.configured ? String(config.frequency) : '',
    placeholder: 'Ex.: 3',
    'aria-label': 'Músicas entre anúncios',
  })
  const name = el('input', { class: 'form-input', placeholder: 'Nome do anúncio', maxlength: '120', 'aria-label': 'Nome do anúncio' })
  const embed = el('textarea', { class: 'form-input', placeholder: 'Cole o endereço do anúncio (…/embed/ID) ou o endereço de uma imagem no mesmo host', 'aria-label': 'Endereço do anúncio ou da imagem' })
  const duration = el('input', { class: 'form-input', type: 'number', min: '1', max: '3600', value: '30', 'aria-label': 'Duração em segundos' })
  const active = el('input', { type: 'checkbox' }); active.checked = true
  const list = el('div', { class: 'admin-table' })
  const totals = el('p', { class: 'settings-text' })
  const drawTotals = () => {
    const t = config.totals || { impressions: 0, clicks: 0 }
    totals.textContent = `${t.impressions} impressões · ${t.clicks} cliques (${COUNTRIES[country]?.name ?? country})`
  }
  // refreshStats re-reads the country so the counters match what the server has
  // recorded; the PUT response carries the document, not the delivery numbers.
  const refreshStats = async () => {
    try {
      const fresh = await endpoints.admin.ads(country)
      config.totals = fresh.totals || config.totals
      const byId = new Map((fresh.ads || []).map((ad) => [ad.embedUrl, ad.stats]))
      config.ads.forEach((ad) => { const stats = byId.get(ad.embedUrl); if (stats) ad.stats = stats })
    } catch { /* keep the previous counters */ }
    drawTotals()
  }
  drawTotals()

  // save persists the whole country document. `field` from the server highlights
  // the offending input instead of showing one generic sentence.
  const save = async () => {
    if (adSaving) throw new Error('Aguarde a gravação anterior terminar.')
    adSaving = true
    const controls = [...wrap.querySelectorAll('button, input, textarea, select')]
    controls.forEach((control) => { control.disabled = true })
    try {
      config.frequency = frequency.value === '' ? 0 : Number(frequency.value)
      adSavePending = endpoints.admin.saveAds(country, { frequency: config.frequency, ads: config.ads })
      const saved = await adSavePending
      // Adopt the server's normalized document (trimmed names, normalized URLs,
      // the kind/id it derived from the address) so the list never shows
      // something different from what is stored. The delivery counters are not
      // part of a PUT response, so the ones already on screen are kept.
      const counters = new Map(config.ads.map((ad) => [ad.embedUrl, ad.stats]))
      config.frequency = saved.frequency
      config.configured = saved.configured
      config.ads = (saved.ads || []).map((ad) => ({ ...ad, stats: counters.get(ad.embedUrl) || ad.stats }))
      return saved
    } finally {
      adSavePending = null
      adSaving = false
      controls.forEach((control) => { control.disabled = false })
    }
  }
  const reset = () => {
    editing = -1
    name.value = ''
    embed.value = ''
    duration.value = '30'
    active.checked = true
    submit.textContent = 'Adicionar anúncio'
  }
  const markField = (field) => {
    // Clear the previous highlight, then point at the current one.
    wrap.querySelectorAll('.field-invalid').forEach((node) => node.classList.remove('field-invalid'))
    if (!field) return
    const match = /^ads\.(\d+)\.(\w+)$/.exec(String(field))
    if (!match) {
      // A list-level error ("ads", "frequency") has no single creative to
      // blame: point at the form that produced it, never at the cadence field
      // the message is not about.
      ;(field === 'frequency' ? frequency : embed).classList.add('field-invalid')
      return
    }
    const input = { name, embedUrl: embed, duration }[match[2]]
    if (input) input.classList.add('field-invalid')
  }
  const draw = () => {
    list.replaceChildren()
    if (!config.ads.length) {
      list.append(el('p', { class: 'settings-text' }, 'Nenhum anúncio cadastrado para este país.'))
    }
    config.ads.forEach((ad, index) => {
      const stats = ad.stats || { impressions: 0, clicks: 0 }
      const edit = el('button', { class: 'btn-secondary', onclick: () => {
        editing = index
        name.value = ad.name
        embed.value = ad.embedUrl
        duration.value = String(ad.duration)
        active.checked = ad.active
        submit.textContent = 'Salvar anúncio'
        name.focus()
      } }, 'Editar')
      const toggle = el('button', { class: 'btn-secondary', onclick: async () => {
        ad.active = !ad.active
        try { await save(); draw(); status.textContent = 'Anúncio atualizado.' } catch (err) { ad.active = !ad.active; status.textContent = err.message }
      } }, ad.active ? 'Desativar' : 'Ativar')
      const remove = el('button', { class: 'btn-secondary', onclick: async () => {
        if (!confirm(`Remover o anúncio “${ad.name}” deste país?`)) return
        const previous = config.ads.slice()
        config.ads.splice(index, 1)
        try { await save(); reset(); draw(); status.textContent = 'Anúncio removido.' } catch (err) { config.ads = previous; status.textContent = err.message }
      } }, 'Remover')
      list.append(el('div', { class: 'admin-row' },
        el('div', { class: 'admin-row-main' },
          el('p', { class: 'admin-row-title' }, ad.name),
          el('p', { class: 'admin-row-sub' }, `${ad.kind === 'image' ? 'Imagem' : 'Player'} · ${ad.duration} s · ${ad.active ? 'Ativo' : 'Inativo'} · ${stats.impressions} impressões · ${stats.clicks} cliques`)),
        el('div', { class: 'admin-row-actions' }, edit, toggle, remove)))
    })
  }
  const submit = el('button', { class: 'btn-primary', onclick: async () => {
    let value = embed.value.trim()
    if (value.startsWith('<')) { const doc = new DOMParser().parseFromString(value, 'text/html'); value = doc.querySelector('iframe')?.getAttribute('src') || '' }
    const entry = { name: name.value.trim(), embedUrl: value, duration: Number(duration.value), active: active.checked }
    const previous = config.ads.slice()
    if (editing < 0) config.ads.push(entry); else config.ads[editing] = entry
    markField('')
    try {
      await save()
      reset()
      draw()
      void refreshStats()
      status.textContent = 'Anúncio salvo.'
    } catch (err) {
      config.ads = previous
      markField(err.field)
      status.textContent = err.message
    }
  } }, 'Adicionar anúncio')
  const saveFrequency = el('button', { class: 'btn-secondary', onclick: async () => {
    markField('')
    try { await save(); draw(); void refreshStats(); status.textContent = 'Frequência salva.' } catch (err) { markField(err.field); status.textContent = err.message }
  } }, 'Salvar frequência')
  // preview plays the current form entry inside the real overlay, so an admin
  // can check the creative without waiting for a song to end on a listener.
  const preview = el('button', { class: 'btn-secondary', type: 'button', onclick: async () => {
    let value = embed.value.trim()
    if (value.startsWith('<')) { const doc = new DOMParser().parseFromString(value, 'text/html'); value = doc.querySelector('iframe')?.getAttribute('src') || '' }
    if (!value) { status.textContent = 'Cole o endereço do anúncio para visualizar.'; markField('ads.0.embedUrl'); return }
    markField('')
    status.textContent = 'Carregando prévia…'
    // A direct image is the creative itself, so the preview needs no embed id.
    let image = false
    try { image = /\.(jpe?g|png|webp|gif|avif)$/i.test(new URL(value, window.location.href).pathname) } catch { /* let previewAd report a bad address */ }
    const entry = image
      ? { name: name.value.trim() || 'Prévia', kind: 'image', embedUrl: value, duration: Number(duration.value) || 30 }
      : { name: name.value.trim() || 'Prévia', embedUrl: value, duration: Number(duration.value) || 30 }
    try {
      await previewAd(entry)
      status.textContent = 'Prévia encerrada.'
    } catch (err) { status.textContent = err.message }
  } }, 'Visualizar anúncio')
  const countryName = COUNTRIES[country]?.name ?? country
  wrap.append(
    el('h2', {}, 'Anúncios entre músicas'),
    el('p', { class: 'settings-text' }, 'Cada país tem sua própria lista de anúncios. Aceita o endereço do player do parceiro (…/embed/ID) ou o endereço de uma imagem JPG, PNG, WebP, GIF ou AVIF no mesmo host.'),
    el('label', { class: 'settings-text' }, 'País', countrySelect),
    el('p', {}, `Quantidade de músicas entre anúncios (${countryName}):`),
    el('p', { class: 'settings-text' }, 'Deixe vazio para não exibir anúncios neste país.'),
    frequency, saveFrequency,
    totals,
    list,
    el('h3', {}, `Adicionar ou editar anúncio (${countryName})`), name, embed, el('p', {}, 'Duração em segundos:'), duration, el('label', {}, active, ' Ativo'),
    el('div', { class: 'admin-row-actions' }, submit, preview), status,
  )
  draw()
}

function renderAPIKeys(wrap) {
  wrap.className = 'admin-section admin-api-keys'
  const name = el('input', { class: 'form-input', placeholder: 'Nome da integração', maxlength: '80', required: true })
  const status = el('p', { role: 'status' }, apiKeyMessage)
  const secret = el('div', { class: 'settings-card' })
  const list = el('div', { class: 'admin-table' })
  const create = el('button', { class: 'btn-accent', type: 'submit' }, 'Criar chave')
  async function refreshKeys() {
    try {
      const keys = await api.get('/api/admin/api-keys')
      list.innerHTML = ''
      if (!keys.length) list.append(el('p', {}, 'Nenhuma chave ativa.'))
      for (const key of keys) list.append(el('div', { class: 'admin-row' },
        el('div', { class: 'admin-row-main' }, el('p', { class: 'admin-row-title' }, key.name), el('p', { class: 'admin-row-sub' }, 'Criada em ' + new Date(key.createdAt).toLocaleString())),
        el('button', { type: 'button', class: 'btn-secondary', onclick: async () => {
          if (!confirm('Revogar esta chave? A integração deixará de funcionar.')) return
          try { await api.del(`/api/admin/api-keys/${encodeURIComponent(key.id)}`); await refreshKeys() } catch (error) { status.textContent = error.message }
        } }, 'Revogar')))
    } catch (error) { status.textContent = error.message }
  }
  function showPendingKey() {
    secret.innerHTML = ''
    create.disabled = !!pendingAPIKey || apiKeyCreating
    if (!pendingAPIKey) { secret.hidden = true; return }
    secret.hidden = false
    const value = el('input', { class: 'form-input', readonly: true, value: pendingAPIKey, 'aria-label': 'Chave de API' })
    secret.append(el('strong', {}, 'Copie sua chave agora. Ela não será exibida após fechar esta sessão.'), value,
      el('button', { type: 'button', class: 'btn-secondary', onclick: async () => { try { await navigator.clipboard.writeText(pendingAPIKey); status.textContent = 'Chave copiada.' } catch { status.textContent = 'Selecione e copie a chave acima.' } } }, 'Copiar chave'),
      el('button', { type: 'button', class: 'btn-secondary', onclick: () => { pendingAPIKey = null; showPendingKey() } }, 'Já guardei a chave'))
  }
  const form = el('form', { onsubmit: async (event) => {
    event.preventDefault(); if (pendingAPIKey || apiKeyCreating) return
    apiKeyCreating = true; create.disabled = true; apiKeyMessage = ''; status.textContent = ''
    const session = apiKeySession
    const owner = tokenUserId()
    try {
      const result = await api.post('/api/admin/api-keys', { name: name.value })
      if (session !== apiKeySession || !owner || tokenUserId() !== owner) return
      pendingAPIKey = result.key
      showPendingKey()
      refreshApp()
      name.value = ''; await refreshKeys()
    } catch (error) { if (session === apiKeySession) { apiKeyMessage = error.message || 'Não foi possível criar a chave.'; status.textContent = apiKeyMessage } }
    finally { if (session === apiKeySession) { apiKeyCreating = false; create.disabled = !!pendingAPIKey; refreshApp() } }
  } }, el('h2', {}, 'Chaves de API'), el('p', { class: 'settings-text' }, 'Cada chave concede acesso às operações administrativas, inclusive criação e revogação de chaves. Guarde-a em um local seguro.'), name, create, status)
  showPendingKey()
  wrap.append(form, secret, el('h2', {}, 'Chaves ativas'), list, el('a', { href: '/docs/', target: '_blank', rel: 'noopener noreferrer' }, 'Abrir documentação da API'))
  void refreshKeys()
}

function renderNotifications(wrap) {
  wrap.className = 'admin-section admin-notifications'
  const title = el('input', { class: 'form-input', placeholder: 'Título', 'aria-label': 'Título da notificação', maxlength: '120', required: true })
  const body = el('textarea', { class: 'form-input', placeholder: 'Mensagem', 'aria-label': 'Mensagem da notificação', maxlength: '500', required: true })
  const link = el('input', { class: 'form-input', placeholder: 'Link HTTPS ou caminho do catálogo (ex.: /song/ID) (opcional)', 'aria-label': 'Link da notificação' })
  const date = el('input', { class: 'form-input', type: 'datetime-local', 'aria-label': 'Data e hora do envio' })
  const repeat = el('input', { class: 'form-input', type: 'number', min: '1', max: '8760', step: '1', placeholder: 'Repetir a cada quantas horas? (opcional)', 'aria-label': 'Intervalo de repetição em horas' })
  const status = el('p', { role: 'status' })
  const list = el('div', { class: 'admin-table' })
  // The filter narrows the history; the target is who receives the next send.
  // Changing the filter reloads only the list, so an unsent form survives.
  const filter = countryFilterSelect('notifications', { onchange: () => { void load() } })
  const target = countryFilterSelect('notifications', { allLabel: 'Todos os países', pinned: notificationTarget(), onchange: (value) => notificationTarget(value) })
  target.setAttribute('aria-label', 'País que recebe a notificação')
  const configStatus = el('p', { class: 'settings-text' }, 'Verificando serviço de notificações…')
  endpoints.pushConfig().then(config => { configStatus.textContent = config.enabled ? 'Serviço de notificações configurado.' : 'Serviço indisponível: configure o relay no servidor.' }).catch(() => { configStatus.textContent = 'Não foi possível verificar o serviço.' })
  const button = el('button', { class: 'btn-accent', type: 'submit' }, 'Programar notificação')
  async function load() {
    try {
      const campaigns = await api.get(withCountry('/api/admin/notifications', listingCountry('notifications')))
      list.innerHTML = ''
      const labels = { pending: 'Agendada', sending: 'Processando', completed: 'Enfileirada', partial: 'Parcial', unknown: 'Resultado incerto', cancelled: 'Cancelada' }
      for (const item of campaigns) {
        const audience = item.country === ALL_COUNTRIES ? 'Todos os países' : (COUNTRIES[item.country]?.name ?? item.country)
        const row = el('div', { class: 'admin-row' }, el('div', { class: 'admin-row-main' },
          el('p', { class: 'admin-row-title' }, item.title),
          el('p', { class: 'admin-row-sub' }, `${audience} · ${new Date(item.scheduledAt).toLocaleString()} · ${labels[item.status] || item.status} · ${item.queued}/${item.selected} enfileiradas${item.repeatHours ? ` · Repete a cada ${item.repeatHours} h` : ''}`),
          item.detail ? el('p', { class: 'admin-row-sub' }, item.detail) : null))
        if (item.status === 'pending' || (item.status === 'sending' && item.repeatHours)) row.append(el('button', { class: 'btn-secondary', type: 'button', onclick: async () => {
          if (!confirm(item.repeatHours ? 'Interromper os próximos envios desta notificação?' : 'Cancelar esta notificação agendada?')) return
          try { await api.del(`/api/admin/notifications/${encodeURIComponent(item.id)}`); await load() } catch (err) { status.textContent = err.message }
        } }, item.repeatHours ? 'Parar repetição' : 'Cancelar'))
        list.append(row)
      }
      if (!campaigns.length) list.append(el('p', { class: 'settings-text' }, 'Nenhuma notificação programada.'))
    } catch (err) { status.textContent = err.message }
  }
  const form = el('form', { onsubmit: async (event) => {
    event.preventDefault()
    const scheduledAt = date.value ? new Date(date.value) : new Date()
    if (!title.value.trim() || !body.value.trim()) { status.textContent = 'Preencha o título e a mensagem.'; return }
    if (Number.isNaN(scheduledAt.getTime())) { status.textContent = 'Informe uma data válida.'; return }
    if (date.value && scheduledAt.getTime() < Date.now() - 60000) { status.textContent = 'Escolha uma data e hora futuras.'; return }
    const repeatHours = repeat.value === '' ? 0 : Number(repeat.value)
    if (!Number.isInteger(repeatHours) || repeatHours < 0 || repeatHours > 8760 || (repeat.value !== '' && repeatHours === 0)) { status.textContent = 'Informe um intervalo inteiro entre 1 e 8760 horas.'; return }
    if (button.disabled) return
    const audience = target.value === ALL_COUNTRIES ? 'todos os países' : (COUNTRIES[target.value]?.name ?? target.value)
    const confirmation = date.value ? `Programar envio para ${scheduledAt.toLocaleString()}?` : 'Enviar notificação agora?'
    if (!confirm(`${confirmation} Destino: ${audience}.` + (repeatHours ? ` A notificação será repetida a cada ${repeatHours} hora(s) até ser interrompida.` : ''))) return
    button.disabled = true
    try {
      await api.post('/api/admin/notifications', { title: title.value.trim(), body: body.value.trim(), url: link.value.trim(), country: target.value, scheduledAt: scheduledAt.toISOString(), repeatHours })
      status.textContent = 'Notificação registrada. Acompanhe o processamento no histórico; o enfileiramento não confirma a exibição no dispositivo.'
      // form.reset() would send the target select back to "every country" and
      // then the next send would silently go somewhere else than the admin
      // picked, so restore the remembered audience.
      form.reset()
      target.value = notificationTarget()
      await load()
    } catch (err) { status.textContent = err.message }
    finally { button.disabled = false }
  } }, el('h2', {}, 'Avisos e promoções'), el('p', { class: 'settings-text' }, 'Escolha a data e a hora local. Deixe em branco para enviar agora.'), title, body, link, el('label', { class: 'settings-text' }, 'País que recebe', target), date, el('label', { class: 'settings-text' }, 'Repetição em horas (opcional)', repeat), el('p', { class: 'settings-text' }, 'A repetição começa após cada envio concluído e pode ser interrompida no histórico.'), button, status)
  wrap.append(configStatus, form, el('h2', {}, 'Histórico e agendamentos'), el('label', { class: 'settings-text' }, 'Filtrar histórico por país', filter), list)
  void load()
}

// notificationTarget is the audience of the next campaign. It is remembered
// across renders so an admin sending to Mexico does not have to reselect it.
let notificationAudience = ALL_COUNTRIES
function notificationTarget(next) {
  if (next !== undefined) notificationAudience = next
  return notificationAudience
}

function refreshApp() {
  window.dispatchEvent(new Event(RERENDER_EVENT))
}

// previewAd plays one creative inside the real overlay so an admin can check it
// without waiting for a listener to hit the frequency. showAd already offers
// Escape/skip as a way out, so this only needs to turn completion into a promise.
function previewAd(ad) {
  return new Promise((resolve, reject) => {
    try {
      showAd(ad, () => resolve(), () => undefined, () => undefined, { count: false })
    } catch (err) {
      reject(err)
    }
  })
}

async function renderUsers(wrap, seq) {
  const country = listingCountry('users')
  const [users, categories] = await Promise.all([
    endpoints.admin.users(country).catch(() => []),
    endpoints.admin.categories(country).catch(() => []),
  ])
  if (!isAdminRefreshCurrent(seq)) return
  adminState.categories = categories

  wrap.append(
    el(
      'div',
      { class: 'admin-toolbar' },
      countryFilterSelect('users'),
      el('button', { class: 'btn-accent', onclick: () => userForm() }, 'Novo usuário'),
    ),
  )

  const table = el('div', { class: 'admin-table' })
  if (users.length === 0) table.append(el('p', { class: 'empty-state' }, 'Nenhum usuário ainda.'))
  for (const u of users) {
    table.append(
      el(
        'div',
        { class: 'admin-row' },
        el('div', { class: 'admin-row-main' },
          el('p', { class: 'admin-row-title' }, u.name, u.isAdmin ? el('span', { class: 'badge' }, 'Admin') : null),
          el('p', { class: 'admin-row-sub' }, u.isAdmin ? `@${u.username}` : (u.phone ? formatPhoneDisplay(u.phone, u.country) : '')),
        ),
        el('div', { class: 'admin-row-actions' },
          el('button', { class: 'icon-btn', 'aria-label': 'Editar', onclick: () => userForm(u) }, '✎'),
          el('button', { class: 'icon-btn', 'aria-label': 'Excluir', onclick: () => deleteUser(u) }, '✕'),
        ),
      ),
    )
  }
  wrap.append(table)
}

function userForm(existing) {
  const isEdit = !!existing
  let isAdmin = !!existing?.isAdmin
  let selectedCountry = existing && !existing.isAdmin
    ? (COUNTRIES[existing.country] ? existing.country : detectCountryFromPhone(existing.phone))
    : 'br'
  const initialCountry = COUNTRIES[selectedCountry] || COUNTRIES.br
  const nameInput = el('input', { class: 'form-input', type: 'text', placeholder: 'Nome', value: existing?.name ?? '', autocomplete: 'name' })
  const countrySelect = el(
    'select',
    { class: 'form-input', 'aria-label': 'País do telefone' },
    ...Object.values(COUNTRIES).map((c) =>
      el('option', { value: c.code, selected: c.code === selectedCountry }, `${c.name} (${c.dial})`),
    ),
  )
  const dialPrefix = el('span', { class: 'phone-dial-prefix', title: initialCountry.name }, initialCountry.dial)
  const phoneInput = el('input', {
    class: 'form-input phone-input-field',
    type: 'tel',
    inputmode: 'numeric',
    placeholder: initialCountry.placeholder,
    value: existing && !existing.isAdmin ? existing.phone : '',
    autocomplete: 'tel-national',
  })
  const maskHint = el('p', { class: 'phone-mask-hint' }, `Máscara ${initialCountry.name} (${initialCountry.dial}): ${initialCountry.placeholder}`)

  function updateCountryUI(nextCode, pastedValue = null) {
    selectedCountry = COUNTRIES[nextCode] ? nextCode : 'br'
    countrySelect.value = selectedCountry
    const c = COUNTRIES[selectedCountry] || COUNTRIES.br
    dialPrefix.textContent = c.dial
    dialPrefix.title = c.name
    phoneInput.placeholder = c.placeholder
    maskHint.textContent = `Máscara ${c.name} (${c.dial}): ${c.placeholder}`
    if (pastedValue !== null) {
      phoneInput.value = pastedValue
    }
    applyPhoneMask(phoneInput, selectedCountry)
  }

  bindPhoneMask(phoneInput, () => selectedCountry, {
    onCountryChange: (detected, pasted) => updateCountryUI(detected, pasted),
  })
  countrySelect.addEventListener('change', () => updateCountryUI(countrySelect.value))

  const usernameInput = el('input', { class: 'form-input', type: 'text', placeholder: 'Usuário', value: existing?.username ?? '', autocomplete: 'username' })
  const emailInput = el('input', { class: 'form-input', type: 'email', placeholder: 'E-mail', value: existing?.email ?? '', autocomplete: 'email' })
  const passInput = el('input', { class: 'form-input', type: 'password', placeholder: isEdit ? 'Nova senha (opcional)' : 'Senha', autocomplete: 'new-password' })
  const errorEl = el('p', { class: 'login-error' })

  const phoneGroup = el('div', { class: 'phone-input-group' }, dialPrefix, phoneInput)
  const clientFields = el('div', { class: 'admin-phone-fields' }, countrySelect, phoneGroup, maskHint)
  const adminFields = el('div', {}, usernameInput, emailInput, passInput)

  const adminBtn = el('button', { class: 'login-toggle-btn', 'aria-pressed': isAdmin ? 'true' : 'false', onclick: () => { isAdmin = true; sync() } }, 'Administrador')
  const clientBtn = el('button', { class: 'login-toggle-btn', 'aria-pressed': !isAdmin ? 'true' : 'false', onclick: () => { isAdmin = false; sync() } }, 'Cliente')

  function sync() {
    adminBtn.classList.toggle('active', isAdmin)
    clientBtn.classList.toggle('active', !isAdmin)
    adminBtn.setAttribute('aria-pressed', isAdmin ? 'true' : 'false')
    clientBtn.setAttribute('aria-pressed', !isAdmin ? 'true' : 'false')
    adminFields.style.display = isAdmin ? '' : 'none'
    clientFields.style.display = isAdmin ? 'none' : ''
  }

  const overlay = mountModal('modal',
    el('h3', {}, isEdit ? 'Editar usuário' : 'Novo usuário'),
    el('div', { class: 'login-toggle' }, clientBtn, adminBtn),
    nameInput,
    clientFields,
    adminFields,
    errorEl,
    el('div', { class: 'modal-actions' },
      el('button', { class: 'btn-accent', onclick: save }, 'Salvar'),
      el('button', { class: 'btn-secondary', onclick: () => overlay.remove() }, 'Cancelar'),
    ),
  )
  sync()

  async function save() {
    errorEl.textContent = ''
    const payload = { name: nameInput.value.trim(), isAdmin }
    if (isAdmin) {
      // The backend clears the phone when a user becomes an admin, so only the
      // client branch sends it.
      payload.username = usernameInput.value.trim()
      payload.email = emailInput.value.trim()
      if (passInput.value) payload.password = passInput.value
    } else {
      const c = COUNTRIES[selectedCountry] || COUNTRIES.br
      if (!phoneInput.value.trim()) {
        errorEl.textContent = 'Telefone é obrigatório.'
        return
      }
      if (!isValidPhoneForCountry(phoneInput.value, c.code)) {
        errorEl.textContent = `Formato inválido para ${c.name}: ${c.dial} ${c.placeholder}`
        return
      }
      payload.phone = phoneInput.value.trim()
      payload.country = selectedCountry
    }
    try {
      if (isEdit) await endpoints.admin.updateUser(existing.id, payload)
      else await endpoints.admin.createUser(payload)
      overlay.remove()
      refreshApp()
    } catch (err) {
      errorEl.textContent = err.message
    }
  }
}

async function deleteUser(u) {
  if (!window.confirm(`Excluir o usuário “${u.name}”?`)) return
  try {
    await endpoints.admin.deleteUser(u.id)
    refreshApp()
  } catch (err) {
    alert(err.message)
  }
}

function newCategoryForm() {
  const nameInput = el('input', { class: 'form-input', type: 'text', placeholder: 'Nome da categoria', autofocus: true })
  const errorEl = el('p', { class: 'login-error' })

  const photoInput = el('input', { class: 'upload-file-input', type: 'file', accept: 'image/*' })
  const photoLabel = el('span', {}, 'Foto da categoria (opcional)')
  const photoDrop = el(
    'div',
    { class: 'upload-photo-drop' },
    el('span', { html: '&#128247;' }),
    photoLabel,
  )
  wireDropzone(photoDrop, photoInput, () => {
    const f = photoInput.files[0]
    if (f) photoLabel.textContent = f.name
  })

  const saveBtn = el('button', { class: 'btn-accent', onclick: save }, 'Criar')
  const overlay = mountModal('modal',
    el('h3', {}, 'Nova categoria'),
    nameInput,
    el('div', { class: 'modal-section-label' }, 'Foto da categoria (opcional)'),
    photoDrop,
    photoInput,
    errorEl,
    el('div', { class: 'modal-actions' },
      saveBtn,
      el('button', { class: 'btn-secondary', onclick: () => overlay.remove() }, 'Cancelar'),
    ),
  )

  async function save() {
    errorEl.textContent = ''
    const name = nameInput.value.trim()
    if (!name) { errorEl.textContent = 'Informe o nome da categoria.'; return }
    saveBtn.disabled = true
    saveBtn.textContent = 'Salvando…'
    try {
      const cat = await endpoints.admin.createCategory(name)
      // The photo upload needs the id the create call returns.
      if (photoInput.files[0]) {
        await endpoints.admin.uploadCategoryPhoto(cat.id, photoInput.files[0])
      }
      overlay.remove()
      refreshApp()
    } catch (err) {
      errorEl.textContent = err.message
      saveBtn.disabled = false
      saveBtn.textContent = 'Criar'
    }
  }
}

async function renderCategories(wrap, seq) {
  const country = listingCountry('categories')
  const categories = await endpoints.admin.categories(country).catch(() => [])
  if (!isAdminRefreshCurrent(seq)) return
  adminState.categories = categories

  wrap.append(
    el('div', { class: 'admin-toolbar' },
      countryFilterSelect('categories'),
      el('button', { class: 'btn-accent', onclick: newCategoryForm }, 'Nova categoria'),
    ),
  )

  const table = el('div', { class: 'admin-table' })
  if (categories.length === 0) table.append(el('p', { class: 'empty-state' }, 'Nenhuma categoria ainda.'))
  for (const c of categories) {
    table.append(
      el('div', { class: 'admin-row' },
        el('div', { class: 'admin-row-main', style: 'cursor:pointer' },
          el('p', { class: 'admin-row-title', onclick: () => categoryForm(c) }, c.name),
          el('p', { class: 'admin-row-sub' }, [
            pluralize(c.songCount ?? 0, 'música', 'músicas'),
          ].filter(Boolean).join(' • ')),
        ),
        el('div', { class: 'admin-row-actions' },
          el('button', { class: 'btn-secondary', onclick: () => categoryForm(c) }, 'Gerenciar'),
          el('button', { class: 'icon-btn', 'aria-label': 'Excluir', onclick: () => deleteCategory(c) }, '✕'),
        ),
      ),
    )
  }
  wrap.append(table)
}

function categoryForm(cat) {
  const nameInput = el('input', { class: 'form-input', type: 'text', value: cat.name, placeholder: 'Nome da categoria' })
  const photoPreview = el('img', { class: 'track-art', src: artworkUrl(cat.id, 96), alt: '', style: 'width:56px;height:56px;border-radius:8px;display:block;object-fit:cover' })
  const filterInput = el('input', { class: 'form-input', type: 'text', placeholder: 'Filtrar músicas…' })
  const songsBox = el('div', { class: 'modal-scroll' })
  const errEl = el('p', { class: 'login-error' })
  const saveBtn = el('button', { class: 'btn-accent', onclick: save }, 'Salvar')
  const overlay = mountModal('modal modal-wide',
    el('h3', {}, `Categoria: ${cat.name}`),
    nameInput,
    el('div', { class: 'modal-section-label' }, 'Foto da categoria'),
    el('div', { style: 'display:flex;align-items:center;gap:12px' },
      photoPreview,
      el('div', { style: 'display:flex;flex-direction:column;gap:6px' },
        el('button', { class: 'btn-secondary', onclick: () => uploadCatPhoto() }, 'Enviar foto'),
        el('button', { class: 'btn-secondary', onclick: () => removeCatPhoto() }, 'Remover foto'),
      ),
    ),
    el('div', { class: 'modal-section-label' }, 'Músicas'),
    filterInput,
    songsBox,
    errEl,
    el('div', { class: 'modal-actions' },
      saveBtn,
      el('button', { class: 'btn-secondary', onclick: () => overlay.remove() }, 'Cancelar'),
    ),
  )

  let assignedSongIds = []
  let songs = []
  saveBtn.disabled = true
  Promise.all([endpoints.admin.category(cat.id), endpoints.admin.songs()]).then(([category, data]) => {
    assignedSongIds = category.songIds ?? []
    songs = data.songs ?? []
    saveBtn.disabled = false
    buildList(filterInput.value)
  }).catch((err) => { errEl.textContent = err.message })

  function buildList(filter) {
    songsBox.innerHTML = ''
    const f = filter.toLowerCase()
    for (const s of songs) {
      if (f && !s.title.toLowerCase().includes(f) && !(s.artist || '').toLowerCase().includes(f)) continue
      const box = el('input', { type: 'checkbox', id: `song-${s.id}` })
      box.checked = assignedSongIds.includes(s.id)
      box.addEventListener('change', () => {
        if (box.checked) assignedSongIds.push(s.id)
        else assignedSongIds = assignedSongIds.filter((x) => x !== s.id)
      })
      songsBox.append(
        el('div', { class: 'admin-row' },
          el('div', { class: 'admin-row-main', style: 'display:flex;align-items:center;gap:8px' },
            el('img', { class: 'track-art', src: artworkUrl(s.id, 48), alt: '' }),
            box,
            el('span', {}, `${s.title}${s.artist ? ` — ${s.artist}` : ''}`),
          ),
          el('div', { class: 'admin-row-actions' },
            el('button', { class: 'btn-secondary', onclick: () => uploadSongPhoto(s) }, 'Enviar foto'),
            el('button', { class: 'btn-secondary', onclick: () => removeSongPhoto(s) }, 'Remover foto'),
          ),
        ),
      )
    }
    if (songsBox.children.length === 0) songsBox.append(el('p', { class: 'modal-empty' }, 'Nenhuma música. Envie músicas na aba "Músicas".'))
  }

  filterInput.addEventListener('input', (e) => buildList(e.target.value))

  function refreshCatPhotoPreview() {
    photoPreview.src = artworkUrl(cat.id, 96) + '&t=' + Date.now()
  }

  function uploadCatPhoto() {
    const input = el('input', { type: 'file', accept: 'image/*', style: 'display:none' })
    input.addEventListener('change', async () => {
      const file = input.files[0]
      if (!file) return
      try {
        await endpoints.admin.uploadCategoryPhoto(cat.id, file)
        refreshCatPhotoPreview()
      } catch (err) {
        alert(err.message)
      }
    })
    document.body.append(input)
    input.click()
  }

  async function removeCatPhoto() {
    if (!window.confirm('Remover a foto desta categoria?')) return
    try {
      await endpoints.admin.deleteCategoryPhoto(cat.id)
      refreshCatPhotoPreview()
    } catch (err) {
      alert(err.message)
    }
  }

  async function save() {
    errEl.textContent = ''
    const name = nameInput.value.trim()
    saveBtn.disabled = true
    try {
      await endpoints.admin.updateCategory(cat.id, { name, songIds: assignedSongIds })
      overlay.remove()
      refreshApp()
    } catch (err) {
      errEl.textContent = err.message
    } finally {
      saveBtn.disabled = false
    }
  }
}

async function deleteCategory(c) {
  if (!window.confirm(`Excluir a categoria “${c.name}”? Os clientes perdem o acesso imediatamente.`)) return
  try {
    await endpoints.admin.deleteCategory(c.id)
    refreshApp()
  } catch (err) {
    alert(err.message)
  }
}

async function renderCatalogList(wrap, seq, tab, view, refresh) {
  const isArtist = tab === 'artists'
  const country = listingCountry(tab)
  if (view.error) wrap.append(el('p', { role: 'alert' }, view.error))
  let items
  try {
    items = await endpoints.admin[tab](country)
  } catch (err) {
    if (isAdminRefreshCurrent(seq)) {
      wrap.append(countryFilterSelect(tab), el('p', { role: 'alert' }, err.message), el('button', { class: 'btn-secondary', onclick: refresh }, 'Tentar novamente'))
    }
    return
  }
  if (!isAdminRefreshCurrent(seq)) return
  const table = el('div', { class: 'admin-table' })
  const buttons = []
  if (!items.length) table.append(el('p', { class: 'empty-state' }, isArtist ? 'Nenhum artista cadastrado.' : 'Nenhuma playlist cadastrada.'))
  for (const item of items) {
    const main = el('div', { class: 'admin-row-main' }, el('p', { class: 'admin-row-title' }, item.name))
    if (!isArtist) main.append(el('p', { class: 'admin-row-sub' }, item.ownerName))
    const button = el('button', {
      class: 'btn-secondary admin-danger',
      'aria-label': `Excluir ${item.name}`,
      onclick: () => remove(item, button),
    }, item.id === view.pendingId ? 'Excluindo…' : 'Excluir')
    button.disabled = view.pendingId !== null
    buttons.push(button)
    table.append(el('div', { class: 'admin-row' }, main,
      el('p', { class: 'admin-row-sub' }, pluralize(item.songCount, 'faixa', 'faixas')),
      button,
    ))
  }
  wrap.append(el('div', { class: 'admin-toolbar' }, countryFilterSelect(tab)), table)

  async function remove(item, button) {
    if (view.pendingId !== null) return
    const message = isArtist
      ? `Excluir o artista “${item.name}”? Todas as músicas vinculadas serão apagadas permanentemente do armazenamento, inclusive as de outros países e as que estão em playlists.`
      : `Excluir a playlist “${item.name}” de ${item.ownerName}? As músicas continuarão disponíveis no catálogo.`
    if (!window.confirm(message)) return
    view.pendingId = item.id
    view.error = ''
    button.textContent = 'Excluindo…'
    buttons.forEach((action) => { action.disabled = true })
    try {
      if (isArtist) await endpoints.admin.deleteArtist(item.id)
      else await endpoints.admin.deletePlaylist(item.id)
      window.dispatchEvent(new Event(PLAYLISTS_CHANGED_EVENT))
    } catch (err) {
      view.error = err.message
    } finally {
      view.pendingId = null
      if (wrap.isConnected && adminTab === tab) refresh()
    }
  }
}

const SONG_SELECTION_LIMIT = 100
const songDateFormat = new Intl.DateTimeFormat('pt-BR', { dateStyle: 'short', timeStyle: 'short' })

async function renderSongs(wrap, seq, view, refresh) {
  const country = listingCountry('songs')
  // A different country is a different list: go back to the first page and drop
  // the selection, or a bulk delete could hit songs that are no longer visible.
  if (view.country !== country) Object.assign(view, { country, page: 1, selected: new Map() })
  let data
  try {
    const query = { page: view.page, sort: view.sort, order: view.order }
    if (country) query.country = country
    data = await endpoints.admin.songsPage(query)
  } catch (err) {
    if (isAdminRefreshCurrent(seq)) {
      wrap.append(countryFilterSelect('songs'), el('p', { role: 'alert' }, err.message), el('button', { class: 'btn-secondary', onclick: refresh }, 'Tentar novamente'))
    }
    return
  }
  if (!isAdminRefreshCurrent(seq)) return
  const songs = data.songs ?? []
  const categories = data.categoryList ?? []
  const categoryNames = Object.fromEntries(categories.map((c) => [c.id, c.name]))
  adminState.categories = categories
  view.page = data.page
  const pages = Math.max(1, Math.ceil(data.total / data.pageSize))

  const sort = el('select', { class: 'form-input', 'aria-label': 'Ordenar músicas', onchange: () => {
    const [field, order] = sort.value.split('/')
    Object.assign(view, { page: 1, sort: field, order })
    refresh()
  } },
  el('option', { value: 'createdAt/desc' }, 'Mais recentes primeiro'),
  el('option', { value: 'createdAt/asc' }, 'Mais antigas primeiro'),
  el('option', { value: 'duration/asc' }, 'Menor duração primeiro'),
  el('option', { value: 'duration/desc' }, 'Maior duração primeiro'))
  sort.value = view.sort + '/' + view.order

  const bulkDelete = el('button', { class: 'btn-secondary admin-danger', onclick: () => removeSongs([...view.selected.keys()]) })
  const selectPage = el('input', { type: 'checkbox' })
  const selectionCount = el('span', { class: 'admin-row-sub', role: 'status' })
  const status = el('p', { class: 'admin-row-sub admin-song-status', role: 'status' }, view.message)
  const previous = el('button', { class: 'btn-secondary', onclick: () => { view.page--; refresh() } }, 'Anterior')
  const next = el('button', { class: 'btn-secondary', onclick: () => { view.page++; refresh() } }, 'Próxima')

  wrap.append(
    el('div', { class: 'admin-toolbar' },
      countryFilterSelect('songs'),
      el('button', { class: 'btn-accent', onclick: uploadForm }, 'Enviar música'),
      el('button', { class: 'btn-secondary', onclick: uploadFolderForm }, 'Enviar pasta'),
      sort,
    ),
    el('div', { class: 'admin-toolbar admin-song-selection' },
      el('label', {}, selectPage, 'Selecionar esta página'),
      bulkDelete, selectionCount,
    ),
    status,
  )

  const checkboxes = new Map()
  const deleteButtons = []
  const table = el('div', { class: 'admin-table' })
  if (!songs.length) table.append(el('p', { class: 'empty-state' }, 'Nenhuma música cadastrada.'))
  for (const song of songs) {
    const checkbox = el('input', { type: 'checkbox', 'aria-label': 'Selecionar ' + song.title })
    checkbox.addEventListener('change', () => {
      if (checkbox.checked) view.selected.set(song.id, song.title)
      else view.selected.delete(song.id)
      updateControls()
    })
    checkboxes.set(song.id, checkbox)
    const deleteButton = el('button', { class: 'btn-secondary admin-danger', 'aria-label': 'Excluir ' + song.title, onclick: () => removeSongs([song.id], song.title) }, 'Excluir')
    deleteButtons.push(deleteButton)
    const cats = (data.categoryIds?.[song.id] ?? []).map((id) => categoryNames[id]).filter(Boolean)
    const date = new Date(song.createdAt)
    const createdAt = Number.isNaN(date.getTime()) ? '—' : songDateFormat.format(date)
    table.append(
      el('div', { class: 'admin-row' },
        el('div', { class: 'admin-row-main', style: 'display:flex;align-items:center;gap:8px' },
          checkbox,
          el('img', { class: 'track-art', src: artworkUrl(song.id, 48), alt: '' }),
          el('div', { style: 'min-width:0' },
            el('p', { class: 'admin-row-title' }, song.title),
            el('p', { class: 'admin-row-sub' }, [song.artist || 'Desconhecido', song.format, fmtDuration(song.duration)].filter(Boolean).join(' • ')),
            el('p', { class: 'admin-row-sub' }, 'Criada em ' + createdAt),
            el('div', { class: 'admin-chips' }, ...cats.map((name) => el('span', { class: 'chip' }, name))),
            el('div', { class: 'admin-chips' }, ...(song.global ? [el('span', { class: 'chip' }, 'Global')] : (song.countries ?? []).map((code) => el('span', { class: 'chip' }, COUNTRIES[code]?.name ?? code)))),
          ),
        ),
        el('div', { class: 'admin-row-actions' },
          el('button', { class: 'btn-secondary', onclick: () => uploadSongPhoto(song) }, 'Enviar foto'),
          el('button', { class: 'btn-secondary', onclick: () => removeSongPhoto(song) }, 'Remover foto'),
          el('button', { class: 'btn-secondary', onclick: () => editSongCountries(song, refresh) }, 'Países'),
          deleteButton,
        ),
      ),
    )
  }
  wrap.append(table, el('nav', { class: 'admin-toolbar admin-pagination', 'aria-label': 'Paginação de músicas' },
    previous, el('span', { class: 'admin-row-sub' }, 'Página ' + data.page + ' de ' + pages + ' • ' + pluralize(data.total, 'música', 'músicas')), next,
  ))

  selectPage.addEventListener('change', () => {
    for (const song of songs) {
      if (selectPage.checked) view.selected.set(song.id, song.title)
      else view.selected.delete(song.id)
    }
    updateControls()
  })
  updateControls()

  function updateControls() {
    const selectedHere = songs.filter((song) => view.selected.has(song.id)).length
    const count = view.selected.size
    for (const [id, checkbox] of checkboxes) {
      checkbox.checked = view.selected.has(id)
      checkbox.disabled = view.deleting || (!checkbox.checked && count >= SONG_SELECTION_LIMIT)
    }
    selectPage.checked = songs.length > 0 && selectedHere === songs.length
    selectPage.indeterminate = selectedHere > 0 && !selectPage.checked
    selectPage.disabled = view.deleting || !songs.length || (!selectPage.checked && count + songs.length - selectedHere > SONG_SELECTION_LIMIT)
    bulkDelete.disabled = view.deleting || count === 0
    bulkDelete.textContent = 'Excluir selecionadas'
    selectionCount.textContent = pluralize(count, 'selecionada', 'selecionadas') + ' de até ' + SONG_SELECTION_LIMIT
    deleteButtons.forEach((button) => { button.disabled = view.deleting })
    sort.disabled = view.deleting
    previous.disabled = view.deleting || view.page === 1
    next.disabled = view.deleting || view.page === pages
  }

  async function removeSongs(ids, singleTitle) {
    if (!ids.length || view.deleting) return
    const target = singleTitle === undefined ? pluralize(ids.length, 'música selecionada', 'músicas selecionadas') : '“' + singleTitle + '”'
    if (!confirm('Excluir definitivamente ' + target + '? O áudio será apagado do armazenamento.')) return
    view.deleting = true
    view.message = 'Excluindo músicas…'
    status.textContent = view.message
    updateControls()
    try {
      if (singleTitle !== undefined) {
        await endpoints.admin.deleteSong(ids[0])
        view.selected.delete(ids[0])
        view.message = 'Música excluída.'
      } else {
        const { results } = await endpoints.admin.deleteSongs(ids)
        const failures = []
        for (const result of results) {
          if (result.error) failures.push(view.selected.get(result.id) || result.id)
          else view.selected.delete(result.id)
        }
        view.message = pluralize(results.length - failures.length, 'música excluída', 'músicas excluídas') + '.'
        if (failures.length) view.message += ' Tente novamente para: ' + failures.join(', ') + '.'
      }
    } catch (err) {
      view.message = err.message
    } finally {
      view.deleting = false
      if (wrap.isConnected && adminTab === 'songs') refresh()
    }
  }
}

function editSongCountries(song, refresh) {
  const globalBox = el('input', { type: 'checkbox', checked: !!song.global })
  const countryBoxes = Object.values(COUNTRIES).map((country) => {
    const input = el('input', { type: 'checkbox', value: country.code, checked: (song.countries ?? []).includes(country.code) })
    input.disabled = globalBox.checked
    return el('label', { class: 'country-assignment-option' }, input, `${country.name} (${country.dial})`)
  })
  const status = el('p', { class: 'login-error', role: 'status' })
  const save = el('button', { class: 'btn-accent', type: 'button' }, 'Salvar')
  const overlay = mountModal('modal modal-upload',
    el('h3', {}, 'Disponibilidade da música'),
    el('p', { class: 'upload-info' }, song.title),
    el('label', { class: 'country-assignment-option' }, globalBox, 'Disponibilizar globalmente'),
    el('div', { class: 'country-assignment-list' }, ...countryBoxes),
    status,
    el('div', { class: 'modal-actions' }, save, el('button', { class: 'btn-secondary', type: 'button', onclick: () => overlay.remove() }, 'Cancelar')),
  )
  globalBox.addEventListener('change', () => countryBoxes.forEach((label) => { label.firstElementChild.disabled = globalBox.checked }))
  save.addEventListener('click', async () => {
    const countries = countryBoxes.filter((label) => label.firstElementChild.checked).map((label) => label.firstElementChild.value)
    if (!globalBox.checked && countries.length === 0) {
      status.textContent = 'Selecione ao menos um país ou disponibilize globalmente.'
      return
    }
    save.disabled = true
    try {
      await endpoints.admin.updateSongCountries(song.id, countries, globalBox.checked)
      overlay.remove()
      refresh()
    } catch (err) {
      status.textContent = err.message
      save.disabled = false
    }
  })
}

function countryAssignmentControl() {
  const globalBox = el('input', { type: 'checkbox', checked: true })
  const options = Object.values(COUNTRIES).map((country) => {
    const input = el('input', { type: 'checkbox', value: country.code, disabled: true })
    return el('label', { class: 'country-assignment-option' }, input, country.name)
  })
  globalBox.addEventListener('change', () => options.forEach((label) => { label.firstElementChild.disabled = globalBox.checked }))
  const node = el('div', { class: 'country-assignment-control' },
    el('label', { class: 'country-assignment-option' }, globalBox, 'Disponibilizar globalmente'),
    el('div', { class: 'country-assignment-list' }, ...options),
  )
  return {
    node,
    appendTo(formData) {
      formData.append('global', String(globalBox.checked))
      if (!globalBox.checked) for (const label of options) if (label.firstElementChild.checked) formData.append('countries', label.firstElementChild.value)
    },
    valid() { return globalBox.checked || options.some((label) => label.firstElementChild.checked) },
  }
}

// mountModal builds a modal shell (backdrop plus centred panel) from its innards
// and attaches it. Clicking the backdrop dismisses it; the panel must stop the
// click only if it needs to, which none do. Returns the overlay so callers can
// remove it.
function mountModal(panelClass, ...children) {
  const overlay = el('div', { class: 'modal-overlay' }, el('div', { class: panelClass }, ...children))
  overlay.addEventListener('click', (e) => { if (e.target === overlay) overlay.remove() })
  document.body.append(overlay)
  return overlay
}

// wireDropzone makes a dropzone behave like its hidden file input: click opens
// the picker, a dropped file fills the input, and either path calls onChange.
function wireDropzone(dropzone, fileInput, onChange) {
  dropzone.addEventListener('click', () => fileInput.click())
  dropzone.addEventListener('dragover', (e) => { e.preventDefault(); dropzone.classList.add('drag') })
  dropzone.addEventListener('dragleave', () => dropzone.classList.remove('drag'))
  dropzone.addEventListener('drop', (e) => {
    e.preventDefault()
    dropzone.classList.remove('drag')
    if (e.dataTransfer.files.length) fileInput.files = e.dataTransfer.files
    onChange()
  })
  fileInput.addEventListener('change', onChange)
}

function uploadForm() {
  const fileInput = el('input', { class: 'upload-file-input', type: 'file', accept: 'audio/*' })
  const dropTitle = el('p', { class: 'upload-dropzone-title' }, 'Arraste o arquivo de áudio ou clique para escolher')
  const dropHint = el('p', { class: 'upload-dropzone-hint' }, 'mp3, m4a, flac, ogg, wav…')
  const dropzone = el(
    'div',
    { class: 'upload-dropzone' },
    el('span', { class: 'upload-dropzone-icon', html: '&#9835;' }),
    dropTitle,
    dropHint,
  )
  function updateFile() {
    const f = fileInput.files[0]
    if (!f) return
    dropzone.classList.add('has-file')
    dropTitle.textContent = f.name
    dropHint.textContent = fmtMB(f.size)
  }
  wireDropzone(dropzone, fileInput, updateFile)

  const titleInput = el('input', { class: 'form-input', type: 'text', placeholder: 'Ex.: Louvor da Manhã', autocomplete: 'off' })
  const artistInput = el('input', { class: 'form-input', type: 'text', placeholder: 'Ex.: Ministério Coral', autocomplete: 'off' })
  const catSelect = el('select', { class: 'form-input' },
    el('option', { value: '' }, 'Sem categoria'),
    ...adminState.categories.map((c) => el('option', { value: c.id }, c.name)),
  )
  const assignment = countryAssignmentControl()
  const photoInput = el('input', { class: 'upload-file-input', type: 'file', accept: 'image/*' })
  const photoLabel = el('span', {}, 'Adicionar foto da música')
  const photoDrop = el(
    'div',
    { class: 'upload-photo-drop' },
    el('span', { html: '&#128247;' }),
    photoLabel,
  )
  wireDropzone(photoDrop, photoInput, () => {
    const f = photoInput.files[0]
    if (f) photoLabel.textContent = f.name
  })
  const statusEl = el('p', { class: 'login-error' })

  const field = (label, control) =>
    el('label', { class: 'upload-field' }, el('span', { class: 'upload-label' }, label), control)

  const submitBtn = el('button', { class: 'btn-accent', onclick: submit }, 'Enviar')
  const overlay = mountModal('modal modal-upload',
    el('h3', {}, 'Enviar música'),
    el('div', { class: 'modal-section-label' }, 'Arquivo de áudio'),
    dropzone,
    fileInput,
    el('div', { class: 'upload-grid' },
      field('Título (opcional)', titleInput),
      field('Artista (opcional)', artistInput),
    ),
    field('Categoria', catSelect),
    field('Disponibilidade por país', assignment.node),
    el('div', { class: 'modal-section-label' }, 'Foto da música (opcional)'),
    photoDrop,
    photoInput,
    el('p', { class: 'upload-info' }, 'Se o arquivo tiver capa embutida, ela é usada automaticamente. Uma foto enviada aqui substitui a embutida.'),
    statusEl,
    el('div', { class: 'modal-actions' },
      submitBtn,
      el('button', { class: 'btn-secondary', onclick: () => overlay.remove() }, 'Cancelar'),
    ),
  )

  async function submit() {
    const file = fileInput.files[0]
    if (!file) {
      statusEl.textContent = 'Selecione um arquivo de áudio.'
      dropzone.classList.add('error')
      return
    }
    if (!assignment.valid()) {
      statusEl.textContent = 'Selecione ao menos um país ou disponibilize globalmente.'
      return
    }
    const fd = new FormData()
    fd.append('song', file)
    if (titleInput.value.trim()) fd.append('title', titleInput.value.trim())
    if (artistInput.value.trim()) fd.append('artist', artistInput.value.trim())
    if (catSelect.value) fd.append('categoryId', catSelect.value)
    if (photoInput.files[0]) fd.append('photo', photoInput.files[0])
    assignment.appendTo(fd)

    submitBtn.disabled = true
    submitBtn.textContent = 'Enviando…'
    statusEl.textContent = 'Enviando e indexando…'
    statusEl.classList.remove('login-error')
    statusEl.classList.add('upload-info')
    try {
      await endpoints.admin.uploadSong(fd)
      overlay.remove()
      alert('Música enviada com sucesso.')
      refreshApp()
    } catch (err) {
      statusEl.textContent = err.message
      statusEl.classList.remove('upload-info')
      statusEl.classList.add('login-error')
      submitBtn.disabled = false
      submitBtn.textContent = 'Enviar'
    }
  }
}

// The accepted audio extensions come from /api/settings, which the server
// derives from the one format table the scanner and streamer also use.
let audioExtensions = null
async function isAudioFile(name) {
  const i = name.lastIndexOf('.')
  if (i < 0) return false
  if (audioExtensions === null) {
    try { audioExtensions = (await endpoints.settings()).audioExtensions ?? [] } catch { audioExtensions = [] }
  }
  return audioExtensions.includes(name.slice(i + 1).toLowerCase())
}

function uploadFolderForm() {
  // webkitdirectory lets the user pick a whole folder; each File keeps its
  // relative path but only the audio files matter here.
  const fileInput = el('input', { class: 'upload-file-input', type: 'file', webkitdirectory: true, multiple: true })
  const dropTitle = el('p', { class: 'upload-dropzone-title' }, 'Selecione a pasta de músicas ou arraste aqui')
  const dropHint = el('p', { class: 'upload-dropzone-hint' }, 'Todas as músicas da pasta serão enviadas em sequência')
  const dropzone = el(
    'div',
    { class: 'upload-dropzone' },
    el('span', { class: 'upload-dropzone-icon', html: '&#128193;' }),
    dropTitle,
    dropHint,
  )
  let selected = []
  async function updateFiles() {
    const candidates = Array.from(fileInput.files || [])
    const keep = await Promise.all(candidates.map((f) => isAudioFile(f.name)))
    selected = candidates.filter((_, i) => keep[i])
    const total = selected.reduce((acc, f) => acc + f.size, 0)
    dropzone.classList.toggle('has-file', selected.length > 0)
    if (selected.length === 0) {
      dropTitle.textContent = 'Nenhum arquivo de áudio encontrado'
      dropHint.textContent = 'Escolha outra pasta'
    } else {
      dropTitle.textContent = `${pluralize(selected.length, 'música', 'músicas')} na pasta`
      dropHint.textContent = `Total de ${fmtMB(total)}`
    }
    updateStartBtn()
  }
  wireDropzone(dropzone, fileInput, updateFiles)

  const catSelect = el('select', { class: 'form-input' },
    el('option', { value: '' }, 'Selecione a categoria…'),
    ...adminState.categories.map((c) => el('option', { value: c.id }, c.name)),
  )
  const assignment = countryAssignmentControl()
  catSelect.addEventListener('change', updateStartBtn)

  const statusEl = el('p', { class: 'login-error' })
  const fillEl = el('div', { class: 'upload-progress-fill', style: 'width:0%' })
  const textEl = el('p', { class: 'upload-progress-text' })
  const progressWrap = el('div', { class: 'upload-progress', style: 'display:none' },
    el('div', { class: 'upload-progress-bar' }, fillEl),
    textEl,
  )
  const failsEl = el('div', { class: 'upload-fails', style: 'display:none' })

  const startBtn = el('button', { class: 'btn-accent', onclick: start }, 'Enviar')
  const cancelBtn = el('button', { class: 'btn-secondary', onclick: () => overlay.remove() }, 'Cancelar')
  const overlay = mountModal('modal modal-upload',
    el('h3', {}, 'Enviar pasta'),
    dropzone,
    fileInput,
    el('div', { class: 'modal-section-label' }, 'Categoria das músicas'),
    catSelect,
    el('div', { class: 'modal-section-label' }, 'Disponibilidade por país'),
    assignment.node,
    el('p', { class: 'upload-info' }, 'Todas as músicas da pasta entram nesta categoria. Título, artista e capa embutida vêm das tags do arquivo.'),
    statusEl,
    progressWrap,
    failsEl,
    el('div', { class: 'modal-actions' },
      startBtn,
      cancelBtn,
    ),
  )

  function updateStartBtn() {
    startBtn.disabled = selected.length === 0 || !catSelect.value || !assignment.valid()
  }

  async function start() {
    if (selected.length === 0) {
      statusEl.textContent = 'Selecione uma pasta com músicas.'
      statusEl.classList.add('login-error')
      return
    }
    if (!catSelect.value) {
      statusEl.textContent = 'Escolha uma categoria para as músicas.'
      statusEl.classList.add('login-error')
      return
    }
    if (!assignment.valid()) {
      statusEl.textContent = 'Selecione ao menos um país ou disponibilize globalmente.'
      statusEl.classList.add('login-error')
      return
    }
    statusEl.textContent = ''
    statusEl.classList.remove('login-error', 'upload-info')
    progressWrap.style.display = ''
    failsEl.style.display = 'none'
    failsEl.innerHTML = ''
    startBtn.disabled = true
    cancelBtn.disabled = true
    cancelBtn.textContent = 'Aguarde…'

    let ok = 0
    const fails = []
    for (let i = 0; i < selected.length; i++) {
      const f = selected[i]
      textEl.textContent = `Enviando ${i + 1} de ${selected.length}: ${f.name} (${fmtMB(f.size)})`
      fillEl.style.width = `${Math.round((i / selected.length) * 100)}%`
      const fd = new FormData()
      fd.append('song', f)
      fd.append('categoryId', catSelect.value)
      assignment.appendTo(fd)
      try {
        await endpoints.admin.uploadSong(fd)
        ok++
      } catch (err) {
        fails.push({ name: f.name, msg: err.message })
        failsEl.style.display = ''
        const row = el('p', { class: 'upload-fail' }, '✕ ', el('strong', {}, f.name), ` — ${err.message}`)
        failsEl.append(row)
      }
    }
    fillEl.style.width = '100%'
    textEl.textContent = `Concluído: ${pluralize(ok, 'música enviada', 'músicas enviadas')}${fails.length ? `, ${pluralize(fails.length, 'falha', 'falhas')}` : ''}.`
    startBtn.disabled = false
    startBtn.textContent = 'Fechar'
    startBtn.onclick = () => overlay.remove()
    cancelBtn.style.display = 'none'
    refreshApp()
  }
}

function uploadSongPhoto(s) {
  const input = el('input', { type: 'file', accept: 'image/*', style: 'display:none' })
  input.addEventListener('change', async () => {
    const file = input.files[0]
    if (!file) return
    try {
      await endpoints.admin.uploadSongPhoto(s.id, file)
      alert('Foto atualizada.')
    } catch (err) {
      alert(err.message)
    }
  })
  document.body.append(input)
  input.click()
}

async function removeSongPhoto(s) {
  try {
    await endpoints.admin.deleteSongPhoto(s.id)
    alert('Foto removida.')
  } catch (err) {
    alert(err.message)
  }
}
