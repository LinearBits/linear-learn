import { useEffect, useState, type ReactNode } from 'react';
import { QueryClientProvider } from '@tanstack/react-query';
import { ErrorBoundary } from '@linearbits/design/ui/ErrorBoundary';
import { serviceApiHttpBase } from '@/lib/network/apiServer';
import type { AppRuntime } from '@/lib/runtime/appRuntimeTypes';
import { registerQueryRuntime } from '@/lib/runtime/createAppRuntime';
import { currentAppRuntime } from '@/lib/runtime/currentAppRuntime';
import { RuntimeProvider } from '@/lib/runtime/RuntimeContext';
import { isStaleChunkError, reloadOnceForStaleChunk } from '@/lib/runtime/staleChunkRecovery';
import {
  registerAccountSessionRefresh,
  registerAccountSessionReset,
} from '@/lib/session/accountSession';
import { reportCrash } from '@/lib/telemetry/crashReporter';
import { createDefaultQueryClient } from '@/platform/api/query/runtimeQueries';
import { coreAppsQueryKey, fetchCoreAppsConfig } from '@/shell/chrome/coreAppsConfig';
import App from './App';

registerQueryRuntime({
  createClient: createDefaultQueryClient,
  Provider: QueryClientProvider,
});

export interface LearnStandaloneRootProps {
  readonly routerBase?: string | undefined;
  readonly runtime?: AppRuntime | undefined;
  readonly children?: ReactNode;
}

/** Resolves Learn's configured mount prefix (`''` standalone or `'/learn'` under the Core gateway). */
export function resolveLearnRouterBase(explicit?: string): string {
  const raw = (explicit ?? import.meta.env.VITE_LEARN_ROUTER_BASE ?? '').trim().replace(/\/+$/, '');
  return raw === '/learn' ? '/learn' : '';
}

function offlineChunkMissing(error: Error): boolean {
  return typeof navigator !== 'undefined' && navigator.onLine === false && isStaleChunkError(error);
}

function StandaloneBootBoundary({ children }: { children: ReactNode }) {
  const [reloading, setReloading] = useState(false);

  return (
    <ErrorBoundary
      onError={(error, info) => {
        if (offlineChunkMissing(error)) return;
        console.error('LinearBits Learn render failed.', error);
        if (reloadOnceForStaleChunk(error)) {
          setReloading(true);
          return;
        }
        reportCrash(error, {
          where: 'learn-standalone-boot-boundary',
          extra: { componentStack: info.componentStack?.split('\n').slice(0, 8).join('\n') ?? '' },
        });
      }}
      fallback={({ error }) => {
        if (reloading) {
          return (
            <main className="boot-shell" aria-label="LinearBits Learn is reloading">
              <section className="boot-card">
                <span className="boot-mark" aria-hidden="true">
                  LB
                </span>
                <h1>Updating LinearBits…</h1>
                <p>A newer version is available. Reloading to restore the session.</p>
              </section>
            </main>
          );
        }
        const offline = offlineChunkMissing(error);
        return (
          <main className="boot-shell" aria-labelledby="boot-title">
            <section className="boot-card">
              <span className="boot-mark" aria-hidden="true">
                LB
              </span>
              <h1 id="boot-title">{offline ? 'You’re offline' : 'LinearBits needs a reload'}</h1>
              {offline ? (
                <p>This page isn’t saved on this device yet. Reconnect and try again.</p>
              ) : (
                <>
                  <p>The workspace hit a startup error. Refresh the page to restore the session.</p>
                  <details className="boot-card__detail">
                    <summary>Technical details</summary>
                    <code>{error.message || 'Unknown startup error'}</code>
                  </details>
                </>
              )}
              <button
                tabIndex={0}
                type="button"
                className="boot-card__reload"
                onClick={() => location.reload()}
              >
                {offline ? 'Try again' : 'Reload'}
              </button>
            </section>
          </main>
        );
      }}
    >
      {children}
    </ErrorBoundary>
  );
}

/**
 * Standalone entry shell for Linear Learn.
 * Configures isolated Core/Learn API scopes, registers account-session reset/refresh
 * hooks on the shared `AppRuntime`, fetches Core `/api/config/apps` for single-cookie
 * SSO launcher continuity, and mounts the Learn application tree.
 */
export function StandaloneRoot({ routerBase, runtime: runtimeProp, children }: LearnStandaloneRootProps) {
  const [runtime] = useState<AppRuntime>(() => runtimeProp ?? currentAppRuntime());
  const normalizedBase = resolveLearnRouterBase(routerBase);

  useEffect(() => {
    const stopReset = registerAccountSessionReset(() => runtime.resetAccountState());
    const stopRefresh = registerAccountSessionRefresh(() => runtime.refreshAccountState());
    return () => {
      stopReset();
      stopRefresh();
    };
  }, [runtime]);

  useEffect(() => {
    const coreBase = serviceApiHttpBase('core');
    const controller = new AbortController();
    void runtime.queryClient
      .prefetchQuery({
        queryKey: coreAppsQueryKey(coreBase),
        staleTime: 60_000,
        queryFn: () => fetchCoreAppsConfig(controller.signal, coreBase),
      })
      .catch(() => undefined);
    return () => controller.abort();
  }, [runtime]);

  return (
    <StandaloneBootBoundary>
      <div data-learn-standalone="true" data-router-base={normalizedBase || '/'}>
        <RuntimeProvider runtime={runtime}>{children ?? <App />}</RuntimeProvider>
      </div>
    </StandaloneBootBoundary>
  );
}
