import { coreAppHref } from '@/lib/appUrls';
import './collab-workspace-panels.css';

/**
 * Scheduling workspace link when Learn runs standalone without Core's calendly bundle.
 */
export function CollabSchedulingPanel() {
  const bookingHref = coreAppHref('/book');
  return (
    <div className="collab-scheduling rounded-xl border border-edge bg-panel p-5 text-sm text-ink2">
      {bookingHref ? (
        <>
          Manage availability and booking links at{' '}
          <a href={bookingHref} className="text-accent underline">
            Scheduling &amp; Booking
          </a>
          .
        </>
      ) : (
        'Availability and booking links are managed in Core Scheduling.'
      )}
    </div>
  );
}
