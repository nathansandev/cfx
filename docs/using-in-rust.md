# Using CFX from Rust

## Add CFX to your project

Add this entry to the `[dependencies]` section of your project's `Cargo.toml`.

```toml
[dependencies]
cfx = { git = "https://github.com/nathansandev/cfx.git" }
```

Cargo fetches the repository and finds the `cfx` crate under `rust/`. To pin a
release, add `tag` with the release tag. To pin a commit, add `rev` with its
hash.

If you're working with a local copy of CFX, use
`cfx = { path = "/path/to/cfx/rust" }` instead. The path must point to the
directory that contains the CFX crate's `Cargo.toml`.

## Read a configuration file

Create a `settings.cfx` file containing the following line.

```cfx
port = 8080
```

Call `parse_file` to load a `Config` and `lookup_typed` to read the setting.
With this file, `load_port("settings.cfx")` returns `Ok(8080)`.

```rust
use std::path::Path;

use cfx::{parse_file, ModeAuto, Options};

fn load_port(path: impl AsRef<Path>) -> Result<i64, Box<dyn std::error::Error>> {
    let options = Options {
        mode: ModeAuto,
        ..Default::default()
    };
    let config = parse_file(path, &options)?;
    Ok(config.lookup_typed("port")?)
}
```

## Choose a file format

`ModeAuto` uses the file extension to select CFX, INI, or CONF. If you already
have the bytes in memory, use `parse_bytes` with `ModeCfx`, `ModeIni`, or
`ModeConf`. Read INI and CONF assignment values as strings. Use
`encode(&config)` to produce canonical output. Use `parse_syntax_bytes` or
`parse_syntax_file` to retain source text and formatting in a `SyntaxDocument`.

## Edit a value while preserving formatting

This example updates `service.port` while preserving the spacing and inline
comment.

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

To save the edit, write the bytes returned by `render` to your file.

See the [standalone consumer example](../rust/examples/) for a complete project.
