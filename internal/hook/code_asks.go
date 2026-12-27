package hook

// This file finds the requests that the code of an interpreter makes, a requests.post(url) or a
// fetch(url), and has each judged as the curl that makes the same one: what it reads is
// somebody else's, and one that writes sends something out.
//
// **By the name of the call**, behind the library that has it, or by what an import calls it. A
// post is a function of many things, so what is called on a name of the code's own is a request
// only where the code makes a session or a connection, for that to be what it is called on.
//
// **What it sends is said in what it is given**: a method, a body, options. Those that nobody
// knows, as a name that stands for them, may send something, and count as if they did.

import (
	"slices"
	"strings"
)

// What a request of some code is, as a command: one that reads, one that sends, a mail, and the
// function of the code's own that only has the name of one.
const (
	readsPage  = "curl"
	sendsPage  = "curl -d a"
	sendsMail  = "sendmail"
	asksNobody = ":"
)

const (
	readingMethods = "get head options"
	sendingMethods = "post put patch delete"
)

// asking is how a call that makes a request says what it does.
type asking struct {
	// sends is that it writes by its name, and verb that its name says whether it does.
	sends, verb bool
	// method is that its first argument is how, and body that its second is what is sent.
	method, body bool
	// options is the first of its arguments that may be its options, counted from 1: fetch(url,
	// options), axios(options).
	options int
	// own is a name that code gives a function of its own too, as a server's fetch(request) { … },
	// and place one that has many meanings, and is a request's where it is given a path.
	own, place bool
	mail       bool
}

// asks is how the call that the code has as name makes a request, and whether it makes one.
func (s starters) asks(name string) (how asking, ok bool) {
	for _, full := range s.names(name) {
		i := strings.LastIndexByte(full, '.')
		in, last := full[:max(i, 0)], full[i+1:]
		switch {
		case s.python:
			how, ok = s.pythonAsks(in, last)
		case s.javascript:
			how, ok = s.javascriptAsks(in, last)
		case s.language == "ruby":
			how, ok = s.rubyAsks(in, last)
		case s.language == "php":
			how, ok = asking{sends: true}, oneOf(full, "curl_exec curl_multi_exec")
		}
		// What a session is called is the code's to say, or it is called nothing: Session().post(u).
		if verb := oneOf(last, sendingMethods); !ok && s.sessions && i >= 0 && (verb || oneOf(last, "request putrequest")) {
			how = asking{sends: verb, method: s.python && !verb, place: last == "delete" && !s.python}
			if s.javascript && !verb {
				how.options = 1
			}
			ok = true
		}
		if ok {
			break
		}
	}
	return how, ok
}

func (s starters) pythonAsks(in, last string) (how asking, ok bool) {
	how.sends = oneOf(last, sendingMethods)
	switch in {
	case "requests", "httpx":
		how.verb = how.sends || oneOf(last, readingMethods)
		how.method = oneOf(last, "request stream Request")
		return how, how.verb || how.method || oneOf(last, "Session session Client AsyncClient")
	case "urllib.request":
		how.body = oneOf(last, "urlopen Request")
		return how, how.body || oneOf(last, "urlretrieve build_opener")
	case "aiohttp":
		how.method = last == "request"
		return how, how.method || last == "ClientSession"
	case "http.client":
		return how, oneOf(last, "HTTPSConnection HTTPConnection")
	case "smtplib":
		return asking{mail: true}, oneOf(last, "SMTP SMTP_SSL LMTP")
	}
	return how, false
}

func (s starters) javascriptAsks(in, last string) (how asking, ok bool) {
	switch in {
	case "", "globalThis", "window", "global", "self":
		how.own = in == ""
		if how.options = 2; last == "axios" {
			how.options = 1
		}
		return how, last == "fetch" || oneOf(last, "axios got ky node-fetch undici")
	case "undici":
		how.options = 2
		return how, oneOf(last, "fetch request")
	case "http", "https":
		if last == "request" {
			how.options = 1
		}
		return how, oneOf(last, "get request")
	case "axios", "got", "ky":
		if last == "request" {
			how.options = 1
		}
		how.sends = oneOf(last, sendingMethods+" postForm putForm patchForm")
		return how, how.sends || oneOf(last, readingMethods+" request stream create extend")
	}
	return how, false
}

