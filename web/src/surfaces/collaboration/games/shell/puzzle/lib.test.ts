/** @vitest-environment happy-dom */
import { afterEach, describe, expect, it, vi } from 'vitest';
import {
  flushAccountCloudHydrationsForTests,
  resetAccountCloudStorageForTests,
  setAccountCloudSyncTestMode,
} from '@/lib/persistence/accountCloudStorage';
import { publishAccountSession } from '@/lib/session/accountSession';
import { readGallery, recordScore, subscribeBestScores, writeGallery } from './lib';

describe('puzzle lib persistence', () => {
  afterEach(() => {
    vi.restoreAllMocks();
    resetAccountCloudStorageForTests();
    setAccountCloudSyncTestMode(false);
    publishAccountSession({ id: null, anonymous: false });
    localStorage.clear();
  });

  it('scopes gallery reads and writes to the signed-in account', () => {
    const alice = '11111111-1111-1111-1111-111111111111';
    const bob = '22222222-2222-2222-2222-222222222222';
    const alicePhoto = { id: 'a1', name: 'Alice', dataUrl: 'data:image/png;base64,a', createdAt: 1 };
    const bobPhoto = { id: 'b1', name: 'Bob', dataUrl: 'data:image/png;base64,b', createdAt: 2 };

    publishAccountSession({ id: alice, anonymous: false });
    expect(writeGallery([alicePhoto])).toBe(true);
    expect(readGallery()).toEqual([alicePhoto]);
    expect(localStorage.getItem('lb.erp.games.puzzle-gallery.v1')).toBeNull();

    publishAccountSession({ id: bob, anonymous: false });
    expect(readGallery()).toEqual([]);
    expect(writeGallery([bobPhoto])).toBe(true);
    expect(readGallery()).toEqual([bobPhoto]);

    publishAccountSession({ id: alice, anonymous: false });
    expect(readGallery()).toEqual([alicePhoto]);
  });

  it('merges remote best scores by keeping min ms per key and cleanly unsubscribes', async () => {
    setAccountCloudSyncTestMode(true);
    const accountId = '33333333-3333-3333-3333-333333333333';
    publishAccountSession({ id: accountId, anonymous: false });

    const localKey = `lb.erp.games.puzzle-best.v1@${accountId}`;
    localStorage.setItem(
      localKey,
      JSON.stringify({
        'slide:cat:3x3': { ms: 4000, moves: 12 },
        'memory:6': { ms: 9000, moves: 20 },
      }),
    );

    const fetchSpy = vi.spyOn(globalThis, 'fetch').mockResolvedValue(
      new Response(
        JSON.stringify({
          value: {
            'slide:cat:3x3': { ms: 7000, moves: 18 }, // slower -> keep local 4000
            'memory:6': { ms: 5000, moves: 14 }, // faster -> take remote 5000
            'jigsaw:cat:2x3': { ms: 3000, moves: 6 }, // new -> add remote
          },
        }),
        { status: 200 },
      ),
    );

    const unsub = subscribeBestScores();
    await flushAccountCloudHydrationsForTests();
    unsub();

    expect(fetchSpy).toHaveBeenCalledTimes(1);
    expect(JSON.parse(localStorage.getItem(localKey) ?? '{}')).toEqual({
      'slide:cat:3x3': { ms: 4000, moves: 12 },
      'memory:6': { ms: 5000, moves: 14 },
      'jigsaw:cat:2x3': { ms: 3000, moves: 6 },
    });

    // recordScore must not call hydrate internally.
    expect(recordScore('slide:cat:3x3', { ms: 3500, moves: 10 })).toBe(true);
    expect(fetchSpy).toHaveBeenCalledTimes(1);
  });
});
