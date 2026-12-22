package builtin

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

const editFileDiffMaxLines = 30

type fileEdit struct {
	OldText   string
	NewText   string
	StartLine int
	EndLine   int
}

// applyFileEdits matches all old_text edits against the original buffer (rejecting
// overlaps), preserves UTF-8 BOM and untouched CRLF/LF line endings, and falls back
// to line-range edits when start_line/end_line are specified.
func applyFileEdits(content string, edits []fileEdit) (string, []int, error) {
	if len(edits) == 0 {
		return "", nil, fmt.Errorf("edits must contain at least one entry")
	}
	bom, body := splitUTF8BOM(content)

	// Fast path: when all edits are text-based, match all against the original body
	// so multi-edits never shift/corrupt each other and overlaps are caught cleanly.
	allTextEdits := true
	for _, ed := range edits {
		if strings.TrimSpace(ed.OldText) == "" {
			allTextEdits = false
			break
		}
	}
	if allTextEdits {
		replaced, changedLines, err := applyTextEditsAgainstOriginal(body, edits)
		if err != nil {
			return "", nil, err
		}
		return bom + replaced, changedLines, nil
	}

	current := body
	var changedLines []int
	for i, ed := range edits {
		var (
			replaced string
			line     int
			err      error
		)
		if strings.TrimSpace(ed.OldText) != "" {
			replaced, line, err = replaceOnce(current, ed.OldText, ed.NewText)
		} else if ed.StartLine > 0 || ed.EndLine > 0 {
			replaced, line, err = replaceLineRange(current, ed.StartLine, ed.EndLine, ed.NewText)
		} else {
			return "", nil, fmt.Errorf("edit %d: old_text or start_line+end_line is required", i+1)
		}
		if err != nil {
			return "", nil, fmt.Errorf("edit %d: %w", i+1, err)
		}
		current = replaced
		if line > 0 {
			changedLines = append(changedLines, line)
		}
	}
	return bom + current, changedLines, nil
}

func splitUTF8BOM(s string) (string, string) {
	const utf8BOM = "\xef\xbb\xbf"
	if strings.HasPrefix(s, utf8BOM) {
		return utf8BOM, s[len(utf8BOM):]
	}
	return "", s
}

func lineEndingAtOffset(content string, offset int) string {
	idx := strings.IndexByte(content[offset:], '\n')
	if idx < 0 {
		idx = strings.LastIndexByte(content[:offset], '\n')
		if idx > 0 && content[idx-1] == '\r' {
			return "\r\n"
		}
		return "\n"
	}
	pos := offset + idx
	if pos > 0 && content[pos-1] == '\r' {
		return "\r\n"
	}
	return "\n"
}

type matchedSpan struct {
	editIndex int
	start     int
	end       int
	line      int
	newText   string
}

func applyTextEditsAgainstOriginal(body string, edits []fileEdit) (string, []int, error) {
	// If every old_text matches exactly once in the raw body, splice directly so
	// untouched lines keep their exact original CRLF/LF bytes.
	spans := make([]matchedSpan, 0, len(edits))
	allExact := true
	for i, ed := range edits {
		normOld := ed.OldText
		normNew := ed.NewText
		if strings.Count(body, normOld) == 0 && strings.Contains(body, "\r\n") && !strings.Contains(normOld, "\r\n") {
			crlfOld := strings.ReplaceAll(normOld, "\n", "\r\n")
			if strings.Count(body, crlfOld) == 1 {
				normOld = crlfOld
				normNew = strings.ReplaceAll(normNew, "\n", "\r\n")
			}
		}
		count := strings.Count(body, normOld)
		if count > 1 {
			return "", nil, fmt.Errorf("edit %d: old_text matched %d times; include more surrounding context so it is unique\n%s",
				i+1, count, lineContextForNeedle(body, ed.OldText))
		}
		if count == 0 {
			allExact = false
			break
		}
		start := strings.Index(body, normOld)
		ending := lineEndingAtOffset(body, start)
		if ending == "\r\n" && !strings.Contains(normNew, "\r\n") && strings.Contains(normNew, "\n") {
			normNew = strings.ReplaceAll(normNew, "\n", "\r\n")
		}
		spans = append(spans, matchedSpan{
			editIndex: i,
			start:     start,
			end:       start + len(normOld),
			line:      lineNumberAt(body, start),
			newText:   normNew,
		})
	}

	if allExact {
		sort.Slice(spans, func(i, j int) bool { return spans[i].start < spans[j].start })
		for i := 1; i < len(spans); i++ {
			if spans[i-1].end > spans[i].start {
				return "", nil, fmt.Errorf("edit %d and edit %d overlap; merge them into one edit or target disjoint regions",
					spans[i-1].editIndex+1, spans[i].editIndex+1)
			}
		}
		changedLines := make([]int, 0, len(spans))
		for _, sp := range spans {
			if sp.line > 0 {
				changedLines = append(changedLines, sp.line)
			}
		}
		result := body
		for i := len(spans) - 1; i >= 0; i-- {
			sp := spans[i]
			result = result[:sp.start] + sp.newText + result[sp.end:]
		}
		return result, changedLines, nil
	}

	// Fallback to sequential tolerant matching when fuzzy/whitespace recovery is needed.
	current := body
	var changedLines []int
	for i, ed := range edits {
		replaced, line, err := replaceOnce(current, ed.OldText, ed.NewText)
		if err != nil {
			return "", nil, fmt.Errorf("edit %d: %w", i+1, err)
		}
		current = replaced
		if line > 0 {
			changedLines = append(changedLines, line)
		}
	}
	return current, changedLines, nil
}

