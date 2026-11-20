import { noteModelError } from './lasterror.svelte';

/**
 * Go services return stable codes from internal/apperr, never prose. Wails surfaces a
 * returned error as an exception whose message carries the code plus developer detail,
 * so this pulls the code back out for translation.
 *
 * Results that model an expected failure (an unreachable KoboldCpp, say) carry an
 * `errorCode` field instead and never come through here.
 *
 * A model server's failure (any ERR_LLM_ code) is also kept as the last model error, with
 * its detail, so the screen can show what the server said whichever call it was.
 */
export function codeOf(e: unknown): string {
  const message = e instanceof Error ? e.message : String(e);
  const match = message.match(/ERR_[A-Z_]+/);
  const code = match ? match[0] : 'ERR_INTERNAL';
  if (code.startsWith('ERR_LLM_') && code !== 'ERR_LLM_ABORTED') noteModelError(code, detailOf(e));
  return code;
}

/**
 * The developer detail of an error: the apperr detail Wails passes as the cause, else the
 * message after its code. Untranslated, so it is shown only on request.
 */
export function detailOf(e: unknown): string {
  const cause = (e as { cause?: unknown } | null)?.cause;
  if (cause && typeof cause === 'object' && typeof (cause as { detail?: unknown }).detail === 'string') {
    return (cause as { detail: string }).detail;
  }
  const message = e instanceof Error ? e.message : String(e ?? '');
  return message.replace(/^.*?ERR_[A-Z_]+:?\s*/s, '').trim();
}