func (s starters) rubyAsks(in, last string) (how asking, ok bool) {
	switch {
	case in == "HTTP":
		// Net::HTTP.get, behind the last of its colons.
		how.sends = oneOf(last, sendingMethods+" post_form")
		return how, how.sends || oneOf(last, "new start get get_response get_print")
	case last == "new" && s.requests:
		// Net::HTTP::Post.new, behind them too.
		class := strings.ToLower(in)
		how.sends = oneOf(class, sendingMethods)
		return how, how.sends || oneOf(class, readingMethods)
	}
	return how, in == "URI" && last == "open"
}

// sessionsIn is whether code makes a session or a connection, for requests to be made on what it
// calls that.
func (s starters) sessionsIn(code string) bool {
	var makers []string
	switch {
	case s.python && s.requests:
		makers = []string{"Session(", "session(", "Client(", "HTTPSConnection(", "HTTPConnection("}
	case s.javascript:
		makers = []string{"axios.create(", "got.extend(", "ky.create(", "ky.extend("}
	case s.language == "ruby":
		makers = []string{"HTTP.new", "HTTP.start"}
	}
	return slices.ContainsFunc(makers, func(maker string) bool { return strings.Contains(code, maker) })
}

// askedAt is the request that the code makes with name, which it has from begins to i, as a
// command, how much was read for it, and whether it makes one there.
func (s starters) askedAt(code, name string, begins, i int) (c started, read int, ok bool) {
	how, ok := s.asks(name)
	if !ok {
		return started{}, 0, false
	}
	before, args := code[:begins], strings.TrimLeft(code[i:], " \t")
	if s.javascript {
		args = strings.TrimPrefix(args, "?.")
		args = args[typesEnd(args):]
	}
	args, given := strings.CutPrefix(args, "(")
	switch {
	case !given && s.language == "ruby":
	case !given && (how.verb && strings.Contains(name, ".") || (how.verb || name == "fetch") && strings.HasSuffix(before, "(") && args != "" && strings.IndexByte(",)", args[0]) >= 0):
		// The function itself, for another to call: ex.map(requests.get, urls), urls.map(fetch).
	case !given:
		return started{}, 0, false
	case how.place:
		if text, _, _ := s.at(args, 0); !strings.Contains(text, "/") {
			return started{}, 0, false
		}
	}
	c = started{script: readsPage}
	switch {
	case how.mail:
		c.script = sendsMail
	case how.sends:
		c.script = sendsPage
	case given && (s.python || s.javascript):
		args, after := s.within(args)
		read = len(args)
		if how.own && (defines(after) || strings.HasSuffix(strings.TrimRight(before, " \t"), "function")) {
			c.script = asksNobody
		} else if s.sendsIn(args, how) {
			c.script = sendsPage
		}
	}
	return c, read, true
}

