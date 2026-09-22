package cfx

import (
	"errors"
	"fmt"
	"math"
	"reflect"
	"sort"
	"strconv"
	"strings"
)

type sourceReplacement struct {
	start int
	end   int
	text  string
}

// ReplaceScalar replaces only the value source range of an assignment.  Its
// surrounding indentation, separator whitespace, comments, and line ending
// are retained.
func (d *CST) ReplaceScalar(path string, value any) error {
	parts, err := requirePublicPath(path)
	if err != nil {
		return d.invalidEdit(err.Error())
	}
	return d.ReplaceScalarPath(parts, value)
}

// ReplaceScalarPath is the decoded-component form of ReplaceScalar.
func (d *CST) ReplaceScalarPath(parts []string, value any) error {
	if len(parts) == 0 {
		return d.invalidEdit("scalar path must not be empty")
	}
	v, err := editValue(value)
	if err != nil {
		return d.invalidEditCause("invalid scalar value", err)
	}
	if !isScalarValue(v) {
		return d.invalidEdit("replace scalar requires a scalar value")
	}
	d.mu.RLock()
	revision := d.revision
	parts = normalizePathParts(d.semantic.Root, parts)
	st := d.decls[pathKey(parts)]
	if st == nil || st.node == nil || st.node.value == nil {
		d.mu.RUnlock()
		return d.invalidEdit(fmt.Sprintf("assignment %q was not found", displayPath(parts)))
	}
	if !isScalarValue(st.node.value) {
		d.mu.RUnlock()
		return d.invalidEdit("the selected assignment is not scalar")
	}
	if ValueEqual(st.node.value, v) {
		d.mu.RUnlock()
		return nil
	}
	text, err := formatReplacementValue(d.mode, d.source[st.valueStart:st.valueEnd], v, d.limits)
	if err != nil {
		d.mu.RUnlock()
		return d.formatEditError("scalar is not representable in this language", err)
	}
	start, end := st.valueStart, st.valueEnd
	if d.mode == ModeConf && strings.HasPrefix(text, "#") {
		for start > st.lineStart && isHSpace(d.source[start-1]) {
			start--
		}
		// An empty old value may have its inline comment immediately at
		// valueEnd. Once the separator whitespace is removed, retain a
		// separating space so the old comment does not become part of the
		// replacement value.
		if end < st.lineEnd && end < len(d.source) && d.source[end] == '#' {
			text += " "
		}
	}
	d.mu.RUnlock()
	return d.applyEditAt(revision, sourceReplacement{start: start, end: end, text: text})
}

// InsertAssignment inserts a new assignment at a deterministic local point.
// The path is decoded dotted syntax: in CFX a missing parent is represented
// by a dotted assignment; in CONF and INI a one-level section must already
// exist when the path has a parent.
func (d *CST) InsertAssignment(path string, value any) error {
	parts, err := requirePublicPath(path)
	if err != nil {
		return d.invalidEdit(err.Error())
	}
	return d.InsertAssignmentPath(parts, value)
}

// InsertAssignmentPath is the decoded-component form of InsertAssignment.
func (d *CST) InsertAssignmentPath(parts []string, value any) error {
	if len(parts) == 0 {
		return d.invalidEdit("assignment path must not be empty")
	}
	v, err := editValue(value)
	if err != nil {
		return d.invalidEditCause("invalid assignment value", err)
	}
	d.mu.RLock()
	revision := d.revision
	parts = normalizePathParts(d.semantic.Root, parts)
	if _, exists := d.state.values[pathKey(parts)]; exists {
		d.mu.RUnlock()
		return d.invalidEdit(fmt.Sprintf("path %q already exists", displayPath(parts)))
	}
	if d.mode != ModeCfx && len(parts) > 2 {
		d.mu.RUnlock()
		return d.invalidEdit("line-oriented languages support only root and one-level section paths")
	}
	if d.mode != ModeCfx && len(parts) == 2 {
		if len(d.state.sections[pathKey(parts[:1])]) == 0 {
			d.mu.RUnlock()
			return d.invalidEdit(fmt.Sprintf("section %q does not exist", parts[0]))
		}
	}
	text, err := formatEditValue(d.mode, v, d.limits)
	if err != nil {
		d.mu.RUnlock()
		return d.formatEditError("assignment value is not representable", err)
	}
	sectionPath := []string(nil)
	assignmentPath := append([]string(nil), parts...)
	if d.mode != ModeCfx {
		if len(parts) == 2 {
			sectionPath = append(sectionPath, parts[0])
			assignmentPath = assignmentPath[1:]
		}
	} else {
		sectionPath = d.longestOpenSectionPrefix(parts)
		if len(sectionPath) > 0 {
			assignmentPath = assignmentPath[len(sectionPath):]
		}
	}
	if len(assignmentPath) == 0 {
		d.mu.RUnlock()
		return d.invalidEdit("assignment path has no leaf")
	}
	lhs, err := formatAssignmentPath(d.mode, assignmentPath, d.limits)
	if err != nil {
		d.mu.RUnlock()
		return d.formatEditError("assignment key is not representable", err)
	}
	position := d.insertionPoint(sectionPath)
	indent := d.insertionIndent(sectionPath)
	newline := d.newlineLocked()
	mode := d.mode
	source := append([]byte(nil), d.source...)
	d.mu.RUnlock()
	separator := " = "
	// CONF has raw values and recognizes an inline comment only when '#'
	// follows horizontal whitespace. A raw value beginning with '#' must
	// therefore be adjacent to '=' or it would silently become an empty value
	// plus a comment.
	if mode == ModeConf {
		if value, ok := v.(String); ok && strings.HasPrefix(value.S, "#") {
			separator = "="
		}
	}
	line := indent + lhs + separator + text + newline
	line, position = addLineBoundary(source, position, line, newline)
	return d.applyEditAt(revision, sourceReplacement{start: position, end: position, text: line})
}

// RemoveAssignment removes the physical declaration line.  An inline comment
// on that line is removed with its assignment; independent comment lines and
// neighboring trivia remain untouched.
func (d *CST) RemoveAssignment(path string) error {
	parts, err := requirePublicPath(path)
	if err != nil {
		return d.invalidEdit(err.Error())
	}
	return d.RemoveAssignmentPath(parts)
}

// RemoveAssignmentPath is the decoded-component form of RemoveAssignment.
func (d *CST) RemoveAssignmentPath(parts []string) error {
	if len(parts) == 0 {
		return d.invalidEdit("assignment path must not be empty")
	}
	d.mu.RLock()
	revision := d.revision
	parts = normalizePathParts(d.semantic.Root, parts)
	st := d.decls[pathKey(parts)]
	if st == nil || st.section || st.node == nil || st.node.value == nil {
		d.mu.RUnlock()
		return d.invalidEdit(fmt.Sprintf("assignment %q was not found", displayPath(parts)))
	}
	start, end := st.removeStart, declarationRemovalEnd(d, st)
	d.mu.RUnlock()
	return d.applyEditAt(revision, sourceReplacement{start: start, end: end})
}

// CreateSection appends a section declaration using the CST's existing
// line-ending style.  It is valid to reopen an open CFX table; closed inline
// tables are rejected.
func (d *CST) CreateSection(path string) error {
	parts, err := requirePublicPath(path)
	if err != nil {
		return d.invalidEdit(err.Error())
	}
	return d.CreateSectionPath(parts)
}

