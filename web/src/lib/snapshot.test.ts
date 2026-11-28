import { describe, expect, it } from 'vitest';
import type { SnapshotPr } from '@/api/client';
import { NOW, pr, snapshot } from '@/test-fixtures';
import {
  approvalsBlock,
  blockOf,
  checkDuration,
  countdown,
  githubChecksUrl,
  githubPrUrl,
  groupsOf,
  isStale,
  matches,
  STALE_AFTER_MS,
  orgSsoUrl,
  readOnlyReason,
  readyBlockOf,
  relativeTime,
  safeLink,
} from './snapshot';
import type { SizeBucket } from './size';

describe('links', () => {
  it('builds GitHub URLs from validated parts only', () => {
    expect(githubPrUrl('acme/web', 7)).toBe('https://github.com/acme/web/pull/7');
    expect(githubChecksUrl('acme/web', 7)).toBe('https://github.com/acme/web/pull/7/checks');
    expect(githubPrUrl('acme/web/extra', 7)).toBeNull();
    expect(githubPrUrl('acme/we b', 7)).toBeNull();
    expect(githubPrUrl('../web', 7)).toBeNull();
    expect(githubPrUrl('acme/web', 0)).toBeNull();
    expect(orgSsoUrl('acme-corp')).toBe('https://github.com/orgs/acme-corp/sso');
    expect(orgSsoUrl('evil/../x')).toBeNull();
    expect(orgSsoUrl('')).toBeNull();
  });

  it('accepts https links on the host of their kind only', () => {
    for (const kind of ['github', 'jira'] as const) {
      expect(safeLink(null, kind)).toBeNull();
      expect(safeLink('not a url', kind)).toBeNull();
      expect(safeLink('javascript:alert(1)', kind)).toBeNull();
      expect(safeLink('http://github.com/a/b', kind)).toBeNull();
      expect(safeLink('http://acme.atlassian.net/browse/A-1', kind)).toBeNull();
      expect(safeLink('https://ci.example.com/job/1?x=1', kind)).toBeNull();
    }
  });

  it('rebuilds a github link from its path', () => {
    expect(safeLink('https://github.com/acme/web/actions/runs/1?check=1#x', 'github')).toEqual({
      href: 'https://github.com/acme/web/actions/runs/1',
      host: null,
    });
    expect(safeLink('https://github.com/a/%2e%2e/b', 'github')?.href).toBe('https://github.com/b');
    expect(safeLink('https://github.com/a b/%', 'github')).toBeNull();
    expect(safeLink('https://user:pw@github.com/a/b', 'github')).toBeNull();
    expect(safeLink('https://github.com:8443/a/b', 'github')).toBeNull();
    expect(safeLink('https://api.github.com/a/b', 'github')).toBeNull();
    expect(safeLink('https://github.com.evil.example/a/b', 'github')).toBeNull();
    expect(safeLink('https://acme.atlassian.net/browse/A-1', 'github')).toBeNull();
  });

  it('accepts a jira link on an atlassian.net site and shows its host', () => {
    expect(safeLink('https://acme.atlassian.net/browse/A-1', 'jira')).toEqual({
      href: 'https://acme.atlassian.net/browse/A-1',
      host: 'acme.atlassian.net',
    });
    expect(safeLink('https://ACME.atlassian.net/browse/A-1', 'jira')?.host).toBe(
      'acme.atlassian.net',
    );
    expect(safeLink('https://atlassian.net/browse/A-1', 'jira')).toBeNull();
    expect(safeLink('https://acme.atlassian.net.evil.example/browse/A-1', 'jira')).toBeNull();
    expect(safeLink('https://evilatlassian.net/browse/A-1', 'jira')).toBeNull();
    expect(safeLink('https://acme.atlassian.net@evil.example/browse/A-1', 'jira')).toBeNull();
    expect(safeLink('https://user:pw@acme.atlassian.net/browse/A-1', 'jira')).toBeNull();
    expect(safeLink('https://acme.atlassian.net:8443/browse/A-1', 'jira')).toBeNull();
    expect(safeLink('https://github.com/acme/web', 'jira')).toBeNull();
  });
});

