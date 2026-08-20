/**
 * Go services return stable codes from internal/apperr, never prose. Wails surfaces a
 * returned error as an exception whose message carries the code plus developer detail,
 * so this pulls the code back out for translation.
 *
 * Results that model an expected failure (an unreachable KoboldCpp, say) carry an
 * `errorCode` field instead and never come through here.
 */
export function codeOf(e: unknown): string {
  const message = e instanceof Error ? e.message : String(e);
  const match = message.match(/ERR_[A-Z_]+/);
  return match ? match[0] : 'ERR_INTERNAL';
}
