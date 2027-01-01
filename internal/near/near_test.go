package near

import "testing"

func TestWordNamesTheKeyATypoWasMeantFor(t *testing.T) {
	keys := []string{"output", "dashboard", "plugins", "profiles", "theme", "roles"}
	for _, c := range []struct{ typed, want string }{
		{"oputput", "output"},
		{"outpt", "output"},
		{"ouptut", "output"},
		{"plugin", "plugins"},
		{"dash", "dashboard"},
		{"them", "theme"},
		{"role", "roles"},
		{"OUTPUT", "output"},
		{"zzz", ""},
		{"out", "output"},
		{"x", ""},
	} {
		if got := Word(c.typed, keys); got != c.want {
			t.Errorf("Word(%q) = %q, want %q", c.typed, got, c.want)
		}
	}
}

// The tie goes to the first candidate, so a caller's order is its answer.
func TestWordPrefersTheFirstOfEquallyNearCandidates(t *testing.T) {
	if got := Word("cat", []string{"cut", "cap"}); got != "cut" {
		t.Errorf("got %q", got)
	}
	if got := Word("cat", []string{"cap", "cut"}); got != "cap" {
		t.Errorf("got %q", got)
	}
}

func TestWordPrefersTheNearestOverTheFirst(t *testing.T) {
	if got := Word("hiden", []string{"hiding", "hidden"}); got != "hidden" {
		t.Errorf("got %q", got)
	}
}

func TestDistanceCountsASwapOfNeighboursAsOneEdit(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want int
	}{{"lsit", "list", 1}, {"abc", "abc", 0}, {"", "ab", 2}, {"colums", "columns", 1}} {
		if got := Distance(c.a, c.b); got != c.want {
			t.Errorf("Distance(%q, %q) = %d, want %d", c.a, c.b, got, c.want)
		}
	}
}

// A key a plugin spells once per capability is found by its last part, every
// spelling of it.
func TestQualifiedFindsTheDottedKeysAWordEnds(t *testing.T) {
	keys := []string{"algo", "tree.depth", "tree.limit", "usage.depth", "usage.limit", "limit.max", "a.b.limit", "x.limit"}
	got := Qualified("limit", keys)
	want := []string{"tree.limit", "usage.limit", "a.b.limit", "x.limit"}
	if len(got) != len(want) {
		t.Fatalf("Qualified = %v, want %v (every one, and a word that only begins a key is not one)", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("Qualified[%d] = %q, want %q", i, got[i], want[i])
		}
	}
	if got := Qualified("algo", keys); got != nil {
		t.Errorf("an undotted key is no qualification of itself: %v", got)
	}
	if got := Qualified("LIMIT", keys[:3]); len(got) != 1 {
		t.Errorf("the case of the word is not held against it: %v", got)
	}
}

// A letter in the place of another makes a word of a word when there are few of them,
// and says nothing about what was meant. The letters that were meant, with one too
// many, one missing or two swapped, still do.
func TestAnotherWordIsAShortOneWithALetterChanged(t *testing.T) {
	for _, c := range []struct {
		typed, name string
		want        bool
	}{
		{"nope", "note", true}, {"CART", "cert", true}, {"nst", "net", true},
		{"gte", "get", false}, {"kvv", "kv", false}, {"nte", "note", false}, {"note", "note", false},
		{"vaurt", "vault", false},
	} {
		if got := AnotherWord(c.typed, c.name); got != c.want {
			t.Errorf("AnotherWord(%q, %q) = %v, want %v", c.typed, c.name, got, c.want)
		}
	}
}

func TestAskedNamesEveryGuessBare(t *testing.T) {
	for want, guesses := range map[string][]string{
		"did you mean output?":           {"output"},
		"did you mean kv.get or kv.set?": {"kv.get", "kv.set"},
	} {
		if got := Asked(guesses...); got != want {
			t.Errorf("Asked(%q) = %q, want %q", guesses, got, want)
		}
	}
}

// A letter in the place of another, and not one that was dropped, added or swapped.
func TestReplacedIsOneLetterInThePlaceOfAnother(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{{"mssql", "mysql", true}, {"K3s", "k8s", true}, {"fault", "vault", true}, {"vautl", "vault", false},
		{"valt", "vault", false}, {"vault", "vault", false}, {"radis", "redos", false}} {
		if got := Replaced(c.a, c.b); got != c.want {
			t.Errorf("Replaced(%q, %q) = %v, want %v", c.a, c.b, got, c.want)
		}
	}
}
