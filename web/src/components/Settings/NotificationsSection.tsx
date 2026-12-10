'use client';

import { useEffect, useId, useRef, useState } from 'react';
import { useNotificationReceivers, useSaveNotifications } from '@/api/queries';
import type { NotificationReceiver, NotificationRoute, NotificationRoutes } from '@/api/client';
import { POLL_SAVE_MS } from '@/lib/polling';
import styles from './Settings.module.css';

type TypeKey = keyof NotificationRoutes['types'];
type Mode = NotificationRoute['mode'];

/** The message types this app sends, in the order they are shown, with their names. */
export const NOTIFICATION_TYPES: readonly { type: TypeKey; label: string }[] = [
  { type: 'pr.merged', label: 'Merge' },
  { type: 'ticket.moved', label: 'Ticket move' },
  { type: 'pr.new', label: 'New PR' },
  { type: 'ci.failed', label: 'CI failed' },
];

const MODES: readonly { value: Mode; label: string }[] = [
  { value: 'main', label: 'Main' },
  { value: 'custom', label: 'Custom' },
  { value: 'off', label: 'Off' },
];

const withRoute = (
  routes: NotificationRoutes,
  type: TypeKey,
  route: NotificationRoute,
): NotificationRoutes => ({ ...routes, types: { ...routes.types, [type]: route } });

const receiverLabel = (r: NotificationReceiver) => (r.running ? r.name : `${r.name} (not running)`);

/** One type: its Main, Custom or Off choice, and for Custom the apps that take it. */
function TypeRow({
  type,
  label,
  route,
  main,
  receivers,
  onChange,
}: {
  type: TypeKey;
  label: string;
  route: NotificationRoute;
  main: string | null;
  /** The apps the hub lists, or null while they are not known. */
  receivers: NotificationReceiver[] | null;
  onChange: (next: NotificationRoute) => void;
}) {
  const id = useId();
  const mainApp = main === null ? undefined : receivers?.find((r) => r.id === main);
  const mainRefuses =
    route.mode === 'main' && mainApp !== undefined && !mainApp.accepts.includes(type);
  const takers = (receivers ?? []).filter((r) => r.accepts.includes(type));
  // Apps chosen earlier that are not offered now (stopped for good, not approved, or no longer taking
  // this type) stay in the list, flagged, so they can be unchecked.
  const gone = route.to.filter((to) => !takers.some((r) => r.id === to));
  const toggle = (to: string, on: boolean) =>
    onChange({ ...route, to: on ? [...route.to, to] : route.to.filter((x) => x !== to) });
  return (
    <div className={styles.notifType}>
      <div className={styles.pollRow}>
        <label htmlFor={id}>{label}</label>
        <select
          id={id}
          className={styles.notifMode}
          value={route.mode}
          onChange={(e) => onChange({ ...route, mode: e.target.value as Mode })}
        >
          {MODES.map((m) => (
            <option key={m.value} value={m.value}>
              {m.label}
            </option>
          ))}
        </select>
      </div>
      {mainRefuses && (
        <p className={styles.hint}>
          {mainApp.name} doesn&apos;t take {label} messages
        </p>
      )}
      {route.mode === 'custom' && (
        <div role="group" aria-label={`${label} apps`} className={styles.notifChoices}>
          {takers.map((r) => (
            <label key={r.id} className={styles.notifChoice}>
              <input
                type="checkbox"
                className={styles.repoCheck}
                checked={route.to.includes(r.id)}
                onChange={(e) => toggle(r.id, e.target.checked)}
              />
              <span>{receiverLabel(r)}</span>
            </label>
          ))}
          {gone.map((to) => (
            <label key={to} className={styles.notifChoice}>
              <input
                type="checkbox"
                className={styles.repoCheck}
                checked
                onChange={(e) => toggle(to, e.target.checked)}
              />
              <span>{to} (unavailable)</span>
            </label>
          ))}
          {receivers !== null && takers.length === 0 && gone.length === 0 && (
            <p className={styles.hint}>No app takes {label} messages.</p>
          )}
        </div>
      )}
    </div>
  );
}

/**
 * Where HomeBase messages go: a main destination and, per type, Main, Custom (chosen apps) or Off.
 * Shown only when the hub is on. A change shows at once and is saved as the whole set of routes
 * 500 ms after the last one, with never more than one save running. The apps come from the server's
 * cached list; the page never asks the hub itself.
 */
export function NotificationsSection({ routes: saved }: { routes: NotificationRoutes }) {
  const receivers = useNotificationReceivers(true);
  const { mutateAsync, isError } = useSaveNotifications();
  const [draft, setDraft] = useState<NotificationRoutes | null>(null);
  const mainId = useId();
  const routes = draft ?? saved;
  const list = receivers.data?.receivers ?? null;

  // The newest draft, the one save running (if any) and the timer of the save that waits.
  const latest = useRef<NotificationRoutes | null>(null);
  const sending = useRef(false);
  const timer = useRef<ReturnType<typeof setTimeout> | null>(null);
  const flush = useRef<() => void>(() => {});

  // Sends the newest draft. While a save runs nothing else is sent: when it settles, a newer draft is
  // sent once. The draft is dropped only when the save that ended carried the newest draft.
  useEffect(() => {
    flush.current = function run() {
      timer.current = null;
      const next = latest.current;
      if (next === null || sending.current) return;
      sending.current = true;
      mutateAsync(next)
        .catch(() => undefined)
        .then(() => {
          sending.current = false;
          if (latest.current !== next) run();
          else {
            latest.current = null;
            setDraft((d) => (d === next ? null : d));
          }
        });
    };
  }, [mutateAsync]);

  const save = (next: NotificationRoutes) => {
    setDraft(next);
    latest.current = next;
    if (timer.current !== null) clearTimeout(timer.current);
    timer.current = setTimeout(() => flush.current(), POLL_SAVE_MS);
  };

  // Leaving the page sends a change that still waits.
  useEffect(() => {
    const send = flush;
    return () => {
      if (timer.current !== null) {
        clearTimeout(timer.current);
        send.current();
      }
    };
  }, []);

  const main = routes.main;
  const mainKnown = main === null || list === null || list.some((r) => r.id === main);
  return (
    <section className={styles.prefs} aria-label="Notifications">
      <h3 className={styles.foldHead}>
        <span className={styles.eyebrow}>Notifications</span>
      </h3>
      <div>
        <label className={styles.fieldLabel} htmlFor={mainId}>
          Main destination
        </label>
        <select
          id={mainId}
          value={main ?? ''}
          onChange={(e) => save({ ...routes, main: e.target.value === '' ? null : e.target.value })}
        >
          <option value="">None</option>
          {(list ?? []).map((r) => (
            <option key={r.id} value={r.id}>
              {receiverLabel(r)}
            </option>
          ))}
          {main !== null && (list === null || !mainKnown) && (
            <option value={main}>{list === null ? main : `${main} (unavailable)`}</option>
          )}
        </select>
      </div>
      {NOTIFICATION_TYPES.map(({ type, label }) => (
        <TypeRow
          key={type}
          type={type}
          label={label}
          route={routes.types[type]}
          main={main}
          receivers={list}
          onChange={(route) => save(withRoute(routes, type, route))}
        />
      ))}
      {receivers.isError && (
        <p className={styles.error} role="alert">
          Could not load the apps from HomeBase.
        </p>
      )}
      {isError && (
        <p className={styles.error} role="alert">
          Could not save the notification settings.
        </p>
      )}
    </section>
  );
}
