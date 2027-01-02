//go:build !race

// One goroutine reads a hundred megabytes here: the race detector finds nothing in that,
// and takes fifteen times as long to say so.

package hook

import (
	"runtime"
	"strings"
	"testing"
	"time"
)

// Somebody's session waits for the hook, and an agent chooses what it reads:
// a command of a megabyte costs what the bound allows and no more, however it
// is made.
//
// Its words are read from where a cd left, which may be as long a path as there
// are, for each of them: that is bounded too, and past it the command is said
// to be read in part.
func TestAMegabyteCommandCostsABoundedAmount(t *testing.T) {
	const most = 96 << 20
	took, all := map[string]time.Duration{}, time.Duration(0)
	deep := "cd /" + strings.Repeat("a/", longestPath/2-1) + "\n"
	shapes := map[string]struct{ before, unit, after string }{
		"a line of words":        {"", "word ", ""},
		"many commands":          {"", "git push --force\n", ""},
		"one path":               {"", "a/", ""},
		"substitutions":          {"", "$(cat ~/x) ", ""},
		"parentheses":            {"", "((", ""},
		"ends of no parenthesis": {"", "){", ""},
		"defaults never closed":  {"", "\"${X:-", ""},
		"files removed":          {"", "rm -rf ~/a b\n", ""},
		"credentials":            {"", "--token abc ", ""},
		"assignments":            {"", "A_TOKEN=abc ", ""},
		"directories":            {"", "cd a\n", ""},
		"here-documents":         {"", "cat <<A\nA\n", ""},
		"a body's expansion":     {"cat <<EOF\n", "$(a) ", "\nEOF\n"},
		"a body's joined lines":  {"cat <<EOF\n", "a\\\n", "\nEOF\n"},
		"code":                   {"python3 <<EOF\n", "a='b'\n", "\nEOF\n"},
		"code with a quote":      {"node <<'EOF'\n", "`'\"", "\nEOF\n"},
		"indexes":                {"", "a[1]=b ", ""},
		"deep words":             {deep, "cat a a a a a a a a a a a a a\n", ""},
		"deep words named twice": {deep, "cat =@ =@ =@ =@ =@ =@ =@ =@\n", ""},
		"deep files removed":     {deep, "rm -rf a a a a a a a a\n", ""},
		"deep files written":     {deep, ">a ", ""},
		"deep files read":        {deep, "<a ", ""},
		"what ssh is fed":        {deep + "ssh h <<EOF\n", "a\n", "\nEOF\n"},
		"what fills a script in": {"ssh h <<EOF\n", "# $(a) '`b` c'\n'$(d)' ", "\nEOF\n"},
		"what find runs":         {"", "find a b c d \\( -name a -o -name b \\) -exec rm {}a {}b \\;\n", ""},
		"one long find":          {"find a b c d \\( -name a -o -name b \\) -exec rm ", "{} ", ""},
		"finds of a long name":   {"", "find " + strings.Repeat("z/", 1500) + " -exec cat " + strings.Repeat("{} ", 50) + "\\;\n", ""},
		"a find of a long name":  {"find " + strings.Repeat("a", 1<<14) + " -exec echo ", "x{} ", ""},
		"texts env splits":       {"", "env -S 'a b' c\n", ""},
		"a text env splits":      {"env -S '", "a ", "'"},
		"containers":             {"", "docker exec c sh -c a\n", ""},
		"containers in others":   {"", "docker exec c ", "a"},
		"ssh through others":     {"", "ssh h ", "a <<< b"},
		"aliases":                {"alias ", "a='b c' ", ""},
		"groups":                 {"", "{ ", ""},
		"groups ended early":     {strings.Repeat("{ ", shellBytes/4), "a } ", ""},
		"groups with other ends": {strings.Repeat("{ ", shellBytes/4), "fi ", ""},
		"tests with no then":     {"", "if [[ a ]] ", "b"},
		"loops with no do":       {"", "for x (a b) c $x;", ""},
		"loops of many names":    {"", "for " + strings.Repeat("x ", shellWords/2) + "(" + strings.Repeat("1 ", shellWords/2-2) + ") a;", ""},
		"patterns of a loop":     {"for x (", "(a|b", ") c $x"},
		"what is repeated":       {"", "repeat 3 ", "a"},
		"loops of shells":        {"", "while a; do bash; done;", ""},
		"pipes to shells":        {"", "echo 'a b' | bash\n", ""},
		"a pipe to many shells":  {"echo '" + strings.Repeat("a ", 1<<15) + "' | { ", "bash;", ""},
		"a long pipe":            {"", "cat|", ""},
		"texts printed":          {"", "printf '" + strings.Repeat("a;", 256) + "%s' " + strings.Repeat("a ", 256) + "| bash\n", ""},
		"variables printed":      {"", "printf '" + strings.Repeat("$X", 250) + "%s' " + strings.Repeat("a ", 250) + "| sh\n", ""},
		"names xargs gives":      {"", "find a b c d -name a -o -name b | xargs -I% rm %a %b\n", ""},
		"words xargs gives":      {"echo " + strings.Repeat("a ", shellWords) + "| { ", "xargs cat;", ""},
		"xargs in each other": {"", "echo '" + strings.Repeat("a\n", foundNames) + "' | xargs -I1 sh -c \"echo '" + strings.Repeat("b\n", foundNames) +
			"' | xargs -I2 sh -c 'echo 1 2 " + strings.Repeat("c", 1024) + "'\"\n", ""},
		"xargs of one long text": {"printf '%s\\n' a b c d e f g h | xargs -I% sh -c '", "a ", "'"},
		"filled in programs":     {"sh -c \"", "$X; ", "\""},
		"files made":             {"", "bash <(a) ", ""},
		"set-ups in each other":  {"", "$(ssh-agent;", ""},
		"code filled in":         {"python3 -c \"", "$X", "\""},
		"finds in each other":    {"", "find a b c d \\( -name a -o -name b \\) -exec ", "rm {}"},
		"finds by a pattern":     {"", "find . -name 'id_*' -exec cat {} \\;\n", ""},
		"a find of patterns":     {"find . ", "-name 'id_*' ", "-exec cat {} \\;"},
		"a find by a long name":  {"find . -name 'id_", "*a?[b]", "' -exec cat {} \\;"},
		"words of braces":        {"", "a {b,c}{d,e}\n", ""},
		"small braces":           {"", "{a,} ", ""},
		"a long word of braces":  {"", "{a,b}", ""},
		"braces without end":     {"", "echo {1..999999999}{a..z}\n", ""},
		"braces in each other":   {"", "{a,", ""},
		"braces with nothing in": {"", strings.Repeat("{,}", 1024) + "\n", ""},
		"braces of a long text":  {"", strings.Repeat("{a,}", 512) + strings.Repeat("b", 4096) + "\n", ""},
		"values of variables":    {"X='a b'\n", "cat $X\n", ""},
		"values made of others":  {"X=a\n", "X=$X$X\n", ""},
		"values of a loop":       {"for x in a b c d e f g h; do\n", "cat $x\n", "done"},
		"loops in a loop":        {"", "for x in a b; do $x;", ""},
		"a command read again":   {"for x in a b c d e f g h; do echo $x ", "$(a) ", "; done"},
		"commands read again":    {"for x in a b c d e f g h; do\n", "cat $x $((((((((1 \n", "done"},
		"ways to read a command": {"for x in " + many + "; do for y in a b c d e f g h; do\n", "rm -rf $x $y\n", "done; done"},
		"ways to read one":       {"for x in " + many + "; do for y in a b c d e f g h; do echo $x $y ", "$(a) ", "; done; done"},
		"values given later":     {"while a; do\n", "X=a; b $X\n", "done"},
		"values a file gives":    {"while a; do\n", ". a; X=a; b $X\n", "done"},
		"commands of code":       {"python3 <<'E'\n", "subprocess.run(['git','push'])\n", "\nE\n"},
		"calls in each other":    {"python3 <<'E'\n", "subprocess.run(", "\nE\n"},
		"lists in each other":    {"python3 <<'E'\n", "subprocess.run([", "\nE\n"},
		"a long list of code's":  {"python3 <<'E'\nsubprocess.run([", "'a',", "])\nE\n"},
		"imports of code":        {"python3 <<'E'\n", "import os as a;", "\nE\n"},
		"names that code takes":  {"python3 <<'E'\nfrom os import (", "system as a,", "\nE\n"},
		"imports in each other":  {"python3 <<'E'\n", "from os import(", "\nE\n"},
		"stars of code":          {"python3 <<'E'\n", "from os import*;a();", "\nE\n"},
		"modules used at once":   {"python3 <<'E'\n", "__import__(", "\nE\n"},
		"options of a call":      {"python3 <<'E'\n", "subprocess.run({", "\nE\n"},
		"choices of code":        {"perl <<'E'\nsystem('a'", "?\\`", ")\nE\n"},
		"patterns of code":       {"node <<'E'\n", "(/[", "\nE\n"},
		"strings in each other":  {"node <<'E'\n`", "${", "`\nE\n"},
		"strings filled in":      {"python3 <<'E'\n", "f'{f\"{a}\"}';", "\nE\n"},
		"places in strings":      {"python3 <<'E'\nos.system('", "%s", "' % a)\nE\n"},
		"what code puts in":      {"python3 <<'E'\n", "os.system('a' + a)\n", "\nE\n"},
		"formats in each other":  {"python3 <<'E'\nos.system('{}'", ".format(a)", ")\nE\n"},
		"formats of a long text": {"python3 <<'E'\nos.system('" + strings.Repeat("a", shellBytes/2) + "'", ".format(a)", ")\nE\n"},
		"percents of a string":   {"python3 <<'E'\nos.system('%s'", "%a", ")\nE\n"},
		"quotes of ruby's":       {"ruby <<'E'\n", "%x(", "\nE\n"},
		"calls without brackets": {"ruby <<'E'\n", "system 'a' if b;", "\nE\n"},
		"names of a module":      {"node <<'E'\n", "{a as b}=child_process\n", "\nE\n"},
		"names promised":         {"node <<'E'\n", "a=promisify(exec);", "\nE\n"},
		"requests of code":       {"python3 <<'E'\n", "requests.get(u)\n", "\nE\n"},
		"requests in each other": {"python3 <<'E'\n", "requests.get(", "\nE\n"},
		"requests by a method":   {"python3 <<'E'\n", "requests.request('get',", "\nE\n"},
		"requests of a session":  {"python3 <<'E'\nimport requests\n", "s.request('a'+", "\nE\n"},
		"mails of code":          {"python3 <<'E'\n", "smtplib.SMTP();", "\nE\n"},
		"fetches in each other":  {"node <<'E'\n", "fetch(", "\nE\n"},
		"fetches of a function":  {"node <<'E'\n", "fetch(){", "\nE\n"},
		"what a fetch returns":   {"node <<'E'\n", "fetch():a", "\nE\n"},
		"a long type of a fetch": {"node <<'E'\nfetch():", "a|", "\nE\n"},
		"options of a fetch":     {"node <<'E'\nfetch(u,{", "method:'get',", "})\nE\n"},
		"methods of a fetch":     {"node <<'E'\nfetch(u,{", "method:'GET'%", "})\nE\n"},
		"methods of a request":   {"python3 <<'E'\nrequests.request('GET',u,", "method='GET'%", ")\nE\n"},
		"requests of a fetch":    {"node <<'E'\n", "fetch(new Request(", "\nE\n"},
		"types of a call":        {"node <<'E'\n", "axios.get<", "\nE\n"},
		"names of requests":      {"node <<'E'\n", "{a as b}from'https'\n", "\nE\n"},
		"methods in each other":  {"node <<'E'\nfetch(u,{", "method:(", "})\nE\n"},
		"bodies in each other":   {"python3 <<'E'\n", "urllib.request.urlopen(u,b,", "\nE\n"},
		"posts in each other":    {"node <<'E'\n", "fetch(u,{method,", "\nE\n"},
		"requests of ruby":       {"ruby <<'E'\n", "URI.open ", "\nE\n"},
		"code that starts code":  {"", "python3 -c 'os.system(\"python3 -c b\")'\n", ""},
		"scripts written":        {"", "echo 'b c' > a.sh; sh a.sh\n", ""},
		"scripts of one name":    {"", "echo b > a.sh\n", "sh a.sh\n"},
		"scripts of one, run":    {"", "echo b > a.sh; sh a.sh; sh a.sh\n", ""},
		"a script run again":     {"cat > a.sh <<E\n" + strings.Repeat("b\n", 1000) + "E\n", "sh a.sh\n", ""},
		"scripts that run them":  {"", "echo 'sh a.sh' > a.sh\n", "sh a.sh\n"},
		"scripts that do both":   {"", "echo 'echo sh a.sh > a.sh; sh a.sh' > a.sh; sh a.sh\n", ""},
		"a script run before":    {"cat > a.sh <<E", ";sh a.sh", "\nb\nE\n"},
		"documents run before":   {"", "cat > a.sh <<E; sh a.sh\nsh a.sh\nE\n", ""},
		"files with nothing in":  {": " + strings.Repeat(">a", 100000) + ";", "./a;", ""},
		"files nobody knows":     {"tee " + strings.Repeat("a ", 100000) + "< b;", "./a;", ""},
		"runs of files to come":  {strings.Repeat("./a;", 60000), "b > a;", ""},
		"jobs of files to come":  {strings.Repeat("./a&", 60000), "b > a;", ""},
		"files moved":            {": > a;", "cp a b;mv b a;", ""},
		"files changed":          {": > a;", "sed -i b a;", ""},
		"documents changed":      {strings.Repeat("cat > b <<E;", 10000), "sed -i b a;", ""},
		"documents moved":        {"tee " + strings.Repeat("c ", 100000) + "a <<E;", "mv a b;", "\nb\nE\n"},
		"files that give values": {"", ">a;. a;", ""},
		"code written":           {"", "echo 'b=\"c\"' > a.py; python3 a.py\n", ""},
		"files to many":          {"echo 'b c' | tee ", "a.sh ", "; sh a.sh"},
		"values for an eval":     {"while a; do X=a\n", "eval 'b $X'\n", "X=c\ndone"},
		"pairs in documents":     {"for x in " + many + "; do for y in a b c d e f g h; do\n", "python3 <<E\n'$x$y'\nE\n", "done; done"},
		"pairs in a document":    {"for x in " + many + "; do for y in a b c d e f g h; do python3 <<E\n", "'$x$y'\n", "\nE\ndone; done"},
		"values that jobs have":  {"", "X=a & $X\n", ""},
		"values of functions":    {"", "f() { X=a; }; $X\n", ""},
		"texts for others":       {"X=\n", "cat ${X:-${X:-${X:-${X:-${X:-a}}}}}\n", ""},
		"texts without end":      {"X=\n", "${X:-", ""},
		"what a pattern leaves":  {"X='" + strings.Repeat("a", 1000) + "'\n", "cat ${X%" + strings.Repeat("a*", 400) + "}\n", ""},
		"patterns in patterns":   {"X=a\n", "cat ${X%${X%${X%${X%${X%${X%b}}}}}}\n", ""},
		"parts that set one":     {"", "{ X=a; ", ""},
		"branches that set one":  {"", "a && X=a || X=b; $X\n", ""},
		"arrays":                 {"", "a=(b c)\n", ""},
		"arrays that grow":       {"a=(b)\n", "a+=(b);", "c \"${a[@]}\"\n"},
		"words given an array":   {"a=(b)\n", "a[1]=c;", "c \"${a[@]}\"\n"},
		"words given later":      {"while a; do\n", "a+=(b); \"${a[@]}\"\n", "done"},
		"a long array":           {"a=(" + strings.Repeat("b ", shellBytes/4) + ")\n", "\"${a[@]}\" ", ""},
		"a word of a long array": {"a=(" + strings.Repeat("b ", shellBytes/4) + ")\n", "${a[9]} ", ""},
		"any word of an array":   {"a=(" + many + ")\n", "c ${a[$i]} ${a[b]}\n", ""},
		"words in words":         {"a=(b)\n", "${a[", ""},
		"what is left of words":  {"a=(" + many + ")\n", "\"${a[@]%${a[@]%b}}\" ", ""},
		"scripts given words":    {"", "sh -c '$1' a b\n", ""},
		"many arguments":         {"set -- " + strings.Repeat("b ", shellBytes/4) + "\n", "\"$@\" $9 ", ""},
		"arguments shifted":      {"set -- " + strings.Repeat("b ", shellBytes/4) + "\n", "shift 9;", ""},
		"shifted in a loop":      {"set -- " + many + "; while a; do\n", "b $1;shift;", "done"},
		"loops over arguments":   {"set -- " + many + "\n", "for a; do b $a; done;", ""},
		"functions called":       {"f() { \"$@\"; }\n", "f a;", ""},
		"functions of one name":  {"", "f() { $1; }; f a;", ""},
		"functions in functions": {"", "f() { $1;", ""},
		"functions that do it":   {"", "f() { f $1 a; f $1 b; }; f a;", ""},
		"functions in a chain":   {strings.Repeat("g() { h $1; h $1; }; h() { i $1; i $1; }; i() { g $1; g $1; };", 8), "g a;", ""},
		"a long function":        {"f() { $1; " + strings.Repeat("b;", shellBytes/4) + "}\n", "f a;", ""},
		"functions to come":      {"g() { " + strings.Repeat("f a;", shellBytes/8) + "}\n", "f() { b $1; };", ""},
		"functions with no name": {"", "() { $1; } a;", ""},
		"deep files of braces":   {deep, ">{a..z}{a..z} ", ""},
		"lists of paths":         {"", "a/b:a/b,", ""},
		"places in a place":      {"tar c", " -C a b", ""},
		"places told":            {"", "tar cC a b\n", ""},
		"places in each other":   {"", "env -C a ", ""},
		"addresses of files":     {"", "file:%61/b ", ""},
		"scripts in places":      {"", "env -C a sh -c b\n", ""},
		"pages in a word":        {"echo \"", "$(curl a)", "\""},
		"pages in each other":    {"", "$(curl $(gh api;", ""},
		"pages in a document":    {"python3 <<EOF\n", "$(curl a) ", "\nEOF\n"},
		"pages in a script":      {"bash <<EOF\n", "$(curl a) ", "\nEOF\n"},
		"files a program runs":   {"make", " -f <(a)", ""},
		"code with its flags":    {"python3", " -W a -c b", ""},
		"what is written to":     {"", "a >(b >(c)) ", ""},
		"what git is told":       {"", "git rebase -x a b\n", ""},
		"what tmux is told":      {"", "tmux new-window -t x 'a b'\n", ""},
		"runners in each other":  {"", strings.Repeat("flock a ", programHops) + "b\n", ""},
		"runners without end":    {"", "flock a ", ""},
		"scripts in the words":   {"hyperfine ", "'a b' ", ""},
		"scripts in the flags":   {"", "npx -c 'a b'\n", ""},
		"flags of a runner":      {"uv run ", "--with a ", "b"},
		"flags nobody knows":     {"srun ", "--new a ", "b"},
		"runners behind those":   {"", "srun --new ", "b"},
		"lines of those":         {"", strings.Repeat("srun --new a --new ", 12) + "b\n", ""},
		"pipes to those":         {"", "a | " + strings.Repeat("srun --new ", 40) + "bash\n", ""},
		"finds by an expression": {"", "find . -regex '" + strings.Repeat("(", 64) + strings.Repeat("a|[b]*", 128) + strings.Repeat(")", 64) + "' -exec cat {} \\;\n", ""},
	}
	megabyteOf := func(name string) string {
		c := shapes[name]
		return c.before + strings.Repeat(c.unit, (1<<20)/len(c.unit)+1) + c.after
	}
	read := func(script string) (reached, erased Place, d time.Duration) {
		reached, erased = place.bounded(), place.bounded()
		began := time.Now()
		cs := commands(script)
		reached.shellReach(cs)
		erased.destructiveOf(cs)
		rtaCommandOf(cs)
		nudgeOf(cs)
		return reached, erased, time.Since(began)
	}
	for name, c := range shapes {
		script := megabyteOf(name)
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		reached, erased, d := read(script)
		took[name] = d
		all += d
		runtime.ReadMemStats(&after)
		if got := after.TotalAlloc - before.TotalAlloc; got > most {
			t.Errorf("%s: %d bytes allocated, want at most %d", name, got, most)
		}
		if short := reached.paths.short || erased.paths.short; short != (c.before != "" && strings.Contains(name, "deep")) {
			t.Errorf("%s: its paths were said to be read in part %v", name, short)
		}
	}
	// Reading the same text again and again allocates nothing. What it takes is told by the
	// others, which a slow machine slows as much. A machine that stood still for a moment did
	// so in one of them, which is read again: that only ever adds to what one took.
	for name, d := range took {
		for again := 0; d > all/8 && again < 2; again++ {
			_, _, once := read(megabyteOf(name))
			d = min(d, once)
		}
		if d > all/8 {
			t.Errorf("%s: took %v of the %v that all of them took", name, d, all)
		}
	}
}
