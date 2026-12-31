import './index.css';
import './styles/landing-chrome.css';
import './styles/theme-cb-layer.css';
import './styles/learn-dashboard-critical.css';
import './styles/app-utilities.css';
import { StrictMode } from 'react';
import { createRoot } from 'react-dom/client';
import { StandaloneRoot } from './StandaloneRoot';

if (import.meta.env.PROD && typeof window !== 'undefined') {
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

const mount = document.getElementById('root');
if (mount) {
  createRoot(mount).render(
    <StrictMode>
      <StandaloneRoot />
    </StrictMode>,
  );
}
