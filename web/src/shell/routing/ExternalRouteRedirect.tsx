import { NotFoundPanel } from '@/shell/NotFoundPanel';

/** External Core/Jobs/ERP route bridge: redirects top-level navigation to the Core gateway when running behind a mounted origin. */
export function ExternalOriginRouteFallback({ targetPath }: { targetPath: string }) {
  if (typeof window !== 'undefined' && window.location.pathname !== targetPath) {
    const base = typeof import.meta !== 'undefined' ? (import.meta.env.VITE_CORE_APP_URL ?? '').trim() : '';
    if (base) {
      window.location.assign(new URL(targetPath, base).toString());
      return null;
    }
  }
  return <NotFoundPanel />;
}
