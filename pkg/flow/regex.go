package flow

// LooksLikeRegex reports whether text holds an unescaped regex metacharacter:
// a quantified dot, *, +, ?, a bracket, brace, paren or |, a leading ^, a
// trailing $, or a class escape such as \d. A bare dot ("mastodon.social")
// and an escaped symbol (\., \$) are literal.
func LooksLikeRegex(text string) bool {
	for i := 0; i < len(text); i++ {
		switch text[i] {
		case '\\':
			if i+1 < len(text) && isAlnum(text[i+1]) {
				return true
			}
			i++ // the escaped symbol is literal
		case '.':
			if i+1 < len(text) {
				next := text[i+1]
				if next == '*' || next == '+' || next == '?' {
					return true
				}
			}
		case '*', '+', '?', '[', ']', '{', '}', '|', '(', ')':
			return true
		case '^':
			if i == 0 {
				return true
			}
		case '$':
			if i == len(text)-1 {
				return true
			}
		}
	}
	return false
}

func isAlnum(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9'
}
