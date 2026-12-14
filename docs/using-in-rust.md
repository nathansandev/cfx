# Using CFX from Rust

## Install with Cargo

From your application directory, add the crate from [GitHub](https://github.com/nathansandev/cfx/tree/main/rust).

```sh
cargo add cfx --git https://github.com/nathansandev/cfx.git --tag v0.2.0
```

Cargo finds the crate under `rust/`. The build script uses `sh` to resolve the
version. Save the [parsing example](#parse-configuration-from-memory) as
`src/main.rs` and run `cargo run`.

## Run the example

From the repository root, run the [bundled example](../rust/examples/) with
Cargo and a Rust toolchain that supports edition 2021.

```sh
cargo run --quiet --manifest-path rust/examples/Cargo.toml
```

The example prints `8080`.

## Project integration

The equivalent dependency in `Cargo.toml` is

```toml
[dependencies]
cfx = { git = "https://github.com/nathansandev/cfx.git", tag = "v0.2.0" }
```

For a local checkout, set the dependency to
`cfx = { path = "/path/to/cfx/rust" }`. The path must refer to the directory
containing the crate’s `Cargo.toml`.

## Parse configuration from memory

`parse_cfx` parses a configuration document from memory. The program
below reads `port` as a 64-bit integer and prints `8080`.

```rust
fn main() {
    let config = cfx::parse_cfx(b"port = 8080\n").expect("valid CFX");
    let port: i64 = config.lookup_typed("port").expect("integer port");
    println!("{port}");
}
```

The `i64` annotation specifies the lookup type. This example uses `expect`
with a fixed input. A parse failure or an invalid `port` value terminates the
program with the corresponding message.

## Read a configuration file

The file-loading example uses a file named `settings.cfx` with this content.

```cfx
port = 8080
```

Save the following program as `src/main.rs` in the Cargo project. Run
`cargo run` from the directory containing `settings.cfx`.

```rust
use cfx::{parse_file, Options};

fn main() -> Result<(), Box<dyn std::error::Error>> {
    let config = parse_file("settings.cfx", &Options::default())?;
    let port: i64 = config.lookup_typed("port")?;
    println!("{port}");
    Ok(())
}
```

The program prints `8080`. Default options select the format from the file
extension. The `i64` annotation tells `lookup_typed` which type to read.
Each `?` returns an error if its operation fails. The boxed error type lets
the program return either a file or parse error from `parse_file`, or a
lookup error from `lookup_typed`, through the same return type.

## Format selection

`ModeAuto` uses the file extension to select CFX, INI, or CONF. For in-memory
input, call `parse_bytes` with `ModeCfx`, `ModeIni`, or
`ModeConf`. Read INI and CONF assignment values as strings. Use
`encode(&config)` to produce canonical output. Use `parse_syntax_bytes` or
`parse_syntax_file` to retain source text and formatting in a `SyntaxDocument`.

## Edit a value while preserving formatting

A syntax document retains the source text. Replacing `service.port` changes
the value while preserving the spacing and inline comment in this input.

```cfx
[service]
port  = 8080 # HTTP listener
```

```rust
use std::path::Path;

use cfx::{parse_syntax_file, ModeCfx, Options, OwnedValue};

fn render_service_port(
    path: impl AsRef<Path>,
    port: i64,
) -> Result<Vec<u8>, Box<dyn std::error::Error>> {
    let options = Options {
        mode: ModeCfx,
        ..Default::default()
    };
    let mut syntax = parse_syntax_file(path, &options)?;
    syntax.replace_scalar("service.port", OwnedValue::integer(port))?;
    Ok(syntax.render()?)
}
```

Calling `render_service_port("settings.cfx", 9000)` returns the updated text.

```cfx
[service]
port  = 9000 # HTTP listener
```

To save the edit, write the bytes returned by `render` to the file.

See the [standalone consumer example](../rust/examples/) for a complete project.
