export const DEFAULT_CHROME_EXTENSION_STORE_URL =
  'https://chromewebstore.google.com/detail/linearbits';

export const EXTENSION_MARKETPLACE_HOSTS = [
  'chromewebstore.google.com',
  'chrome.google.com',
  'microsoftedge.microsoft.com',
  'addons.mozilla.org',
] as const;

export const EXTENSION_STORE_KEYS = ['chrome', 'edge', 'firefox'] as const;
export type ExtensionStoreKey = (typeof EXTENSION_STORE_KEYS)[number];

export const EXTENSION_STORE_LABELS = {
  chrome: 'Chrome Web Store',
  edge: 'Microsoft Edge Add-ons',
  firefox: 'Firefox Add-ons',
} as const;
export type ExtensionStoreLabel =
  (typeof EXTENSION_STORE_LABELS)[ExtensionStoreKey];

export function trustedStoreHref(raw: string | null | undefined, fallback = DEFAULT_CHROME_EXTENSION_STORE_URL): string {
  const value = (raw ?? '').trim();
  if (!value) return fallback;
  try {
    const url = new URL(value);
    if (url.protocol === 'https:' && EXTENSION_MARKETPLACE_HOSTS.includes(url.hostname as (typeof EXTENSION_MARKETPLACE_HOSTS)[number])) {
      return url.toString();
    }
  } catch {
    // fall through
  }
  return fallback;
}
