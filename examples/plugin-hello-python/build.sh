#!/bin/sh
# Builds dist/rta-plugin-hello: one file, with everything it needs but the interpreter.
set -eu
cd "$(dirname "$0")"
rm -rf app dist
mkdir app dist

python3 -m venv tools
tools/bin/pip install --quiet --require-hashes -r requirements-build.txt
tools/bin/python -m grpc_tools.protoc -I ../../proto --python_out=app rta/v1/plugin.proto rta/v1/view.proto

# For any platform, so without the part of the library that is in C: Python loads none of that
# from an archive, and the one file is then the same for every machine.
tools/bin/pip install --quiet --target app --platform any --only-binary=:all: --no-deps --require-hashes -r requirements.txt

cp __main__.py connection.py app
python3 -m zipapp app --compress --python '/usr/bin/env python3' --output dist/rta-plugin-hello
