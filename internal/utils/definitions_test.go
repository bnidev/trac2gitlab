package utils

import "testing"

func TestDefinitionLists(t *testing.T) {
	for name, tc := range map[string]struct{ in, want string }{
		"text after term":     {" term:: text", "term\n: text"},
		"tab":                 {"\tterm::\ttext", "term\n: text"},
		"deep indentation":    {"    term:: text", "term\n: text"},
		"no text":             {" term::", "term\n:"},
		"text on next lines":  {" term::\n   one\n   two\nafter", "term\n: one\n  two\n\nafter"},
		"more text":           {" term:: one\n   two", "term\n: one\n  two"},
		"several terms":       {" a:: x\n b::\n   y\n c:: z", "a\n: x\n\nb\n: y\n\nc\n: z"},
		"blank line between":  {" a:: x\n\n b:: y", "a\n: x\n\nb\n: y"},
		"space on blank line": {" a:: x\n  \n b:: y\n \nz", "a\n: x\n\nb\n: y\n\nz"},
		"windows line ends":   {" a:: x\r\n b:: y\r\n", "a\n: x\n\nb\n: y\n"},
		"formatted term":      {" '''b''' [wiki:P l] `c`:: ''x''", "**b** [l](P.md) `c`\n: *x*"},
		"code with colons":    {" `a:: b`:: x", "`a:: b`\n: x"},
		"term with colons":    {" Foo::bar:: text", "Foo::bar\n: text"},
		"link with colons":    {" [wiki:A::B l]:: x", "[l](<A::B.md>)\n: x"},
		"url term":            {" http://a.org/a__b__:: x", "http://a.org/a__b__\n: x"},
		"text with colons":    {" a:: b:: c", "a\n: b:: c"},
		"line break":          {" a:: x[[BR]]more\n b:: y", "a\n: x  \nmore\n\nb\n: y"},
		"list in text":        {" a::\n   * l1\n     * l2\n b:: x\n   1. l", "a\n: * l1\n    * l2\n\nb\n: x\n  1. l"},
		"code block in text":  {" a::\n {{{\nx::y\n\n z:: q\n }}}\n more", "a\n:\n  ```\n  x::y\n\n   z:: q\n  ```\n  more"},
		"after a paragraph":   {"text\n a:: x", "text\n\na\n: x"},
		"after a list":        {" * item\n   a:: x", "* item\n\na\n: x"},
		"after a quote":       {"  quote\n  a:: x\n\n  quote", "> quote\n\na\n: x\n\n> quote"},
		"between headings":    {"= H =\n a:: x\n= I =", "# H\n\na\n: x\n\n# I"},
		"before a rule":       {" a:: x\n----", "a\n: x\n\n---"},
		"before a table":      {" a:: x\n||c||d||", "a\n: x\n\n| c | d |\n| --- | --- |"},
	} {
		t.Run(name, func(t *testing.T) {
			if got := TracToMarkdown(tc.in); got != tc.want {
				t.Errorf("got  %q\nwant %q", got, tc.want)
			}
		})
	}
}

func TestDoubleColonIsNoDefinition(t *testing.T) {
	for name, tc := range map[string]struct{ in, want string }{
		"type":              {"std::vector is a type", "std::vector is a type"},
		"call":              {"call Foo::bar() here", "call Foo::bar() here"},
		"not indented":      {"term:: text", "term:: text"},
		"one space":         {" std::vector is a type", " std::vector is a type"},
		"quote":             {"  std::vector\n  Foo::bar() x", "> std::vector\n> Foo::bar() x"},
		"citation":          {"> a:: b", "> a:: b"},
		"inline code":       {" `a:: b` and {{{c:: d}}} x", " `a:: b` and `c:: d` x"},
		"macro":             {" [[Image(a:: b.png)]] x", " [[Image(a:: b.png)]] x"},
		"list item":         {" * a:: b\n 1. c:: d", "* a:: b\n1. c:: d"},
		"table":             {" ||a:: b||c::d||", "| a:: b | c::d |\n| --- | --- |"},
		"heading":           {"= std::vector =\n== a:: b ==", "# std::vector\n## a:: b"},
		"indented heading":  {" == a:: b ==", " == a:: b =="},
		"no term":           {" :: x", " :: x"},
		"three colons":      {" a::: x", " a::: x"},
		"code block":        {"{{{\n a:: b\n}}}", "```\n a:: b\n```"},
		"link and :: after": {"a [http://a.org x] Foo::Bar", "a [x](http://a.org) Foo::Bar"},
	} {
		t.Run(name, func(t *testing.T) {
			if got := TracToMarkdown(tc.in); got != tc.want {
				t.Errorf("got  %q\nwant %q", got, tc.want)
			}
		})
	}
}

// TestDefinitionCodeStaysCode checks that the import still sees a code block in
// a definition as code.
func TestDefinitionCodeStaysCode(t *testing.T) {
	md := TracToMarkdown(" a::\n {{{\nticket:1\n }}}\n more")
	OutsideCode(md, func(text string) string {
		if want := "a\n:\n\x010\x01\n  more"; text != want {
			t.Errorf("got  %q\nwant %q", text, want)
		}
		return text
	})
}
