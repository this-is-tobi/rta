use std::error::Error;

fn main() -> Result<(), Box<dyn Error>> {
    // protox compiles the .proto files, so there is no protoc to install.
    let files = protox::compile(["rta/v1/plugin.proto"], ["../../proto"])?;
    prost_build::compile_fds(files)?;
    println!("cargo::rerun-if-changed=../../proto/rta/v1");
    Ok(())
}
