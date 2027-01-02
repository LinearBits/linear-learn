// @vitest-environment happy-dom
import { afterEach, expect, it, vi } from 'vitest';
import { cacheFirstVisit } from './cacheFirstVisit';

vi.mock('./afterRoutePaint', () => ({ afterRoutePaint: (task: () => void) => task() }));

afterEach(() => {
  vi.unstubAllGlobals();
  vi.unstubAllEnvs();
});

it.each(['/', '/learn/'])('copies only previously loaded public assets under %s', (base) => {
  vi.stubEnv('BASE_URL', base);
  const postMessage = vi.fn();
  const workers = Object.assign(new EventTarget(), {
    controller: null as { postMessage: typeof postMessage } | null,
  });
  vi.stubGlobal('navigator', { serviceWorker: workers });
  const root = location.origin + base;
  const script = root + 'assets/start-B56i7z89.js';
  const font = root + 'fonts/inter.css';
  const names = [
    script,
    script,
    font,
    root + 'api/secret-B56i7z89.js',
    root + 'assets/report.js',
    script + '?token=secret',
    'https://example.org/assets/other-B56i7z89.js',
  ];
  vi.stubGlobal('performance', {
    now: () => 0,
    getEntriesByType: () => [
      ...names.map((name) => ({ name, workerStart: 0 })),
      { name: root + 'assets/controlled-A1234567.css', workerStart: 25 },
    ],
  });
  cacheFirstVisit();
  workers.controller = { postMessage };
  workers.dispatchEvent(new Event('controllerchange'));
  cacheFirstVisit();
  workers.dispatchEvent(new Event('controllerchange'));
  expect(postMessage).toHaveBeenCalledTimes(1);
  expect(postMessage).toHaveBeenCalledWith({
    type: 'CACHE_URLS',
    payload: {
      urlsToCache: [script, font].map((url) => [
        url,
        { mode: 'same-origin', cache: 'only-if-cached' },
      ]),
    },
  });
});
