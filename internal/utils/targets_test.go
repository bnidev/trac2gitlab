package utils

import (
	"reflect"
	"testing"
)

func TestLinkTargetsAreNotFormatted(t *testing.T) {
	const url = "http://a.org/x__y__z"
	const all = "http://a.org/a__b__''c''/'''d'''/^e^/,,f,,/g::h/~~i~~/**j**/k//l/!m?n==o"
	for name, tc := range map[string]struct{ in, want string }{
		"bare":                {url, url},
		"bare, all markup":    {"see " + all + " now", "see " + all + " now"},
		"label":               {"[" + url + " label]", "[label](" + url + ")"},
		"label, all markup":   {"[" + all + " label]", "[label](" + all + ")"},
		"no label":            {"[" + url + "]", "[" + url + "]"},
		"double brackets":     {"[[" + all + "|label]]", "[label](" + all + ")"},
		"double, no label":    {"[[" + url + "]]", "[" + url + "](" + url + ")"},
		"mailto":              {"mailto:a__b__c@x.org [mailto:a__b__c@x.org m]", "mailto:a__b__c@x.org [mailto:a__b__c@x.org m]"},
		"mailto, double":      {"[[mailto:a__b__c@x.org|m]]", "[m](mailto:a__b__c@x.org)"},
		"other schemes":       {"ftp://a.org/__x__/y", "ftp://a.org/__x__/y"},
		"wiki":                {"[wiki:a__b__c label] wiki:a__b__c", "[label](a__b__c.md) wiki:a__b__c"},
		"wiki, quoted":        {`[wiki:"a __b__ c" label] wiki:"a __b__ c"`, `[label](<a __b__ c.md>) wiki:"a __b__ c"`},
		"wiki, double":        {"[[wiki:a__b__c|label]] [[a__b__c]]", "[label](a__b__c.md) [a__b__c](a__b__c.md)"},
		"wiki, double colon":  {"[wiki:A::B label]", "[label](<A::B.md>)"},
		"page section":        {"[[Page#a__b__c|label]]", "[label](<Page.md#a__b__c>)"},
		"source":              {"source:trunk/__init__.py [source:trunk/__init__.py l]", "source:trunk/__init__.py [source:trunk/__init__.py l]"},
		"attachment":          {"attachment:a__b__c.png [attachment:a__b__c.png l]", "attachment:a__b__c.png [attachment:a__b__c.png l]"},
		"attachment, quoted":  {`attachment:"a __b__ c.png"`, `attachment:"a __b__ c.png"`},
		"attachment, double":  {"[[attachment:a__b__c.png|l]]", "[attachment:a__b__c.png l]"},
		"image":               {"[[Image(a__b__c.png, 400px)]]", "[[Image(a__b__c.png, 400px)]]"},
		"escaped":             {"!" + url, "!" + url},
		"table":               {"||" + url + "||[" + url + " l]||", "| " + url + " | [l](" + url + ") |\n| --- | --- |"},
		"table, pipe":         {"|| http://a.org/x|y__z__a ||", "| http://a.org/x\\|y__z__a |\n| --- |"},
		"heading":             {"== " + url + " ==", "## " + url},
		"heading, equals":     {"= http://a.org/?q= =", "# http://a.org/?q="},
		"list":                {" * " + url, "* " + url},
		"definition":          {" " + url + ":: text", url + "\n: text"},
		"punctuation":         {"(" + url + "), " + url + ".", "(" + url + "), " + url + "."},
		"line break":          {"http://a.org[[BR]]__b__", "http://a.org  \n<u>b</u>"},
		"code after":          {url + " `a__b__`", url + " `a__b__`"},
		"bold url":            {"'''http://a.org'''", "**http://a.org**"},
		"bold link":           {"'''[http://a.org label]'''", "**[label](http://a.org)**"},
		"italic text":         {"''see http://a.org''", "*see http://a.org*"},
		"underlined url":      {"__" + url + "__", "<u>" + url + "</u>"},
		"superscript url":     {"^http://a.org/x^ ,,http://a.org/x,y,,", "<sup>http://a.org/x</sup> <sub>http://a.org/x,y</sub>"},
		"markup around":       {"__a__ " + url + " __b__", "<u>a</u> " + url + " <u>b</u>"},
		"formatted label":     {"[http://a.org '''b''' __u__]", "[**b** <u>u</u>](http://a.org)"},
		"formatted, double":   {"[[http://a.org|'''b''']]", "[**b**](http://a.org)"},
		"url as label":        {"'''[http://a.org " + url + "]'''s", "**[" + url + "](http://a.org)**s"},
		"no link":             {"Note:__a__ x:''b''", "Note:<u>a</u> x:*b*"},
		"markup in first pos": {"attachment:__a__", "attachment:<u>a</u>"},
	} {
		t.Run(name, func(t *testing.T) {
			if got := TracToMarkdown(tc.in); got != tc.want {
				t.Errorf("got  %q\nwant %q", got, tc.want)
			}
		})
	}
}

func TestWarningsNameWholeTargets(t *testing.T) {
	_, got := ConvertTracToMarkdown("[[My_Macro(a__b__c, d=e)]] [[source:a__b__c|x]] [[TOC(A__b__c)]] [[PageOutline(2-3,a__b)]]")
	want := []string{
		"[[My_Macro(a__b__c, d=e)]] kept: this Trac macro has no Markdown form",
		"[[TOC(A__b__c)]] kept: GitLab's table of contents cannot list other pages",
		"[[PageOutline(2-3,a__b)]] options dropped: GitLab's table of contents takes none",
		"source:a__b__c kept: " + NoLinkForm,
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %q\nwant %q", got, want)
	}
}
