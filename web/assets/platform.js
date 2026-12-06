// Browser facts and PWA entry points shared by the ES module app (app.js) and
// the classic script (pwa.js). A classic script cannot import a module, so
// everything they share lives on this one object instead of ad-hoc globals.
;(function () {
  function isIOS() {
    return /iP(hone|od|ad)/.test(navigator.userAgent) ||
      (navigator.platform === 'MacIntel' && navigator.maxTouchPoints > 1)
  }

  function isInstalled() {
    return window.matchMedia('(display-mode: standalone)').matches ||
      window.navigator.standalone === true
  }

  function appMode() {
    return window.__APP_CONFIG__?.mode || 'legacy'
  }

  function hostCountry() {
    return window.__APP_CONFIG__?.country || ''
  }

  // The admin login page and the per-country login pages are real paths (not
  // hash routes) and show neither the install overlay nor the notification
  // gate.
  function onAdminLogin() {
    if (appMode() === 'country') return false
    const p = window.location.pathname.replace(/\/+$/, '')
    return p === '/admin/login' || (p === '/admin' && !window.location.hash)
  }

  function onCountryLogin() {
    if (appMode() === 'main') return false
    if (appMode() === 'country') {
      return /^\/(login|register)\/?$/.test(window.location.pathname)
    }
    return /^\/[a-zA-Z]{2}\/(login|register)\/?$/.test(window.location.pathname)
  }

  window.__pmPlatform = {
    isIOS,
    isInstalled,
    appMode,
    hostCountry,
    onAdminLogin,
    onCountryLogin,
    // Written by pwa.js once it wires the install flow.
    install: null,
    dismissInstall: null,
  }
})()
