use cfx::{
    parse_with_filename, Mode, NodeKind, Options, OwnedValue, SyntaxDocument, Table,
};
use std::fs;
use std::path::{Path, PathBuf};

fn fixture_root() -> PathBuf {
    Path::new(env!("CARGO_MANIFEST_DIR"))
        .parent()
        .unwrap()
        .join("tests")
        .join("fixtures")
        .join("spec")
}

fn mode_for_extension(extension: &str) -> Mode {
    match extension {
        "conf" => Mode::ModeConf,
        "ini" => Mode::ModeIni,
        "cfx" => Mode::ModeCfx,
        _ => panic!("unsupported fixture extension"),
    }
}

#[test]
fn every_shared_lossless_source_renders_byte_identically() {
    for language in ["conf", "ini", "cfx"] {
        let directory = fixture_root().join(language).join("lossless");
        let mut sources = fs::read_dir(&directory)
            .unwrap()
            .map(|entry| entry.unwrap().path())
            .filter(|path| {
                path.extension().and_then(|extension| extension.to_str()) == Some(language)
            })
            .collect::<Vec<_>>();
        sources.sort();
        for source_path in sources {
            let changes_path = source_path.with_file_name(format!(
                "{}.changes",
                source_path.file_stem().unwrap().to_string_lossy()
            ));
            if changes_path.is_file() {
                continue;
            }
            let source = fs::read(&source_path).unwrap();
            let expected_path = source_path.with_file_name(format!(
                "{}.expected.output",
                source_path.file_stem().unwrap().to_string_lossy()
            ));
            let expected = fs::read(expected_path).unwrap();
            let mode = mode_for_extension(language);
            let filename = source_path.display().to_string();
            let options = Options {
                mode,
                ..Options::default()
            };
            let document = parse_with_filename(&source, mode, Some(&filename), &options).unwrap();
            assert_eq!(
                document.render().unwrap(),
                expected,
                "{}",
                source_path.display()
            );
        }
    }
}

#[test]
fn syntax_edits_preserve_unmodified_node_ids_and_are_atomic() {
    let mut syntax = SyntaxDocument::new(b"first = 1\nsecond = 2\n", Mode::ModeCfx).unwrap();
    let root_id = syntax.root().id();
    let first_id = syntax.lookup("first").unwrap().id();
    let second_id = syntax.lookup("second").unwrap().id();
    let revision = syntax.revision();

    syntax
        .replace_scalar("first", OwnedValue::integer(10))
        .unwrap();

    assert_eq!(syntax.root().id(), root_id);
    assert_eq!(syntax.lookup("second").unwrap().id(), second_id);
    assert!(syntax.node(first_id).is_none());
    assert_eq!(syntax.lookup("first").unwrap().kind(), NodeKind::Assignment);
    assert!(syntax.revision() > revision);

    let before_source = syntax.source().to_vec();
    let before_revision = syntax.revision();
    let error = syntax
        .replace_scalar("second", OwnedValue::array(Vec::new()))
        .unwrap_err();
    assert_eq!(error.kind(), cfx::ErrorKind::InvalidEditOperation);
    assert_eq!(syntax.source(), before_source.as_slice());
    assert_eq!(syntax.revision(), before_revision);
}

#[test]
fn cfx_array_edits_preserve_multiline_layout_and_comment_ranges() {
    let source = b"values = [\n  1, // remove with first element\n  2,\n]\n";
    let mut syntax = SyntaxDocument::new(source, Mode::ModeCfx).unwrap();
    syntax
        .append_array("values", OwnedValue::integer(3))
        .unwrap();
    assert_eq!(
        syntax.source(),
        b"values = [\n  1, // remove with first element\n  2,\n  3,\n]\n"
    );
    syntax.remove_array_element("values", 0).unwrap();
    assert_eq!(syntax.source(), b"values = [\n  2,\n  3,\n]\n");
}

#[test]
fn cfx_array_table_edits_preserve_entry_headers_and_indexed_nodes() {
    let source = b"[[products]]\nname = \"Hammer\"\n---\nname = \"Nail\"\n";
    let mut syntax = SyntaxDocument::new(source, Mode::ModeCfx).unwrap();
    assert_eq!(syntax.lookup("products[0]").unwrap().kind(), NodeKind::ArraySection);
    assert_eq!(
        syntax.lookup("products[1]").unwrap().kind(),
        NodeKind::ArraySeparator
    );

    syntax
        .append_array_entry("products", OwnedValue::table(Table::new()))
        .unwrap();
    syntax.remove_array_entry("products", 1).unwrap();
    assert_eq!(
        syntax.source(),
        b"[[products]]\nname = \"Hammer\"\n---\n"
    );
}
