use std::collections::BTreeMap;
use std::fmt;
use std::ops::Deref;

#[derive(Clone, Copy, Debug, Eq, Hash, PartialEq)]
pub enum ValueKind {
    String,
    Integer,
    Float,
    Boolean,
    Null,
    Array,
    Table,
}

impl ValueKind {
    pub const fn as_str(self) -> &'static str {
        match self {
            Self::String => "string",
            Self::Integer => "integer",
            Self::Float => "float",
            Self::Boolean => "boolean",
            Self::Null => "null",
            Self::Array => "array",
            Self::Table => "table",
        }
    }
}

impl fmt::Display for ValueKind {
    fn fmt(&self, formatter: &mut fmt::Formatter<'_>) -> fmt::Result {
        formatter.write_str(self.as_str())
    }
}

#[derive(Clone, Copy, Debug, Eq, Hash, PartialEq)]
pub enum ConversionErrorKind {
    TypeMismatch,
    IntegerOutOfRange,
    NegativeUnsigned,
    InexactIntegerFloat,
    FloatOutOfRange,
    NonFiniteFloat,
    FloatToInteger,
    NullNotAllowed,
    MissingPath,
}

impl ConversionErrorKind {
    pub const fn as_str(self) -> &'static str {
        match self {
            Self::TypeMismatch => "type-mismatch",
            Self::IntegerOutOfRange => "integer-out-of-range",
            Self::NegativeUnsigned => "negative-unsigned",
            Self::InexactIntegerFloat => "inexact-integer-float",
            Self::FloatOutOfRange => "float-out-of-range",
            Self::NonFiniteFloat => "non-finite-float",
            Self::FloatToInteger => "float-to-integer",
            Self::NullNotAllowed => "null-not-allowed",
            Self::MissingPath => "missing-path",
        }
    }
}

impl fmt::Display for ConversionErrorKind {
    fn fmt(&self, formatter: &mut fmt::Formatter<'_>) -> fmt::Result {
        formatter.write_str(self.as_str())
    }
}

#[derive(Clone, Copy, Debug, Eq, Hash, PartialEq)]
pub struct ConversionError {
    kind: ConversionErrorKind,
    expected: &'static str,
    actual: ValueKind,
}

impl ConversionError {
    pub const fn new(kind: ConversionErrorKind, expected: &'static str, actual: ValueKind) -> Self {
        Self {
            kind,
            expected,
            actual,
        }
    }

    pub const fn kind(self) -> ConversionErrorKind {
        self.kind
    }

    pub const fn expected(self) -> &'static str {
        self.expected
    }

    pub const fn actual(self) -> ValueKind {
        self.actual
    }
}

impl fmt::Display for ConversionError {
    fn fmt(&self, formatter: &mut fmt::Formatter<'_>) -> fmt::Result {
        write!(
            formatter,
            "{}: expected {}, got {}",
            self.kind, self.expected, self.actual
        )
    }
}

impl std::error::Error for ConversionError {}

pub type ValueConversionError = ConversionError;
pub type ValueConversionErrorKind = ConversionErrorKind;
pub type ValueError = ConversionError;
pub type ValueErrorKind = ConversionErrorKind;
pub type ConversionResult<T> = std::result::Result<T, ConversionError>;

pub type Table = BTreeMap<String, OwnedValue>;

#[derive(Clone, Debug)]
pub enum OwnedValue {
    String(String),
    Integer(i64),
    Float(f64),
    Boolean(bool),
    Null,
    Array(Vec<OwnedValue>),
    Table(Table),
}

impl OwnedValue {
    pub fn string(value: impl Into<String>) -> Self {
        Self::String(value.into())
    }

    pub const fn integer(value: i64) -> Self {
        Self::Integer(value)
    }

    pub const fn float(value: f64) -> Self {
        Self::Float(value)
    }

    pub const fn boolean(value: bool) -> Self {
        Self::Boolean(value)
    }

    pub const fn null() -> Self {
        Self::Null
    }

