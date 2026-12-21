package batchexec

import "bytes"

// readableRows keeps the complete wrb.fr rows of a batchexecute answer whose
// connection was cut, wrapped as a body the refusal checks can read. A
// status-13 row or a rate-limit object that arrived whole is then still read
// as the refusal it is, even when the envelope around it was cut off. A body
// with no complete row is returned unchanged.
func readableRows(body []byte) []byte {
	var rows [][]byte
	for i := 0; i < len(body); {
		j := bytes.Index(body[i:], []byte(`["wrb.fr"`))
		if j < 0 {
			break
		}
		start := i + j
		end := closingBracket(body, start)
		if end < 0 {
			break
		}
		rows = append(rows, body[start:end+1])
		i = end + 1
	}
	if len(rows) == 0 {
		return body
	}
	out := []byte(")]}'\n\n[")
	out = append(out, bytes.Join(rows, []byte(","))...)
	return append(out, ']')
}

// closingBracket finds the bracket that closes the array opening at start,
// skipping brackets inside JSON strings; -1 when the array is cut off.
func closingBracket(b []byte, start int) int {
	depth, inString, escaped := 0, false, false
	for k := start; k < len(b); k++ {
		c := b[k]
		switch {
		case escaped:
			escaped = false
		case inString && c == '\\':
			escaped = true
		case c == '"':
			inString = !inString
		case inString:
		case c == '[':
			depth++
		case c == ']':
			depth--
			if depth == 0 {
				return k
			}
		}
	}
	return -1
}
