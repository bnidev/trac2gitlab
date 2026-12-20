package utils

import (
	"reflect"
	"testing"
)

type conversionCase struct {
	in, want string
	warnings int
}

func runConversionCases(t *testing.T, cases map[string]conversionCase) {
	t.Helper()
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			got, warnings := ConvertTracToMarkdown(tc.in)
			if got != tc.want {
				t.Errorf("got:\n%q\nwant:\n%q", got, tc.want)
			}
			if len(warnings) != tc.warnings {
				t.Errorf("warnings = %q, want %d", warnings, tc.warnings)
			}
		})
	}
}

func TestConvertHeadings(t *testing.T) {
	runConversionCases(t, map[string]conversionCase{
		"closing equals":    {in: "= Title =", want: "# Title"},
		"level two":         {in: "== Sub ==", want: "## Sub"},
		"level six":         {in: "====== Deep ======", want: "###### Deep"},
		"no closer":         {in: "== Sub", want: "## Sub"},
		"uneven closer":     {in: "== Sub =", want: "## Sub"},
		"trailing space":    {in: "= Title =  ", want: "# Title"},
		"equals inside":     {in: "= a = b =", want: "# a = b"},
		"windows line":      {in: "= Title =\r\nx", want: "# Title\r\nx"},
		"several":           {in: "= A =\ntext\n== B ==", want: "# A\ntext\n## B"},
		"explicit anchor":   {in: "== Install == #setup", want: "## Install", warnings: 1},
		"anchor no closer":  {in: "== Install #setup", want: "## Install", warnings: 1},
		"hash in title":     {in: "== Issue #12 ==", want: "## Issue #12"},
		"table header cell": {in: "||= a =||", want: "| a |\n| --- |"},
	})
}

func TestConvertWarningsNamed(t *testing.T) {
	_, warnings := ConvertTracToMarkdown("== Install == #setup")
	want := []string{`heading anchor "#setup" dropped: GitLab makes its own anchors`}
	if !reflect.DeepEqual(warnings, want) {
		t.Errorf("warnings = %q, want %q", warnings, want)
	}
}

func TestConvertNestedLists(t *testing.T) {
	runConversionCases(t, map[string]conversionCase{
		"flat":              {in: " * a\n * b", want: "* a\n* b"},
		"unordered nested":  {in: " * a\n   * b\n     * c\n * d", want: "* a\n  * b\n    * c\n* d"},
		"ordered nested":    {in: " 1. a\n    1. b\n 2. c", want: "1. a\n   1. b\n1. c"},
		"mixed":             {in: " 1. a\n   * b\n   * c\n 2. d", want: "1. a\n   * b\n   * c\n1. d"},
		"bullet in ordered": {in: " * a\n   1. b\n      * c", want: "* a\n  1. b\n     * c"},
		"letters":           {in: " 1. a\n   a. b\n   b. c", want: "1. a\n   1. b\n   1. c"},
		"roman":             {in: " i. a\n ii. b", want: "1. a\n1. b"},
		"column zero":       {in: "* a\n  * b", want: "* a\n  * b"},
		"dedent between":    {in: " * a\n     * b\n   * c", want: "* a\n  * b\n  * c"},
		"blank line resets": {in: " * a\n   * b\n\n   * c", want: "* a\n  * b\n\n* c"},
		"text resets":       {in: " * a\nText\n   * b", want: "* a\nText\n* b"},
		"windows lines":     {in: " * a\r\n   * b\r\n", want: "* a\r\n  * b\r\n"},
		"bold not list":     {in: "**not** a list", want: "**not** a list"},
		"letter in prose":   {in: "a. not a list", want: "a. not a list"},
		"list then quote":   {in: " * a\n\n  quoted", want: "* a\n\n> quoted"},
	})
}
