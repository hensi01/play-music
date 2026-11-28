// PWA install popup: the card carries a single install button. Browsers that
// expose beforeinstallprompt open their native install confirmation on click;
// other browsers get a short fallback label on the same button.
(function () {
  let deferredPrompt = null
  let activeOverlay = null

  function closeOverlay() {
    if (!activeOverlay) return
    activeOverlay.remove()
    activeOverlay = null
    window.removeEventListener('keydown', onOverlayKeydown)
  }

  function onOverlayKeydown(event) {
    if (event.key === 'Escape') closeOverlay()
  }

  function fallbackLabel() {
    return window.__pmPlatform.isIOS()
      ? 'Use Compartilhar para adicionar à tela inicial'
      : 'Instale pelo menu do navegador'
  }

  async function requestInstall(prompt, overlay, onFallback) {
    try {
      await prompt.prompt()
      await prompt.userChoice
      if (overlay === activeOverlay) closeOverlay()
    } catch {
      const button = overlay?.querySelector('[data-act="install"]')
      if (button) {
        button.disabled = false
        button.textContent = fallbackLabel()
      }
      onFallback?.(fallbackLabel())
    }
  }

  window.addEventListener('beforeinstallprompt', (event) => {
    event.preventDefault()
    deferredPrompt = event
    const button = activeOverlay?.querySelector('[data-act="install"]')
    if (button) {
      button.disabled = false
      button.textContent = 'Instalar aplicativo'
    }
  })

  window.addEventListener('appinstalled', () => {
    deferredPrompt = null
    closeOverlay()
  })

  function buildCard() {
    const card = document.createElement('div')
    card.className = 'pwa-card'
    card.setAttribute('role', 'dialog')
    card.setAttribute('aria-modal', 'true')
    card.setAttribute('aria-label', 'Instalar Mi Ritmo')
    card.innerHTML =
      '<span class="promo-icon" aria-hidden="true"><svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round"><rect x="5" y="2" width="14" height="20" rx="3"/><path d="M12 6v9m-3-3 3 3 3-3M10 19h4"/></svg></span>' +
      '<p class="promo-eyebrow">TENHA O MI RITMO SEMPRE COM VOCÊ</p>' +
      '<h1>Instale o Mi Ritmo</h1>' +
      '<p class="promo-description">Instale o aplicativo opcionalmente para acessar suas músicas diretamente pela tela inicial.</p>' +
      '<button type="button" class="pwa-btn primary" data-act="install">Instalar aplicativo</button>' +
      '<button type="button" class="pwa-btn" data-act="dismiss" style="margin-top:10px">Agora não</button>'

    card.querySelector('[data-act="dismiss"]').addEventListener('click', closeOverlay)
    card.querySelector('[data-act="install"]').addEventListener('click', async (event) => {
      const button = event.currentTarget
      const prompt = deferredPrompt
      if (!prompt) {
        button.textContent = fallbackLabel()
        return
      }

      // Each beforeinstallprompt event can only be used once, and the prompt
      // must be requested directly from the user's click.
      deferredPrompt = null
      button.disabled = true
      button.textContent = 'Abrindo instalação…'
      await requestInstall(prompt, card.closest('.pwa-overlay'))
    })
    return card
  }

  function show() {
    if (window.__pmPlatform.isInstalled() || activeOverlay) return

    const overlay = document.createElement('div')
    overlay.className = 'pwa-overlay'
    overlay.appendChild(buildCard())
    overlay.addEventListener('click', (event) => {
      if (event.target === overlay) closeOverlay()
    })
    activeOverlay = overlay
    document.body.appendChild(overlay)
    window.addEventListener('keydown', onOverlayKeydown)
  }

  window.__pmPlatform.dismissInstall = () => closeOverlay()

  window.__pmPlatform.install = function (onFallback) {
    if (window.__pmPlatform.isInstalled()) return
    if (deferredPrompt) {
      const prompt = deferredPrompt
      deferredPrompt = null
      void requestInstall(prompt, activeOverlay, onFallback)
      return
    }
    if (onFallback) onFallback(fallbackLabel())
    else show()
  }
})()