    pub fn array(values: impl Into<Vec<OwnedValue>>) -> Self {
        Self::Array(values.into())
    }

    pub fn table(values: Table) -> Self {
        Self::Table(values)
    }

    pub const fn kind(&self) -> ValueKind {
        match self {
            Self::String(_) => ValueKind::String,
            Self::Integer(_) => ValueKind::Integer,
            Self::Float(_) => ValueKind::Float,
            Self::Boolean(_) => ValueKind::Boolean,
            Self::Null => ValueKind::Null,
            Self::Array(_) => ValueKind::Array,
            Self::Table(_) => ValueKind::Table,
        }
    }

    pub fn as_value(&self) -> Value<'_> {
        Value { value: self }
    }

    pub fn as_str(&self) -> Option<&str> {
        match self {
            Self::String(value) => Some(value),
            _ => None,
        }
    }

    pub const fn as_integer(&self) -> Option<i64> {
        match self {
            Self::Integer(value) => Some(*value),
            _ => None,
        }
    }

    pub const fn as_float(&self) -> Option<f64> {
        match self {
            Self::Float(value) => Some(*value),
            _ => None,
        }
    }

    pub const fn as_boolean(&self) -> Option<bool> {
        match self {
            Self::Boolean(value) => Some(*value),
            _ => None,
        }
    }

    pub fn as_array(&self) -> Option<&[OwnedValue]> {
        match self {
            Self::Array(values) => Some(values),
            _ => None,
        }
    }

    pub fn as_table(&self) -> Option<&Table> {
        match self {
            Self::Table(values) => Some(values),
            _ => None,
        }
    }

    pub fn try_as_i64(&self) -> ConversionResult<i64> {
        self.as_value().try_as_i64()
    }

    pub fn try_as_u64(&self) -> ConversionResult<u64> {
        self.as_value().try_as_u64()
    }

    pub fn try_as_f64(&self) -> ConversionResult<f64> {
        self.as_value().try_as_f64()
    }

    pub fn try_as_f32(&self) -> ConversionResult<f32> {
        self.as_value().try_as_f32()
    }
}

impl From<String> for OwnedValue {
    fn from(value: String) -> Self {
        Self::String(value)
    }
}

impl From<&str> for OwnedValue {
    fn from(value: &str) -> Self {
        Self::String(value.to_owned())
    }
}

impl From<i64> for OwnedValue {
    fn from(value: i64) -> Self {
        Self::Integer(value)
    }
}

impl From<f64> for OwnedValue {
    fn from(value: f64) -> Self {
        Self::Float(value)
    }
}

impl From<bool> for OwnedValue {
    fn from(value: bool) -> Self {
        Self::Boolean(value)
    }
}

impl From<Vec<OwnedValue>> for OwnedValue {
    fn from(value: Vec<OwnedValue>) -> Self {
        Self::Array(value)
    }
}

impl From<Table> for OwnedValue {
    fn from(value: Table) -> Self {
        Self::Table(value)
    }
}

impl PartialEq for OwnedValue {
    fn eq(&self, other: &Self) -> bool {
        owned_value_equal(self, other)
    }
}

impl Eq for OwnedValue {}

#[derive(Clone, Copy, Debug)]
pub struct Value<'doc> {
    pub(crate) value: &'doc OwnedValue,
}

impl<'doc> Value<'doc> {
    pub fn from_ref(value: &'doc OwnedValue) -> Self {
        Self { value }
    }

    pub const fn kind(self) -> ValueKind {
        self.value.kind()
    }

