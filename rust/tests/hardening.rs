mod fuzz;

use cfx::{lex, parse_with_options, ErrorKind, Mode, Options, OwnedValue};
use std::panic::{catch_unwind, AssertUnwindSafe};

fn no_panic<T>(operation: impl FnOnce() -> T) -> T {
    catch_unwind(AssertUnwindSafe(operation)).expect("malformed input must not panic")
}

#[test]
fn shared_fuzz_seeds_are_consumed_in_place_by_lexer_parser_and_encoder() {
    let seeds = fuzz::seeds().unwrap();
    assert!(!seeds.is_empty());
    for (mode, path) in seeds {
        let source = std::fs::read(&path).unwrap();
        let _ = no_panic(|| lex(&source, mode));
        let mut options = Options {
            mode,
            ..Options::default()
        };
        let parsed = no_panic(|| parse_with_options(&source, &options));
        if let Ok(document) = parsed {
            let _ = no_panic(|| document.render());
            let _ = no_panic(|| document.canonical());
        }
        options.max_output_bytes = 1;
        if let Ok(document) = no_panic(|| parse_with_options(&source, &options)) {
            let _ = no_panic(|| document.render());
        }
    }
}

#[test]
fn malformed_bytes_return_errors_without_panicking() {
    let malformed = [
        vec![0xff],
        b"name = value\rnext".to_vec(),
        b"value = \"unterminated".to_vec(),
        b"value = [1, { key = 2 ]".to_vec(),
        b"/* unterminated".to_vec(),
        vec![0],
    ];
    for source in malformed {
        for mode in [Mode::ModeConf, Mode::ModeIni, Mode::ModeCfx] {
            let _ = no_panic(|| lex(&source, mode));
            let _ = no_panic(|| cfx::parse(&source, mode));
        }
    }
}

#[test]
fn nesting_limits_stop_recursive_values_before_publication() {
    let mut options = Options {
        mode: Mode::ModeCfx,
        max_nesting_depth: 2,
        ..Options::default()
    };
    let accepted = parse_with_options(b"value = [[1]]\n", &options).unwrap();
    assert_eq!(
        accepted.lookup("value").unwrap().kind(),
        cfx::ValueKind::Array
    );
    let rejected = parse_with_options(b"value = [[[1]]]\n", &options).unwrap_err();
    assert_eq!(rejected.kind(), ErrorKind::ResourceLimit);

    options.max_nesting_depth = 1;
    let rejected_path = parse_with_options(b"a.b.c = 1\n", &options).unwrap_err();
    assert_eq!(rejected_path.kind(), ErrorKind::ResourceLimit);
    let rejected_path_value = parse_with_options(b"a.b = [1]\n", &options).unwrap_err();
    assert_eq!(rejected_path_value.kind(), ErrorKind::ResourceLimit);
    let rejected_section_value = parse_with_options(b"[a]\nvalue = [1]\n", &options).unwrap_err();
    assert_eq!(rejected_section_value.kind(), ErrorKind::ResourceLimit);
}

#[test]
fn canonical_cfx_encoding_retains_type_assertions() {
    let document = cfx::parse_cfx(b"value: INT = 1\n").unwrap();
    assert_eq!(document.canonical().unwrap(), b"value:int = 1\n");
}

#[test]
fn cfx_rejects_invalid_numbers_and_non_inline_assignment_trivia() {
    let invalid_number = cfx::parse_cfx(b"value = 1.e10\n").unwrap_err();
    assert_eq!(invalid_number.kind(), ErrorKind::InvalidNumber);
    assert_eq!(invalid_number.position().unwrap().offset, 8);

    let newline_after_equals = cfx::parse_cfx(b"value =\n1\n").unwrap_err();
    assert_eq!(newline_after_equals.kind(), ErrorKind::UnexpectedToken);
    assert_eq!(newline_after_equals.position().unwrap().offset, 7);

    let comment_after_equals = cfx::parse_cfx(b"value = # comment\n1\n").unwrap_err();
    assert_eq!(comment_after_equals.kind(), ErrorKind::UnexpectedToken);
    assert_eq!(comment_after_equals.position().unwrap().offset, 8);
}

#[test]
fn comments_reject_raw_controls_at_their_source_positions() {
    let cases: &[(&[u8], Mode, usize)] = &[
        (b"# \0\n", Mode::ModeConf, 2),
        (b"; \0\n", Mode::ModeIni, 2),
        (b"# \0\n", Mode::ModeCfx, 2),
        (b"/* \0 */\n", Mode::ModeCfx, 3),
    ];
    for (source, mode, offset) in cases {
        let options = Options {
            mode: *mode,
            ..Options::default()
        };
        let error = parse_with_options(source, &options).unwrap_err();
        assert_eq!(error.kind(), ErrorKind::UnexpectedToken);
        assert_eq!(error.position().unwrap().offset, *offset);
    }
}

#[test]
fn failed_edits_leave_source_semantics_and_revision_unchanged() {
    let mut document = cfx::parse_cfx(b"value = 1\n").unwrap();
    let source = document.render().unwrap();
    let semantic = document.clone();
    let revision = document.revision();
    let error = document
        .replace_scalar_path(&["value".to_owned()], OwnedValue::array(Vec::new()))
        .unwrap_err();
    assert_eq!(error.kind(), ErrorKind::InvalidEditOperation);
    assert_eq!(document.render().unwrap(), source);
    assert_eq!(document, semantic);
    assert_eq!(document.revision(), revision);
}
