import { afterEach, describe, expect, it, vi } from 'vitest';
import { isCoreApiPath } from './apiServer';

function stubLocation(hostname: string, protocol = 'https:'): void {
  vi.stubGlobal('location', { hostname, protocol, origin: `${protocol}//${hostname}` });
}

describe('apiServerHttpBase', () => {
  afterEach(() => {
    vi.unstubAllEnvs();
    vi.unstubAllGlobals();
    vi.resetModules();
  });

  it('trims an absolute API URL', async () => {
    vi.stubEnv('VITE_API_SERVER_URL', 'https://api.example.test/');
    const { apiServerHttpBase } = await import('./apiServer');
    expect(apiServerHttpBase()).toBe('https://api.example.test');
  });

  // A build that forgets the env var must still hit pad through Learn, not the
  // dead api.linearbits.com hostname.
  it('falls back to Learn apex on sibling linearbits hosts', async () => {
    vi.stubEnv('VITE_API_SERVER_URL', '');
    stubLocation('linearpad.linearbits.com');

    const { apiServerHttpBase } = await import('./apiServer');
    expect(apiServerHttpBase()).toBe('https://linearbits.com');
  });

  it('keeps the :8070 default in local dev', async () => {
    vi.stubEnv('VITE_API_SERVER_URL', '');
    stubLocation('localhost', 'http:');

    const { apiServerHttpBase } = await import('./apiServer');
    expect(apiServerHttpBase()).toBe('http://localhost:8070');
  });
});

describe('isCoreApiPath', () => {
  it('routes Core-owned API prefixes and /new to Core', () => {
    for (const path of [
      '/api/auth/me',
      '/api/billing/catalog',
      '/api/config/site',
      '/api/config/apps',
      '/api/profiles/me/integrations',
      '/api/integrations/catalog',
      '/api/engagement/events',
      '/api/analytics/config',
      '/api/notifications?limit=25',
      '/api/search?q=bfs',
      '/api/referrals/me',
      '/api/calendly/event-types',
      '/api/interviews',
      '/api/interviews/session-1/participants',
      '/api/interviews/token/tok-1',
      '/api/people/me',
      '/api/erp/status',
      '/api/extension-storage/ext-1/key-1',
      '/new',
    ]) {
      expect(isCoreApiPath(path), path).toBe(true);
    }
  });

  it('keeps Learn-owned routes including interview attest and AI Coach on Learn', () => {
    for (const path of [
      '/api/interviews/sess-1/attest',
      '/api/interviews/sess-1/attest?v=2',
      '/api/ai-coach/status',
      '/api/ai-coach/messages',
      '/api/learning/progress',
      '/api/credentials',
      '/api/prep-plans',
      '/api/health',
    ]) {
      expect(isCoreApiPath(path), path).toBe(false);
    }
  });
});
