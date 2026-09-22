use crate::error::{Error, ErrorKind, Position, Result};
use crate::mode::Mode;
use std::fmt;

pub const DEFAULT_MAX_INPUT_BYTES: u64 = 64 * 1024 * 1024;
pub const DEFAULT_MAX_NESTING_DEPTH: u64 = 256;
pub const DEFAULT_MAX_TOTAL_VALUES: u64 = 100_000;
pub const DEFAULT_MAX_TABLE_ENTRIES: u64 = 100_000;
pub const DEFAULT_MAX_ARRAY_ELEMENTS: u64 = 100_000;
pub const DEFAULT_MAX_STRING_BYTES: u64 = 16 * 1024 * 1024;
pub const DEFAULT_MAX_KEY_BYTES: u64 = 1024 * 1024;
pub const DEFAULT_MAX_RETAINED_COMMENT_BYTES: u64 = 16 * 1024 * 1024;
pub const DEFAULT_MAX_OUTPUT_BYTES: u64 = 64 * 1024 * 1024;
pub const MAX_SAFE_RECURSION_DEPTH: u64 = 1024;

#[derive(Clone, Debug, Default, Eq, PartialEq)]
pub struct Limits {
    pub max_input_bytes: i64,
    pub max_nesting_depth: i64,
    pub max_total_values: i64,
    pub max_table_entries: i64,
    pub max_array_elements: i64,
    pub max_string_bytes: i64,
    pub max_key_bytes: i64,
    pub max_retained_comment_bytes: i64,
    pub max_output_bytes: i64,
}

impl Limits {
    pub fn normalize(&self) -> Result<NormalizedLimits> {
        let values = [
            ("input-bytes", self.max_input_bytes, DEFAULT_MAX_INPUT_BYTES),
            (
                "nesting-depth",
                self.max_nesting_depth,
                DEFAULT_MAX_NESTING_DEPTH,
            ),
            (
                "total-values",
                self.max_total_values,
                DEFAULT_MAX_TOTAL_VALUES,
            ),
            (
                "table-entries",
                self.max_table_entries,
                DEFAULT_MAX_TABLE_ENTRIES,
            ),
            (
                "array-elements",
                self.max_array_elements,
                DEFAULT_MAX_ARRAY_ELEMENTS,
            ),
            (
                "string-bytes",
                self.max_string_bytes,
                DEFAULT_MAX_STRING_BYTES,
            ),
            ("key-bytes", self.max_key_bytes, DEFAULT_MAX_KEY_BYTES),
            (
                "retained-comment-bytes",
                self.max_retained_comment_bytes,
                DEFAULT_MAX_RETAINED_COMMENT_BYTES,
            ),
            (
                "output-bytes",
                self.max_output_bytes,
                DEFAULT_MAX_OUTPUT_BYTES,
            ),
        ];

        let mut normalized = [0_u64; 9];
        for (index, (name, value, default)) in values.into_iter().enumerate() {
            if value < 0 {
                return Err(Box::new(Error::new(
                    ErrorKind::ResourceLimit,
                    format!("{name} limit cannot be negative"),
                )));
            }
            normalized[index] = if value == 0 { default } else { value as u64 };
        }

        Ok(NormalizedLimits {
            input_bytes: normalized[0],
            nesting_depth: normalized[1],
            total_values: normalized[2],
            table_entries: normalized[3],
            array_elements: normalized[4],
            string_bytes: normalized[5],
            key_bytes: normalized[6],
            retained_comment_bytes: normalized[7],
            output_bytes: normalized[8],
        })
    }
}

#[derive(Clone, Debug, Default, Eq, PartialEq)]
pub struct Options {
    pub mode: Mode,
    pub strict: bool,
    pub max_input_bytes: i64,
    pub max_nesting_depth: i64,
    pub max_total_values: i64,
    pub max_table_entries: i64,
    pub max_array_elements: i64,
    pub max_string_bytes: i64,
    pub max_key_bytes: i64,
    pub max_retained_comment_bytes: i64,
    pub max_output_bytes: i64,
}

