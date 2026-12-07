use cfx::{Config, Error, ErrorKind, Mode, Options, OwnedValue, Position, Table};
use std::collections::{BTreeMap, BTreeSet};
use std::fs;
use std::io;
use std::path::{Path, PathBuf};

const CATEGORIES: [&str; 5] = ["valid", "invalid", "canonical", "lossless", "limits"];
const ARTIFACTS: [(&str, ArtifactKind); 5] = [
    (".expected.values", ArtifactKind::Values),
    (".expected.error", ArtifactKind::Error),
    (".expected.output", ArtifactKind::Output),
    (".limits", ArtifactKind::Limits),
    (".changes", ArtifactKind::Changes),
];

#[derive(Clone, Copy, Debug, Eq, PartialEq)]
enum ArtifactKind {
    Source,
    Values,
    Error,
    Output,
    Limits,
    Changes,
}

#[derive(Default)]
struct FixtureCase {
    source: Option<PathBuf>,
    values: Option<PathBuf>,
    error: Option<PathBuf>,
    output: Option<PathBuf>,
    limits: Option<PathBuf>,
    changes: Option<PathBuf>,
}

#[derive(Clone, Copy)]
struct Language {
    name: &'static str,
    extension: &'static str,
    mode: Mode,
}

#[test]
fn discovery() {
    for language in languages() {
        let cases = discover_language(&fixture_root().join(language.name), language).unwrap();
        assert!(!cases.is_empty(), "{} fixture tree is empty", language.name);
    }
}

#[test]
fn conf() {
    run_language(languages()[0]);
}

#[test]
fn ini() {
    run_language(languages()[1]);
}

#[test]
fn cfx() {
    run_language(languages()[2]);
}

fn languages() -> [Language; 3] {
    [
        Language {
            name: "conf",
            extension: ".conf",
            mode: Mode::ModeConf,
        },
        Language {
            name: "ini",
            extension: ".ini",
            mode: Mode::ModeIni,
        },
        Language {
            name: "cfx",
            extension: ".cfx",
            mode: Mode::ModeCfx,
        },
    ]
}

fn run_language(language: Language) {
    let root = fixture_root().join(language.name);
    let cases = discover_language(&root, language).unwrap();
    let mut failures = 0usize;
    for (id, case) in cases {
        let case_id = format!("{}/{}", language.name, id);
        let outcome = std::panic::catch_unwind(std::panic::AssertUnwindSafe(|| {
            run_case(language, &id, &case);
        }));
        // Start each record on a new line because libtest can print
        // progress without a trailing newline when using --nocapture.
        match outcome {
            Ok(()) => println!("\nCFX_CASE {case_id} passed"),
            Err(_) => {
                println!("\nCFX_CASE {case_id} failed");
                failures += 1;
            }
        }
    }
    assert_eq!(
        failures, 0,
        "{}: {failures} fixture case(s) failed",
        language.name
    );
}

fn fixture_root() -> PathBuf {
    Path::new(env!("CARGO_MANIFEST_DIR"))
        .parent()
        .expect("rust manifest has a repository parent")
        .join("tests")
        .join("fixtures")
        .join("spec")
}

fn discover_language(root: &Path, language: Language) -> io::Result<Vec<(String, FixtureCase)>> {
    let entries = sorted_entries(root)?;
    let expected = CATEGORIES.iter().copied().collect::<BTreeSet<_>>();
    let mut actual = BTreeSet::new();
    for entry in &entries {
        let name = entry.file_name().to_string_lossy().into_owned();
        if !expected.contains(name.as_str()) {
            return Err(invalid_fixture(
                root,
                format!("unexpected language-root entry {name:?}"),
            ));
        }
        if !entry.file_type()?.is_dir() {
            return Err(invalid_fixture(
                root,
                format!("category {name:?} is not a directory"),
            ));
        }
        actual.insert(name);
    }
    for category in CATEGORIES {
        if !actual.contains(category) {
            return Err(invalid_fixture(
                root,
                format!("missing category directory {category:?}"),
            ));
        }
    }

    let mut cases = Vec::new();
    for category in CATEGORIES {
        for (stem, case) in discover_category(&root.join(category), category, language)? {
            cases.push((format!("{category}/{stem}"), case));
        }
    }
    cases.sort_by(|left, right| left.0.cmp(&right.0));
    Ok(cases)
}