// sendsIn is whether args, those of a call that makes a request, say that it sends something,
// by a method that writes, by a body, or by what nobody knows.
func (s starters) sendsIn(args string, how asking) bool {
	if how.method && !option(args) {
		if method, _ := s.word(args); method.text == "" || sends(method.text) {
			return true
		}
	}
	// given is the argument that is read, which begins there, and wrapped how many new Request( are
	// around it, whose arguments are the call's.
	depth, given, begins, wrapped := 0, 1, true, 0
	args = strings.TrimLeft(args, " \t\r\n")
	for i := 0; i < len(args); {
		if begins && how.options > 0 && given >= how.options && given <= 2 && named(args[i:]) {
			return true
		}
		begins = false
		text, next, what := s.at(args, i)
		key, from := "", i
		switch {
		case what == codeString:
			key = text
		case what != codeItself:
		case args[i] == ')' && depth == 0 && wrapped > 0:
			wrapped--
			given = 1
		case strings.IndexByte("([{", args[i]) >= 0:
			depth++
		case strings.IndexByte(")]}", args[i]) >= 0:
			depth--
		case args[i] == ',' && depth == 0:
			given, begins = given+1, true
			more := strings.TrimLeft(args[next:], " \t\r\n")
			if next = len(args) - len(more); how.body && given == 2 && more != "" && !option(more) && calledAt(more, 0) != "None" {
				return true
			}
		default:
			key = calledAt(args, i)
			next = i + max(len(key), 1)
		}
		i = next
		if s.javascript && key == "Request" && at(args, i) == '(' {
			i, wrapped = i+1, wrapped+1
			continue
		}
		// Python has them by their names among the arguments, and JavaScript in the braces of
		// the options.
		if key == "" || s.python && depth != 0 || s.javascript && depth != 1 {
			continue
		}
		rest := strings.TrimLeft(args[i:], " \t\r\n")
		said := s.python && option(args[from:]) || s.javascript && strings.HasPrefix(rest, ":")
		if s.javascript && what == codeItself {
			// One that is given what is called the same is said once: { method, body }.
			said = said || strings.HasPrefix(rest, ",") || strings.HasPrefix(rest, "}")
		}
		switch {
		case how.options > 0 && what == codeItself && strings.HasPrefix(key, "..."):
			return true
		case !said:
		case key == "method":
			method, after := s.word(rest[1:])
			if method.text == "" || sends(method.text) {
				return true
			}
			i = len(args) - len(after)
		case oneOf(key, "body data json files content form"):
			if !oneOf(calledAt(strings.TrimLeft(rest[1:], " \t"), 0), "None null undefined") {
				return true
			}
		}
	}
	return false
}

// named is whether the argument that args begin with is a name alone, which says nothing of what
// it stands for.
func named(args string) bool {
	name := calledAt(args, 0)
	rest := strings.TrimLeft(args[len(name):], " \t\r\n")
	return name != "" && !oneOf(name, "undefined null") && (rest == "" || rest[0] == ',' || rest[0] == ')')
}

// within are the arguments that code begins with, up to the bracket that ends them, and what
// follows it.
func (s starters) within(code string) (args, after string) {
	depth := 0
	for i := 0; i < len(code); {
		_, next, what := s.at(code, i)
		switch {
		case what != codeItself:
		case strings.IndexByte("([{", code[i]) >= 0:
			depth++
		case strings.IndexByte(")]}", code[i]) >= 0:
			if depth--; depth < 0 {
				return code[:i], code[i+1:]
			}
		}
		i = next
	}
	return code, ""
}

// defines is whether after, what follows the arguments of a name, is the body of a function
// that is called that, behind the type of what it returns or not. On a line of its own a brace
// may begin a block, and the call before it is one.
func defines(after string) bool {
	after = strings.TrimLeft(after, " \t")
	if returned, typed := strings.CutPrefix(after, ":"); typed {
		for {
			returned = strings.TrimLeft(returned, " \t")
			name := calledAt(returned, 0)
			if name == "" {
				return false
			}
			returned = returned[len(name):]
			returned = strings.TrimPrefix(returned[typesEnd(returned):], "[]")
			after = strings.TrimLeft(returned, " \t")
			if more, either := strings.CutPrefix(after, "|"); either {
				returned = more
				continue
			}
			break
		}
	}
	return strings.HasPrefix(after, "{")
}

// typesBytes is how long the types of a call may be, for their end to be looked for.
const typesBytes = 1 << 8

// typesEnd is where the types that code begins with end, those of post<User>(…), and 0 where
// there are none.
func typesEnd(code string) int {
	if at(code, 0) != '<' {
		return 0
	}
	depth := 0
	for i := range min(len(code), typesBytes) {
		switch code[i] {
		case '<':
			depth++
		case '>':
			if depth--; depth == 0 {
				return i + 1
			}
		}
	}
	return 0
}
