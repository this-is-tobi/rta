"""A complete rta plugin: the one in ../plugin-hello, in Python.

    ./build.sh
    cp dist/rta-plugin-hello ~/.local/bin/ && rta plugin trust hello

The build is one archive with all it needs but Python, which is what rta runs a copy of. To start
one of your own, copy this folder with the proto folder of rta's repository in it, and name that
one in build.sh.
"""

import connection
from rta.v1 import plugin_pb2 as rta
from rta.v1 import view_pb2 as view

LANGUAGES = {"en": "Hello", "es": "Hola", "fr": "Bonjour", "ja": "こんにちは"}

PLUGIN = rta.Plugin(
    name="hello",
    summary="A worked example of an rta plugin",
    version="0.1.0",
    capabilities=[
        rta.Capability(
            id="hello.greet",
            summary="Greet somebody, in a language of your choosing",
            description="Prints a greeting. It exists to show the smallest complete capability: "
            "typed inputs, a returned view, and no knowledge of which surface is asking.",
            # The claim that this changes nothing, which is what lets an agent call it unasked.
            safety=rta.SAFETY_READ,
            idempotent=True,
            inputs=[
                rta.Field(name="name", type=rta.FIELD_TYPE_STRING, help="who to greet",
                          required=True, positional=True),
                rta.Field(name="lang", type=rta.FIELD_TYPE_STRING, help="language code",
                          default=rta.Value(string_value="en"), has_suggest=True),
                rta.Field(name="shout", type=rta.FIELD_TYPE_BOOL, help="upper-case the result"),
            ],
            # Every restriction above, by name: an rta that does not know one refuses the
            # capability instead of passing over it.
            requires=["inputs.required"],
        ),
        rta.Capability(
            id="hello.languages",
            summary="List the languages this plugin knows",
            description="Returns a table, so that the example covers more than one view type. rta "
            "renders it as a bordered table in a terminal, as rows in the TUI, as CSV when that is "
            "the format asked for, and as structured JSON to an agent — from this one value.",
            agent="The language codes this plugin greets in, each with its greeting.",
            safety=rta.SAFETY_READ,
            idempotent=True,
        ),
    ],
)


def greet(values):
    lang = values["lang"].string_value
    if lang not in LANGUAGES:
        return rta.CallResponse(error=view.Error(
            # For a script to branch on.
            code="hello.unknownlang",
            message=f'no greeting for language "{lang}"',
            hint="known languages: " + ", ".join(LANGUAGES),
            # The box a form opens on again, and the argument an agent sends again.
            input="lang",
        ))
    greeting = f"{LANGUAGES[lang]}, {values['name'].string_value}!"
    if values["shout"].bool_value:
        greeting = greeting.upper()
    return rta.CallResponse(view=view.View(text=view.Text(body=greeting)))


def languages(_values):
    return rta.CallResponse(view=view.View(table=view.Table(
        columns=[view.Column(name="Code"), view.Column(name="Greeting")],
        rows=[view.Row(cells=entry) for entry in LANGUAGES.items()],
        total=len(LANGUAGES),
    )))


def suggest(_request):
    """Asked for when somebody completes the input, so it can be what exists right now. The text
    after a tab describes the value."""
    return [f"{code}\t{word}" for code, word in LANGUAGES.items()]


connection.serve(PLUGIN, {"hello.greet": greet, "hello.languages": languages}, suggest)
