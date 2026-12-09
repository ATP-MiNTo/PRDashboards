package poller

import (
	"strconv"

	"github.com/ATP-MiNTo/PRDashboards/server/internal/api/gen"
	"github.com/ATP-MiNTo/PRDashboards/server/internal/homebase"
	"github.com/ATP-MiNTo/PRDashboards/server/internal/store"
)

// Notifier takes the events a refresh found, for the HomeBase hub. It must not block. A nil
// Notifier in Config means notifications are off.
type Notifier interface {
	Notify(events ...homebase.Event)
}

// prLabel is the label of a pull request in a message: owner/repo#12.
func prLabel(pr gen.SnapshotPr) string { return pr.Repo.NameWithOwner + "#" + strconv.Itoa(pr.Number) }

func prData(pr gen.SnapshotPr) map[string]any {
	return map[string]any{"prId": pr.Id, "repo": pr.Repo.NameWithOwner, "number": pr.Number, "title": pr.Title, "url": homebase.PRURL(pr.Repo.NameWithOwner, pr.Number)}
}

// diffable says whether two snapshots can be compared for new pull requests and failed checks: both
// are complete reads of GitHub. After a disconnected, failed or partial read (and before the first
// one, which is the baseline) the list is not a fair "before", so a later complete one would look
// like a flood of new pull requests.
func diffable(prev, cur gen.Snapshot) bool {
	return prev.Sources.Github.State == "ok" && cur.Sources.Github.State == "ok" &&
		len(prev.Warnings) == 0 && len(cur.Warnings) == 0
}

// diffEvents compares the previous and the new list in one pass with maps: a pull request that is
// new, and a pull request that was there and whose CI went from anything else to failing. A pull
// request that appears with CI already failing is announced as new only.
func diffEvents(prev, cur []gen.SnapshotPr) []homebase.Event {
	before := make(map[string]gen.CiState, len(prev))
	for _, pr := range prev {
		before[pr.Id] = pr.Ci.State
	}
	var out []homebase.Event
	for _, pr := range cur {
		was, existed := before[pr.Id]
		switch {
		case !existed:
			out = append(out, newPREvent(pr))
		case pr.Ci.State == gen.CiStateFailing && was != gen.CiStateFailing:
			out = append(out, ciFailedEvent(pr))
		}
	}
	return out
}

func newPREvent(pr gen.SnapshotPr) homebase.Event {
	body := prLabel(pr)
	if pr.Author != nil {
		body += " by " + *pr.Author
	}
	return homebase.Event{Type: homebase.TypePRNew, Title: "New PR " + prLabel(pr) + ": " + pr.Title, Body: body, Data: prData(pr)}
}

func ciFailedEvent(pr gen.SnapshotPr) homebase.Event {
	d := prData(pr)
	d["failing"] = failingChecks(pr)
	return homebase.Event{Type: homebase.TypeCIFailed, Priority: "high", Title: "CI failed on " + prLabel(pr) + ": " + pr.Title, Body: prLabel(pr), Data: d}
}

// failingChecks names up to 5 failing checks, for the data of a message.
func failingChecks(pr gen.SnapshotPr) []string {
	out := []string{}
	for _, c := range pr.Ci.Checks {
		if c.State == gen.CheckStateFailing && len(out) < 5 {
			out = append(out, c.Name)
		}
	}
	return out
}

// mergedEvents builds the events of the pull requests this refresh settled as merged, from the
// previous snapshot (a pull request it does not have is skipped, like in the history).
func mergedEvents(prev []gen.SnapshotPr, resolved []store.Resolution) []homebase.Event {
	var out []homebase.Event
	var byID map[string]gen.SnapshotPr
	for _, r := range resolved {
		if r.State != "merged" {
			continue
		}
		if byID == nil {
			byID = make(map[string]gen.SnapshotPr, len(prev))
			for _, pr := range prev {
				byID[pr.Id] = pr
			}
		}
		if pr, ok := byID[r.ID]; ok {
			out = append(out, homebase.MergedEvent(pr.Id, pr.Repo.NameWithOwner, pr.Number, pr.Title, "github", ""))
		}
	}
	return out
}

// movedEvents builds the events of the tickets the status sync rules moved this refresh. The ticket
// link comes from the new snapshot, else from the previous one (the pull request of a ticket moved
// by a merged rule has left the list).
func movedEvents(moved []store.TicketStatus, cur, prev []gen.SnapshotPr) []homebase.Event {
	if len(moved) == 0 {
		return nil
	}
	urls := map[string]string{}
	for _, list := range [][]gen.SnapshotPr{prev, cur} { // later wins
		for _, pr := range list {
			for _, t := range pr.Tickets {
				if t.Url != nil {
					urls[t.Key] = *t.Url
				}
			}
		}
	}
	out := make([]homebase.Event, 0, len(moved))
	for _, m := range moved {
		out = append(out, homebase.MovedEvent(m.Ticket, m.Status, "rule", "by a status sync rule", urls[m.Ticket], ""))
	}
	return out
}

// notify sends the events of one refresh in one call. prev is the snapshot published before the
// refresh; it is read-only. Called after the refresh was saved.
func (p *Poller) notify(prev *Published, snap gen.Snapshot, fetched, unchanged bool, resolved []store.Resolution, w store.SyncWrite) {
	if p.cfg.Notifier == nil {
		return
	}
	var ev []homebase.Event
	ev = append(ev, mergedEvents(prev.Snapshot.Prs, resolved)...)
	ev = append(ev, movedEvents(w.Moved, snap.Prs, prev.Snapshot.Prs)...)
	if fetched && !unchanged && diffable(prev.Snapshot, snap) {
		ev = append(ev, diffEvents(prev.Snapshot.Prs, snap.Prs)...)
	}
	if len(ev) > 0 {
		p.cfg.Notifier.Notify(ev...)
	}
}