// CreateSectionPath is the decoded-component form of CreateSection.
func (d *CST) CreateSectionPath(parts []string) error {
	if len(parts) == 0 {
		return d.invalidEdit("section path must not be empty")
	}
	d.mu.RLock()
	revision := d.revision
	parts = normalizePathParts(d.semantic.Root, parts)
	if d.mode != ModeCfx && len(parts) != 1 {
		d.mu.RUnlock()
		return d.invalidEdit("line-oriented sections must have exactly one key")
	}
	if prior := d.decls[pathKey(parts)]; prior != nil && prior.node != nil && prior.node.value != nil {
		if _, closed := prior.node.value.(TableValue); !closed {
			d.mu.RUnlock()
			return d.invalidEdit("section conflicts with a scalar assignment")
		}
		// A direct inline-table assignment is closed in CFX.  A line
		// A line-oriented language never has a table-valued assignment.
		if d.mode == ModeCfx {
			d.mu.RUnlock()
			return d.invalidEdit("section targets a closed inline table")
		}
	}
	name, err := formatSectionPath(d.mode, parts, d.limits)
	if err != nil {
		d.mu.RUnlock()
		return d.formatEditError("section name is not representable", err)
	}
	position := len(d.source)
	newline := d.newlineLocked()
	line := "[" + name + "]" + newline
	line, position = addLineBoundary(d.source, position, line, newline)
	d.mu.RUnlock()
	return d.applyEditAt(revision, sourceReplacement{start: position, end: position, text: line})
}

// RemoveSection removes all declarations belonging to a section path and its
// descendants.  Standalone comment and blank lines are not attached to the
// removed declarations and therefore remain in the source.
func (d *CST) RemoveSection(path string) error {
	parts, err := requirePublicPath(path)
	if err != nil {
		return d.invalidEdit(err.Error())
	}
	return d.RemoveSectionPath(parts)
}

// RemoveSectionPath is the decoded-component form of RemoveSection.
func (d *CST) RemoveSectionPath(parts []string) error {
	if len(parts) == 0 {
		return d.invalidEdit("section path must not be empty")
	}
	d.mu.RLock()
	revision := d.revision
	parts = normalizePathParts(d.semantic.Root, parts)
	if direct := d.decls[pathKey(parts)]; direct != nil && !direct.section {
		if direct.node == nil {
			d.mu.RUnlock()
			return d.invalidEdit(fmt.Sprintf("path %q is not a section or table", displayPath(parts)))
		}
		if _, table := direct.node.value.(TableValue); !table {
			d.mu.RUnlock()
			return d.invalidEdit(fmt.Sprintf("path %q is not a section or table", displayPath(parts)))
		}
	}
	var replacements []sourceReplacement
	for _, st := range d.state.statements {
		if st == nil || st.node == nil {
			continue
		}
		matches := pathPrefix(parts, st.path)
		if st.section {
			matches = pathPrefix(parts, st.sectionPath)
		}
		if matches {
			replacements = append(replacements, sourceReplacement{start: st.removeStart, end: declarationRemovalEnd(d, st)})
		}
	}
	if len(replacements) == 0 {
		d.mu.RUnlock()
		return d.invalidEdit(fmt.Sprintf("section %q was not found", displayPath(parts)))
	}
	d.mu.RUnlock()
	return d.applyEditAt(revision, replacements...)
}

// AppendArrayElement appends an element to a CFX array while retaining its
// existing one-line/multiline layout, comments, and trailing-comma choice.
func (d *CST) AppendArrayElement(path string, value any) error {
	parts, err := requirePublicPath(path)
	if err != nil {
		return d.invalidEdit(err.Error())
	}
	return d.AppendArrayElementPath(parts, value)
}

// AppendArrayElementPath is the decoded-component form of AppendArrayElement.
func (d *CST) AppendArrayElementPath(parts []string, value any) error {
	if len(parts) == 0 {
		return d.invalidEdit("array path must not be empty")
	}
	if d == nil || d.Mode() != ModeCfx {
		return d.invalidEdit("arrays are available only in CFX")
	}
	v, err := editValue(value)
	if err != nil {
		return d.invalidEditCause("invalid array element", err)
	}
	d.mu.RLock()
	revision := d.revision
	parts = normalizePathParts(d.semantic.Root, parts)
	st := d.decls[pathKey(parts)]
	if st == nil || st.valueNode == nil {
		d.mu.RUnlock()
		return d.invalidEdit(fmt.Sprintf("array %q was not found", displayPath(parts)))
	}
	arrayNode := st.valueNode
	array, ok := arrayNode.value.(Array)
	if !ok {
		d.mu.RUnlock()
		return d.invalidEdit("selected value is not an array")
	}
	text, err := formatEditValue(d.mode, v, d.limits)
	if err != nil {
		d.mu.RUnlock()
		return d.formatEditError("array element is not representable", err)
	}
	closeStart := arrayNode.end - 1
	if closeStart < arrayNode.start || closeStart >= len(d.source) {
		d.mu.RUnlock()
		return d.invalidEdit("array node has no closing delimiter")
	}
	multiline := strings.ContainsRune(string(d.source[arrayNode.start:arrayNode.end]), '\n')
	indent := d.arrayIndentLocked(arrayNode)
	trailing := d.arrayHasTrailingCommaLocked(arrayNode)
	newline := d.newlineLocked()
	elements := arrayElements(arrayNode)
	var replacements []sourceReplacement
	if len(array.V) == 0 {
		if multiline {
			at := lineStartAt(d.source, closeStart)
			replacements = append(replacements, sourceReplacement{start: at, end: at, text: indent + text + newline})
		} else {
			replacements = append(replacements, sourceReplacement{start: closeStart, end: closeStart, text: text})
		}
	} else if !multiline {
		if trailing {
			replacements = append(replacements, sourceReplacement{start: closeStart, end: closeStart, text: " " + text + ","})
		} else {
			replacements = append(replacements, sourceReplacement{start: closeStart, end: closeStart, text: ", " + text})
		}
	} else {
		last := elements[len(elements)-1]
		if last.kind == CSTNodeArrayElement {
			if trailing {
				at := lineStartAt(d.source, closeStart)
				replacements = append(replacements, sourceReplacement{start: at, end: at, text: indent + text + "," + newline})
			} else {
				// Add the separator immediately after the old value and put
				// the new value on its own line.  Comments between the old
				// value and closing bracket remain in place.
				replacements = append(replacements,
					sourceReplacement{start: last.end, end: last.end, text: ","},
					sourceReplacement{start: lineStartAt(d.source, closeStart), end: lineStartAt(d.source, closeStart), text: indent + text + newline})
			}
		}
	}
	d.mu.RUnlock()
	return d.applyEditAt(revision, replacements...)
}

// RemoveArrayElement removes element index and its adjacent separator.  A
// comment in the removed element's separator gap is considered attached to
// that element and is removed with it; comments elsewhere remain.
func (d *CST) RemoveArrayElement(path string, index int) error {
	parts, err := requirePublicPath(path)
	if err != nil {
		return d.invalidEdit(err.Error())
	}
	return d.RemoveArrayElementPath(parts, index)
}

