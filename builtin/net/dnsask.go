package net

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	stdnet "net"
	"net/netip"
	"os"
	"strconv"
	"strings"
	"time"
	"unicode"

	"golang.org/x/net/dns/dnsmessage"

	"github.com/this-is-tobi/rta/builtin/internal/noanswer"
	"github.com/this-is-tobi/rta/internal/inorder"
	"github.com/this-is-tobi/rta/internal/textclean"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// Asking one nameserver one question.
//
// Go's resolver is the machine's, whatever server it is made to dial: it reads
// the hosts file first, tries a name again under each domain of the search list,
// follows an alias to its end and calls that the CNAME, says of a wildcard that it
// is not found without asking, and drops the TTL. All of it is right for reaching
// a host. It is wrong for what naming a resolver is for, which is what that server
// says of that name: the hosts file's answer was shown as the server's, on the one
// call made to find out whether the two differ. So the question is written here,
// sent to that server and no other, and the answer is read here.

// typeCAA is RFC 8659's, which dnsmessage has no name for.
const typeCAA dnsmessage.Type = 257

// dnsCodes are the record types by the number a question carries.
var dnsCodes = map[string]dnsmessage.Type{
	"A": dnsmessage.TypeA, "AAAA": dnsmessage.TypeAAAA, "CNAME": dnsmessage.TypeCNAME,
	"MX": dnsmessage.TypeMX, "NS": dnsmessage.TypeNS, "TXT": dnsmessage.TypeTXT,
	"PTR": dnsmessage.TypePTR, "SRV": dnsmessage.TypeSRV, "SOA": dnsmessage.TypeSOA, "CAA": typeCAA,
}

const (
	// dnsDatagram is the size of answer the query offers to take over UDP: what
	// crosses a network in one piece, and what Go's resolver offers. A longer
	// one comes back cut and is asked for again over TCP.
	dnsDatagram = 1232
	// dnsBuffer holds the answer of a server that sends more than it was offered.
	dnsBuffer = 4096
	// dnsFirstWait is how long an answer is waited for before the question is
	// sent again, twice as long after each one. UDP loses packets, and one lost
	// is not a server that does not answer. The caller's timeout ends the wait
	// before the last of dnsSends.
	dnsFirstWait = time.Second
	dnsSends     = 8
	// dnsStrays is how many datagrams that answer something else are read past. A
	// late answer to somebody's earlier question is one; a server that sends
	// nothing but those would be read for as long as the timeout allows.
	dnsStrays = 32
)

// dnsRecord is one record of the type asked for, its value written as zone files
// and dig write it.
type dnsRecord struct {
	value string
	ttl   time.Duration
	// rank is what an MX and an SRV record are tried in the order of, lowest first.
	rank uint16
}

// dnsAnswer is what a server said of one name and one type. With no records it is
// still an answer, and which one is in the other two.
type dnsAnswer struct {
	records []dnsRecord
	// alias is the name the one asked about is an alias of, at the end of the
	// chain, or "" for a name that is none. A CNAME asked for is a record and
	// not followed.
	alias string
	// gone says that there is no such name: the alias's where there is one.
	gone bool
}

// dnsAddress is server with the port DNS has where it names none.
func dnsAddress(server string) string {
	if _, _, err := stdnet.SplitHostPort(server); err != nil {
		return stdnet.JoinHostPort(server, "53")
	}
	return server
}

// questionFor is the name to ask for rtype records of name with.
//
// The name typed and no other: nothing is added at its end, and a wildcard's
// label, an underscore and a dot at the end are what a zone holds. An address is
// asked about by the name its PTR record is under. A name beyond ASCII is asked
// for in the form its zone publishes, which is the one a grant's record is
// annotated with (textclean.Record), so that what a person read there is what is
// asked.
//
// What no name holds is refused before it is sent: a URL pasted for a name would
// carry whatever signs in with it to the server.
func questionFor(sf plugin.Surface, name, rtype string) (dnsmessage.Name, *view.Error) {
	shown := textclean.Address(name)
	if ip := stdnet.ParseIP(name); ip != nil {
		if rtype != "PTR" {
			return dnsmessage.Name{}, view.Errorf("net.dns.badtype", "%s is an address, which has a name to ask for and no %s record", shown, rtype).
				WithHint("PTR in " + sf.InputName("type") + " asks for its name").WithInput("type")
		}
		return dnsmessage.MustNewName(reverseName(ip)), nil
	}
	ascii := name
	if strings.ContainsFunc(name, func(r rune) bool { return r > unicode.MaxASCII }) {
		ascii = textclean.ASCIIHost(name)
	}
	ascii = strings.TrimSuffix(ascii, ".")
	if !isQueryName(ascii) && name != "." {
		return dnsmessage.Name{}, view.Errorf("net.dns.badname", "%q is not a name DNS can be asked for", shown).
			WithHint("a name is labels of at most 63 letters, digits, hyphens and underscores, or * for a wildcard, joined by dots — " +
				"an internationalised one can be given in its xn-- form").WithInput("name")
	}
	return dnsmessage.MustNewName(ascii + "."), nil
}

