use cfx::{parse_cfx, ConversionErrorKind, OwnedValue, TableView, Value, ValueKind};
use std::collections::BTreeMap;

fn borrowed_name(document: &cfx::Document) -> &str {
    document.lookup_typed("name").unwrap()
}

fn borrowed_views<'doc>(document: &'doc cfx::Document) -> (Value<'doc>, TableView<'doc>) {
    let root = document.root();
    (root, root.try_as_table().unwrap())
}

#[test]
fn typed_access_checks_kinds_ranges_and_nullability() {
    let document = parse_cfx(
        b"name = \"service\"\ncount = 42\nitems = [1, 2]\nmetadata = { enabled = true }\nempty = null\n",
    )
    .unwrap();

    let name: &str = borrowed_name(&document);
    assert_eq!(name, "service");
    let count: i32 = document.lookup_typed("count").unwrap();
    assert_eq!(count, 42);
    let items: Vec<i16> = document.lookup_typed("items").unwrap();
    assert_eq!(items, vec![1, 2]);
    let metadata: BTreeMap<String, bool> = document.lookup_typed("metadata").unwrap();
    assert_eq!(metadata.get("enabled"), Some(&true));
    let empty: Option<i64> = document.lookup_typed("empty").unwrap();
    assert_eq!(empty, None);
    assert_eq!(document.root().kind(), ValueKind::Table);

    let mismatch = document.lookup("name").unwrap().try_as_i64().unwrap_err();
    assert_eq!(mismatch.kind(), ConversionErrorKind::TypeMismatch);
    let missing = document.lookup_typed::<i64>("missing").unwrap_err();
    assert_eq!(missing.kind(), ConversionErrorKind::MissingPath);
}

#[test]
fn numeric_conversions_are_explicit_and_lossless() {
    let owned_integer = OwnedValue::integer(256);
    let integer = owned_integer.as_value();
    assert_eq!(integer.convert::<u16>().unwrap(), 256);
    assert_eq!(integer.convert::<f64>().unwrap(), 256.0);

    let negative = OwnedValue::integer(-1)
        .as_value()
        .convert::<u64>()
        .unwrap_err();
    assert_eq!(negative.kind(), ConversionErrorKind::NegativeUnsigned);
    let narrow = OwnedValue::integer(256)
        .as_value()
        .convert::<u8>()
        .unwrap_err();
    assert_eq!(narrow.kind(), ConversionErrorKind::IntegerOutOfRange);
    let lossy = OwnedValue::integer(i64::MAX)
        .as_value()
        .convert::<f64>()
        .unwrap_err();
    assert_eq!(lossy.kind(), ConversionErrorKind::InexactIntegerFloat);
    let float_to_integer = OwnedValue::float(1.0)
        .as_value()
        .convert::<i64>()
        .unwrap_err();
    assert_eq!(float_to_integer.kind(), ConversionErrorKind::FloatToInteger);
    let null = OwnedValue::null().as_value().convert::<i64>().unwrap_err();
    assert_eq!(null.kind(), ConversionErrorKind::NullNotAllowed);
}

#[test]
fn iterators_and_component_paths_borrow_the_document() {
    let document = parse_cfx(b"values = [10, 20, 30]\nsettings = { mode = \"safe\" }\n").unwrap();
    let components = ["values", "1"];
    assert_eq!(
        document.lookup_path(&components).unwrap().as_integer(),
        Some(20)
    );

    let values = document.lookup("values").unwrap().as_array().unwrap();
    let collected = values
        .iter()
        .map(|value| value.try_as_i64().unwrap())
        .collect::<Vec<_>>();
    assert_eq!(collected, vec![10, 20, 30]);
    assert_eq!(values.iter().len(), 3);

    let root = document.lookup("settings").unwrap().as_table().unwrap();
    let entries = root
        .iter()
        .map(|(key, value)| (key.to_owned(), value.try_as_str().unwrap().to_owned()))
        .collect::<Vec<_>>();
    assert_eq!(entries, vec![("mode".to_owned(), "safe".to_owned())]);

    let (root_value, root_table) = borrowed_views(&document);
    assert_eq!(root_value.kind(), ValueKind::Table);
    assert_eq!(root_table.len(), 2);
}

#[test]
fn borrowed_values_cannot_be_detached_from_their_owner_typewise() {
    let document = parse_cfx(b"name = \"owned\"\n").unwrap();
    let name = borrowed_name(&document);
    assert_eq!(name, "owned");
}

#[test]
fn cfx_array_sections_use_indexed_lookup_and_canonical_blocks() {
    let document = parse_cfx(
        b"[[products]]\nname = \"Hammer\"\n---\nname = \"Nail\"\n",
    )
    .unwrap();
    assert_eq!(
        document.lookup("products[1].name").unwrap().as_str(),
        Some("Nail")
    );
    assert_eq!(
        document.canonical().unwrap(),
        b"[[products]]\nname = \"Hammer\"\n\n---\nname = \"Nail\"\n"
    );
}
