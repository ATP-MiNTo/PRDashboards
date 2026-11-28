'use client';

import { useCallback, useEffect, useId, useMemo, useRef, useState } from 'react';
import type { HistoryImport } from '@/api/client';
import {
  useAccounts,
  useHistory,
  useHistoryImport,
  useRetryTransition,
  useStartHistoryImport,
} from '@/api/queries';
import { initials } from '@/lib/card';
import { downloadText } from '@/lib/download';
import {
  RANGE_KEY,
  RANGE_OPTIONS,
  applyTile,
  csvName,
  filterRows,
  historyRow,
  historySizeCounts,
  historyUrl,
  jiraTicketUrl,
  mergedWhen,
  parseRange,
  prsCsv,
  rangeOf,
  summary,
  ticketText,
  ticketsCsv,
  type HistoryRow,
  type HistoryTicket,
  type RangeChoice,
  type RangePreset,
  type Tile,
} from '@/lib/history';
import type { ShowMode } from '@/lib/show';
import type { SizeBucket } from '@/lib/size';
import { readStored, writeStored } from '@/lib/storage';
import { safeLink } from '@/lib/snapshot';
import { useNow } from '../CommandTable/useNow';
import { MenuItem, PopMenu } from '../PopMenu/PopMenu';
import { useToast } from '../Toast/Toast';
import { RollSwitch } from '../Toolbar/RollSwitch';
import { SizeTabs } from '../Toolbar/SizeTabs';
import { SHOW_OPTIONS } from '../Toolbar/Toolbar';
import styles from './History.module.css';
import { Tiles } from './Tiles';
import { useOutOfView } from './useOutOfView';

const KIND_CLASS = { moved: styles.ticket, left: styles.ticket, failed: styles.failed } as const;

function TicketBadge({ ticket, siteUrl }: { ticket: HistoryTicket; siteUrl: string | undefined }) {
  const retry = useRetryTransition();
  const cls = `${styles.badge} ${KIND_CLASS[ticket.kind]}`;
  const link = safeLink(jiraTicketUrl(siteUrl, ticket.key), 'jira');
  const text = ticketText(ticket);
  return (
    <>
      {link ? (
        <a className={cls} href={link.href} target="_blank" rel="noopener noreferrer">
          {text}
        </a>
      ) : (
        <span className={cls}>{text}</span>
      )}
      {ticket.kind === 'failed' && ticket.retryId !== null && (
        <button
          type="button"
          className={styles.retry}
          aria-label={`Retry the move of ${ticket.key}`}
          disabled={retry.isPending}
          onClick={() => retry.mutate(ticket.retryId as number)}
        >
          Retry
        </button>
      )}
      {retry.isError && (
        <span className={styles.problem} role="alert">
          The retry could not be made.
        </span>
      )}
    </>
  );
}

function Row({
  entry,
  now,
  siteUrl,
}: {
  entry: HistoryRow;
  now: number;
  siteUrl: string | undefined;
}) {
  const url = historyUrl(entry);
  return (
    <li className={styles.row} data-pr={entry.prId}>
      <span className={styles.avatar} aria-hidden="true">
        {initials(entry.author)}
      </span>
      <div className={styles.main}>
        <h3 className={styles.prTitle}>
          {url ? (
            <a href={url} target="_blank" rel="noopener noreferrer">
              {entry.title}
            </a>
          ) : (
            entry.title
          )}
        </h3>
        <div className={styles.from}>
          {entry.repo} #{entry.number}
          {entry.author !== null && ` · ${entry.author}`}
        </div>
      </div>
      {entry.tickets.length > 0 ? (
        <div className={styles.tickets}>
          {entry.tickets.map((t) => (
            <TicketBadge key={t.key} ticket={t} siteUrl={siteUrl} />
          ))}
        </div>
      ) : (
        <span className={`${styles.badge} ${styles.none}`}>No Jira link</span>
      )}
      {entry.additions !== null && entry.deletions !== null && (
        <span
          className={styles.diff}
          title={`${entry.additions} lines added, ${entry.deletions} removed`}
        >
          <span className={styles.add}>+{entry.additions}</span>{' '}
          <span className={styles.del}>
            {'−'}
            {entry.deletions}
          </span>
        </span>
      )}
      <span
        className={`${styles.badge} ${styles.merged}`}
        title={new Date(entry.at).toLocaleString()}
      >
        Merged {mergedWhen(entry.at, now)}
      </span>
    </li>
  );
}

