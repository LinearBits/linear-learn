/**
 * @vitest-environment happy-dom
 */
import { afterEach, describe, expect, it, vi } from 'vitest';
import { publishExtensionFlagConfig } from '@/lib/extensions/siteFlags';
import { createTestRuntime } from '@/lib/runtime/createAppRuntime';
import {
  coreAppHref,
  getCompanyUrl,
  getCoreAppOrigin,
  getGamesUrl,
  isCoreAppConfigured,
  isErpAppEnabled,
  isGamesEnabled,
} from './appUrls';

const origin = location.origin;

describe('appUrls', () => {
  let runtime = createTestRuntime();
  afterEach(() => {
    vi.unstubAllEnvs();
    publishExtensionFlagConfig({ featureFlags: {} }, true, runtime);
    runtime = createTestRuntime();
  });

  it('resolves Core cross-app hrefs against VITE_CORE_APP_URL and hides them when unset', () => {
    vi.stubEnv('VITE_CORE_APP_URL', '');
    expect(getCoreAppOrigin()).toBe('');
    expect(isCoreAppConfigured()).toBe(false);
    expect(coreAppHref('/book')).toBeNull();

    vi.stubEnv('VITE_CORE_APP_URL', 'https://core.linearbits.test///');
    expect(getCoreAppOrigin()).toBe('https://core.linearbits.test');
    expect(isCoreAppConfigured()).toBe(true);
    expect(coreAppHref('/admin/articles?article=bfs#top')).toBe(
      'https://core.linearbits.test/admin/articles?article=bfs#top',
    );
    expect(coreAppHref('jobs/overview')).toBe('https://core.linearbits.test/jobs/overview');
    expect(coreAppHref('//evil.example.com/phish')).toBeNull();
  });

  it('points at the arcade on this origin while games are on', () => {
    expect(isGamesEnabled(runtime)).toBe(true);
    expect(isErpAppEnabled(runtime)).toBe(false);
    expect(getGamesUrl()).toBe(`${origin}/games`);
    expect(getGamesUrl('  ')).toBe(`${origin}/games`);
    expect(getGamesUrl('AB C')).toBe(`${origin}/games/room/AB%20C`);
  });

  it('falls back while games are off', () => {
    publishExtensionFlagConfig({ featureFlags: { games: false } }, true, runtime);
    expect(getGamesUrl('ABC', isGamesEnabled(runtime))).toBeNull();
  });

  it('points at the company site whether or not the ERP is on', () => {
    expect(getCompanyUrl()).toBe(`${origin}/company`);
    expect(getCompanyUrl('/')).toBe(`${origin}/company`);
    expect(getCompanyUrl('contact')).toBe(`${origin}/company/contact`);
    publishExtensionFlagConfig({ featureFlags: { erp: true } }, true, runtime);
    expect(isErpAppEnabled(runtime)).toBe(true);
    expect(getCompanyUrl('/faq')).toBe(`${origin}/company/faq`);
  });

  it('honours an explicit flag from the caller', () => {
    expect(getGamesUrl(null, true)).toBe(`${origin}/games`);
    expect(getGamesUrl(null, false)).toBeNull();
  });
});
