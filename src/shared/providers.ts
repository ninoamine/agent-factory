/** The two protocols the app speaks. Most providers and all local servers use the first. */
export type Api = "openai" | "anthropic";

export interface Provider {
  name: string;
  baseUrl: string;
  api: Api;
  /** Where to create an API key. */
  keyUrl: string;
}

/** Hosted providers offered by name. Any other one can be typed as an address. */
export const PROVIDERS: Provider[] = [
  { name: "Anthropic", baseUrl: "https://api.anthropic.com", api: "anthropic", keyUrl: "https://platform.claude.com/settings/keys" },
  { name: "DeepSeek", baseUrl: "https://api.deepseek.com", api: "openai", keyUrl: "https://platform.deepseek.com/api_keys" },
  { name: "Google Gemini", baseUrl: "https://generativelanguage.googleapis.com/v1beta/openai", api: "openai", keyUrl: "https://aistudio.google.com/apikey" },
  { name: "Groq", baseUrl: "https://api.groq.com/openai/v1", api: "openai", keyUrl: "https://console.groq.com/keys" },
  { name: "Mistral", baseUrl: "https://api.mistral.ai/v1", api: "openai", keyUrl: "https://console.mistral.ai/api-keys" },
  { name: "OpenAI", baseUrl: "https://api.openai.com/v1", api: "openai", keyUrl: "https://platform.openai.com/api-keys" },
  { name: "OpenRouter", baseUrl: "https://openrouter.ai/api/v1", api: "openai", keyUrl: "https://openrouter.ai/keys" },
];

export const providerAt = (baseUrl: string | undefined): Provider | undefined => PROVIDERS.find((p) => p.baseUrl === baseUrl);