describe('approvalsBlock', () => {
  it('says what is missing, as the server does', () => {
    expect(approvalsBlock({ have: 1, need: 2, changesRequested: 0 })).toBe(
      'Needs 2 approvals, has 1',
    );
    expect(approvalsBlock({ have: 2, need: 2, changesRequested: 0 })).toBeNull();
  });

  it('never blocks a repository that requires no approval', () => {
    expect(approvalsBlock({ have: 0, need: 0, changesRequested: 0 })).toBeNull();
    expect(approvalsBlock({ have: 0, need: 0, changesRequested: 1 })).toBeNull();
    expect(approvalsBlock({ have: 0, need: 1, changesRequested: 0 })).toBe(
      'Needs 1 approvals, has 0',
    );
  });

  it('treats a need outside 0 to 10 as the default of none', () => {
    expect(approvalsBlock({ have: 0, need: 11, changesRequested: 0 })).toBeNull();
    expect(approvalsBlock({ have: 0, need: -1, changesRequested: 0 })).toBeNull();
  });
});

describe('blockOf', () => {
  it.each([
    ['draft', { isDraft: true }, 'draft', 'Draft'],
    ['conflicts', { mergeable: 'CONFLICTING' as const }, 'blocked', 'Merge conflicts'],
    [
      'failing CI',
      { ci: { state: 'failing' as const, total: 0, checks: [] } },
      'blocked',
      'CI failing',
    ],
    [
      'running CI',
      { ci: { state: 'running' as const, total: 0, checks: [] } },
      'blocked',
      'CI running',
    ],
    ['changes', { reviewDecision: 'CHANGES_REQUESTED' as const }, 'blocked', 'Changes requested'],
    [
      'too few approvals',
      { approvals: { have: 1, need: 2, changesRequested: 0 } },
      'blocked',
      'Needs 2 approvals, has 1',
    ],
    [
      'no approval at all',
      { approvals: { have: 0, need: 1, changesRequested: 0 } },
      'blocked',
      'Needs 1 approvals, has 0',
    ],
    ['enough approvals', { approvals: { have: 3, need: 2, changesRequested: 0 } }, 'ready', null],
    ['review', { reviewDecision: 'REVIEW_REQUIRED' as const }, 'blocked', 'Review required'],
    ['unknown', { mergeable: 'UNKNOWN' as const }, 'blocked', 'Checking mergeability'],
    ['ready', {}, 'ready', null],
  ])('%s', (_n, over, readiness, reason) => {
    expect(blockOf(pr('a', 1, over))).toEqual({ readiness, reason });
  });

  it.each(['READ', 'TRIAGE'] as const)('blocks a repository the account can only %s', (role) => {
    const row = pr('a', 1, { repo: { ...pr('a', 1).repo, viewerPermission: role } });
    expect(blockOf(row)).toEqual({
      readiness: 'blocked',
      reason: "Read-only here: your token's account can't write to acme/web",
    });
  });

  it('names the token when the repository says which one it is written with', () => {
    const row = pr('a', 1, {
      repo: {
        ...pr('a', 1).repo,
        viewerPermission: 'READ',
        tokenName: 'Work',
        tokenId: 'aaaaaaaa',
      },
    });
    expect(blockOf(row)).toEqual({
      readiness: 'blocked',
      reason: "Read-only here: Work can't write to acme/web",
    });
  });

  it.each([['WRITE'], ['MAINTAIN'], ['ADMIN'], [undefined]] as const)(
    'blocks nothing for the role %s (a snapshot without the role gates nothing)',
    (role) => {
      const row = pr('a', 1, { repo: { ...pr('a', 1).repo, viewerPermission: role } });
      expect(blockOf(row)).toEqual({ readiness: 'ready', reason: null });
    },
  );

  it('keeps a draft a draft whatever the role, and says read-only before other blocks', () => {
    const repo = { ...pr('a', 1).repo, viewerPermission: 'READ' as const };
    expect(blockOf(pr('a', 1, { repo, isDraft: true }))).toEqual({
      readiness: 'draft',
      reason: 'Draft',
    });
    expect(blockOf(pr('a', 1, { repo, mergeable: 'CONFLICTING' })).reason).toMatch(
      /^Read-only here/,
    );
  });

  it('tells a stacked child to merge after its parent', () => {
    const child = pr('b', 2, {
      stack: { id: 'a', position: 2, size: 2, parentId: 'a', parentNumber: 1 },
    });
    expect(blockOf(child).reason).toBe('Merge after #1');
  });
});

