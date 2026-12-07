use cfx::{parse_syntax_file, Mode, NodeKind, Options, OwnedValue, SyntaxDocument, Table};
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
            let expected_path = source_path.with_file_name(format!(
                "{}.expected.output",
                source_path.file_stem().unwrap().to_string_lossy()
            ));
            let expected = fs::read(expected_path).unwrap();
            let mode = mode_for_extension(language);
            let options = Options {
                mode,
                ..Options::default()
            };
            let document = parse_syntax_file(&source_path, &options).unwrap();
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
        .append_array_element("values", OwnedValue::integer(3))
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
        .append_array_table_entry("products", OwnedValue::table(Table::new()))
        .unwrap();
    syntax.remove_array_table_entry("products", 1).unwrap();
    assert_eq!(
        syntax.source(),
        b"[[products]]\nname = \"Hammer\"\n---\n"
    );
}

#[test]
fn removing_a_repeated_token_preserves_the_surviving_token_id() {
    let mut syntax = SyntaxDocument::new(b"[one]\nname = 1\n[two]\nname = 2\n", Mode::ModeCfx)
        .unwrap();
    let ids: Vec<_> = syntax
        .tokens()
        .iter()
        .enumerate()
        .filter(|(_, token)| token.text == "name")
        .map(|(index, _)| syntax.token_node(index).unwrap().id())
        .collect();

    syntax.remove_assignment("one.name").unwrap();

    assert_eq!(ids.len(), 2);
    assert!(syntax.node(ids[0]).is_none());
    assert_eq!(syntax.node(ids[1]).unwrap().text(), Some("name"));
}

#[test]
fn scalar_replacement_rejects_containers_and_preserves_equal_values() {
    let source = b"items = [1]\ntext = \"s\\u0061me\"\n";
    let mut syntax = SyntaxDocument::new(source, Mode::ModeCfx).unwrap();

    let error = syntax.replace_scalar("items", OwnedValue::integer(1)).unwrap_err();
    assert_eq!(error.kind(), cfx::ErrorKind::InvalidEditOperation);

    syntax.replace_scalar("text", OwnedValue::string("same")).unwrap();
    assert_eq!(syntax.source(), source);
    assert_eq!(syntax.revision(), 0);
}

#[test]
fn insertion_uses_the_nearest_explicit_section() {
    let mut syntax = SyntaxDocument::new(b"[service]\nhttp.port = 8080\n", Mode::ModeCfx).unwrap();
    syntax.insert_assignment("service.http.enabled", OwnedValue::boolean(true)).unwrap();
    assert_eq!(syntax.source(), b"[service]\nhttp.port = 8080\nhttp.enabled = true\n");
}

#[test]
fn only_lossless_parsing_counts_retained_comments() {
    let source = b"# note\nport = 8080\n";
    let options = Options {
        mode: Mode::ModeCfx,
        max_retained_comment_bytes: 1,
        ..Options::default()
    };
    let semantic = cfx::parse_with_options(source, &options).unwrap();
    assert_eq!(semantic.lookup_typed::<i64>("port").unwrap(), 8080);
    assert!(semantic.source().is_none());
    let error = SyntaxDocument::with_options(source, None, &options).err().unwrap();
    assert_eq!(error.kind(), cfx::ErrorKind::ResourceLimit);
}

#[test]
fn missing_file_errors_include_the_path() {
    let path = fixture_root().join("missing-configuration.cfx");
    let error = cfx::parse_file(&path, &Options::default()).unwrap_err();
    assert_eq!(error.kind(), cfx::ErrorKind::IoFailure);
    assert_eq!(error.filename(), path.to_str());
    assert!(error.cause().is_some());

    let error = parse_syntax_file(&path, &Options::default()).err().unwrap();
    assert_eq!(error.kind(), cfx::ErrorKind::IoFailure);
    assert_eq!(error.filename(), path.to_str());
    assert!(error.cause().is_some());
}

#[test]
fn syntax_file_parsing_detects_mode_and_observes_input_limit() {
    let path = fixture_root().join("cfx").join("lossless").join("source.cfx");
    let document = parse_syntax_file(&path, &Options::default()).unwrap();
    assert_eq!(document.mode(), Mode::ModeCfx);
    assert_eq!(document.filename(), path.to_str());

    let options = Options {
        max_input_bytes: 8,
        ..Options::default()
    };
    let error = parse_syntax_file(&path, &options).err().unwrap();
    assert_eq!(error.kind(), cfx::ErrorKind::ResourceLimit);
    assert_eq!(error.filename(), path.to_str());
    assert_eq!(error.position().unwrap().offset, 8);
}