/** What the person is told when an import ends badly. */
const IMPORT_PROBLEMS: Record<string, string> = {
  not_connected: 'GitHub is not connected, so the past year could not be imported.',
  rate_limited: 'GitHub is limiting requests. Try the import again later.',
};

const progressText = (s: HistoryImport) =>
  `Importing ${Math.min(s.windowsDone + 1, s.windowsTotal)} of ${s.windowsTotal} months`;

/** The import control, and the toast when it ends. */
function useImportToasts(status: HistoryImport | undefined) {
  const toast = useToast();
  const started = useRef(false);
  const last = useRef<string | undefined>(undefined);
  useEffect(() => {
    if (!status) return;
    const before = last.current;
    last.current = status.state;
    // An import this view started can end before its status was ever read as running.
    if (before !== 'running' && !started.current) return;
    if (status.state === 'done' || status.state === 'failed') started.current = false;
    if (status.state === 'done') {
      toast.show(`Imported ${status.imported} pull requests`, 'success');
    } else if (status.state === 'failed') {
      toast.show(
        IMPORT_PROBLEMS[status.error ?? ''] ?? 'The import of the past year failed.',
        'error',
      );
    }
  }, [status, toast]);
  return useCallback(() => {
    started.current = true;
  }, []);
}

interface Props {
  terms: readonly string[];
  show: ShowMode;
  onShow: (show: ShowMode) => void;
  size: SizeBucket;
  onSize: (size: SizeBucket) => void;
}

/**
 * The History view, which replaces the list: the pull requests merged in a date range, read from the
 * server's database (kept forever), newest first, with what became of their Jira tickets. The
 * range, the size tabs, Show and the header search narrow it, the tiles filter it, and the export
 * menu downloads what is left as CSV. Reading it makes no GitHub or Jira call.
 */