describe('readOnlyReason and readyBlockOf', () => {
  const readOnly = (over: Partial<SnapshotPr> = {}) =>
    pr('a', 1, {
      isDraft: true,
      author: 'priya',
      roles: ['assigned'],
      repo: { ...pr('a', 1).repo, viewerPermission: 'READ' },
      ...over,
    });

  it('names the repository, and is null without a read-only role', () => {
    expect(readOnlyReason(readOnly())).toBe(
      "Read-only here: your token's account can't write to acme/web",
    );
    expect(readOnlyReason(pr('a', 1))).toBeNull();
  });

  it('blocks Ready for a draft of someone else, but not for its author', () => {
    expect(readyBlockOf(readOnly(), 'octocat')).toMatch(/^Read-only here/);
    expect(readyBlockOf(readOnly(), undefined)).toMatch(/^Read-only here/);
    expect(readyBlockOf(readOnly({ author: 'OctoCat' }), 'octocat')).toBeNull();
    expect(readyBlockOf(readOnly({ roles: ['authored'] }), undefined)).toBeNull();
    expect(readyBlockOf(pr('a', 1, { isDraft: true }), 'octocat')).toBeNull();
  });
});

describe('filters and groups', () => {
  const rows = [
    pr('a', 1, { stack: { id: 'a', position: 1, size: 2, parentId: null, parentNumber: null } }),
    pr('c', 3, { ci: { state: 'running', total: 1, checks: [] } }),
    pr('b', 2, { stack: { id: 'a', position: 2, size: 2, parentId: 'a', parentNumber: 1 } }),
    pr('d', 4, { isDraft: true, committedAt: '2026-11-01T00:00:00Z' }),
  ];
  const snap = snapshot(rows);

  it.each([
    ['all', ['a', 'c', 'b', 'd']],
    ['ready', ['a']],
    ['running', ['c']],
    ['blocked', ['c', 'b']],
    ['draft', ['d']],
    ['stale', ['d']],
    ['stacks', ['a', 'b']],
  ] as const)('the %s filter matches %j', (filter, ids) => {
    expect(rows.filter((p) => matches(p, filter, NOW)).map((p) => p.id)).toEqual(ids);
  });

  it('says a pull request is stale after three days without a commit, by the clock it is given', () => {
    const p = pr('x', 1, { committedAt: '2026-11-20T00:00:00Z' });
    const at = Date.parse('2026-11-20T00:00:00Z');
    expect(isStale(p, at + STALE_AFTER_MS)).toBe(false);
    expect(isStale(p, at + STALE_AFTER_MS + 1)).toBe(true);
    expect(isStale(pr('y', 2, { committedAt: null }), at + 99 * STALE_AFTER_MS)).toBe(false);
  });

  it('keeps stacks together in stack order and the rest in list order', () => {
    expect(groupsOf(snap, 'all')).toEqual([
      { key: 'a', ids: ['a', 'b'], stacked: true },
      { key: 'c', ids: ['c'], stacked: false },
      { key: 'd', ids: ['d'], stacked: false },
    ]);
    expect(groupsOf(snap, 'running')).toEqual([{ key: 'c', ids: ['c'], stacked: false }]);
    expect(groupsOf(snap, 'stacks')).toEqual([{ key: 'a', ids: ['a', 'b'], stacked: true }]);
    expect(groupsOf(snap, 'ready')).toEqual([{ key: 'a', ids: ['a'], stacked: true }]);
    expect(groupsOf(snap, 'stale', { now: NOW })).toEqual([
      { key: 'd', ids: ['d'], stacked: false },
    ]);
  });

  it('orders the groups by the position of their first member in the snapshot', () => {
    const stack = (id: string, position: number, size: number) => ({
      id,
      position,
      size,
      parentId: null,
      parentNumber: null,
    });
    const many = snapshot([
      pr('p1', 1),
      pr('s2b', 2, { stack: stack('s2', 2, 2) }),
      pr('p3', 3),
      pr('s1b', 4, { stack: stack('s1', 2, 3) }),
      pr('s1a', 5, { stack: stack('s1', 1, 3) }),
      pr('p6', 6),
      pr('s2a', 7, { stack: stack('s2', 1, 2) }),
      pr('s1c', 8, { stack: stack('s1', 3, 3) }),
      pr('p9', 9),
    ]);
    const groups = groupsOf(many, 'all');
    // The first member of a group (in stack order) decides: s1a is at 4, s2a at 6 in the snapshot.
    const at = (g: { ids: string[] }) => many.prs.findIndex((p) => p.id === g.ids[0]);
    expect(groups.map((g) => g.key)).toEqual(['p1', 'p3', 's1', 'p6', 's2', 'p9']);
    expect(groups.map(at)).toEqual([...groups.map(at)].sort((a, b) => a - b));
    expect(groups.find((g) => g.key === 's1')?.ids).toEqual(['s1a', 's1b', 's1c']);
  });

  it('drops the pull requests of a repository that is switched off', () => {
    const repo = snap.prs[0]?.repo.id ?? '';
    expect(groupsOf(snap, 'all', { off: new Set([repo]) })).toEqual([]);
    expect(groupsOf(snap, 'all', { off: new Set(['other']) })).toHaveLength(3);
  });
});