fn discover_category(
    root: &Path,
    category: &str,
    language: Language,
) -> io::Result<Vec<(String, FixtureCase)>> {
    let mut by_stem = BTreeMap::<String, FixtureCase>::new();
    for entry in sorted_entries(root)? {
        let name = entry.file_name().to_string_lossy().into_owned();
        let file_type = entry.file_type()?;
        if file_type.is_dir() {
            return Err(invalid_fixture(
                root,
                format!("unexpected nested directory {name:?}"),
            ));
        }
        if !file_type.is_file() {
            return Err(invalid_fixture(
                root,
                format!("fixture entry {name:?} is not a regular file"),
            ));
        }
        let (kind, stem) = classify_file(&name, language.extension).ok_or_else(|| {
            invalid_fixture(root, format!("unknown or invalid fixture file {name:?}"))
        })?;
        if stem.is_empty() {
            return Err(invalid_fixture(
                root,
                format!("fixture file {name:?} has an empty case stem"),
            ));
        }
        let path = root.join(&name);
        let case = by_stem.entry(stem.clone()).or_default();
        let slot = match kind {
            ArtifactKind::Source => &mut case.source,
            ArtifactKind::Values => &mut case.values,
            ArtifactKind::Error => &mut case.error,
            ArtifactKind::Output => &mut case.output,
            ArtifactKind::Limits => &mut case.limits,
            ArtifactKind::Changes => &mut case.changes,
        };
        if slot.is_some() {
            return Err(invalid_fixture(
                root,
                format!("case {stem:?} has a duplicate {kind:?} artifact"),
            ));
        }
        *slot = Some(path);
    }

    let mut cases = Vec::new();
    for (stem, case) in by_stem {
        validate_case(root, category, &stem, &case)?;
        validate_artifacts(&case)?;
        cases.push((stem, case));
    }
    Ok(cases)
}

fn sorted_entries(root: &Path) -> io::Result<Vec<fs::DirEntry>> {
    let mut entries = fs::read_dir(root)?.collect::<io::Result<Vec<_>>>()?;
    entries.sort_by_key(|entry| entry.file_name());
    Ok(entries)
}

fn classify_file(name: &str, extension: &str) -> Option<(ArtifactKind, String)> {
    if name.ends_with(extension) {
        return Some((
            ArtifactKind::Source,
            name.strip_suffix(extension)?.to_owned(),
        ));
    }
    for (suffix, kind) in ARTIFACTS {
        if name.ends_with(suffix) {
            return Some((kind, name.strip_suffix(suffix)?.to_owned()));
        }
    }
    None
}

fn validate_case(root: &Path, category: &str, stem: &str, case: &FixtureCase) -> io::Result<()> {
    if case.source.is_none() {
        return Err(invalid_fixture(
            root,
            format!("case {stem:?} has no source file"),
        ));
    }
    let has_values = case.values.is_some();
    let has_error = case.error.is_some();
    let invalid = match category {
        "valid" => {
            !has_values
                || has_error
                || case.output.is_some()
                || case.limits.is_some()
                || case.changes.is_some()
        }
        "invalid" => {
            !has_error
                || has_values
                || case.output.is_some()
                || case.limits.is_some()
                || case.changes.is_some()
        }
        "canonical" => {
            !has_values
                || case.output.is_none()
                || has_error
                || case.limits.is_some()
                || case.changes.is_some()
        }
        "lossless" => {
            case.output.is_none()
                || has_error
                || case.limits.is_some()
                || (case.changes.is_some() != has_values)
        }
        "limits" => {
            case.limits.is_none()
                || has_values == has_error
                || case.output.is_some()
                || case.changes.is_some()
        }
        _ => true,
    };
    if invalid {
        return Err(invalid_fixture(
            root,
            format!("case {stem:?} has invalid {category}-case artifacts"),
        ));
    }
    Ok(())
}