// RemoveArrayElementPath is the decoded-component form of
// RemoveArrayElement.
func (d *CST) RemoveArrayElementPath(parts []string, index int) error {
	if len(parts) == 0 || index < 0 {
		return d.invalidEdit("array path and non-negative index are required")
	}
	if d == nil || d.Mode() != ModeCfx {
		return d.invalidEdit("arrays are available only in CFX")
	}
	d.mu.RLock()
	revision := d.revision
	parts = normalizePathParts(d.semantic.Root, parts)
	st := d.decls[pathKey(parts)]
	if st == nil || st.valueNode == nil {
		d.mu.RUnlock()
		return d.invalidEdit(fmt.Sprintf("array %q was not found", displayPath(parts)))
	}
	arrayNode := st.valueNode
	array, ok := arrayNode.value.(Array)
	elements := arrayElements(arrayNode)
	if !ok || index >= len(array.V) || index >= len(elements) {
		d.mu.RUnlock()
		return d.invalidEdit("array element index is out of range")
	}
	element := elements[index]
	if element.kind != CSTNodeArrayElement {
		d.mu.RUnlock()
		return d.invalidEdit("array element node is unavailable")
	}
	closeStart := arrayNode.end - 1
	var nextElement, previousElement *nodeData
	if index+1 < len(elements) {
		nextElement = elements[index+1]
	}
	if index > 0 {
		previousElement = elements[index-1]
	}
	var nextEnd int
	if nextElement != nil {
		nextEnd = nextElement.start
	} else {
		nextEnd = closeStart
	}
	nextComma := arrayCommaInGap(d.tokens, element.end, nextEnd)
	var previousStart int
	if previousElement != nil {
		previousStart = previousElement.end
	} else {
		previousStart = arrayNode.start + 1
	}
	prevComma := arrayCommaInGap(d.tokens, previousStart, element.start)
	var replacement sourceReplacement
	if nextComma != nil {
		start, end := element.start, nextComma.End
		if sourceHasLineBreak(d.source[arrayNode.start:arrayNode.end]) {
			lineStart := lineStartAt(d.source, element.start)
			if allHSpace(d.source[lineStart:element.start]) && lineStart < element.start {
				start = lineStart
			}
		} else {
			for end < arrayNode.end && isHSpace(d.source[end]) {
				end++
			}
		}
		replacement = sourceReplacement{start: start, end: end}
	} else if prevComma != nil {
		start, end := prevComma.Start, element.end
		if !sourceHasLineBreak(d.source[arrayNode.start:arrayNode.end]) {
			for end < arrayNode.end && isHSpace(d.source[end]) {
				end++
			}
		}
		replacement = sourceReplacement{start: start, end: end}
	} else {
		replacement = sourceReplacement{start: element.start, end: element.end}
	}
	d.mu.RUnlock()
	return d.applyEditAt(revision, replacement)
}

// AppendArrayEntry appends a table entry to an anonymous CFX array-of-tables
// while retaining the existing source outside the new entry.
func (d *CST) AppendArrayEntry(path string, value any) error {
	parts, err := requirePublicPath(path)
	if err != nil {
		return d.invalidEdit(err.Error())
	}
	return d.AppendArrayEntryPath(parts, value)
}

// AppendArrayEntryPath is the decoded-component form of AppendArrayEntry.
func (d *CST) AppendArrayEntryPath(parts []string, value any) error {
	if len(parts) == 0 || d == nil || d.Mode() != ModeCfx {
		return d.invalidEdit("array entries are available only for CFX")
	}
	v, err := editValue(value)
	if err != nil {
		return d.invalidEditCause("invalid array entry", err)
	}
	entry, ok := v.(TableValue)
	if !ok {
		return d.invalidEdit("array entry requires a table value")
	}
	d.mu.RLock()
	revision := d.revision
	base := d.resolveArrayPathLocked(parts)
	statements := d.arrayEntryStatementsLocked(base, -1)
	if len(statements) == 0 {
		d.mu.RUnlock()
		return d.invalidEdit(fmt.Sprintf("array %q was not found", displayPath(parts)))
	}
	position := 0
	for _, st := range statements {
		if st.lineEnd > position {
			position = st.lineEnd
		}
	}
	for _, st := range d.state.statements {
		if st == nil || st.lineStart <= position {
			continue
		}
		if !arrayEntryStatementMatches(st, base, -1) {
			position = st.lineStart
			break
		}
	}
	text, err := d.formatArrayEntryEditLocked(entry)
	if err != nil {
		d.mu.RUnlock()
		return d.formatEditError("array entry is not representable", err)
	}
	newline := d.newlineLocked()
	line := "---" + newline + text
	line, position = addLineBoundary(d.source, position, line, newline)
	d.mu.RUnlock()
	return d.applyEditAt(revision, sourceReplacement{start: position, end: position, text: line})
}

// AppendArrayTableEntry is an explicit alias for AppendArrayEntry.
func (d *CST) AppendArrayTableEntry(path string, value any) error {
	return d.AppendArrayEntry(path, value)
}

// AppendArrayTableEntryPath is the decoded-component form of
// AppendArrayTableEntry.
func (d *CST) AppendArrayTableEntryPath(parts []string, value any) error {
	return d.AppendArrayEntryPath(parts, value)
}

// RemoveArrayEntry removes one anonymous CFX array-of-tables entry and its
// declaration lines. The next entry remains source-valid when it exists.
func (d *CST) RemoveArrayEntry(path string, index int) error {
	parts, err := requirePublicPath(path)
	if err != nil {
		return d.invalidEdit(err.Error())
	}
	return d.RemoveArrayEntryPath(parts, index)
}

// RemoveArrayEntryPath is the decoded-component form of RemoveArrayEntry.
func (d *CST) RemoveArrayEntryPath(parts []string, index int) error {
	if len(parts) == 0 || index < 0 || d == nil || d.Mode() != ModeCfx {
		return d.invalidEdit("array path, non-negative index, and CFX mode are required")
	}
	d.mu.RLock()
	revision := d.revision
	base := d.resolveArrayPathLocked(parts)
	matching := d.arrayEntryStatementsLocked(base, index)
	if len(matching) == 0 {
		d.mu.RUnlock()
		return d.invalidEdit("array entry index is out of range")
	}
	var nextSeparator *statement
	for _, st := range d.state.statements {
		if st == nil || !samePath(st.arrayBase, base) || st.arrayIndex <= index {
			continue
		}
		if st.arraySeparator && (nextSeparator == nil || st.arrayIndex < nextSeparator.arrayIndex) {
			nextSeparator = st
		}
	}
	retainHeader := index == 0 && nextSeparator != nil && nextSeparator.arrayIndex == index+1
	replacements := make([]sourceReplacement, 0, len(matching)+1)
	for _, st := range matching {
		if retainHeader && st.arraySection && samePath(st.arrayBase, base) && st.arrayIndex == index {
			continue
		}
		replacements = append(replacements, sourceReplacement{
			start: st.removeStart,
			end:   declarationRemovalEnd(d, st),
		})
	}
	if retainHeader {
		replacements = append(replacements, sourceReplacement{
			start: nextSeparator.removeStart,
			end:   declarationRemovalEnd(d, nextSeparator),
		})
	}
	d.mu.RUnlock()
	return d.applyEditAt(revision, replacements...)
}

// RemoveArrayTableEntry is an explicit alias for RemoveArrayEntry.
func (d *CST) RemoveArrayTableEntry(path string, index int) error {
	return d.RemoveArrayEntry(path, index)
}

// RemoveArrayTableEntryPath is the decoded-component form of
// RemoveArrayTableEntry.
func (d *CST) RemoveArrayTableEntryPath(parts []string, index int) error {
	return d.RemoveArrayEntryPath(parts, index)
}

