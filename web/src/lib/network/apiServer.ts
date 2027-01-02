import { apiServerHttpBase, serviceApiHttpBase, serviceApiUrl } from '@linearbits/shared/api';

/**
 * HTTP(S) base for backend REST and WebSocket upgrade URLs.
 *
 * Three copies of this rule used to disagree about what to do when no env var
 * was baked in, which is how production ended up dialling a port nothing
 * exposes. `@linearbits/shared/api` now owns the resolution order; this module
 * re-exports it and maps Core- vs Learn-owned routes for standalone mode.
 */
export { apiServerHttpBase, serviceApiHttpBase, serviceApiUrl };

/** API prefixes owned by the Core Platform service (not mounted in `linear-learn/backend`). */
export const CORE_API_PREFIXES: readonly string[] = [
  '/api/auth',
  '/api/billing',
  '/api/config',
  '/api/profiles',
  '/api/integrations',
  '/api/engagement',
  '/api/analytics',
  '/api/notifications',
  '/api/search',
  '/api/referrals',
  '/api/calendly',
  '/api/people',
  '/api/comps',
  '/api/feedback',
  '/api/extension-storage',
  '/api/erp',
  '/api/jobs',
  '/api/mcp',
  '/api/enterprise',
  '/api/collab',
  '/api/canvases',
  '/api/client-errors',
  '/api/admin/billing',
  '/api/admin/learn/content-access',
  '/api/admin/youtube/resources',
  '/api/admin/youtube/ai',
  '/api/studio/youtube/ai',
];

const LEARN_OWNED_INTERVIEW_ATTEST_RE = /^\/api\/interviews\/[^/?#]+\/attest(?:[/?#]|$)/;

function pathWithoutQuery(path: string): string {
  const normalized = path.startsWith('/') ? path : `/${path}`;
  return normalized.split(/[?#]/, 1)[0] ?? normalized;
}

/**
 * True when `path` is served by Core rather than the standalone Learn backend
 * (`linear-learn/backend/cmd/server/standalone.go`). `/api/interviews/{id}/attest`
 * stays on Learn; all other `/api/interviews/*` routes live on Core.
 */
export function isCoreApiPath(path: string): boolean {
  const pathname = pathWithoutQuery(path);
  if (pathname === '/new') return true;
  if (pathname === '/api/interviews' || pathname.startsWith('/api/interviews/')) {
    return !LEARN_OWNED_INTERVIEW_ATTEST_RE.test(pathname);
  }
  return CORE_API_PREFIXES.some(
    (prefix) => pathname === prefix || pathname.startsWith(`${prefix}/`),
  );
}

/** Resolves a path against `serviceApiHttpBase('core')` or `serviceApiHttpBase('learn')`. */
export function resolvedApiUrl(path: string): string {
  const normalized = path.startsWith('/') ? path : `/${path}`;
  return serviceApiUrl(isCoreApiPath(normalized) ? 'core' : 'learn', normalized);
}
