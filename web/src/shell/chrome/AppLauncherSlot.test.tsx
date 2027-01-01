// @vitest-environment happy-dom
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { AppLauncherSlot } from './AppLauncherSlot';

describe('Core AppLauncherSlot', () => {
  afterEach(() => {
    cleanup();
    vi.unstubAllEnvs();
    vi.restoreAllMocks();
  });

  it('opens switcher, fetches /api/config/apps, and resolves cross-app hrefs against VITE_CORE_APP_URL', async () => {
    vi.stubEnv('VITE_CORE_APP_URL', 'https://core.linearbits.test');
    vi.spyOn(globalThis, 'fetch').mockResolvedValue(
      new Response(
        JSON.stringify({
          apps: [
            { id: 'learn', label: 'Learn', href: '/learn', enabled: true },
            { id: 'erp', label: 'Linear ERP', href: '/erp', enabled: true },
            { id: 'jobs', label: 'Jobs', href: '/jobs', enabled: false },
          ],
        }),
        { status: 200, headers: { 'Content-Type': 'application/json' } },
      ),
    );
    const onOpen = vi.fn();
    render(<AppLauncherSlot onOpen={onOpen} />);

    fireEvent.click(screen.getByRole('button', { name: 'Open app switcher' }));
    const dialog = await screen.findByRole('dialog', { name: 'Apps switcher' });
    expect(dialog).toBeTruthy();
    expect(dialog.parentElement).toBe(document.body);

    await waitFor(() => {
      expect(screen.getByRole('button', { name: 'Linear ERP' })).toBeTruthy();
    });
    expect(screen.queryByRole('button', { name: 'Jobs' })).toBeNull();

    fireEvent.click(screen.getByRole('button', { name: 'Linear ERP' }));
    expect(onOpen).toHaveBeenCalledWith('https://core.linearbits.test/erp');
  });

  it('hides Core-owned launcher entries when VITE_CORE_APP_URL is unset', async () => {
    vi.stubEnv('VITE_CORE_APP_URL', '');
    vi.spyOn(globalThis, 'fetch').mockResolvedValue(
      new Response(
        JSON.stringify({
          apps: [
            { id: 'learn', label: 'Learn', href: '/learn', enabled: true },
            { id: 'erp', label: 'Linear ERP', href: '/erp', enabled: true },
            { id: 'jobs', label: 'Jobs', href: '/jobs', enabled: true },
          ],
        }),
        { status: 200, headers: { 'Content-Type': 'application/json' } },
      ),
    );
    render(<AppLauncherSlot />);

    fireEvent.click(screen.getByRole('button', { name: 'Open app switcher' }));
    expect(await screen.findByRole('button', { name: 'Learn' })).toBeTruthy();
    expect(screen.queryByRole('button', { name: 'Linear ERP' })).toBeNull();
    expect(screen.queryByRole('button', { name: 'Jobs' })).toBeNull();
    expect(screen.queryByRole('button', { name: /All Apps & Extensions/i })).toBeNull();
  });
});
