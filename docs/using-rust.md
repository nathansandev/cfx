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
use cfx::{parse, ModeCfx};

fn main() -> Result<(), Box<dyn std::error::Error>> {
    let document = parse(b"port = 8080\n", ModeCfx)?;
    let port: i64 = document.lookup_typed("port")?;
    println!("{port}");
    Ok(())
}
```

Run `cargo run` in the consumer project; it prints `8080`. The maintained separate-project fixture
is in [`examples/consumers/rust/`](../examples/consumers/rust/).

Memory parsing requires a concrete mode. `parse_file` can use `ModeAuto` to select a format from a
`.conf`, `.ini`, or `.cfx` extension. `encode_document` emits canonical text, and `parse_syntax`
provides a lossless syntax document for source-preserving edits.
