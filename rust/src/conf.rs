use crate::document::Document;
use crate::error::Result;

pub(crate) fn parse(
    source: &[u8],
    options: &crate::limits::Options,
    filename: Option<&str>,
) -> Result<Document> {
    crate::parser::parse_line(source, crate::Mode::ModeConf, options, filename)
}

pub fn parse_conf(source: &[u8]) -> Result<Document> {
    crate::parser::parse(source, crate::Mode::ModeConf)
}

#[cfg(test)]
mod tests {
    use super::parse_conf;

    #[test]
    fn parses_raw_values_sections_and_comment_boundaries() {
        let document = parse_conf(
            b"root = value\n[server]\nport = 80\nliteral = a#b\ncommented = value # note\n",
        )
        .unwrap();
        assert_eq!(document.lookup("root").unwrap().as_str(), Some("value"));
        assert_eq!(document.lookup("server.port").unwrap().as_str(), Some("80"));
        assert_eq!(
            document.lookup("server.literal").unwrap().as_str(),
            Some("a#b")
        );
        assert_eq!(
            document.lookup("server.commented").unwrap().as_str(),
            Some("value")
        );
    }

    #[test]
    fn canonical_encoding_sorts_root_and_sections() {
        let document =
            parse_conf(b"z = last\na = first\n[b-section]\nx = two\n[a-section]\nx = one\n")
                .unwrap();
        assert_eq!(
            document.canonical().unwrap(),
            b"a = first\nz = last\n\n[a-section]\nx = one\n\n[b-section]\nx = two\n"
        );
    }

    #[test]
    fn rejects_section_that_conflicts_with_root_scalar() {
        let error = parse_conf(b"name = scalar\n[name]\n").unwrap_err();
        assert_eq!(error.kind(), crate::error::ErrorKind::ScalarTableConflict);
        assert_eq!(error.position().unwrap().offset, 15);
        assert_eq!(error.first_position().unwrap().offset, 0);
    }
}
