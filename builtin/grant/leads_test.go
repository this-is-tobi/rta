package grant

import (
	"context"
	"maps"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/internal/agentlog"
	"github.com/this-is-tobi/rta/internal/config"
	profiles "github.com/this-is-tobi/rta/internal/profile"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// stated is what a test writes in a field of a connection of a kind, twice: two values an
// edit goes between, on keys the catalogue declares.
func stated(kind reflect.Type) (one, other any) {
	switch kind {
	case reflect.TypeFor[string]():
		return "homelab/dev", "homelab/prod"
	case reflect.TypeFor[bool]():
		return true, false
	case reflect.TypeFor[map[string]any]():
		return map[string]any{"dsn": []any{"app", "jobs"}}, map[string]any{"dsn": []any{"app"}}
	case reflect.TypeFor[map[string]string]():
		return map[string]string{"password": "kv:app"}, map[string]string{"password": "kv:root"}
	}
	return nil, nil
}

// **Every part of a connection that a grant is bound to is said where the connection is.**
// A grant holds for the connection as it is stamped (profile.ConnStamp), so an edit that
// changes the stamp and not the words is one the person is asked to agree to unseen: the
// list of what the connection may reach taken out, or the password read from another
// entry, under the same name and the same host.
//
// Over the fields the configuration has, so that one added later fails here until it is
// said.
func TestEveryPartOfAConnectionAGrantIsBoundToIsSaid(t *testing.T) {
	r := registryView{callCatalog, builtIn, noneRefused}
	says := func(c config.Connection) string { return r.connectionWords("db", "db", c) }
	fields := reflect.TypeFor[config.Connection]()
	seen := 0
	for i := range fields.NumField() {
		f := fields.Field(i)
		if !f.IsExported() {
			continue
		}
		seen++
		one, other := stated(f.Type)
		if one == nil {
			t.Errorf("config.Connection.%s is a %s: say here what one is, and in connectionWords what it says", f.Name, f.Type)
			continue
		}
		var none, was, is config.Connection
		reflect.ValueOf(&was).Elem().Field(i).Set(reflect.ValueOf(one))
		reflect.ValueOf(&is).Elem().Field(i).Set(reflect.ValueOf(other))
		for _, edit := range [][2]config.Connection{{none, was}, {was, is}} {
			if profiles.ConnStamp("db", edit[0]) == profiles.ConnStamp("db", edit[1]) {
				t.Fatalf("%s is no part of the stamp, so this test asks nothing of it", f.Name)
			}
			if says(edit[0]) == says(edit[1]) {
				t.Errorf("an edit of %s changes what a grant is bound to, and is not said: %s", f.Name, says(edit[1]))
			}
		}
	}
	if seen < 7 {
		t.Errorf("%d fields were looked at, want every one a connection has", seen)
	}
	// The build a connection is for is in its name in the file, and part of the stamp.
	if r.connectionWords("db", "db@1b6093cf90ce", config.Connection{}) == r.connectionWords("db", "db@ffffffffffff", config.Connection{}) {
		t.Error("the build the connection is for is not said")
	}
	// The same words under another key of the file are another connection.
	same := map[string]any{"dsn": "app"}
	if says(config.Connection{Set: same}) == says(config.Connection{Only: same}) {
		t.Error("where a call goes and what it is held to read the same")
	}
}

// Said as the file writes it, and a value cannot be written to read as the part after it.
func TestTheWordsOfAConnectionAreTheFilesOwn(t *testing.T) {
	r := registryView{func() []plugin.Capability {
		return []plugin.Capability{withInput(callCapability(t, "db.query"), plugin.Field{Name: "port", Type: plugin.Int, Config: "port"})}
	}, builtIn, noneRefused}
	got := r.connectionWords("db", "db@1b6093cf90ce", config.Connection{
		Kube: "homelab/data/svc/db:5432", Set: map[string]any{"dsn": "app", "port": uint64(5432)},
		Only: map[string]any{"dsn": []any{"app", "jobs"}}, Secrets: map[string]string{"password": "kv:db-app"}, TunnelTLS: true,
	})
	const want = "db@1b6093cf90ce, kube:homelab/data/svc/db:5432 dsn=app port=5432, only dsn=[app, jobs], password from kv:db-app, tunnel-tls=true"
	if got != want {
		t.Errorf("the connection reads\n%s\nwant\n%s", got, want)
	}
	if got := r.connectionWords("db", "db", config.Connection{Set: map[string]any{"dsn": "app, only dsn=[app]"}}); !strings.Contains(got, `dsn="app, only dsn=[app]"`) {
		t.Errorf("a value reads as a part of its own: %s", got)
	}
	// What is no reference may be the credential itself, typed where its name goes.
	literal := "hunter" + strconv.Itoa(2)
	if got := r.connectionWords("db", "db", config.Connection{Secrets: map[string]string{"password": literal}}); strings.Contains(got, literal) || !strings.Contains(got, "password from ***") {
		t.Errorf("a credential in the place of a reference reads %s", got)
	}
}

// sectioned is a machine whose configuration says of the s3 plugin what section holds, one
// line each, and a call for it that named no profile.
func sectioned(t *testing.T, section ...string) (config string, call agentlog.Entry) {
	t.Helper()
	configDir, _ := envSetup(t)
	config = filepath.Join(configDir, "config.yaml")
	writeSection(t, config, "s3", section...)
	return config, agentlog.Entry{Cap: "s3.get", Records: []string{"k"}, Args: map[string]any{"key": "k", "bucket": "app"}}
}

func writeSection(t *testing.T, path, ns string, section ...string) {
	t.Helper()
	body := "plugins:\n  " + ns + ":\n"
	for _, line := range section {
		body += "    " + line + "\n"
	}
	writeFile(t, path, body)
}

// **A call that names no profile goes where the plugin's section says**, which can be
// edited between the call and the grant as a profile can. It is said by the same rule, with
// what the section says now.
func TestASectionThatMovedIsSaid(t *testing.T) {
	const moved = "\nwarning: the configuration gives the call something else than when it was made: "
	t.Run("the address", func(t *testing.T) {
		config, call := sectioned(t, "address: 10.0.0.1:9", "bucket: app")
		seq := refusedCall(t, call)
		writeSection(t, config, "s3", "address: 10.9.9.9:9", "bucket: app")
		if card := cardOf(t, seq); !strings.Contains(card,
			moved+"its s3 section says address=10.9.9.9:9 bucket=app now (a server that is open goes by what it read when it started)\n") {
			t.Errorf("the question reads:\n%s", card)
		}
	})
	t.Run("a credential in it that the words keep back", func(t *testing.T) {
		config, call := sectioned(t, "address: redis://app:one@10.0.0.1:9")
		seq := refusedCall(t, call)
		writeSection(t, config, "s3", "address: redis://app:two@10.0.0.1:9")
		if card := cardOf(t, seq); !strings.Contains(card, moved+"its s3 section says address=redis://***@10.0.0.1:9 now") {
			t.Errorf("the question reads:\n%s", card)
		}
	})
	t.Run("a section that is gone", func(t *testing.T) {
		config, call := sectioned(t, "address: 10.0.0.1:9")
		seq := refusedCall(t, call)
		writeFile(t, config, "dashboard: {}\n")
		if card := cardOf(t, seq); !strings.Contains(card, moved+"it says nothing that s3.get reads now, so the call goes where the plugin goes by default") {
			t.Errorf("the question reads:\n%s", card)
		}
	})
	t.Run("a section that is not applied", func(t *testing.T) {
		config, call := sectioned(t, "address: 10.0.0.1:9")
		seq := refusedCall(t, call)
		writeSection(t, config, "s3", "adr: 10.9.9.9:9")
		if card := cardOf(t, seq); !strings.Contains(card, moved+"its s3 section is not applied now, so every call of s3 is refused") ||
			!strings.Contains(card, `reads "adr"`) {
			t.Errorf("the question reads:\n%s", card)
		}
	})
	t.Run("another plugin's", func(t *testing.T) {
		config, call := sectioned(t, "address: 10.0.0.1:9")
		seq := refusedCall(t, call)
		writeFile(t, config, "plugins:\n  s3:\n    address: 10.0.0.1:9\n  net:\n    send.wait: 9\n")
		if card := cardOf(t, seq); strings.Contains(card, "warning") {
			t.Errorf("the question reads:\n%s", card)
		}
	})
}

// A warning on every call is one nobody reads. What the agent gave itself is no concern of
// the configuration's, whatever that says of it since; what the configuration gave is.
func TestACallNoConfigurationMovedIsNotWarnedOf(t *testing.T) {
	long := strings.Repeat("x", 17000)
	const moved, unheld = "something else than when it was made", "the record does not hold what the configuration said"
	for name, tc := range map[string]struct {
		then, now []string
		wait      int
		payload   string
		older     bool
		want      string
	}{
		"nothing stated, then or now":                  {wait: 3},
		"what it states is what was there":             {then: []string{"send.wait: 9"}, now: []string{"send.wait: 9"}, wait: 9},
		"the wait it gave is another":                  {then: []string{"send.wait: 9"}, now: []string{"send.wait: 5"}, wait: 9, want: moved},
		"it gives one now":                             {now: []string{"send.wait: 5"}, wait: 3, want: moved},
		"the agent gave its own":                       {then: []string{"send.wait: 9"}, now: []string{"send.wait: 5"}, wait: 7},
		"it states since what the agent gave":          {then: []string{"send.wait: 9"}, now: []string{"send.wait: 7"}, wait: 7},
		"the agent gave what is the default since":     {then: []string{"send.wait: 9"}, wait: 3},
		"the values were left out, and it is the same": {then: []string{"send.wait: 9"}, now: []string{"send.wait: 9"}, wait: 9, payload: long},
		"the values were left out, and it is not":      {then: []string{"send.wait: 9"}, now: []string{"send.wait: 5"}, wait: 9, payload: long, want: unheld},
		"an older row that says all there is":          {wait: 3, older: true},
		"an older row, and another wait":               {now: []string{"send.wait: 5"}, wait: 3, older: true, want: unheld},
		"an older row, its values left out":            {wait: 3, payload: long, older: true, want: unheld},
	} {
		t.Run(name, func(t *testing.T) {
			configDir, _ := envSetup(t)
			path := filepath.Join(configDir, "config.yaml")
			states := func(section []string) {
				writeFile(t, path, "dashboard: {}\n")
				if section != nil {
					writeSection(t, path, "net", section...)
				}
			}
			e := agentlog.Entry{Cap: "net.send", Records: []string{"10.0.0.7"}, Args: map[string]any{"host": "10.0.0.7", "wait": tc.wait}}
			if tc.payload != "" {
				e.Args["payload"] = tc.payload
			}
			states(tc.then)
			write := refusedCall
			if tc.older {
				write = olderCall
			}
			seq := write(t, e)
			states(tc.now)
			card := cardOf(t, seq)
			if tc.want == "" && strings.Contains(card, "warning") || !strings.Contains(card, tc.want) {
				t.Errorf("want %q of the question:\n%s", tc.want, card)
			}
		})
	}
}

// Of every way that a section can be edited under a call, with one that gives an input itself or
// leaves it: one that would run otherwise now is always warned of, and one that would not is
// warned of only where the agent gave what the section stated too, which the row cannot tell from
// a value that the section gave.
//
// Fails with a value that the section states since and that the agent gave taken for the
// section's, and with any that it states taken for the agent's.
func TestAnEditIsWarnedOfWhereItMovesTheCall(t *testing.T) {
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	c := plugin.Capability{ID: "s3.get", Scope: "key", Inputs: []plugin.Field{
		{Name: "key", Type: plugin.String, Config: "key"},
		{Name: "bucket", Type: plugin.String, Config: "bucket"},
		{Name: "limit", Type: plugin.Int, Default: 1, Config: "limit"},
		{Name: "address", Type: plugin.String, Config: "address", Local: true},
	}}
	conn := config.Connection{Set: map[string]any{"address": "10.0.0.1:9"}}
	states := func(bucket, limit any) map[string]any {
		says := map[string]any{}
		if bucket != nil {
			says["bucket"] = bucket
		}
		if limit != nil {
			says["limit"] = limit
		}
		return says
	}
	buckets, limits := []any{nil, "app", "logs"}, []any{nil, 1, 2}
	var sections []map[string]any
	for _, bucket := range buckets {
		for _, limit := range limits {
			sections = append(sections, states(bucket, limit))
		}
	}
	ran := func(gave, says map[string]any) map[string]any {
		got := plugin.Resolve(c, plugin.Inputs{Caller: gave, Config: says})
		delete(got, "address")
		return got
	}
	type asked struct {
		gave, then map[string]any
		profile    string
	}
	var calls []asked
	for _, gave := range sections {
		for _, then := range sections {
			calls = append(calls, asked{gave, then, ""}, asked{gave, then, "staging"})
		}
	}
	const pin = "the connection's"
	for _, call := range calls {
		e := agentlog.Entry{Cap: c.ID, Profile: call.profile, Args: ran(call.gave, call.then)}
		e.Pin, _ = profiles.SectionStamp(c, call.then, e.Args)
		if call.profile != "" {
			e.Pin = profiles.CallStamp(pin, c, conn, call.then, e.Args)
		}
		if err := agentlog.Append(e); err != nil {
			t.Fatal(err)
		}
	}
	rows, err := agentlog.Read(len(calls))
	if err != nil || len(rows) != len(calls) {
		t.Fatalf("%d of %d rows, %v", len(rows), len(calls), err)
	}
	quiet := 0
	for i, call := range calls {
		at := config.Connection{}
		if call.profile != "" {
			at = conn
		}
		for _, now := range sections {
			_, got := ledTo(c, rows[i], at, pin, section{says: now})
			moved := !maps.Equal(ran(call.gave, call.then), ran(call.gave, now))
			stated := false
			for name, gave := range call.gave {
				stated = stated || plugin.Resolve(c, plugin.Inputs{Config: call.then})[name] == gave
			}
			switch {
			case moved && got != anotherPlace:
				t.Errorf("given %v under %v, and now %v: %d, want another place", call.gave, call.then, now, got)
			case !moved && !stated && got != samePlace:
				t.Errorf("given %v under %v, and now %v: %d, want the same place", call.gave, call.then, now, got)
			case !moved:
				quiet++
			}
		}
		if _, got := ledTo(c, rows[i], at, pin, section{held: "it reads another key"}); got != anotherPlace {
			t.Errorf("given %v under %v, and nothing applied now: %d, want another place", call.gave, call.then, got)
		}
	}
	if quiet == 0 {
		t.Error("no edit left a call where it was, so this test asks nothing of one")
	}
}

// Each input that the agent and the section may both have given is twice the stamps to try, and
// how many there are is a plugin's to declare: past the limit a call is said to have moved.
func TestWhoGaveAnInputIsAskedOfAFewAlone(t *testing.T) {
	for n, want := range map[int]since{mostEither: samePlace, mostEither + 1: anotherPlace, 40: anotherPlace} {
		t.Setenv("RTA_DATA_DIR", t.TempDir())
		c, args, says := plugin.Capability{ID: "s3.get"}, map[string]any{}, map[string]any{}
		for i := range n {
			name := "input" + strconv.Itoa(i)
			c.Inputs = append(c.Inputs, plugin.Field{Name: name, Type: plugin.String, Config: name})
			args[name], says[name] = "given", "given"
		}
		stamp, _ := profiles.SectionStamp(c, nil, args)
		if err := agentlog.Append(agentlog.Entry{Cap: c.ID, Pin: stamp, Args: args}); err != nil {
			t.Fatal(err)
		}
		rows, err := agentlog.Read(1)
		if err != nil {
			t.Fatal(err)
		}
		if _, got := ledTo(c, rows[0], config.Connection{}, "", section{says: says}); got != want {
			t.Errorf("of %d inputs: %d, want %d", n, got, want)
		}
	}
}

// A section that is not applied takes part in no call, so nothing is said to be as it was,
// of a row with a stamp or of one without.
func TestASectionThatIsNotAppliedIsNoPlaceACallLed(t *testing.T) {
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	key := plugin.Capability{ID: "kv.get", Scope: "key", Inputs: []plugin.Field{{Name: "key", Type: plugin.String, Config: "key"}}}
	was, _ := profiles.SectionStamp(key, nil, map[string]any{"key": "db"})
	for pin, want := range map[string]since{was: anotherPlace, "": unrecorded} {
		if err := agentlog.Append(agentlog.Entry{Pin: pin, Args: map[string]any{"key": "db"}}); err != nil {
			t.Fatal(err)
		}
		row, err := agentlog.Read(1)
		if err != nil {
			t.Fatal(err)
		}
		if _, got := ledTo(key, row[0], config.Connection{}, "", section{held: "it reads another key"}); got != want {
			t.Errorf("of the row stamped %q: %d, want %d", pin, got, want)
		}
	}
	// Without the key of the record nobody can tell, which is not that it moved.
	if _, got := ledTo(key, agentlog.Entry{Pin: was, Args: map[string]any{"key": "db"}}, config.Connection{}, "", section{}); got == samePlace {
		t.Error("a stamp the record's key did not make is taken for one it did")
	}
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	if _, got := ledTo(key, agentlog.Entry{Pin: was, Args: map[string]any{"key": "db"}}, config.Connection{}, "", section{}); got != unrecorded {
		t.Errorf("a row whose key cannot be read says %d, want that it does not say", got)
	}
	// What the section says of the record itself is no matter: a grant is on the record.
	if _, got := ledTo(key, agentlog.Entry{Args: map[string]any{"key": "db"}}, config.Connection{}, "", section{says: map[string]any{"key": "other"}}); got != samePlace {
		t.Errorf("a record the configuration states otherwise: %d", got)
	}
}

// Whatever holds a credential in the file, the words of a connection do not: under a name
// nobody declares, in an address whose password has a slash, inside a longer value.
//
// Fails with the words written past the one rule for what a screen may hold of a
// connection (profile.Shown).
func TestTheWordsOfAConnectionHoldNoCredential(t *testing.T) {
	r := registryView{callCatalog, builtIn, noneRefused}
	word := strings.Repeat("hunter", 2)
	got := r.connectionWords("db", "db", config.Connection{
		SSH:  "bob:" + word + "@bastion.internal:22",
		Set:  map[string]any{"dsn": "postgres://bob:s/" + word + "@db.internal/app", "pasword": word},
		Only: map[string]any{"dsn": []any{"host=db.internal password=" + word}, "pasword": []any{word}},
	})
	const want = `ssh:***@bastion.internal:22 dsn=postgres://***@db.internal/app pasword=***, only dsn=["host=db.internal password=***"], only pasword=***`
	if got != want {
		t.Errorf("the connection reads\n%s\nwant\n%s", got, want)
	}
}

// Under a profile the section still fills what the profile leaves unsaid, and not the
// address of a connection the host opens a forward for, which is the forward's own end.
func TestTheSectionBesideAProfileIsSaidWithIt(t *testing.T) {
	configDir, _ := envSetup(t)
	writeFile(t, filepath.Join(configDir, "config.yaml"), "plugins:\n  s3: {address: 10.9.9.9:9, bucket: payroll}\n"+
		"profiles:\n  staging:\n    plugins:\n      s3:\n        set: {address: 10.0.0.1:9}\n")
	v, err := allowFrom(req(map[string]any{"from": refusedCall(t, agentlog.Entry{Cap: "s3.get", Records: []string{"k"}, Profile: "staging"})}))
	if err != nil {
		t.Fatal(err)
	}
	if body := v.(view.Text).Body; !strings.Contains(body, "staging is address=10.0.0.1:9, and the s3 section beside it says bucket=payroll\n") {
		t.Errorf("the receipt reads:\n%s", body)
	}
	r := registryView{catalog: callCatalog, artifact: builtIn, refused: noneRefused}
	forwarded := config.Connection{Kube: "homelab/data/svc/minio:9000"}
	s3 := callCapability(t, "s3.get")
	if got := r.besideProfile(s3, forwarded, r.sectionFor(s3)); got != ", and the s3 section beside it says bucket=payroll" {
		t.Errorf("beside a forward: %q", got)
	}
}

// What the connection leaves unsaid is the section's to say, and an edit there sends the
// same call elsewhere under a pin that did not move.
//
// Fails with the row stamped by the connection alone, and with an edit warned of that takes
// no part in such a call.
func TestTheSectionBesideAProfileThatMovedIsSaid(t *testing.T) {
	const where = "address=10.0.0.1:9"
	configured := func(section, connection string) string {
		return "plugins:\n  s3: {" + section + "}\nprofiles:\n  staging:\n    plugins:\n      s3:\n        set: {" + connection + "}\n"
	}
	const elsewhere = "\nwarning: staging leads somewhere else than when the call was made: staging is "
	const onlyTheConnection = "\nwarning: the record does not hold where staging led when the call was made: staging is "
	for name, tc := range map[string]struct {
		then, now string
		older     bool
		want      string
	}{
		"nothing was written": {configured("bucket: app", "address: 10.0.0.1:9"), configured("bucket: app", "address: 10.0.0.1:9"), false, ""},
		"nothing was, of a section this call reads nothing of": {configured("limit: 5", "address: 10.0.0.1:9"), configured("limit: 5", "address: 10.0.0.1:9"), false, ""},
		"what another capability reads":                        {configured("bucket: app", "address: 10.0.0.1:9"), configured("bucket: app, limit: 5", "address: 10.0.0.1:9"), false, ""},
		"the bucket beside it": {configured("bucket: app", "address: 10.0.0.1:9"), configured("bucket: payroll", "address: 10.0.0.1:9"), false,
			elsewhere + where + ", and the s3 section beside it says bucket=payroll now\n"},
		"one that said nothing": {configured("", "address: 10.0.0.1:9"), configured("bucket: payroll", "address: 10.0.0.1:9"), false,
			elsewhere + where + ", and the s3 section beside it says bucket=payroll now\n"},
		"one that says nothing now": {configured("bucket: app", "address: 10.0.0.1:9"), configured("", "address: 10.0.0.1:9"), false,
			elsewhere + where + " now\n"},
		"what the connection says itself": {configured("bucket: app, address: 10.1.1.1:9", "address: 10.0.0.1:9"), configured("bucket: app, address: 10.9.9.9:9", "address: 10.0.0.1:9"), false, ""},
		"one that is not applied": {configured("bucket: app", "address: 10.0.0.1:9"), configured("bukket: app", "address: 10.0.0.1:9"), false,
			elsewhere + where + ", and the s3 section beside it is not applied"},
		"one that said nothing, and is not applied now": {configured("", "address: 10.0.0.1:9"), configured("bukket: app", "address: 10.0.0.1:9"), false,
			elsewhere + where + ", and the s3 section beside it is not applied"},
		"a row with the stamp of the connection alone": {configured("bucket: app", "address: 10.0.0.1:9"), configured("bucket: app", "address: 10.0.0.1:9"), true,
			onlyTheConnection + where + ", and the s3 section beside it says bucket=app now\n"},
		"such a row, and nothing beside it": {configured("", "address: 10.0.0.1:9"), configured("", "address: 10.0.0.1:9"), true, ""},
		"such a row, and the connection moved": {configured("", "address: 10.0.0.1:9"), configured("", "address: 10.9.9.9:9"), true,
			elsewhere + "address=10.9.9.9:9 now\n"},
	} {
		t.Run(name, func(t *testing.T) {
			configDir, _ := envSetup(t)
			path := filepath.Join(configDir, "config.yaml")
			writeFile(t, path, tc.then)
			call := agentlog.Entry{Cap: "s3.get", Records: []string{"k"}, Profile: "staging"}
			if tc.older {
				cfg, err := config.Load()
				if err != nil {
					t.Fatal(err)
				}
				call.Pin = profiles.ConnStampFor(cfg, "staging", "s3")
			}
			seq := refusedCall(t, call)
			writeFile(t, path, tc.now)
			card := cardOf(t, seq)
			if tc.want == "" && strings.Contains(card, "warning") || !strings.Contains(card, tc.want) {
				t.Errorf("want %q of the question:\n%s", tc.want, card)
			}
		})
	}
}

// A section edited under the open form is a change to what was shown, as an edit of a
// profile is.
func TestASectionEditedUnderTheFormIssuesNothing(t *testing.T) {
	config, call := sectioned(t, "address: 10.0.0.1:9")
	seq := refusedCall(t, call)
	shown := func() string {
		t.Helper()
		m, verr := Missing(plugin.SurfaceTUI, callCatalog, builtIn, noneRefused, int64(seq), "")
		if verr != nil {
			t.Fatal(verr)
		}
		return m.Shown()
	}
	was := shown()
	writeSection(t, config, "s3", "address: 10.9.9.9:9")
	fromForm := func(shown string) plugin.Request {
		return plugin.NewRequest(map[string]any{"from": seq, ShownInput: shown}, false, false).WithSurface(plugin.SurfaceTUI)
	}
	if verr := refusedFrom(t, fromForm(was)); verr.Code != "grant.from.changed" {
		t.Errorf("refused with %+v", *verr)
	}
	if _, err := runApprove(context.Background(), fromForm(shown()), callCatalog, builtIn, noneRefused); err != nil {
		t.Errorf("what it says now, once it is shown: %v", err)
	}
}
