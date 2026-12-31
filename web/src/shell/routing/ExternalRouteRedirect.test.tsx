/**
 * @vitest-environment happy-dom
 */
import { cleanup, render, screen, waitFor } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';

vi.mock('@/shell/NotFoundPanel', () => ({
  NotFoundPanel: () => <div data-testid="not-found-panel">Not found</div>,
}));

import { ExternalOriginRouteFallback } from './ExternalRouteRedirect';

describe('ExternalOriginRouteFallback', () => {
  afterEach(() => {
    cleanup();
    vi.unstubAllEnvs();
    vi.restoreAllMocks();
  });

  it('redirects in useEffect even when pathname equals targetPath, preserving search and hash', async () => {
    const assign = vi.fn();
    vi.stubEnv('VITE_CORE_APP_URL', 'https://core.linearbits.test');
    vi.stubGlobal('location', {
      ...window.location,
      pathname: '/book',
      search: '?ref=abc',
      hash: '#slot-1',
      assign,
    });

    const { container } = render(<ExternalOriginRouteFallback targetPath="/book" />);
    expect(container.innerHTML).toBe('');
    await waitFor(() => {
      expect(assign).toHaveBeenCalledWith('https://core.linearbits.test/book?ref=abc#slot-1');
    });
  });

  it('renders NotFoundPanel when VITE_CORE_APP_URL is unset', () => {
    vi.stubEnv('VITE_CORE_APP_URL', '');
    render(<ExternalOriginRouteFallback targetPath="/jobs" />);
    expect(screen.getByTestId('not-found-panel')).toBeTruthy();
  });
});
