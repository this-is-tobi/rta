package match

import (
	"slices"
	"strings"
	"testing"
)

// The slice of the catalogue the search complaints came from, with the
// summaries as they are written there.
var catalogue = []Item{
	{ID: "cert.expiry", Summary: "Check certificate expiry for one or more hosts", Keywords: []string{"ssl", "tls"}},
	{ID: "fs.usage", Summary: "Show what is using space under a path, biggest first"},
	{ID: "kv.env", Summary: "Print stored values as shell exports", Keywords: []string{"secret"}},
	{ID: "kv.get", Summary: "Read a stored value", Keywords: []string{"secret"}},
	{ID: "net.hosts.list", Summary: "List the hosts file entries"},
	{ID: "net.port", Summary: "TCP connect-scan ports on a host"},
	{ID: "net.ping", Summary: "Ping a host and report latency statistics"},
	{ID: "note.add", Summary: "Add a note", Keywords: []string{"todo"}},
	{ID: "note.done", Summary: "Check a note off", Keywords: []string{"todo"}},
	{ID: "sys.cpu", Summary: "Show CPU model, core count and current usage"},
	{ID: "sys.disk", Summary: "Show disk usage per mounted filesystem"},
	{ID: "sys.ps", Summary: "List top processes by CPU or memory"},
	{ID: "pkg.self-update", Summary: "Update rta itself"},
}

func ids(items []Item, results []Result) []string {
	out := make([]string, len(results))
	for i, r := range results {
		out[i] = items[r.Index].ID
	}
	return out
}

func TestAWordThatIsALeafOutranksAWordInSomeSummary(t *testing.T) {
	got := ids(catalogue, Find("ps", catalogue))
	if len(got) == 0 || got[0] != "sys.ps" {
		t.Errorf("ps finds %v, want sys.ps first", got)
	}
}

// `ports` ranked kv.env first because its summary says "exports"; the
// capability that scans ports was below it.
func TestAWordFoundInsideAnotherIsNotWhatLeadsTheResults(t *testing.T) {
	got := ids(catalogue, Find("ports", catalogue))
	if len(got) == 0 || got[0] != "net.port" {
		t.Fatalf("ports finds %v, want net.port first", got)
	}
	if i := slices.Index(got, "kv.env"); i >= 0 && i < slices.Index(got, "net.port") {
		t.Errorf("kv.env (exports) is above net.port in %v", got)
	}
}

// A few letters are inside a great many words, and somebody who types them means a
// word: `tar` found everything that starts something, and `dns` typed for a name
// whose summary says so was one of a page of them. Where a word begins with them
// they are the start of typing it, however few they are, and five letters are a
// fragment of something in particular.
func TestAShortWordInsideAnotherIsNoHit(t *testing.T) {
	items := []Item{
		{ID: "svc.restart", Summary: "Bring a service back"},
		{ID: "arc.unpack", Summary: "Unpack an archive", Keywords: []string{"tarball"}},
		{ID: "svc.up", Summary: "Start a service"},
		{ID: "sum.digest", Summary: "Say what a file hashes to"},
		{ID: "key.show", Summary: "Show a key", Keywords: []string{"prodigal"}},
	}
	for query, want := range map[string][]string{
		"tar":     {"arc.unpack"},
		"dig":     {"sum.digest"},
		"tart":    nil,
		"start":   {"svc.up", "svc.restart"},
		"estar":   {"svc.restart"},
		"odiga":   {"key.show"},
		"tar svc": nil,
	} {
		if got := ids(items, Find(query, items)); !slices.Equal(got, want) && len(got)+len(want) > 0 {
			t.Errorf("%q finds %v, want %v", query, got, want)
		}
	}
	// Letters and not bytes: a word of four is short in any alphabet.
	accented := []Item{{ID: "note.show", Summary: "Le préféré"}}
	if got := Find("féré", accented); len(got) != 0 {
		t.Errorf("a word of four letters inside another found %v", ids(accented, got))
	}
}

