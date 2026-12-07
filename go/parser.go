package cfx

import (
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"
	"unicode/utf8"
)

// ParseBytes parses in-memory configuration and returns its values.
// Specify the language mode in opts.
func ParseBytes(data []byte, opts Options) (*Config, error) {
	doc, err := parseSource(data, "", opts, false)
	if err != nil {
		return nil, err
	}
	return doc.semantic, nil
}

// ParseReader reads a complete configuration stream and returns the parsed values.
// Specify the language mode in opts.
func ParseReader(r io.Reader, opts Options) (*Config, error) {
	doc, err := parseSourceReader(r, opts, false)
	if err != nil {
		return nil, err
	}
	return doc.semantic, nil
}

// ParseFile reads a configuration file and returns the parsed values.
// ModeAuto selects the language from the .conf, .ini, or .cfx extension.
func ParseFile(path string, opts Options) (*Config, error) {
	doc, err := parseSourceFile(path, opts, false)
	if err != nil {
		return nil, err
	}
	return doc.semantic, nil
}

// Unmarshal parses data and decodes the configuration values into v.
// Specify the language mode in opts.
func Unmarshal(data []byte, v any, opts Options) error {
	config, err := ParseBytes(data, opts)
	if err != nil {
		return err
	}
	return New(opts.Strict).Decode(config.Root, v)
}

// UnmarshalFile parses a configuration file and decodes its values into v.
// ModeAuto selects the language from the file extension.
func UnmarshalFile(path string, v any, opts Options) error {
	config, err := ParseFile(path, opts)
	if err != nil {
		return err
	}
	return New(opts.Strict).Decode(config.Root, v)
}

// parse dispatches lexing and parsing through the one language selection point
// shared by semantic parsing and syntax parsing.
func (d *SyntaxDocument) parse() error {
	switch d.mode {
	case ModeConf, ModeIni:
		d.tokens = lexLineSyntax(d.source, d.mode, d.filename)
		return d.parseLineSyntax()
	case ModeCfx:
		d.tokens = lexCFX(d.source, d.filename)
		for _, tok := range d.tokens {
			if tok.Kind == SyntaxTokenComment {
				if err := d.validateCFXComment(tok.Start, tok.End); err != nil {
					return err
				}
			}
		}
		return d.parseCFX()
	default:
		return validateConcreteMode(d.mode)
	}
}

// CFX parser ---------------------------------------------------------------

type cfxParser struct {
	d      *SyntaxDocument
	tokens []SyntaxToken
	index  int
	// Ambiguous numeric tokens are split in key context. Keep the original
	// stream for position scans and collect the resolved tokens for syntax consumers.
	resolved []SyntaxToken
	pending  []SyntaxToken

	currentSection []string
	openArrays     map[string]bool
	arrayScope     *cfxArrayScope
}

type cfxArrayScope struct {
	base      []string
	entryPath []string
	index     int
}

type parsedKey struct {
	text   string
	start  int
	end    int
	quoted bool
	node   *nodeData
}

type keyLocation struct {
	start int
	end   int
}

func (d *SyntaxDocument) parseCFX() error {
	d.semantic = &Config{Root: make(Table), Assertions: make(map[string]string)}
	p := &cfxParser{d: d, tokens: d.tokens, openArrays: make(map[string]bool)}
	if p.peek().Kind == SyntaxTokenBOM {
		p.take()
	}
	for {
		p.skipFullTrivia(p.d.state.rootNode)
		tok := p.peek()
		if tok.Kind == SyntaxTokenEOF {
			if p.resolved != nil {
				d.tokens = append(p.resolved, tok)
			}
			return nil
		}
		var err error
		switch tok.Kind {
		case SyntaxTokenPunctuation:
			switch tok.Text {
			case "[":
				if p.isArraySectionStart() {
					err = p.parseArraySection()
				} else {
					err = p.parseSection()
				}
			case "---":
				err = p.parseArraySeparator()
			case ".", "+":
				err = p.d.errAt(ErrorCategoryInvalidKey, tok.Start, "invalid key token")
			default:
				err = p.d.errAt(ErrorCategoryUnexpectedToken, tok.Start, "expected a section or assignment")
			}
		case SyntaxTokenBareKey:
			err = p.parseAssignment()
		case SyntaxTokenBoolean, SyntaxTokenNull:
			err = p.parseAssignment()
		case SyntaxTokenString, SyntaxTokenQuotedKey:
			// A quoted key is valid at assignment position, while a
			// quoted value cannot begin a top-level statement without '='.
			err = p.parseAssignment()
		case SyntaxTokenError:
			if tok.Text == "*" || strings.HasPrefix(tok.Text, "/*") {
				err = p.d.errAt(ErrorCategoryUnexpectedToken, tok.Start, "invalid comment or token")
			} else {
				err = p.d.errAt(ErrorCategoryInvalidKey, tok.Start, "invalid key token")
			}
		case SyntaxTokenInteger, SyntaxTokenFloat:
			err = p.parseAssignment()
		default:
			err = p.d.errAt(ErrorCategoryUnexpectedToken, tok.Start, "expected a section or assignment")
		}
		if err != nil {
			return err
		}
	}
}

func (p *cfxParser) peek() SyntaxToken {
	if len(p.pending) != 0 {
		return p.pending[0]
	}
	if p.index >= len(p.tokens) {
		return SyntaxToken{Kind: SyntaxTokenEOF, Start: len(p.d.source), End: len(p.d.source),
			Line: lineAt(p.d.source, len(p.d.source)), Column: columnAt(p.d.source, len(p.d.source))}
	}
	return p.tokens[p.index]
}

func (p *cfxParser) take() SyntaxToken {
	tok := p.peek()
	if len(p.pending) != 0 {
		p.pending = p.pending[1:]
	} else if p.index < len(p.tokens) {
		p.index++
	}
	if p.resolved != nil {
		p.resolved = append(p.resolved, tok)
	}
	return tok
}

func (p *cfxParser) at(text string) bool {
	tok := p.peek()
	return tok.Kind == SyntaxTokenPunctuation && tok.Text == text
}

func (p *cfxParser) skipFullTrivia(parent *nodeData) {
	for {
		tok := p.peek()
		if tok.Kind != SyntaxTokenWhitespace && tok.Kind != SyntaxTokenNewline && tok.Kind != SyntaxTokenComment {
			return
		}
		p.take()
		if tok.Kind == SyntaxTokenComment {
			p.d.recordComment(tok.Start, tok.End)
		}
		if parent != nil {
			kind := SyntaxNodeTrivia
			if tok.Kind == SyntaxTokenComment {
				kind = SyntaxNodeComment
			}
			parent.children = append(parent.children, p.d.newNode(kind, tok.Start, tok.End, parent.path, "", nil))
		}
	}
}

// skipInlineTrivia consumes horizontal whitespace and block comments.  A
// block comment may contain line endings, as required by CFX inline-trivia.
func (p *cfxParser) skipInlineTrivia(parent *nodeData) error {
	for {
		tok := p.peek()
		if tok.Kind == SyntaxTokenWhitespace {
			p.take()
			if parent != nil {
				parent.children = append(parent.children, p.d.newNode(SyntaxNodeTrivia, tok.Start, tok.End, parent.path, "", nil))
			}
			continue
		}
		if tok.Kind == SyntaxTokenComment && strings.HasPrefix(tok.Text, "/*") {
			p.take()
			if err := p.d.validateCFXComment(tok.Start, tok.End); err != nil {
				return err
			}
			p.d.recordComment(tok.Start, tok.End)
			if parent != nil {
				parent.children = append(parent.children, p.d.newNode(SyntaxNodeComment, tok.Start, tok.End, parent.path, "", nil))
			}
			continue
		}
		if tok.Kind == SyntaxTokenError {
			return p.d.errAt(ErrorCategoryUnexpectedToken, tok.Start, "invalid comment or token")
		}
		return nil
	}
}

func (p *cfxParser) isArraySectionStart() bool {
	if !p.at("[") || p.index+1 >= len(p.tokens) {
		return false
	}
	next := p.tokens[p.index+1]
	return next.Kind == SyntaxTokenPunctuation && next.Text == "["
}

func (p *cfxParser) parseArraySection() error {
	first := p.take()
	second := p.take()
	start := lineStartAt(p.d.source, first.Start)
	sectionNode := p.d.newNode(SyntaxNodeArraySection, start, second.End, "", "", nil)
	if err := p.skipInlineTrivia(sectionNode); err != nil {
		return err
	}
	path, pathNode, err := p.parsePath(nil)
	if err != nil {
		return err
	}
	locations := keyLocations(pathNode)
	if err := p.checkPathDepth(path, locations, pathNode.start); err != nil {
		return err
	}
	if err := p.accountPathKeys(pathNode); err != nil {
		return err
	}
	if err := p.skipInlineTrivia(nil); err != nil {
		return err
	}
	if !p.at("]") {
		return p.d.errAt(ErrorCategoryUnexpectedToken, p.peek().Start, "expected ']]' to close array section")
	}
	p.take()
	if err := p.skipInlineTrivia(nil); err != nil {
		return err
	}
	if !p.at("]") {
		return p.d.errAt(ErrorCategoryUnexpectedToken, p.peek().Start, "expected ']]' to close array section")
	}
	close := p.take()
	base, entryPath, index, err := p.openArraySection(path, locations, pathNode.start)
	if err != nil {
		return err
	}
	sectionNode.path = displayPath(base)
	sectionNode.key = lastPath(path)
	sectionNode.end = close.End
	for _, child := range sectionNode.children {
		if child != nil && (child.kind == SyntaxNodeTrivia || child.kind == SyntaxNodeComment) {
			child.path = sectionNode.path
		}
	}
	sectionNode.children = append(sectionNode.children, pathNode)
	if err := p.finishStatement(sectionNode, close.End); err != nil {
		return err
	}
	sectionNode.end = p.statementEnd(sectionNode.start, close.End)
	p.d.appendTopLevel(sectionNode)
	p.d.state.arraySections[pathKey(path)] = append(p.d.state.arraySections[pathKey(path)], sectionNode)
	p.d.state.arrayEntries[pathKey(base)] = append(p.d.state.arrayEntries[pathKey(base)], sectionNode)
	p.d.state.sections[pathKey(entryPath)] = append(p.d.state.sections[pathKey(entryPath)], sectionNode)
	if _, exists := p.d.state.values[pathKey(base)]; !exists {
		p.d.state.values[pathKey(base)] = sectionNode
	}
	if _, exists := p.d.state.values[pathKey(entryPath)]; !exists {
		p.d.state.values[pathKey(entryPath)] = sectionNode
	}
	if _, exists := p.d.state.values[pathKey(path)]; !exists {
		p.d.state.values[pathKey(path)] = sectionNode
	}
	st := &statement{node: sectionNode, path: entryPath, section: true,
		lineStart: sectionNode.start, lineEnd: sectionNode.end, removeStart: p.removalStart(first.Start),
		keyStart: pathNode.start, keyEnd: pathNode.end, sectionPath: append([]string(nil), entryPath...),
		arraySection: true, arrayBase: append([]string(nil), base...), arrayIndex: index,
		arrayEntryPath: append([]string(nil), entryPath...)}
	// Record the header under the source path, resolved array base, and entry
	// path so later conflicts can cite the first array-section declaration.
	for _, key := range []string{pathKey(path), pathKey(base), pathKey(entryPath)} {
		if p.d.decls[key] == nil {
			p.d.decls[key] = st
		}
	}
	p.d.state.statements = append(p.d.state.statements, st)
	p.currentSection = append([]string(nil), entryPath...)
	p.arrayScope = &cfxArrayScope{base: append([]string(nil), base...), entryPath: append([]string(nil), entryPath...), index: index}
	return nil
}

