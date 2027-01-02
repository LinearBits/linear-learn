import { afterRoutePaint } from './afterRoutePaint';

export function cacheFirstVisit(): void {
  const workers = navigator.serviceWorker;
  if (!workers || workers.controller || !performance.getEntriesByType) return;

  // The first page starts loading chunks before Workbox controls it. Only copy
  // HTTP cache hits, so installing the worker never downloads a second copy.
  performance.setResourceTimingBufferSize?.(600);
  workers.addEventListener(
    'controllerchange',
    () => {
      afterRoutePaint(() => {
        const base = new URL(import.meta.env.BASE_URL, location.origin).href;
        const isStatic = /^(?:assets\/[^/?#]+-[\w-]{8}\.(?:js|css)|fonts\/[\w-]+\.css)$/;
        const urls = new Set<string>();
        const resources = performance.getEntriesByType('resource') as PerformanceResourceTiming[];
        for (const entry of resources) {
          if (entry.workerStart || !entry.name.startsWith(base)) continue;
          if (!isStatic.test(entry.name.slice(base.length))) continue;
          urls.add(entry.name);
          if (urls.size === 400) break;
        }
        if (!urls.size) return;
        const urlsToCache = Array.from(urls, (url) => [
          url,
          { mode: 'same-origin', cache: 'only-if-cached' },
        ]);
        workers.controller?.postMessage({ type: 'CACHE_URLS', payload: { urlsToCache } });
      });
    },
    { once: true },
  );
}
