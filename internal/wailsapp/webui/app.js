/* QuotaVault mobile PWA client.
 * Vanilla ES2020, zero dependencies, zero external resources.
 * All API-provided data is rendered through textContent (never innerHTML).
 */
(() => {
  'use strict';

  const SVG_NS = 'http://www.w3.org/2000/svg';
  const REFRESH_INTERVAL_MS = 15000;
  const RING_RADIUS = 26;
  const RING_CENTER = 32;
  const RING_CIRCUMFERENCE = 2 * Math.PI * RING_RADIUS;
  const FALLBACK_COLOR = '#7c8aa5';
  const LOGIN_BUTTON_LABEL = 'Apri';
  const PASSKEY_LOGIN_LABEL = 'Sblocca con Face ID / Touch ID';
  const VIEWS = ['card', 'slider', 'grid'];
  const VIEW_LABELS = { card: 'Card', slider: 'Slider', grid: 'Griglia' };
  const VIEW_STORAGE_KEY = 'qv_mobile_view';
  const SWIPE_MIN_DISTANCE = 48;
  const SWIPE_DIRECTION_RATIO = 1.5;

  const DEFAULT_LABELS = {
    remaining: 'Remaining',
    used: 'Used',
    wallet: 'Wallet',
    updated: 'Updated',
    refresh: 'Refresh',
    error: '',
  };

  const state = {
    snapshot: null,
    labels: { ...DEFAULT_LABELS },
    loading: false,
    fetching: false,
    error: '',
    authenticated: false,
    sessionToken: null,
    auth: { checked: false, supported: false, passkeys: 0, platform: false },
    loginKeyMode: false,
    securityOpen: false,
    securityBusy: false,
    securityMessage: '',
    view: loadViewPreference(),
  };

  function loadViewPreference() {
    try {
      const stored = window.localStorage.getItem(VIEW_STORAGE_KEY);
      if (VIEWS.includes(stored)) return stored;
    } catch (_err) {
      /* storage unavailable: fall back to the default view */
    }
    return 'card';
  }

  function setView(view, direction) {
    if (!VIEWS.includes(view) || state.view === view) return;
    state.view = view;
    try {
      window.localStorage.setItem(VIEW_STORAGE_KEY, view);
    } catch (_err) {
      /* storage unavailable: keep the choice for this session only */
    }
    render();
    if ((direction === 'left' || direction === 'right') && shell.feed) {
      const feed = shell.feed;
      const slideClass = 'slide-from-' + direction;
      feed.classList.remove('slide-from-left', 'slide-from-right');
      feed.classList.add(slideClass);
      feed.addEventListener('animationend', () => feed.classList.remove(slideClass), { once: true });
    }
  }

  class AuthError extends Error {
    constructor() {
      super('unauthorized');
      this.name = 'AuthError';
    }
  }

  /* ------------------------------------------------------------ DOM helpers */

  function el(tag, className, text) {
    const node = document.createElement(tag);
    if (className) node.className = className;
    if (text !== undefined && text !== null) node.textContent = String(text);
    return node;
  }

  function svgEl(tag, attrs) {
    const node = document.createElementNS(SVG_NS, tag);
    if (attrs) {
      for (const [key, value] of Object.entries(attrs)) {
        node.setAttribute(key, String(value));
      }
    }
    return node;
  }

  function clampPercent(value) {
    const n = Number(value);
    if (!Number.isFinite(n)) return 0;
    return Math.min(100, Math.max(0, n));
  }

  function formatTime(iso) {
    if (!iso) return '';
    const date = new Date(iso);
    if (Number.isNaN(date.getTime())) return '';
    const hh = String(date.getHours()).padStart(2, '0');
    const mm = String(date.getMinutes()).padStart(2, '0');
    return `${hh}:${mm}`;
  }

  function formatAmount(value) {
    if (typeof value === 'number' && Number.isFinite(value)) return value.toFixed(2);
    if (value === null || value === undefined || value === '') return '—';
    return String(value);
  }

  /* ---------------------------------------------------------------- Shell */

  const shell = {};

  function buildShell() {
    const root = document.getElementById('app');
    if (!root) return;
    root.replaceChildren();

    /* Login view */
    const loginView = el('section', 'login-view');
    loginView.id = 'login-view';
    loginView.hidden = true;

    const form = el('form', 'login-card');
    const logo = el('img', 'login-logo');
    logo.src = '/icons/icon-192.png';
    logo.alt = '';
    logo.width = 72;
    logo.height = 72;

    const title = el('h1', 'login-title', 'QuotaVault');
    const sub = el('p', 'login-sub', 'Inserisci la chiave di accesso');

    const passkeyBtn = el('button', 'btn-biometric');
    passkeyBtn.type = 'button';
    passkeyBtn.hidden = true;
    const passkeyText = el('span', '', PASSKEY_LOGIN_LABEL);
    passkeyBtn.append(buildFaceIdIcon(), passkeyText);
    passkeyBtn.addEventListener('click', handlePasskeyLogin);

    const divider = el('div', 'login-divider');
    divider.hidden = true;
    divider.append(el('span', '', 'oppure'));

    const input = el('input', 'login-input');
    input.type = 'password';
    input.name = 'key';
    input.placeholder = 'Chiave di accesso';
    input.autocomplete = 'off';
    input.inputMode = 'text';
    input.setAttribute('autocomplete', 'off');
    input.setAttribute('autocapitalize', 'off');
    input.setAttribute('autocorrect', 'off');
    input.setAttribute('spellcheck', 'false');
    input.setAttribute('aria-label', 'Chiave di accesso');
    input.required = true;

    const submit = el('button', 'btn-primary', LOGIN_BUTTON_LABEL);
    submit.type = 'submit';

    const loginError = el('p', 'login-error');
    loginError.setAttribute('role', 'alert');
    loginError.hidden = true;

    const keyForm = el('div', 'login-key-form');
    keyForm.append(input, submit);

    const keyToggle = el('button', 'link-button login-key-toggle', 'Usa la chiave');
    keyToggle.type = 'button';
    keyToggle.hidden = true;
    keyToggle.addEventListener('click', () => {
      state.loginKeyMode = !state.loginKeyMode;
      updateLoginMode();
      if (state.loginKeyMode && shell.loginInput) shell.loginInput.focus();
    });

    form.append(logo, title, sub, passkeyBtn, divider, keyForm, keyToggle, loginError);
    form.addEventListener('submit', handleLoginSubmit);
    loginView.append(form);

    /* Main view */
    const mainView = el('div', 'main-view');
    mainView.id = 'main-view';
    mainView.hidden = true;

    const topbar = el('header', 'topbar');
    const brand = el('div', 'brand');

    const mark = el('img', 'brand-mark');
    mark.src = '/icons/icon-192.png';
    mark.alt = '';
    mark.width = 26;
    mark.height = 26;

    const brandText = el('div', 'brand-text');
    const heading = el('h1', 'brand-title', 'QuotaVault');
    const updated = el('span', 'updated');
    updated.setAttribute('aria-live', 'polite');
    brandText.append(heading, updated);
    brand.append(mark, brandText);

    const refreshBtn = el('button', 'refresh-btn');
    refreshBtn.type = 'button';
    refreshBtn.setAttribute('aria-label', 'Refresh');
    const refreshIcon = el('span', 'refresh-icon', '↻');
    refreshIcon.setAttribute('aria-hidden', 'true');
    refreshBtn.append(refreshIcon);
    refreshBtn.addEventListener('click', () => {
      refresh();
    });

    const securityBtn = el('button', 'refresh-btn security-btn');
    securityBtn.type = 'button';
    securityBtn.hidden = true;
    securityBtn.setAttribute('aria-label', 'Accesso biometrico');
    securityBtn.setAttribute('aria-expanded', 'false');
    securityBtn.append(buildFaceIdIcon());
    securityBtn.addEventListener('click', () => {
      state.securityOpen = !state.securityOpen;
      state.securityMessage = '';
      renderSecurityPanel();
    });
    topbar.append(brand, securityBtn, refreshBtn);

    const viewBar = el('div', 'view-bar');
    const viewSwitch = el('div', 'view-switch');
    viewSwitch.setAttribute('role', 'tablist');
    viewSwitch.setAttribute('aria-label', 'Vista');
    const viewButtons = {};
    for (const view of VIEWS) {
      const tab = el('button', 'view-tab', VIEW_LABELS[view]);
      tab.type = 'button';
      tab.setAttribute('role', 'tab');
      tab.setAttribute('aria-selected', 'false');
      tab.addEventListener('click', () => setView(view));
      viewSwitch.append(tab);
      viewButtons[view] = tab;
    }
    const modeLabel = el('span', 'mode-label');
    viewBar.append(viewSwitch, modeLabel);

    const topbarShell = el('div', 'topbar-shell');
    topbarShell.append(topbar, viewBar);

    const content = el('main', 'content');
    const securityPanel = el('section', 'security-panel');
    securityPanel.id = 'security-panel';
    securityPanel.hidden = true;

    const banner = el('div', 'banner');
    banner.setAttribute('role', 'alert');
    banner.hidden = true;

    const feed = el('div', 'feed');
    content.append(securityPanel, banner, feed);
    mainView.append(topbarShell, content);

    root.append(loginView, mainView);

    shell.root = root;
    shell.loginView = loginView;
    shell.loginForm = form;
    shell.loginSub = sub;
    shell.loginInput = input;
    shell.loginSubmit = submit;
    shell.loginError = loginError;
    shell.passkeyBtn = passkeyBtn;
    shell.passkeyText = passkeyText;
    shell.loginDivider = divider;
    shell.keyForm = keyForm;
    shell.keyToggle = keyToggle;
    shell.mainView = mainView;
    shell.updated = updated;
    shell.refreshBtn = refreshBtn;
    shell.securityBtn = securityBtn;
    shell.securityPanel = securityPanel;
    shell.viewButtons = viewButtons;
    shell.modeLabel = modeLabel;
    shell.content = content;
    shell.banner = banner;
    shell.feed = feed;
  }

  /* ---------------------------------------------------------------- Login */

  function setLoginMessage(message) {
    const node = shell.loginError;
    if (!node) return;
    node.textContent = message || '';
    node.hidden = !message;
  }

  function setLoginBusy(busy) {
    const btn = shell.loginSubmit;
    if (!btn) return;
    btn.disabled = busy;
    btn.textContent = busy ? '…' : LOGIN_BUTTON_LABEL;
  }

  function setPasskeyBusy(busy) {
    const btn = shell.passkeyBtn;
    if (!btn) return;
    btn.disabled = busy;
    if (shell.passkeyText) shell.passkeyText.textContent = busy ? '…' : PASSKEY_LOGIN_LABEL;
  }

  function passkeyLoginReady() {
    return state.auth.checked && state.auth.supported && state.auth.passkeys > 0 && state.auth.platform;
  }

  function updateLoginMode() {
    const showPasskey = passkeyLoginReady();
    if (shell.passkeyBtn) shell.passkeyBtn.hidden = !showPasskey;
    if (shell.loginDivider) shell.loginDivider.hidden = !showPasskey;
    if (shell.keyForm) shell.keyForm.hidden = showPasskey && !state.loginKeyMode;
    if (shell.keyToggle) {
      shell.keyToggle.hidden = !showPasskey;
      shell.keyToggle.textContent = state.loginKeyMode ? 'Nascondi la chiave' : 'Usa la chiave';
    }
    if (shell.loginSub) {
      shell.loginSub.textContent = showPasskey
        ? 'Sblocca con Face ID / Touch ID o inserisci la chiave'
        : 'Inserisci la chiave di accesso';
    }
  }

  function showLogin(message) {
    state.authenticated = false;
    state.sessionToken = null;
    state.loading = false;
    state.error = '';
    state.snapshot = null;
    state.securityOpen = false;
    if (shell.mainView) shell.mainView.hidden = true;
    if (shell.banner) {
      shell.banner.textContent = '';
      shell.banner.hidden = true;
    }
    if (shell.feed) shell.feed.replaceChildren();
    if (shell.loginView) shell.loginView.hidden = false;
    setLoginMessage(message || '');
    updateLoginMode();
    window.setTimeout(() => {
      if (!shell.loginView || shell.loginView.hidden) return;
      if ((!passkeyLoginReady() || state.loginKeyMode) && shell.loginInput) {
        shell.loginInput.focus();
      }
    }, 40);
  }

  function showMain() {
    if (shell.loginView) shell.loginView.hidden = true;
    if (shell.mainView) shell.mainView.hidden = false;
    setLoginMessage('');
    state.loginKeyMode = false;
    updateLoginMode();
    renderSecurityPanel();
  }

  async function handleLoginSubmit(event) {
    event.preventDefault();
    const input = shell.loginInput;
    if (!input) return;
    const key = input.value.trim();
    if (!key) {
      input.focus();
      return;
    }
    setLoginBusy(true);
    setLoginMessage('');
    try {
      const res = await fetch('/api/login', {
        method: 'POST',
        credentials: 'same-origin',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ key }),
      });
      if (res.status === 401) {
        input.focus();
        input.select();
        setLoginMessage('Chiave non valida');
        return;
      }
      if (!res.ok) {
        throw new Error(state.labels.error || 'Connection error');
      }
      input.value = '';
      state.authenticated = true;
      state.error = '';
      showMain();
      refreshAuthStatus();
      await loadSnapshot();
    } catch (err) {
      const message = (err && err.message) || state.labels.error || 'Connection error';
      setLoginMessage(message);
    } finally {
      setLoginBusy(false);
    }
  }

  /* -------------------------------------------------------------- Passkeys */

  function buildFaceIdIcon() {
    const svg = svgEl('svg', {
      class: 'biometric-svg',
      viewBox: '0 0 24 24',
      width: '20',
      height: '20',
      fill: 'none',
      stroke: 'currentColor',
      'stroke-width': '1.8',
      'stroke-linecap': 'round',
      'stroke-linejoin': 'round',
      'aria-hidden': 'true',
      focusable: 'false',
    });
    for (const d of [
      'M4 8V6a2 2 0 0 1 2-2h2',
      'M16 4h2a2 2 0 0 1 2 2v2',
      'M20 16v2a2 2 0 0 1-2 2h-2',
      'M8 20H6a2 2 0 0 1-2-2v-2',
      'M9 9.5v1.2',
      'M15 9.5v1.2',
      'M9.1 15a4 4 0 0 0 5.8 0',
    ]) {
      svg.append(svgEl('path', { d }));
    }
    return svg;
  }

  function b64urlToBuffer(value) {
    const text = String(value || '')
      .replace(/-/g, '+')
      .replace(/_/g, '/');
    const padded = text + '='.repeat((4 - (text.length % 4)) % 4);
    const binary = atob(padded);
    const bytes = new Uint8Array(binary.length);
    for (let i = 0; i < binary.length; i += 1) bytes[i] = binary.charCodeAt(i);
    return bytes.buffer;
  }

  function bufferToB64url(value) {
    if (!value) return '';
    const bytes = new Uint8Array(value);
    let binary = '';
    for (let i = 0; i < bytes.length; i += 1) binary += String.fromCharCode(bytes[i]);
    return btoa(binary)
      .replace(/\+/g, '-')
      .replace(/\//g, '_')
      .replace(/=+$/, '');
  }

  function creationOptionsFromJSON(publicKey) {
    if (
      window.PublicKeyCredential &&
      typeof PublicKeyCredential.parseCreationOptionsFromJSON === 'function'
    ) {
      try {
        return PublicKeyCredential.parseCreationOptionsFromJSON(publicKey);
      } catch (_err) {
        /* fall through to the manual conversion */
      }
    }
    return {
      challenge: b64urlToBuffer(publicKey.challenge),
      rp: publicKey.rp,
      user: {
        id: b64urlToBuffer(publicKey.user && publicKey.user.id),
        name: publicKey.user ? publicKey.user.name : '',
        displayName: publicKey.user ? publicKey.user.displayName : '',
      },
      pubKeyCredParams: publicKey.pubKeyCredParams || [],
      timeout: publicKey.timeout,
      attestation: publicKey.attestation || 'none',
      authenticatorSelection: publicKey.authenticatorSelection,
      excludeCredentials: (publicKey.excludeCredentials || []).map((entry) => ({
        type: entry.type,
        id: b64urlToBuffer(entry.id),
        transports: entry.transports,
      })),
    };
  }

  function requestOptionsFromJSON(publicKey) {
    if (
      window.PublicKeyCredential &&
      typeof PublicKeyCredential.parseRequestOptionsFromJSON === 'function'
    ) {
      try {
        return PublicKeyCredential.parseRequestOptionsFromJSON(publicKey);
      } catch (_err) {
        /* fall through to the manual conversion */
      }
    }
    return {
      challenge: b64urlToBuffer(publicKey.challenge),
      rpId: publicKey.rpId,
      timeout: publicKey.timeout,
      userVerification: publicKey.userVerification || 'required',
      allowCredentials: (publicKey.allowCredentials || []).map((entry) => ({
        type: entry.type,
        id: b64urlToBuffer(entry.id),
        transports: entry.transports,
      })),
    };
  }

  function credentialToJSON(credential) {
    if (credential && typeof credential.toJSON === 'function') {
      try {
        return credential.toJSON();
      } catch (_err) {
        /* fall through to the manual serialization */
      }
    }
    const response = credential.response || {};
    const out = {
      id: credential.id,
      rawId: bufferToB64url(credential.rawId),
      type: credential.type || 'public-key',
      response: {},
    };
    if (credential.authenticatorAttachment) {
      out.authenticatorAttachment = credential.authenticatorAttachment;
    }
    if (response.clientDataJSON) {
      out.response.clientDataJSON = bufferToB64url(response.clientDataJSON);
    }
    if (response.attestationObject) {
      out.response.attestationObject = bufferToB64url(response.attestationObject);
      if (typeof response.getTransports === 'function') {
        const transports = response.getTransports();
        if (Array.isArray(transports) && transports.length > 0) {
          out.response.transports = transports;
        }
      }
    }
    if (response.authenticatorData) {
      out.response.authenticatorData = bufferToB64url(response.authenticatorData);
    }
    if (response.signature) out.response.signature = bufferToB64url(response.signature);
    if (response.userHandle) out.response.userHandle = bufferToB64url(response.userHandle);
    return out;
  }

  function authHeaders(extra) {
    const headers = { ...(extra || {}) };
    if (state.sessionToken) headers.Authorization = 'Bearer ' + state.sessionToken;
    return headers;
  }

  async function platformAuthenticatorAvailable() {
    if (!window.PublicKeyCredential || !navigator.credentials) return false;
    if (!window.isSecureContext) return false;
    try {
      if (typeof PublicKeyCredential.isUserVerifyingPlatformAuthenticatorAvailable === 'function') {
        return await PublicKeyCredential.isUserVerifyingPlatformAuthenticatorAvailable();
      }
    } catch (_err) {
      return false;
    }
    return false;
  }

  async function refreshAuthStatus() {
    let data = null;
    try {
      const res = await fetch('/api/auth/status', { credentials: 'same-origin' });
      if (res.ok) data = await res.json();
    } catch (_err) {
      data = null;
    }
    const platform = await platformAuthenticatorAvailable();
    state.auth = {
      checked: true,
      authenticated: !!(data && data.authenticated),
      supported: !!(data && data.supported),
      passkeys: data ? Number(data.passkeys) || 0 : 0,
      platform,
    };
    updateLoginMode();
    renderSecurityPanel();
  }

  async function handlePasskeyLogin() {
    if (!window.PublicKeyCredential || !navigator.credentials) return;
    setLoginMessage('');
    setPasskeyBusy(true);
    try {
      const beginRes = await fetch('/api/webauthn/login/begin', {
        method: 'POST',
        credentials: 'same-origin',
        headers: { 'Content-Type': 'application/json' },
        body: '{}',
      });
      if (!beginRes.ok) {
        throw new Error(beginRes.status === 404 ? 'Nessuna biometria registrata' : 'Connection error');
      }
      const begin = await beginRes.json();
      const publicKey = requestOptionsFromJSON(begin.publicKey);
      const credential = await navigator.credentials.get({ publicKey });
      const res = await fetch(
        '/api/webauthn/login/finish?ceremony=' + encodeURIComponent(begin.ceremony || ''),
        {
          method: 'POST',
          credentials: 'same-origin',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify(credentialToJSON(credential)),
        },
      );
      if (!res.ok) {
        throw new Error(res.status === 401 ? 'Biometria non riconosciuta' : 'Connection error');
      }
      const data = await res.json();
      if (!data || typeof data.token !== 'string' || !data.token) {
        throw new Error('Connection error');
      }
      state.sessionToken = data.token;
      state.authenticated = true;
      state.error = '';
      showMain();
      refreshAuthStatus();
      await loadSnapshot();
    } catch (err) {
      if (err && err.name === 'NotAllowedError') {
        setLoginMessage('Operazione annullata');
      } else if (err && err.name === 'InvalidStateError') {
        setLoginMessage('Nessuna biometria registrata');
      } else {
        setLoginMessage((err && err.message) || state.labels.error || 'Connection error');
      }
    } finally {
      setPasskeyBusy(false);
    }
  }

  async function handlePasskeyRegister() {
    if (state.securityBusy) return;
    if (!window.PublicKeyCredential || !navigator.credentials) {
      state.securityMessage = 'Biometria non disponibile in questo browser';
      renderSecurityPanel();
      return;
    }
    state.securityBusy = true;
    state.securityMessage = '';
    renderSecurityPanel();
    try {
      const begin = await api('/api/webauthn/register/begin', { method: 'POST' });
      const publicKey = creationOptionsFromJSON(begin.publicKey);
      const credential = await navigator.credentials.create({ publicKey });
      const res = await fetch(
        '/api/webauthn/register/finish?ceremony=' + encodeURIComponent(begin.ceremony || ''),
        {
          method: 'POST',
          credentials: 'same-origin',
          headers: authHeaders({ 'Content-Type': 'application/json' }),
          body: JSON.stringify(credentialToJSON(credential)),
        },
      );
      if (res.status === 401) {
        showLogin();
        return;
      }
      if (!res.ok) {
        throw new Error(state.labels.error || 'Connection error');
      }
      const data = await res.json();
      state.auth.passkeys = Number(data.passkeys) || state.auth.passkeys + 1;
      state.auth.checked = true;
      state.securityMessage = 'Biometria attivata';
      updateLoginMode();
    } catch (err) {
      if (err instanceof AuthError) return;
      if (err && err.name === 'InvalidStateError') {
        state.securityMessage = 'Questo dispositivo è già registrato';
      } else if (err && err.name === 'NotAllowedError') {
        state.securityMessage = 'Operazione annullata';
      } else {
        state.securityMessage = (err && err.message) || state.labels.error || 'Connection error';
      }
    } finally {
      state.securityBusy = false;
      renderSecurityPanel();
    }
  }

  function renderSecurityPanel() {
    const panel = shell.securityPanel;
    const btn = shell.securityBtn;
    const auth = state.auth;
    const available = auth.checked && auth.supported && auth.platform;
    if (btn) {
      btn.hidden = !available;
      btn.classList.toggle('is-on', auth.passkeys > 0);
      btn.setAttribute('aria-expanded', state.securityOpen && available ? 'true' : 'false');
    }
    if (!panel) return;
    const visible = state.securityOpen && available;
    panel.hidden = !visible;
    if (!visible) return;

    const head = el('div', 'security-head');
    const heading = el('h2', 'security-title', 'Accesso biometrico');
    const close = el('button', 'link-button', 'Chiudi');
    close.type = 'button';
    close.addEventListener('click', () => {
      state.securityOpen = false;
      renderSecurityPanel();
    });
    head.append(heading, close);

    const status = el('p', 'security-status');
    if (auth.passkeys === 1) {
      status.textContent = 'Biometria attiva su 1 dispositivo.';
    } else if (auth.passkeys > 1) {
      status.textContent = `Biometria attiva su ${auth.passkeys} dispositivi.`;
    } else {
      status.textContent = 'Nessun dispositivo biometrico registrato.';
    }

    const hint = el(
      'p',
      'security-hint',
      "Face ID / Touch ID sblocca l'accesso senza digitare la chiave. La chiave resta valida come recupero.",
    );

    const action = el(
      'button',
      'btn-primary security-action',
      auth.passkeys > 0 ? 'Aggiungi questo dispositivo' : 'Attiva Face ID / Touch ID',
    );
    action.type = 'button';
    action.disabled = state.securityBusy;
    action.addEventListener('click', handlePasskeyRegister);

    const nodes = [head, status, hint, action];
    if (state.securityMessage) {
      nodes.push(el('p', 'security-message', state.securityMessage));
    }
    panel.replaceChildren(...nodes);
  }

  /* ------------------------------------------------------------ Networking */

  async function api(path, options = {}) {
    const init = { credentials: 'same-origin', ...options, headers: authHeaders(options.headers) };
    let res;
    try {
      res = await fetch(path, init);
    } catch (_err) {
      throw new Error(state.labels.error || 'Connection error');
    }
    if (res.status === 401) {
      showLogin();
      throw new AuthError();
    }
    if (!res.ok) {
      throw new Error(state.labels.error || 'Connection error');
    }
    try {
      return await res.json();
    } catch (_err) {
      throw new Error(state.labels.error || 'Connection error');
    }
  }

  async function loadSnapshot(opts = {}) {
    const silent = opts.silent === true;
    if (silent) {
      if (state.fetching || state.loading || !state.authenticated) return;
      state.fetching = true;
    } else if (!state.loading) {
      state.loading = true;
      render();
    }
    try {
      const data = await api('/api/snapshot');
      state.authenticated = true;
      state.loading = false;
      showMain();
      applySnapshot(data);
    } catch (err) {
      state.loading = false;
      if (err instanceof AuthError) return;
      const message = (err && err.message) || state.labels.error || 'Connection error';
      if (!state.authenticated) {
        showLogin(message);
        return;
      }
      state.error = message;
      render();
    } finally {
      state.fetching = false;
    }
  }

  async function refresh() {
    if (state.loading || !state.authenticated) return;
    state.loading = true;
    state.error = '';
    render();
    try {
      const data = await api('/api/refresh', { method: 'POST' });
      state.loading = false;
      applySnapshot(data);
    } catch (err) {
      state.loading = false;
      if (err instanceof AuthError) return;
      state.error = (err && err.message) || state.labels.error || 'Connection error';
      render();
    }
  }

  function applySnapshot(data) {
    const snap = data && typeof data === 'object' ? data : {};
    state.snapshot = snap;
    state.error = '';
    state.labels = {
      ...DEFAULT_LABELS,
      ...(snap.labels && typeof snap.labels === 'object' ? snap.labels : {}),
    };
    render();
  }

  /* --------------------------------------------------------------- Render */

  function render() {
    if (!shell.root) return;
    renderHeader();
    renderViewSwitch();
    renderBanner();
    renderFeed();
  }

  function renderViewSwitch() {
    if (shell.viewButtons) {
      for (const view of VIEWS) {
        const btn = shell.viewButtons[view];
        if (!btn) continue;
        const active = state.view === view;
        btn.classList.toggle('is-active', active);
        btn.setAttribute('aria-selected', active ? 'true' : 'false');
      }
    }
    if (shell.feed) shell.feed.className = 'feed view-' + state.view;
    if (shell.modeLabel) {
      const used = state.snapshot && state.snapshot.usageMode === 'used';
      shell.modeLabel.textContent = used ? state.labels.used || 'Used' : state.labels.remaining || 'Remaining';
    }
  }

  function renderHeader() {
    const labels = state.labels;
    const snap = state.snapshot;
    const time = snap ? formatTime(snap.generatedAt) : '';
    if (shell.updated) {
      const label = labels.updated || 'Updated';
      shell.updated.textContent = time ? `${label} ${time}` : label;
    }
    if (shell.refreshBtn) {
      shell.refreshBtn.setAttribute('aria-label', labels.refresh || 'Refresh');
      shell.refreshBtn.disabled = state.loading || !state.authenticated;
      shell.refreshBtn.classList.toggle('is-spinning', state.loading);
    }
  }

  function renderBanner() {
    const node = shell.banner;
    if (!node) return;
    if (state.error) {
      node.textContent = state.error;
      node.hidden = false;
    } else {
      node.textContent = '';
      node.hidden = true;
    }
  }

  function renderFeed() {
    const feed = shell.feed;
    if (!feed) return;
    const snap = state.snapshot;
    if (!snap) {
      if (state.loading) feed.replaceChildren(buildStateCard('Caricamento…', true));
      else feed.replaceChildren();
      return;
    }

    const providers = (Array.isArray(snap.providers) ? snap.providers : []).filter(
      (provider) => provider && typeof provider === 'object',
    );
    const wallet = snap.wallet;
    const hasWallet = wallet && Array.isArray(wallet.entries) && wallet.entries.length > 0;

    if (state.view === 'slider') {
      const nodes = providers.map(buildSliderProvider);
      if (hasWallet) nodes.push(buildSliderWallet(wallet));
      if (nodes.length === 0) nodes.push(buildStateCard('Nessun dato disponibile', false));
      feed.replaceChildren(...nodes);
      return;
    }

    if (state.view === 'grid') {
      if (providers.length === 0 && !hasWallet) {
        feed.replaceChildren(buildStateCard('Nessun dato disponibile', false));
        return;
      }
      const grid = el('div', 'tile-grid');
      for (const provider of providers) grid.append(buildGridTile(provider));
      if (hasWallet) grid.append(buildGridWallet(wallet));
      feed.replaceChildren(grid);
      return;
    }

    const nodes = providers.map(buildProviderCard);
    if (hasWallet) nodes.push(buildWalletCard(wallet));
    if (nodes.length === 0) nodes.push(buildStateCard('Nessun dato disponibile', false));
    feed.replaceChildren(...nodes);
  }

  function buildStateCard(text, busy) {
    const card = el('div', 'card state-card');
    if (busy) {
      const spinner = el('span', 'spinner');
      spinner.setAttribute('aria-hidden', 'true');
      card.append(spinner);
    }
    card.append(el('span', 'state-text', text));
    return card;
  }

  function providerColor(provider) {
    return typeof provider.color === 'string' && provider.color.trim()
      ? provider.color.trim()
      : FALLBACK_COLOR;
  }

  function providerWindows(provider) {
    return Array.isArray(provider.windows)
      ? provider.windows.filter((w) => w && typeof w === 'object')
      : [];
  }

  function windowPercent(win) {
    if (win.unknown === true || typeof win.percent !== 'number' || !Number.isFinite(win.percent)) {
      return null;
    }
    return clampPercent(win.percent);
  }

  function providerSeverity(windows) {
    let severity = 'normal';
    for (const w of windows) {
      if (w.severity === 'danger') return 'danger';
      if (w.severity === 'warning') severity = 'warning';
    }
    return severity;
  }

  /* Compact views drop the provider name that the backend puts in front of
     some window labels ("Gemini Session" under "AG Gemini" becomes "Session"). */
  function shortWindowLabel(provider, label) {
    const raw = String(label || '').trim();
    if (!raw) return '—';
    const words = String(provider.name || provider.id || '')
      .split(/\s+/)
      .filter((word) => word.length >= 3);
    for (const word of words) {
      if (raw.toLowerCase().startsWith(word.toLowerCase() + ' ')) {
        const rest = raw.slice(word.length + 1).trim();
        if (rest) return rest;
      }
    }
    return raw;
  }

  function buildProviderCard(provider) {
    const color = providerColor(provider);
    const windows = providerWindows(provider);
    const numeric = windows.map(windowPercent).filter((pct) => pct !== null);
    const primary = numeric.length > 0 ? Math.min(...numeric) : null;
    const severity = providerSeverity(windows);

    const card = el('section', 'card provider');
    card.style.setProperty('--pc', color);
    if (severity === 'warning' || severity === 'danger') {
      card.classList.add(`is-${severity}`);
    }

    const head = el('div', 'provider-head');
    const dot = el('span', 'provider-dot');
    dot.setAttribute('aria-hidden', 'true');
    head.append(dot, el('h2', 'provider-name', provider.name || provider.id || 'Provider'));
    if (provider.plan) {
      head.append(el('span', 'plan-pill', provider.plan));
    }
    card.append(head);

    const body = el('div', 'provider-body');
    const ringCol = el('div', 'ring-col');
    ringCol.append(buildRing(primary));
    body.append(ringCol, buildWindows(windows));
    card.append(body);
    return card;
  }

  function buildRing(percent) {
    const wrap = el('div', 'ring');
    if (percent === null) wrap.classList.add('is-neutral');

    const svg = svgEl('svg', {
      class: 'ring-svg',
      viewBox: '0 0 64 64',
      width: '64',
      height: '64',
      'aria-hidden': 'true',
      focusable: 'false',
    });
    svg.append(
      svgEl('circle', {
        class: 'ring-track',
        cx: RING_CENTER,
        cy: RING_CENTER,
        r: RING_RADIUS,
        fill: 'none',
      }),
    );
    if (percent !== null && percent > 0) {
      const fraction = clampPercent(percent) / 100;
      svg.append(
        svgEl('circle', {
          class: 'ring-arc',
          cx: RING_CENTER,
          cy: RING_CENTER,
          r: RING_RADIUS,
          fill: 'none',
          'stroke-dasharray': RING_CIRCUMFERENCE.toFixed(2),
          'stroke-dashoffset': (RING_CIRCUMFERENCE * (1 - fraction)).toFixed(2),
        }),
      );
    }

    const value = el('span', 'ring-value', percent === null ? '—' : `${Math.round(percent)}%`);
    wrap.append(svg, value);
    return wrap;
  }

  function buildWindows(windows) {
    const wrap = el('div', 'windows');
    if (windows.length === 0) {
      wrap.append(el('span', 'windows-empty', '—'));
      return wrap;
    }
    for (const w of windows) {
      const numeric = w.unknown !== true && typeof w.percent === 'number' && Number.isFinite(w.percent);
      const pill = el('div', 'pill');
      if (w.severity === 'warning') pill.classList.add('is-warning');
      if (w.severity === 'danger') pill.classList.add('is-danger');

      const mainRow = el('div', 'pill-main');
      mainRow.append(el('span', 'pill-label', w.label || '—'));
      mainRow.append(
        el('span', 'pill-pct', numeric ? `${Math.round(clampPercent(w.percent))}%` : '—'),
      );
      pill.append(mainRow);
      if (w.countdown) {
        pill.append(el('span', 'pill-countdown', w.countdown));
      }
      wrap.append(pill);
    }
    return wrap;
  }

  function buildWalletCard(wallet) {
    const card = el('section', 'card wallet');
    card.append(el('span', 'wallet-title', state.labels.wallet || 'Wallet'));
    card.append(el('div', 'wallet-total', formatAmount(wallet.total)));

    const list = el('div', 'wallet-rows');
    for (const entry of wallet.entries) {
      if (!entry || typeof entry !== 'object') continue;
      const row = el('div', 'wallet-row');
      if (entry.muted === true) row.classList.add('is-muted');
      row.append(el('span', 'wallet-label', entry.label || '—'));
      row.append(el('span', 'wallet-balance', formatAmount(entry.balance)));
      list.append(row);
    }
    card.append(list);
    return card;
  }

  /* ---------------------------------------------------------- Slider view */

  function buildSliderProvider(provider) {
    const item = el('section', 's-item');
    item.style.setProperty('--pc', providerColor(provider));

    const ident = el('div', 's-id');
    const dot = el('span', 's-dot');
    dot.setAttribute('aria-hidden', 'true');
    ident.append(dot, el('span', 's-name', provider.name || provider.id || 'Provider'));

    const list = el('div', 's-windows');
    const windows = providerWindows(provider);
    if (windows.length === 0) {
      const row = el('div', 's-row is-empty');
      row.append(el('span', 's-label', '—'));
      list.append(row);
    }
    for (const w of windows) {
      const percent = windowPercent(w);
      const row = el('div', 's-row');
      if (w.severity === 'warning') row.classList.add('is-warning');
      if (w.severity === 'danger') row.classList.add('is-danger');
      row.append(el('span', 's-label', shortWindowLabel(provider, w.label)));

      const slider = el('div', 's-slider');
      const track = el('div', 's-track');
      const fill = el('div', 's-fill');
      const knob = el('span', 's-knob');
      if (percent === null) {
        track.classList.add('is-neutral');
        fill.hidden = true;
        knob.hidden = true;
      } else {
        fill.style.width = percent + '%';
        knob.style.left = `clamp(6px, ${percent}%, calc(100% - 6px))`;
      }
      track.append(fill, knob);
      slider.append(track);
      row.append(slider, el('span', 's-pct', percent === null ? '—' : `${Math.round(percent)}%`));
      list.append(row);
    }
    item.append(ident, list);
    return item;
  }

  function buildSliderWallet(wallet) {
    const card = el('section', 's-wallet');
    const head = el('div', 's-wallet-head');
    head.append(el('span', 's-wallet-title', state.labels.wallet || 'Wallet'));
    head.append(el('span', 's-wallet-total', formatAmount(wallet.total)));
    card.append(head);
    for (const entry of wallet.entries) {
      if (!entry || typeof entry !== 'object') continue;
      const row = el('div', 's-wallet-row');
      if (entry.muted === true) row.classList.add('is-muted');
      row.append(el('span', 's-wallet-label', entry.label || '—'));
      row.append(el('span', 's-wallet-balance', formatAmount(entry.balance)));
      card.append(row);
    }
    return card;
  }

  /* ------------------------------------------------------------ Grid view */

  function buildGridTile(provider) {
    const windows = providerWindows(provider);
    const numericWindows = windows.filter((w) => windowPercent(w) !== null);
    const percents = numericWindows.map(windowPercent);
    const primary = percents.length > 0 ? Math.min(...percents) : null;
    const severity = providerSeverity(windows);

    const tile = el('section', 'tile');
    tile.style.setProperty('--pc', providerColor(provider));
    if (severity === 'warning' || severity === 'danger') {
      tile.classList.add(`is-${severity}`);
    }
    const summary = el('div', 'tile-summary');
    summary.append(buildTileGauge(numericWindows));

    const text = el('div', 'tile-text');
    text.append(el('div', 'tile-name', provider.name || provider.id || 'Provider'));
    const value = el('span', 'tile-value');
    if (primary === null) {
      const isFree = windows.some((w) => /free/i.test(String(w.label || '')));
      value.textContent = isFree ? 'FREE' : '—';
      value.classList.add('is-neutral');
    } else {
      value.textContent = `${Math.round(primary)}%`;
    }
    text.append(value);
    summary.append(text);
    tile.append(summary);

    const caps = el('div', 'tile-windows');
    if (windows.length === 0) {
      caps.append(el('span', 'tile-window', '—'));
    } else {
      for (const w of windows) {
        const percent = windowPercent(w);
        const chip = el('span', 'tile-window');
        const label = shortWindowLabel(provider, w.label);
        if (label && label !== '—') {
          chip.append(el('span', 'tile-window-label', label));
        }
        chip.append(
          el('span', 'tile-window-value', percent === null ? '—' : `${Math.round(percent)}%`),
        );
        if (percent === null) chip.classList.add('is-unknown');
        if (w.severity === 'warning') chip.classList.add('is-warning');
        if (w.severity === 'danger') chip.classList.add('is-danger');
        caps.append(chip);
      }
    }
    tile.append(caps);
    return tile;
  }

  function buildTileGauge(numericWindows) {
    const wrap = el('div', 'tile-gauge');
    const svg = svgEl('svg', {
      class: 'tile-svg',
      viewBox: '0 0 64 64',
      width: '44',
      height: '44',
      'aria-hidden': 'true',
      focusable: 'false',
    });
    const maxRadius = 26;
    const step = 8;
    if (numericWindows.length === 0) {
      svg.append(
        svgEl('circle', { class: 'tile-track', cx: RING_CENTER, cy: RING_CENTER, r: maxRadius, fill: 'none' }),
      );
    } else {
      const rings = Math.min(3, numericWindows.length);
      for (let i = 0; i < rings; i += 1) {
        const win = numericWindows[i];
        const radius = maxRadius - i * step;
        const percent = windowPercent(win);
        const circumference = 2 * Math.PI * radius;
        svg.append(
          svgEl('circle', { class: 'tile-track', cx: RING_CENTER, cy: RING_CENTER, r: radius, fill: 'none' }),
        );
        if (percent !== null && percent > 0) {
          const arc = svgEl('circle', {
            class: 'tile-arc',
            cx: RING_CENTER,
            cy: RING_CENTER,
            r: radius,
            fill: 'none',
            'stroke-dasharray': circumference.toFixed(2),
            'stroke-dashoffset': (circumference * (1 - percent / 100)).toFixed(2),
          });
          if (win.severity === 'warning') arc.classList.add('is-warning');
          if (win.severity === 'danger') arc.classList.add('is-danger');
          svg.append(arc);
        }
      }
    }
    wrap.append(svg);
    return wrap;
  }

  function buildGridWallet(wallet) {
    const tile = el('section', 'tile tile-wallet');
    const head = el('div', 'tile-wallet-head');
    head.append(el('span', 'tile-wallet-title', state.labels.wallet || 'Wallet'));
    head.append(el('span', 'tile-wallet-total', formatAmount(wallet.total)));
    tile.append(head);
    const entries = el('div', 'tile-wallet-entries');
    for (const entry of wallet.entries) {
      if (!entry || typeof entry !== 'object') continue;
      const chip = el('span', 'tile-wallet-entry');
      if (entry.muted === true) chip.classList.add('is-muted');
      chip.append(el('span', 'tile-wallet-label', entry.label || '—'));
      chip.append(el('span', 'tile-wallet-balance', formatAmount(entry.balance)));
      entries.append(chip);
    }
    tile.append(entries);
    return tile;
  }

  /* ------------------------------------------------------------ Auto refresh */

  function startAutoRefresh() {
    window.setInterval(() => {
      if (!state.authenticated || state.loading || state.fetching) return;
      if (document.visibilityState !== 'visible') return;
      loadSnapshot({ silent: true });
    }, REFRESH_INTERVAL_MS);

    document.addEventListener('visibilitychange', () => {
      if (document.visibilityState !== 'visible') return;
      if (!state.authenticated || state.loading || state.fetching) return;
      loadSnapshot({ silent: true });
    });
  }

  /* Native-app feel: a quick second tap is swallowed instead of being taken
     as a double tap (and zooming on browsers that ignore touch-action).
     Single taps, long-press selection and pinch zoom keep working. */
  function blockDoubleTapZoom() {
    let lastTouchEnd = 0;
    document.addEventListener('touchend', (event) => {
      const now = Date.now();
      if (now - lastTouchEnd <= 350) event.preventDefault();
      lastTouchEnd = now;
    }, { passive: false, capture: true });
    document.addEventListener('dblclick', (event) => event.preventDefault(), { capture: true });
  }

  /* Horizontal swipe on the content switches views (left: next, right:
     previous, clamped at both ends). Listeners stay passive and never call
     preventDefault, so vertical scrolling and pinch zoom keep working. */
  function attachViewSwipe() {
    const target = shell.content;
    if (!target) return;
    let startX = 0;
    let startY = 0;
    let tracking = false;

    target.addEventListener('touchstart', (event) => {
      if (event.touches.length !== 1) {
        tracking = false;
        return;
      }
      const touch = event.touches[0];
      startX = touch.clientX;
      startY = touch.clientY;
      tracking = true;
    }, { passive: true });

    target.addEventListener('touchmove', (event) => {
      // A second finger means pinch zoom: abandon the current gesture.
      if (event.touches.length !== 1) tracking = false;
    }, { passive: true });

    target.addEventListener('touchend', (event) => {
      if (!tracking) return;
      tracking = false;
      const touch = event.changedTouches && event.changedTouches[0];
      if (!touch) return;
      const dx = touch.clientX - startX;
      const dy = touch.clientY - startY;
      if (Math.abs(dx) < SWIPE_MIN_DISTANCE) return;
      if (Math.abs(dx) <= Math.abs(dy) * SWIPE_DIRECTION_RATIO) return;
      const index = VIEWS.indexOf(state.view);
      if (index === -1) return;
      if (dx < 0) {
        const next = VIEWS[index + 1];
        if (next) setView(next, 'left');
      } else {
        const prev = VIEWS[index - 1];
        if (prev) setView(prev, 'right');
      }
    }, { passive: true });

    target.addEventListener('touchcancel', () => {
      tracking = false;
    }, { passive: true });
  }

  function boot() {
    blockDoubleTapZoom();
    buildShell();
    if (!shell.root) return;
    attachViewSwipe();
    startAutoRefresh();
    refreshAuthStatus();
    loadSnapshot();
  }

  if (document.readyState === 'loading') {
    document.addEventListener('DOMContentLoaded', boot);
  } else {
    boot();
  }
})();
