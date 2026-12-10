package flow

import "testing"

// A text is a regex only by an unescaped metacharacter; $ and ^ count only
// at the end and start, so currency and plain prose stay literal.
func TestLooksLikeRegex(t *testing.T) {
	cases := []struct {
		in   string
		want bool
	}{
		{"", false},
		{"hello.world", false},
		{"v1.2.3", false},
		{"file.txt", false},
		{"hello, world!", false},
		{`hello\.`, false},
		{`a\*b`, false},
		{"Price $5", false},
		{"Total: $5.00", false},
		{"5^2", false},
		{`C:\path`, false},
		{`\d`, false},
		{`\d+`, true},
		{"a+b*c?", true},
		{"{3}", true},
		{"Hello", false},
		{"Hello World", false},
		{"Hello_World", false},
		{"Login123", false},
		{"mastodon.social", false},
		{"Join mastodon.social", false},
		{"user@example.com", false},
		{"v1.2.3", false},
		{"www.google.com", false},
		{"literal.dot", false},
		{`\.escaped`, false},
		{`\*escaped`, false},
		{"middle$x", false},
		{"x^start", false},
		{"$5.00", false},
		{".*wildcard", true},
		{".+wildcard", true},
		{".?optional", true},
		{".+@.+", true},
		{"a*b", true},
		{"a+b", true},
		{"a?b", true},
		{"[a-z]", true},
		{"end]", true},
		{"a{2,3}", true},
		{"b}", true},
		{"(group)", true},
		{"close)", true},
		{"a|b", true},
		{"^anchor", true},
		{"end$", true},
	}
	for _, c := range cases {
		if got := LooksLikeRegex(c.in); got != c.want {
			t.Errorf("LooksLikeRegex(%q) = %v, want %v", c.in, got, c.want)
		}
	}
}