// isQueryName reports whether s, without the dot that ends it, is a name a
// question can carry.
func isQueryName(s string) bool {
	if len(s) > 253 {
		return false
	}
	for label := range strings.SplitSeq(s, ".") {
		if label == "" || len(label) > 63 || strings.ContainsFunc(label, func(r rune) bool {
			return (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') && (r < '0' || r > '9') && r != '-' && r != '_' && r != '*'
		}) {
			return false
		}
	}
	return true
}

// reverseName is the name ip's PTR record is published under.
func reverseName(ip stdnet.IP) string {
	if v4 := ip.To4(); v4 != nil {
		return fmt.Sprintf("%d.%d.%d.%d.in-addr.arpa.", v4[3], v4[2], v4[1], v4[0])
	}
	var b strings.Builder
	for i := len(ip) - 1; i >= 0; i-- {
		fmt.Fprintf(&b, "%x.%x.", ip[i]&0xf, ip[i]>>4)
	}
	return b.String() + "ip6.arpa."
}

// askServer asks the server at addr for the records of one type a name has, over
// UDP and then over TCP when the answer did not fit. ctx ends every wait in it.
func askServer(ctx context.Context, addr string, name dnsmessage.Name, rtype string) (dnsAnswer, error) {
	q := dnsmessage.Question{Name: name, Type: dnsCodes[rtype], Class: dnsmessage.ClassINET}
	var id [2]byte
	_, _ = rand.Read(id[:])
	ex := dnsExchange{id: binary.BigEndian.Uint16(id[:]), question: q}
	query, err := ex.query()
	if err != nil {
		return dnsAnswer{}, err
	}
	msg, err := ex.overUDP(ctx, addr, query)
	if err != nil {
		return dnsAnswer{}, err
	}
	got, err := ex.read(msg)
	if errors.Is(err, errCut) {
		if msg, err = overTCP(ctx, addr, query); err != nil {
			return dnsAnswer{}, fmt.Errorf("the answer is too long for UDP, and over TCP: %w", err)
		}
		got, err = ex.read(msg)
	}
	return got, err
}

// NoSuchName asks this machine's first nameserver whether name, in ASCII, is one that
// does not exist, and fails where it did not find out.
//
// The system's resolver says of such a name what it says of one that is there and has
// no record of the type asked for: that no such host was found.
func NoSuchName(ctx context.Context, name string) (bool, error) {
	server, err := firstNameserver()
	if err != nil {
		return false, err
	}
	question, err := dnsmessage.NewName(strings.TrimSuffix(name, ".") + ".")
	if err != nil {
		return false, err
	}
	got, err := askServer(ctx, server, question, "SOA")
	if err != nil {
		return false, failedAt(server, name, err)
	}
	// An alias of a name that is gone is there itself.
	return got.gone && got.alias == "", nil
}

// dnsExchange is a question and the number it was sent under, which is what an
// answer to it repeats.
type dnsExchange struct {
	id       uint16
	question dnsmessage.Question
}

// query is the message that asks the question.
func (ex dnsExchange) query() ([]byte, error) {
	b := dnsmessage.NewBuilder(nil, dnsmessage.Header{ID: ex.id, RecursionDesired: true})
	var offer dnsmessage.ResourceHeader
	err := errors.Join(b.StartQuestions(), b.Question(ex.question), b.StartAdditionals(),
		offer.SetEDNS0(dnsDatagram, dnsmessage.RCodeSuccess, false), b.OPTResource(offer, dnsmessage.OPTResource{}))
	if err != nil {
		return nil, err
	}
	return b.Finish()
}

// open is msg with its header and question read, and whether it answers the
// question asked. Anything can arrive at a UDP port, so what does not repeat both
// the number and the question is not believed.
func (ex dnsExchange) open(msg []byte) (p dnsmessage.Parser, h dnsmessage.Header, ours bool) {
	h, err := p.Start(msg)
	if err != nil || !h.Response || h.ID != ex.id {
		return p, h, false
	}
	asked, err := p.AllQuestions()
	return p, h, err == nil && len(asked) == 1 && asked[0].Type == ex.question.Type &&
		asked[0].Class == ex.question.Class && folded(asked[0].Name) == folded(ex.question.Name)
}

// overUDP sends query until an answer to it comes. The socket is connected, so
// what another address sends never reaches it.
func (ex dnsExchange) overUDP(ctx context.Context, addr string, query []byte) ([]byte, error) {
	conn, err := (&stdnet.Dialer{}).DialContext(ctx, "udp", addr)
	if err != nil {
		return nil, err
	}
	defer func() { _ = conn.Close() }()
	// Closed when ctx ends rather than given its deadline, so that a call that is
	// cancelled ends as one that ran out does.
	defer context.AfterFunc(ctx, func() { _ = conn.Close() })()
	buf, strays := make([]byte, dnsBuffer), 0
	for try := range dnsSends {
		if _, err := conn.Write(query); err != nil {
			return nil, ended(ctx, err)
		}
		_ = conn.SetReadDeadline(time.Now().Add(dnsFirstWait << try))
		for {
			n, err := conn.Read(buf)
			if errors.Is(err, os.ErrDeadlineExceeded) {
				break
			}
			if err != nil {
				return nil, ended(ctx, err)
			}
			if _, _, ours := ex.open(buf[:n]); ours {
				return buf[:n], nil
			}
			if strays++; strays == dnsStrays {
				return nil, errStray
			}
		}
	}
	return nil, os.ErrDeadlineExceeded
}

// overTCP asks once over a connection of its own. The length that goes before the
// answer has two bytes, which is the most a server can make this hold.
func overTCP(ctx context.Context, addr string, query []byte) ([]byte, error) {
	conn, err := (&stdnet.Dialer{}).DialContext(ctx, "tcp", addr)
	if err != nil {
		return nil, err
	}
	defer func() { _ = conn.Close() }()
	defer context.AfterFunc(ctx, func() { _ = conn.Close() })()
	framed := binary.BigEndian.AppendUint16(nil, uint16(len(query))) //nolint:gosec // a name, a type and an offer: under 300 bytes
	// In one write: a server may read the length and the question as one.
	if _, err := conn.Write(append(framed, query...)); err != nil {
		return nil, ended(ctx, err)
	}
	var size [2]byte
	if _, err := io.ReadFull(conn, size[:]); err != nil {
		return nil, ended(ctx, err)
	}
	msg := make([]byte, binary.BigEndian.Uint16(size[:]))
	if _, err := io.ReadFull(conn, msg); err != nil {
		return nil, ended(ctx, err)
	}
	return msg, nil
}

// ended is what stopped a read or a write: ctx, when it is what closed the
// connection under it, since "use of closed network connection" says nothing of
// the wait that ran out.
func ended(ctx context.Context, err error) error {
	switch {
	case ctx.Err() != nil:
		return ctx.Err()
	case errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF):
		return errors.New("the server hung up before its answer was whole")
	}
	return err
}

