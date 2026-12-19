// Package prefer interprets HTTP execution preferences for OGC processes.
package prefer

import "strings"

// Execution reports whether to submit a job and whether to acknowledge
// respond-async. An async-only service can submit without a preference.
func Execution(header string, canExecute, canSubmit bool) (async, applied bool) {
	if !canSubmit {
		return false, false
	}
	applied = respondAsync(header)
	return !canExecute || applied, applied
}

func respondAsync(header string) bool {
	// RFC 7240 permits quoted strings in both extension values and parameters.
	// Commas inside them do not start another preference.
	start := 0
	quoted := false
	for i := 0; i < len(header); i++ {
		switch header[i] {
		case '\\':
			if quoted {
				i++
			}
		case '"':
			quoted = !quoted
		case ',':
			if !quoted {
				if isAsync(header[start:i]) {
					return true
				}
				start = i + 1
			}
		}
	}
	return !quoted && isAsync(header[start:])
}

func isAsync(item string) bool {
	name, _, _ := strings.Cut(item, ";")
	return strings.EqualFold(strings.Trim(name, " \t"), "respond-async")
}
