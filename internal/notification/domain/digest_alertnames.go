package domain

import (
	"cmp"
	"slices"
)

// Bounds on what a digest records about the alert names it counted (ADR 0057).
//
// They bound the ROW, not only the card: `notifications.digest_alertnames` is written
// once per window and read on every delivery, so a window with a thousand Cases across
// four hundred alert names stores fifteen entries and two remainders, not four hundred
// entries. Every Case is still in a number — `Rest` and `RestCases` say what the list
// left out — so the bound shortens the list and never the count.
const (
	// MaxDigestAlertnames is how many alert names a digest lists, most Cases first.
	MaxDigestAlertnames = 15
	// MaxDigestAlertnameNamespaces is how many namespaces one alert name lists, most
	// Cases first.
	MaxDigestAlertnameNamespaces = 5
)

// DigestAlertnames is what a digest counted, broken down by alert name: the
// `MaxDigestAlertnames` names with the most Cases, and how many names and Cases the
// list leaves out.
//
// ⭐ IT DESCRIBES A MESSAGE AND DECIDES NONE. Which Cases a digest covers is the
// policy's matcher over the window (`foldDigest`); this is a tally of that set by the
// `alertname` label, computed from the same rows and COPIED onto the digest's row when
// it is sent, so the card names what was counted without reading anything at claim
// time (`ViewService.digest`). It keys no thread and shares no message, so it is not a
// grouping in ADR 0045's sense.
type DigestAlertnames struct {
	// Top is at most MaxDigestAlertnames entries, by Cases descending and then by
	// name, so two renders of one row list the same names in the same order.
	Top []DigestAlertname
	// Rest is how many alert names are not in Top, and RestCases how many Cases they
	// account for. Both are 0 when Top is the whole breakdown.
	Rest      int
	RestCases int
}

// DigestAlertname is one alert name in a digest: how many of the digest's Cases
// carried it, and the namespaces they fired in.
type DigestAlertname struct {
	// Alertname is the `alertname` label as upstream sent it, "" when an alert had
	// none. Upstream text: a renderer escapes it.
	Alertname string
	// Cases is how many of the digest's Cases carried this alert name. At least 1.
	Cases int
	// Namespaces is at most MaxDigestAlertnameNamespaces `namespace` label values, by
	// Cases descending and then by name. A Case with no `namespace` label adds to
	// Cases and to no namespace, so a cluster-scoped alert lists none.
	Namespaces []string
	// RestNamespaces is how many distinct namespaces are not in Namespaces.
	RestNamespaces int
}

// SummariseDigestAlertnames tallies a digest's Cases by alert name, given each Case's
// labels. It is pure and total: the same labels in any order give the same result.
func SummariseDigestAlertnames(labels []map[string]string) DigestAlertnames {
	type tally struct {
		cases      int
		namespaces map[string]int
	}
	byName := make(map[string]*tally, 8)
	for _, l := range labels {
		t, ok := byName[l["alertname"]]
		if !ok {
			t = &tally{namespaces: make(map[string]int, 2)}
			byName[l["alertname"]] = t
		}
		t.cases++
		if ns := l["namespace"]; ns != "" {
			t.namespaces[ns]++
		}
	}

	all := make([]DigestAlertname, 0, len(byName))
	for name, t := range byName {
		namespaces := topByCount(t.namespaces)
		a := DigestAlertname{Alertname: name, Cases: t.cases}
		if len(namespaces) > MaxDigestAlertnameNamespaces {
			a.RestNamespaces = len(namespaces) - MaxDigestAlertnameNamespaces
			namespaces = namespaces[:MaxDigestAlertnameNamespaces]
		}
		if len(namespaces) > 0 {
			a.Namespaces = namespaces
		}
		all = append(all, a)
	}
	slices.SortFunc(all, func(x, y DigestAlertname) int {
		if c := cmp.Compare(y.Cases, x.Cases); c != 0 {
			return c
		}
		return cmp.Compare(x.Alertname, y.Alertname)
	})

	out := DigestAlertnames{Top: all}
	if len(all) > MaxDigestAlertnames {
		out.Top = all[:MaxDigestAlertnames]
		for _, a := range all[MaxDigestAlertnames:] {
			out.Rest++
			out.RestCases += a.Cases
		}
	}
	if len(out.Top) == 0 {
		out.Top = nil
	}
	return out
}

// topByCount orders a tally's keys by count descending, then by key.
func topByCount(counts map[string]int) []string {
	keys := make([]string, 0, len(counts))
	for k := range counts {
		keys = append(keys, k)
	}
	slices.SortFunc(keys, func(x, y string) int {
		if c := cmp.Compare(counts[y], counts[x]); c != 0 {
			return c
		}
		return cmp.Compare(x, y)
	})
	return keys
}