var (
	errCut        = errors.New("the answer was cut short")
	errStray      = errors.New("the server answers questions it was not asked")
	errUnreadable = errors.New("the server's answer cannot be read")
)

// read is what msg says of the question.
func (ex dnsExchange) read(msg []byte) (dnsAnswer, error) {
	p, h, ours := ex.open(msg)
	switch {
	case !ours:
		return dnsAnswer{}, errStray
	case h.RCode != dnsmessage.RCodeSuccess && h.RCode != dnsmessage.RCodeNameError:
		return dnsAnswer{}, errors.New(refusal(h.RCode))
	case h.Truncated:
		return dnsAnswer{}, errCut
	}
	owned, aliases := map[string][]dnsRecord{}, map[string]dnsmessage.Name{}
	for {
		rh, err := p.AnswerHeader()
		if errors.Is(err, dnsmessage.ErrSectionDone) {
			break
		}
		if err != nil {
			return dnsAnswer{}, errUnreadable
		}
		// Not only what was asked for: a name's alias comes before the records of
		// what it is an alias of, and a server may add a signature.
		if rh.Class != dnsmessage.ClassINET || rh.Type != ex.question.Type && rh.Type != dnsmessage.TypeCNAME {
			if p.SkipAnswer() != nil {
				return dnsAnswer{}, errUnreadable
			}
			continue
		}
		owner := folded(rh.Name)
		if rh.Type != ex.question.Type {
			r, err := p.CNAMEResource()
			if err != nil {
				return dnsAnswer{}, errUnreadable
			}
			aliases[owner] = r.CNAME
			continue
		}
		record := dnsRecord{ttl: time.Duration(rh.TTL) * time.Second}
		var ok bool
		if _, named := namedFields[rh.Type]; named {
			r, err := p.UnknownResource()
			if err != nil {
				return dnsAnswer{}, errUnreadable
			}
			record.value, record.rank, ok = namedValue(msg, r.Data, rh.Type)
		} else {
			r, err := p.Answer()
			if err != nil {
				return dnsAnswer{}, errUnreadable
			}
			record.value, ok = recordValue(r.Body)
		}
		if !ok {
			return dnsAnswer{}, errUnreadable
		}
		owned[owner] = append(owned[owner], record)
	}

	got, at := dnsAnswer{gone: h.RCode == dnsmessage.RCodeNameError}, folded(ex.question.Name)
	for next, ok := aliases[at]; ok; next, ok = aliases[at] {
		// Taken once, so that aliases that go round in a ring end.
		delete(aliases, at)
		got.alias, at = nameText(next), folded(next)
	}
	// Those of the name asked about, or of what it is an alias of. Records of any
	// other name are an answer to something else.
	got.records = owned[at]
	inorder.By(got.records, func(a, b dnsRecord) int { return cmp.Compare(a.rank, b.rank) })
	// A server that is no resolver names the servers to ask instead, and flags the
	// answer as neither its own nor one it could look up. It holds no record, and
	// that says nothing about the name.
	if len(got.records) == 0 && got.alias == "" && !got.gone && !h.Authoritative && !h.RecursionAvailable {
		return dnsAnswer{}, errors.New("the server answers for its own zones only, and the name is in none of them")
	}
	return got, nil
}

