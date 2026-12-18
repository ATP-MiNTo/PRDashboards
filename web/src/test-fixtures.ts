import type { Snapshot, SnapshotPr, SnapshotTicket, UpdateState } from '@/api/client';

export const NOW = Date.parse('2026-11-24T12:00:00Z');

export function ticket(key: string, over: Partial<SnapshotTicket> = {}): SnapshotTicket {
  return {
    key,
    source: 'branch',
    found: true,
    summary: `Summary of ${key}`,
    status: 'In Review',
    statusCategory: 'indeterminate',
    project: key.split('-')[0] ?? 'INP',
    issueType: 'Story',
    url: `https://acme.atlassian.net/browse/${key}`,
    waiting: null,
    mergePlan: null,
    ...over,
  };
}

export function pr(id: string, number: number, over: Partial<SnapshotPr> = {}): SnapshotPr {
  return {
    id,
    number,
    title: `Change ${number}`,
    repo: {
      id: 'R1',
      nameWithOwner: 'acme/web',
      isNew: false,
      squashAllowed: true,
      mergeAllowed: true,
      rebaseAllowed: true,
    },
    roles: ['assigned'],
    author: 'priya',
    updatedAt: '2026-11-24T11:30:00Z',
    additions: 12,
    deletions: 3,
    isDraft: false,
    mergeable: 'MERGEABLE',
    mergeStateStatus: 'CLEAN',
    reviewDecision: 'APPROVED',
    headRef: `feat/${number}`,
    headSha: 'abc',
    baseRef: 'main',
    committedAt: '2026-11-24T10:00:00Z',
    ci: { state: 'passing', total: 0, checks: [] },
    reviews: [],
    reviewRequests: [],
    stack: null,
    tickets: [],
    removedKeys: [],
    ticketLookup: 'ok',
    mergeMethod: {
      method: 'squash',
      default: 'squash',
      source: 'repo default',
      allowed: ['squash', 'merge', 'rebase'],
      warning: null,
    },
    approvals: { have: 1, need: 1, changesRequested: 0 },
    ...over,
  };
}

export function snapshot(prs: SnapshotPr[], over: Partial<Snapshot> = {}): Snapshot {
  return {
    version: 1,
    generatedAt: '2026-11-24T12:00:00Z',
    sources: {
      github: { state: 'ok', syncedAt: '2026-11-24T11:59:00Z', error: null, resetAt: null },
      jira: { state: 'ok', syncedAt: '2026-11-24T11:59:00Z', error: null, resetAt: null },
      blockedOrgs: [],
    },
    prs,
    warnings: [],
    ...over,
  };
}

/** The state of the in-app update, idle and supported unless changed. */
export function updateState(over: Partial<UpdateState> = {}): UpdateState {
  return {
    supported: true,
    installable: true,
    state: 'idle',
    current: '2.12.0',
    latest: null,
    entries: [],
    paused: false,
    lastChecked: null,
    message: '',
    ...over,
  };
}

/** An update to 2.14.0 with two entries of notes. */
export function availableUpdate(over: Partial<UpdateState> = {}): UpdateState {
  return updateState({
    state: 'available',
    latest: '2.14.0',
    lastChecked: '2026-12-17T09:00:00Z',
    entries: [
      {
        version: '2.14.0',
        date: '2026-12-20',
        groups: [
          { title: 'Added', items: ['Dark icons', 'Search <b>by</b> author'] },
          { title: 'Fixed', items: ['A crash on start'] },
        ],
      },
      {
        version: '2.13.0',
        date: '',
        groups: [{ title: 'Changed', items: ['Faster refresh'] }],
      },
    ],
    ...over,
  });
}