func (d *CST) formatArrayEntryEditLocked(entry TableValue) (string, error) {
	keys := sortedMarshalKeys(entry.T)
	if len(keys) == 0 {
		return "", nil
	}
	newline := d.newlineLocked()
	var b strings.Builder
	for _, key := range keys {
		formatted, err := formatCFXKey(key, d.limits)
		if err != nil {
			return "", err
		}
		text, err := formatEditValue(ModeCfx, entry.T[key], d.limits)
		if err != nil {
			return "", err
		}
		b.WriteString(formatted)
		b.WriteString(" = ")
		b.WriteString(text)
		b.WriteString(newline)
	}
	return b.String(), nil
}

func (d *CST) resolveArrayPathLocked(parts []string) []string {
	if len(parts) == 0 || d.semantic == nil {
		return nil
	}
	parts = normalizePathParts(d.semantic.Root, parts)
	current := Value(TableValue{T: d.semantic.Root})
	resolved := make([]string, 0, len(parts)+1)
	for i, part := range parts {
		if index, ok := pathIndexComponent(part); ok {
			array, ok := current.(Array)
			if !ok || index < 0 || index >= len(array.V) {
				return append([]string(nil), parts...)
			}
			resolved = append(resolved, part)
			current = array.V[index]
			continue
		}
		table, ok := current.(TableValue)
		if !ok {
			return append([]string(nil), parts...)
		}
		value, ok := table.T[part]
		if !ok {
			return append([]string(nil), parts...)
		}
		resolved = append(resolved, part)
		current = value
		if array, ok := current.(Array); ok && i+1 < len(parts) && !isArrayIndexPart(parts[i+1]) {
			if len(array.V) == 0 {
				return append([]string(nil), parts...)
			}
			index := len(array.V) - 1
			entry, ok := array.V[index].(TableValue)
			if !ok {
				return append([]string(nil), parts...)
			}
			resolved = append(resolved, makeIndexPathPart(index))
			current = entry
		}
	}
	// A path that names one entry (products[0]) still identifies the parent
	// array for entry-level edit operations.
	if _, isArray := current.(Array); !isArray && len(resolved) > 0 {
		if _, ok := pathIndexComponent(resolved[len(resolved)-1]); ok {
			return append([]string(nil), resolved[:len(resolved)-1]...)
		}
	}
	return resolved
}

func (d *CST) arrayEntryStatementsLocked(base []string, index int) []*statement {
	var result []*statement
	for _, st := range d.state.statements {
		if !arrayEntryStatementMatches(st, base, index) {
			continue
		}
		result = append(result, st)
	}
	return result
}

func arrayEntryStatementMatches(st *statement, base []string, index int) bool {
	if st == nil || len(st.arrayEntryPath) <= len(base) || !samePath(st.arrayEntryPath[:len(base)], base) {
		return false
	}
	entryIndex, ok := pathIndexComponent(st.arrayEntryPath[len(base)])
	return ok && (index < 0 || entryIndex == index)
}