fn validate_artifacts(case: &FixtureCase) -> io::Result<()> {
    if let Some(path) = &case.values {
        parse_expected_values(&read_utf8(path)?)
            .map_err(|message| invalid_fixture(path, message))?;
    }
    if let Some(path) = &case.error {
        parse_expected_error(&read_utf8(path)?)
            .map_err(|message| invalid_fixture(path, message))?;
    }
    if let Some(path) = &case.limits {
        parse_limits(&read_utf8(path)?, Mode::ModeAuto)
            .map_err(|message| invalid_fixture(path, message))?;
    }
    Ok(())
}

fn run_case(language: Language, id: &str, case: &FixtureCase) {
    let source_path = case.source.as_ref().expect("validated source");
    let source = fs::read(source_path).unwrap_or_else(|error| panic!("{id}: read source: {error}"));
    let mut options = Options {
        mode: language.mode,
        ..Options::default()
    };
    if let Some(path) = &case.limits {
        options = parse_limits(&read_utf8(path).unwrap(), language.mode)
            .unwrap_or_else(|error| panic!("{id}: parse limits: {error}"));
    }
    let filename = source_path.display().to_string();
    let parsed = if id.starts_with("lossless/") {
        cfx::SyntaxDocument::with_options(&source, Some(&filename), &options)
            .map(|syntax| syntax.copy_values())
    } else {
        cfx::parse_with_filename(&source, language.mode, Some(&filename), &options)
    };
    let expected_error = case
        .error
        .as_ref()
        .map(|path| parse_expected_error(&read_utf8(path).unwrap()).unwrap());
    if let Some(expected_error) = expected_error {
        let error = match parsed {
            Ok(document) => panic!("{id}: returned a document: {document:?}"),
            Err(error) => error,
        };
        assert_expected_error(id, &error, &expected_error);
        return;
    }
    let mut document = parsed.unwrap_or_else(|error| panic!("{id}: parse failed: {error}"));
    if case.changes.is_none() {
        if let Some(path) = &case.values {
            let expected = parse_expected_values(&read_utf8(path).unwrap()).unwrap();
            assert!(
                document.semantic_equal(&expected),
                "{id}: semantic values differ"
            );
        }
    }
    if let Some(path) = &case.output {
        if id.starts_with("canonical/") {
            let actual = document
                .encode()
                .unwrap_or_else(|error| panic!("{id}: encode: {error}"));
            let expected = fs::read(path).unwrap();
            assert_eq!(actual, expected, "{id}: canonical output differs");
        } else {
            if let Some(changes) = &case.changes {
                for change in parse_changes(&read_utf8(changes).unwrap()).unwrap() {
                    apply_change(&mut document, change)
                        .unwrap_or_else(|error| panic!("{id}: apply change: {error}"));
                }
                if let Some(values) = &case.values {
                    let expected = parse_expected_values(&read_utf8(values).unwrap()).unwrap();
                    assert!(
                        document.semantic_equal(&expected),
                        "{id}: modified values differ"
                    );
                }
            }
            let actual = document
                .render()
                .unwrap_or_else(|error| panic!("{id}: render: {error}"));
            let expected = fs::read(path).unwrap();
            assert_eq!(actual, expected, "{id}: lossless output differs");
        }
    }
}

#[derive(Clone, Debug)]
struct ExpectedError {
    category: ErrorKind,
    position: Option<Position>,
    first_position: Option<Position>,
}

fn assert_expected_error(id: &str, actual: &Error, expected: &ExpectedError) {
    assert_eq!(
        actual.kind(),
        expected.category,
        "{id}: error category differs"
    );
    assert_eq!(
        actual.position(),
        expected.position,
        "{id}: error position differs"
    );
    if expected.first_position.is_some() {
        assert_eq!(
            actual.first_position(),
            expected.first_position,
            "{id}: first declaration position differs"
        );
    }
}

