export function isPwaSpaNavigation({
  request,
  url,
}: {
  request: Pick<Request, 'mode'>;
  url: URL;
}): boolean {
  if (request.mode !== 'navigate') return false;
  const path = url.pathname.replace(/^\/learn\//, '/');
  return (
    !/^\/(?:api|assets|downloads|catalog|fonts|erp-apps|admin|healthz|readyz|erp|jobs|r|__runner)(?:\/|$)/.test(
      path,
    ) &&
    // The path alone: a dot in the query (`/?ref=news.ycombinator.com`) is not a file.
    !/^\/[^/]+\.[a-z0-9]+$/i.test(path)
  );
}

/**
 * Isolated Core SW matcher used once `/learn`, `/jobs`, and `/erp` each ship
 * their own scoped PWA bundles on LinearBits' unified origin.
 */
export function isIsolatedCoreSpaNavigation({
  request,
  url,
}: {
  request: Pick<Request, 'mode'>;
  url: URL;
}): boolean {
  if (!isPwaSpaNavigation({ request, url })) return false;
  return !/^\/(?:learn|jobs|erp)(?:\/|$)/.test(url.pathname);
}

/**
 * Same-origin lazy JS/CSS/WASM build chunks under `/assets/`. Never matches
 * `/api/` or query-string lookalikes.
 */
export function isPwaLazyAsset({ url, sameOrigin }: { url: URL; sameOrigin: boolean }): boolean {
  return (
    sameOrigin &&
    !url.search &&
    /^\/(?:learn\/)?(?:assets\/.*\.(?:js|mjs|css|wasm)|fonts\/[\w-]+\.css)$/.test(url.pathname)
  );
}

/**
 * Same-origin content-hashed media and fonts under `/assets/`. Uses the same
 * hash lookahead as productionServer's staticServing.mjs HASHED_ASSET.
 */
export function isPwaHashedMedia({ url, sameOrigin }: { url: URL; sameOrigin: boolean }): boolean {
  return (
    sameOrigin &&
    !url.search &&
    /^\/assets\/[^/]+-(?!(?:[a-z]+\d*|\d+)(?:-(?:[a-z]+\d*|\d+))*\.)[A-Za-z0-9_-]{8}\.(?:png|jpg|jpeg|svg|webp|avif|woff2?)$/.test(
      url.pathname.replace(/^\/learn\//, '/'),
    )
  );
}

/**
 * Same-origin public images and fonts for the revalidating media cache. Never an
 * `/api/` response: those carry their own access checks (YouTube Studio
 * screenshots are admin-only), and Cache Storage would hand them back after
 * sign-out without asking the API again.
 */
export function isPwaPublicMedia({ url, sameOrigin }: { url: URL; sameOrigin: boolean }): boolean {
  return (
    sameOrigin &&
    !url.search &&
    !/^\/(?:learn\/)?(?:api|admin|erp|jobs|__runner|r)(?:\/|$)/.test(url.pathname) &&
    /\.(?:png|jpg|jpeg|svg|webp|avif|woff2?)$/.test(url.pathname)
  );
}
