package domain

import (
	"fmt"
	"reflect"
	"testing"
)

func lbl(alertname, namespace string) map[string]string {
	m := map[string]string{"alertname": alertname, "severity": "warning"}
	if namespace != "" {
		m["namespace"] = namespace
	}
	return m
}

// TestSummariseDigestAlertnamesOrdersByCasesThenName pins the order a card lists:
// most Cases first, ties by name, namespaces the same way inside each alert name.
func TestSummariseDigestAlertnamesOrdersByCasesThenName(t *testing.T) {
	t.Parallel()

	got := SummariseDigestAlertnames([]map[string]string{
		lbl("KubeJobFailed", "batch"),
		lbl("KubePodCrashLooping", "web"),
		lbl("KubePodCrashLooping", "payments"),
		lbl("KubePodCrashLooping", "web"),
		lbl("CPUThrottlingHigh", "web"),
		lbl("KubeJobFailed", "etl"),
		lbl("NodeClockSkew", ""), // cluster-scoped: counted, names no namespace
	})
	want := DigestAlertnames{Top: []DigestAlertname{
		{Alertname: "KubePodCrashLooping", Cases: 3, Namespaces: []string{"web", "payments"}},
		{Alertname: "KubeJobFailed", Cases: 2, Namespaces: []string{"batch", "etl"}},
		{Alertname: "CPUThrottlingHigh", Cases: 1, Namespaces: []string{"web"}},
		{Alertname: "NodeClockSkew", Cases: 1},
	}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v\nwant %+v", got, want)
	}
}

// TestSummariseDigestAlertnamesBoundsTheListAndNotTheCount is the "+N more" rule:
// past MaxDigestAlertnames the list stops, and the remainder is still counted.
func TestSummariseDigestAlertnamesBoundsTheListAndNotTheCount(t *testing.T) {
	t.Parallel()

	var labels []map[string]string
	// 20 alert names; name i fires (i+1) times, so the 15 largest are a19..a05.
	for i := range 20 {
		for range i + 1 {
			labels = append(labels, lbl(fmt.Sprintf("a%02d", i), "ns"))
		}
	}
	got := SummariseDigestAlertnames(labels)

	if len(got.Top) != MaxDigestAlertnames {
		t.Fatalf("Top has %d entries, want %d", len(got.Top), MaxDigestAlertnames)
	}
	if got.Top[0].Alertname != "a19" || got.Top[14].Alertname != "a05" {
		t.Errorf("Top runs %s..%s, want a19..a05", got.Top[0].Alertname, got.Top[14].Alertname)
	}
	// a00..a04 fired 1+2+3+4+5 = 15 times.
	if got.Rest != 5 || got.RestCases != 15 {
		t.Errorf("Rest = %d, RestCases = %d; want 5 and 15", got.Rest, got.RestCases)
	}
	total := got.RestCases
	for _, a := range got.Top {
		total += a.Cases
	}
	if total != len(labels) {
		t.Errorf("the breakdown accounts for %d Cases, the digest counted %d", total, len(labels))
	}
}

func TestSummariseDigestAlertnamesBoundsNamespaces(t *testing.T) {
	t.Parallel()

	var labels []map[string]string
	for i := range 8 {
		labels = append(labels, lbl("KubePodNotReady", fmt.Sprintf("ns%d", i)))
	}
	got := SummariseDigestAlertnames(labels).Top[0]
	if len(got.Namespaces) != MaxDigestAlertnameNamespaces || got.RestNamespaces != 3 {
		t.Errorf("namespaces = %v (+%d), want %d listed and 3 more",
			got.Namespaces, got.RestNamespaces, MaxDigestAlertnameNamespaces)
	}
}

func TestSummariseDigestAlertnamesOfNothingIsEmpty(t *testing.T) {
	t.Parallel()

	got := SummariseDigestAlertnames(nil)
	if !reflect.DeepEqual(got, DigestAlertnames{}) {
		t.Errorf("got %+v, want the zero breakdown", got)
	}
}