fn parse_expected_values(text: &str) -> Result<Config, String> {
    let mut root = OwnedValue::table(Table::new());
    let mut assertions = BTreeMap::new();
    let mut declared = BTreeSet::new();
    let mut expected_assertions = Vec::new();
    for (line_number, line) in text.lines().enumerate() {
        if line.is_empty() {
            continue;
        }
        let fields = line.splitn(3, '\t').collect::<Vec<_>>();
        if fields.len() != 3 {
            return Err(format!(
                "line {} is not a kind, path, literal record",
                line_number + 1
            ));
        }
        let path = decode_pointer(fields[1])
            .map_err(|error| format!("line {}: {error}", line_number + 1))?;
        if fields[0] == "assertion" {
            if path.is_empty() || fields[2].is_empty() {
                return Err(format!(
                    "line {}: assertion requires a value path and name",
                    line_number + 1
                ));
            }
            expected_assertions.push((path, fields[2].to_ascii_lowercase()));
            continue;
        }
        if !declared.insert(path_key(&path)) {
            return Err(format!("line {}: duplicate value path", line_number + 1));
        }
        let value = parse_expected_literal(fields[0], fields[2])
            .map_err(|error| format!("line {}: {error}", line_number + 1))?;
        install_expected_value(&mut root, &path, value)?;
    }
    for (path, assertion) in expected_assertions {
        let assertion_path = expected_assertion_path(&root, &path)
            .ok_or_else(|| format!("assertion path {:?} has no expected value", path))?;
        if assertions
            .insert(assertion_path, assertion)
            .is_some()
        {
            return Err(format!("duplicate assertion path {:?}", path));
        }
    }
    let root = match root {
        OwnedValue::Table(root) => root,
        _ => unreachable!(),
    };
    Ok(Config::with_metadata(
        Mode::ModeAuto,
        None,
        root,
        assertions,
    ))
}

fn parse_expected_literal(kind: &str, literal: &str) -> Result<OwnedValue, String> {
    match kind {
        "string" => Ok(OwnedValue::string(decode_string_literal(literal)?)),
        "integer" => literal
            .parse::<i64>()
            .map(OwnedValue::integer)
            .map_err(|error| format!("invalid integer literal: {error}")),
        "float" => {
            let bits = literal
                .strip_prefix("0x")
                .filter(|bits| bits.len() == 16)
                .ok_or_else(|| "float literal is not 16 hexadecimal binary64 bits".to_owned())?;
            u64::from_str_radix(bits, 16)
                .map(|bits| OwnedValue::float(f64::from_bits(bits)))
                .map_err(|error| format!("invalid float literal: {error}"))
        }
        "boolean" => match literal {
            "true" => Ok(OwnedValue::boolean(true)),
            "false" => Ok(OwnedValue::boolean(false)),
            _ => Err("invalid Boolean literal".to_owned()),
        },
        "null" if literal.is_empty() => Ok(OwnedValue::null()),
        "array" if literal.is_empty() => Ok(OwnedValue::array(Vec::new())),
        "table" if literal.is_empty() => Ok(OwnedValue::table(Table::new())),
        _ => Err(format!("invalid value kind or literal {kind:?}")),
    }
}

