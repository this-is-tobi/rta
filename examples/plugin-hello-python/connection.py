"""The plugin's side of the protocol, for any plugin: docs/40-plugins/26-the-plugin-protocol.md."""

import os
import socket
import struct
import sys

from rta.v1 import plugin_pb2 as rta
from rta.v1 import view_pb2 as view

DESCRIBE, CALL, SUGGEST, CANCEL = 1, 2, 4, 5
ANSWER, FAULT = 0x80, 0xFF

# A frame is the size of its message, its kind, the number of its call, and the message.
HEAD = struct.Struct(">IBI")


def serve(plugin, capabilities, suggest):
    """Answers rta until it closes the connection. capabilities has the function that runs each,
    which takes the values it was called with."""
    if os.environ.pop("RTA_PLUGIN", "") != "fd:3":
        sys.exit("rta starts this program, and it needs one that sets RTA_PLUGIN to fd:3")
    host = socket.socket(fileno=3)
    # Kept from the programs this one starts.
    host.set_inheritable(False)

    def answer(kind, message):
        if kind == DESCRIBE:
            return rta.DescribeResponse(plugin=plugin, protocol=1)
        if kind == CALL:
            return run(capabilities, rta.CallRequest.FromString(message))
        if kind == SUGGEST:
            return rta.SuggestResponse(values=suggest(rta.SuggestRequest.FromString(message)))
        raise ValueError(f"this plugin does not know a request of kind {kind}")

    # Calls are taken one at a time, in the order they come: a plugin whose calls wait for
    # something would run each on a thread, and write its answer under a lock.
    stream = host.makefile("rb")
    while header := stream.read(HEAD.size):
        size, kind, call = HEAD.unpack(header)
        message = stream.read(size)
        if kind == CANCEL:
            continue
        try:
            kind, body = kind | ANSWER, answer(kind, message).SerializeToString()
        except Exception as failed:
            kind, body = FAULT, str(failed).encode()
        host.sendall(HEAD.pack(len(body), kind, call) + body)


def run(capabilities, request):
    """What a capability raises is a failure somebody reads, and not one of the connection."""
    try:
        return capabilities[request.capability_id](request.values)
    except Exception as failed:
        return rta.CallResponse(error=view.Error(
            code=f"{request.capability_id}.failed", message=f"{type(failed).__name__}: {failed}"))
