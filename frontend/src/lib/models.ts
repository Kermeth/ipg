// The models the "Connect a model" card suggests, smallest first. One family in three sizes, so
// the choice is only about the player's hardware. Each link downloads the file itself, with no
// account; `gb` is the download's size, and `needs` the i18n key of what it runs on.
export interface SuggestedModel {
  name: string;
  gb: number;
  needs: 'connect.model.small' | 'connect.model.medium' | 'connect.model.large';
  url: string;
}

export const SUGGESTED_MODELS: SuggestedModel[] = [
  {
    name: 'Gemma 4 E4B',
    gb: 5,
    needs: 'connect.model.small',
    url: 'https://huggingface.co/unsloth/gemma-4-E4B-it-GGUF/resolve/main/gemma-4-E4B-it-Q4_K_M.gguf',
  },
  {
    name: 'Gemma 4 12B',
    gb: 7,
    needs: 'connect.model.medium',
    url: 'https://huggingface.co/unsloth/gemma-4-12b-it-GGUF/resolve/main/gemma-4-12b-it-Q4_K_M.gguf',
  },
  {
    name: 'Gemma 4 26B',
    gb: 17,
    needs: 'connect.model.large',
    url: 'https://huggingface.co/unsloth/gemma-4-26B-A4B-it-GGUF/resolve/main/gemma-4-26B-A4B-it-UD-Q4_K_M.gguf',
  },
];

// The OpenRouter models the app suggests, cheapest first; each was played before it was listed
// (docs/design/llm.md). `usd` is roughly what 100 turns cost, trackers and memory included.
export interface OnlineModel {
  id: string;
  name: string;
  about: 'online.model.value' | 'online.model.better';
  usd: string;
}

export const ONLINE_MODELS: OnlineModel[] = [
  { id: 'deepseek/deepseek-v4.1-flash-1214', name: 'DeepSeek V4.1 Flash', about: 'online.model.value', usd: '0.15' },
  { id: 'z-ai/glm-5.3', name: 'GLM 5.3', about: 'online.model.better', usd: '1' },
];

/** The suggestions the server really serves; all of them while its list is not known. */
export function offered(listed: string[]): OnlineModel[] {
  return listed.length ? ONLINE_MODELS.filter((m) => listed.includes(m.id)) : ONLINE_MODELS;
}