impl Options {
    pub fn limits(&self) -> Limits {
        Limits {
            max_input_bytes: self.max_input_bytes,
            max_nesting_depth: self.max_nesting_depth,
            max_total_values: self.max_total_values,
            max_table_entries: self.max_table_entries,
            max_array_elements: self.max_array_elements,
            max_string_bytes: self.max_string_bytes,
            max_key_bytes: self.max_key_bytes,
            max_retained_comment_bytes: self.max_retained_comment_bytes,
            max_output_bytes: self.max_output_bytes,
        }
    }

    pub fn normalize_limits(&self) -> Result<NormalizedLimits> {
        self.limits().normalize()
    }
}

#[derive(Clone, Copy, Debug, Eq, Hash, PartialEq)]
pub enum LimitDimension {
    InputBytes,
    NestingDepth,
    TotalValues,
    TableEntries,
    ArrayElements,
    StringBytes,
    KeyBytes,
    RetainedCommentBytes,
    OutputBytes,
}

impl LimitDimension {
    pub const fn as_str(self) -> &'static str {
        match self {
            Self::InputBytes => "input-bytes",
            Self::NestingDepth => "nesting-depth",
            Self::TotalValues => "total-values",
            Self::TableEntries => "table-entries",
            Self::ArrayElements => "array-elements",
            Self::StringBytes => "string-bytes",
            Self::KeyBytes => "key-bytes",
            Self::RetainedCommentBytes => "retained-comment-bytes",
            Self::OutputBytes => "output-bytes",
        }
    }
}

impl fmt::Display for LimitDimension {
    fn fmt(&self, formatter: &mut fmt::Formatter<'_>) -> fmt::Result {
        formatter.write_str(self.as_str())
    }
}

#[derive(Clone, Copy, Debug, Eq, PartialEq)]
pub struct NormalizedLimits {
    pub input_bytes: u64,
    pub nesting_depth: u64,
    pub total_values: u64,
    pub table_entries: u64,
    pub array_elements: u64,
    pub string_bytes: u64,
    pub key_bytes: u64,
    pub retained_comment_bytes: u64,
    pub output_bytes: u64,
}

impl NormalizedLimits {
    pub const fn limit(self, dimension: LimitDimension) -> u64 {
        match dimension {
            LimitDimension::InputBytes => self.input_bytes,
            LimitDimension::NestingDepth => self.nesting_depth,
            LimitDimension::TotalValues => self.total_values,
            LimitDimension::TableEntries => self.table_entries,
            LimitDimension::ArrayElements => self.array_elements,
            LimitDimension::StringBytes => self.string_bytes,
            LimitDimension::KeyBytes => self.key_bytes,
            LimitDimension::RetainedCommentBytes => self.retained_comment_bytes,
            LimitDimension::OutputBytes => self.output_bytes,
        }
    }

    pub fn check(
        &self,
        dimension: LimitDimension,
        current: u64,
        additional: u64,
        position: Option<Position>,
    ) -> Result<()> {
        let limit = self.limit(dimension);
        let exceeds = current > limit
            || additional > limit.saturating_sub(current)
            || current.saturating_add(additional) > limit;
        if exceeds {
            let error = Error::new(
                ErrorKind::ResourceLimit,
                format!("{dimension} limit of {limit} exceeded"),
            );
            return match position {
                Some(position) => Err(Box::new(Error::at(
                    ErrorKind::ResourceLimit,
                    position,
                    format!("{dimension} limit of {limit} exceeded"),
                ))),
                None => Err(Box::new(error)),
            };
        }
        Ok(())
    }
}

#[derive(Clone, Copy, Debug, Eq, PartialEq)]
pub struct LimitTracker {
    limits: NormalizedLimits,
    input_bytes: u64,
    nesting_depth: u64,
    total_values: u64,
    table_entries: u64,
    array_elements: u64,
    string_bytes: u64,
    key_bytes: u64,
    retained_comment_bytes: u64,
    output_bytes: u64,
}