    pub fn as_str(self) -> Option<&'doc str> {
        self.value.as_str()
    }

    pub const fn as_integer(self) -> Option<i64> {
        self.value.as_integer()
    }

    pub const fn as_float(self) -> Option<f64> {
        self.value.as_float()
    }

    pub const fn as_boolean(self) -> Option<bool> {
        self.value.as_boolean()
    }

    pub const fn is_null(self) -> bool {
        matches!(self.value, OwnedValue::Null)
    }

    pub fn as_array(self) -> Option<ArrayView<'doc>> {
        match self.value {
            OwnedValue::Array(values) => Some(ArrayView { values }),
            _ => None,
        }
    }

    pub fn as_table(self) -> Option<TableView<'doc>> {
        match self.value {
            OwnedValue::Table(values) => Some(TableView { values }),
            _ => None,
        }
    }

    pub fn to_owned(self) -> OwnedValue {
        self.value.clone()
    }

    pub fn equal<'other>(self, other: Value<'other>) -> bool {
        owned_value_equal(self.value, other.value)
    }

    pub fn convert<T>(self) -> ConversionResult<T>
    where
        T: FromValue<'doc>,
    {
        T::from_value(self)
    }

    pub fn try_convert<T>(self) -> ConversionResult<T>
    where
        T: FromValue<'doc>,
    {
        self.convert()
    }

    pub fn try_into_value<T>(self) -> ConversionResult<T>
    where
        T: FromValue<'doc>,
    {
        self.convert()
    }

    pub fn try_as_str(self) -> ConversionResult<&'doc str> {
        self.convert()
    }

    pub fn try_as_integer(self) -> ConversionResult<i64> {
        self.convert()
    }

    pub fn try_as_float(self) -> ConversionResult<f64> {
        self.convert()
    }

    pub fn try_as_boolean(self) -> ConversionResult<bool> {
        self.convert()
    }

    pub fn try_as_bool(self) -> ConversionResult<bool> {
        self.try_as_boolean()
    }

    pub fn try_as_i64(self) -> ConversionResult<i64> {
        self.convert()
    }

    pub fn try_as_u64(self) -> ConversionResult<u64> {
        self.convert()
    }

    pub fn try_as_f64(self) -> ConversionResult<f64> {
        self.convert()
    }

    pub fn try_as_f32(self) -> ConversionResult<f32> {
        self.convert()
    }

    pub fn try_as_array(self) -> ConversionResult<ArrayView<'doc>> {
        self.convert()
    }

    pub fn try_as_table(self) -> ConversionResult<TableView<'doc>> {
        self.convert()
    }
}

impl<'left, 'right> PartialEq<Value<'right>> for Value<'left> {
    fn eq(&self, other: &Value<'right>) -> bool {
        owned_value_equal(self.value, other.value)
    }
}

impl Eq for Value<'_> {}

#[derive(Clone, Copy, Debug)]
pub struct ArrayView<'doc> {
    values: &'doc [OwnedValue],
}

impl<'doc> ArrayView<'doc> {
    pub const fn len(self) -> usize {
        self.values.len()
    }

    pub const fn is_empty(self) -> bool {
        self.values.is_empty()
    }

    pub fn get(self, index: usize) -> Option<Value<'doc>> {
        self.values.get(index).map(Value::from_ref)
    }

    pub fn iter(self) -> ArrayIter<'doc> {
        ArrayIter {
            values: self.values.iter(),
        }
    }
}

pub struct ArrayIter<'doc> {
    values: std::slice::Iter<'doc, OwnedValue>,
}

impl<'doc> Iterator for ArrayIter<'doc> {
    type Item = Value<'doc>;

    fn next(&mut self) -> Option<Self::Item> {
        self.values.next().map(Value::from_ref)
    }

    fn size_hint(&self) -> (usize, Option<usize>) {
        self.values.size_hint()
    }
}

impl ExactSizeIterator for ArrayIter<'_> {}
impl DoubleEndedIterator for ArrayIter<'_> {
    fn next_back(&mut self) -> Option<Self::Item> {
        self.values.next_back().map(Value::from_ref)
    }
}
impl std::iter::FusedIterator for ArrayIter<'_> {}

impl<'doc> IntoIterator for ArrayView<'doc> {
    type Item = Value<'doc>;
    type IntoIter = ArrayIter<'doc>;

