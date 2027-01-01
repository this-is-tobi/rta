# The plugin protocol

How rta and a plugin speak to each other, for somebody writing a plugin in a language other than Go. In Go, `sdk.Serve(Plugin())` does all of this page and [Writing a plugin](./20-writing-a-plugin.md) is the one to read.

A plugin is a program that rta starts with a connection already open. rta asks it four things over that connection, and the first is what it declares. What crosses is the [protobuf](https://protobuf.dev) messages of [`plugin.proto`](../../proto/rta/v1/plugin.proto) and [`view.proto`](../../proto/rta/v1/view.proto), whose comments say what every field means, each behind a header of nine bytes. So a language needs a protobuf library and a way to use a descriptor it was handed, and nothing else.

What it does without is what the Go SDK adds on the plugin's side of the connection: the [conformance suite](./24-testing-and-publishing.md#testing), the helpers that name an input the way its reader reaches it, and the ones that check a server's certificate and follow the operator's proxy.

## How it is started

- `RTA_PLUGIN` is `fd:3` in the environment: descriptor 3 is the connection, a stream socket that is already connected. Any other value, or none, is somebody who ran the program by hand or an rta too old for it. Say so on stderr and exit with a status other than 0; rta shows its reader what you wrote.
- Keep descriptor 3 from the programs you start, the first one included. One that inherits it holds your connection open and can answer in your name.
- The connection closing is how you are told to end. Stop the calls that run, let them undo what they began, and finish within two seconds: after that rta kills you, and everything you started that is still in your process group.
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

- **Every request is answered once**, the one you were told to stop included, with whatever it came to. rta reads past that answer. Where the call came through a forward and says `tunnel_stays`, the forward is there until that answer, for two seconds at most, so a statement can still be stopped through it. An rta that has to end sooner ends your process ahead of the forward, whose port is anybody's from then on.
- **Calls come side by side.** A dashboard asks for all its tiles at once. You may answer in any order, or take one at a time, and then a slow call holds up the ones behind it and you hear of a stop once it is over.
- **`3` and `4` are asked only for what you declared**, a capability with `has_prefill` or an input with `has_suggest`. A plugin with neither can leave them out.
- **A kind you do not know is answered with `0xff`.** The numbers `0x20` and `0x40` are kept for later and refused until then.

## The limits

| | |
|---|---|
| The first answer, from the start of the process | 5 seconds |
| `DescribeResponse` | 512 KiB |
| Capabilities in it, and programs | 1000, and 16 |
| `PrefillResponse`, `SuggestResponse` | 16 MiB |
| `CallResponse` to an agent | 8 MiB, or what the operator said with `rta mcp serve --max-result` |
| `CallResponse` to a person | 2 GiB |
| The sentence of a `0xff` | 64 KiB |
| A request, which carries what somebody piped in | 68 MiB |
| Calls you were told to stop and have not answered | 1000 |

An answer over its limit fails that call and says how large it was, or how many it lists. An answer to a call nobody made, a second answer to one, one of the wrong kind, or an open descriptor sent beside the bytes ends the connection and the process with it, since nothing after it can be trusted to be what it says. So does the last limit of the table. The next call starts a new process.

## What to declare

`protocol` in both messages of the first call is the version of this page, `1`. Send it, so that a later addition is used only between two sides that know it.

`requires` on a capability names every restriction it makes, and here nobody fills it in for you. A field that rta does not know is passed over, which is right for a heading and wrong for a rule: the call that the field forbids would be made. An rta that finds a name here it does not know refuses the capability instead. Name each of these that you set: `needs_grant`, `human_only`, `scope`, `scope_also`, `reveals`, `host_specific`, `no_preview`, and of any input `inputs.local`, `inputs.required`, `inputs.options`, `inputs.min`, `inputs.max`, `inputs.widens`, `inputs.endpoint`, `inputs.live`.

Say the same at every start. rta keeps the first declaration of a file and refuses the plugin, as `plugin.declaration.changed`, when a later one differs. Only the order of the capabilities is free: a default that reads the time or the environment, or options listed in the order a map gave them, is another declaration.

rta holds the declaration to the rules it holds a Go plugin to, and refuses to load one that breaks them, with a sentence that says which.

## A plugin in TypeScript, Rust or Python

The [example in Go](../../examples/plugin-hello/main.go) is there in three more languages. rta's own tests run each of them and hold it to the one in Go: the same declaration, and the same answer to every call.

| | What reads the messages | The one file it builds |
|---|---|---|
| [TypeScript](../../examples/plugin-hello-typescript/src/main.ts) | `@bufbuild/protobuf`, with code that `buf` generates | A script for Bun 1.5 or later, and one for Node 22 or later, 0.15 MB each |
| [Rust](../../examples/plugin-hello-rust/src/main.rs) | `prost`, with code that its `build.rs` generates | A binary, 0.4 MB |
| [Python](../../examples/plugin-hello-python/__main__.py) | `protobuf`, with code that `protoc` generates | A zip archive for Python 3.10 or later, 0.5 MB |

Each is the plugin in one file and the connection in another, which is the same for every plugin: copy it, and write only the first. The top of the first says how to build it, and `make examples` builds all three. In TypeScript this is most of [the connection](../../examples/plugin-hello-typescript/src/connection.ts):

```ts
/** Answers rta until it closes the connection. */
export async function serve(handlers: Handlers): Promise<void> {
  if (process.env.RTA_PLUGIN !== "fd:3") {
    console.error("rta starts this program, and it needs one that sets RTA_PLUGIN to fd:3");
    process.exit(1);
  }
  if (process.versions.bun && Bun.semver.order(Bun.version, "1.5.0") < 0) {
    // An earlier one takes over no connection that is open already, and says nothing of it.
    console.error(`this plugin needs Bun 1.5 or later, and this is ${Bun.version}`);
    process.exit(1);
  }
  delete process.env.RTA_PLUGIN;
  // Bun keeps the descriptors it was started with from the programs it starts, as Node does.
  const rta = new Socket({ fd: 3, readable: true, writable: true });
  const running = new Map<number, AbortController>();

  for await (const { kind, call, message } of frames(rta)) {
    if (kind === CANCEL) {
      running.get(call)?.abort();
      continue;
    }
    const stop = new AbortController();
    running.set(call, stop);
    // Not waited for: rta asks for several things at once.
    void answer(handlers, kind, message, stop.signal)
      .then((body) => rta.write(frame(kind | ANSWER, call, body)))
      .catch((failed) => rta.write(frame(FAULT, call, Buffer.from(reason(failed)))))
      .finally(() => running.delete(call));
  }
  for (const stop of running.values()) stop.abort();
}

// ...

// A frame is the size of its message, its kind, the number of its call, and the message.
const HEAD = 9;

function frame(kind: number, call: number, message: Uint8Array): Buffer {
  const head = Buffer.alloc(HEAD);
  head.writeUInt32BE(message.length, 0);
  head.writeUInt8(kind, 4);
  head.writeUInt32BE(call, 5);
  return Buffer.concat([head, message]);
}

async function* frames(rta: Socket) {
  let chunks: Buffer[] = [];
  let held = 0;
  let wanted = HEAD;
  for await (const chunk of rta) {
    chunks.push(chunk);
    held += chunk.length;
    if (held < wanted) continue;
    let bytes = Buffer.concat(chunks);
    while (bytes.length >= HEAD) {
      wanted = HEAD + bytes.readUInt32BE(0);
      if (bytes.length < wanted) break;
      yield { kind: bytes.readUInt8(4), call: bytes.readUInt32BE(5), message: bytes.subarray(HEAD, wanted) };
      bytes = bytes.subarray(wanted);
      wanted = HEAD;
    }
    chunks = [bytes];
    held = bytes.length;
  }
}
```

What a plugin declares and answers is the messages themselves, so a field of `plugin.proto` is there under its own name: `needs_grant` is `needsGrant` in TypeScript, and the same in Rust and Python as in the file.

## Ship one file

What an operator approves is the digest of one file, and rta runs a copy of it in a directory of its own, so a module that lay beside it is not there. A language that compiles to a binary has that file already. For the others, put the libraries in it: `bun build` makes one script of a program in TypeScript, for Bun or for Node, and `zipapp` one archive of a program in Python.

The interpreter stays outside, and the digest says nothing of it: the operator trusts the one on their machine. It is found on their `PATH`, by a first line such as `#!/usr/bin/env bun`. On Linux with [`confine: strict`](./10-plugins.md#confinement) a plugin starts no program of the home directory, so an interpreter that `mise`, `nvm` or Bun's own installer put there does not run it, and one of the system does. Bun runs no script there at all, since it lists the folder the script is in, which strict refuses: ship the build for Node to such a machine. Or let `bun build --compile` put Bun itself in the file. That is about 135 MB, needs nothing on the machine, runs under strict, and the digest covers all of it.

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