fn decode_string_literal(literal: &str) -> Result<String, String> {
    let bytes = literal.as_bytes();
    if bytes.len() < 2 || bytes[0] != b'"' || bytes[bytes.len() - 1] != b'"' {
        return Err("string literal is not quoted".to_owned());
    }
    let mut output = String::new();
    let mut offset = 1;
    while offset + 1 < bytes.len() {
        if bytes[offset] != b'\\' {
            let (character, width) = std::str::from_utf8(&bytes[offset..bytes.len() - 1])
                .map_err(|error| error.to_string())?
                .chars()
                .next()
                .map(|character| (character, character.len_utf8()))
                .ok_or_else(|| "invalid string literal".to_owned())?;
            output.push(character);
            offset += width;
            continue;
        }
        offset += 1;
        let marker = *bytes
            .get(offset)
            .ok_or_else(|| "incomplete string escape".to_owned())?;
        offset += 1;
        match marker {
            b'"' => output.push('"'),
            b'\\' => output.push('\\'),
            b'n' => output.push('\n'),
            b'r' => output.push('\r'),
            b't' => output.push('\t'),
            b'b' => output.push('\u{0008}'),
            b'f' => output.push('\u{000c}'),
            b'u' => {
                if offset + 4 > bytes.len() - 1 {
                    return Err("incomplete Unicode escape".to_owned());
                }
                let value = u32::from_str_radix(
                    std::str::from_utf8(&bytes[offset..offset + 4]).unwrap(),
                    16,
                )
                .map_err(|error| error.to_string())?;
                offset += 4;
                output.push(
                    char::from_u32(value).ok_or_else(|| "invalid Unicode scalar".to_owned())?,
                );
            }
            b'U' => {
                if offset + 8 > bytes.len() - 1 {
                    return Err("incomplete Unicode escape".to_owned());
                }
                let value = u32::from_str_radix(
                    std::str::from_utf8(&bytes[offset..offset + 8]).unwrap(),
                    16,
                )
                .map_err(|error| error.to_string())?;
                offset += 8;
                output.push(
                    char::from_u32(value).ok_or_else(|| "invalid Unicode scalar".to_owned())?,
                );
            }
            _ => return Err("invalid string escape".to_owned()),
        }
    }
    Ok(output)
}

fn install_expected_value(
    root: &mut OwnedValue,
    path: &[String],
    value: OwnedValue,
) -> Result<(), String> {
    if path.is_empty() {
        if !matches!(value, OwnedValue::Table(_)) {
            return Err("root expected value must be a table".to_owned());
        }
        *root = value;
        return Ok(());
    }
    install_expected_at(root, path, value)
}

fn install_expected_at(
    current: &mut OwnedValue,
    path: &[String],
    value: OwnedValue,
) -> Result<(), String> {
    match current {
        OwnedValue::Table(table) => {
            let key = &path[0];
            if path.len() == 1 {
                if let Some(existing) = table.get(key) {
                    if !matches!(
                        (existing, &value),
                        (OwnedValue::Table(_), OwnedValue::Table(_))
                    ) {
                        return Err(format!("value path {key:?} is duplicated or conflicting"));
                    }
                    return Ok(());
                }
                table.insert(key.clone(), value);
                return Ok(());
            }
            let child = table.entry(key.clone()).or_insert_with(|| {
                if path[1].parse::<usize>().is_ok() {
                    OwnedValue::array(Vec::new())
                } else {
                    OwnedValue::table(Table::new())
                }
            });
            install_expected_at(child, &path[1..], value)
        }
        OwnedValue::Array(values) => {
            let index = path[0]
                .parse::<usize>()
                .map_err(|_| format!("array component {:?} is not an index", path[0]))?;
            if path.len() == 1 {
                if index != values.len() {
                    return Err(format!("array index {index} is out of order or duplicated"));
                }
                values.push(value);
                return Ok(());
            }
            let child = values
                .get_mut(index)
                .ok_or_else(|| format!("array index {index} is not present"))?;
            install_expected_at(child, &path[1..], value)
        }
        _ => Err("expected value path traverses a scalar".to_owned()),
    }
}

fn lookup_owned<'value>(value: &'value OwnedValue, path: &[String]) -> Option<&'value OwnedValue> {
    let mut current = value;
    for component in path {
        current = match current {
            OwnedValue::Table(table) => table.get(component)?,
            OwnedValue::Array(values) => values.get(component.parse::<usize>().ok()?)?,
            _ => return None,
        };
    }
    Some(current)
}

