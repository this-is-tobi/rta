# The plugin protocol

How rta and a plugin speak to each other, for somebody writing a plugin in a language other than Go. In Go, `sdk.Serve(Plugin())` does all of this page and [Writing a plugin](./20-writing-a-plugin.md) is the one to read.

A plugin is a program that rta starts with a connection already open. rta asks it four things over that connection, and the first is what it declares. What crosses is the [protobuf](https://protobuf.dev) messages of [`plugin.proto`](../../proto/rta/v1/plugin.proto) and [`view.proto`](../../proto/rta/v1/view.proto), whose comments say what every field means, each behind a header of nine bytes. So a language needs a protobuf library and a way to use a descriptor it was handed, and nothing else.

What it does without is what the Go SDK adds on the plugin's side of the connection: the [conformance suite](./24-testing-and-publishing.md#testing), the helpers that name an input the way its reader reaches it, and the ones that check a server's certificate and follow the operator's proxy.

## How it is started

- `RTA_PLUGIN` is `fd:3` in the environment: descriptor 3 is the connection, a stream socket that is already connected. Any other value, or none, is somebody who ran the program by hand or an rta too old for it. Say so on stderr and exit with a status other than 0; rta shows its reader what you wrote.
- Keep descriptor 3 from the programs you start, the first one included. One that inherits it holds your connection open and can answer in your name.
- The connection closing is how you are told to end. Finish within two seconds: after that rta kills you, and everything you started that is still in your process group.
- stdin is `/dev/null`. What you write to stdout or stderr reaches no terminal, and [the last of it is shown when you fail](./23-safety-and-credentials.md#what-rta-does-to-your-process). The rest of that list holds in every language: the filtered environment, the sandbox, one process for every call.

## A frame

Every message, in both directions, is one frame:

| Bytes | What | How |
|---|---|---|
| 4 | The size of the message, without this header | Unsigned, big-endian |
| 1 | The kind | See below |
| 4 | The number of the call | Unsigned, big-endian |
| the size | The message | Protobuf |

rta asks, and you answer with the same number and with the kind of the request plus `0x80`:

| Kind | Asks | The message | The answer's kind | The answer |
|---|---|---|---|---|
| `1` | What you declare | `DescribeRequest` | `0x81` | `DescribeResponse` |
| `2` | Run a capability | `CallRequest` | `0x82` | `CallResponse` |
| `3` | The current values of a record, to edit | `PrefillRequest` | `0x83` | `PrefillResponse` |
| `4` | What an input could be | `SuggestRequest` | `0x84` | `SuggestResponse` |
| `5` | Stop working on the call of this number | None | | |

`0xff` answers any request that makes no sense to you, with a sentence in UTF-8 and no protobuf. An operation that failed is not that: it is an `Error` in the answer, with a code and a hint, and it is what a person or an agent reads.

- **Every request is answered once**, the one you were told to stop included, with whatever it came to. rta reads past that answer.
- **Calls come side by side.** A dashboard asks for all its tiles at once. You may answer in any order, or take one at a time, and then a slow call holds up the ones behind it and you hear of a stop once it is over.
- **`3` and `4` are asked only for what you declared**, a capability with `has_prefill` or an input with `has_suggest`. A plugin with neither can leave them out.
- **A kind you do not know is answered with `0xff`.** The numbers `0x20` and `0x40` are kept for later and refused until then.

## The limits

| | |
|---|---|
| The first answer, from the start of the process | 5 seconds |
| `DescribeResponse` | 512 KiB |
| `PrefillResponse`, `SuggestResponse` | 16 MiB |
| `CallResponse` to an agent | 8 MiB, or what the operator said with `rta mcp serve --max-result` |
| `CallResponse` to a person | 2 GiB |
| The sentence of a `0xff` | 64 KiB |
| A request, which carries what somebody piped in | 68 MiB |
| Calls you were told to stop and have not answered | 1000 |

An answer over its limit fails that call and says how large it was. An answer to a call nobody made, a second answer to one, one of the wrong kind, or an open descriptor sent beside the bytes ends the connection and the process with it, since nothing after it can be trusted to be what it says. So does the last limit of the table. The next call starts a new process.

## What to declare

`protocol` in both messages of the first call is the version of this page, `1`. Send it, so that a later addition is used only between two sides that know it.

`requires` on a capability names every restriction it makes, and here nobody fills it in for you. A field that rta does not know is passed over, which is right for a heading and wrong for a rule: the call that the field forbids would be made. An rta that finds a name here it does not know refuses the capability instead. Name each of these that you set: `needs_grant`, `human_only`, `scope`, `scope_also`, `reveals`, `host_specific`, `no_preview`, and of any input `inputs.local`, `inputs.required`, `inputs.options`, `inputs.min`, `inputs.max`, `inputs.widens`, `inputs.endpoint`, `inputs.live`.

rta holds the declaration to the rules it holds a Go plugin to, and refuses to load one that breaks them, with a sentence that says which.

## A plugin in Python

This one declares `hello.greet` and answers it. It is a whole plugin, and it is run against rta by rta's own tests.

```python
import os
import socket
import struct
import sys

from rta.v1 import plugin_pb2 as rta
from rta.v1 import view_pb2 as view

DESCRIBE, CALL, ANSWER, FAULT = 1, 2, 0x80, 0xFF

if os.environ.pop("RTA_PLUGIN", "") != "fd:3":
    sys.exit("rta starts this program, and it needs one that sets RTA_PLUGIN to fd:3")
host = socket.socket(fileno=3)
host.set_inheritable(False)

HELLO = rta.Plugin(name="hello", summary="Says hello", version="0.1.0", capabilities=[
    rta.Capability(
        id="hello.greet", summary="Say hello to somebody", safety=rta.SAFETY_READ,
        inputs=[rta.Field(name="name", type=rta.FIELD_TYPE_STRING, help="who to greet",
                          required=True, positional=True)],
        requires=["inputs.required"]),
])


def greet(request):
    name = request.values["name"].string_value
    return rta.CallResponse(view=view.View(text=view.Text(body=f"Hello, {name}")))


def answer(kind, message):
    if kind == DESCRIBE:
        return kind | ANSWER, rta.DescribeResponse(plugin=HELLO, protocol=1).SerializeToString()
    if kind == CALL:
        return kind | ANSWER, greet(rta.CallRequest.FromString(message)).SerializeToString()
    return FAULT, f"this plugin does not know a request of kind {kind}".encode()


stream = host.makefile("rb")
while header := stream.read(9):
    size, kind, number = struct.unpack(">IBI", header)
    message = stream.read(size)
    if kind == 5:  # calls are taken one at a time, so the one to stop is over
        continue
    kind, body = answer(kind, message)
    host.sendall(struct.pack(">IBI", len(body), kind, number) + body)
```

The two modules it imports come out of the `.proto` files, which are in rta's repository:

```bash
protoc -I rta/proto --python_out=app rta/v1/plugin.proto rta/v1/view.proto
```

**Ship one file.** What an operator approves is the digest of one file, and rta runs a copy of it in a directory of its own, so a module that lay beside it is not there. In Python the one file is a zip archive with the plugin, the two modules and the protobuf library in it, the plugin's own file named `__main__.py`:

```bash
pip install --target app protobuf
python3 -m zipapp app -p "/usr/bin/env python3" -o rta-plugin-hello
```

The interpreter stays outside, and the digest says nothing of it or of the libraries installed with it: the operator trusts the ones on their machine. A language that compiles to one binary leaves nothing outside.

Put the file on your `$PATH` and approve it, again after each build:

```bash
rta plugin trust hello
rta hello greet world
```

`rta plugin dev` and `rta plugin new` are for Go. [Publishing](./24-testing-and-publishing.md#publishing-it) is the same for every language: `rta plugin manifest` runs the program and writes down what it declares.

## Related

- [Safety, credentials and what rta does to your process](./23-safety-and-credentials.md) — the claims a capability makes, which are the same in every language

## Next

[Testing, conventions and publishing](./24-testing-and-publishing.md) — how a plugin reaches an index.