describe('times', () => {
  it('formats relative times', () => {
    const ago = (s: number) => new Date(NOW - s * 1000).toISOString();
    expect(relativeTime(null, NOW)).toBe('never');
    expect(relativeTime('nope', NOW)).toBe('unknown');
    expect(relativeTime(ago(10), NOW)).toBe('just now');
    expect(relativeTime(ago(-60), NOW)).toBe('just now');
    expect(relativeTime(ago(5 * 60), NOW)).toBe('5 min ago');
    expect(relativeTime(ago(3 * 3600), NOW)).toBe('3 h ago');
    expect(relativeTime(ago(2 * 86400), NOW)).toBe('2 d ago');
  });

  it('counts down', () => {
    expect(countdown(null, NOW)).toBeNull();
    expect(countdown(new Date(NOW + 95_000).toISOString(), NOW)).toBe('1m 35s');
    expect(countdown(new Date(NOW + 9_000).toISOString(), NOW)).toBe('9s');
    expect(countdown(new Date(NOW - 9_000).toISOString(), NOW)).toBe('0s');
  });

  it('measures check durations', () => {
    const base = { name: 'x', app: null, url: null, state: 'passing' as const };
    const t = (s: number) => new Date(NOW + s * 1000).toISOString();
    expect(checkDuration({ ...base, startedAt: null, completedAt: null }, NOW)).toBeNull();
    expect(checkDuration({ ...base, startedAt: t(0), completedAt: t(42) }, NOW)).toBe('42s');
    expect(checkDuration({ ...base, startedAt: t(0), completedAt: t(150) }, NOW)).toBe('2m 30s');
    expect(checkDuration({ ...base, startedAt: t(0), completedAt: t(3900) }, NOW)).toBe('1h 5m');
    expect(
      checkDuration({ ...base, state: 'running', startedAt: t(-30), completedAt: null }, NOW),
    ).toBe('30s');
    expect(checkDuration({ ...base, startedAt: t(0), completedAt: null }, NOW)).toBeNull();
  });
});

describe('groupsOf with a size tab', () => {
  const member = (id: string, n: number, position: number, lines: number | null) =>
    pr(id, n, {
      additions: lines,
      deletions: lines === null ? null : 0,
      stack: {
        id: 'S',
        position,
        size: 3,
        parentId: position === 1 ? null : 'x',
        parentNumber: null,
      },
    });
  const s = snapshot([
    pr('solo-small', 1, { additions: 10, deletions: 5 }),
    pr('solo-large', 2, { additions: 300, deletions: 200 }),
    pr('solo-unknown', 3, { additions: null, deletions: null }),
    member('m1', 4, 1, 50),
    member('m2', 5, 2, 450),
    member('m3', 6, 3, null),
  ]);
  const ids = (size: SizeBucket) => groupsOf(s, 'all', { size }).map((g) => g.ids);

  it('keeps every pull request in All', () => {
    expect(ids('all').flat()).toHaveLength(6);
  });

  it('keeps only the matching members of a stack', () => {
    expect(ids('small')).toEqual([['solo-small'], ['m1']]);
    expect(ids('large')).toEqual([['solo-large'], ['m2']]);
    expect(ids('medium')).toEqual([]);
  });

  it('combines with the tile filter', () => {
    expect(groupsOf(s, 'stacks', { size: 'large' }).map((g) => g.ids)).toEqual([['m2']]);
  });
});
