package driver

import (
	"database/sql/driver"
	"encoding/hex"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
)

// interpolateParams replaces unquoted '?' placeholders in query with safely
// escaped Hive SQL literals. It skips placeholders inside single-quoted
// strings, double-quoted strings, backtick identifiers, line comments (--),
// and block comments (/* ... */).
func interpolateParams(query string, args []driver.NamedValue) (string, error) {
	if len(args) == 0 {
		return query, nil
	}
	for _, arg := range args {
		if arg.Name != "" {
			return "", fmt.Errorf("hive/driver: named parameters are not supported (%q)", arg.Name)
		}
	}

	var b strings.Builder
	b.Grow(len(query) + len(args)*16)

	argIdx := 0
	n := len(query)
	for i := 0; i < n; {
		ch := query[i]
		switch ch {
		case '\'':
			start := i
			i++
			for i < n {
				if query[i] == '\\' && i+1 < n {
					i += 2
					continue
				}
				if query[i] == '\'' {
					if i+1 < n && query[i+1] == '\'' {
						i += 2
						continue
					}
					i++
					break
				}
				i++
			}
			b.WriteString(query[start:i])
		case '"':
			start := i
			i++
			for i < n {
				if query[i] == '\\' && i+1 < n {
					i += 2
					continue
				}
				if query[i] == '"' {
					if i+1 < n && query[i+1] == '"' {
						i += 2
						continue
					}
					i++
					break
				}
				i++
			}
			b.WriteString(query[start:i])
		case '`':
			start := i
			i++
			for i < n {
				if query[i] == '`' {
					if i+1 < n && query[i+1] == '`' {
						i += 2
						continue
					}
					i++
					break
				}
				i++
			}
			b.WriteString(query[start:i])
		case '-':
			if i+1 < n && query[i+1] == '-' {
				start := i
				i += 2
				for i < n && query[i] != '\n' {
					i++
				}
				b.WriteString(query[start:i])
				continue
			}
			b.WriteByte(ch)
			i++
		case '/':
			if i+1 < n && query[i+1] == '*' {
				start := i
				i += 2
				for i+1 < n && !(query[i] == '*' && query[i+1] == '/') {
					i++
				}
				if i+1 < n {
					i += 2
				} else {
					i = n
				}
				b.WriteString(query[start:i])
				continue
			}
			b.WriteByte(ch)
			i++
		case '?':
			if argIdx >= len(args) {
				return "", fmt.Errorf("hive/driver: query has more '?' placeholders than arguments (%d)", len(args))
			}
			lit, err := formatLiteral(args[argIdx].Value)
			if err != nil {
				return "", fmt.Errorf("hive/driver: argument %d: %w", argIdx+1, err)
			}
			b.WriteString(lit)
			argIdx++
			i++
		default:
			b.WriteByte(ch)
			i++
		}
	}

	if argIdx != len(args) {
		return "", fmt.Errorf("hive/driver: expected %d arguments, got %d", argIdx, len(args))
	}
	return b.String(), nil
}

func formatLiteral(v any) (string, error) {
	if v == nil {
		return "NULL", nil
	}
	switch val := v.(type) {
	case int64:
		return strconv.FormatInt(val, 10), nil
	case float64:
		if math.IsNaN(val) || math.IsInf(val, 0) {
			return "", fmt.Errorf("unsupported float64 value %v", val)
		}
		return strconv.FormatFloat(val, 'g', -1, 64), nil
	case bool:
		if val {
			return "TRUE", nil
		}
		return "FALSE", nil
	case string:
		return quoteStringLiteral(val), nil
	case []byte:
		if val == nil {
			return "NULL", nil
		}
		return "unhex('" + hex.EncodeToString(val) + "')", nil
	case time.Time:
		return "TIMESTAMP '" + val.UTC().Format("2006-01-02 15:04:05.999999999") + "'", nil
	default:
		return "", fmt.Errorf("unsupported argument type %T", v)
	}
}

func quoteStringLiteral(s string) string {
	var b strings.Builder
	b.Grow(len(s) + 2)
	b.WriteByte('\'')
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '\\':
			b.WriteString(`\\`)
		case '\'':
			b.WriteString(`\'`)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		case 0:
			b.WriteString(`\0`)
		default:
			b.WriteByte(s[i])
		}
	}
	b.WriteByte('\'')
	return b.String()
}
