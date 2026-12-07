use crate::config::Config;
use crate::error::Result;

pub fn parse_ini(source: &[u8]) -> Result<Config> {
    crate::parser::parse_bytes(source, crate::Mode::ModeIni)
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
            document.encode().unwrap(),
            b"root = \"#start\"\nz = edge\n"
        );
    }
}