func TestEveryWordOfAQueryHasToFindSomething(t *testing.T) {
	got := ids(catalogue, Find("hosts list", catalogue))
	if !slices.Equal(got, []string{"net.hosts.list"}) {
		t.Errorf("hosts list finds %v, want only net.hosts.list", got)
	}
	if got := Find("hosts nonsense", catalogue); len(got) != 0 {
		t.Errorf("a word nothing has still found %v", ids(catalogue, got))
	}
}

func TestKeywordsFindWhatTheIDAndSummaryDoNotSay(t *testing.T) {
	for query, want := range map[string]string{
		"todo": "note.add", "ssl": "cert.expiry", "secret": "kv.env",
	} {
		got := ids(catalogue, Find(query, catalogue))
		if !slices.Contains(got, want) {
			t.Errorf("%s finds %v, want %s among them", query, got, want)
		}
	}
}

func TestHyphensDotsAndSpacesAreTheSameSeparator(t *testing.T) {
	for _, q := range []string{"self-update", "self update", "pkg.self-update", "PKG self_update"} {
		got := ids(catalogue, Find(q, catalogue))
		if len(got) == 0 || got[0] != "pkg.self-update" {
			t.Errorf("%q finds %v, want pkg.self-update first", q, got)
		}
	}
}

func TestAPluralFindsTheSingular(t *testing.T) {
	got := ids(catalogue, Find("notes", catalogue))
	if len(got) < 2 || got[0] != "note.add" {
		t.Errorf("notes finds %v, want the note capabilities", got)
	}
	if got := Find("ps", []Item{{ID: "a.p", Summary: "x"}}); len(got) != 0 {
		t.Errorf("a short word lost its s and found %v", got)
	}
}

// The plural in a sentence does not hide the singular in the name.
func TestAPluralIsFoundInTheBetterOfItsTwoPlaces(t *testing.T) {
	items := []Item{
		{ID: "net.listen", Summary: "What this machine listens on", Keywords: []string{"port"}},
		{ID: "net.port", Summary: "Scan the ports of a host"},
		{ID: "kv.env", Summary: "Print values as shell exports"},
	}
	if got := ids(items, Find("ports", items)); !slices.Equal(got, []string{"net.port", "net.listen", "kv.env"}) {
		t.Errorf("ports finds %v, want net.port first", got)
	}
}

func TestADottedQueryIsAPlaceInTheTree(t *testing.T) {
	got := ids(catalogue, Find("net.hosts.l", catalogue))
	if len(got) == 0 || got[0] != "net.hosts.list" {
		t.Errorf("net.hosts.l finds %v, want net.hosts.list first", got)
	}
}

func TestNothingIsFoundByNothing(t *testing.T) {
	for _, q := range []string{"", "   ", "...", "-"} {
		if got := Find(q, catalogue); got != nil {
			t.Errorf("%q found %v", q, got)
		}
		if got := Nearest(q, catalogue); got != nil {
			t.Errorf("%q is near %v", q, got)
		}
	}
}

func TestEqualScoresKeepTheOrderTheyWereGivenIn(t *testing.T) {
	got := ids(catalogue, Find("kv", catalogue))
	if !slices.Equal(got, []string{"kv.env", "kv.get"}) {
		t.Errorf("kv finds %v, want them in catalogue order", got)
	}
}

func TestNearestAnswersWhatFindCannot(t *testing.T) {
	for query, want := range map[string]string{
		"disk space": "sys.disk",
		"sys.cpuu":   "sys.cpu",
		"proceses":   "sys.ps",
		"pings":      "net.ping",
		"cert.expir": "cert.expiry",
		"kvv":        "kv.get",
	} {
		got := ids(catalogue, Nearest(query, catalogue))
		if len(got) == 0 {
			t.Errorf("%q is near nothing, want %s", query, want)
			continue
		}
		if !slices.Contains(got[:min(3, len(got))], want) {
			t.Errorf("%q is nearest %v, want %s in the first three", query, got, want)
		}
	}
}