    fn into_iter(self) -> Self::IntoIter {
        self.iter()
    }
}

impl<'doc> IntoIterator for &ArrayView<'doc> {
    type Item = Value<'doc>;
    type IntoIter = ArrayIter<'doc>;

    fn into_iter(self) -> Self::IntoIter {
        self.iter()
    }
}

#[derive(Clone, Copy, Debug)]
pub struct TableView<'doc> {
    values: &'doc Table,
}

impl<'doc> TableView<'doc> {
    pub(crate) fn empty() -> Self {
        static EMPTY: std::sync::OnceLock<Table> = std::sync::OnceLock::new();
        Self {
            values: EMPTY.get_or_init(Table::new),
        }
    }

    pub fn len(self) -> usize {
        self.values.len()
    }

    pub fn is_empty(self) -> bool {
        self.values.is_empty()
    }

    pub fn get(self, key: &str) -> Option<Value<'doc>> {
        self.values.get(key).map(Value::from_ref)
    }

    pub fn iter(self) -> TableIter<'doc> {
        TableIter {
            values: self.values.iter(),
        }
    }

    pub fn keys(self) -> impl DoubleEndedIterator<Item = &'doc str> {
        self.values.keys().map(String::as_str)
    }

    pub fn values(self) -> impl DoubleEndedIterator<Item = Value<'doc>> {
        self.values.values().map(Value::from_ref)
    }
}

pub struct TableIter<'doc> {
    values: std::collections::btree_map::Iter<'doc, String, OwnedValue>,
}

impl<'doc> Iterator for TableIter<'doc> {
    type Item = (&'doc str, Value<'doc>);

    fn next(&mut self) -> Option<Self::Item> {
        self.values
            .next()
            .map(|(key, value)| (key.as_str(), Value::from_ref(value)))
    }

    fn size_hint(&self) -> (usize, Option<usize>) {
        self.values.size_hint()
    }
}

impl ExactSizeIterator for TableIter<'_> {}
impl DoubleEndedIterator for TableIter<'_> {
    fn next_back(&mut self) -> Option<Self::Item> {
        self.values
            .next_back()
            .map(|(key, value)| (key.as_str(), Value::from_ref(value)))
    }
}
impl std::iter::FusedIterator for TableIter<'_> {}

impl<'doc> IntoIterator for TableView<'doc> {
    type Item = (&'doc str, Value<'doc>);
    type IntoIter = TableIter<'doc>;

    fn into_iter(self) -> Self::IntoIter {
        self.iter()
    }
}

impl<'doc> IntoIterator for &TableView<'doc> {
    type Item = (&'doc str, Value<'doc>);
    type IntoIter = TableIter<'doc>;

    fn into_iter(self) -> Self::IntoIter {
        self.iter()
    }
}

impl<'doc> Deref for ArrayView<'doc> {
    type Target = [OwnedValue];

    fn deref(&self) -> &Self::Target {
        self.values
    }
}

impl<'doc> Deref for TableView<'doc> {
    type Target = Table;

    fn deref(&self) -> &Self::Target {
        self.values
    }
}

pub trait FromValue<'doc>: Sized {
    fn from_value(value: Value<'doc>) -> ConversionResult<Self>;
}

pub trait TryFromValue<'doc>: Sized {
    fn try_from_value(value: Value<'doc>) -> ConversionResult<Self>;
}

impl<'doc, T> TryFromValue<'doc> for T
where
    T: FromValue<'doc>,
{
    fn try_from_value(value: Value<'doc>) -> ConversionResult<Self> {
        T::from_value(value)
    }
}

pub trait ValueAccess<'doc> {
    fn value_kind(self) -> ValueKind;
    fn try_convert<T>(self) -> ConversionResult<T>
    where
        T: FromValue<'doc>;
    fn try_as_i64(self) -> ConversionResult<i64>;
    fn try_as_u64(self) -> ConversionResult<u64>;
    fn try_as_f64(self) -> ConversionResult<f64>;
    fn try_as_f32(self) -> ConversionResult<f32>;
}

