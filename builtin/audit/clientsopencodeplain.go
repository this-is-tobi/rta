package audit

import (
	"encoding/json"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// The front of a markdown file as people write one, read by what has one meaning only.
//
// No two readers of YAML agree on all of it: on what a tag, an anchor or a merged key does, how
// a text goes on over lines, or whether `12:30` is a text. Where this one and OpenCode's differ,
// a rule that takes something back is one that OpenCode may never have seen, so such a rule is
// believed of a front that is made of the following alone. There are entries, each with a name
// once, and lists, one below the other or in brackets on one line, and what stands in them is a
// text of one line, in quotes or not, a number, or true or false. What the agent is there for and
// what it is told can be a text of more lines behind a `|` or a `>`: nothing here goes by those.

// deepestFront is how many values inside one another such a front has.
const deepestFront = 8

// frontLine is a line with something in it, behind indent blanks. More says that one with nothing
// in it, or a comment, comes next and has a blank in front: a text that goes on below has it in.
// Noted says that a comment comes next, whatever it has in front.
type frontLine struct {
	indent      int
	text        string
	more, noted bool
}

// plainFront reads them, the first line of lines being the next. refused says that something in
// it is not of that kind, and again that OpenCode reads a front once more that is no YAML
// (withTexts).
type plainFront struct {
	lines   []frontLine
	refused bool
	again   bool
}

// readPlain is the mapping that front is, and false for one that is not of that kind.
func readPlain(front string, again bool) (object, bool) {
	p := plainFront{again: again}
	for line := range strings.Lines(strings.TrimSuffix(strings.ReplaceAll(front, "\r\n", "\n"), "\r")) {
		line = strings.TrimSuffix(line, "\n")
		if strings.ContainsFunc(line, func(c rune) bool {
			return unicode.IsControl(c) || strings.ContainsRune("\u2028\u2029\ufeff\ufffe\uffff", c)
		}) {
			return object{}, false
		}
		text := strings.Trim(line, " ")
		if text != "" && text[0] != '#' {
			p.lines = append(p.lines, frontLine{indent: strings.Index(line, text), text: text})
		} else if last := len(p.lines) - 1; last >= 0 {
			p.lines[last].more = p.lines[last].more || strings.HasPrefix(line, " ")
			p.lines[last].noted = p.lines[last].noted || text != ""
		}
	}
	if len(p.lines) == 0 {
		return object{}, true
	}
	if p.lines[0].indent != 0 || p.lines[0].isItem() {
		return object{}, false
	}
	says := p.mapping(0, 0)
	return members(says), !p.refused && len(p.lines) == 0
}

func (l frontLine) isItem() bool { return l.text == "-" || strings.HasPrefix(l.text, "- ") }

// refuse is what stands in the place of something that is not of that kind.
func (p *plainFront) refuse() string {
	p.refused = true
	return "null"
}

// next reports whether the next line is one at indent, and refuses one that is further in: a text
// goes on there, or there is something below what is a value already.
func (p *plainFront) next(indent int, item bool) bool {
	if p.refused || len(p.lines) == 0 || p.lines[0].indent < indent {
		return false
	}
	if p.lines[0].indent > indent {
		p.refuse()
		return false
	}
	return p.lines[0].isItem() == item
}

// mapping is the one whose entries stand at indent.
func (p *plainFront) mapping(indent, depth int) json.RawMessage {
	var entries []string
	names := map[string]bool{}
	for p.next(indent, false) {
		line := p.lines[0]
		key, rest, ok := plainKey(line.text, false)
		if !ok || !isOneMore(names, key) {
			p.refuse()
			break
		}
		p.lines = p.lines[1:]
		if depth == 0 && slices.Contains(inBlocks, key) && slices.Contains(blockMarks, rest) {
			entries = append(entries, inQuotes(key)+":"+p.block(line))
			continue
		}
		entries = append(entries, inQuotes(key)+":"+p.value(rest, line, indent, depth))
	}
	return json.RawMessage("{" + strings.Join(entries, ",") + "}")
}

// blockMarks begin a text of the lines below, which are as far in as the first of them, and
// inBlocks are the words of an agent that can be one here.
var (
	blockMarks = []string{"|", ">", "|-", ">-", "|+", ">+"}
	inBlocks   = []string{"description", "prompt"}
)

// block is a text of the lines below head, which is one of an entry with nothing in front. Its words
// are left out: how they are put together is not the same to every reader.
//
// It ends at a line that is less far in, and so it does at a comment that is. A line further in than
// the entry is an error after that.
func (p *plainFront) block(head frontLine) string {
	if head.more || head.noted || len(p.lines) == 0 || p.lines[0].indent == 0 {
		return p.refuse()
	}
	noted := false
	for within := p.lines[0].indent; len(p.lines) > 0 && p.lines[0].indent > 0; p.lines = p.lines[1:] {
		if noted || p.lines[0].indent < within {
			return p.refuse()
		}
		noted = p.lines[0].noted
	}
	return inQuotes("")
}

// isOneMore reports whether key is no name in names yet, and puts it there. OpenCode takes
// nothing of a front with one that is there twice, and one of them is another thing than a name
// in JavaScript.
func isOneMore(names map[string]bool, key string) bool {
	had := names[key] || key == "__proto__"
	names[key] = true
	return !had
}

// value is what an entry at indent says, line being the whole of it and rest what stands behind
// the name, or what is further in below.
func (p *plainFront) value(rest string, line frontLine, indent, depth int) string {
	below := len(p.lines) > 0 && (p.lines[0].indent > indent || p.lines[0].indent == indent && p.lines[0].isItem())
	if rest == "" || rest[0] == '#' {
		switch {
		case !below:
			return "null"
		case depth == deepestFront:
			return p.refuse()
		case p.lines[0].isItem():
			return p.list(p.lines[0].indent, depth+1)
		}
		return string(p.mapping(p.lines[0].indent, depth+1))
	}
	if one, ok := onOneLine(rest); ok {
		return one
	}
	before, _, _ := strings.Cut(rest, " #")
	if entry := yamlEntry().FindStringSubmatch(line.text); p.again && !line.more && indent == 0 && depth == 0 && entry != nil && beginsAText(rest) &&
		aColonInside().MatchString(before) && strings.TrimFunc(rest, blankAround) == rest {
		return inQuotes(rest)
	}
	return p.refuse()
}

// list is the one whose items stand at indent.
func (p *plainFront) list(indent, depth int) string {
	var items []string
	for p.next(indent, true) {
		text := strings.TrimLeft(p.lines[0].text[1:], " ")
		inside := indent + len(p.lines[0].text) - len(text)
		if _, _, isEntry := plainKey(text, false); isEntry && depth < deepestFront {
			p.lines[0] = frontLine{indent: inside, text: text}
			items = append(items, string(p.mapping(inside, depth+1)))
			continue
		}
		p.lines = p.lines[1:]
		one, ok := onOneLine(text)
		if !ok || len(p.lines) > 0 && p.lines[0].indent > indent {
			return p.refuse()
		}
		items = append(items, one)
	}
	return "[" + strings.Join(items, ",") + "]"
}

// plainKey is the name that text begins with, and what stands behind it and its colon, in a list
// or a mapping in brackets for inside.
func plainKey(text string, inside bool) (key, rest string, ok bool) {
	if text == "" {
		return "", "", false
	}
	quoted := text[0] == '"' || text[0] == '\''
	if quoted {
		key, rest, _ = inTheQuotes(text) // with nothing behind one that has no end
		rest, ok = strings.CutPrefix(rest, ":")
	} else if key, rest, ok = strings.Cut(text, ":"); ok {
		var isText bool
		_, isText = plainWord(key, inside)
		ok = isText
	}
	if !ok || rest != "" && rest[0] != ' ' && (!inside || !quoted) {
		return "", "", false
	}
	return key, strings.TrimLeft(rest, " "), true
}

// onOneLine is the value that text is, with no more than a comment behind it.
func onOneLine(text string) (string, bool) {
	if text == "" {
		return "", false
	}
	if strings.IndexByte("\"'[{", text[0]) < 0 {
		if at := strings.Index(text, " #"); at >= 0 {
			text = strings.TrimRight(text[:at], " ")
		}
		one, _ := plainWord(text, false)
		return one, one != ""
	}
	one, rest, ok := inBrackets(text, 0)
	return one, ok && (strings.TrimLeft(rest, " ") == "" || strings.HasPrefix(strings.TrimLeft(rest, " "), "#") && rest[0] == ' ')
}

// inBrackets is the value that text begins with where it is one in brackets or in quotes, or one
// inside of those, and what stands behind it.
func inBrackets(text string, depth int) (one, rest string, ok bool) {
	if text == "" || depth > deepestFront {
		return "", "", false
	}
	switch text[0] {
	case '"', '\'':
		word, rest, ok := inTheQuotes(text)
		return inQuotes(word), rest, ok
	case '{', '[':
	default:
		end := strings.IndexAny(text, ",]}")
		if end < 0 {
			return "", "", false
		}
		one, _ = plainWord(strings.TrimRight(text[:end], " "), true)
		return one, text[end:], one != ""
	}
	closes, names := "]", map[string]bool{}
	if text[0] == '{' {
		closes = "}"
	}
	var parts []string
	for rest = strings.TrimLeft(text[1:], " "); ; rest = strings.TrimLeft(rest[1:], " ") {
		if after, closed := strings.CutPrefix(rest, closes); closed && len(parts) == 0 {
			rest = after
			break
		}
		name := ""
		if closes == "}" {
			var key string
			if key, rest, ok = plainKey(rest, true); !ok || !isOneMore(names, key) {
				return "", "", false
			}
			name = inQuotes(key) + ":"
		}
		if one, rest, ok = inBrackets(rest, depth+1); !ok {
			return "", "", false
		}
		parts, rest = append(parts, name+one), strings.TrimLeft(rest, " ")
		if after, closed := strings.CutPrefix(rest, closes); closed {
			rest = after
			break
		}
		if !strings.HasPrefix(rest, ",") {
			return "", "", false
		}
	}
	return text[:1] + strings.Join(parts, ",") + closes, rest, true
}

// inTheQuotes is the text in quotes that text begins with, and what stands behind it. Of the
// escapes there are only the ones for what a text cannot have otherwise.
func inTheQuotes(text string) (word, rest string, ok bool) {
	var out strings.Builder
	for i := 1; i < len(text); i++ {
		switch c := text[i]; {
		case c == text[0] && c == '\'' && strings.HasPrefix(text[i+1:], "'"):
			i++
			out.WriteByte(c)
		case c == text[0]:
			return out.String(), text[i+1:], true
		case c == '\\' && text[0] == '"':
			i++
			at := strings.IndexByte(`"\n`, text[min(i, len(text)-1)])
			if at < 0 || i == len(text) {
				return "", "", false
			}
			out.WriteByte("\"\\\n"[at])
		default:
			out.WriteByte(c)
		}
	}
	return "", "", false
}

// plainWord is the value that word is, which is not in quotes, "" for none, and whether it is
// surely a text. One that is a number to some and a text or a date to others is null, which no
// field of an agent is.
func plainWord(word string, inside bool) (one string, isText bool) {
	const marks = "-?:,[]{}#&*!|>'\"%@`" // and three points in front end the whole
	if word == "" || strings.IndexByte(marks, word[0]) >= 0 || strings.TrimFunc(word, blankAround) != word || strings.HasSuffix(word, ":") || strings.HasPrefix(word, "...") ||
		strings.Contains(word, ": ") || strings.Contains(word, " #") || inside && strings.ContainsAny(word, "[]{},") {
		return "", false
	}
	switch word {
	case "true", "True", "TRUE":
		return "true", false
	case "false", "False", "FALSE":
		return "false", false
	}
	switch {
	case otherWord().MatchString(word):
	case beginsAText(word) || hasOnlyInAText().MatchString(word):
		return inQuotes(word), true
	case plainNumber().MatchString(word):
		return word, false
	}
	return "null", false
}

var (
	plainNumber = lazily(`^(?:0|[1-9][0-9]{0,14})(?:\.[0-9]{1,15})?$`)
	// hasOnlyInAText is what is in no number and no date, in any form of them. Every pattern has some
	// of it, so that a rule for `/bin/*` is not one that is left out as a number would be.
	hasOnlyInAText = lazily(`(?i)[^0-9a-finotxyz+\-._:~, ]`)
	// otherWord is a word that stands for something else than itself in one form of YAML.
	otherWord = lazily(`(?i)^(?:null|true|false|yes|no|on|off|y|n|nan|inf|<<|=)$`)
)

// beginsAText reports whether text, which is not in quotes, is one for having a letter in front.
func beginsAText(text string) bool {
	c, _ := utf8.DecodeRuneInString(text)
	return unicode.IsLetter(c) && !otherWord().MatchString(text)
}

func inQuotes(text string) string {
	quoted, _ := json.Marshal(text)
	return string(quoted)
}

// agentWords are what an agent can say of itself, and what makes OpenCode take each. It takes
// nothing of one that has a word in another form, and says so in its log alone.
var agentWords = map[string]func(value any) bool{
	"name": isAText, "description": isAText, "system": isAText, "prompt": isAText, "variant": isAText,
	"disable": isYesOrNo, "disabled": isYesOrNo, "hidden": isYesOrNo,
	"temperature": isANumber, "top_p": isANumber, "steps": isACount, "maxSteps": isACount,
	"mode":    func(value any) bool { return value == "subagent" || value == "primary" || value == "all" },
	"options": func(value any) bool { return everyEntry(value, func(string, any) bool { return true }) },
	"request": func(value any) bool {
		return everyEntry(value, func(key string, value any) bool {
			return (key == "headers" || key == "body") && everyEntry(value, func(_ string, value any) bool { return key == "body" || isAText(value) })
		})
	},
	"permission": func(value any) bool {
		return saysEffect("", value) || everyEntry(value, func(tool string, value any) bool {
			return saysEffect("", value) || !slices.Contains(openCodeWhole, tool) && everyEntry(value, saysEffect)
		})
	},
	"tools": func(value any) bool {
		return everyEntry(value, func(_ string, value any) bool { return isYesOrNo(value) })
	},
}

func isAText(value any) bool   { _, is := value.(string); return is }
func isYesOrNo(value any) bool { _, is := value.(bool); return is }
func isANumber(value any) bool { _, is := value.(float64); return is }

func isACount(value any) bool {
	n, _ := value.(float64)
	return n >= 1 && n <= 1<<31 && n == float64(int64(n))
}

var (
	aModel  = lazily(`^[^/#]+/[^#]+(?:#[^#]+)?$`)
	aColour = lazily(`^(?:#[0-9a-fA-F]{6}|primary|secondary|accent|success|warning|error|info)$`)
)

// readsAgent reports whether says has nothing in it that OpenCode could refuse, as far as that
// can be told here: words that it knows, each of them surely in its form. older says that it is
// an agent as an older release has it, where any text names a model and a colour has to be one.
func readsAgent(says object, older bool) bool {
	return !slices.ContainsFunc(says.list, func(m member) bool {
		var one any
		_ = json.Unmarshal(m.value, &one)
		text, isText := one.(string)
		switch m.key {
		case "permissions":
			list, isList := one.([]any)
			return !isList || len(rulesIn(m.value)) != len(list)
		case "model":
			return !isText || !older && !aModel().MatchString(text)
		case "color":
			return !isText || older && !aColour().MatchString(text)
		}
		takes, known := agentWords[m.key]
		return !known || !takes(one)
	})
}
