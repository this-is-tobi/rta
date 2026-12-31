// Package frames carries the calls rta makes to a plugin, and their answers, over a
// connection that only the two of them hold.
//
// rta makes a pair of connected sockets, keeps one and hands the plugin the other as
// it starts it, at Descriptor. Nothing is on the disk and there is no address, so
// there is nobody else to keep off the connection: another program of the same user,
// an agent's shell among them, has no way onto it. That is what a certificate made by
// each side at each start was for.
//
// What crosses is frames. A frame is
//
//	size    4 bytes, big-endian: how long the message is
//	kind    1 byte: what the message is (Kind)
//	number  4 bytes, big-endian: which call it belongs to
//	message size bytes: one protobuf message of proto/rta/v1/plugin.proto
//
// rta sends a request with a number of its choice, and the plugin answers with that
// number when it is done, so calls run side by side and are answered in any order.
// The messages are the ones of PluginService, which stays the contract: this package
// is how its four calls travel, and nothing of what they mean.
//
// **The two sides are not equals.** A plugin is a stranger until somebody approves it,
// and its declaration is read before that. So the side that reads a plugin (Client)
// takes nothing on its word: no more of an answer than the call allows, no memory for
// a size before the bytes are there, and an answer that fits no call ends the
// connection. The side that reads rta (Serve) is spared all but the first.
package frames

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"time"

	"google.golang.org/protobuf/proto"
)

// How a plugin finds its connection: rta sets Variable to Value, which names the
// descriptor. A build from before this package looks for another value there and ends
// at once when it is not the one it knows, which is how rta tells one (pluginhost's
// older).
const (
	Descriptor = 3
	Variable   = "RTA_PLUGIN"
	Value      = "fd:3"
)

// Protocol is the version each side says it speaks in the first call and its answer
// (DescribeRequest, DescribeResponse). There is one. It is said so that an addition
// can be known to both sides before either uses it.
const Protocol = 1

// Grace is how long a plugin has to end once rta has closed the connection, which is how
// it is told to. rta kills one that is still there after it, and what that one started.
const Grace = 2 * time.Second

// Kind is what the message of a frame is.
type Kind uint8

// The requests rta makes. Cancel carries no message: rta does not wait for the answer
// to the call of that number any more. It is answered all the same, as every request
// is, with whatever the call came to.
const (
	Describe Kind = iota + 1
	Call
	Prefill
	Suggest
	Cancel
)

// Answer is what a request's kind has added to it in the answer. Fault is an answer to
// any of them that is a text and no message: the request made no sense to the plugin.
// An operation that failed is not one, and travels in the answer's own error.
//
// Part and Ask are not used, and nothing else may be: one more piece of an answer that
// is still coming, and a request by the plugin to rta. Both are refused until there is
// something for them to carry, and are written down so that it needs no new framing.
const (
	Answer Kind = 0x80
	Part   Kind = 0x40
	Ask    Kind = 0x20
	Fault  Kind = 0xff
)

// headSize is how long a frame is before its message.
const headSize = 4 + 1 + 4

// mostEver is the largest message there is, for a call that sets no limit.
const mostEver = math.MaxInt32

// mostFault is the longest text a Fault may carry.
const mostFault = 64 << 10

type head struct {
	size   uint32
	kind   Kind
	number uint32
}

// readHead reads the start of a frame. io.EOF is a connection that ended between two
// frames, and io.ErrUnexpectedEOF one that ended within this one.
func readHead(r io.Reader) (head, error) {
	var b [headSize]byte
	if _, err := io.ReadFull(r, b[:]); err != nil {
		return head{}, err
	}
	return head{binary.BigEndian.Uint32(b[:4]), Kind(b[4]), binary.BigEndian.Uint32(b[5:])}, nil
}

// atOnce is how much memory a message is given before any of it has arrived.
const atOnce = 1 << 20

// readMessage reads the size bytes of a message.
//
// A size is a claim until the bytes are there. Past atOnce the memory grows with what
// has arrived, so nine bytes from a plugin do not cost rta two gigabytes.
func readMessage(r io.Reader, size uint32) ([]byte, error) {
	if size <= atOnce {
		b := make([]byte, size)
		_, err := io.ReadFull(r, b)
		return b, within(err)
	}
	var b bytes.Buffer
	b.Grow(atOnce)
	_, err := io.CopyN(&b, r, int64(size))
	return b.Bytes(), within(err)
}

// skip reads past the size bytes of a message and keeps none of them.
func skip(r io.Reader, size uint32) error {
	_, err := io.CopyN(io.Discard, r, int64(size))
	return within(err)
}

// within is err for a read inside a frame, where the connection's end is never the
// ordinary one.
func within(err error) error {
	if errors.Is(err, io.EOF) {
		return io.ErrUnexpectedEOF
	}
	return err
}

// encode is one frame, whole, so that it is written in one go. A nil message is a
// frame without one.
func encode(kind Kind, number uint32, m proto.Message) ([]byte, error) {
	b := make([]byte, headSize, 512)
	if m != nil {
		var err error
		if b, err = (proto.MarshalOptions{}).MarshalAppend(b, m); err != nil {
			return nil, err
		}
	}
	return sealed(b, kind, number)
}

// sealed writes the head of the frame b holds, whose message is in place.
func sealed(b []byte, kind Kind, number uint32) ([]byte, error) {
	size := len(b) - headSize
	if size > mostEver {
		return nil, fmt.Errorf("a message of %d bytes is over the %d one may have", size, mostEver)
	}
	binary.BigEndian.PutUint32(b[:4], uint32(size)) //nolint:gosec // held to mostEver just above
	b[4] = byte(kind)
	binary.BigEndian.PutUint32(b[5:headSize], number)
	return b, nil
}
