package lexer

// Kind enumerates all token kinds produced by the lexer.
type Kind int

const (
	// Sentinel tokens.
	TokenEOF Kind = iota

	// Structural tokens.
	TokenNewline
	TokenLBracket // [
	TokenRBracket // ]
	TokenLBrace   // {
	TokenRBrace   // }
	TokenComma    // ,
	TokenColon    // :
	TokenEqual    // =
	TokenDot      // .

	// Literal tokens.
	TokenBareKey
	TokenString
	TokenInteger
	TokenFloat
	TokenTrue
	TokenFalse
	TokenNull

	// Special tokens.
	TokenError
	TokenComment
	TokenWhitespace
)

var kindNames = map[Kind]string{
	TokenEOF:        "EOF",
	TokenNewline:    "NEWLINE",
	TokenLBracket:   "LBRACKET",
	TokenRBracket:   "RBRACKET",
	TokenLBrace:     "LBRACE",
	TokenRBrace:     "RBRACE",
	TokenComma:      "COMMA",
	TokenColon:      "COLON",
	TokenEqual:      "EQUAL",
	TokenDot:        "DOT",
	TokenBareKey:    "BARE_KEY",
	TokenString:     "STRING",
	TokenInteger:    "INTEGER",
	TokenFloat:      "FLOAT",
	TokenTrue:       "TRUE",
	TokenFalse:      "FALSE",
	TokenNull:       "NULL",
	TokenError:      "ERROR",
	TokenComment:    "COMMENT",
	TokenWhitespace: "WHITESPACE",
}

// String returns the human-readable name of a token kind.
func (k Kind) String() string {
	if s, ok := kindNames[k]; ok {
		return s
	}
	return "UNKNOWN"
}

// Token represents a single lexical unit with its kind, literal text, and
// source position.
type Token struct {
	Kind    Kind
	Literal string
	Line    int
	Column  int
}
