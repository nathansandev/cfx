use cfx::{parse_bytes, ModeCfx};

fn main() -> Result<(), Box<dyn std::error::Error>> {
    if let Ok(expected) = std::env::var("CFX_EXPECT_VERSION") {
        if cfx::VERSION != expected {
            return Err(format!("CFX package version = {}, want {expected}", cfx::VERSION).into());
        }
    }
    let document = parse_bytes(b"port = 8080\n", ModeCfx)?;
    let port: i64 = document.lookup_typed("port")?;
    println!("{port}");
    Ok(())
}