func (p *cfxParser) parseArraySeparator() error {
	separator := p.take()
	if p.arrayScope == nil {
		return p.d.errAt(ErrorCategoryUnexpectedToken, separator.Start, "array entry separator is outside an array section")
	}
	index, entryPath, err := p.appendArrayEntry(p.arrayScope.base, separator.Start)
	if err != nil {
		return err
	}
	start := lineStartAt(p.d.source, separator.Start)
	separatorNode := p.d.newNode(SyntaxNodeArraySeparator, start, separator.End,
		displayPath(entryPath), "", nil)
	if err := p.finishStatement(separatorNode, separator.End); err != nil {
		return err
	}
	separatorNode.end = p.statementEnd(separatorNode.start, separator.End)
	p.d.appendTopLevel(separatorNode)
	p.d.state.arrayEntries[pathKey(p.arrayScope.base)] = append(
		p.d.state.arrayEntries[pathKey(p.arrayScope.base)], separatorNode)
	p.d.state.sections[pathKey(entryPath)] = append(p.d.state.sections[pathKey(entryPath)], separatorNode)
	if _, exists := p.d.state.values[pathKey(entryPath)]; !exists {
		p.d.state.values[pathKey(entryPath)] = separatorNode
	}
	st := &statement{node: separatorNode, path: entryPath, lineStart: separatorNode.start,
		lineEnd: separatorNode.end, removeStart: p.removalStart(separator.Start), sectionPath: append([]string(nil), entryPath...),
		arraySeparator: true, arrayBase: append([]string(nil), p.arrayScope.base...), arrayIndex: index,
		arrayEntryPath: append([]string(nil), entryPath...)}
	if p.d.decls[pathKey(entryPath)] == nil {
		p.d.decls[pathKey(entryPath)] = st
	}
	p.d.state.statements = append(p.d.state.statements, st)
	p.currentSection = append([]string(nil), entryPath...)
	p.arrayScope.entryPath = append([]string(nil), entryPath...)
	p.arrayScope.index = index
	return nil
}

func (p *cfxParser) parseSection() error {
	open := p.take()
	start := lineStartAt(p.d.source, open.Start)
	sectionNode := p.d.newNode(SyntaxNodeSection, start, open.End, "", "", nil)
	if err := p.skipInlineTrivia(sectionNode); err != nil {
		return err
	}
	path, pathNode, err := p.parsePath(nil)
	if err != nil {
		return err
	}
	locations := keyLocations(pathNode)
	if err := p.checkPathDepth(path, locations, pathNode.start); err != nil {
		return err
	}
	if err := p.accountPathKeys(pathNode); err != nil {
		return err
	}
	if err := p.skipInlineTrivia(nil); err != nil {
		return err
	}
	if !p.at("]") {
		return p.d.errAt(ErrorCategoryUnexpectedToken, p.peek().Start, "expected ']' to close section")
	}
	close := p.take()
	selectedPath, throughArray, err := p.selectSection(path, locations, pathNode.start)
	if err != nil {
		return err
	}
	sectionNode.path = displayPath(selectedPath)
	sectionNode.key = lastPath(path)
	sectionNode.end = close.End
	for _, child := range sectionNode.children {
		if child != nil && (child.kind == SyntaxNodeTrivia || child.kind == SyntaxNodeComment) {
			child.path = sectionNode.path
		}
	}
	sectionNode.children = append(sectionNode.children, pathNode)
	if err := p.finishStatement(sectionNode, close.End); err != nil {
		return err
	}
	sectionNode.end = p.statementEnd(sectionNode.start, close.End)
	p.d.appendTopLevel(sectionNode)
	p.d.state.sections[pathKey(selectedPath)] = append(p.d.state.sections[pathKey(selectedPath)], sectionNode)
	if _, exists := p.d.state.values[pathKey(selectedPath)]; !exists {
		p.d.state.values[pathKey(selectedPath)] = sectionNode
	}
	st := &statement{node: sectionNode, path: selectedPath, section: true,
		lineStart: sectionNode.start, lineEnd: sectionNode.end, removeStart: p.removalStart(open.Start),
		keyStart: pathNode.start, keyEnd: pathNode.end, sectionPath: append([]string(nil), selectedPath...),
		arrayBase: sectionArrayBase(selectedPath), arrayIndex: sectionArrayIndex(selectedPath),
		arrayEntryPath: sectionArrayEntryPath(selectedPath)}
	prior := p.d.decls[pathKey(selectedPath)]
	sectionKeyStart := pathNode.start
	if location, ok := locationAt(locations, len(locations)-1); ok {
		sectionKeyStart = location.start
	}
	if prior == nil || (prior.node == nil && prior.keyStart == sectionKeyStart) {
		p.d.decls[pathKey(selectedPath)] = st
	}
	p.d.state.statements = append(p.d.state.statements, st)
	if !throughArray {
		p.arrayScope = nil
	}
	p.currentSection = append([]string(nil), selectedPath...)
	return nil
}

func (p *cfxParser) parseAssignment() error {
	startTok := p.peek()
	start := lineStartAt(p.d.source, startTok.Start)
	path, pathNode, err := p.parsePath(nil)
	if err != nil {
		return err
	}
	locations := keyLocations(pathNode)
	fullPath := append(append([]string(nil), p.currentSection...), path...)
	fullLocations := make([]keyLocation, len(fullPath))
	for i := range fullLocations {
		fullLocations[i] = keyLocation{start: -1, end: -1}
	}
	copy(fullLocations[len(p.currentSection):], locations)
	if err := p.checkPathDepth(fullPath[:len(fullPath)-1], fullLocations, pathNode.start); err != nil {
		return err
	}
	if err := p.accountPathKeys(pathNode); err != nil {
		return err
	}
	if err := p.skipInlineTrivia(nil); err != nil {
		return err
	}
	pathText := displayPath(fullPath)
	assignment := p.d.newNode(SyntaxNodeAssignment, start, start, pathText, lastPath(fullPath), nil)
	assignment.children = append(assignment.children, pathNode)
	assertion := ""
	assertionStart, assertionEnd := -1, -1
	assertionNameStart, assertionNameEnd := -1, -1
	var assertNode *nodeData
	if p.at(":") {
		p.take()
		assertionStart = pathNode.end
		assertNode = p.d.newNode(SyntaxNodeAssertion, assertionStart, assertionStart, pathText, "", nil)
		assignment.children = append(assignment.children, assertNode)
		if err := p.skipInlineTrivia(assertNode); err != nil {
			return err
		}
		typeTok := p.peek()
		if !isTypeName(typeTok.Text) || (typeTok.Kind != SyntaxTokenBareKey && typeTok.Kind != SyntaxTokenBoolean && typeTok.Kind != SyntaxTokenNull) {
			return p.d.errAt(ErrorCategoryUnexpectedToken, typeTok.Start, "expected a type assertion name")
		}
		p.take()
		assertionNameStart, assertionNameEnd = typeTok.Start, typeTok.End
		assertionEnd = typeTok.End
		assertion = strings.ToLower(typeTok.Text)
		assertNode.assertion = assertion
		assertNode.end = assertionEnd
		if !knownAssertion(assertion) {
			return p.d.errAt(ErrorCategoryUnknownTypeAssertion, assertionNameStart,
				fmt.Sprintf("unknown type assertion %q", p.d.source[assertionNameStart:assertionNameEnd]))
		}
	}
	if err := p.skipInlineTrivia(assignment); err != nil {
		return err
	}
	if !p.at("=") {
		return p.d.errAt(ErrorCategoryUnexpectedToken, p.peek().Start, "expected '=' after assignment path")
	}
	p.take()
	if err := p.skipInlineTrivia(assignment); err != nil {
		return err
	}
	if _, err := p.ensureOpenTable(fullPath[:len(fullPath)-1], fullLocations, startTok.Start); err != nil {
		return err
	}
	value, valueNode, err := p.parseValue(len(fullPath) - 1)
	if err != nil {
		return err
	}
	if assertion != "" {
		if !assertionAccepts(assertion, value) {
			return p.d.errAt(ErrorCategoryTypeAssertionMismatch, assertionNameStart,
				fmt.Sprintf("type assertion %q does not accept this value", p.d.source[assertionNameStart:assertionNameEnd]))
		}
	}

	if err := p.installAssignment(fullPath, fullLocations, value, valueNode, startTok.Start); err != nil {
		return err
	}
	valueNode.path = pathText
	assignment.end = valueNode.end
	assignment.value = value
	assignment.assertion = assertion
	assignment.children = append(assignment.children, valueNode)
	if err := p.finishStatement(assignment, valueNode.end); err != nil {
		return err
	}
	assignment.end = p.statementEnd(assignment.start, valueNode.end)
	p.d.appendTopLevel(assignment)
	p.d.state.assignments[pathKey(fullPath)] = assignment
	p.d.state.values[pathKey(fullPath)] = valueNode
	st := &statement{node: assignment, path: fullPath, lineStart: assignment.start, lineEnd: assignment.end,
		removeStart: p.removalStart(startTok.Start),
		keyStart:    pathNode.start, keyEnd: pathNode.end, valueStart: valueNode.start, valueEnd: valueNode.end,
		assertionStart: assertionStart, assertionEnd: assertionEnd,
		assertionNameStart: assertionNameStart, assertionNameEnd: assertionNameEnd, valueNode: valueNode,
		sectionPath: append([]string(nil), p.currentSection...),
		arrayBase:   sectionArrayBase(fullPath), arrayIndex: sectionArrayIndex(fullPath),
		arrayEntryPath: sectionArrayEntryPath(fullPath)}
	p.d.decls[pathKey(fullPath)] = st
	p.d.state.statements = append(p.d.state.statements, st)
	if assertion != "" {
		p.d.semantic.Assertions[assertionPath(fullPath)] = assertion
	}
	return nil
}

func (p *cfxParser) finishStatement(parent *nodeData, valueEnd int) error {
	_ = valueEnd
	if err := p.skipInlineTrivia(parent); err != nil {
		return err
	}
	if p.peek().Kind == SyntaxTokenComment && !strings.HasPrefix(p.peek().Text, "/*") {
		tok := p.take()
		p.d.recordComment(tok.Start, tok.End)
		parent.children = append(parent.children, p.d.newNode(SyntaxNodeComment, tok.Start, tok.End, parent.path, "", nil))
	}
	if p.peek().Kind == SyntaxTokenNewline {
		tok := p.take()
		parent.children = append(parent.children, p.d.newNode(SyntaxNodeTrivia, tok.Start, tok.End, parent.path, "", nil))
		return nil
	}
	if p.peek().Kind != SyntaxTokenEOF {
		return p.d.errAt(ErrorCategoryUnexpectedToken, p.peek().Start,
			"a top-level statement must end at a line ending")
	}
	return nil
}

func (p *cfxParser) statementEnd(start, fallback int) int {
	for _, tok := range p.tokens {
		if tok.Start < fallback || tok.Start < start {
			continue
		}
		if tok.Kind == SyntaxTokenNewline {
			return tok.End
		}
		if tok.Kind == SyntaxTokenEOF {
			return tok.End
		}
	}
	return fallback
}

func (p *cfxParser) removalStart(tokenStart int) int {
	lineStart := lineStartAt(p.d.source, tokenStart)
	candidate := lineStart
	for _, tok := range p.tokens {
		if tok.Kind != SyntaxTokenComment || !strings.HasPrefix(tok.Text, "/*") || tok.End > tokenStart {
			continue
		}
		if strings.ContainsAny(string(p.d.source[tok.End:tokenStart]), "\r\n") {
			continue
		}
		if tok.End > candidate {
			candidate = tok.End
		}
	}
	if candidate == lineStart {
		return lineStart
	}
	for candidate < tokenStart && isHSpace(p.d.source[candidate]) {
		candidate++
	}
	return candidate
}

func (p *cfxParser) parsePath(parent *nodeData) ([]string, *nodeData, error) {
	_ = parent
	first, err := p.parseKey(parent)
	if err != nil {
		return nil, nil, err
	}
	parts := []string{first.text}
	pathNode := p.d.newNode(SyntaxNodePath, first.start, first.end, displayPath(parts), first.text, nil)
	pathNode.children = append(pathNode.children, first.node)
	for {
		if err := p.skipInlineTrivia(pathNode); err != nil {
			return nil, nil, err
		}
		if !p.at(".") {
			break
		}
		p.take()
		if err := p.skipInlineTrivia(pathNode); err != nil {
			return nil, nil, err
		}
		next, keyErr := p.parseKey(nil)
		if keyErr != nil {
			return nil, nil, keyErr
		}
		parts = append(parts, next.text)
		pathNode.end = next.end
		pathNode.path = displayPath(parts)
		pathNode.children = append(pathNode.children, next.node)
	}
	return parts, pathNode, nil
}

func keyLocations(pathNode *nodeData) []keyLocation {
	if pathNode == nil {
		return nil
	}
	locations := make([]keyLocation, 0, len(pathNode.children))
	for _, child := range pathNode.children {
		if child != nil && child.kind == SyntaxNodeKey {
			locations = append(locations, keyLocation{start: child.start, end: child.end})
		}
	}
	return locations
}

