# Using CFX from Rust

The Rust 2021 implementation is the `cfx` crate in `rust/`. The crate is currently marked
unpublished in `rust/Cargo.toml`; declare it as a local path dependency pointing to that directory
in the consumer's Cargo manifest. For example, use `cfx = { path = "../cfx/rust" }` when the
checkout is at that relative path, and adjust it for your workspace. Memory parsing requires a
concrete format mode.

Save this complete program as `src/main.rs` in a Cargo binary project and run it with `cargo run`.
It parses CFX, converts the `port` value to `i64`, and prints it:

```rust
use cfx::{parse, ModeCfx};

fn main() -> Result<(), Box<dyn std::error::Error>> {
    let document = parse(b"port = 8080\n", ModeCfx)?;
    let port: i64 = document.lookup_typed("port")?;
    println!("{port}");
    Ok(())
}
```

Output:

```text
8080
```

For file parsing, `parse_file` accepts `ModeAuto` and selects a format from the `.conf`, `.ini`, or
`.cfx` extension. `encode_document` emits canonical text. `parse_syntax` provides a lossless syntax
document for source-preserving edits. See the crate's
[public exports](../rust/src/lib.rs) and the
[language specifications](../README.md#documentation).
