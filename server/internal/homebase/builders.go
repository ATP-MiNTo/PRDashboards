package homebase

import "strconv"

// PRURL is the page of a pull request, built from the repository name and number.
func PRURL(repo string, number int) string {
	return "https://github.com/" + repo + "/pull/" + strconv.Itoa(number)
}

// MergedEvent is the message for a pull request that merged. Its key is the pull request id, so the
// merge made from the dashboard and the same merge seen later by the poller are sent once. source is
// "dashboard" or "github"; method may be empty.
func MergedEvent(id, repo string, number int, title, source, method string) Event {
	label := repo + "#" + strconv.Itoa(number)
	body := label + " was merged."
	data := map[string]any{"prId": id, "repo": repo, "number": number, "title": title, "url": PRURL(repo, number), "source": source}
	if method != "" {
		data["method"] = method
	}
	return Event{Type: TypePRMerged, Key: TypePRMerged + ":" + id, Title: label + " merged: " + title, Body: body, Data: data}
}

// MovedEvent is the message for a Jira ticket this app moved. how says who moved it ("from the merge
// panel", "by a status sync rule", "by a retry"), url and prID may be empty.
func MovedEvent(ticket, status, source, how, url, prID string) Event {
	data := map[string]any{"ticket": ticket, "status": status, "source": source}
	if url != "" {
		data["url"] = url
	}
	if prID != "" {
		data["prId"] = prID
	}
	return Event{Type: TypeTicketMoved, Title: ticket + " moved to " + status, Body: "Moved " + how + ".", Data: data}
}