func samePath(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func isArrayIndexPart(part string) bool {
	return isInternalIndexPart(part)
}

// requirePublicPath parses a dotted/indexed public path for string-form edit
// APIs. Empty paths are allowed and returned as a nil slice so callers can
// apply their own emptiness checks.
func requirePublicPath(path string) ([]string, error) {
	parts, ok := parsePublicPath(path)
	if !ok {
		return nil, fmt.Errorf("invalid path %q", path)
	}
	return parts, nil
}

// UpdateTypeAssertion updates or adds a CFX assertion.  Existing whitespace
// around the assertion name is retained; adding one uses the local `: name`
// spelling without touching the value or comments.
func (d *CST) UpdateTypeAssertion(path, assertion string) error {
	parts, err := requirePublicPath(path)
	if err != nil {
		return d.invalidEdit(err.Error())
	}
	return d.UpdateTypeAssertionPath(parts, assertion)
}

// UpdateTypeAssertionPath is the decoded-component form of
// UpdateTypeAssertion.
func (d *CST) UpdateTypeAssertionPath(parts []string, assertion string) error {
	if len(parts) == 0 || d == nil || d.Mode() != ModeCfx {
		return d.invalidEdit("type assertions are available only for CFX assignments")
	}
	if !isTypeName(assertion) {
		return d.invalidEdit("type assertion name must contain ASCII letters only")
	}
	d.mu.RLock()
	revision := d.revision
	parts = normalizePathParts(d.semantic.Root, parts)
	st := d.decls[pathKey(parts)]
	if st == nil || st.node == nil || st.node.value == nil {
		d.mu.RUnlock()
		return d.invalidEdit(fmt.Sprintf("assignment %q was not found", displayPath(parts)))
	}
	name := strings.ToLower(assertion)
	if !knownAssertion(name) {
		d.mu.RUnlock()
		return d.invalidEdit(fmt.Sprintf("unknown type assertion %q", assertion))
	}
	if !assertionAccepts(name, st.node.value) {
		d.mu.RUnlock()
		return d.invalidEdit("type assertion does not accept the current value")
	}
	var replacement sourceReplacement
	if st.assertionNameStart >= 0 {
		replacement = sourceReplacement{start: st.assertionNameStart, end: st.assertionNameEnd, text: assertion}
	} else {
		eq := findAssignmentEqual(d.tokens, st.lineStart, st.valueStart)
		if eq < 0 {
			d.mu.RUnlock()
			return d.invalidEdit("assignment separator is unavailable")
		}
		insertAt := eq
		for insertAt > st.lineStart && isHSpace(d.source[insertAt-1]) {
			insertAt--
		}
		text := ": " + assertion
		if insertAt == eq {
			text += " "
		}
		replacement = sourceReplacement{start: insertAt, end: insertAt, text: text}
	}
	d.mu.RUnlock()
	return d.applyEditAt(revision, replacement)
}

// RemoveTypeAssertion removes only the assertion portion of an assignment.
func (d *CST) RemoveTypeAssertion(path string) error {
	parts, err := requirePublicPath(path)
	if err != nil {
		return d.invalidEdit(err.Error())
	}
	return d.RemoveTypeAssertionPath(parts)
}

// RemoveTypeAssertionPath is the decoded-component form of
// RemoveTypeAssertion.
func (d *CST) RemoveTypeAssertionPath(parts []string) error {
	if len(parts) == 0 || d == nil || d.Mode() != ModeCfx {
		return d.invalidEdit("type assertions are available only for CFX assignments")
	}
	d.mu.RLock()
	revision := d.revision
	parts = normalizePathParts(d.semantic.Root, parts)
	st := d.decls[pathKey(parts)]
	if st == nil || st.assertionNameStart < 0 {
		d.mu.RUnlock()
		return d.invalidEdit("assignment has no type assertion")
	}
	start := st.assertionStart
	if start < 0 {
		start = st.assertionNameStart
	}
	end := st.assertionEnd
	if end < start {
		end = st.assertionNameEnd
	}
	// Drop only assertion syntax (':' and the type name). Unrelated
	// interstitial block comments and their surrounding whitespace stay.
	text := assertionRemovalKeepText(d.source, d.tokens, start, end, st.assertionNameStart, st.assertionNameEnd)
	d.mu.RUnlock()
	return d.applyEditAt(revision, sourceReplacement{start: start, end: end, text: text})
}

// assertionRemovalKeepText returns the slice of [start,end) with assertion
// syntax removed. Block comments inside the span are retained; the colon and
// assertion name are not.
func assertionRemovalKeepText(source []byte, tokens []CSTToken, start, end, nameStart, nameEnd int) string {
	if start < 0 {
		start = 0
	}
	if end < start {
		end = start
	}
	if end > len(source) {
		end = len(source)
	}
	if start == end {
		return ""
	}
	var b strings.Builder
	cursor := start
	for i := range tokens {
		tok := &tokens[i]
		if tok.End <= start || tok.Start >= end {
			continue
		}
		if tok.Start < start || tok.End > end {
			continue
		}
		switch {
		case tok.Kind == CSTTokenComment:
			if cursor < tok.End {
				b.Write(source[cursor:tok.End])
			}
			cursor = tok.End
		case isAssertionSyntaxToken(tok, nameStart, nameEnd):
			// Omit the token and any deferred whitespace before it.
			cursor = tok.End
		case tok.Kind == CSTTokenWhitespace:
			// Whitespace is kept only when a later retained comment writes
			// through it from cursor.
		default:
			if cursor < tok.End {
				b.Write(source[cursor:tok.End])
			}
			cursor = tok.End
		}
	}
	return b.String()
}

func isAssertionSyntaxToken(tok *CSTToken, nameStart, nameEnd int) bool {
	if tok == nil {
		return false
	}
	if tok.Kind == CSTTokenPunctuation && tok.Text == ":" {
		return true
	}
	return nameStart >= 0 && tok.Start == nameStart && tok.End == nameEnd
}

func (d *CST) invalidEdit(message string) error {
	return &Error{Category: ErrorCategoryInvalidEditOperation, Filename: d.Filename(), Message: message}
}

func (d *CST) invalidEditCause(message string, cause error) error {
	return &Error{Category: ErrorCategoryInvalidEditOperation, Filename: d.Filename(), Message: message, Cause: cause}
}

// formatEditError maps formatter failures. Resource-limit errors stay in the
// resource-limit category so callers can distinguish them from representability
// problems; other failures remain invalid-edit-operation.
func (d *CST) formatEditError(message string, cause error) error {
	var structured *Error
	if errors.As(cause, &structured) && structured.Category == ErrorCategoryResourceLimit {
		out := *structured
		if out.Filename == "" && d != nil {
			out.Filename = d.Filename()
		}
		return &out
	}
	return d.invalidEditCause(message, cause)
}

func resourceLimitError(message string) error {
	return &Error{Category: ErrorCategoryResourceLimit, Message: message}
}

func declarationRemovalEnd(d *CST, st *statement) int {
	if st == nil {
		return 0
	}
	if d == nil || d.mode != ModeCfx || st.removeStart <= st.lineStart {
		return st.lineEnd
	}
	end := st.lineEnd
	if end > len(d.source) {
		end = len(d.source)
	}
	if end >= 2 && d.source[end-2] == '\r' && d.source[end-1] == '\n' {
		return end - 2
	}
	if end > 0 && d.source[end-1] == '\n' {
		return end - 1
	}
	return end
}

func (d *CST) applyEdit(replacements ...sourceReplacement) error {
	if d == nil {
		return &Error{Category: ErrorCategoryInvalidEditOperation, Message: "nil CST"}
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.applyEditLocked(replacements...)
}

func (d *CST) applyEditAt(revision uint64, replacements ...sourceReplacement) error {
	if d == nil {
		return &Error{Category: ErrorCategoryInvalidEditOperation, Message: "nil CST"}
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.revision != revision {
		return &Error{Category: ErrorCategoryInvalidEditOperation, Filename: d.filename,
			Message: "CST changed while the edit was being prepared"}
	}
	return d.applyEditLocked(replacements...)
}

func (d *CST) applyEditLocked(replacements ...sourceReplacement) error {
	if len(replacements) == 0 {
		return nil
	}
	for _, r := range replacements {
		if r.start < 0 || r.end < r.start || r.end > len(d.source) {
			return &Error{Category: ErrorCategoryInvalidEditOperation, Filename: d.filename, Message: "edit range is outside the source"}
		}
	}
	sort.Slice(replacements, func(i, j int) bool {
		if replacements[i].start == replacements[j].start {
			return replacements[i].end > replacements[j].end
		}
		return replacements[i].start > replacements[j].start
	})
	for i := 1; i < len(replacements); i++ {
		if replacements[i].end > replacements[i-1].start {
			return &Error{Category: ErrorCategoryInvalidEditOperation, Filename: d.filename, Message: "edit ranges overlap"}
		}
	}
	result := append([]byte(nil), d.source...)
	for _, r := range replacements {
		result = append(result[:r.start], append([]byte(r.text), result[r.end:]...)...)
	}
	if sourceBytesEqual(result, d.source) {
		return nil
	}
	// Fail resource limits on the candidate before parse adoption publishes
	// any new source. Output is checked first so a too-large candidate never
	// becomes visible through a successful edit.
	if int64(len(result)) > d.limits.outputBytes {
		return &Error{Category: ErrorCategoryResourceLimit, Filename: d.filename,
			Message: fmt.Sprintf("edited output exceeds limit of %d bytes", d.limits.outputBytes)}
	}
	candidate, err := parseCST(result, d.filename, d.opts)
	if err != nil {
		var structured *Error
		if errors.As(err, &structured) && structured.Category == ErrorCategoryResourceLimit {
			out := *structured
			if out.Filename == "" {
				out.Filename = d.filename
			}
			return &out
		}
		// A deliberate operation has its own stable category.  Retain the
		// parser failure as Cause so callers can inspect its exact position.
		return &Error{Category: ErrorCategoryInvalidEditOperation, Filename: d.filename,
			Message: fmt.Sprintf("edit would produce an invalid CST (candidate %q)", result), Cause: err}
	}
	if int64(len(candidate.source)) > d.limits.outputBytes {
		return &Error{Category: ErrorCategoryResourceLimit, Filename: d.filename,
			Message: fmt.Sprintf("edited output exceeds limit of %d bytes", d.limits.outputBytes)}
	}
	adoptIDs(d, candidate, replacements)
	d.source = candidate.source
	d.tokens = candidate.tokens
	d.state = candidate.state
	d.decls = candidate.decls
	d.semantic = candidate.semantic
	d.usage = candidate.usage
	d.comments = candidate.comments
	d.nextID = candidate.nextID
	d.revision++
	return nil
}

func adoptIDs(old, next *CST, replacements []sourceReplacement) {
	ordered := append([]sourceReplacement(nil), replacements...)
	sort.Slice(ordered, func(i, j int) bool {
		if ordered[i].start == ordered[j].start {
			return ordered[i].end < ordered[j].end
		}
		return ordered[i].start < ordered[j].start
	})
	oldByKey := make(map[string][]*nodeData)
	oldByShape := make(map[string][]*nodeData)
	for _, node := range old.state.nodes {
		if node.kind == CSTNodeDocument {
			continue
		}
		start, end, ok := mapNodeRange(node.start, node.end, ordered)
		if !ok {
			continue
		}
		key := nodeIdentity(node, start, end)
		oldByKey[key] = append(oldByKey[key], node)
		shape := nodeShape(node)
		oldByShape[shape] = append(oldByShape[shape], node)
	}
	for _, nodes := range oldByKey {
		sort.Slice(nodes, func(i, j int) bool { return nodeOrderLess(nodes[i], nodes[j]) })
	}
	for _, nodes := range oldByShape {
		sort.Slice(nodes, func(i, j int) bool { return nodeOrderLess(nodes[i], nodes[j]) })
	}
	used := make(map[CSTNodeID]bool)
	matched := make(map[*nodeData]bool)
	var candidates []*nodeData
	for _, node := range next.state.nodes {
		if node.kind != CSTNodeDocument {
			candidates = append(candidates, node)
		}
	}
	sort.Slice(candidates, func(i, j int) bool { return nodeOrderLess(candidates[i], candidates[j]) })
	for _, node := range candidates {
		key := nodeIdentity(node, node.start, node.end)
		list := oldByKey[key]
		var prior *nodeData
		for i, candidate := range list {
			if used[candidate.id] {
				continue
			}
			mappedStart, mappedEnd, ok := mapNodeRange(candidate.start, candidate.end, ordered)
			if !ok || mappedStart != node.start || mappedEnd != node.end ||
				!sameNodeSource(old.source, candidate, next.source, node) {
				continue
			}
			prior = candidate
			oldByKey[key] = append(list[:i], list[i+1:]...)
			break
		}
		if prior == nil {
			// Appending a new declaration to a file without a final newline
			// makes that newline part of the prior physical-line node.  The
			// declaration source itself is unchanged, so retain its ID while
			// rejecting any non-line-ending change.
			for _, candidate := range oldByShape[nodeShape(node)] {
				if used[candidate.id] || candidate.end != len(old.source) {
					continue
				}
				mappedStart, mappedEnd, ok := mapNodeRange(candidate.start, candidate.end, ordered)
				if !ok || !sameNodeSourceWithLineEnding(old.source, candidate, next.source, node, mappedStart, mappedEnd) {
					continue
				}
				prior = candidate
				break
			}
		}
		if prior == nil {
			continue
		}
		node.id = prior.id
		used[node.id] = true
		matched[node] = true
	}
	rootID := old.state.rootNode.id
	next.state.rootNode.id = rootID
	newID := old.nextID
	if newID <= rootID {
		newID = rootID + 1
	}
	for _, node := range candidates {
		if matched[node] {
			continue
		}
		for used[newID] || newID == rootID {
			newID++
		}
		node.id = newID
		used[newID] = true
		newID++
	}
	next.state.nodes = make(map[CSTNodeID]*nodeData, len(next.state.nodes))
	var maxID CSTNodeID = rootID
	for _, node := range append([]*nodeData{next.state.rootNode}, candidates...) {
		if node.id > maxID {
			maxID = node.id
		}
		next.state.nodes[node.id] = node
	}
	if newID <= maxID {
		newID = maxID + 1
	}
	next.nextID = newID
}

func nodeIdentity(node *nodeData, start, end int) string {
	return fmt.Sprintf("%s\x00%d:%d", nodeShape(node), start, end)
}

func nodeShape(node *nodeData) string {
	path := node.path
	// A value nested in an array can change its numeric index after an
	// element is removed while its source slice remains unchanged. Range
	// mapping below is the stronger anchor for those syntax nodes; statement
	// and path nodes retain their decoded path so a context change does not
	// masquerade as an unchanged declaration.
	switch node.kind {
	case CSTNodeBOM, CSTNodeTrivia, CSTNodeBlankLine, CSTNodeComment, CSTNodeKey,
		CSTNodeAssertion, CSTNodeValue, CSTNodeString, CSTNodeInteger, CSTNodeFloat,
		CSTNodeBoolean, CSTNodeNull, CSTNodeArray, CSTNodeArrayElement, CSTNodeInlineTable,
		CSTNodeTableEntry, CSTNodeArraySeparator:
		path = ""
	}
	return fmt.Sprintf("%s\x00%s\x00%s\x00%s", node.kind, path, node.key, node.assertion)
}

func nodeOrderLess(a, b *nodeData) bool {
	if a.start != b.start {
		return a.start < b.start
	}
	if a.end != b.end {
		return a.end < b.end
	}
	if a.kind != b.kind {
		return a.kind < b.kind
	}
	if a.path != b.path {
		return a.path < b.path
	}
	if a.key != b.key {
		return a.key < b.key
	}
	if a.assertion != b.assertion {
		return a.assertion < b.assertion
	}
	return a.id < b.id
}

func sameNodeSource(oldSource []byte, oldNode *nodeData, nextSource []byte, nextNode *nodeData) bool {
	if oldNode == nil || nextNode == nil || oldNode.start < 0 || oldNode.end < oldNode.start ||
		oldNode.end > len(oldSource) || nextNode.start < 0 || nextNode.end < nextNode.start ||
		nextNode.end > len(nextSource) || oldNode.end-oldNode.start != nextNode.end-nextNode.start {
		return false
	}
	return sourceBytesEqual(oldSource[oldNode.start:oldNode.end], nextSource[nextNode.start:nextNode.end])
}

func sameNodeSourceWithLineEnding(oldSource []byte, oldNode *nodeData, nextSource []byte, nextNode *nodeData, start, end int) bool {
	if oldNode == nil || nextNode == nil || start != nextNode.start || end < start ||
		end > nextNode.end || nextNode.end > len(nextSource) || oldNode.start < 0 ||
		oldNode.end < oldNode.start || oldNode.end > len(oldSource) {
		return false
	}
	if nextNode.end == end || !isLineEnding(nextSource[end:nextNode.end]) {
		return false
	}
	length := oldNode.end - oldNode.start
	if length < 0 || start+length != end || start+length > len(nextSource) {
		return false
	}
	return sourceBytesEqual(oldSource[oldNode.start:oldNode.end], nextSource[start:end])
}

func isLineEnding(source []byte) bool {
	return len(source) == 1 && source[0] == '\n' || len(source) == 2 && source[0] == '\r' && source[1] == '\n'
}

func sourceBytesEqual(a, b []byte) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func mapNodeRange(start, end int, replacements []sourceReplacement) (int, int, bool) {
	shift := 0
	for _, replacement := range replacements {
		if replacement.start == replacement.end {
			position := replacement.start
			switch {
			case position < start || position == start:
				shift += len(replacement.text)
			case position < end:
				return 0, 0, false
			}
			continue
		}
		if replacement.end <= start {
			shift += len(replacement.text) - (replacement.end - replacement.start)
			continue
		}
		if replacement.start >= end {
			break
		}
		return 0, 0, false
	}
	return start + shift, end + shift, true
}

func editValue(input any) (Value, error) {
	if input == nil {
		return Null{}, nil
	}
	if value, ok := input.(Value); ok {
		return cloneValue(value), nil
	}
	return editReflectValue(reflect.ValueOf(input), make(map[sourceVisitKey]bool))
}

func editReflectValue(rv reflect.Value, active map[sourceVisitKey]bool) (Value, error) {
	if !rv.IsValid() {
		return Null{}, nil
	}
	if rv.Kind() == reflect.Interface || rv.Kind() == reflect.Ptr {
		if rv.IsNil() {
			return Null{}, nil
		}
		if rv.Kind() == reflect.Ptr {
			key := sourceVisitKey{kind: rv.Kind(), ptr: rv.Pointer()}
			if active[key] {
				return nil, fmt.Errorf("cyclic edit value")
			}
			active[key] = true
			defer delete(active, key)
		}
		return editReflectValue(rv.Elem(), active)
	}
	switch rv.Kind() {
	case reflect.String:
		return String{S: rv.String()}, nil
	case reflect.Bool:
		return Bool{B: rv.Bool()}, nil
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return Int{I: rv.Int()}, nil
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		u := rv.Uint()
		if u > math.MaxInt64 {
			return nil, fmt.Errorf("unsigned integer %d overflows int64", u)
		}
		return Int{I: int64(u)}, nil
	case reflect.Float32, reflect.Float64:
		return Float{F: rv.Float()}, nil
	case reflect.Slice, reflect.Array:
		values := make([]Value, rv.Len())
		for i := range values {
			value, err := editReflectValue(rv.Index(i), active)
			if err != nil {
				return nil, err
			}
			values[i] = value
		}
		return Array{V: values}, nil
	case reflect.Map:
		if rv.IsNil() {
			return TableValue{T: make(Table)}, nil
		}
		if rv.Type().Key().Kind() != reflect.String {
			return nil, fmt.Errorf("map key type %s is not a string", rv.Type().Key())
		}
		table := make(Table, rv.Len())
		iter := rv.MapRange()
		for iter.Next() {
			value, err := editReflectValue(iter.Value(), active)
			if err != nil {
				return nil, err
			}
			table[iter.Key().String()] = value
		}
		return TableValue{T: table}, nil
	default:
		return nil, fmt.Errorf("unsupported edit value type %s", rv.Type())
	}
}

func isScalarValue(value Value) bool {
	switch value.(type) {
	case String, Int, Float, Bool, Null:
		return true
	default:
		return false
	}
}

func formatEditValue(mode Mode, value Value, lim limits) (string, error) {
	switch mode {
	case ModeConf:
		return formatConfValue(value, lim)
	case ModeIni:
		return formatINIValue(value, lim)
	case ModeCfx:
		return formatCFXValue(value, 0, make(map[sourceVisitKey]bool), lim)
	default:
		return "", fmt.Errorf("invalid syntax mode")
	}
}

func formatReplacementValue(mode Mode, oldSource []byte, value Value, lim limits) (string, error) {
	if mode == ModeIni {
		if stringValue, ok := value.(String); ok && len(oldSource) > 0 && oldSource[0] == '"' {
			if err := checkEditStringBytes(stringValue.S, lim); err != nil {
				return "", err
			}
			return quoteINI(stringValue.S), nil
		}
	}
	if mode == ModeCfx {
		if stringValue, ok := value.(String); ok {
			if strings.HasPrefix(string(oldSource), `"""`) {
				if err := checkEditStringBytes(stringValue.S, lim); err != nil {
					return "", err
				}
				return quoteCFXMultiline(stringValue.S), nil
			}
		}
	}
	return formatEditValue(mode, value, lim)
}

func checkEditStringBytes(s string, lim limits) error {
	if int64(len(s)) > lim.stringBytes {
		return resourceLimitError(fmt.Sprintf("decoded string bytes exceed limit of %d", lim.stringBytes))
	}
	return nil
}

func checkEditKeyBytes(key string, lim limits) error {
	if int64(len(key)) > lim.keyBytes {
		return resourceLimitError(fmt.Sprintf("decoded key bytes exceed limit of %d", lim.keyBytes))
	}
	return nil
}

func formatConfValue(value Value, lim limits) (string, error) {
	s, ok := value.(String)
	if !ok {
		return "", fmt.Errorf("CONF assignments must be strings")
	}
	if err := checkEditStringBytes(s.S, lim); err != nil {
		return "", err
	}
	if strings.Trim(s.S, " \t") != s.S || strings.ContainsAny(s.S, "\r\n") || containsControl(s.S) {
		return "", fmt.Errorf("CONF raw value cannot preserve edge whitespace, line endings, or controls")
	}
	for i := 1; i < len(s.S); i++ {
		if s.S[i] == '\t' && !isHSpace(s.S[i-1]) {
			return "", fmt.Errorf("CONF raw value cannot contain an internal tab")
		}
		if s.S[i] == '#' && isHSpace(s.S[i-1]) {
			return "", fmt.Errorf("CONF raw value would create an inline comment")
		}
	}
	return s.S, nil
}

func formatINIValue(value Value, lim limits) (string, error) {
	s, ok := value.(String)
	if !ok {
		return "", fmt.Errorf("INI assignments must be strings")
	}
	if err := checkEditStringBytes(s.S, lim); err != nil {
		return "", err
	}
	if s.S == "" {
		return "", nil
	}
	if strings.Trim(s.S, " \t") == s.S && !containsControl(s.S) && s.S[0] != '"' && s.S[0] != '#' && s.S[0] != ';' {
		unsafe := false
		for i := 1; i < len(s.S); i++ {
			if s.S[i] == '#' || s.S[i] == ';' {
				if isHSpace(s.S[i-1]) {
					unsafe = true
				}
			}
		}
		if !unsafe {
			return s.S, nil
		}
	}
	return quoteINI(s.S), nil
}

func quoteINI(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '\\':
			b.WriteString(`\\`)
		case '"':
			b.WriteString(`\"`)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		default:
			if r < 0x20 || (r >= 0x7f && r <= 0x9f) {
				fmt.Fprintf(&b, `\u%04X`, r)
			} else {
				b.WriteRune(r)
			}
		}
	}
	b.WriteByte('"')
	return b.String()
}

func formatCFXValue(value Value, depth int, active map[sourceVisitKey]bool, lim limits) (string, error) {
	switch v := value.(type) {
	case String:
		if err := checkEditStringBytes(v.S, lim); err != nil {
			return "", err
		}
		if strings.ContainsAny(v.S, "\r\n") {
			return quoteCFXMultiline(v.S), nil
		}
		return quoteCFXBasic(v.S), nil
	case Int:
		return strconv.FormatInt(v.I, 10), nil
	case Float:
		if math.IsNaN(v.F) || math.IsInf(v.F, 0) {
			return "", fmt.Errorf("non-finite float is not representable")
		}
		text := strconv.FormatFloat(v.F, 'g', -1, 64)
		if !strings.ContainsAny(text, ".eE") {
			text += ".0"
		}
		return text, nil
	case Bool:
		if v.B {
			return "true", nil
		}
		return "false", nil
	case Null:
		return "null", nil
	case Array:
		nest := depth + 1
		if int64(nest) > lim.nestingDepth {
			return "", resourceLimitError(fmt.Sprintf("nesting depth exceeds limit of %d", lim.nestingDepth))
		}
		if int64(len(v.V)) > lim.arrayElements {
			return "", resourceLimitError(fmt.Sprintf("array elements exceed limit of %d", lim.arrayElements))
		}
		key := sourceVisitKey{kind: reflect.Slice, ptr: reflect.ValueOf(v.V).Pointer()}
		if key.ptr != 0 {
			if active[key] {
				return "", fmt.Errorf("cyclic array value")
			}
			active[key] = true
			defer delete(active, key)
		}
		parts := make([]string, len(v.V))
		for i, child := range v.V {
			text, err := formatCFXValue(child, nest, active, lim)
			if err != nil {
				return "", err
			}
			parts[i] = text
		}
		return "[" + strings.Join(parts, ", ") + "]", nil
	case TableValue:
		nest := depth + 1
		if int64(nest) > lim.nestingDepth {
			return "", resourceLimitError(fmt.Sprintf("nesting depth exceeds limit of %d", lim.nestingDepth))
		}
		key := sourceVisitKey{kind: reflect.Map, ptr: reflect.ValueOf(v.T).Pointer()}
		if key.ptr != 0 {
			if active[key] {
				return "", fmt.Errorf("cyclic table value")
			}
			active[key] = true
			defer delete(active, key)
		}
		keys := make([]string, 0, len(v.T))
		for k := range v.T {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		parts := make([]string, 0, len(keys))
		for _, k := range keys {
			keyText, err := formatCFXKey(k, lim)
			if err != nil {
				return "", err
			}
			valueText, err := formatCFXValue(v.T[k], nest, active, lim)
			if err != nil {
				return "", err
			}
			parts = append(parts, keyText+" = "+valueText)
		}
		if len(parts) == 0 {
			return "{}", nil
		}
		return "{ " + strings.Join(parts, ", ") + " }", nil
	default:
		return "", fmt.Errorf("unsupported semantic value %T", value)
	}
}

func quoteCFXBasic(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '\\':
			b.WriteString(`\\`)
		case '"':
			b.WriteString(`\"`)
		case '\b':
			b.WriteString(`\b`)
		case '\f':
			b.WriteString(`\f`)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		default:
			if r < 0x20 || (r >= 0x7f && r <= 0x9f) {
				fmt.Fprintf(&b, `\u%04X`, r)
			} else {
				b.WriteRune(r)
			}
		}
	}
	b.WriteByte('"')
	return b.String()
}

