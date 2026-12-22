package yamlguard

import "testing"

// A file rta reads before trusting it: the anchor check must answer the same
// way twice and never panic, whatever the bytes — it runs before the decoder
// that would otherwise expand a billion-laughs document. What it reads it reads
// for what text of that size should cost, and as the parser does by itself. That
// is asked of a short text alone: the parser has no such bound.
func FuzzParse(f *testing.F) {
	for _, seed := range []string{
		"a: 1\n", "a: &x 1\nb: *x\n", "a: &x [*x]\n", "- &a [&b [&c [1]]]\n", "", "{", "\xff",
		"a: !!binary |\n  AAAA\n", "? a\n: [b, {c: d}]\n", "- - !t &x\n  - '['\n", "---\n...\n%YAML 1.2\n---\n", "[[[", "-\na:\n-\na:\n",
		"& :", "{a, b: , !!int, *x}", "a:\nb: # c\n!!map c: &x\n", "%TAG !! !x\n---\n[!!int, !!int\n",
		"? *\r? 0", "q:\n &|\nz:\ny:", "p:\nq:\n*|\n:", "q:\n0: {7:\n-\n0:\n}\ny:", "o:\n  2: !\nb:\n4: !!seq\n  5:\n7:", "a: !!str &x\n  v\nb: 1\nc: 2\n", "a: |0001\n x\n",
	} {
		f.Add([]byte(seed))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		var first error
		size := len(data)
		if got := allocated(func() { first = refuse(data) }); got > uint64(64<<20+4096*size) {
			t.Fatalf("%d MiB to judge %d bytes", got>>20, size)
		}
		second := refuse(data)
		if (first == nil) != (second == nil) {
			t.Fatalf("Parse answered %v then %v for the same bytes", first, second)
		}
		if size > 4<<10 {
			return
		}
		if how, _ := unlike(string(data)); how != "" {
			t.Fatal(how)
		}
	})
}
