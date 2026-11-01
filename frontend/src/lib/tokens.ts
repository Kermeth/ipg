/**
 * Token estimate, matching llm.Estimate in Go: 3.5 characters a token, rounded up. It
 * over-counts real prose a little, which is the safe direction for a budget.
 */
export function estimateTokens(text: string): number {
  const n = [...text].length;
  return Math.floor((n * 2 + 6) / 7);
}
