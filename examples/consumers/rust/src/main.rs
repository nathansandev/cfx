use cfx::{parse, ModeCfx};

fn main() -> Result<(), Box<dyn std::error::Error>> {
    let document = parse(b"port = 8080\n", ModeCfx)?;
    let port: i64 = document.lookup_typed("port")?;
    println!("{port}");
    Ok(())
}
