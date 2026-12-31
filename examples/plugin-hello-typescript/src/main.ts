// A complete rta plugin: the one in ../../plugin-hello, in TypeScript.
//
//   bun install --frozen-lockfile --ignore-scripts && bun run build
//   cp dist/bun/rta-plugin-hello ~/.local/bin/ && rta plugin trust hello
//
// The build is one script with all it needs but Bun, which is what rta runs a copy of. The one in
// dist/node is the same for a machine that has Node instead. To start one of your own, copy this
// folder, and have the "generate" script in package.json read the messages from
// 'https://github.com/this-is-tobi/rta.git#subdir=proto' instead of ../../proto.
import { create, type MessageInitShape } from "@bufbuild/protobuf";
import { type CallRequest, type CallResponse, CallResponseSchema, FieldType, PluginSchema, Safety } from "../gen/rta/v1/plugin_pb";
import { ErrorSchema, ViewSchema } from "../gen/rta/v1/view_pb";
import { version } from "../package.json";
import { serve } from "./connection";

const languages = new Map([
  ["en", "Hello"],
  ["es", "Hola"],
  ["fr", "Bonjour"],
  ["ja", "こんにちは"],
]);

const plugin = create(PluginSchema, {
  name: "hello",
  summary: "A worked example of an rta plugin",
  version,
  capabilities: [
    {
      id: "hello.greet",
      summary: "Greet somebody, in a language of your choosing",
      description:
        "Prints a greeting. It exists to show the smallest complete capability: typed inputs, a returned " +
        "view, and no knowledge of which surface is asking.",
      // The claim that this changes nothing, which is what lets an agent call it unasked.
      safety: Safety.READ,
      idempotent: true,
      inputs: [
        { name: "name", type: FieldType.STRING, help: "who to greet", required: true, positional: true },
        {
          name: "lang",
          type: FieldType.STRING,
          help: "language code",
          default: { kind: { case: "stringValue", value: "en" } },
          hasSuggest: true,
        },
        { name: "shout", type: FieldType.BOOL, help: "upper-case the result" },
      ],
      // Every restriction above, by name: an rta that does not know one refuses the capability
      // instead of passing over it.
      requires: ["inputs.required"],
    },
    {
      id: "hello.languages",
      summary: "List the languages this plugin knows",
      description:
        "Returns a table, so that the example covers more than one view type. rta renders it as a bordered " +
        "table in a terminal, as rows in the TUI, as CSV when that is the format asked for, and as " +
        "structured JSON to an agent — from this one value.",
      agent: "The language codes this plugin greets in, each with its greeting.",
      safety: Safety.READ,
      idempotent: true,
    },
  ],
});

function greet({ values }: CallRequest): CallResponse {
  const text = (name: string) => {
    const kind = values[name]?.kind;
    return kind?.case === "stringValue" ? kind.value : "";
  };
  const lang = text("lang");
  const word = languages.get(lang);
  if (word === undefined) {
    return failed({
      // For a script to branch on.
      code: "hello.unknownlang",
      message: `no greeting for language "${lang}"`,
      hint: `known languages: ${[...languages.keys()].join(", ")}`,
      // The box a form opens on again, and the argument an agent sends again.
      input: "lang",
    });
  }
  const greeting = `${word}, ${text("name")}!`;
  const body = values.shout?.kind.value === true ? greeting.toUpperCase() : greeting;
  return shown({ kind: { case: "text", value: { body } } });
}

function listLanguages(): CallResponse {
  return shown({
    kind: {
      case: "table",
      value: {
        columns: [{ name: "Code" }, { name: "Greeting" }],
        rows: [...languages].map((cells) => ({ cells })),
        total: languages.size,
      },
    },
  });
}

const shown = (view: MessageInitShape<typeof ViewSchema>) =>
  create(CallResponseSchema, { result: { case: "view", value: create(ViewSchema, view) } });

const failed = (error: MessageInitShape<typeof ErrorSchema>) =>
  create(CallResponseSchema, { result: { case: "error", value: create(ErrorSchema, error) } });

void serve({
  plugin,
  call(request) {
    switch (request.capabilityId) {
      case "hello.greet":
        return greet(request);
      case "hello.languages":
        return listLanguages();
    }
    throw new Error(`this plugin has no capability ${request.capabilityId}`);
  },
  // Asked for when somebody completes the input, so it can be what exists right now. The text
  // after a tab describes the value.
  suggest: () => [...languages].map(([code, word]) => `${code}\t${word}`),
});