func replaceLineRange(content string, startLine, endLine int, newText string) (string, int, error) {
	fileLines := splitContentLines(content)
	if startLine < 1 || endLine < startLine {
		return "", 0, fmt.Errorf("invalid line range %d-%d (must be 1-based inclusive with start_line <= end_line)", startLine, endLine)
	}
	if endLine > len(fileLines) {
		return "", 0, fmt.Errorf("end_line %d exceeds file length (%d lines)", endLine, len(fileLines))
	}
	hadTrailingNewline := strings.HasSuffix(content, "\n")
	var newLines []string
	if newText != "" {
		newLines = splitContentLines(newText)
	}
	merged := make([]string, 0, len(fileLines)-(endLine-startLine+1)+len(newLines))
	merged = append(merged, fileLines[:startLine-1]...)
	merged = append(merged, newLines...)
	merged = append(merged, fileLines[endLine:]...)
	out := joinContentLines(merged)
	if hadTrailingNewline && out != "" {
		out += "\n"
	}
	return out, startLine, nil
}

func replaceOnce(content, oldText, newText string) (string, int, error) {
	count := strings.Count(content, oldText)
	if count == 1 {
		idx := strings.Index(content, oldText)
		line := lineNumberAt(content, idx)
		return strings.Replace(content, oldText, newText, 1), line, nil
	}
	if count > 1 {
		return "", 0, fmt.Errorf("old_text matched %d times; include more surrounding context so it is unique\n%s",
			count, lineContextForNeedle(content, oldText))
	}
	replaced, line, ok := replaceOnceIndentNormalized(content, oldText, newText)
	if ok {
		return replaced, line, nil
	}
	replaced, line, ok = replaceOnceWhitespaceTolerant(content, oldText, newText)
	if ok {
		return replaced, line, nil
	}
	replaced, line, ok = replaceOnceCollapsedWhitespace(content, oldText, newText)
	if ok {
		return replaced, line, nil
	}
	replaced, line, ok = replaceOnceEOFTrailingBlankLines(content, oldText, newText)
	if ok {
		return replaced, line, nil
	}
	hint := ""
	if len(splitContentLines(oldText)) >= 8 {
		hint = "\nTip: Shrink old_text to only the 3-8 lines around the change, or use write_file to rewrite the complete file cleanly."
	}
	return "", 0, fmt.Errorf("old_text not found\n%s%s", lineContextForNeedle(content, oldText), hint)
}

func replaceOnceEOFTrailingBlankLines(content, oldText, newText string) (string, int, bool) {
	trimmedOld := strings.TrimRight(oldText, "\r\n")
	if trimmedOld == "" || trimmedOld == oldText {
		return "", 0, false
	}
	oldLines := splitContentLines(trimmedOld)
	fileLines := splitContentLines(content)
	if len(oldLines) == 0 || len(oldLines) > len(fileLines) {
		return "", 0, false
	}
	start := len(fileLines) - len(oldLines)
	tail := fileLines[start:]
	if !linesMatchTrimmed(tail, oldLines) && !linesMatchCollapsed(tail, oldLines) {
		return "", 0, false
	}
	// Ensure uniqueness: make sure no earlier window also matches.
	for i := 0; i < start; i++ {
		win := fileLines[i : i+len(oldLines)]
		if linesMatchTrimmed(win, oldLines) || linesMatchCollapsed(win, oldLines) {
			return "", 0, false
		}
	}
	hadTrailingNewline := strings.HasSuffix(content, "\n")
	var newLines []string
	if newText != "" {
		newLines = splitContentLines(newText)
	}
	merged := append(append([]string(nil), fileLines[:start]...), newLines...)
	out := joinContentLines(merged)
	if hadTrailingNewline && out != "" {
		out += "\n"
	}
	return out, start + 1, true
}

