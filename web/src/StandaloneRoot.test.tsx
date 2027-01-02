/**
 * @vitest-environment happy-dom
 */
import { act, cleanup, render, screen, waitFor } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import {
  publishAccountSession,
  refreshAccountSession,
  resetAccountSessionForTests,
} from '@/lib/session/accountSession';
import { createTestRuntime } from '@/lib/runtime/createAppRuntime';
import { StandaloneRoot } from './StandaloneRoot';

describe('StandaloneRoot (Linear Learn)', () => {
  afterEach(() => {
    cleanup();
    resetAccountSessionForTests();
    vi.restoreAllMocks();
  });

  it('offers a retry for an uncached page while offline', () => {
    vi.spyOn(navigator, 'onLine', 'get').mockReturnValue(false);
    vi.spyOn(globalThis, 'fetch').mockRejectedValue(new TypeError('Offline'));
    vi.spyOn(console, 'error').mockImplementation(() => {});
    function MissingPage(): never {
      throw new TypeError('Failed to fetch dynamically imported module');
    }
    render(
      <StandaloneRoot runtime={createTestRuntime()}>
        <MissingPage />
      </StandaloneRoot>,
    );
    expect(screen.getByRole('heading', { name: /offline/ })).toBeTruthy();
    expect(screen.getByRole('button', { name: 'Try again' })).toBeTruthy();
    expect(screen.queryByText('Technical details')).toBeNull();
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

  it('registers account-session reset/refresh on runtime and unsubscribes on unmount', () => {
    vi.spyOn(globalThis, 'fetch').mockResolvedValue(
      new Response(JSON.stringify({ apps: [] }), {
        status: 200,
        headers: { 'Content-Type': 'application/json' },
      }),
    );
    const runtime = createTestRuntime();
    const resetSpy = vi.spyOn(runtime, 'resetAccountState');
    const refreshSpy = vi.spyOn(runtime, 'refreshAccountState');

    const { unmount } = render(
      <StandaloneRoot runtime={runtime}>
        <div>child</div>
      </StandaloneRoot>,
    );

    act(() => publishAccountSession({ id: 'u1', anonymous: false }));
    expect(resetSpy).toHaveBeenCalledTimes(1);

    act(() => refreshAccountSession());
    expect(refreshSpy).toHaveBeenCalledTimes(1);

    unmount();
    resetSpy.mockClear();
    refreshSpy.mockClear();

    act(() => publishAccountSession({ id: 'u2', anonymous: false }));
    act(() => refreshAccountSession());
    expect(resetSpy).not.toHaveBeenCalled();
    expect(refreshSpy).not.toHaveBeenCalled();
  });
});