fn expected_assertion_path(root: &OwnedValue, path: &[String]) -> Option<String> {
    if path.is_empty() {
        return None;
    }
    let mut current = root;
    let mut output = String::new();
    for component in path {
        match current {
            OwnedValue::Table(table) => {
                if !output.is_empty() {
                    output.push('.');
                }
                output.push_str(component);
                current = table.get(component)?;
            }
            OwnedValue::Array(values) => {
                let index = component.parse::<usize>().ok()?;
                if index >= values.len() {
                    return None;
                }
                output.push_str(&format!("[{index}]"));
                current = &values[index];
            }
            _ => return None,
        }
    }
    Some(output)
}

fn decode_pointer(raw: &str) -> Result<Vec<String>, String> {
    if raw.is_empty() || raw == "/" {
        return Ok(Vec::new());
    }
    if !raw.starts_with("/") {
        return Err(format!("path {raw:?} is not a JSON Pointer"));
    }
    raw[1..]
        .split('/')
        .map(|part| {
            let mut output = Vec::new();
            let bytes = part.as_bytes();
            let mut index = 0;
            while index < bytes.len() {
                if bytes[index] != b'~' {
                    output.push(bytes[index]);
                    index += 1;
                    continue;
                }
                match bytes.get(index + 1) {
                    Some(b'0') => output.push(b'~'),
                    Some(b'1') => output.push(b'/'),
                    _ => return Err(format!("path {raw:?} has an invalid JSON Pointer escape")),
                }
                index += 2;
            }
            if output.is_empty() {
                return Err(format!("path {raw:?} contains an empty component"));
            }
            String::from_utf8(output).map_err(|error| format!("path {raw:?} is not UTF-8: {error}"))
        })
        .collect()
}

fn path_key(path: &[String]) -> String {
    path.join("\0")
}

fn parse_expected_error(text: &str) -> Result<ExpectedError, String> {
    let mut fields = BTreeMap::new();
    for (line_number, line) in text.lines().enumerate() {
        if line.is_empty() {
            continue;
        }
        let (key, value) = line
            .split_once('=')
            .ok_or_else(|| format!("line {} is not a key=value field", line_number + 1))?;
        if !matches!(
            key,
            "category"
                | "offset"
                | "line"
                | "column"
                | "first_offset"
                | "first_line"
                | "first_column"
        ) {
            return Err(format!(
                "line {} has unknown field {key:?}",
                line_number + 1
            ));
        }
        if fields.insert(key, value).is_some() {
            return Err(format!("line {} repeats field {key:?}", line_number + 1));
        }
    }
    let category = error_kind(
        fields
            .get("category")
            .copied()
            .ok_or_else(|| "category is required".to_owned())?,
    )
    .ok_or_else(|| "unknown error category".to_owned())?;
    let position = parse_position(&fields, "offset", "line", "column")?;
    if category.requires_position() && position.is_none() {
        return Err(format!(
            "error category {} requires a position",
            category.as_str()
        ));
    }
    let first_position = parse_position(&fields, "first_offset", "first_line", "first_column")?;
    Ok(ExpectedError {
        category,
        position,
        first_position,
    })
}

fn parse_position(
    fields: &BTreeMap<&str, &str>,
    offset_key: &str,
    line_key: &str,
    column_key: &str,
) -> Result<Option<Position>, String> {
    let count = [offset_key, line_key, column_key]
        .into_iter()
        .filter(|key| fields.contains_key(key))
        .count();
    if count == 0 {
        return Ok(None);
    }
    if count != 3 {
        return Err(format!(
            "position fields {offset_key}, {line_key}, and {column_key} must appear together"
        ));
    }
    let offset = fields[offset_key]
        .parse::<usize>()
        .map_err(|_| "invalid offset".to_owned())?;
    let line = fields[line_key]
        .parse::<usize>()
        .map_err(|_| "invalid line".to_owned())?;
    let column = fields[column_key]
        .parse::<usize>()
        .map_err(|_| "invalid column".to_owned())?;
    if line == 0 || column == 0 {
        return Err("line and column must be positive".to_owned());
    }
    Ok(Some(Position::new(offset, line, column)))
}

