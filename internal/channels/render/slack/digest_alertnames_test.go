package slack_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/thulasiram/oto/internal/channels/domain"
)

// digestSectionText returns the text of the section block whose block_id starts with
// prefix, or "" when the card has none.
func digestSectionText(t *testing.T, payload []byte, prefix string) string {
	t.Helper()
	var p struct {
		Attachments []struct {
			Blocks []struct {
				Type    string `json:"type"`
				BlockID string `json:"block_id"`
				Text    *struct {
					Text string `json:"text"`
				} `json:"text"`
			} `json:"blocks"`
		} `json:"attachments"`
	}
	if err := json.Unmarshal(payload, &p); err != nil {
		t.Fatalf("payload: %v", err)
	}
	for _, a := range p.Attachments {
		for _, b := range a.Blocks {
			if b.Type == "section" && strings.HasPrefix(b.BlockID, "oto_"+prefix+"_") && b.Text != nil {
				return b.Text.Text
			}
		}
	}
	return ""
}

// TestADigestListsWhatItCountedByAlertName — ADR 0057: the card names the alerts it
// counted, most Cases first, each with its count and namespaces, beside the count.
func TestADigestListsWhatItCountedByAlertName(t *testing.T) {
	t.Parallel()

	payload := renderView(t, digestView(), domain.ModePostRoot).Payload
	got := digestSectionText(t, payload, "digestalertnames")
	want := "*By alert name*\n" +
		"• `KubePodCrashLooping` — 4 cases in `payments`, `web`\n" +
		"• `KubeJobFailed` — 2 cases in `batch`\n" +
		"• `NodeClockSkew` — 1 case"
	if got != want {
		t.Errorf("alert-name section =\n%s\nwant\n%s", got, want)
	}
	if v := fieldValue(t, payload, "New cases"); v != "7" {
		t.Errorf("New cases = %q; the list must sit beside the count, not replace it", v)
	}
}

// TestADigestWithNoTallyIsTheCardItWasBefore — a digest written before migration
// 00112 stored no tally, and its card draws no list rather than an empty heading.
func TestADigestWithNoTallyIsTheCardItWasBefore(t *testing.T) {
	t.Parallel()

	v := digestView()
	v.Digest.Alertnames = nil
	payload := renderView(t, v, domain.ModePostRoot).Payload
	if s := digestSectionText(t, payload, "digestalertnames"); s != "" {
		t.Errorf("a digest with no tally draws one: %q", s)
	}
	if strings.Contains(string(payload), "By alert name") {
		t.Errorf("a digest with no tally names a heading for one: %s", payload)
	}
}

// TestADigestSaysHowManyAlertNamesItLeftOut is the "+N more" line: the remainder the
// row stored is printed, so the listed counts and the remainder add up to the count.
func TestADigestSaysHowManyAlertNamesItLeftOut(t *testing.T) {
	t.Parallel()

	v := digestView()
	v.Digest.Count = 16
	v.Digest.Alertnames = &domain.DigestAlertnamesView{
		Top: []domain.DigestAlertnameView{
			{Alertname: "KubePodNotReady", Cases: 7, Namespaces: []string{"a", "b", "c", "d", "e"}, RestNamespaces: 2},
		},
		Rest: 3, RestCases: 9,
	}
	got := digestSectionText(t, renderView(t, v, domain.ModePostRoot).Payload, "digestalertnames")
	for _, want := range []string{
		"• `KubePodNotReady` — 7 cases in `a`, `b`, `c`, `d`, `e` +2 more",
		"_+3 more alert names, 9 cases_",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("section lacks %q:\n%s", want, got)
		}
	}
}

// TestADigestFoldsWhatDoesNotFitIntoTheRemainder — alert names and namespaces are
// label values with no length limit, and fifteen long lines exceed Slack's 3 000
// characters for a section. The lines that do not fit move into the "+N more" line
// whole, so no line is cut mid-word and every Case is still counted.
func TestADigestFoldsWhatDoesNotFitIntoTheRemainder(t *testing.T) {
	t.Parallel()

	long := strings.Repeat("x", 300)
	top := make([]domain.DigestAlertnameView, 0, 15)
	total := 0
	for i := range 15 {
		top = append(top, domain.DigestAlertnameView{
			Alertname:  fmt.Sprintf("Alert%02d%s", i, long),
			Cases:      15 - i,
			Namespaces: []string{long + "1", long + "2", long + "3", long + "4", long + "5"},
		})
		total += 15 - i
	}
	v := digestView()
	v.Digest.Count = total
	v.Digest.Alertnames = &domain.DigestAlertnamesView{Top: top}

	msg := renderView(t, v, domain.ModePostRoot)
	got := digestSectionText(t, msg.Payload, "digestalertnames")
	if n := utf8.RuneCountInString(got); n > 3000 {
		t.Fatalf("section is %d characters, past Slack's 3 000", n)
	}

	listed, lines := 0, strings.Split(got, "\n")
	for i, l := range lines {
		var cases int
		switch {
		case i == 0 || i == len(lines)-1:
			continue
		case !strings.HasPrefix(l, "• "):
			t.Fatalf("line %d is neither an alert name nor the remainder, so the section "+
				"was cut rather than folded: %q", i, l)
		default:
			if _, err := fmt.Sscanf(l[strings.Index(l, " — ")+len(" — "):], "%d", &cases); err != nil {
				t.Fatalf("line %q: %v", l, err)
			}
			listed += cases
		}
	}
	last := lines[len(lines)-1]
	var rest, restCases int
	if _, err := fmt.Sscanf(last, "_+%d more alert names, %d cases_", &rest, &restCases); err != nil {
		t.Fatalf("no remainder line, last line %q: %v", last, err)
	}
	if listed+restCases != total {
		t.Errorf("listed %d + remainder %d = %d, the digest counted %d", listed, restCases, listed+restCases, total)
	}
	if rest == 0 || rest+len(lines)-2 != 15 {
		t.Errorf("listed %d lines and folded %d names, want 15 in all", len(lines)-2, rest)
	}
}

// TestADigestEscapesTheAlertNamesItLists — an alert name and a namespace are upstream
// label values, and `<!channel>` in one must not become a channel-wide ping.
func TestADigestEscapesTheAlertNamesItLists(t *testing.T) {
	t.Parallel()

	v := digestView()
	v.Digest.Alertnames = &domain.DigestAlertnamesView{Top: []domain.DigestAlertnameView{
		{Alertname: "<!channel> & `x`", Cases: 7, Namespaces: []string{"<@U123>"}},
	}}
	got := digestSectionText(t, renderView(t, v, domain.ModePostRoot).Payload, "digestalertnames")
	if strings.Contains(got, "<!channel>") || strings.Contains(got, "<@U123>") {
		t.Errorf("an upstream label value reached the card unescaped:\n%s", got)
	}
	if !strings.Contains(got, "`&lt;!channel&gt; &amp; 'x'`") {
		t.Errorf("the alert name was not escaped into its code span:\n%s", got)
	}
}