impl<'doc> ValueAccess<'doc> for Value<'doc> {
    fn value_kind(self) -> ValueKind {
        self.kind()
    }

    fn try_convert<T>(self) -> ConversionResult<T>
    where
        T: FromValue<'doc>,
    {
        self.convert()
    }

    fn try_as_i64(self) -> ConversionResult<i64> {
        Value::try_as_i64(self)
    }

    fn try_as_u64(self) -> ConversionResult<u64> {
        Value::try_as_u64(self)
    }

    fn try_as_f64(self) -> ConversionResult<f64> {
        Value::try_as_f64(self)
    }

    fn try_as_f32(self) -> ConversionResult<f32> {
        Value::try_as_f32(self)
    }
}

fn type_error<T>(value: Value<'_>, expected: &'static str) -> ConversionResult<T> {
    Err(type_error_value(value, expected))
}

fn type_error_value(value: Value<'_>, expected: &'static str) -> ConversionError {
    let kind = if value.is_null() {
        ConversionErrorKind::NullNotAllowed
    } else {
        ConversionErrorKind::TypeMismatch
    };
    ConversionError::new(kind, expected, value.kind())
}

fn integer_error<T>(
    value: Value<'_>,
    kind: ConversionErrorKind,
    expected: &'static str,
) -> ConversionResult<T> {
    Err(ConversionError::new(kind, expected, value.kind()))
}

impl<'doc> FromValue<'doc> for Value<'doc> {
    fn from_value(value: Value<'doc>) -> ConversionResult<Self> {
        Ok(value)
    }
}

impl<'doc> FromValue<'doc> for OwnedValue {
    fn from_value(value: Value<'doc>) -> ConversionResult<Self> {
        Ok(value.to_owned())
    }
}

impl<'doc> FromValue<'doc> for &'doc str {
    fn from_value(value: Value<'doc>) -> ConversionResult<Self> {
        value
            .as_str()
            .ok_or_else(|| type_error_value(value, "string"))
    }
}

impl<'doc> FromValue<'doc> for String {
    fn from_value(value: Value<'doc>) -> ConversionResult<Self> {
        value.convert::<&'doc str>().map(str::to_owned)
    }
}

impl<'doc> FromValue<'doc> for bool {
    fn from_value(value: Value<'doc>) -> ConversionResult<Self> {
        value
            .as_boolean()
            .ok_or_else(|| type_error_value(value, "boolean"))
    }
}

impl<'doc> FromValue<'doc> for i64 {
    fn from_value(value: Value<'doc>) -> ConversionResult<Self> {
        match value.value {
            OwnedValue::Integer(integer) => Ok(*integer),
            OwnedValue::Float(_) => {
                integer_error(value, ConversionErrorKind::FloatToInteger, "i64")
            }
            _ => type_error(value, "integer"),
        }
    }
}

impl<'doc> FromValue<'doc> for i128 {
    fn from_value(value: Value<'doc>) -> ConversionResult<Self> {
        value.convert::<i64>().map(i128::from)
    }
}

impl<'doc> FromValue<'doc> for u128 {
    fn from_value(value: Value<'doc>) -> ConversionResult<Self> {
        value.convert::<u64>().map(u128::from)
    }
}

macro_rules! impl_signed_integer {
    ($($target:ty),+ $(,)?) => {
        $(
            impl<'doc> FromValue<'doc> for $target {
                fn from_value(value: Value<'doc>) -> ConversionResult<Self> {
                    if matches!(value.value, OwnedValue::Float(_)) {
                        return integer_error(
                            value,
                            ConversionErrorKind::FloatToInteger,
                            stringify!($target),
                        );
                    }
                    let integer = value.convert::<i64>()?;
                    <$target>::try_from(integer).map_err(|_| {
                        ConversionError::new(
                            ConversionErrorKind::IntegerOutOfRange,
                            stringify!($target),
                            value.kind(),
                        )
                    })
                }
            }
        )+
    };
}

