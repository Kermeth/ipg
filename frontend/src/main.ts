import { mount } from 'svelte'
import App from './App.svelte'
import Recovery from './lib/Recovery.svelte'
import { SettingsService } from '../bindings/ipg/internal/app'
import { codeOf } from './lib/errors'
import { LOCALES, setLocale } from './lib/i18n/index.svelte'
import { systemLocale } from './lib/i18n/system'

// Errors no handler caught go to the trace log: where, and the app's code if they carried one.
// Never the message or the stack, which can quote the page (the story).
function traceClientError(where: 'window' | 'promise', e: unknown) {
  const message = e instanceof Error ? e.message : String(e)
  const code = /ERR_[A-Z_]+/.test(message) ? codeOf(e) : ''
  void SettingsService.TraceClientError(where, code).catch(() => {})
}
window.addEventListener('error', (ev) => traceClientError('window', ev.error))
window.addEventListener('unhandledrejection', (ev) => traceClientError('promise', ev.reason))

// The database did not open: main.go shows this instead, with nothing but BackupService behind it.
const recovering = new URLSearchParams(location.search).has('recovery')

// The saved language is read before anything is drawn, so the first screen is already in it. A
// failed read still opens the app, in English. A first launch has none saved: it takes the
// system's and saves it, so it holds once there are worlds.
if (recovering) setLocale(systemLocale(navigator.languages, Object.keys(LOCALES), 'en'))
else try {
  const saved = (await SettingsService.GetSettings()).uiLang
  const lang = saved || systemLocale(navigator.languages, Object.keys(LOCALES), 'en')
  setLocale(lang)
  if (!saved) await SettingsService.SetUILanguage(lang)
} catch (e) {
  traceClientError('window', e)
}

mount(recovering ? Recovery : App, { target: document.getElementById('app')! })
