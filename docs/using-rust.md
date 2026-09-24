# Using CFX from Rust

The Rust implementation is the `cfx` crate under `rust/`. In a separate Cargo consumer project,
declare it as a local path dependency. For a consumer directory beside the CFX checkout, add this
to `Cargo.toml`:

```toml
[package]
name = "my-app"
version = "0.1.0"
edition = "2021"

[dependencies]
cfx = { path = "../cfx/rust" }
```

The dependency path is relative to the consumer project's manifest. Use crate-root imports with
`use cfx::{...};`, as the public API is re-exported from `lib.rs`. In `src/main.rs`:

```rust
use cfx::{parse, ModeCfx, VERSION};

fn main() -> Result<(), Box<dyn std::error::Error>> {
    println!("CFX {VERSION}");
    let document = parse(b"port = 8080\n", ModeCfx)?;
    let port: i64 = document.lookup_typed("port")?;
    println!("{port}");
    Ok(())
}
```

Run `cargo run` in the consumer project; it prints the CFX version followed by `8080`. The maintained
separate-project fixture is in [`examples/consumers/rust/`](../examples/consumers/rust/).

Memory parsing requires a concrete mode. `parse_file` can use `ModeAuto` to select a format from a
`.conf`, `.ini`, or `.cfx` extension. `encode_document` emits canonical text, and `parse_syntax`
provides a lossless syntax document for source-preserving edits.

Cargo requires a literal version in each manifest. The source crate manifest therefore uses the
neutral local-checkout value `0.0.0`; `rust/build.rs` invokes the shared resolver and generates an
ignored `src/version_generated.rs` beside the committed fallback. Cargo package metadata is
materialized in a temporary staging copy by `tools/rust-package-metadata.sh`, without editing the
source manifest. Source archives without Git metadata or a stamp build with the committed fallback.
The approved CONF and INI specifications define closed syntax and semantics, and their release
labels follow that repository tag. The numeric C ABI token `0.1` is used only for binary
compatibility negotiation, not as a separate release version.
