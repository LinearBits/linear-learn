/**
 * The web app's one server-state cache (docs/ARCHITECTURE.md, "Server state").
 *
 * Every key starts with the account identity (`accountQuery.ts`), and the
 * cache is emptied inside `publishAccountSession`, before any subscriber sees
 * the next identity, so a sign-out or an account switch never paints the last
 * account's data. A change that keeps the identity (a new cookie for the same
 * account, a plan or role change) refetches instead, through
 * `refreshAccountSession`, so auth never has to load this module.
 */
import {
  attachRuntimeQueryClient,
  getOrCreateRuntimeQueryClient,
} from '@/lib/runtime/createAppRuntime';
import { currentAppRuntime } from '@/lib/runtime/currentAppRuntime';
import {
  registerAccountSessionRefresh,
  registerAccountSessionReset,
} from '@/lib/session/accountSession';
import { createDefaultQueryClient } from './runtimeQueries';

const tabRuntime = currentAppRuntime();

/**
 * Reuse the tab runtime's `QueryClient` so singleton callers and
 * `runtime.queryClient` always read, invalidate, and reset one cache.
 */
export const queryClient =
  getOrCreateRuntimeQueryClient(tabRuntime) ??
  attachRuntimeQueryClient(tabRuntime, createDefaultQueryClient());

function dropAccountState(): void {
  void queryClient.cancelQueries();
  queryClient.clear();
}

function refreshAccountState(): void {
  void queryClient.invalidateQueries();
}

registerAccountSessionReset(dropAccountState);
registerAccountSessionRefresh(refreshAccountState);