func quoteCFXMultiline(s string) string {
	var b strings.Builder
	b.WriteString(`"""`)
	for _, r := range s {
		switch r {
		case '\\':
			b.WriteString(`\\`)
		case '"':
			b.WriteString(`\"`)
		case '\r':
			b.WriteString(`\r`)
		case '\n':
			b.WriteByte('\n')
		default:
			if r < 0x20 || (r >= 0x7f && r <= 0x9f) {
				fmt.Fprintf(&b, `\u%04X`, r)
			} else {
				b.WriteRune(r)
			}
		}
	}
	b.WriteString(`"""`)
	return b.String()
}

func formatCFXKey(key string, lim limits) (string, error) {
	if err := checkEditKeyBytes(key, lim); err != nil {
		return "", err
	}
	if validBareKey(key) && key != "---" {
		return key, nil
	}
	if key == "" || containsControl(key) {
		return "", fmt.Errorf("empty or controlled key is not representable")
	}
	return quoteCFXBasic(key), nil
}

func formatAssignmentPath(mode Mode, parts []string, lim limits) (string, error) {
	if len(parts) == 0 {
		return "", fmt.Errorf("empty path")
	}
	result := make([]string, len(parts))
	for i, part := range parts {
		if err := checkEditKeyBytes(part, lim); err != nil {
			return "", err
		}
		if mode == ModeCfx {
			var err error
			result[i], err = formatCFXKey(part, lim)
			if err != nil {
				return "", err
			}
		} else {
			if !validBareKey(part) {
				return "", fmt.Errorf("key %q is not a bare key", part)
			}
			result[i] = part
		}
	}
	return strings.Join(result, "."), nil
}