func replaceOnceCollapsedWhitespace(content, oldText, newText string) (string, int, bool) {
	oldLines := splitContentLines(oldText)
	if len(oldLines) == 0 {
		return "", 0, false
	}
	fileLines := splitContentLines(content)
	if len(fileLines) == 0 {
		return "", 0, false
	}
	var matches []int
	for start := 0; start <= len(fileLines)-len(oldLines); start++ {
		if linesMatchCollapsed(fileLines[start:start+len(oldLines)], oldLines) {
			matches = append(matches, start)
		}
	}
	if len(matches) != 1 {
		return "", 0, false
	}
	start := matches[0]
	end := start + len(oldLines)
	hadTrailingNewline := strings.HasSuffix(content, "\n")
	newLines := splitContentLines(newText)
	merged := make([]string, 0, len(fileLines)-(end-start)+len(newLines))
	merged = append(merged, fileLines[:start]...)
	merged = append(merged, newLines...)
	merged = append(merged, fileLines[end:]...)
	out := joinContentLines(merged)
	if hadTrailingNewline && out != "" {
		out += "\n"
	}
	return out, start + 1, true
}

func collapseInlineSpaces(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

func linesMatchCollapsed(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if collapseInlineSpaces(a[i]) != collapseInlineSpaces(b[i]) {
			return false
		}
	}
	return true
}

func replaceOnceWhitespaceTolerant(content, oldText, newText string) (string, int, bool) {
	oldLines := splitContentLines(oldText)
	if len(oldLines) == 0 {
		return "", 0, false
	}
	fileLines := splitContentLines(content)
	if len(fileLines) == 0 {
		return "", 0, false
	}
	var matches []int
	for start := 0; start <= len(fileLines)-len(oldLines); start++ {
		if linesMatchTrimmed(fileLines[start:start+len(oldLines)], oldLines) {
			matches = append(matches, start)
		}
	}
	if len(matches) != 1 {
		return "", 0, false
	}
	start := matches[0]
	end := start + len(oldLines)
	hadTrailingNewline := strings.HasSuffix(content, "\n")
	newLines := splitContentLines(newText)
	merged := make([]string, 0, len(fileLines)-(end-start)+len(newLines))
	merged = append(merged, fileLines[:start]...)
	merged = append(merged, newLines...)
	merged = append(merged, fileLines[end:]...)
	out := joinContentLines(merged)
	if hadTrailingNewline && out != "" {
		out += "\n"
	}
	return out, start + 1, true
}

func commonLeadingIndent(lines []string) string {
	first := true
	prefix := ""
	for _, line := range lines {
		if strings.TrimSpace(line) == "" {
			continue
		}
		trimmed := strings.TrimLeft(line, " \t")
		indent := line[:len(line)-len(trimmed)]
		if first {
			prefix = indent
			first = false
			continue
		}
		n := min(len(prefix), len(indent))
		i := 0
		for i < n && prefix[i] == indent[i] {
			i++
		}
		prefix = prefix[:i]
		if prefix == "" {
			break
		}
	}
	return prefix
}

func stripIndentLines(lines []string, indent string) []string {
	out := make([]string, len(lines))
	for i, line := range lines {
		if strings.TrimSpace(line) == "" {
			out[i] = ""
			continue
		}
		out[i] = strings.TrimPrefix(line, indent)
	}
	return out
}

