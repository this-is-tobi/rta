//! A complete rta plugin: the one in ../../plugin-hello, in Rust.
//!
//! ```text
//! cargo build --release --locked
//! cp target/release/rta-plugin-hello ~/.local/bin/ && rta plugin trust hello
//! ```
//!
//! To start one of your own, copy this folder with the `proto` folder of rta's repository in it,
//! and name that one in build.rs.

mod connection;

/// The messages, which build.rs makes of rta's .proto files.
#[expect(dead_code, reason = "a plugin uses the ones it needs")]
mod rta {
    include!(concat!(env!("OUT_DIR"), "/rta.v1.rs"));
}

use std::process::ExitCode;

use rta::{
    CallRequest, CallResponse, Capability, Column, Error, Field, FieldType, Plugin, Row, Safety,
    SuggestRequest, Table, Text, Value, View, call_response::Result as Outcome, value, view,
};

const LANGUAGES: [(&str, &str); 4] =
    [("en", "Hello"), ("es", "Hola"), ("fr", "Bonjour"), ("ja", "こんにちは")];

fn main() -> ExitCode {
    match connection::serve(Hello) {
        Ok(()) => ExitCode::SUCCESS,
        Err(e) => {
            eprintln!("{e}");
            ExitCode::FAILURE
        }
    }
}

struct Hello;

impl connection::Handlers for Hello {
    fn plugin(&self) -> Plugin {
        Plugin {
            name: "hello".into(),
            summary: "A worked example of an rta plugin".into(),
            version: env!("CARGO_PKG_VERSION").into(),
            capabilities: vec![
                Capability {
                    id: "hello.greet".into(),
                    summary: "Greet somebody, in a language of your choosing".into(),
                    description: "Prints a greeting. It exists to show the smallest complete \
                        capability: typed inputs, a returned view, and no knowledge of which \
                        surface is asking."
                        .into(),
                    // The claim that this changes nothing, which is what lets an agent call it
                    // unasked.
                    safety: Safety::Read.into(),
                    idempotent: true,
                    inputs: vec![
                        Field {
                            name: "name".into(),
                            r#type: FieldType::String.into(),
                            help: "who to greet".into(),
                            required: true,
                            positional: true,
                            ..Default::default()
                        },
                        Field {
                            name: "lang".into(),
                            r#type: FieldType::String.into(),
                            help: "language code".into(),
                            default: Some(Value {
                                kind: Some(value::Kind::StringValue("en".into())),
                            }),
                            has_suggest: true,
                            ..Default::default()
                        },
                        Field {
                            name: "shout".into(),
                            r#type: FieldType::Bool.into(),
                            help: "upper-case the result".into(),
                            ..Default::default()
                        },
                    ],
                    // Every restriction above, by name: an rta that does not know one refuses
                    // the capability instead of passing over it.
                    requires: vec!["inputs.required".into()],
                    ..Default::default()
                },
                Capability {
                    id: "hello.languages".into(),
                    summary: "List the languages this plugin knows".into(),
                    description: "Returns a table, so that the example covers more than one view \
                        type. rta renders it as a bordered table in a terminal, as rows in the \
                        TUI, as CSV when that is the format asked for, and as structured JSON to \
                        an agent — from this one value."
                        .into(),
                    agent: "The language codes this plugin greets in, each with its greeting."
                        .into(),
                    safety: Safety::Read.into(),
                    idempotent: true,
                    ..Default::default()
                },
            ],
            ..Default::default()
        }
    }

    fn call(&self, request: CallRequest) -> CallResponse {
        let result = match request.capability_id.as_str() {
            "hello.greet" => greet(&request),
            "hello.languages" => languages(),
            id => Outcome::Error(Error {
                code: format!("{id}.failed"),
                message: format!("this plugin has no capability {id}"),
                ..Default::default()
            }),
        };
        CallResponse { result: Some(result), ..Default::default() }
    }

    // Asked for when somebody completes the input, so it can be what exists right now. The text
    // after a tab describes the value.
    fn suggest(&self, _: SuggestRequest) -> Vec<String> {
        LANGUAGES.iter().map(|(code, word)| format!("{code}\t{word}")).collect()
    }
}

fn greet(request: &CallRequest) -> Outcome {
    let given = |name| request.values.get(name).and_then(|value| value.kind.as_ref());
    let text = |name| match given(name) {
        Some(value::Kind::StringValue(text)) => text.as_str(),
        _ => "",
    };
    let lang = text("lang");
    let Some((_, word)) = LANGUAGES.iter().find(|(code, _)| *code == lang) else {
        return Outcome::Error(Error {
            // For a script to branch on.
            code: "hello.unknownlang".into(),
            message: format!("no greeting for language {lang:?}"),
            hint: format!("known languages: {}", LANGUAGES.map(|(code, _)| code).join(", ")),
            // The box a form opens on again, and the argument an agent sends again.
            input: "lang".into(),
            ..Default::default()
        });
    };
    let mut body = format!("{word}, {}!", text("name"));
    if let Some(value::Kind::BoolValue(true)) = given("shout") {
        body = body.to_uppercase();
    }
    shown(view::Kind::Text(Text { body, ..Default::default() }))
}

fn languages() -> Outcome {
    let column = |name: &str| Column { name: name.into(), ..Default::default() };
    shown(view::Kind::Table(Table {
        columns: vec![column("Code"), column("Greeting")],
        rows: LANGUAGES
            .iter()
            .map(|(code, word)| Row {
                cells: vec![code.to_string(), word.to_string()],
                ..Default::default()
            })
            .collect(),
        total: LANGUAGES.len() as i32,
        ..Default::default()
    }))
}

fn shown(kind: view::Kind) -> Outcome {
    Outcome::View(View { kind: Some(kind) })
}
