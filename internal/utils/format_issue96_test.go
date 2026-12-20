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