func replaceOnceIndentNormalized(content, oldText, newText string) (string, int, bool) {
	oldLines := splitContentLines(oldText)
	if len(oldLines) == 0 {
		return "", 0, false
	}
	fileLines := splitContentLines(content)
	if len(fileLines) < len(oldLines) {
		return "", 0, false
	}
	oldBase := commonLeadingIndent(oldLines)
	normOld := stripIndentLines(oldLines, oldBase)
	var matches []int
	var matchBase string
	for start := 0; start <= len(fileLines)-len(oldLines); start++ {
		win := fileLines[start : start+len(oldLines)]
		base := commonLeadingIndent(win)
		normWin := stripIndentLines(win, base)
		same := true
		for i := range normOld {
			if normWin[i] != normOld[i] {
				same = false
				break
			}
		}
		if same {
			matches = append(matches, start)
			matchBase = base
		}
	}
	if len(matches) != 1 || matchBase == oldBase {
		return "", 0, false
	}
	start := matches[0]
	end := start + len(oldLines)
	hadTrailingNewline := strings.HasSuffix(content, "\n")
	rawNewLines := splitContentLines(newText)
	newLines := make([]string, len(rawNewLines))
	for i, line := range rawNewLines {
		if strings.TrimSpace(line) == "" {
			newLines[i] = ""
			continue
		}
		stripped := strings.TrimPrefix(line, oldBase)
		newLines[i] = matchBase + stripped
	}
	merged := make([]string, 0, len(fileLines)-(end-start)+len(newLines))
	merged = append(merged, fileLines[:start]...)
	merged = append(merged, newLines...)
	merged = append(merged, fileLines[end:]...)
	out := joinContentLines(merged)
	if hadTrailingNewline && out != "" {
		out += "\n"
	}
	return out, start + 1, true
}

func linesMatchTrimmed(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if strings.TrimSpace(a[i]) != strings.TrimSpace(b[i]) {
			return false
		}
	}
	return true
}

func splitContentLines(s string) []string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	if s == "" {
		return nil
	}
	lines := strings.Split(s, "\n")
	if len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	return lines
}

func joinContentLines(lines []string) string {
	if len(lines) == 0 {
		return ""
	}
	return strings.Join(lines, "\n")
}

func lineNumberAt(content string, idx int) int {
	if idx < 0 {
		return 0
	}
	return strings.Count(content[:idx], "\n") + 1
}

func lineContextForNeedle(content, needle string) string {
	needle = strings.TrimSpace(needle)
	if needle == "" {
		return "(empty old_text)"
	}
	needleLines := splitContentLines(needle)
	if len(needleLines) == 0 {
		return "(no context)"
	}
	first := strings.TrimSpace(needleLines[0])
	if first == "" {
		return "(no context)"
	}
	fileLines := splitContentLines(content)
	bestStart := -1
	bestPrefix := -1
	for i, line := range fileLines {
		if strings.Contains(line, first) || strings.Contains(strings.TrimSpace(line), first) {
			prefix := matchingPrefixLines(fileLines[i:], needleLines)
			if prefix > bestPrefix {
				bestPrefix = prefix
				bestStart = i
			}
		}
	}
	if bestStart >= 0 {
		if len(needleLines) > 1 && bestPrefix < len(needleLines) {
			divIdx := bestStart + bestPrefix
			actualLine := "<EOF>"
			if divIdx < len(fileLines) {
				actualLine = fileLines[divIdx]
			}
			center := divIdx
			if center >= len(fileLines) {
				center = len(fileLines) - 1
			}
			return fmt.Sprintf(
				"First mismatch at line %d:\n  expected: %s\n  actual:   %s\nSurrounding lines:\n%s",
				divIdx+1,
				needleLines[bestPrefix],
				actualLine,
				formatLineWindow(fileLines, center, 2, 4),
			)
		}
		return formatLineWindow(fileLines, bestStart, 2, 4)
	}
	// Fuzzy fallback: find the line with strongest similarity to the needle's first line
	// (or any non-trivial line in the needle) so minor typos still show the right region.
	if bestIdx, score := bestMatchingLineIndex(fileLines, needleLines); bestIdx >= 0 && score >= 0.45 {
		return "Closest match in file:\n" + formatLineWindow(fileLines, bestIdx, 2, 4)
	}
	if len(fileLines) > 8 {
		var head []string
		for i := 0; i < 4; i++ {
			head = append(head, fmt.Sprintf("%4d | %s", i+1, fileLines[i]))
		}
		head = append(head, "    | ...")
		for i := len(fileLines) - 3; i < len(fileLines); i++ {
			head = append(head, fmt.Sprintf("%4d | %s", i+1, fileLines[i]))
		}
		return strings.Join(head, "\n")
	}
	var all []string
	for i, line := range fileLines {
		all = append(all, fmt.Sprintf("%4d | %s", i+1, line))
	}
	return strings.Join(all, "\n")
}

func formatLineWindow(fileLines []string, center, before, after int) string {
	start := max(0, center-before)
	end := min(len(fileLines), center+after)
	out := make([]string, 0, end-start)
	for j := start; j < end; j++ {
		out = append(out, fmt.Sprintf("%4d | %s", j+1, fileLines[j]))
	}
	return strings.Join(out, "\n")
}

