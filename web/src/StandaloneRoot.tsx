import { useEffect, useState, type ReactNode } from 'react';
import { QueryClientProvider } from '@tanstack/react-query';
import { serviceApiHttpBase } from '@linearbits/shared/api/config';
import { createAppRuntime, registerQueryRuntime } from '@/lib/runtime/createAppRuntime';
import { RuntimeProvider } from '@/lib/runtime/RuntimeContext';
import { createDefaultQueryClient } from '@/platform/api/query/runtimeQueries';
import { ErrorBoundary } from '@/shell/ErrorBoundary';
import App from './App';

registerQueryRuntime({
  createClient: createDefaultQueryClient,
  Provider: QueryClientProvider,
});

export interface LearnStandaloneRootProps {
  readonly routerBase?: string | undefined;
  readonly children?: ReactNode;
}

/** Resolves Learn's configured mount prefix (`''` standalone or `'/learn'` under the Core gateway). */
export function resolveLearnRouterBase(explicit?: string): string {
  const raw = (explicit ?? import.meta.env.VITE_LEARN_ROUTER_BASE ?? '').trim().replace(/\/+$/, '');
  return raw === '/learn' ? '/learn' : '';
}

/**
 * Standalone entry shell for Linear Learn.
 * Configures isolated Core/Learn API scopes, fetches Core `/api/config/apps` for
 * single-cookie SSO launcher continuity, and mounts the Learn application tree.
 */
export function StandaloneRoot({ routerBase, children }: LearnStandaloneRootProps) {
  const [runtime] = useState(() => createAppRuntime());
  const normalizedBase = resolveLearnRouterBase(routerBase);

  useEffect(() => {
    const coreBase = serviceApiHttpBase('core');
    const url = coreBase ? `${coreBase}/api/config/apps` : '/api/config/apps';
    const controller = new AbortController();
    void runtime.queryClient
      .prefetchQuery({
        queryKey: ['core-app-launcher-apps', coreBase],
        staleTime: 60_000,
        queryFn: async () => {
          const res = await fetch(url, {
            credentials: 'include',
            headers: { Accept: 'application/json' },
            signal: controller.signal,
          });
          if (!res.ok) return null;
          return res.json();
        },
      })
      .catch(() => undefined);
    return () => controller.abort();
  }, [runtime]);

  return (
    <ErrorBoundary label="learn-standalone-root">
      <div data-learn-standalone="true" data-router-base={normalizedBase || '/'}>
        <RuntimeProvider runtime={runtime}>
          {children ?? <App />}
        </RuntimeProvider>
      </div>
    </ErrorBoundary>
  );
}