func locationAt(locations []keyLocation, index int) (keyLocation, bool) {
	if index < 0 || index >= len(locations) || locations[index].start < 0 {
		return keyLocation{}, false
	}
	return locations[index], true
}

func (p *cfxParser) checkPathDepth(path []string, locations []keyLocation, fallback int) error {
	if int64(len(path)) <= p.d.limits.nestingDepth {
		return nil
	}
	index := len(path) - 1
	if p.d.limits.nestingDepth >= 0 && p.d.limits.nestingDepth < int64(len(path)) {
		index = int(p.d.limits.nestingDepth)
	}
	offset := fallback
	if location, ok := locationAt(locations, index); ok {
		offset = location.start
	}
	return p.d.errAt(ErrorCategoryResourceLimit, offset,
		fmt.Sprintf("nesting depth exceeds limit of %d", p.d.limits.nestingDepth))
}

func (p *cfxParser) accountPathKeys(pathNode *nodeData) error {
	for _, child := range pathNode.children {
		if child == nil || child.kind != SyntaxNodeKey {
			continue
		}
		if err := p.d.accountKey(child.key, child.start); err != nil {
			return err
		}
	}
	return nil
}

func basicStringStoppedAtLineEnd(source []byte, tok SyntaxToken) bool {
	if tok.End >= len(source) {
		return false
	}
	switch source[tok.End] {
	case '\r':
		return true
	case '\n':
		// A backslash immediately before CRLF is consumed by the scanner as
		// an invalid escape. Do not replace that more precise error with a
		// line-ending error at the LF byte.
		return tok.End == tok.Start || tok.End == 0 || source[tok.End-1] != '\r'
	default:
		return false
	}
}

func looksLikeNumericCandidate(text string) bool {
	if text == "" || (text[0] != '-' && text[0] != '+' && text[0] != '.') {
		return false
	}
	for i := 0; i < len(text); i++ {
		if !isNumericCandidateChar(text[i]) {
			return false
		}
	}
	return true
}

func (p *cfxParser) parseKey(parent *nodeData) (parsedKey, error) {
	p.splitNumericKeyPath()
	tok := p.peek()
	switch tok.Kind {
	case SyntaxTokenBareKey, SyntaxTokenBoolean, SyntaxTokenNull:
		p.take()
		n := p.d.newNode(SyntaxNodeKey, tok.Start, tok.End, "", tok.Text, nil)
		if parent != nil {
			parent.children = append(parent.children, n)
		}
		return parsedKey{text: tok.Text, start: tok.Start, end: tok.End, node: n}, nil
	case SyntaxTokenString, SyntaxTokenQuotedKey:
		if p.index < len(p.tokens) {
			// Quoted keys and string values share the source delimiter, but
			// the syntax token stream exposes the key context explicitly.
			p.tokens[p.index].Kind = SyntaxTokenQuotedKey
		}
		p.take()
		if strings.HasPrefix(tok.Text, `"""`) {
			return parsedKey{}, p.d.errAt(ErrorCategoryInvalidKey, tok.Start, "multiline strings are not valid key components")
		}
		value, err := decodeCFXString(tok.Text, tok.Start, false)
		if err != nil {
			if err.category == ErrorCategoryInvalidString && err.offset == tok.Start &&
				basicStringStoppedAtLineEnd(p.d.source, tok) {
				return parsedKey{}, p.d.errAt(ErrorCategoryInvalidString, tok.End, "line ending in basic string")
			}
			return parsedKey{}, p.d.errAt(err.category, err.offset, err.message)
		}
		if value == "" {
			return parsedKey{}, p.d.errAt(ErrorCategoryInvalidKey, tok.Start, "quoted key must not be empty")
		}
		if containsControl(value) {
			return parsedKey{}, p.d.errAt(ErrorCategoryInvalidKey, tok.Start, "quoted key contains a control character")
		}
		n := p.d.newNode(SyntaxNodeKey, tok.Start, tok.End, "", value, nil)
		if parent != nil {
			parent.children = append(parent.children, n)
		}
		return parsedKey{text: value, start: tok.Start, end: tok.End, quoted: true, node: n}, nil
	case SyntaxTokenInteger, SyntaxTokenFloat:
		if validBareKey(tok.Text) {
			p.take()
			n := p.d.newNode(SyntaxNodeKey, tok.Start, tok.End, "", tok.Text, nil)
			if parent != nil {
				parent.children = append(parent.children, n)
			}
			return parsedKey{text: tok.Text, start: tok.Start, end: tok.End, node: n}, nil
		}
		return parsedKey{}, p.d.errAt(ErrorCategoryInvalidKey, tok.Start, "expected a key")
	default:
		return parsedKey{}, p.d.errAt(ErrorCategoryInvalidKey, tok.Start, "expected a key")
	}
}

// splitNumericKeyPath reclassifies a hyphen-start numeric token and its path
// suffix when the grammar expects a key. Number scanning in value position
// still consumes the full numeric candidate, including decimal points.
func (p *cfxParser) splitNumericKeyPath() {
	if len(p.pending) != 0 {
		return
	}
	tok := p.peek()
	if tok.Kind != SyntaxTokenFloat || !strings.HasPrefix(tok.Text, "-") {
		return
	}
	source := p.d.source
	keyEnd := scanCFXBareToken(source, tok.Start)
	if keyEnd >= tok.End || source[keyEnd] != '.' {
		return
	}
	end := keyEnd
	for end < len(source) && (isBareChar(source[end]) || source[end] == '.') {
		end++
	}
	next := p.index
	for p.tokens[next].Start < end {
		next++
	}
	if p.tokens[next-1].End != end {
		return
	}
	if p.resolved == nil {
		p.resolved = make([]SyntaxToken, p.index, len(p.tokens))
		copy(p.resolved, p.tokens[:p.index])
	}
	for start := tok.Start; start < end; {
		stop, kind := start+1, SyntaxTokenPunctuation
		if source[start] != '.' {
			stop = scanCFXBareToken(source, start)
			kind = SyntaxTokenBareKey
			if !isBareStart(source[start]) {
				kind = SyntaxTokenInteger // A digit-start component remains invalid.
			}
		}
		component := tokenAtPosition(source, kind, start, stop, tok.Line, tok.Column+start-tok.Start)
		switch component.Text {
		case "---":
			component.Kind = SyntaxTokenPunctuation
		case "true", "false":
			component.Kind = SyntaxTokenBoolean
		case "null":
			component.Kind = SyntaxTokenNull
		}
		p.pending = append(p.pending, component)
		start = stop
	}
	p.index = next
}

type valueParseError struct {
	category ErrorCategory
	offset   int
	message  string
}

func (p *cfxParser) parseValue(depth int) (Value, *nodeData, error) {
	tok := p.peek()
	if tok.Kind == SyntaxTokenError {
		return nil, nil, p.d.errAt(ErrorCategoryUnexpectedToken, tok.Start, "invalid token in value")
	}
	switch {
	case tok.Kind == SyntaxTokenString:
		p.take()
		multiline := strings.HasPrefix(tok.Text, `"""`)
		value, err := decodeCFXString(tok.Text, tok.Start, multiline)
		if err != nil {
			if !multiline && err.category == ErrorCategoryInvalidString && err.offset == tok.Start &&
				basicStringStoppedAtLineEnd(p.d.source, tok) {
				return nil, nil, p.d.errAt(ErrorCategoryInvalidString, tok.End, "line ending in basic string")
			}
			return nil, nil, p.d.errAt(err.category, err.offset, err.message)
		}
		v := String{S: value}
		if err := p.accountValue(v, tok.Start, depth); err != nil {
			return nil, nil, err
		}
		n := p.d.newNode(SyntaxNodeString, tok.Start, tok.End, "", "", v)
		return v, n, nil
	case tok.Kind == SyntaxTokenBoolean || tok.Kind == SyntaxTokenNull ||
		(tok.Kind == SyntaxTokenBareKey && (tok.Text == "true" || tok.Text == "false" || tok.Text == "null")):
		p.take()
		var v Value
		switch tok.Text {
		case "true":
			v = Bool{B: true}
		case "false":
			v = Bool{B: false}
		default:
			v = Null{}
		}
		if err := p.accountValue(v, tok.Start, depth); err != nil {
			return nil, nil, err
		}
		n := p.d.newNode(valueNodeKind(v), tok.Start, tok.End, "", "", v)
		return v, n, nil
	case tok.Kind == SyntaxTokenBareKey && isNonFinite(tok.Text):
		p.take()
		return nil, nil, p.d.errAt(ErrorCategoryNonFiniteFloat, tok.Start, "non-finite float is not a CFX value")
	case tok.Kind == SyntaxTokenInteger || tok.Kind == SyntaxTokenFloat ||
		(tok.Kind == SyntaxTokenBareKey && looksLikeNumericCandidate(tok.Text)):
		p.take()
		v, err := parseCFXNumber(tok.Text, tok.Start)
		if err != nil {
			return nil, nil, p.d.errAt(err.category, err.offset, err.message)
		}
		if err := p.accountValue(v, tok.Start, depth); err != nil {
			return nil, nil, err
		}
		n := p.d.newNode(valueNodeKind(v), tok.Start, tok.End, "", "", v)
		return v, n, nil
	case tok.Kind == SyntaxTokenPunctuation && tok.Text == "[":
		return p.parseArray(depth + 1)
	case tok.Kind == SyntaxTokenPunctuation && tok.Text == "{":
		return p.parseInlineTable(depth + 1)
	case tok.Kind == SyntaxTokenPunctuation && (tok.Text == "." || tok.Text == "+"):
		return nil, nil, p.d.errAt(ErrorCategoryInvalidNumber, tok.Start, "invalid numeric candidate")
	default:
		return nil, nil, p.d.errAt(ErrorCategoryUnexpectedToken, tok.Start, "expected a value")
	}
}

func (p *cfxParser) parseArray(depth int) (Value, *nodeData, error) {
	open := p.take()
	if int64(depth) > p.d.limits.nestingDepth {
		return nil, nil, p.d.errAt(ErrorCategoryResourceLimit, open.Start,
			fmt.Sprintf("nesting depth exceeds limit of %d", p.d.limits.nestingDepth))
	}
	if err := p.accountValue(Array{}, open.Start, depth-1); err != nil {
		return nil, nil, err
	}
	n := p.d.newNode(SyntaxNodeArray, open.Start, open.End, "", "", nil)
	p.skipFullTrivia(n)
	values := make([]Value, 0)
	if p.at("]") {
		close := p.take()
		n.end = close.End
		v := Array{V: values}
		n.value = v
		return v, n, nil
	}
	for {
		// ParseReader and account the element first so string/total/table checks run
		// before array-elements when the same element would violate both
		// (shared limit-precedence order).
		value, child, err := p.parseValue(depth)
		if err != nil {
			return nil, nil, err
		}
		if int64(len(values)) >= p.d.limits.arrayElements {
			return nil, nil, p.d.errAt(ErrorCategoryResourceLimit, child.start,
				fmt.Sprintf("array elements exceed limit of %d", p.d.limits.arrayElements))
		}
		values = append(values, value)
		element := p.d.newNode(SyntaxNodeArrayElement, child.start, child.end, "", "", value)
		element.children = append(element.children, child)
		n.children = append(n.children, element)
		p.skipFullTrivia(n)
		if p.at(",") {
			p.take()
			p.skipFullTrivia(n)
			if p.at("]") {
				close := p.take()
				n.end = close.End
				v := Array{V: values}
				n.value = v
				return v, n, nil
			}
			continue
		}
		if p.at("]") {
			close := p.take()
			n.end = close.End
			v := Array{V: values}
			n.value = v
			return v, n, nil
		}
		return nil, nil, p.d.errAt(ErrorCategoryUnexpectedToken, p.peek().Start, "expected ',' or ']' in array")
	}
}