func formatSectionPath(mode Mode, parts []string, lim limits) (string, error) {
	if mode != ModeCfx && len(parts) != 1 {
		return "", fmt.Errorf("section path has too many components")
	}
	return formatAssignmentPath(mode, parts, lim)
}

func validBareKey(key string) bool {
	if key == "" || !isBareStart(key[0]) {
		return false
	}
	for i := 1; i < len(key); i++ {
		if !isBareChar(key[i]) {
			return false
		}
	}
	return true
}

func pathPrefix(prefix, path []string) bool {
	if len(prefix) > len(path) {
		return false
	}
	for i := range prefix {
		if prefix[i] != path[i] {
			return false
		}
	}
	return true
}

func (d *CST) longestOpenSectionPrefix(path []string) []string {
	for length := len(path) - 1; length > 0; length-- {
		prefix := path[:length]
		if len(d.state.sections[pathKey(prefix)]) > 0 {
			return append([]string(nil), prefix...)
		}
	}
	return nil
}

func (d *CST) insertionPoint(sectionPath []string) int {
	if len(sectionPath) == 0 {
		for _, st := range d.state.statements {
			if st != nil && st.section {
				return st.lineStart
			}
		}
		return len(d.source)
	}
	sections := d.state.sections[pathKey(sectionPath)]
	if len(sections) == 0 {
		return len(d.source)
	}
	last := sections[len(sections)-1]
	position := last.end
	// Keep the insertion in the selected section's source block.  A
	// descendant section changes the active table, so the default position
	// immediately after the last selected header deliberately remains before
	// that descendant.  Reopened sections are represented by the last header
	// above, and direct assignments after it advance the position below.
	for _, st := range d.state.statements {
		if st == nil || st.section || st.lineStart < last.end {
			continue
		}
		if pathPrefix(sectionPath, st.sectionPath) && len(st.sectionPath) == len(sectionPath) {
			position = st.lineEnd
		}
	}
	return position
}

