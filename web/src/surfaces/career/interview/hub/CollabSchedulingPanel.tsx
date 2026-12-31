import './collab-workspace-panels.css';

/**
 * Scheduling workspace link when Learn runs standalone without Core's calendly bundle.
 */
export function CollabSchedulingPanel() {
  return (
    <div className="collab-scheduling rounded-xl border border-edge bg-panel p-5 text-sm text-ink2">
      Manage availability and booking links at{' '}
      <a href="/book" className="text-accent underline">
        Scheduling &amp; Booking
      </a>
      .
    </div>
  );
}