func (p *cfxParser) parseInlineTable(depth int) (Value, *nodeData, error) {
	open := p.take()
	if int64(depth) > p.d.limits.nestingDepth {
		return nil, nil, p.d.errAt(ErrorCategoryResourceLimit, open.Start,
			fmt.Sprintf("nesting depth exceeds limit of %d", p.d.limits.nestingDepth))
	}
	if err := p.accountValue(TableValue{}, open.Start, depth-1); err != nil {
		return nil, nil, err
	}
	n := p.d.newNode(SyntaxNodeInlineTable, open.Start, open.End, "", "", nil)
	p.skipFullTrivia(n)
	table := make(Table)
	keyOffsets := make(map[string]int)
	if p.at("}") {
		close := p.take()
		n.end = close.End
		v := TableValue{T: table}
		n.value = v
		return v, n, nil
	}
	for {
		// The key belongs to the table-entry node. Passing the inline table as
		// the parent would put the same node in two places and make Parent
		// ambiguous for callers walking the syntax tree.
		key, err := p.parseKey(nil)
		if err != nil {
			return nil, nil, err
		}
		if err := p.d.accountKey(key.text, key.start); err != nil {
			return nil, nil, err
		}
		if err := p.skipInlineTrivia(n); err != nil {
			return nil, nil, err
		}
		if p.at(".") {
			return nil, nil, p.d.errAt(ErrorCategoryUnexpectedToken, p.peek().Start, "dotted keys are not valid inside inline tables")
		}
		if !p.at("=") {
			return nil, nil, p.d.errAt(ErrorCategoryUnexpectedToken, p.peek().Start, "expected '=' in inline table")
		}
		p.take()
		p.skipFullTrivia(n)
		value, child, err := p.parseValue(depth)
		if err != nil {
			return nil, nil, err
		}
		if prior, exists := keyOffsets[key.text]; exists {
			first := makePosition(p.d.source, prior)
			return nil, nil, p.d.errAtWithFirst(ErrorCategoryDuplicateKey, key.start,
				fmt.Sprintf("duplicate inline-table key %q", key.text), &first)
		}
		// Charge the table entry before insertion so a limit failure does not
		// leave a member in the semantic table.
		if err := p.d.accountEntry(key.start); err != nil {
			return nil, nil, err
		}
		keyOffsets[key.text] = key.start
		table[key.text] = value
		entry := p.d.newNode(SyntaxNodeTableEntry, key.start, child.end, "", key.text, value)
		entry.children = append(entry.children, key.node, child)
		n.children = append(n.children, entry)
		p.skipFullTrivia(n)
		if p.at(",") {
			p.take()
			p.skipFullTrivia(n)
			if p.at("}") {
				close := p.take()
				n.end = close.End
				v := TableValue{T: table}
				n.value = v
				return v, n, nil
			}
			continue
		}
		if p.at("}") {
			close := p.take()
			n.end = close.End
			v := TableValue{T: table}
			n.value = v
			return v, n, nil
		}
		return nil, nil, p.d.errAt(ErrorCategoryUnexpectedToken, p.peek().Start, "expected ',' or '}' in inline table")
	}
}

func (p *cfxParser) accountValue(value Value, offset int, depth int) error {
	_ = depth
	// Shared precedence: string-bytes, then total-values (table-entries are
	// charged at the insertion site before the member is stored).
	if err := p.d.accountString(value, offset); err != nil {
		return err
	}
	if p.d.usage.totalValues >= p.d.limits.totalValues {
		return p.d.errAt(ErrorCategoryResourceLimit, offset,
			fmt.Sprintf("total values exceed limit of %d", p.d.limits.totalValues))
	}
	p.d.usage.totalValues++
	return nil
}

func (p *cfxParser) installAssignment(path []string, locations []keyLocation, value Value, valueNode *nodeData, offset int) error {
	if len(path) == 0 {
		// Empty paths are a parser/source defect, not an edit-API misuse.
		return p.d.errAt(ErrorCategoryInvalidKey, offset, "empty assignment path")
	}
	parent, err := p.ensureOpenTable(path[:len(path)-1], locations, offset)
	if err != nil {
		return err
	}
	leaf := path[len(path)-1]
	if existing, exists := parent[leaf]; exists {
		prior := p.d.decls[pathKey(path)]
		if _, isTable := existing.(TableValue); isTable &&
			(prior == nil || prior.node == nil || prior.node.value == nil) {
			return p.d.conflictError(ErrorCategoryScalarTableConflict, offset,
				fmt.Sprintf("assignment %q conflicts with a table", leaf), prior)
		}
		if prior != nil && prior.node != nil && prior.node.value == nil {
			return p.d.conflictError(ErrorCategoryScalarTableConflict, offset,
				fmt.Sprintf("assignment %q conflicts with a table", leaf), prior)
		}
		return p.d.conflictError(ErrorCategoryDuplicateKey, offset,
			fmt.Sprintf("duplicate assignment key %q", leaf), prior)
	}
	entryOffset := offset
	if leafLocation, ok := locationAt(locations, len(path)-1); ok {
		entryOffset = leafLocation.start
	}
	if err := p.d.accountEntry(entryOffset); err != nil {
		return err
	}
	parent[leaf] = value
	if err := p.registerNestedValues(path, value, valueNode); err != nil {
		return err
	}
	return nil
}

func (p *cfxParser) ensureOpenTable(path []string, locations []keyLocation, offset int) (Table, error) {
	var current Value = TableValue{T: p.d.semantic.Root}
	diagnosticOffset := pathStartOffset(path, locations, offset)
	for i, part := range path {
		prefix := path[:i+1]
		partLocation, hasLocation := pathLocation(path, locations, i)
		partOffset := offset
		if hasLocation {
			partOffset = partLocation.start
		}
		if int64(i+1) > p.d.limits.nestingDepth {
			return nil, p.d.errAt(ErrorCategoryResourceLimit, partOffset,
				fmt.Sprintf("nesting depth exceeds limit of %d", p.d.limits.nestingDepth))
		}
		switch container := current.(type) {
		case TableValue:
			if _, isIndex := pathIndexComponent(part); isIndex {
				return nil, p.d.conflictError(ErrorCategoryScalarTableConflict, diagnosticOffset,
					fmt.Sprintf("array index %q does not identify an open table", part), p.d.decls[pathKey(prefix)])
			}
			value, exists := container.T[part]
			if !exists {
				t := make(Table)
				if err := p.accountSyntheticTable(partOffset); err != nil {
					return nil, err
				}
				if err := p.d.accountEntry(partOffset); err != nil {
					return nil, err
				}
				container.T[part] = TableValue{T: t}
				p.registerSyntheticTable(prefix, partOffset, partLocation, hasLocation)
				current = TableValue{T: t}
				continue
			}
			if array, ok := value.(Array); ok {
				if !p.openArrays[pathKey(prefix)] || len(array.V) == 0 {
					prior := p.d.decls[pathKey(prefix)]
					return nil, p.d.conflictError(ErrorCategoryScalarTableConflict, diagnosticOffset,
						fmt.Sprintf("path component %q is not an open table", part), prior)
				}
				if i+1 < len(path) {
					if _, explicit := pathIndexComponent(path[i+1]); explicit {
						current = array
						continue
					}
				}
				entry, ok := array.V[len(array.V)-1].(TableValue)
				if !ok {
					return nil, p.d.conflictError(ErrorCategoryScalarTableConflict, diagnosticOffset,
						fmt.Sprintf("path component %q does not contain an open table", part), p.d.decls[pathKey(prefix)])
				}
				current = entry
				continue
			}
			tv, ok := value.(TableValue)
			if !ok {
				prior := p.d.decls[pathKey(prefix)]
				return nil, p.d.conflictError(ErrorCategoryScalarTableConflict, diagnosticOffset,
					fmt.Sprintf("path component %q is not a table", part), prior)
			}
			if p.d.semantic.closedTables[pathKey(prefix)] {
				prior := p.d.decls[pathKey(prefix)]
				return nil, p.d.conflictError(ErrorCategoryDuplicateOrConflictingSection, diagnosticOffset,
					fmt.Sprintf("path component %q targets a closed inline table", part), prior)
			}
			if p.d.decls[pathKey(prefix)] == nil {
				p.registerSyntheticTable(prefix, partOffset, partLocation, hasLocation)
			}
			current = tv

		case Array:
			index, ok := pathIndexComponent(part)
			if !ok || index < 0 || index >= len(container.V) {
				return nil, p.d.conflictError(ErrorCategoryScalarTableConflict, diagnosticOffset,
					fmt.Sprintf("array index %q does not identify an open table", part), p.d.decls[pathKey(prefix)])
			}
			entry, ok := container.V[index].(TableValue)
			if !ok {
				return nil, p.d.conflictError(ErrorCategoryScalarTableConflict, diagnosticOffset,
					fmt.Sprintf("array index %q does not identify a table", part), p.d.decls[pathKey(prefix)])
			}
			current = entry

		default:
			return nil, p.d.conflictError(ErrorCategoryScalarTableConflict, diagnosticOffset,
				fmt.Sprintf("path component %q is not a table", part), p.d.decls[pathKey(prefix)])
		}
	}
	container, ok := current.(TableValue)
	if !ok {
		return nil, p.d.errAt(ErrorCategoryScalarTableConflict, diagnosticOffset, "array path does not identify a table")
	}
	return container.T, nil
}

func pathLocation(path []string, locations []keyLocation, index int) (keyLocation, bool) {
	if len(path) == len(locations) {
		return locationAt(locations, index)
	}
	rawIndex := 0
	for i := 0; i <= index; i++ {
		if _, isIndex := pathIndexComponent(path[i]); isIndex {
			continue
		}
		if i == index {
			return locationAt(locations, rawIndex)
		}
		rawIndex++
	}
	return keyLocation{}, false
}

func pathStartOffset(path []string, locations []keyLocation, fallback int) int {
	for index := range path {
		if location, ok := pathLocation(path, locations, index); ok {
			return location.start
		}
	}
	return fallback
}

func (p *cfxParser) registerSyntheticTable(path []string, offset int, location keyLocation, hasLocation bool) {
	key := pathKey(path)
	if p.d.decls[key] != nil {
		return
	}
	keyEnd := offset
	if hasLocation {
		keyEnd = location.end
	}
	p.d.decls[key] = &statement{path: append([]string(nil), path...), section: true,
		keyStart: offset, keyEnd: keyEnd, sectionPath: append([]string(nil), path...)}
}

func (p *cfxParser) selectSection(path []string, locations []keyLocation, offset int) ([]string, bool, error) {
	if len(path) == 0 {
		return nil, false, p.d.errAt(ErrorCategoryInvalidKey, offset, "empty section path")
	}
	selected, err := p.resolveSectionPath(path, locations, offset)
	if err != nil {
		return nil, false, err
	}
	if p.d.semantic.closedTables[pathKey(selected)] {
		prior := p.d.decls[pathKey(selected)]
		sectionOffset := pathStartOffset(path, locations, offset)
		return nil, false, p.d.conflictError(ErrorCategoryDuplicateOrConflictingSection, sectionOffset,
			"section targets a closed inline table", prior)
	}
	keepScope := p.arrayScope != nil && pathContainsArrayScope(selected, p.arrayScope.base)
	return selected, keepScope, nil
}

func (p *cfxParser) resolveSectionPath(path []string, locations []keyLocation, offset int) ([]string, error) {
	table := p.d.semantic.Root
	diagnosticOffset := pathStartOffset(path, locations, offset)
	selected := make([]string, 0, len(path)+1)
	for i, part := range path {
		value, exists := table[part]
		if !exists {
			selected = append(selected, path[i:]...)
			if _, err := p.ensureOpenTable(selected, locations, offset); err != nil {
				return nil, err
			}
			return selected, nil
		}
		if tv, ok := value.(TableValue); ok {
			prefix := append(append([]string(nil), selected...), part)
			if p.d.semantic.closedTables[pathKey(prefix)] {
				return nil, p.d.conflictError(ErrorCategoryDuplicateOrConflictingSection, diagnosticOffset,
					fmt.Sprintf("path component %q targets a closed inline table", part), p.d.decls[pathKey(prefix)])
			}
			selected = append(selected, part)
			table = tv.T
			continue
		}
		if array, ok := value.(Array); ok {
			prefix := append(append([]string(nil), selected...), part)
			if !p.openArrays[pathKey(prefix)] || len(array.V) == 0 {
				return nil, p.d.conflictError(ErrorCategoryScalarTableConflict, diagnosticOffset,
					fmt.Sprintf("path component %q is not an open table", part), p.d.decls[pathKey(prefix)])
			}
			index := len(array.V) - 1
			entry, ok := array.V[index].(TableValue)
			if !ok {
				return nil, p.d.conflictError(ErrorCategoryScalarTableConflict, diagnosticOffset,
					fmt.Sprintf("path component %q does not contain an open table", part), p.d.decls[pathKey(prefix)])
			}
			selected = append(selected, part, makeIndexPathPart(index))
			table = entry.T
			continue
		}
		return nil, p.d.conflictError(ErrorCategoryScalarTableConflict, diagnosticOffset,
			fmt.Sprintf("path component %q is not a table", part), p.d.decls[pathKey(append(selected, part))])
	}
	if _, err := p.ensureOpenTable(selected, locations, offset); err != nil {
		return nil, err
	}
	return selected, nil
}

