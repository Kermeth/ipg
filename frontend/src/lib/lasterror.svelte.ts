// The last error a model server gave, from any screen, with what it said. In memory only:
// the detail can quote the server's answer.

export type ModelError = { code: string; detail: string; at: number };

let last = $state<ModelError | null>(null);

export function noteModelError(code: string, detail: string): void {
  last = { code, detail, at: Date.now() };
}

export function lastModelError(): ModelError | null {
  return last;
}