impl LimitTracker {
    pub fn new(limits: NormalizedLimits) -> Self {
        Self {
            limits,
            input_bytes: 0,
            nesting_depth: 0,
            total_values: 0,
            table_entries: 0,
            array_elements: 0,
            string_bytes: 0,
            key_bytes: 0,
            retained_comment_bytes: 0,
            output_bytes: 0,
        }
    }

    pub const fn limits(self) -> NormalizedLimits {
        self.limits
    }

    pub fn reserve(
        &mut self,
        dimension: LimitDimension,
        amount: u64,
        position: Option<Position>,
    ) -> Result<()> {
        let current = self.used(dimension);
        self.limits.check(dimension, current, amount, position)?;
        *self.used_mut(dimension) = current.checked_add(amount).ok_or_else(|| {
            Error::new(
                ErrorKind::ResourceLimit,
                format!("{dimension} accounting overflow"),
            )
        })?;
        Ok(())
    }

    pub const fn used(&self, dimension: LimitDimension) -> u64 {
        match dimension {
            LimitDimension::InputBytes => self.input_bytes,
            LimitDimension::NestingDepth => self.nesting_depth,
            LimitDimension::TotalValues => self.total_values,
            LimitDimension::TableEntries => self.table_entries,
            LimitDimension::ArrayElements => self.array_elements,
            LimitDimension::StringBytes => self.string_bytes,
            LimitDimension::KeyBytes => self.key_bytes,
            LimitDimension::RetainedCommentBytes => self.retained_comment_bytes,
            LimitDimension::OutputBytes => self.output_bytes,
        }
    }

    const fn used_mut(&mut self, dimension: LimitDimension) -> &mut u64 {
        match dimension {
            LimitDimension::InputBytes => &mut self.input_bytes,
            LimitDimension::NestingDepth => &mut self.nesting_depth,
            LimitDimension::TotalValues => &mut self.total_values,
            LimitDimension::TableEntries => &mut self.table_entries,
            LimitDimension::ArrayElements => &mut self.array_elements,
            LimitDimension::StringBytes => &mut self.string_bytes,
            LimitDimension::KeyBytes => &mut self.key_bytes,
            LimitDimension::RetainedCommentBytes => &mut self.retained_comment_bytes,
            LimitDimension::OutputBytes => &mut self.output_bytes,
        }
    }
}

#[cfg(test)]
mod tests {
    use super::{LimitDimension, LimitTracker, Limits, DEFAULT_MAX_INPUT_BYTES};
    use crate::error::{ErrorKind, Position};

    #[test]
    fn zero_selects_finite_defaults_and_negative_values_are_rejected() {
        let limits = Limits::default().normalize().unwrap();
        assert_eq!(limits.input_bytes, DEFAULT_MAX_INPUT_BYTES);
        assert!(limits.output_bytes > 0);

        let invalid = Limits {
            max_key_bytes: -1,
            ..Limits::default()
        }
        .normalize()
        .unwrap_err();
        assert_eq!(invalid.kind(), ErrorKind::ResourceLimit);
        assert!(invalid.position().is_none());
    }

    #[test]
    fn accounting_is_inclusive_and_failure_does_not_consume_budget() {
        let limits = Limits {
            max_input_bytes: 2,
            ..Limits::default()
        }
        .normalize()
        .unwrap();
        let mut tracker = LimitTracker::new(limits);
        tracker
            .reserve(LimitDimension::InputBytes, 2, Some(Position::new(2, 1, 3)))
            .unwrap();
        let error = tracker
            .reserve(LimitDimension::InputBytes, 1, Some(Position::new(2, 1, 3)))
            .unwrap_err();
        assert_eq!(error.kind(), ErrorKind::ResourceLimit);
        assert_eq!(error.position(), Some(Position::new(2, 1, 3)));
        assert_eq!(tracker.used(LimitDimension::InputBytes), 2);
    }
}