func (p *cfxParser) openArraySection(path []string, locations []keyLocation, offset int) ([]string, []string, int, error) {
	if len(path) == 0 {
		return nil, nil, 0, p.d.errAt(ErrorCategoryInvalidKey, offset, "empty array section path")
	}
	parentPath := path[:len(path)-1]
	parentLocations := locations
	if len(parentLocations) > 0 {
		parentLocations = parentLocations[:len(parentLocations)-1]
	}
	resolvedParent := append([]string(nil), parentPath...)
	if len(parentPath) > 0 {
		var err error
		resolvedParent, err = p.resolveSectionPath(parentPath, parentLocations, offset)
		if err != nil {
			return nil, nil, 0, err
		}
	}
	parent, err := p.ensureOpenTable(resolvedParent, nil, offset)
	if err != nil {
		return nil, nil, 0, err
	}
	leaf := path[len(path)-1]
	base := append(append([]string(nil), resolvedParent...), leaf)
	value, exists := parent[leaf]
	if !exists {
		if err := p.accountValue(Array{}, offset, len(base)-1); err != nil {
			return nil, nil, 0, err
		}
		if err := p.d.accountEntry(offset); err != nil {
			return nil, nil, 0, err
		}
		parent[leaf] = Array{V: make([]Value, 0)}
		p.openArrays[pathKey(base)] = true
	} else {
		_, ok := value.(Array)
		if !ok || !p.openArrays[pathKey(base)] {
			return nil, nil, 0, p.d.conflictError(ErrorCategoryDuplicateOrConflictingSection, offset,
				fmt.Sprintf("array section %q conflicts with an existing value", displayPath(path)), p.d.decls[pathKey(base)])
		}
	}
	if int64(len(base)+1) > p.d.limits.nestingDepth {
		return nil, nil, 0, p.d.errAt(ErrorCategoryResourceLimit, offset,
			fmt.Sprintf("nesting depth exceeds limit of %d", p.d.limits.nestingDepth))
	}
	index, entryPath, err := p.appendArrayEntry(base, offset)
	if err != nil {
		return nil, nil, 0, err
	}
	return base, entryPath, index, nil
}

func (p *cfxParser) appendArrayEntry(base []string, offset int) (int, []string, error) {
	value, ok := lookupInternalPath(p.d.semantic.Root, base)
	if !ok {
		return 0, nil, p.d.errAt(ErrorCategoryScalarTableConflict, offset, "array section path was not installed")
	}
	array, ok := value.(Array)
	if !ok || !p.openArrays[pathKey(base)] {
		return 0, nil, p.d.errAt(ErrorCategoryScalarTableConflict, offset, "array section path is not open")
	}
	if err := p.accountValue(TableValue{T: make(Table)}, offset, len(base)); err != nil {
		return 0, nil, err
	}
	if int64(len(array.V)) >= p.d.limits.arrayElements {
		return 0, nil, p.d.errAt(ErrorCategoryResourceLimit, offset,
			fmt.Sprintf("array elements exceed limit of %d", p.d.limits.arrayElements))
	}
	index := len(array.V)
	array.V = append(array.V, TableValue{T: make(Table)})
	if err := setInternalPath(p.d.semantic.Root, base, array); err != nil {
		return 0, nil, p.d.errAt(ErrorCategoryScalarTableConflict, offset, err.Error())
	}
	entryPath := append(append([]string(nil), base...), makeIndexPathPart(index))
	return index, entryPath, nil
}

func pathContainsArrayScope(path, base []string) bool {
	if len(path) < len(base)+1 {
		return false
	}
	for i := range base {
		if path[i] != base[i] {
			return false
		}
	}
	_, ok := pathIndexComponent(path[len(base)])
	return ok
}