func (d *CST) insertionIndent(sectionPath []string) string {
	for _, st := range d.state.statements {
		if st == nil || st.section || len(st.sectionPath) != len(sectionPath) || !pathPrefix(sectionPath, st.sectionPath) {
			continue
		}
		if st.keyStart >= st.lineStart && st.keyStart <= len(d.source) {
			return string(d.source[st.lineStart:st.keyStart])
		}
	}
	return ""
}

func (d *CST) newlineLocked() string {
	for _, tok := range d.tokens {
		if tok.Kind == CSTTokenNewline {
			return tok.Text
		}
	}
	return "\n"
}

func addLineBoundary(source []byte, position int, line, newline string) (string, int) {
	if position < 0 {
		position = 0
	}
	if position > len(source) {
		position = len(source)
	}
	if position > 0 && source[position-1] != '\n' {
		line = newline + line
	}
	return line, position
}

func (d *CST) arrayIndentLocked(array *nodeData) string {
	if array == nil {
		return "  "
	}
	for _, child := range array.children {
		if child.kind != CSTNodeArrayElement {
			continue
		}
		start := lineStartAt(d.source, child.start)
		return string(d.source[start:child.start])
	}
	return "  "
}

func arrayElements(array *nodeData) []*nodeData {
	if array == nil {
		return nil
	}
	result := make([]*nodeData, 0)
	for _, child := range array.children {
		if child.kind == CSTNodeArrayElement {
			result = append(result, child)
		}
	}
	return result
}

func arrayCommaInGap(tokens []CSTToken, start, end int) *CSTToken {
	if start < 0 || end < start {
		return nil
	}
	// Element ranges include nested compounds, so a comma in this bounded
	// interval is the separator for the adjacent elements rather than a
	// punctuation token belonging to a nested value.
	for i := range tokens {
		tok := &tokens[i]
		if tok.Kind == CSTTokenPunctuation && tok.Text == "," && tok.Start >= start && tok.End <= end {
			return tok
		}
	}
	return nil
}

func sourceHasLineBreak(source []byte) bool {
	for _, b := range source {
		if b == '\r' || b == '\n' {
			return true
		}
	}
	return false
}

func allHSpace(source []byte) bool {
	for _, b := range source {
		if !isHSpace(b) {
			return false
		}
	}
	return true
}

func (d *CST) arrayHasTrailingCommaLocked(array *nodeData) bool {
	if array == nil {
		return false
	}
	last := -1
	for i := range array.children {
		if array.children[i].kind == CSTNodeArrayElement {
			last = array.children[i].end
		}
	}
	if last < 0 {
		return false
	}
	for _, tok := range d.tokens {
		if tok.Start < last || tok.End >= array.end {
			continue
		}
		if tok.Kind == CSTTokenPunctuation && tok.Text == "," {
			return true
		}
		if tok.Kind != CSTTokenWhitespace && tok.Kind != CSTTokenNewline && tok.Kind != CSTTokenComment {
			return false
		}
	}
	return false
}

func findAssignmentEqual(tokens []CSTToken, start, end int) int {
	for _, tok := range tokens {
		if tok.Start < start || tok.Start >= end {
			continue
		}
		if tok.Kind == CSTTokenPunctuation && tok.Text == "=" {
			return tok.Start
		}
	}
	return -1
}