fn error_kind(value: &str) -> Option<ErrorKind> {
    [
        ErrorKind::InvalidMode,
        ErrorKind::InvalidUtf8,
        ErrorKind::UnexpectedToken,
        ErrorKind::InvalidKey,
        ErrorKind::InvalidString,
        ErrorKind::InvalidEscape,
        ErrorKind::InvalidNumber,
        ErrorKind::IntegerOverflow,
        ErrorKind::FloatUnderflow,
        ErrorKind::NonFiniteFloat,
        ErrorKind::DuplicateKey,
        ErrorKind::DuplicateOrConflictingSection,
        ErrorKind::ScalarTableConflict,
        ErrorKind::TypeAssertionMismatch,
        ErrorKind::UnknownTypeAssertion,
        ErrorKind::ResourceLimit,
        ErrorKind::UnsupportedRepresentation,
        ErrorKind::IoFailure,
        ErrorKind::InvalidEditOperation,
        ErrorKind::AbiMisuse,
    ]
    .into_iter()
    .find(|kind| kind.as_str() == value)
}

fn parse_limits(text: &str, mode: Mode) -> Result<Options, String> {
    let mut options = Options {
        mode,
        ..Options::default()
    };
    let mut seen = BTreeSet::new();
    let mut count = 0;
    let mut profile = false;
    for (line_number, line) in text.lines().enumerate() {
        let line = line.trim();
        if line.is_empty() {
            continue;
        }
        if let Some((key, value)) = line.split_once('=') {
            let key = key.trim();
            let value = value.trim();
            if key == "profile" {
                if profile || count != 0 {
                    return Err(format!(
                        "line {} combines a profile with settings",
                        line_number + 1
                    ));
                }
                apply_profile(&mut options, value)?;
                profile = true;
                count += 1;
                continue;
            }
            if !seen.insert(key.to_owned()) {
                return Err(format!(
                    "line {} repeats dimension {key:?}",
                    line_number + 1
                ));
            }
            let value = value
                .parse::<i64>()
                .map_err(|_| format!("line {} has an invalid limit", line_number + 1))?;
            if value < 0 {
                return Err(format!("line {} has a negative limit", line_number + 1));
            }
            set_dimension(&mut options, key, value)?;
            count += 1;
        } else {
            if profile || count != 0 {
                return Err(format!(
                    "line {} combines a profile with settings",
                    line_number + 1
                ));
            }
            apply_profile(&mut options, line)?;
            profile = true;
            count += 1;
        }
    }
    if count == 0 {
        return Err("at least one limit setting is required".to_owned());
    }
    Ok(options)
}

fn apply_profile(options: &mut Options, profile: &str) -> Result<(), String> {
    match profile {
        "small-input" => options.max_input_bytes = 64,
        "one-byte-input" => options.max_input_bytes = 1,
        "shallow-array" | "deep-array" => options.max_nesting_depth = 1,
        _ => return Err(format!("unknown limit profile {profile:?}")),
    }
    Ok(())
}

fn set_dimension(options: &mut Options, dimension: &str, value: i64) -> Result<(), String> {
    match dimension {
        "input-bytes" => options.max_input_bytes = value,
        "nesting-depth" => options.max_nesting_depth = value,
        "total-values" => options.max_total_values = value,
        "table-entries" => options.max_table_entries = value,
        "array-elements" => options.max_array_elements = value,
        "string-bytes" => options.max_string_bytes = value,
        "key-bytes" => options.max_key_bytes = value,
        "retained-comment-bytes" => options.max_retained_comment_bytes = value,
        "output-bytes" => options.max_output_bytes = value,
        _ => return Err(format!("unknown limit dimension {dimension:?}")),
    }
    Ok(())
}

#[derive(Clone, Debug)]
enum Change {
    ReplaceScalar(Vec<String>, OwnedValue),
    InsertAssignment(Vec<String>, OwnedValue),
    RemoveAssignment(Vec<String>),
    CreateTable(Vec<String>),
    RemoveTable(Vec<String>),
    AppendArray(Vec<String>, OwnedValue),
    AppendArrayEntry(Vec<String>, OwnedValue),
    RemoveArrayElement(Vec<String>, usize),
    RemoveArrayEntry(Vec<String>, usize),
    SetAssertion(Vec<String>, String),
    RemoveAssertion(Vec<String>),
}