func (p *cfxParser) registerNestedValues(path []string, value Value, node *nodeData) error {
	if node == nil {
		return nil
	}
	switch v := value.(type) {
	case TableValue:
		if node.kind == SyntaxNodeInlineTable {
			if p.d.semantic.closedTables == nil {
				p.d.semantic.closedTables = make(map[string]bool)
			}
			p.d.semantic.closedTables[pathKey(path)] = true
		}
		for key, childValue := range v.T {
			childPath := append(append([]string(nil), path...), key)
			childNode := findChildValueNode(node, key)
			if childNode != nil {
				childNode.path = displayPath(childPath)
			}
			p.d.state.values[pathKey(childPath)] = childNode
			if childNode != nil {
				if err := p.registerNestedValues(childPath, childValue, childNode); err != nil {
					return err
				}
			}
		}
	case Array:
		elements := arrayElements(node)
		for i, child := range v.V {
			if i < len(elements) {
				element := elements[i]
				childPath := append(append([]string(nil), path...), makeIndexPathPart(i))
				element.path = displayPath(childPath)
				if _, exists := p.d.state.values[pathKey(childPath)]; !exists {
					p.d.state.values[pathKey(childPath)] = element
				}
				if err := p.registerNestedValues(childPath, child, firstValueChild(element)); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func findChildValueNode(parent *nodeData, key string) *nodeData {
	for _, child := range parent.children {
		if child.kind == SyntaxNodeTableEntry && child.key == key {
			for _, nested := range child.children {
				if nested.value != nil {
					return nested
				}
			}
			return child
		}
	}
	return nil
}

func firstValueChild(n *nodeData) *nodeData {
	if n == nil {
		return nil
	}
	for _, child := range n.children {
		if child.value != nil {
			return child
		}
	}
	return n
}

func (p *cfxParser) accountSyntheticTable(offset int) error {
	if p.d.usage.totalValues >= p.d.limits.totalValues {
		return p.d.errAt(ErrorCategoryResourceLimit, offset,
			fmt.Sprintf("total values exceed limit of %d", p.d.limits.totalValues))
	}
	p.d.usage.totalValues++
	return nil
}

func parseCFXNumber(text string, offset int) (Value, *valueParseError) {
	if text == "" || strings.HasPrefix(text, "+") || strings.HasPrefix(text, ".") || strings.HasSuffix(text, ".") {
		return nil, &valueParseError{ErrorCategoryInvalidNumber, offset, fmt.Sprintf("invalid number %q", text)}
	}
	negative := strings.HasPrefix(text, "-")
	body := text
	if negative {
		body = body[1:]
	}
	if body == "" {
		return nil, &valueParseError{ErrorCategoryInvalidNumber, offset, "invalid number"}
	}
	if strings.ContainsAny(body, "eE") || strings.Contains(body, ".") {
		if !validFloatLexeme(text) {
			return nil, &valueParseError{ErrorCategoryInvalidNumber, offset, fmt.Sprintf("invalid number %q", text)}
		}
		f, err := strconv.ParseFloat(text, 64)
		if err != nil {
			if f == 0 && !allZeroNumeric(text) {
				return nil, &valueParseError{ErrorCategoryFloatUnderflow, offset, fmt.Sprintf("float %q underflows binary64", text)}
			}
			return nil, &valueParseError{ErrorCategoryNonFiniteFloat, offset, fmt.Sprintf("float %q is not finite", text)}
		}
		if math.IsInf(f, 0) || math.IsNaN(f) {
			return nil, &valueParseError{ErrorCategoryNonFiniteFloat, offset, fmt.Sprintf("float %q is not finite", text)}
		}
		if f == 0 && !allZeroNumeric(text) {
			return nil, &valueParseError{ErrorCategoryFloatUnderflow, offset, fmt.Sprintf("float %q underflows binary64", text)}
		}
		return Float{F: f}, nil
	}
	if !validIntegerLexeme(text) {
		return nil, &valueParseError{ErrorCategoryInvalidNumber, offset, fmt.Sprintf("invalid number %q", text)}
	}
	n, err := strconv.ParseInt(text, 10, 64)
	if err != nil {
		return nil, &valueParseError{ErrorCategoryIntegerOverflow, offset, fmt.Sprintf("integer %q overflows int64", text)}
	}
	return Int{I: n}, nil
}

func validIntegerLexeme(text string) bool {
	if text == "" {
		return false
	}
	if text[0] == '-' {
		text = text[1:]
	}
	if text == "" {
		return false
	}
	if len(text) > 1 && text[0] == '0' {
		return false
	}
	for i := 0; i < len(text); i++ {
		if !isDigit(text[i]) {
			return false
		}
	}
	return true
}

func validFloatLexeme(text string) bool {
	if text == "" {
		return false
	}
	if text[0] == '-' {
		text = text[1:]
	}
	if text == "" || strings.Contains(text, "+") {
		// A plus is valid only as the exponent sign; handle it below.
		for i := 0; i < len(text); i++ {
			if text[i] == '+' && (i == 0 || (text[i-1] != 'e' && text[i-1] != 'E')) {
				return false
			}
		}
	}
	parts := strings.SplitN(strings.ToLower(text), "e", 2)
	mantissa := parts[0]
	if len(parts) == 2 {
		exp := parts[1]
		if exp == "" || exp == "+" || exp == "-" {
			return false
		}
		if exp[0] == '+' || exp[0] == '-' {
			exp = exp[1:]
		}
		for i := 0; i < len(exp); i++ {
			if !isDigit(exp[i]) {
				return false
			}
		}
	}
	dot := strings.IndexByte(mantissa, '.')
	if dot < 0 {
		// Exponent form permits an integer significand without a decimal
		// point, for example 1e3.
		if len(mantissa) > 1 && mantissa[0] == '0' {
			return false
		}
		for i := 0; i < len(mantissa); i++ {
			if !isDigit(mantissa[i]) {
				return false
			}
		}
		return len(parts) == 2
	}
	if dot < 1 || dot != strings.LastIndexByte(mantissa, '.') || dot == len(mantissa)-1 {
		return false
	}
	whole, frac := mantissa[:dot], mantissa[dot+1:]
	if len(whole) > 1 && whole[0] == '0' {
		return false
	}
	for i := 0; i < len(whole); i++ {
		if !isDigit(whole[i]) {
			return false
		}
	}
	for i := 0; i < len(frac); i++ {
		if !isDigit(frac[i]) {
			return false
		}
	}
	return true
}

func allZeroNumeric(text string) bool {
	for i := 0; i < len(text); i++ {
		if text[i] >= '1' && text[i] <= '9' {
			return false
		}
	}
	return true
}

func isNonFinite(text string) bool {
	switch text {
	case "NaN", "nan", "Inf", "inf", "Infinity", "infinity", "-Inf", "-inf", "-Infinity", "-infinity":
		return true
	default:
		return false
	}
}

func isTypeName(text string) bool {
	if text == "" {
		return false
	}
	for i := 0; i < len(text); i++ {
		if !((text[i] >= 'a' && text[i] <= 'z') || (text[i] >= 'A' && text[i] <= 'Z')) {
			return false
		}
	}
	return true
}

func knownAssertion(name string) bool {
	switch name {
	case "string", "int", "float", "bool", "number", "null", "array", "table":
		return true
	default:
		return false
	}
}

func assertionAccepts(name string, value Value) bool {
	if name == "float" {
		if _, ok := value.(Float); ok {
			return true
		}
		if integer, ok := value.(Int); ok {
			f := float64(integer.I)
			return int64(f) == integer.I && !math.IsInf(f, 0)
		}
		return false
	}
	kind := value.Kind()
	switch name {
	case "string":
		return kind == KindString
	case "int":
		return kind == KindInt
	case "bool":
		return kind == KindBool
	case "number":
		return kind == KindInt || kind == KindFloat
	case "null":
		return kind == KindNull
	case "array":
		return kind == KindArray
	case "table":
		return kind == KindTable
	default:
		return false
	}
}

func decodeCFXString(raw string, offset int, multiline bool) (string, *valueParseError) {
	bodyOffset := offset + 1
	if multiline {
		if len(raw) < 6 || !strings.HasPrefix(raw, `"""`) ||
			!hasUnescapedCFXDelimiter(raw, `"""`) {
			return "", &valueParseError{ErrorCategoryInvalidString, offset, "unterminated multiline string"}
		}
		bodyOffset = offset + 3
		raw = raw[3 : len(raw)-3]
	} else {
		if len(raw) < 2 || raw[0] != '"' || !hasUnescapedCFXDelimiter(raw, `"`) {
			return "", &valueParseError{ErrorCategoryInvalidString, offset, "unterminated string"}
		}
		raw = raw[1 : len(raw)-1]
	}
	var b strings.Builder
	for pos := 0; pos < len(raw); {
		ch := raw[pos]
		if ch == '\\' {
			escapeOffset := bodyOffset + pos
			pos++
			if pos >= len(raw) {
				return "", &valueParseError{ErrorCategoryInvalidEscape, escapeOffset, "trailing escape"}
			}
			esc := raw[pos]
			switch esc {
			case '\\', '"':
				b.WriteByte(esc)
				pos++
			case 'b':
				b.WriteByte('\b')
				pos++
			case 'f':
				b.WriteByte('\f')
				pos++
			case 'n':
				b.WriteByte('\n')
				pos++
			case 'r':
				b.WriteByte('\r')
				pos++
			case 't':
				b.WriteByte('\t')
				pos++
			case 'u':
				if pos+4 >= len(raw) {
					return "", &valueParseError{ErrorCategoryInvalidEscape, escapeOffset, "incomplete unicode escape"}
				}
				unit, err := strconv.ParseUint(raw[pos+1:pos+5], 16, 32)
				if err != nil || unit > 0x10ffff || (unit >= 0xd800 && unit <= 0xdfff) {
					return "", &valueParseError{ErrorCategoryInvalidEscape, escapeOffset, "invalid unicode escape"}
				}
				b.WriteRune(rune(unit))
				pos += 5
			case 'U':
				if pos+8 >= len(raw) {
					return "", &valueParseError{ErrorCategoryInvalidEscape, escapeOffset, "incomplete unicode escape"}
				}
				unit, err := strconv.ParseUint(raw[pos+1:pos+9], 16, 32)
				if err != nil || unit > 0x10ffff || (unit >= 0xd800 && unit <= 0xdfff) {
					return "", &valueParseError{ErrorCategoryInvalidEscape, escapeOffset, "invalid unicode escape"}
				}
				b.WriteRune(rune(unit))
				pos += 9
			default:
				return "", &valueParseError{ErrorCategoryInvalidEscape, escapeOffset, fmt.Sprintf("invalid escape \\%c", esc)}
			}
			continue
		}
		if ch == '\n' || ch == '\r' {
			if !multiline {
				return "", &valueParseError{ErrorCategoryInvalidString, bodyOffset + pos, "line ending in basic string"}
			}
			if ch == '\r' {
				if pos+1 >= len(raw) || raw[pos+1] != '\n' {
					return "", &valueParseError{ErrorCategoryInvalidString, bodyOffset + pos, "bare carriage return in multiline string"}
				}
				b.WriteByte('\n')
				pos += 2
			} else {
				b.WriteByte('\n')
				pos++
			}
			continue
		}
		r, size := utf8.DecodeRuneInString(raw[pos:])
		if r == utf8.RuneError && size == 1 {
			return "", &valueParseError{ErrorCategoryInvalidUTF8, bodyOffset + pos, "invalid UTF-8 encoding"}
		}
		if r < 0x20 || (r >= 0x7f && r <= 0x9f) {
			if !(multiline && r == '\t') {
				return "", &valueParseError{ErrorCategoryInvalidString, bodyOffset + pos, "control character in string"}
			}
		}
		if ch == '"' {
			// The scanner would have terminated at this byte for a basic
			// string. In a multiline body a single quote is literal.
			if !multiline {
				return "", &valueParseError{ErrorCategoryInvalidString, bodyOffset + pos, "unescaped quote in string"}
			}
		}
		b.WriteString(raw[pos : pos+size])
		pos += size
	}
	return b.String(), nil
}

func hasUnescapedCFXDelimiter(raw, delimiter string) bool {
	if !strings.HasSuffix(raw, delimiter) {
		return false
	}
	start := len(raw) - len(delimiter)
	backslashes := 0
	for start > 0 && raw[start-1] == '\\' {
		start--
		backslashes++
	}
	return backslashes%2 == 0
}

func containsControl(s string) bool {
	for _, r := range s {
		if r < 0x20 || (r >= 0x7f && r <= 0x9f) {
			return true
		}
	}
	return false
}

func (d *SyntaxDocument) validateCFXComment(start, end int) error {
	for pos := start; pos < end; {
		if d.source[pos] == '\r' && pos+1 < end && d.source[pos+1] == '\n' {
			pos += 2
			continue
		}
		if d.source[pos] == '\n' {
			pos++
			continue
		}
		if d.source[pos] == '\t' {
			pos++
			continue
		}
		r, size := utf8.DecodeRune(d.source[pos:end])
		if r == utf8.RuneError && size == 1 {
			return d.errAt(ErrorCategoryInvalidUTF8, pos, "invalid UTF-8 encoding")
		}
		if r < 0x20 || (r >= 0x7f && r <= 0x9f) {
			return d.errAt(ErrorCategoryUnexpectedToken, pos, "control character in comment")
		}
		pos += size
	}
	return nil
}

func lineStartAt(source []byte, offset int) int {
	if offset > len(source) {
		offset = len(source)
	}
	for offset > 0 {
		if source[offset-1] == '\n' {
			return offset
		}
		offset--
	}
	if hasBOM(source) {
		return 3
	}
	return 0
}

func lastPath(path []string) string {
	if len(path) == 0 {
		return ""
	}
	return path[len(path)-1]
}

// CONF and INI parsers -----------------------------------------------------

type physicalLine struct {
	start       int
	contentEnd  int
	end         int
	newlineSize int
}

func linesOf(source []byte) []physicalLine {
	start := 0
	if hasBOM(source) {
		start = 3
	}
	var result []physicalLine
	for start < len(source) {
		pos := start
		for pos < len(source) && source[pos] != '\n' && source[pos] != '\r' {
			pos++
		}
		contentEnd := pos
		newlineSize := 0
		if pos < len(source) {
			if source[pos] == '\r' && pos+1 < len(source) && source[pos+1] == '\n' {
				newlineSize = 2
			} else {
				// validateLineEndings reports bare CR before this function is
				// called; keep the fallback total so ranges remain safe.
				newlineSize = 1
			}
		}
		result = append(result, physicalLine{start: start, contentEnd: contentEnd,
			end: contentEnd + newlineSize, newlineSize: newlineSize})
		start = contentEnd + newlineSize
	}
	return result
}

func (d *SyntaxDocument) initState() {
	d.state = documentState{
		assignments:   make(map[string]*nodeData),
		sections:      make(map[string][]*nodeData),
		arraySections: make(map[string][]*nodeData),
		arrayEntries:  make(map[string][]*nodeData),
		values:        make(map[string]*nodeData),
	}
	d.decls = make(map[string]*statement)
	if !d.lossless {
		return
	}
	d.state.nodes = make(map[SyntaxNodeID]*nodeData)
	root := d.newNode(SyntaxNodeDocument, 0, len(d.source), "", "", nil)
	d.state.rootNode = root
	if hasBOM(d.source) {
		bom := d.newNode(SyntaxNodeBOM, 0, 3, "", "", nil)
		root.children = append(root.children, bom)
		d.state.topLevel = append(d.state.topLevel, bom)
	}
}

func (d *SyntaxDocument) appendTopLevel(node *nodeData) {
	if node == nil || !d.lossless {
		return
	}
	d.state.topLevel = append(d.state.topLevel, node)
	if d.state.rootNode != nil {
		d.state.rootNode.children = append(d.state.rootNode.children, node)
	}
}

func (d *SyntaxDocument) newNode(kind SyntaxNodeKind, start, end int, path, key string, value Value) *nodeData {
	if start < 0 {
		start = 0
	}
	if end < start {
		end = start
	}
	if end > len(d.source) {
		end = len(d.source)
	}
	n := &nodeData{id: d.nextID, kind: kind, start: start, end: end,
		path: path, key: key, value: value}
	if d.lossless {
		d.nextID++
		d.state.nodes[n.id] = n
	}
	return n
}

// parseLineSyntax contains the shared physical-line loop for the CONF and INI
// grammars. The individual value rules are selected by d.mode below.
func (d *SyntaxDocument) parseLineSyntax() error {
	if d.semantic == nil {
		d.semantic = &Config{Root: make(Table), Assertions: make(map[string]string)}
	}
	currentSection := []string(nil)
	for _, line := range linesOf(d.source) {
		if err := d.parseLine(line, &currentSection); err != nil {
			return err
		}
	}
	return nil
}

func (d *SyntaxDocument) parseLine(line physicalLine, currentSection *[]string) error {
	source := d.source
	start := line.start
	end := line.contentEnd
	first := start
	for first < end && isHSpace(source[first]) {
		first++
	}
	if first == end {
		n := d.newNode(SyntaxNodeBlankLine, start, line.end, "", "", nil)
		d.appendTopLevel(n)
		return nil
	}
	if isLineCommentStart(source, first, d.mode) {
		d.recordComment(first, end)
		if err := d.validateCommentBytes(first, end); err != nil {
			return err
		}
		comment := d.newNode(SyntaxNodeComment, first, line.end, "", "", nil)
		n := d.newNode(SyntaxNodeTrivia, start, line.end, "", "", nil)
		n.children = append(n.children, comment)
		d.appendTopLevel(n)
		return nil
	}
	if source[first] == '[' {
		return d.parseLineSection(line, first, currentSection)
	}
	return d.parseLineAssignment(line, first, currentSection)
}

func (d *SyntaxDocument) parseLineSection(line physicalLine, start int, currentSection *[]string) error {
	source := d.source
	end := line.contentEnd
	pos := start + 1
	for pos < end && isHSpace(source[pos]) {
		pos++
	}
	keyStart := pos
	if pos >= end || !isBareStart(source[pos]) {
		return d.errAt(ErrorCategoryInvalidKey, pos, "section name must be a bare key")
	}
	for pos < end && isBareChar(source[pos]) {
		pos++
	}
	keyEnd := pos
	key := string(source[keyStart:keyEnd])
	for pos < end && isHSpace(source[pos]) {
		pos++
	}
	if pos < end && source[pos] == '.' {
		return d.errAt(ErrorCategoryInvalidKey, pos, "dotted sections are not valid in this language")
	}
	if pos >= end || source[pos] != ']' {
		return d.errAt(ErrorCategoryUnexpectedToken, pos, "expected ']' to close section")
	}
	closeEnd := pos + 1
	pos = closeEnd
	for pos < end && isHSpace(source[pos]) {
		pos++
	}
	if pos < end {
		if !isInlineCommentStart(source, pos, d.mode) || pos == closeEnd || !isHSpace(source[pos-1]) {
			return d.errAt(ErrorCategoryUnexpectedToken, pos, "unexpected content after section header")
		}
		if err := d.validateCommentBytes(pos, end); err != nil {
			return err
		}
		d.recordComment(pos, end)
		// Keep the comment as a child of the section declaration.
	}

	path := []string{key}
	pathText := displayPath(path)
	if prior := d.decls[pathKey(path)]; prior != nil {
		if prior.node.value != nil {
			return d.conflictError(ErrorCategoryScalarTableConflict, keyStart,
				fmt.Sprintf("section %q conflicts with an assignment", key), prior)
		}
	}
	if err := d.accountKey(key, keyStart); err != nil {
		return err
	}
	if err := d.installLineSection(path, keyStart); err != nil {
		return err
	}
	// A section declaration is an open table. It may be reopened, so it is
	// tracked separately from assignment declarations.
	sectionNode := d.newNode(SyntaxNodeSection, line.start, line.end, pathText, key, nil)
	keyNode := d.newNode(SyntaxNodeKey, keyStart, keyEnd, pathText, key, nil)
	sectionNode.children = append(sectionNode.children, keyNode)
	if pos < end {
		comment := d.newNode(SyntaxNodeComment, pos, line.end, pathText, "", nil)
		sectionNode.children = append(sectionNode.children, comment)
	}
	d.appendTopLevel(sectionNode)
	d.state.sections[pathKey(path)] = append(d.state.sections[pathKey(path)], sectionNode)
	if _, ok := d.state.values[pathKey(path)]; !ok {
		d.state.values[pathKey(path)] = sectionNode
	}
	sectionStatement := &statement{node: sectionNode, path: path, section: true,
		lineStart: line.start, lineEnd: line.end, removeStart: line.start, keyStart: keyStart, keyEnd: keyEnd,
		sectionPath: path}
	if prior := d.decls[pathKey(path)]; prior == nil {
		d.decls[pathKey(path)] = sectionStatement
	}
	d.state.statements = append(d.state.statements, sectionStatement)
	*currentSection = path
	return nil
}

func (d *SyntaxDocument) parseLineAssignment(line physicalLine, start int, currentSection *[]string) error {
	source := d.source
	end := line.contentEnd
	if !isBareStart(source[start]) {
		return d.errAt(ErrorCategoryInvalidKey, start, "assignment key must be a bare key")
	}
	pos := start + 1
	for pos < end && isBareChar(source[pos]) {
		pos++
	}
	keyEnd := pos
	key := string(source[start:keyEnd])
	for pos < end && isHSpace(source[pos]) {
		pos++
	}
	if pos >= end || source[pos] != '=' {
		if pos < end && source[pos] == ':' && d.mode == ModeIni {
			return d.errAt(ErrorCategoryUnexpectedToken, pos, "INI assignments use '='")
		}
		if d.mode == ModeIni && start > line.start {
			return d.errAt(ErrorCategoryUnexpectedToken, start, "continuation lines are not supported")
		}
		return d.errAt(ErrorCategoryUnexpectedToken, pos, "expected '=' after assignment key")
	}
	eq := pos
	valueBase := eq + 1
	fullPath := append(append([]string(nil), (*currentSection)...), key)
	pathText := displayPath(fullPath)
	pathID := pathKey(fullPath)

	var value Value
	var valueStart, valueEnd int
	var commentStart = -1
	var err error
	if d.mode == ModeConf {
		value, valueStart, valueEnd, commentStart, err = d.parseConfValue(valueBase, end)
	} else {
		value, valueStart, valueEnd, commentStart, err = d.parseINIValue(valueBase, end)
	}
	if err != nil {
		return err
	}
	if prior := d.decls[pathID]; prior != nil {
		if prior.node.value == nil {
			return d.conflictError(ErrorCategoryScalarTableConflict, start,
				fmt.Sprintf("assignment %q conflicts with a section", key), prior)
		}
		return d.conflictError(ErrorCategoryDuplicateKey, start,
			fmt.Sprintf("duplicate assignment key %q", key), prior)
	}
	if existing, ok := d.lookupLineSemantic(fullPath); ok {
		if _, table := existing.(TableValue); table {
			return d.errAtWithFirst(ErrorCategoryScalarTableConflict, start,
				fmt.Sprintf("assignment %q conflicts with a section", key), d.positionOf(existingPathStatement(fullPath, d.decls)))
		}
	}
	if err := d.accountKey(key, start); err != nil {
		return err
	}
	if err := d.accountString(value, valueStart); err != nil {
		return err
	}
	if err := d.accountValue(start); err != nil {
		return err
	}
	if err := d.installLineSemantic(fullPath, value); err != nil {
		return err
	}

	assignment := d.newNode(SyntaxNodeAssignment, line.start, line.end, pathText, key, value)
	keyNode := d.newNode(SyntaxNodeKey, start, keyEnd, pathText, key, nil)
	valueNode := d.newNode(valueNodeKind(value), valueStart, valueEnd, pathText, key, value)
	assignment.children = append(assignment.children, keyNode, valueNode)
	if commentStart >= 0 {
		if err := d.validateCommentBytes(commentStart, end); err != nil {
			return err
		}
		d.recordComment(commentStart, end)
		comment := d.newNode(SyntaxNodeComment, commentStart, line.end, pathText, "", nil)
		assignment.children = append(assignment.children, comment)
	}
	st := &statement{node: assignment, path: fullPath, lineStart: line.start, lineEnd: line.end,
		removeStart: line.start, keyStart: start, keyEnd: keyEnd, valueStart: valueStart, valueEnd: valueEnd,
		valueNode: valueNode, sectionPath: append([]string(nil), (*currentSection)...)}
	d.appendTopLevel(assignment)
	d.state.assignments[pathID] = assignment
	d.state.values[pathID] = valueNode
	d.decls[pathID] = st
	d.state.statements = append(d.state.statements, st)
	return nil
}

// parseConfValue finds the raw value/comment boundary using the original
// source, then applies only the semantic edge trimming specified by CONF.
func (d *SyntaxDocument) parseConfValue(start, end int) (Value, int, int, int, error) {
	source := d.source
	comment := -1
	for pos := start; pos < end; pos++ {
		if source[pos] == '#' && pos > start && isHSpace(source[pos-1]) {
			comment = pos
			break
		}
	}
	rawEnd := end
	if comment >= 0 {
		rawEnd = comment
	}
	valueStart, valueEnd := trimHSpaceRange(source, start, rawEnd)
	if err := validateRawRange(source, valueStart, valueEnd, d, false); err != nil {
		return nil, 0, 0, comment, err
	}
	return String{S: string(source[valueStart:valueEnd])}, valueStart, valueEnd, comment, nil
}

func (d *SyntaxDocument) parseINIValue(start, end int) (Value, int, int, int, error) {
	source := d.source
	first := start
	for first < end && isHSpace(source[first]) {
		first++
	}
	if first == end {
		return String{S: ""}, first, first, -1, nil
	}
	if source[first] == '"' {
		value, closeEnd, err := decodeINIQuoted(source, first, end)
		if err != nil {
			return nil, 0, 0, -1, d.errAt(err.category, err.offset, err.message)
		}
		pos := closeEnd
		for pos < end && isHSpace(source[pos]) {
			pos++
		}
		comment := -1
		if pos < end {
			if !isInlineCommentStart(source, pos, d.mode) || pos == closeEnd || !isHSpace(source[pos-1]) {
				return nil, 0, 0, -1, d.errAt(ErrorCategoryInvalidString, pos, "unexpected content after quoted value")
			}
			comment = pos
		}
		return String{S: value}, first, closeEnd, comment, nil
	}
	comment := -1
	for pos := first; pos < end; pos++ {
		if isInlineCommentStart(source, pos, d.mode) && pos > start && isHSpace(source[pos-1]) {
			comment = pos
			break
		}
	}
	rawEnd := end
	if comment >= 0 {
		rawEnd = comment
	}
	valueStart, valueEnd := trimHSpaceRange(source, start, rawEnd)
	if err := validateRawRange(source, valueStart, valueEnd, d, true); err != nil {
		return nil, 0, 0, comment, err
	}
	return String{S: string(source[valueStart:valueEnd])}, valueStart, valueEnd, comment, nil
}

type quotedError struct {
	category ErrorCategory
	offset   int
	message  string
}

func decodeINIQuoted(source []byte, start, end int) (string, int, *quotedError) {
	var b strings.Builder
	for pos := start + 1; pos < end; {
		ch := source[pos]
		switch {
		case ch == '"':
			return b.String(), pos + 1, nil
		case ch == '\\':
			escapeAt := pos
			pos++
			if pos >= end {
				return "", 0, &quotedError{ErrorCategoryInvalidEscape, escapeAt, "trailing escape in quoted value"}
			}
			esc := source[pos]
			switch esc {
			case '\\', '"':
				b.WriteByte(esc)
				pos++
			case 'n':
				b.WriteByte('\n')
				pos++
			case 'r':
				b.WriteByte('\r')
				pos++
			case 't':
				b.WriteByte('\t')
				pos++
			case 'u':
				if pos+4 >= end {
					return "", 0, &quotedError{ErrorCategoryInvalidEscape, escapeAt, "incomplete unicode escape"}
				}
				hex := string(source[pos+1 : pos+5])
				unit, err := strconv.ParseUint(hex, 16, 16)
				if err != nil {
					return "", 0, &quotedError{ErrorCategoryInvalidEscape, escapeAt, "invalid unicode escape"}
				}
				pos += 5
				if unit >= 0xd800 && unit <= 0xdbff {
					// INI permits a UTF-16 pair. Require the second escape
					// immediately, with no intervening source bytes.
					if pos+5 >= end || source[pos] != '\\' || source[pos+1] != 'u' {
						return "", 0, &quotedError{ErrorCategoryInvalidEscape, escapeAt, "lone high surrogate"}
					}
					lowHex := string(source[pos+2 : pos+6])
					low, lowErr := strconv.ParseUint(lowHex, 16, 16)
					if lowErr != nil || low < 0xdc00 || low > 0xdfff {
						return "", 0, &quotedError{ErrorCategoryInvalidEscape, escapeAt, "invalid surrogate pair"}
					}
					code := 0x10000 + ((unit-0xd800)<<10 | (low - 0xdc00))
					b.WriteRune(rune(code))
					pos += 6
				} else if unit >= 0xdc00 && unit <= 0xdfff {
					return "", 0, &quotedError{ErrorCategoryInvalidEscape, escapeAt, "lone low surrogate"}
				} else {
					b.WriteRune(rune(unit))
				}
			default:
				return "", 0, &quotedError{ErrorCategoryInvalidEscape, escapeAt, fmt.Sprintf("invalid escape \\%c", esc)}
			}
			continue
		case ch == '\n' || ch == '\r':
			return "", 0, &quotedError{ErrorCategoryInvalidString, pos, "line ending in quoted value"}
		case ch < 0x20 || (ch >= 0x7f && ch <= 0x9f):
			return "", 0, &quotedError{ErrorCategoryInvalidString, pos, "control character in quoted value"}
		default:
			r, size := utf8.DecodeRune(source[pos:end])
			if r == utf8.RuneError && size == 1 {
				return "", 0, &quotedError{ErrorCategoryInvalidUTF8, pos, "invalid UTF-8 encoding"}
			}
			b.Write(source[pos : pos+size])
			pos += size
		}
	}
	return "", 0, &quotedError{ErrorCategoryInvalidString, start, "unterminated quoted value"}
}

func trimHSpaceRange(source []byte, start, end int) (int, int) {
	for start < end && isHSpace(source[start]) {
		start++
	}
	for end > start && isHSpace(source[end-1]) {
		end--
	}
	return start, end
}

func validateRawRange(source []byte, start, end int, d *SyntaxDocument, allowHash bool) error {
	_ = allowHash
	for pos := start; pos < end; {
		r, size := utf8.DecodeRune(source[pos:end])
		if r == utf8.RuneError && size == 1 {
			return d.errAt(ErrorCategoryInvalidUTF8, pos, "invalid UTF-8 encoding")
		}
		if r < 0x20 || (r >= 0x7f && r <= 0x9f) {
			return d.errAt(ErrorCategoryUnexpectedToken, pos, "control character in raw value")
		}
		pos += size
	}
	return nil
}

func (d *SyntaxDocument) validateCommentBytes(start, end int) error {
	for pos := start; pos < end; {
		r, size := utf8.DecodeRune(d.source[pos:end])
		if r == utf8.RuneError && size == 1 {
			return d.errAt(ErrorCategoryInvalidUTF8, pos, "invalid UTF-8 encoding")
		}
		if r != '\t' && (r < 0x20 || (r >= 0x7f && r <= 0x9f)) {
			return d.errAt(ErrorCategoryUnexpectedToken, pos, "control character in comment")
		}
		pos += size
	}
	return nil
}

func (d *SyntaxDocument) errAt(category ErrorCategory, offset int, message string) error {
	if offset < 0 {
		offset = len(d.source)
	}
	p := makePosition(d.source, offset)
	return positionedError(category, nil, p.Offset, p.Line, p.Column, d.filename, message)
}

func (d *SyntaxDocument) errAtWithFirst(category ErrorCategory, offset int, message string, first *Position) error {
	p := makePosition(d.source, offset)
	return positionedError(category, first, p.Offset, p.Line, p.Column, d.filename, message)
}

func (d *SyntaxDocument) conflictError(category ErrorCategory, offset int, message string, prior *statement) error {
	var first *Position
	if prior != nil {
		p := makePosition(d.source, prior.keyStart)
		first = &p
	}
	return d.errAtWithFirst(category, offset, message, first)
}

func (d *SyntaxDocument) positionOf(st *statement) *Position {
	if st == nil {
		return nil
	}
	p := makePosition(d.source, st.keyStart)
	return &p
}

func existingPathStatement(path []string, decls map[string]*statement) *statement {
	for i := len(path); i > 0; i-- {
		if st := decls[pathKey(path[:i])]; st != nil {
			return st
		}
	}
	return nil
}

func valueNodeKind(v Value) SyntaxNodeKind {
	switch v.(type) {
	case String:
		return SyntaxNodeString
	case Int:
		return SyntaxNodeInteger
	case Float:
		return SyntaxNodeFloat
	case Bool:
		return SyntaxNodeBoolean
	case Null:
		return SyntaxNodeNull
	case Array:
		return SyntaxNodeArray
	case TableValue:
		return SyntaxNodeInlineTable
	default:
		return SyntaxNodeValue
	}
}

func isHSpace(b byte) bool { return b == ' ' || b == '\t' }

func isLineCommentStart(source []byte, pos int, mode Mode) bool {
	return pos < len(source) && (source[pos] == '#' || (mode == ModeIni && source[pos] == ';'))
}

func isInlineCommentStart(source []byte, pos int, mode Mode) bool {
	return isLineCommentStart(source, pos, mode)
}

func (d *SyntaxDocument) accountKey(key string, offset int) error {
	n := int64(len([]byte(key)))
	if d.usage.keyBytes+n > d.limits.keyBytes {
		return d.errAt(ErrorCategoryResourceLimit, offset,
			fmt.Sprintf("decoded key bytes exceed limit of %d", d.limits.keyBytes))
	}
	d.usage.keyBytes += n
	return nil
}

func (d *SyntaxDocument) accountString(value Value, offset int) error {
	s, ok := value.(String)
	if !ok {
		return nil
	}
	n := int64(len([]byte(s.S)))
	if d.usage.stringBytes+n > d.limits.stringBytes {
		return d.errAt(ErrorCategoryResourceLimit, offset,
			fmt.Sprintf("decoded string bytes exceed limit of %d", d.limits.stringBytes))
	}
	d.usage.stringBytes += n
	return nil
}

func (d *SyntaxDocument) accountEntry(offset int) error {
	// Check before charging so a failed limit never pairs with a successful insert.
	if d.usage.tableEntries >= d.limits.tableEntries {
		return d.errAt(ErrorCategoryResourceLimit, offset,
			"table entries exceed configured limit")
	}
	d.usage.tableEntries++
	return nil
}

func (d *SyntaxDocument) accountValue(offset int) error {
	// CONF/INI assignment: total-values then table-entries, both before insert.
	if d.usage.totalValues >= d.limits.totalValues {
		return d.errAt(ErrorCategoryResourceLimit, offset,
			fmt.Sprintf("total values exceed limit of %d", d.limits.totalValues))
	}
	if d.usage.tableEntries >= d.limits.tableEntries {
		return d.errAt(ErrorCategoryResourceLimit, offset,
			fmt.Sprintf("table entries exceed limit of %d", d.limits.tableEntries))
	}
	d.usage.totalValues++
	d.usage.tableEntries++
	return nil
}

func (d *SyntaxDocument) lookupLineSemantic(path []string) (Value, bool) {
	if d.semantic == nil {
		return nil, false
	}
	return tablePath(d.semantic.Root, path)
}

func (d *SyntaxDocument) installLineSection(path []string, offset int) error {
	if len(path) != 1 {
		return d.errAt(ErrorCategoryInvalidKey, offset, "line-oriented sections cannot be nested")
	}
	if d.semantic == nil {
		d.semantic = &Config{Root: make(Table), Assertions: make(map[string]string)}
	}
	key := path[0]
	if existing, ok := d.semantic.Root[key]; ok {
		if _, isTable := existing.(TableValue); !isTable {
			return d.errAt(ErrorCategoryScalarTableConflict, offset,
				fmt.Sprintf("section %q conflicts with a scalar", key))
		}
		return nil
	}
	if err := d.accountEntry(offset); err != nil {
		return err
	}
	d.semantic.Root[key] = TableValue{T: make(Table)}
	return nil
}

func (d *SyntaxDocument) installLineSemantic(path []string, value Value) error {
	if len(path) == 0 {
		// Empty paths are a parser/source defect, not an edit-API misuse.
		return d.errAt(ErrorCategoryInvalidKey, 0, "empty assignment path")
	}
	if d.semantic == nil {
		d.semantic = &Config{Root: make(Table), Assertions: make(map[string]string)}
	}
	parent := d.semantic.Root
	for _, part := range path[:len(path)-1] {
		v, ok := parent[part]
		if !ok {
			t := make(Table)
			parent[part] = TableValue{T: t}
			parent = t
			continue
		}
		tv, ok := v.(TableValue)
		if !ok {
			return d.errAt(ErrorCategoryScalarTableConflict, 0,
				fmt.Sprintf("path component %q is a scalar", part))
		}
		parent = tv.T
	}
	leaf := path[len(path)-1]
	if _, exists := parent[leaf]; exists {
		return d.errAt(ErrorCategoryDuplicateKey, 0, fmt.Sprintf("duplicate assignment key %q", leaf))
	}
	parent[leaf] = value
	return nil
}

func tablePath(root Table, parts []string) (Value, bool) {
	return lookupInternalPath(root, parts)
}

func lookupInternalPath(root Table, parts []string) (Value, bool) {
	current := Value(TableValue{T: root})
	for _, part := range parts {
		switch container := current.(type) {
		case TableValue:
			value, ok := container.T[part]
			if !ok {
				return nil, false
			}
			current = value
		case Array:
			index, ok := pathIndexComponent(part)
			if !ok || index < 0 || index >= len(container.V) {
				return nil, false
			}
			current = container.V[index]
		default:
			return nil, false
		}
	}
	return current, true
}

func setInternalPath(root Table, parts []string, value Value) error {
	if len(parts) == 0 {
		return fmt.Errorf("empty value path")
	}
	return setInternalValue(TableValue{T: root}, parts, value)
}

func setInternalValue(current Value, parts []string, value Value) error {
	if len(parts) == 0 {
		return fmt.Errorf("empty value path")
	}
	switch container := current.(type) {
	case TableValue:
		if len(parts) == 1 {
			container.T[parts[0]] = value
			return nil
		}
		child, ok := container.T[parts[0]]
		if !ok {
			return fmt.Errorf("missing value path component %q", parts[0])
		}
		return setInternalValue(child, parts[1:], value)
	case Array:
		index, ok := pathIndexComponent(parts[0])
		if !ok || index < 0 || index >= len(container.V) {
			return fmt.Errorf("invalid array path component %q", parts[0])
		}
		if len(parts) == 1 {
			container.V[index] = value
			return nil
		}
		return setInternalValue(container.V[index], parts[1:], value)
	default:
		return fmt.Errorf("value path traverses a scalar")
	}
}

func pathIndexComponent(part string) (int, bool) {
	if len(part) < 2 || part[0] != '\x00' {
		return 0, false
	}
	index, ok := parseDecimalIndex(part[1:])
	if !ok {
		return 0, false
	}
	return index, true
}

func makeIndexPathPart(index int) string {
	return "\x00" + strconv.Itoa(index)
}

func publicIndexComponent(part string) (int, bool) {
	if index, ok := pathIndexComponent(part); ok {
		return index, true
	}
	if len(part) < 3 || part[0] != '[' || part[len(part)-1] != ']' {
		return 0, false
	}
	return parseDecimalIndex(part[1 : len(part)-1])
}

func parseDecimalIndex(text string) (int, bool) {
	if text == "" {
		return 0, false
	}
	// Reject leading zeros so public indexes stay canonical (products[0], not
	// products[00] or products[01]).
	if len(text) > 1 && text[0] == '0' {
		return 0, false
	}
	for i := 0; i < len(text); i++ {
		if text[i] < '0' || text[i] > '9' {
			return 0, false
		}
	}
	index, err := strconv.ParseUint(text, 10, 64)
	if err != nil || uint64(int(index)) != index {
		return 0, false
	}
	return int(index), true
}

func normalizePathParts(root Table, parts []string) []string {
	if len(parts) == 0 {
		return nil
	}
	current := Value(TableValue{T: root})
	result := make([]string, 0, len(parts))
	for _, raw := range parts {
		part := raw
		switch container := current.(type) {
		case TableValue:
			// Explicit index tokens never name table keys.
			if _, isIndex := pathIndexComponent(part); isIndex {
				current = nil
			} else {
				current = container.T[part]
			}
		case Array:
			index, ok := publicIndexComponent(raw)
			if !ok {
				// Decoded paths can also use bare decimal array indexes.
				index, ok = parseDecimalIndex(raw)
			}
			if !ok || index < 0 || index >= len(container.V) {
				current = nil
			} else {
				part = makeIndexPathPart(index)
				current = container.V[index]
			}
		default:
			current = nil
		}
		result = append(result, part)
	}
	return result
}

func sectionArrayBase(path []string) []string {
	last, _, ok := lastArrayIndex(path)
	if ok {
		return append([]string(nil), path[:last]...)
	}
	return nil
}

func sectionArrayIndex(path []string) int {
	_, index, ok := lastArrayIndex(path)
	if ok {
		return index
	}
	return -1
}

func sectionArrayEntryPath(path []string) []string {
	last, _, ok := lastArrayIndex(path)
	if ok {
		return append([]string(nil), path[:last+1]...)
	}
	return nil
}

func lastArrayIndex(path []string) (position, index int, ok bool) {
	position = -1
	for i := len(path) - 1; i >= 0; i-- {
		if index, ok := pathIndexComponent(path[i]); ok {
			return i, index, true
		}
	}
	return -1, 0, false
}

func splitPublicPath(path string) []string {
	parts, ok := parsePublicPath(path)
	if !ok {
		return nil
	}
	return parts
}

func parsePublicPath(path string) ([]string, bool) {
	return parsePathText(path, false)
}

func parseAssertionPath(path string) ([]string, bool) {
	return parsePathText(path, true)
}

func parsePathText(path string, quotes bool) ([]string, bool) {
	if path == "" {
		return nil, true
	}
	var parts []string
	var source []byte
	for pos := 0; pos < len(path); {
		if quotes && path[pos] == '"' {
			if source == nil {
				source = []byte(path)
			}
			end, multiline := scanCFXString(source, pos)
			if multiline {
				return nil, false
			}
			part, err := decodeCFXString(path[pos:end], pos, false)
			if err != nil || part == "" || containsControl(part) {
				return nil, false
			}
			parts = append(parts, part)
			pos = end
		} else {
			start := pos
			for pos < len(path) && path[pos] != '.' && path[pos] != '[' {
				pos++
			}
			if start == pos {
				return nil, false
			}
			parts = append(parts, path[start:pos])
		}
		for pos < len(path) && path[pos] == '[' {
			end := strings.IndexByte(path[pos:], ']')
			if end < 0 || end == 1 {
				return nil, false
			}
			end += pos
			index, ok := parseDecimalIndex(path[pos+1 : end])
			if !ok {
				return nil, false
			}
			parts = append(parts, makeIndexPathPart(index))
			pos = end + 1
		}
		if pos < len(path) {
			if path[pos] != '.' {
				return nil, false
			}
			pos++
			if pos == len(path) {
				return nil, false
			}
		}
	}
	return parts, true
}

func pathKey(parts []string) string {
	if len(parts) == 0 {
		return ""
	}
	var b strings.Builder
	for _, part := range parts {
		fmt.Fprintf(&b, "%d:", len([]byte(part)))
		b.WriteString(part)
	}
	return b.String()
}

func displayPath(parts []string) string {
	return formatPathText(parts, false)
}

func assertionPath(parts []string) string {
	return formatPathText(parts, true)
}

func formatPathText(parts []string, quoteKeys bool) string {
	if len(parts) == 0 {
		return ""
	}
	var b strings.Builder
	for i, part := range parts {
		if index, ok := pathIndexComponent(part); ok {
			fmt.Fprintf(&b, "[%d]", index)
			continue
		}
		if i > 0 {
			b.WriteByte('.')
		}
		if quoteKeys && (strings.ContainsAny(part, ".[") || strings.HasPrefix(part, `"`)) {
			b.WriteString(quoteCanonicalCFXBasic(part))
		} else {
			b.WriteString(part)
		}
	}
	return b.String()
}

func isInternalIndexPart(part string) bool {
	_, ok := pathIndexComponent(part)
	return ok
}