export function HistoryView({ terms, show, onShow, size, onSize }: Props) {
  const now = useNow(60_000);
  const [choice, setChoice] = useState<RangeChoice>(() => parseRange(readStored(RANGE_KEY)));
  const [tile, setTile] = useState<Tile>('total');
  const range = useMemo(() => rangeOf(choice, new Date(now)), [choice, now]);
  const history = useHistory(range ? { from: range.from, to: range.to } : null);
  const status = useHistoryImport();
  const start = useStartHistoryImport();
  const site = useAccounts().data?.jira;
  const siteUrl = site?.sites.find((s) => s.id === site.selectedSiteId)?.url;
  const markStarted = useImportToasts(status.data);

  const all = useMemo(() => (history.data?.items ?? []).map(historyRow), [history.data]);
  const narrowed = useMemo(() => filterRows(all, { size, show, terms }), [all, size, show, terms]);
  const sizes = useMemo(() => historySizeCounts(all, { show, terms }), [all, show, terms]);
  const stats = useMemo(() => summary(narrowed), [narrowed]);
  const list = useMemo(() => applyTile(narrowed, tile), [narrowed, tile]);

  const [sentinel, out] = useOutOfView();
  const baseId = useId();
  const setPreset = (preset: RangePreset) => update({ ...choice, preset });
  const update = (next: RangeChoice) => {
    setChoice(next);
    writeStored(RANGE_KEY, JSON.stringify(next));
  };
  const importing = status.data?.state === 'running';
  const imported = status.data?.state === 'done';
  const importLabel = importing && status.data ? progressText(status.data) : 'Import past year';
  const doImport = () => {
    markStarted();
    start.mutate(undefined);
  };
  const importButton = (
    <button
      type="button"
      className={styles.action}
      disabled={importing || start.isPending}
      onClick={doImport}
    >
      {importLabel}
    </button>
  );
  const exportFile = (kind: 'prs' | 'tickets') => {
    if (!range) return;
    downloadText(csvName(kind, range), kind === 'prs' ? prsCsv(list) : ticketsCsv(list));
  };

  let body;
  if (history.isPending && range) {
    body = <p className={styles.empty}>Loading</p>;
  } else if (history.isError) {
    body = (
      <p className={styles.empty} role="alert">
        Could not load the history.
      </p>
    );
  } else if (!range) {
    body = <p className={styles.empty}>Choose a first and a last day.</p>;
  } else if (list.length > 0) {
    body = (
      <ul className={styles.rows}>
        {list.map((e) => (
          <Row key={e.prId} entry={e} now={now} siteUrl={siteUrl} />
        ))}
      </ul>
    );
  } else if (all.length === 0) {
    body = (
      <div className={styles.empty}>
        <p className={styles.emptyText}>
          Nothing merged in this range yet. Pull requests that merge, from here or on GitHub, are
          kept here as they merge.
        </p>
        {!imported && importButton}
      </div>
    );
  } else {
    body = <p className={styles.empty}>Nothing merged matches the search and the filters.</p>;
  }

  return (
    <>
      <div className={styles.toolbar}>
        <div className={styles.rangeBox}>
          <label htmlFor={`${baseId}-range`} className={styles.eyebrow}>
            Range
          </label>
          <select
            id={`${baseId}-range`}
            className={styles.select}
            value={choice.preset}
            onChange={(e) => setPreset(e.target.value as RangePreset)}
          >
            {RANGE_OPTIONS.map((o) => (
              <option key={o.id} value={o.id}>
                {o.label}
              </option>
            ))}
          </select>
          {choice.preset === 'custom' && (
            <>
              <label htmlFor={`${baseId}-from`} className={styles.eyebrow}>
                From
              </label>
              <input
                id={`${baseId}-from`}
                type="date"
                className={styles.date}
                value={choice.from}
                max={choice.to || undefined}
                onChange={(e) => update({ ...choice, from: e.target.value })}
              />
              <label htmlFor={`${baseId}-to`} className={styles.eyebrow}>
                To
              </label>
              <input
                id={`${baseId}-to`}
                type="date"
                className={styles.date}
                value={choice.to}
                min={choice.from || undefined}
                onChange={(e) => update({ ...choice, to: e.target.value })}
              />
              {!range && choice.from !== '' && choice.to !== '' && (
                <span className={styles.problem} role="alert">
                  To must be on or after From, and at most 10 years later.
                </span>
              )}
            </>
          )}
        </div>
        <div className={styles.rangeBox}>
          <span className={styles.eyebrow} aria-hidden="true">
            Show
          </span>
          <div className={styles.showBox}>
            <RollSwitch
              name="Show"
              options={SHOW_OPTIONS}
              value={show}
              onChange={onShow}
              count={narrowed.length}
            />
          </div>
          {!imported && status.data && importButton}
          <PopMenu
            label="Export"
            menuLabel="Export"
            trigger="Export"
            triggerClassName={styles.action}
            width="w44"
            side="below"
            disabled={!range || list.length === 0}
          >
            {(close) => (
              <>
                <MenuItem
                  onSelect={() => {
                    close();
                    exportFile('prs');
                  }}
                >
                  PRs (CSV)
                </MenuItem>
                <MenuItem
                  onSelect={() => {
                    close();
                    exportFile('tickets');
                  }}
                >
                  Tickets (CSV)
                </MenuItem>
              </>
            )}
          </PopMenu>
        </div>
      </div>
      <Tiles stats={stats} tile={tile} onTile={setTile} label="Summary" />
      <div ref={sentinel} className={styles.sentinel} aria-hidden="true" />
      {out && (
        <div className={styles.compactWrap}>
          <Tiles stats={stats} tile={tile} onTile={setTile} label="Summary, compact" compact />
        </div>
      )}
      <SizeTabs value={size} onChange={onSize} counts={sizes} />
      <section className={styles.surface} aria-label="Merged pull requests">
        <div className={styles.head}>
          <h2 className={styles.title}>Merged pull requests</h2>
          <span className={styles.count} aria-label={`${list.length} merged`}>
            {list.length}
          </span>
        </div>
        {body}
        {history.data?.truncated && (
          <p className={styles.empty} role="status">
            Only the newest 5000 pull requests of this range are shown. Choose a shorter range.
          </p>
        )}
      </section>
    </>
  );
}
