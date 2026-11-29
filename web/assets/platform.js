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

  // The admin login page and the per-country login pages are real paths (not
  // hash routes) and show neither the install overlay nor the notification
  // gate.
  function onAdminLogin() {
    const p = window.location.pathname.replace(/\/+$/, '')
    return p === '/admin/login' || (p === '/admin' && !window.location.hash)
  }

  function onCountryLogin() {
    return /^\/[a-zA-Z]{2}\/(login|register)\/?$/.test(window.location.pathname)
  }

  window.__pmPlatform = {
    isIOS,
    isInstalled,
    onAdminLogin,
    onCountryLogin,
    // Written by pwa.js once it wires the install flow.
    install: null,
    dismissInstall: null,
  }
})()