macro_rules! impl_unsigned_integer {
    ($($target:ty),+ $(,)?) => {
        $(
            impl<'doc> FromValue<'doc> for $target {
                fn from_value(value: Value<'doc>) -> ConversionResult<Self> {
                    if matches!(value.value, OwnedValue::Float(_)) {
                        return integer_error(
                            value,
                            ConversionErrorKind::FloatToInteger,
                            stringify!($target),
                        );
                    }
                    let integer = value.convert::<i64>()?;
                    if integer < 0 {
                        return integer_error(
                            value,
                            ConversionErrorKind::NegativeUnsigned,
                            stringify!($target),
                        );
                    }
                    <$target>::try_from(integer as u64).map_err(|_| {
                        ConversionError::new(
                            ConversionErrorKind::IntegerOutOfRange,
                            stringify!($target),
                            value.kind(),
                        )
                    })
                }
            }
        )+
    };
}

impl_signed_integer!(i8, i16, i32, isize);
impl_unsigned_integer!(u8, u16, u32, u64, usize);

impl<'doc> FromValue<'doc> for f64 {
    fn from_value(value: Value<'doc>) -> ConversionResult<Self> {
        match value.value {
            OwnedValue::Float(number) if number.is_finite() => Ok(*number),
            OwnedValue::Float(_) => {
                integer_error(value, ConversionErrorKind::NonFiniteFloat, "finite float")
            }
            OwnedValue::Integer(integer) => {
                let converted = *integer as f64;
                if converted.is_finite() && (converted as i128) == i128::from(*integer) {
                    Ok(converted)
                } else {
                    integer_error(
                        value,
                        ConversionErrorKind::InexactIntegerFloat,
                        "exact floating-point integer",
                    )
                }
            }
            _ => type_error(value, "float or integer"),
        }
    }
}

impl<'doc> FromValue<'doc> for f32 {
    fn from_value(value: Value<'doc>) -> ConversionResult<Self> {
        match value.value {
            OwnedValue::Float(number) if number.is_finite() => {
                let converted = *number as f32;
                if converted.is_finite() && (*number == 0.0 || converted != 0.0) {
                    Ok(converted)
                } else {
                    integer_error(value, ConversionErrorKind::FloatOutOfRange, "float32")
                }
            }
            OwnedValue::Float(_) => {
                integer_error(value, ConversionErrorKind::NonFiniteFloat, "finite float")
            }
            OwnedValue::Integer(integer) => {
                let converted = *integer as f32;
                if converted.is_finite() && (converted as i128) == i128::from(*integer) {
                    Ok(converted)
                } else {
                    integer_error(
                        value,
                        ConversionErrorKind::InexactIntegerFloat,
                        "exact float32 integer",
                    )
                }
            }
            _ => type_error(value, "float or integer"),
        }
    }
}

impl<'doc> FromValue<'doc> for () {
    fn from_value(value: Value<'doc>) -> ConversionResult<Self> {
        if value.is_null() {
            Ok(())
        } else {
            integer_error(value, ConversionErrorKind::NullNotAllowed, "null")
        }
    }
}

impl<'doc, T> FromValue<'doc> for Option<T>
where
    T: FromValue<'doc>,
{
    fn from_value(value: Value<'doc>) -> ConversionResult<Self> {
        if value.is_null() {
            Ok(None)
        } else {
            T::from_value(value).map(Some)
        }
    }
}

impl<'doc, T> FromValue<'doc> for Vec<T>
where
    T: FromValue<'doc>,
{
    fn from_value(value: Value<'doc>) -> ConversionResult<Self> {
        let array = value
            .as_array()
            .ok_or_else(|| type_error_value(value, "array"))?;
        array.iter().map(T::from_value).collect()
    }
}

