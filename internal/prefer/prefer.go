// Package prefer interprets HTTP execution preferences for OGC processes.
package prefer

import (
	"strings"
	"unicode/utf8"
)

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
	preference, _, _ := strings.Cut(item, ";")
	name, value, assigned := strings.Cut(preference, "=")
	// RFC 7240 section 2 treats a quoted empty value as an absent value.
	if assigned && strings.Trim(value, " \t") != `""` {
		return false
	}
	name = strings.Trim(name, " \t")
	// HTTP tokens are ASCII. Unicode folding also matches the long s.
	for i := 0; i < len(name); i++ {
		if name[i] >= utf8.RuneSelf {
			return false
		}
	}
	return strings.EqualFold(name, "respond-async")
}
