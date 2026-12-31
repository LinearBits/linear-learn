/**
 * @vitest-environment happy-dom
 */
import { cleanup, render, screen, waitFor } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { StandaloneRoot } from './StandaloneRoot';

describe('StandaloneRoot (Linear Learn)', () => {
  afterEach(() => {
    cleanup();
    vi.restoreAllMocks();
  });

  it('mounts the /learn shell standalone with Core app config fetch and zero host imports', async () => {
    window.history.replaceState(null, '', '/learn');
    const fetchSpy = vi.spyOn(globalThis, 'fetch').mockImplementation(async (input) => {
      const url = typeof input === 'string' ? input : input instanceof URL ? input.toString() : input.url;
      if (url.includes('/api/config/apps')) {
        return new Response(
          JSON.stringify({
            apps: [
              { id: 'learn', label: 'Learn', href: '/learn', enabled: true },
              { id: 'jobs', label: 'Jobs', href: '/jobs', enabled: true },
            ],
          }),
          { status: 200, headers: { 'Content-Type': 'application/json' } },
        );
      }
      if (url.includes('/api/config')) {
        return new Response(
          JSON.stringify({
            featureFlags: { learn: true, games: true, plans: true },
          }),
          { status: 200, headers: { 'Content-Type': 'application/json' } },
        );
      }
      if (url.includes('/api/auth/me')) {
        return new Response(JSON.stringify({ user: null }), {
          status: 401,
          headers: { 'Content-Type': 'application/json' },
        });
      }
      return new Response(JSON.stringify({ error: 'not found' }), {
        status: 404,
        headers: { 'Content-Type': 'application/json' },
      });
    });

    render(<StandaloneRoot routerBase="/learn" />);

    const shell = document.querySelector('[data-learn-standalone="true"]');
    expect(shell).toBeTruthy();
    expect(shell?.getAttribute('data-router-base')).toBe('/learn');
    await waitFor(() => {
      expect(fetchSpy).toHaveBeenCalled();
    });
    expect(
      fetchSpy.mock.calls.some(([req]) => String(req).includes('/api/config/apps')),
    ).toBe(true);
    expect(await screen.findByRole('banner', undefined, { timeout: 15_000 })).toBeTruthy();
  }, 20_000);
});
