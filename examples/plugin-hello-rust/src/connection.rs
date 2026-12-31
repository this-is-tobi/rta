//! The plugin's side of the protocol, for any plugin: docs/40-plugins/26-the-plugin-protocol.md.

use std::io::{self, Read, Write};
use std::os::fd::FromRawFd;
use std::os::unix::net::UnixStream;
use std::sync::{Arc, Mutex};
use std::{env, thread};

use prost::Message;

use crate::rta::{
    CallRequest, CallResponse, DescribeResponse, Plugin, SuggestRequest, SuggestResponse,
};

/// What makes one plugin different from another.
pub trait Handlers: Send + Sync + 'static {
    fn plugin(&self) -> Plugin;
    /// Runs a capability.
    fn call(&self, request: CallRequest) -> CallResponse;
    /// Says what an input declared with `has_suggest` could be.
    fn suggest(&self, request: SuggestRequest) -> Vec<String>;
}

const DESCRIBE: u8 = 1;
const CALL: u8 = 2;
const SUGGEST: u8 = 4;
const CANCEL: u8 = 5;
const ANSWER: u8 = 0x80;
const FAULT: u8 = 0xff;

/// Answers rta until it closes the connection.
pub fn serve(handlers: impl Handlers) -> io::Result<()> {
    if env::var("RTA_PLUGIN").as_deref() != Ok("fd:3") {
        return Err(io::Error::other(
            "rta starts this program, and it needs one that sets RTA_PLUGIN to fd:3",
        ));
    }
    let mut rta = inherited()?;
    let answers = Arc::new(Mutex::new(rta.try_clone()?));
    let handlers = Arc::new(handlers);

    while let Some((kind, call, message)) = read(&mut rta)? {
        // A capability that takes long would look, as it goes, at a flag that is set here.
        if kind == CANCEL {
            continue;
        }
        let (handlers, answers) = (handlers.clone(), answers.clone());
        // On a thread of its own: rta asks for several things at once.
        thread::spawn(move || {
            let (kind, body) = match answer(&*handlers, kind, &message) {
                Ok(body) => (kind | ANSWER, body),
                Err(reason) => (FAULT, reason.into_bytes()),
            };
            // An answer that cannot be written is one that nobody waits for: rta has gone.
            let _ = write(&mut answers.lock().unwrap(), kind, call, &body);
        });
    }
    Ok(())
}

/// The connection rta left open at descriptor 3, at a descriptor that the programs this
/// one starts are not given.
fn inherited() -> io::Result<UnixStream> {
    // SAFETY: rta says it is there, and nothing else here uses it.
    let given = unsafe { UnixStream::from_raw_fd(3) };
    given.try_clone()
}

fn answer(handlers: &impl Handlers, kind: u8, message: &[u8]) -> Result<Vec<u8>, String> {
    let unread = |e: prost::DecodeError| e.to_string();
    Ok(match kind {
        DESCRIBE => {
            let plugin = Some(handlers.plugin());
            DescribeResponse { plugin, protocol: 1 }.encode_to_vec()
        }
        CALL => {
            let request = CallRequest::decode(message).map_err(unread)?;
            handlers.call(request).encode_to_vec()
        }
        SUGGEST => {
            let request = SuggestRequest::decode(message).map_err(unread)?;
            SuggestResponse { values: handlers.suggest(request) }.encode_to_vec()
        }
        _ => return Err(format!("this plugin does not know a request of kind {kind}")),
    })
}

/// A frame is the size of its message, its kind, the number of its call, and the message.
const HEAD: usize = 9;

/// Reads one frame, or nothing where rta has closed the connection.
fn read(rta: &mut UnixStream) -> io::Result<Option<(u8, u32, Vec<u8>)>> {
    let mut head = [0; HEAD];
    match rta.read_exact(&mut head) {
        Err(e) if e.kind() == io::ErrorKind::UnexpectedEof => return Ok(None),
        other => other?,
    }
    let number =
        |at: usize| u32::from_be_bytes([head[at], head[at + 1], head[at + 2], head[at + 3]]);
    let mut message = vec![0; number(0) as usize];
    rta.read_exact(&mut message)?;
    Ok(Some((head[4], number(5), message)))
}

fn write(rta: &mut UnixStream, kind: u8, call: u32, message: &[u8]) -> io::Result<()> {
    let mut frame = Vec::with_capacity(HEAD + message.len());
    frame.extend((message.len() as u32).to_be_bytes());
    frame.push(kind);
    frame.extend(call.to_be_bytes());
    frame.extend(message);
    rta.write_all(&frame)
}