fn parse_changes(text: &str) -> Result<Vec<Change>, String> {
    let mut changes = Vec::new();
    for (line_number, line) in text.lines().enumerate() {
        if line.is_empty() {
            continue;
        }
        let fields = line.split('\t').collect::<Vec<_>>();
        let operation = fields.first().copied().unwrap_or_default();
        let error = || format!("line {}: malformed {operation} operation", line_number + 1);
        match operation {
            "replace-scalar" | "insert-assignment" | "append-array" | "append-array-entry" => {
                if fields.len() != 4 {
                    return Err(error());
                }
                let path = decode_pointer(fields[1])?;
                let value = parse_expected_literal(fields[2], fields[3])?;
                changes.push(match operation {
                    "replace-scalar" => Change::ReplaceScalar(path, value),
                    "insert-assignment" => Change::InsertAssignment(path, value),
                    "append-array" => Change::AppendArray(path, value),
                    _ => Change::AppendArrayEntry(path, value),
                });
            }
            "remove-assignment" | "create-table" | "remove-table" | "remove-assertion" => {
                if fields.len() != 2 {
                    return Err(error());
                }
                let path = decode_pointer(fields[1])?;
                changes.push(match operation {
                    "remove-assignment" => Change::RemoveAssignment(path),
                    "create-table" => Change::CreateTable(path),
                    "remove-table" => Change::RemoveTable(path),
                    _ => Change::RemoveAssertion(path),
                });
            }
            "remove-array-element" | "remove-array-entry" => {
                if fields.len() != 3 {
                    return Err(error());
                }
                let path = decode_pointer(fields[1])?;
                let index = fields[2].parse::<usize>().map_err(|_| error())?;
                changes.push(if operation == "remove-array-element" {
                    Change::RemoveArrayElement(path, index)
                } else {
                    Change::RemoveArrayEntry(path, index)
                });
            }
            "set-assertion" => {
                if fields.len() != 3 || fields[2].is_empty() {
                    return Err(error());
                }
                changes.push(Change::SetAssertion(
                    decode_pointer(fields[1])?,
                    fields[2].to_owned(),
                ));
            }
            _ => {
                return Err(format!(
                    "line {}: unknown operation {operation:?}",
                    line_number + 1
                ))
            }
        }
    }
    Ok(changes)
}

fn apply_change(document: &mut Config, change: Change) -> cfx::Result<()> {
    match change {
        Change::ReplaceScalar(path, value) => document.replace_scalar_path(&path, value),
        Change::InsertAssignment(path, value) => document.insert_assignment_path(&path, value),
        Change::RemoveAssignment(path) => document.remove_assignment_path(&path),
        Change::CreateTable(path) => document.create_section_path(&path),
        Change::RemoveTable(path) => document.remove_section_path(&path),
        Change::AppendArray(path, value) => document.append_array_element_path(&path, value),
        Change::AppendArrayEntry(path, value) => document.append_array_table_entry_path(&path, value),
        Change::RemoveArrayElement(path, index) => document.remove_array_element_path(&path, index),
        Change::RemoveArrayEntry(path, index) => document.remove_array_table_entry_path(&path, index),
        Change::SetAssertion(path, assertion) => document.set_assertion_path(&path, &assertion),
        Change::RemoveAssertion(path) => document.remove_assertion_path(&path),
    }
}

fn read_utf8(path: &Path) -> io::Result<String> {
    let bytes = fs::read(path)?;
    String::from_utf8(bytes)
        .map_err(|error| invalid_fixture(path, format!("file is not UTF-8: {error}")))
}

fn invalid_fixture(path: &Path, message: impl Into<String>) -> io::Error {
    io::Error::new(
        io::ErrorKind::InvalidData,
        format!("{}: {}", path.display(), message.into()),
    )
}
