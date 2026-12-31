// The plugin's side of the protocol, for any plugin: docs/40-plugins/26-the-plugin-protocol.md.
import { Socket } from "node:net";
import { create, fromBinary, toBinary } from "@bufbuild/protobuf";
import {
  type CallRequest,
  CallRequestSchema,
  type CallResponse,
  CallResponseSchema,
  DescribeResponseSchema,
  type Plugin,
  type SuggestRequest,
  SuggestRequestSchema,
  SuggestResponseSchema,
} from "../gen/rta/v1/plugin_pb";

export interface Handlers {
  plugin: Plugin;
  /** Runs a capability. The signal is aborted when nobody waits for the answer any more. */
  call(request: CallRequest, stop: AbortSignal): CallResponse | Promise<CallResponse>;
  /** Says what an input declared with hasSuggest could be. */
  suggest(request: SuggestRequest, stop: AbortSignal): string[] | Promise<string[]>;
}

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

const DESCRIBE = 1, CALL = 2, SUGGEST = 4, CANCEL = 5;
const ANSWER = 0x80, FAULT = 0xff;

async function answer(handlers: Handlers, kind: number, message: Buffer, stop: AbortSignal): Promise<Uint8Array> {
  switch (kind) {
    case DESCRIBE:
      return toBinary(DescribeResponseSchema, create(DescribeResponseSchema, { plugin: handlers.plugin, protocol: 1 }));
    case CALL:
      return toBinary(CallResponseSchema, await run(handlers, fromBinary(CallRequestSchema, message), stop));
    case SUGGEST: {
      const values = await handlers.suggest(fromBinary(SuggestRequestSchema, message), stop);
      return toBinary(SuggestResponseSchema, create(SuggestResponseSchema, { values }));
    }
  }
  throw new Error(`this plugin does not know a request of kind ${kind}`);
}

// What a capability throws is a failure somebody reads, and not one of the connection.
async function run(handlers: Handlers, request: CallRequest, stop: AbortSignal): Promise<CallResponse> {
  try {
    return await handlers.call(request, stop);
  } catch (failed) {
    const value = { code: `${request.capabilityId}.failed`, message: reason(failed) };
    return create(CallResponseSchema, { result: { case: "error", value } });
  }
}

const reason = (failed: unknown) => (failed instanceof Error ? failed.message : String(failed));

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
