package logs

import "strings"

// fastMatcher matches log lines against a log format without the regexp
// engine. It is built from the same format as the regex and yields identical
// submatches whenever it succeeds; when it fails the caller falls back to the
// regex, so behaviour never changes, only speed.
//
// Each variable consumes a run of bytes from its class. Like a greedy regex,
// it takes the longest run after which the following literal matches. The
// regex would only try a shorter run if the rest of the line then failed, and
// in that case the fast path reports failure instead of guessing.
type fastMatcher struct {
	segments []segment
	groups   int
}

type segment struct {
	literal string // non-empty for literal segments
	class   func(byte) bool
	min     int
	max     int // 0 means unbounded
	group   int // capture group index, 0 if uncaptured
}

func isNotSpace(c byte) bool {
	return c != ' ' && c != '\t' && c != '\n' && c != '\r' && c != '\f'
}
func isDigit(c byte) bool        { return c >= '0' && c <= '9' }
func isDigitDot(c byte) bool     { return isDigit(c) || c == '.' }
func isDigitDotDash(c byte) bool { return isDigit(c) || c == '.' || c == '-' }
func isNotQuote(c byte) bool     { return c != '"' }
func isNotBracket(c byte) bool   { return c != ']' }

// patternSegments maps the regex fragments used by buildLogRegex to variable
// segments. A nil result means the pattern is not supported.
func patternSegments(pattern string) []segment {
	v := func(class func(byte) bool, min, max int) segment {
		return segment{class: class, min: min, max: max}
	}
	switch strings.Trim(pattern, "()") {
	case `\S+`:
		return []segment{v(isNotSpace, 1, 0)}
	case `[^\]]+`:
		return []segment{v(isNotBracket, 1, 0)}
	case `[^"]*`:
		return []segment{v(isNotQuote, 0, 0)}
	case `\d{3}`:
		return []segment{v(isDigit, 3, 3)}
	case `\d+`:
		return []segment{v(isDigit, 1, 0)}
	case `[\d.]+`:
		return []segment{v(isDigitDot, 1, 0)}
	case `[\d.-]+`:
		return []segment{v(isDigitDotDash, 1, 0)}
	case `\S+) (\S+) (\S+`:
		return []segment{
			v(isNotSpace, 1, 0), {literal: " "},
			v(isNotSpace, 1, 0), {literal: " "},
			v(isNotSpace, 1, 0),
		}
	}
	return nil
}

// buildFastMatcher mirrors buildLogRegex. It returns nil for formats it can't
// match exactly, such as two variables with no literal between them.
func buildFastMatcher(format string) *fastMatcher {
	var segs []segment
	addLiteral := func(s string) {
		if n := len(segs); n > 0 && segs[n-1].literal != "" {
			segs[n-1].literal += s
			return
		}
		segs = append(segs, segment{literal: s})
	}

	group := 0
	for i := 0; i < len(format); {
		if format[i] != '$' {
			addLiteral(format[i : i+1])
			i++
			continue
		}
		j := i + 1
		for j < len(format) && isWordChar(format[j]) {
			j++
		}
		name := format[i+1 : j]
		i = j

		var pattern string
		captured := false
		if info, ok := capturedVars[name]; ok {
			pattern, captured = info.pattern, true
		} else if pat, ok := uncapturedVars[name]; ok {
			pattern = pat
		} else {
			pattern = `\S+`
		}
		vs := patternSegments(pattern)
		if vs == nil {
			return nil
		}
		for _, s := range vs {
			if s.literal != "" {
				addLiteral(s.literal)
				continue
			}
			if captured {
				group++
				s.group = group
			}
			segs = append(segs, s)
		}
	}

	// Every variable except a trailing one needs a literal after it.
	for k := 0; k+1 < len(segs); k++ {
		if segs[k].literal == "" && segs[k+1].literal == "" {
			return nil
		}
	}
	return &fastMatcher{segments: segs, groups: group}
}

// match fills matches (len >= groups+1) like FindStringSubmatch and reports
// whether the line matched.
func (m *fastMatcher) match(line string, matches []string) bool {
	pos := 0
	segs := m.segments
	for k := 0; k < len(segs); k++ {
		s := segs[k]
		if s.literal != "" {
			if !strings.HasPrefix(line[pos:], s.literal) {
				return false
			}
			pos += len(s.literal)
			continue
		}

		end := pos
		limit := len(line)
		if s.max > 0 && pos+s.max < limit {
			limit = pos + s.max
		}
		for end < limit && s.class(line[end]) {
			end++
		}
		if end-pos < s.min {
			return false
		}

		if k+1 < len(segs) {
			// Longest run after which the next literal matches.
			next := segs[k+1].literal
			for end >= pos+s.min && !strings.HasPrefix(line[end:], next) {
				end--
			}
			if end < pos+s.min {
				return false
			}
		}
		if s.group > 0 {
			matches[s.group] = line[pos:end]
		}
		pos = end
	}
	matches[0] = line[:pos]
	return true
}