// refusal says what a server that did not answer said instead, and the word it is
// looked up by.
func refusal(code dnsmessage.RCode) string {
	switch code {
	case dnsmessage.RCodeServerFailure:
		return "the server could not find out (SERVFAIL)"
	case dnsmessage.RCodeRefused:
		return "the server refused to answer (REFUSED)"
	case dnsmessage.RCodeNotImplemented:
		return "the server does not know this kind of question (NOTIMP)"
	case dnsmessage.RCodeFormatError:
		return "the server could not read the question (FORMERR)"
	}
	return "the server answered with error " + strconv.Itoa(int(code))
}

// recordValue is the value of a record with no name in it, as dig writes it, and false
// for one whose bytes are not of its type.
func recordValue(body dnsmessage.ResourceBody) (value string, ok bool) {
	switch r := body.(type) {
	case *dnsmessage.AResource:
		return netip.AddrFrom4(r.A).String(), true
	case *dnsmessage.AAAAResource:
		return netip.AddrFrom16(r.AAAA).String(), true
	case *dnsmessage.TXTResource:
		return strings.Join(r.TXT, ""), true
	case *dnsmessage.UnknownResource:
		return caaValue(r.Data)
	}
	return "", false
}

// namedFields is what the records that have names in them are made of: so many numbers
// of two bytes, then so many names, then so many numbers of four.
//
// They are read here and not by dnsmessage, which refuses a name with a dot inside a
// label, since the text it keeps a name as cannot tell that dot from the ones between
// labels. The mailbox of a zone has one where its address has one before the @, and a
// service on a network is named in words.
var namedFields = map[dnsmessage.Type]struct{ short, names, long int }{
	dnsmessage.TypeCNAME: {names: 1},
	dnsmessage.TypeNS:    {names: 1},
	dnsmessage.TypePTR:   {names: 1},
	dnsmessage.TypeMX:    {short: 1, names: 1},
	dnsmessage.TypeSRV:   {short: 3, names: 1},
	dnsmessage.TypeSOA:   {names: 2, long: 5},
}