func TestNearestPrefersTheItemMoreOfTheWordsFind(t *testing.T) {
	got := ids(catalogue, Nearest("disk space", catalogue))
	if len(got) < 2 || got[0] != "sys.disk" || !slices.Contains(got, "fs.usage") {
		t.Errorf("disk space is near %v, want sys.disk then fs.usage", got)
	}
}

func TestDistanceCountsASwapAsOneEdit(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want int
	}{{"list", "lsit", 1}, {"cpu", "cpuu", 1}, {"revoke", "reovke", 1}, {"abc", "abc", 0}, {"abc", "xyz", 3}} {
		if got := Distance(c.a, c.b); got != c.want {
			t.Errorf("Distance(%q, %q) = %d, want %d", c.a, c.b, got, c.want)
		}
	}
}

func BenchmarkFindOverACatalogue(b *testing.B) {
	items := make([]Item, 0, 400)
	for range 30 {
		items = append(items, catalogue...)
	}
	for b.Loop() {
		Find("disk usage", items)
	}
}

// The two floors are what the hint for an unknown command trusts. A whole name
// clears Whole and a word inside a summary does not; a typo clears Likely and a
// fragment inside another word does not.
func TestTheFloorsSeparateANameFromAMention(t *testing.T) {
	if r := Find("ps", catalogue); len(r) == 0 || r[0].Score < Whole {
		t.Errorf("a leaf scored %v, below Whole (%d)", r, Whole)
	}
	for _, r := range Find("hosts", []Item{{ID: "net.port", Summary: "TCP connect-scan ports on a host"}}) {
		if r.Score >= Whole {
			t.Errorf("a word in a summary scored %d, at or above Whole (%d)", r.Score, Whole)
		}
	}
	if r := Nearest("cpuu", catalogue); len(r) == 0 || r[0].Score < Likely {
		t.Errorf("a typo of a leaf scored %v, below Likely (%d)", r, Likely)
	}
	for _, r := range Nearest("ports", []Item{{ID: "kv.env", Summary: "Print stored values as shell exports"}}) {
		if r.Score >= Likely {
			t.Errorf("a fragment inside a word scored %d, at or above Likely (%d)", r.Score, Likely)
		}
	}
}

// A word that only begins like a name is another word: `postgres` is no slip
// of `post`, and `login` is none of `log`, so neither is offered the shorter
// one. One letter more, or two on a word that takes a plural, still is.
func TestAWordThatOnlyBeginsLikeANameIsNotATypoOfIt(t *testing.T) {
	items := []Item{{ID: "http.post"}, {ID: "agent.log"}, {ID: "sys.process"}}
	for _, query := range []string{"postgres", "login", "posting"} {
		for _, r := range Nearest(query, items) {
			if r.Score >= Likely {
				t.Errorf("%q is taken for %s (score %d, Likely is %d)", query, items[r.Index].ID, r.Score, Likely)
			}
		}
	}
	for query, want := range map[string]string{"posts": "http.post", "logs": "agent.log", "processes": "sys.process"} {
		got := ids(items, Nearest(query, items))
		if len(got) == 0 || got[0] != want {
			t.Errorf("%q is nearest %v, want %s", query, got, want)
		}
	}
}

// `backup` begins with `back`, which is a word of "Trace one dependency back to
// what pulled it in" and of "Take an agent's access back": two letters more is
// the plural -es or it is another word, and `rta explain backup` offered both
// capabilities after the one that is the backup.
func TestATailThatIsNotAPluralIsAnotherWord(t *testing.T) {
	items := []Item{{ID: "audit.why", Summary: "Trace one dependency back to what pulled it in"}, {ID: "keys.backup"}}
	got := ids(items, Nearest("backup", items))
	for _, id := range got {
		if id == "audit.why" {
			t.Errorf("backup is near %v, which takes a word of a summary it only begins like", got)
		}
	}
}