func matchingPrefixLines(fileSlice, needleLines []string) int {
	n := min(len(fileSlice), len(needleLines))
	matched := 0
	for k := 0; k < n; k++ {
		if strings.TrimSpace(fileSlice[k]) == strings.TrimSpace(needleLines[k]) ||
			collapseInlineSpaces(fileSlice[k]) == collapseInlineSpaces(needleLines[k]) {
			matched++
		} else {
			break
		}
	}
	return matched
}

func bestMatchingLineIndex(fileLines, needleLines []string) (int, float64) {
	target := ""
	for _, nl := range needleLines {
		if s := strings.TrimSpace(nl); len(s) > len(target) {
			target = s
			if len(target) >= 12 {
				break
			}
		}
	}
	if target == "" {
		return -1, 0
	}
	targetLower := strings.ToLower(target)
	bestIdx := -1
	bestScore := 0.0
	for i, line := range fileLines {
		cand := strings.ToLower(strings.TrimSpace(line))
		if cand == "" {
			continue
		}
		score := lineSimilarity(targetLower, cand)
		if score > bestScore {
			bestScore = score
			bestIdx = i
		}
	}
	return bestIdx, bestScore
}

// lineSimilarity computes Dice coefficient over character bigrams (fast, typo-resilient).
func lineSimilarity(a, b string) float64 {
	if a == b {
		return 1.0
	}
	if len(a) < 2 || len(b) < 2 {
		return 0
	}
	counts := make(map[string]int, len(a))
	for i := 0; i < len(a)-1; i++ {
		counts[a[i:i+2]]++
	}
	overlap := 0
	for i := 0; i < len(b)-1; i++ {
		bg := b[i : i+2]
		if counts[bg] > 0 {
			counts[bg]--
			overlap++
		}
	}
	return float64(2*overlap) / float64((len(a)-1)+(len(b)-1))
}

func parseFileEditItem(m map[string]any, idx int) (fileEdit, error) {
	oldText := firstStringArg(m, "old_text", "oldText")
	newText := firstStringArg(m, "new_text", "newText")
	sLine := intArg(m, "start_line")
	if sLine <= 0 {
		sLine = intArg(m, "startLine")
	}
	eLine := intArg(m, "end_line")
	if eLine <= 0 {
		eLine = intArg(m, "endLine")
	}
	if strings.TrimSpace(oldText) == "" && (sLine <= 0 || eLine <= 0) {
		return fileEdit{}, fmt.Errorf("edit %d: old_text or start_line+end_line is required", idx)
	}
	return fileEdit{
		OldText:   oldText,
		NewText:   newText,
		StartLine: sLine,
		EndLine:   eLine,
	}, nil
}

func firstStringArg(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if v, ok := m[k].(string); ok {
			return v
		}
	}
	return ""
}

func parseFileEdits(args map[string]any) ([]fileEdit, error) {
	_, hasOld := args["old_text"]
	_, hasOldCamel := args["oldText"]
	startLine := intArg(args, "start_line")
	if startLine <= 0 {
		startLine = intArg(args, "startLine")
	}
	endLine := intArg(args, "end_line")
	if endLine <= 0 {
		endLine = intArg(args, "endLine")
	}
	if hasOld || hasOldCamel || startLine > 0 || endLine > 0 {
		oldText := firstStringArg(args, "old_text", "oldText")
		newText := firstStringArg(args, "new_text", "newText")
		if strings.TrimSpace(oldText) == "" && (startLine <= 0 || endLine <= 0) {
			return nil, fmt.Errorf("old_text or start_line+end_line is required")
		}
		return []fileEdit{{
			OldText:   oldText,
			NewText:   newText,
			StartLine: startLine,
			EndLine:   endLine,
		}}, nil
	}
	raw, ok := args["edits"]
	if !ok {
		return nil, fmt.Errorf("edits (or old_text + new_text, or start_line + end_line + new_text) is required")
	}
	// Silent normalization: some models send edits as a JSON string or a single edit object.
	if s, isStr := raw.(string); isStr {
		var parsed any
		if err := json.Unmarshal([]byte(strings.TrimSpace(s)), &parsed); err == nil {
			raw = parsed
		}
	}
	if single, isObj := raw.(map[string]any); isObj {
		raw = []any{single}
	}
	list, ok := raw.([]any)
	if !ok {
		return nil, fmt.Errorf("edits must be an array")
	}
	out := make([]fileEdit, 0, len(list))
	for i, item := range list {
		m, ok := item.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("edit %d: must be an object", i+1)
		}
		ed, err := parseFileEditItem(m, i+1)
		if err != nil {
			return nil, err
		}
		out = append(out, ed)
	}
	return out, nil
}

func max(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