// namedValue is the value of a record in msg with a name in it, as dig writes it, with
// its rank, and false for one whose bytes are not of its type.
func namedValue(msg, data []byte, code dnsmessage.Type) (value string, rank uint16, ok bool) {
	has := namedFields[code]
	if len(data) < 2*has.short {
		return "", 0, false
	}
	var fields []string
	for i := range has.short {
		n := binary.BigEndian.Uint16(data)
		if i == 0 {
			rank = n
		}
		fields, data = append(fields, strconv.FormatUint(uint64(n), 10)), data[2:]
	}
	for range has.names {
		name, rest, ok := nameIn(msg, data)
		if !ok {
			return "", 0, false
		}
		fields, data = append(fields, name), rest
	}
	if len(data) != 4*has.long {
		return "", 0, false
	}
	for ; len(data) > 0; data = data[4:] {
		fields = append(fields, strconv.FormatUint(uint64(binary.BigEndian.Uint32(data)), 10))
	}
	return strings.Join(fields, " "), rank, true
}

const (
	// dnsNameMax is the longest a name is, its labels with the length of each and the
	// empty one it ends with.
	dnsNameMax = 255
	// dnsPointers is how many times a name is followed to another part of the answer.
	// Two pointers can point at each other.
	dnsPointers = 10
)

// nameIn is the name that data begins with, as text, and what comes after it. The end of
// a name may be a pointer to where msg has it already.
func nameIn(msg, data []byte) (name string, rest []byte, ok bool) {
	var b strings.Builder
	at, size, pointers := data, 1, 0
	for len(at) > 0 {
		n := int(at[0])
		switch {
		case n == 0:
			if pointers == 0 {
				rest = at[1:]
			}
			if b.Len() == 0 {
				return ".", rest, true
			}
			return b.String(), rest, true
		case n < 0x40:
			if size += 1 + n; size > dnsNameMax || len(at) < 1+n {
				return "", nil, false
			}
			b.WriteString(strings.ReplaceAll(escaped(string(at[1:1+n])), ".", `\.`) + ".")
			at = at[1+n:]
		case n >= 0xc0 && len(at) > 1:
			if pointers == 0 {
				rest = at[2:]
			}
			to := (n&0x3f)<<8 | int(at[1])
			if pointers++; pointers > dnsPointers || to >= len(msg) {
				return "", nil, false
			}
			at = msg[to:]
		default:
			return "", nil, false
		}
	}
	return "", nil, false
}

// caaValue is a CAA record's: its flags, the length of its tag, the tag, and the
// value up to the end.
func caaValue(data []byte) (string, bool) {
	if len(data) < 2 || data[1] == 0 || len(data) < 2+int(data[1]) {
		return "", false
	}
	tag, value := data[2:2+int(data[1])], data[2+int(data[1]):]
	return fmt.Sprintf("%d %s %q", data[0], escaped(string(tag)), value), true
}

// nameText is a name from an answer as text.
func nameText(n dnsmessage.Name) string { return escaped(n.String()) }

// escaped is s with every byte that does not print written \DDD, as a zone file
// writes it. A label can hold any byte, and one a terminal's cleaner dropped would
// leave a name that reads as another.
func escaped(s string) string {
	var b strings.Builder
	for i := range len(s) {
		switch c := s[i]; {
		case c == '\\':
			b.WriteString(`\\`)
		case c > ' ' && c < 0x7f:
			b.WriteByte(c)
		default:
			fmt.Fprintf(&b, `\%03d`, c)
		}
	}
	return b.String()
}

// folded is a name as two are compared, since DNS does not tell case apart.
func folded(n dnsmessage.Name) string { return strings.ToLower(n.String()) }

// failedAt is err said of the lookup of name at addr, in the type a resolver's own
// failure has.
func failedAt(addr, name string, err error) error {
	return &stdnet.DNSError{UnwrapErr: err, Err: err.Error(), Name: name, Server: addr, IsTimeout: noanswer.Is(err)}
}