// A title is the name a person calls a thing, so it finds it: above a word of a
// summary and a keyword, and below the ID's own segments, so an ID typed whole
// still comes first whatever another item is titled.
func TestATitleFindsAnItemAndAnExactIDStillComesFirst(t *testing.T) {
	items := []Item{
		{ID: "net.resolver.list", Summary: "Show the system resolver"},
		{ID: "cache.list", Summary: "List entries", Keywords: []string{"system"}},
		{ID: "sys.overview", Summary: "One-screen host health", Title: "System"},
		{ID: "evil.thing.get", Summary: "A thing", Title: "sys overview"},
	}
	if got := ids(items, Find("system", items)); len(got) == 0 || got[0] != "sys.overview" {
		t.Errorf("system finds %v, want sys.overview first", got)
	}
	if got := ids(items, Find("syst", items)); len(got) == 0 || got[0] != "sys.overview" {
		t.Errorf("syst finds %v, want sys.overview first", got)
	}
	if got := ids(items, Find("sys.overview", items)); len(got) == 0 || got[0] != "sys.overview" {
		t.Errorf("sys.overview finds %v, want itself first", got)
	}
	segments := []Item{
		{ID: "demo.thing.get", Summary: "A thing", Title: "Grants"},
		{ID: "grant.list", Summary: "List grants"},
	}
	if got := ids(segments, Find("grant", segments)); len(got) == 0 || got[0] != "grant.list" {
		t.Errorf("grant finds %v, want the ID's own segment first", got)
	}
}

// A search that found nothing lists what a word of four letters may be a slip of, and a
// question asks only about a slip that leaves no other word: `nope` is not note.
func TestAQuestionIsAskedOfFewerWordsThanASearchLists(t *testing.T) {
	items := []Item{{ID: "cert.pem", Summary: "Print it"}, {ID: "note.add", Summary: "Write one down"}, {ID: "kv.get", Summary: "Read it"}}
	for _, c := range []struct{ typed, listed, asked string }{
		{"cett", "cert.pem", ""},
		{"nope", "note.add", ""},
		{"gte", "kv.get", "kv.get"},
		{"certt", "cert.pem", "cert.pem"},
	} {
		if got := strings.Join(ids(items, Nearest(c.typed, items)), " "); got != c.listed {
			t.Errorf("a search for %q lists %q, want %q", c.typed, got, c.listed)
		}
		if got := strings.Join(ids(items, Meant(c.typed, items)), " "); got != c.asked {
			t.Errorf("%q is asked about %q, want %q", c.typed, got, c.asked)
		}
	}
}

// A name that is nearly one there is, is that one, and a name that went is answered by the
// words it shares with what does its work now: `event` is as many letters from `deployment`
// as a long name forgives, and says nothing of one.
func TestAnOfferIsTheNameASlipAwayAndOtherwiseWhatTheWordsFind(t *testing.T) {
	items := []Item{
		{ID: "agent"},
		{ID: "agent.log", Summary: "What agents called"},
		{ID: "agent.session.call", Summary: "One call of a session"},
		{ID: "agent.session.list", Summary: "The sessions there were"},
		{ID: "agent.session.show", Summary: "One session"},
		{ID: "agent.show", Summary: "One agent"},
		{ID: "kube.event.list", Summary: "What the cluster said lately"},
		{ID: "kube.workload.list", Summary: "Deployments, StatefulSets and Jobs, and what is ready"},
		{ID: "kv.get", Summary: "Read a stored value"},
		{ID: "note"},
	}
	for typed, want := range map[string]string{
		"kube.deployment.list": "kube.workload.list",
		"agent.session.lixt":   "agent.session.list",
		"aagent.show":          "agent.show",
		"agent.lg":             "agent.log",
		"agentlog":             "agent.log",
		"kv_get":               "kv.get",
		"kv.gte":               "kv.get",
		"Kv.Gett":              "kv.get",
		"noet":                 "note",
		"zzzzzzzz":             "",
		"":                     "",
	} {
		got := ""
		if at := Offer(typed, items, 1); len(at) > 0 {
			got = items[at[0]].ID
		}
		if got != want {
			t.Errorf("%q is offered %q, want %q", typed, got, want)
		}
	}
	if at := Offer("agent.session", items, 2); len(at) != 2 {
		t.Errorf("two were asked for and %d came", len(at))
	}
}
