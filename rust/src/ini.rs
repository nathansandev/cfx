use crate::document::Document;
use crate::error::Result;

pub(crate) fn parse(
    source: &[u8],
    options: &crate::limits::Options,
    filename: Option<&str>,
) -> Result<Document> {
    crate::parser::parse_line(source, crate::Mode::ModeIni, options, filename)
}

pub fn parse_ini(source: &[u8]) -> Result<Document> {
    crate::parser::parse(source, crate::Mode::ModeIni)
}

#[cfg(test)]
mod tests {
    use super::parse_ini;

    #[test]
    fn decodes_quoted_values_and_surrogate_pairs() {
        let document =
            parse_ini(b"message = \"line\\nnext\"\nemoji = \"\\uD83D\\uDE00\"\nraw = one#two\n")
                .unwrap();
        assert_eq!(
            document.lookup("message").unwrap().as_str(),
            Some("line\nnext")
        );
        assert_eq!(document.lookup("emoji").unwrap().as_str(), Some("😀"));
        assert_eq!(document.lookup("raw").unwrap().as_str(), Some("one#two"));
    }

    #[test]
    fn canonical_encoding_quotes_values_that_need_protection() {
        let document = parse_ini(b"z = edge\nroot = \"#start\"\n").unwrap();
        assert_eq!(
            document.canonical().unwrap(),
            b"root = \"#start\"\nz = edge\n"
        );
    }
}
