import { mount } from 'svelte'
import App from './App.svelte'
import { SettingsService } from '../bindings/ipg/internal/app'
import { codeOf } from './lib/errors'
import { setLocale } from './lib/i18n/index.svelte'

// Errors no handler caught go to the trace log: where, and the app's code if they carried one.
// Never the message or the stack, which can quote the page (the story).
function traceClientError(where: 'window' | 'promise', e: unknown) {
  const message = e instanceof Error ? e.message : String(e)
  const code = /ERR_[A-Z_]+/.test(message) ? codeOf(e) : ''
  void SettingsService.TraceClientError(where, code).catch(() => {})
}
window.addEventListener('error', (ev) => traceClientError('window', ev.error))
window.addEventListener('unhandledrejection', (ev) => traceClientError('promise', ev.reason))

// The saved language is read before anything is drawn, so the first screen is already in it. A
// failed read still opens the app, in English.
try {
  setLocale((await SettingsService.GetSettings()).uiLang)
} catch (e) {
  traceClientError('window', e)
}

mount(App, { target: document.getElementById('app')! })
