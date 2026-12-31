import { useEffect } from 'react';
import { coreAppHref } from '@/lib/appUrls';
import { NotFoundPanel } from '@/shell/NotFoundPanel';

function resolveExternalTarget(targetPath: string): string | null {
  if (typeof window === 'undefined') return coreAppHref(targetPath);
  const current = `${window.location.pathname}${window.location.search}${window.location.hash}`;
  return coreAppHref(current || targetPath);
}

/** External Core/Jobs/ERP route bridge: redirects top-level navigation to the Core gateway when running behind a mounted origin. */
export function ExternalOriginRouteFallback({ targetPath }: { targetPath: string }) {
  const destination = resolveExternalTarget(targetPath);

  useEffect(() => {
    if (!destination || typeof window === 'undefined') return;
    window.location.assign(destination);
  }, [destination]);

  if (destination) return null;
  return <NotFoundPanel />;
}
