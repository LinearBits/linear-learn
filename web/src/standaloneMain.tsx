import './index.css';
import './styles/landing-chrome.css';
import './styles/theme-cb-layer.css';
import './styles/learn-dashboard-critical.css';
import './styles/app-utilities.css';
import { StrictMode, useSyncExternalStore } from 'react';
import { createRoot } from 'react-dom/client';
import { captureFirstTouchCampaign } from '@/lib/analytics/acquisitionCampaign';
import { initProductAnalytics } from '@/lib/analytics/posthogClient';
import { loadAnalyticsRuntimeConfig } from '@/lib/analytics/runtimeConfig';
import { hasDecided, subscribeConsent } from '@/lib/consent/consentStore';
import { installBackendStatus } from '@/lib/network/backendStatus';
import { initErrorMonitoring } from '@/lib/observability/reportError';
import { afterRoutePaint } from '@/lib/runtime/afterRoutePaint';
import { cacheFirstVisit } from '@/lib/runtime/cacheFirstVisit';
import { currentAppRuntime } from '@/lib/runtime/currentAppRuntime';
import {
  ensureRuntimeQueries,
  registerQueryRuntimeLoader,
  setBootAccountSessionCleanup,
} from '@/lib/runtime/queryRuntimeBootstrap';
import { installVitePreloadErrorRecovery } from '@/lib/runtime/staleChunkRecovery';
import {
  registerAccountSessionRefresh,
  registerAccountSessionReset,
} from '@/lib/session/accountSession';
import { noteCheckoutReturn } from '@/platform/api/catalogFreshness';
import { connectRuntimeQueries } from '@/platform/api/query/runtimeQueries';
import { CookieConsentBanner } from '@/shell/consent/CookieConsentBanner';
import { StandaloneRoot } from './StandaloneRoot';

function ConsentRoot() {
  const decided = useSyncExternalStore(subscribeConsent, hasDecided, () => true);
  return decided ? null : <CookieConsentBanner />;
}

captureFirstTouchCampaign();
if (typeof window !== 'undefined' && new URLSearchParams(window.location.search).has('ref')) {
  void import('@/surfaces/account/profile/referralVisit')
    .then(({ scheduleReferralVisit }) => scheduleReferralVisit())
    .catch(() => undefined);
}

const runtime = currentAppRuntime();
initErrorMonitoring(afterRoutePaint, runtime);
installBackendStatus(runtime);
void loadAnalyticsRuntimeConfig(false, runtime);
initProductAnalytics(runtime);
noteCheckoutReturn(undefined, runtime);
registerQueryRuntimeLoader(runtime, async (rt) => connectRuntimeQueries(rt));
{
  const stopBootReset = registerAccountSessionReset(() => runtime.resetAccountState());
  const stopBootRefresh = registerAccountSessionRefresh(() => runtime.refreshAccountState());
  setBootAccountSessionCleanup(runtime, () => {
    stopBootReset();
    stopBootRefresh();
  });
}
void ensureRuntimeQueries(runtime).catch(() => undefined);

if (typeof window !== 'undefined') {
  installVitePreloadErrorRecovery();
}

if (import.meta.env.PROD && typeof window !== 'undefined') {
  cacheFirstVisit();
  const registerSw = () => {
    void Promise.all([
      import('virtual:pwa-register'),
      import('@/lib/runtime/installServiceWorker'),
      import('@/store/persistence/sync/syncSession'),
    ])
      .then(([pwaModule, { installServiceWorker }, { allSyncs }]) => {
        installServiceWorker(pwaModule, () => {
          for (const engine of allSyncs()) engine.flush();
        });
      })
      .catch(() => undefined);
  };
  if (document.readyState === 'complete') registerSw();
  else window.addEventListener('load', registerSw, { once: true });
}

const consentMount = document.getElementById('consent-react-root');
if (consentMount) {
  createRoot(consentMount).render(<ConsentRoot />);
}

const mount = document.getElementById('root');
if (mount) {
  createRoot(mount).render(
    <StrictMode>
      <StandaloneRoot runtime={runtime} />
    </StrictMode>,
  );
}