impl<'doc, T> FromValue<'doc> for BTreeMap<String, T>
where
    T: FromValue<'doc>,
{
    fn from_value(value: Value<'doc>) -> ConversionResult<Self> {
        let table = value
            .as_table()
            .ok_or_else(|| type_error_value(value, "table"))?;
        table
            .iter()
            .map(|(key, item)| T::from_value(item).map(|item| (key.to_owned(), item)))
            .collect()
    }
}

impl<'doc> FromValue<'doc> for ArrayView<'doc> {
    fn from_value(value: Value<'doc>) -> ConversionResult<Self> {
        value
            .as_array()
            .ok_or_else(|| type_error_value(value, "array"))
    }
}

impl<'doc> FromValue<'doc> for TableView<'doc> {
    fn from_value(value: Value<'doc>) -> ConversionResult<Self> {
        value
            .as_table()
            .ok_or_else(|| type_error_value(value, "table"))
    }
}

macro_rules! impl_std_try_from {
    ($($target:ty),+ $(,)?) => {
        $(
            impl<'doc> std::convert::TryFrom<Value<'doc>> for $target {
                type Error = ConversionError;

                fn try_from(value: Value<'doc>) -> ConversionResult<Self> {
                    <$target as FromValue<'doc>>::from_value(value)
                }
            }
        )+
    };
}

impl_std_try_from!(
    String,
    i8,
    i16,
    i32,
    i64,
    i128,
    isize,
    u8,
    u16,
    u32,
    u64,
    u128,
    usize,
    f32,
    f64,
    bool,
    OwnedValue,
    ArrayView<'doc>,
    TableView<'doc>,
);

pub fn owned_value_equal(left: &OwnedValue, right: &OwnedValue) -> bool {
    match (left, right) {
        (OwnedValue::String(left), OwnedValue::String(right)) => left == right,
        (OwnedValue::Integer(left), OwnedValue::Integer(right)) => left == right,
        (OwnedValue::Float(left), OwnedValue::Float(right)) => left.to_bits() == right.to_bits(),
        (OwnedValue::Boolean(left), OwnedValue::Boolean(right)) => left == right,
        (OwnedValue::Null, OwnedValue::Null) => true,
        (OwnedValue::Array(left), OwnedValue::Array(right)) => {
            left.len() == right.len()
                && left
                    .iter()
                    .zip(right)
                    .all(|(left, right)| owned_value_equal(left, right))
        }
        (OwnedValue::Table(left), OwnedValue::Table(right)) => {
            left.len() == right.len()
                && left.iter().all(|(key, value)| {
                    right
                        .get(key)
                        .is_some_and(|other| owned_value_equal(value, other))
                })
        }
        _ => false,
    }
}

#[cfg(test)]
mod tests {
    use super::{owned_value_equal, OwnedValue, Table, ValueKind};

    #[test]
    fn owned_values_are_borrowed_without_copying_the_document_tree() {
        let mut table = Table::new();
        table.insert(
            "items".to_owned(),
            OwnedValue::array(vec![OwnedValue::string("one"), OwnedValue::integer(2)]),
        );
        let owned = OwnedValue::table(table);
        let borrowed = owned.as_value();
        let items = borrowed.as_table().unwrap().get("items").unwrap();

        assert_eq!(borrowed.kind(), ValueKind::Table);
        assert_eq!(items.kind(), ValueKind::Array);
        assert_eq!(
            items.as_array().unwrap().get(0).unwrap().as_str(),
            Some("one")
        );
        assert_eq!(
            items.as_array().unwrap().get(1).unwrap().as_integer(),
            Some(2)
        );
    }

    #[test]
    fn equality_is_type_sensitive_and_preserves_float_bits() {
        assert!(!owned_value_equal(
            &OwnedValue::integer(1),
            &OwnedValue::float(1.0)
        ));
        assert!(!owned_value_equal(
            &OwnedValue::float(0.0),
            &OwnedValue::float(-0.0)
        ));
        assert!(owned_value_equal(
            &OwnedValue::array(vec![OwnedValue::null()]),
            &OwnedValue::array(vec![OwnedValue::null()])
        ));
    }
}
